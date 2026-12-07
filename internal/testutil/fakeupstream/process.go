package fakeupstream

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// ChildArg is the first argument that makes a test binary act as the fake
// upstream instead of running tests (see [RunIfChild]).
const ChildArg = "fake-upstream"

// Environment variables read by the fake upstream when it runs as a process.
const (
	// EnvExpectedAuthorization sets [Options.ExpectedAuthorization]. It is an
	// environment variable and not a flag because secrets do not belong on a
	// command line (README §7), even dummy ones.
	EnvExpectedAuthorization = "FAKE_UPSTREAM_EXPECT_AUTHORIZATION"
	// EnvMaxLifetime is a Go duration after which the process exits with
	// status 3, so that a process left behind by a failed test does not stay
	// around forever. The default is 10 minutes; "0" disables the limit.
	EnvMaxLifetime = "FAKE_UPSTREAM_MAX_LIFETIME"
)

// Exit codes of the fake upstream process.
const (
	exitOK       = 0 // stopped by SIGTERM or SIGINT, like github-mcp-server
	exitFailure  = 1 // could not listen or serve
	exitUsage    = 2 // unsupported command line or environment
	exitLifetime = 3 // EnvMaxLifetime elapsed
)

const defaultMaxLifetime = 10 * time.Minute

// childHookInstalled records that RunIfChild ran in this process.
var childHookInstalled bool

// RunIfChild turns the current process into the fake upstream when it was
// started with [ChildArg] as its first argument, and never returns in that
// case. Otherwise it does nothing. Call it at the top of TestMain in every
// test package that starts the fake upstream as a process:
//
//	func TestMain(m *testing.M) {
//		fakeupstream.RunIfChild()
//		os.Exit(m.Run())
//	}
func RunIfChild() {
	childHookInstalled = true
	if len(os.Args) > 1 && os.Args[1] == ChildArg {
		os.Exit(Main(os.Args[2:], os.Stderr))
	}
}

// Executable returns the path of the running test binary, which is the
// program to start for the fake upstream process. It fails the test when
// TestMain does not call [RunIfChild]: without the hook the child would run
// the tests again instead of serving, and start children of its own.
func Executable(t testing.TB) string {
	t.Helper()
	if !childHookInstalled {
		t.Fatal("fakeupstream: TestMain of this package must call fakeupstream.RunIfChild() before m.Run()")
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatalf("fakeupstream: %v", err)
	}
	return path
}

// ChildArgs returns the arguments that follow [Executable] to serve on
// host:port. After [ChildArg] they have the shape of the real command line,
// `http --listen-host <host> --port <port>`. Port 0 picks a free port, which
// only the "listening on" line on stderr reveals.
func ChildArgs(host string, port int) []string {
	return []string{ChildArg, "http", "--listen-host", host, "--port", strconv.Itoa(port)}
}

// Main runs the fake upstream as a command and returns its exit code. args
// are the arguments after [ChildArg]. All output goes to stderr.
//
// It is stricter than github-mcp-server in two ways, to catch mistakes of the
// hub: --listen-host is required and must be a loopback address (the real
// server listens on all interfaces without it, README §7), and every other
// flag except --port is rejected (the hub must not pass filtering flags,
// README §5.2). The one exception is [HoldLockFlag], which only a test puts
// on the command line of an upstream (holdlock.go).
func Main(args []string, stderr io.Writer) int {
	logf := func(format string, a ...any) {
		fmt.Fprintf(stderr, "fake-upstream: "+format+"\n", a...)
	}

	if len(args) == 0 || args[0] != "http" {
		logf("usage: %s http --listen-host 127.0.0.1 --port <port>", ChildArg)
		return exitUsage
	}
	flags := flag.NewFlagSet(ChildArg+" http", flag.ContinueOnError)
	flags.SetOutput(stderr)
	host := flags.String("listen-host", "", "loopback address to listen on (required)")
	port := flags.Int("port", 8082, "port to listen on; 0 picks a free one")
	// Not a flag of github-mcp-server: a test asks for it (holdlock.go).
	holdLockDir := flags.String(HoldLockFlag[1:], "", "hold a lock in this directory until the process ends, and stop when a stop file appears there (tests only)")
	if err := flags.Parse(args[1:]); err != nil {
		return exitUsage
	}
	if flags.NArg() > 0 {
		logf("unexpected arguments: %q", flags.Args())
		return exitUsage
	}
	if ip := net.ParseIP(*host); ip == nil || !ip.IsLoopback() {
		logf("--listen-host must be a loopback IP address such as 127.0.0.1, got %q", *host)
		return exitUsage
	}

	maxLifetime := defaultMaxLifetime
	if value, ok := os.LookupEnv(EnvMaxLifetime); ok {
		d, err := time.ParseDuration(value)
		if err != nil {
			logf("invalid %s: %v", EnvMaxLifetime, err)
			return exitUsage
		}
		maxLifetime = d
	}

	// Before anything can see this process as started (the lock, the
	// "listening on" line): a SIGTERM from then on stops it gracefully.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Given at all, even with an empty value (which holdLock rejects).
	holdLockGiven := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == HoldLockFlag[1:] {
			holdLockGiven = true
		}
	})
	var stopRequested <-chan struct{}
	if holdLockGiven {
		// Before anything is written that a killed hub no longer reads.
		signal.Ignore(syscall.SIGPIPE)
		lock, err := holdLock(*holdLockDir)
		if err != nil {
			logf("%v", err)
			return exitUsage
		}
		// The lock goes with the process: never closed here, and kept
		// reachable so that the finalizer of the file does not close it.
		defer runtime.KeepAlive(lock)
		stopRequested = watchStop(*holdLockDir)
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(*host, strconv.Itoa(*port)))
	if err != nil {
		logf("%v", err)
		return exitFailure
	}
	server := &http.Server{
		Handler: NewHandler(Options{
			ExpectedAuthorization: os.Getenv(EnvExpectedAuthorization),
			Logf:                  logf,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	logf("listening on %s", listener.Addr())

	var lifetime <-chan time.Time
	if maxLifetime > 0 {
		timer := time.NewTimer(maxLifetime)
		defer timer.Stop()
		lifetime = timer.C
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	code := exitOK
	select {
	case err := <-serveErr:
		logf("%v", err)
		return exitFailure
	case <-lifetime:
		logf("%s (%v) elapsed; was this process left behind by a test?", EnvMaxLifetime, maxLifetime)
		code = exitLifetime
	case <-ctx.Done():
		logf("shutting down server")
	case <-stopRequested:
		logf("the stop file appeared; shutting down server")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logf("shutdown: %v", err)
		_ = server.Close()
	}
	if code == exitOK {
		logf("server stopped gracefully")
	}
	return code
}

// Server is a fake upstream that runs in the test process.
type Server struct {
	// URL is the base URL, for example "http://127.0.0.1:49152". Every path
	// under it is the MCP endpoint.
	URL string
}

// Start serves the fake upstream on a free port of 127.0.0.1 until the test
// ends.
func Start(t testing.TB, opts Options) *Server {
	t.Helper()
	server := httptest.NewServer(NewHandler(opts))
	t.Cleanup(server.Close)
	return &Server{URL: server.URL}
}

// Process is a fake upstream that runs as a separate process.
type Process struct {
	// URL is the base URL, for example "http://127.0.0.1:49152".
	URL string

	cmd    *exec.Cmd
	waited chan struct{} // closed when the process has exited
	mu     sync.Mutex
	stderr strings.Builder
}

// StartProcess starts the fake upstream as a separate process on a free port
// of 127.0.0.1, waits until it is ready, and stops it when the test ends.
// TestMain of the calling package must call [RunIfChild].
func StartProcess(t testing.TB, opts Options) *Process {
	t.Helper()
	cmd := exec.Command(Executable(t), ChildArgs("127.0.0.1", 0)...)
	// It exits with status 0 when stopped: under the race detector it would
	// sleep a second first (raceexit).
	cmd.Env = raceexit.Env(append(os.Environ(), EnvExpectedAuthorization+"="+opts.ExpectedAuthorization))
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("fakeupstream: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("fakeupstream: %v", err)
	}
	p := &Process{cmd: cmd, waited: make(chan struct{})}

	// Collect stderr and pick up the address from the "listening on" line.
	addr := make(chan string, 1)
	go func() {
		defer close(p.waited)
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			line := scanner.Text()
			p.mu.Lock()
			p.stderr.WriteString(line + "\n")
			p.mu.Unlock()
			if opts.Logf != nil {
				opts.Logf("%s", line)
			}
			if _, rest, ok := strings.Cut(line, "listening on "); ok {
				select {
				case addr <- rest:
				default:
				}
			}
		}
		_ = cmd.Wait()
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.waited
		raceexit.RequireNoReport(t, "stderr of the fake upstream process", p.Stderr())
	})

	select {
	case a := <-addr:
		p.URL = "http://" + a
	case <-p.waited:
		t.Fatalf("fakeupstream: the process exited before it was listening (%v); stderr:\n%s", cmd.ProcessState, p.Stderr())
	case <-time.After(30 * time.Second):
		t.Fatalf("fakeupstream: the process did not start listening; stderr:\n%s", p.Stderr())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := WaitReady(ctx, p.URL); err != nil {
		t.Fatalf("fakeupstream: %v; stderr:\n%s", err, p.Stderr())
	}
	return p
}

// Stderr returns what the process has written to stderr so far.
func (p *Process) Stderr() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stderr.String()
}

// Stop sends SIGTERM, waits for the process to exit and returns its exit
// code (-1 if it was killed by a signal).
func (p *Process) Stop() (int, error) {
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return 0, err
	}
	select {
	case <-p.waited:
		return p.cmd.ProcessState.ExitCode(), nil
	case <-time.After(30 * time.Second):
		return 0, errors.New("fakeupstream: the process did not exit after SIGTERM")
	}
}

// WaitReady polls GET /.well-known/oauth-protected-resource on baseURL until
// it answers 200 without authentication. That is the readiness check for
// github-mcp-server, which has no health endpoint (README §11-1).
func WaitReady(ctx context.Context, baseURL string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	var lastErr error
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+wellKnownPath, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			err = fmt.Errorf("GET %s: status %d", wellKnownPath, resp.StatusCode)
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("fake upstream at %s is not ready: %w", baseURL, lastErr)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
