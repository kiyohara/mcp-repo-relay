package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

// fakeReadyPath is the readiness path of the fake upstream (and of
// github-mcp-server).
const fakeReadyPath = "/.well-known/oauth-protected-resource"

// recorder collects what is written to it and counts the writes.
type recorder struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	writes int
}

func (r *recorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writes++
	return r.buf.Write(p)
}

func (r *recorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func (r *recorder) Writes() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writes
}

// proc is a child of this package's own, as it announced itself.
type proc struct {
	role    string
	pid     int
	witness int // port of the listener it holds while it lives
}

var procLine = regexp.MustCompile(`(?m)^(child|linger) pid=(\d+) witness=(\d+)$`)

// harness holds what one test gives to StartExec, and checks at the end of
// the test that no child of this package's own is left.
type harness struct {
	t    *testing.T
	out  *recorder      // Options.Output
	logs *recorder      // Options.Logger, at debug level
	text func() string  // the output so far; h.out unless the test redirects it
	opts func() Options // fresh default options
	exe  string         // the test binary
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, out: &recorder{}, logs: &recorder{}, exe: fakeupstream.Executable(t)}
	h.text = h.out.String
	logger := slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h.opts = func() Options {
		return Options{
			ReadyPath:    "/ready",
			ReadyTimeout: 20 * time.Second,
			StopGrace:    10 * time.Second,
			Output:       h.out,
			Logger:       logger,
		}
	}
	// Registered first, so it runs after every other cleanup of the test.
	t.Cleanup(func() {
		for _, p := range h.procs() {
			if alive(p.witness) {
				t.Errorf("the %s process (pid %d) was left running; killing it", p.role, p.pid)
				_ = syscall.Kill(p.pid, syscall.SIGKILL)
			}
		}
		if t.Failed() || testing.Verbose() {
			t.Logf("log of the upstream package:\n%s", h.logs.String())
		}
		if t.Failed() {
			t.Logf("output of the child:\n%s", truncate(h.text(), 4000))
		}
	})
	return h
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}

// procs returns the children that have announced themselves so far.
func (h *harness) procs() []proc {
	var procs []proc
	for _, m := range procLine.FindAllStringSubmatch(h.text(), -1) {
		pid, _ := strconv.Atoi(m[2])
		port, _ := strconv.Atoi(m[3])
		procs = append(procs, proc{role: m[1], pid: pid, witness: port})
	}
	return procs
}

// proc waits until the process with the role has announced itself.
func (h *harness) proc(role string) proc {
	h.t.Helper()
	p, ok := h.waitProc(role, 10*time.Second)
	if !ok {
		h.t.Fatalf("the %s process did not announce itself", role)
	}
	return p
}

// waitProc is proc without failing the test, so that other goroutines can
// use it.
func (h *harness) waitProc(role string, timeout time.Duration) (proc, bool) {
	deadline := time.Now().Add(timeout)
	for {
		for _, p := range h.procs() {
			if p.role == role {
				return p, true
			}
		}
		if time.Now().After(deadline) {
			return proc{}, false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// requireAnnouncedGone fails the test if a process that has announced itself
// is still running. For tests in which StartExec failed after a short time:
// on a slow machine the child may have been stopped before it could announce
// itself, and then there is nothing to look at.
func (h *harness) requireAnnouncedGone() {
	h.t.Helper()
	for _, p := range h.procs() {
		requireGone(h.t, "the "+p.role, p.witness)
	}
}

// childSpec is a spec for the upstream-test-child role. serve says whether
// the child listens on the port at all.
func (h *harness) childSpec(serve bool, flags ...string) ExecSpec {
	h.t.Helper()
	port := pickPort(h.t)
	args := []string{testChildArg}
	if serve {
		args = append(args, "-port", strconv.Itoa(port))
	}
	return ExecSpec{Path: h.exe, Args: append(args, flags...), Env: Env{}, Port: port}
}

// fakeSpec is a spec for the fake upstream.
func (h *harness) fakeSpec(env ...string) ExecSpec {
	h.t.Helper()
	port := pickPort(h.t)
	return ExecSpec{
		Path: h.exe,
		Args: fakeupstream.ChildArgs("127.0.0.1", port),
		Env:  append(Env{fakeupstream.EnvMaxLifetime + "=60s"}, env...),
		Port: port,
	}
}

// start calls StartExec, fails the test on an error, and stops the upstream
// at the end of the test.
func (h *harness) start(s ExecSpec, o Options) Upstream {
	h.t.Helper()
	up, err := StartExec(context.Background(), s, o)
	if err != nil {
		h.t.Fatalf("StartExec: %v", err)
	}
	h.stopAtCleanup(up)
	return up
}

func (h *harness) stopAtCleanup(up Upstream) {
	h.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = up.Stop(ctx)
	})
}

// get sends a GET without following redirects and returns status and body.
func (h *harness) get(url string) (int, string) {
	h.t.Helper()
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		h.t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("GET %s: %v", url, err)
	}
	return resp.StatusCode, string(body)
}

// pickedPorts are the ports that pickPort has handed out in this process.
var pickedPorts = struct {
	mu   sync.Mutex
	seen map[int]bool
}{seen: map[int]bool{}}

// pickPort is PickLoopbackPort for tests. The kernel may hand a port that was
// just released to the next caller, and the tests run in parallel, so a port
// is never given to two tests of this process.
func pickPort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port, err := PickLoopbackPort()
		if err != nil {
			t.Fatal(err)
		}
		pickedPorts.mu.Lock()
		taken := pickedPorts.seen[port]
		pickedPorts.seen[port] = true
		pickedPorts.mu.Unlock()
		if !taken {
			return port
		}
	}
	t.Fatal("PickLoopbackPort keeps returning ports that other tests already use")
	return 0
}

// alive reports whether something accepts connections on the loopback port.
func alive(port int) bool {
	conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// requireGone fails the test if the port still accepts connections. A killed
// process closes its sockets before anybody reaps it, so no waiting is
// needed; the short retry only covers the kernel finishing the close.
func requireGone(t *testing.T, what string, port int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for alive(port) {
		if time.Now().After(deadline) {
			t.Fatalf("%s is still running (port %d accepts connections)", what, port)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func requireAlive(t *testing.T, what string, port int) {
	t.Helper()
	if !alive(port) {
		t.Fatalf("%s is not running (port %d refuses connections)", what, port)
	}
}

func waitDone(t *testing.T, up Upstream) {
	t.Helper()
	select {
	case <-up.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("Done was not closed")
	}
}

func requireNotDone(t *testing.T, up Upstream) {
	t.Helper()
	if isClosed(up.Done()) {
		t.Fatalf("Done is closed; Err() = %v", up.Err())
	}
}

func stopNow(t *testing.T, up Upstream) (time.Duration, error) {
	t.Helper()
	began := time.Now()
	err := up.Stop(context.Background())
	return time.Since(began), err
}

// requireExitError checks that err is an *ExitError with the code and signal.
func requireExitError(t *testing.T, err error, code int, signal string) {
	t.Helper()
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("error = %v (%T), want an *ExitError", err, err)
	}
	if exitErr.Code != code || exitErr.Signal != signal {
		t.Fatalf("ExitError = {Code: %d, Signal: %q}, want {Code: %d, Signal: %q}", exitErr.Code, exitErr.Signal, code, signal)
	}
}

// requireStartError checks that err is a *StartError of the stage and does
// not report anything left behind. It returns the cause.
func requireStartError(t *testing.T, err error, stage Stage) (cause error) {
	t.Helper()
	var startErr *StartError
	if !errors.As(err, &startErr) {
		t.Fatalf("error = %v (%T), want a *StartError", err, err)
	}
	if startErr.Stage != stage {
		t.Fatalf("Stage = %v, want %v (error: %v)", startErr.Stage, stage, err)
	}
	if errors.Is(err, ErrLeftBehind) {
		t.Fatalf("error wraps ErrLeftBehind: %v", err)
	}
	return startErr.Err
}

func TestStartExecReadyAndStop(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.fakeSpec()
	opts := h.opts()
	opts.ReadyPath = fakeReadyPath
	up := h.start(spec, opts)

	want := "http://127.0.0.1:" + strconv.Itoa(spec.Port)
	if got := up.URL().String(); got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
	up.URL().Path = "/changed" // the caller gets its own copy
	if got := up.URL().String(); got != want {
		t.Fatalf("URL() after changing a returned value = %q, want %q", got, want)
	}
	if status, _ := h.get(want + fakeReadyPath); status != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200", fakeReadyPath, status)
	}
	requireNotDone(t, up)
	if err := up.Err(); err != nil {
		t.Fatalf("Err() while running = %v, want nil", err)
	}

	elapsed, err := stopNow(t, up)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("Stop took %v; the fake upstream stops on SIGTERM, long before StopGrace (%v)", elapsed, opts.StopGrace)
	}
	if !isClosed(up.Done()) {
		t.Fatal("Done is not closed after Stop returned")
	}
	if err := up.Err(); err != nil {
		t.Fatalf("Err() after a requested stop = %v, want nil", err)
	}
	requireGone(t, "the fake upstream", spec.Port)

	// The second call returns the result of the first.
	if err := up.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	// Both streams of the child arrive at Output (the fake upstream logs to stderr).
	if out := h.out.String(); !strings.Contains(out, "listening on") || !strings.Contains(out, "shutting down server") {
		t.Errorf("Output does not have the log of the fake upstream:\n%s", out)
	}
}

func TestStartExecWithoutOutputAndLogger(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.fakeSpec()
	up := h.start(spec, Options{ReadyPath: fakeReadyPath, ReadyTimeout: 20 * time.Second})
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	requireGone(t, "the fake upstream", spec.Port)
}

func TestStopForcesAfterGrace(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.StopGrace = 300 * time.Millisecond
	up := h.start(h.childSpec(true, "-ignore-term"), opts)
	child := h.proc("child")

	elapsed, err := stopNow(t, up)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed < opts.StopGrace {
		t.Errorf("Stop took %v, less than StopGrace (%v), although the child ignores SIGTERM", elapsed, opts.StopGrace)
	}
	if elapsed > 5*time.Second {
		t.Errorf("Stop took %v", elapsed)
	}
	if !isClosed(up.Done()) {
		t.Fatal("Done is not closed after Stop returned")
	}
	if err := up.Err(); err != nil {
		t.Fatalf("Err() after a forced stop = %v, want nil (Stop came first)", err)
	}
	requireGone(t, "the child", child.witness)
}

func TestStopForcesWhenContextEnds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.StopGrace = time.Minute
	up := h.start(h.childSpec(true, "-ignore-term"), opts)
	child := h.proc("child")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := up.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed := time.Since(began); elapsed > 10*time.Second {
		t.Errorf("Stop took %v with a ctx of 200ms; it did not go to the forced stop", elapsed)
	}
	if err := up.Err(); err != nil {
		t.Fatalf("Err() = %v, want nil", err)
	}
	requireGone(t, "the child", child.witness)
}

func TestStopFromManyGoroutines(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.StopGrace = 300 * time.Millisecond
	// The child ignores SIGTERM, so the calls overlap for the grace period.
	up := h.start(h.childSpec(true, "-ignore-term"), opts)
	child := h.proc("child")

	const callers = 8
	errs := make(chan error, callers)
	for range callers {
		go func() { errs <- up.Stop(context.Background()) }()
	}
	for range callers {
		select {
		case err := <-errs:
			if err != nil {
				t.Errorf("Stop: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("a Stop did not return")
		}
	}
	if err := up.Stop(context.Background()); err != nil {
		t.Errorf("Stop after the others: %v", err)
	}
	if err := up.Err(); err != nil {
		t.Errorf("Err() = %v, want nil", err)
	}
	requireGone(t, "the child", child.witness)
}

func TestExitWhileRunning(t *testing.T) {
	t.Parallel()

	// check runs after the upstream was made to exit on its own.
	check := func(t *testing.T, up Upstream, gonePort int, code int, signal string) {
		t.Helper()
		waitDone(t, up)
		requireExitError(t, up.Err(), code, signal)
		requireGone(t, "the upstream", gonePort)

		// Stop after Done confirms that nothing is left, and leaves Err alone.
		if _, err := stopNow(t, up); err != nil {
			t.Fatalf("Stop after Done: %v", err)
		}
		requireExitError(t, up.Err(), code, signal)
	}

	t.Run("exit code 3", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		spec := h.fakeSpec(fakeupstream.EnvMaxLifetime + "=2s") // the later entry wins
		opts := h.opts()
		opts.ReadyPath = fakeReadyPath
		up := h.start(spec, opts)
		check(t, up, spec.Port, 3, "")
	})

	t.Run("exit code 0 is an error too", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		spec := h.childSpec(true)
		up := h.start(spec, h.opts())
		child := h.proc("child")
		h.get(up.URL().String() + "/exit?code=0")
		check(t, up, child.witness, 0, "")
	})

	t.Run("killed by a signal", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		up := h.start(h.childSpec(true), h.opts())
		child := h.proc("child")
		if err := syscall.Kill(child.pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		check(t, up, child.witness, -1, syscall.SIGKILL.String())
	})
}

func TestExitBeforeReady(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.fakeSpec()
	spec.Args = []string{fakeupstream.ChildArg, "http"} // no --listen-host: exits with code 2
	opts := h.opts()
	opts.ReadyPath = fakeReadyPath

	began := time.Now()
	up, err := StartExec(context.Background(), spec, opts)
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("StartExec succeeded")
	}
	if up != nil {
		t.Errorf("StartExec returned an Upstream together with an error")
	}
	requireExitError(t, requireStartError(t, err, StageExited), 2, "")
	if elapsed := time.Since(began); elapsed > 10*time.Second {
		t.Errorf("StartExec took %v; it did not notice the exit before ReadyTimeout (%v)", elapsed, opts.ReadyTimeout)
	}
}

func TestReadyTimeout(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.ReadyTimeout = 700 * time.Millisecond

	began := time.Now()
	up, err := StartExec(context.Background(), h.childSpec(false), opts) // never listens
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("StartExec succeeded")
	}
	elapsed := time.Since(began)
	_ = requireStartError(t, err, StageReady)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Errorf("the error looks like the end of a context: %v", err)
	}
	if elapsed < opts.ReadyTimeout || elapsed > 10*time.Second {
		t.Errorf("StartExec took %v, want a little more than ReadyTimeout (%v)", elapsed, opts.ReadyTimeout)
	}
	h.requireAnnouncedGone()
}

func TestReadyStatus(t *testing.T) {
	t.Parallel()

	t.Run("only 200 is ready", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.ReadyPath = "/missing"
		opts.ReadyTimeout = 700 * time.Millisecond
		up, err := StartExec(context.Background(), h.childSpec(true), opts)
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("StartExec succeeded although the readiness request is answered with 404")
		}
		_ = requireStartError(t, err, StageReady)
		if !strings.Contains(err.Error(), "status 404") {
			t.Errorf("the error does not name the status: %v", err)
		}
		if strings.Contains(err.Error(), opts.ReadyPath) {
			t.Errorf("the error contains the ready path: %v", err)
		}
		if out := h.out.String(); !strings.Contains(out, "request GET /missing\n") {
			t.Errorf("the child did not see the readiness request:\n%s", out)
		}
		h.requireAnnouncedGone()
	})

	t.Run("any status is ready when asked", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.ReadyPath = "/missing"
		opts.ReadyAnyStatus = true
		up := h.start(h.childSpec(true), opts)
		requireNotDone(t, up)
	})
}

// A GET on an MCP endpoint may be answered with an event stream that stays
// open. The response has arrived, so the upstream is ready at once, not when
// the attempt runs out of time.
func TestReadyWithAStreamThatNeverEnds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.ReadyPath = "/stream"
	opts.ReadyAnyStatus = true
	began := time.Now()
	h.start(h.childSpec(true), opts)
	if elapsed := time.Since(began); elapsed >= readyAttemptTimeout {
		t.Errorf("StartExec took %v: it waited for the end of the stream", elapsed)
	}
}

func TestReadyDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()

	t.Run("a redirect is not a 200", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.ReadyTimeout = 700 * time.Millisecond
		up, err := StartExec(context.Background(), h.childSpec(true, "-redirect"), opts)
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("StartExec succeeded: the redirect to a path that answers 200 was followed")
		}
		_ = requireStartError(t, err, StageReady)
		out := h.out.String()
		if !strings.Contains(out, "request GET /ready\n") {
			t.Errorf("the child did not see the readiness request:\n%s", out)
		}
		if strings.Contains(out, "/target") {
			t.Errorf("the redirect was followed:\n%s", out)
		}
	})

	t.Run("a redirect is a response", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.ReadyAnyStatus = true
		h.start(h.childSpec(true, "-redirect"), opts)
		if out := h.out.String(); strings.Contains(out, "/target") {
			t.Errorf("the redirect was followed:\n%s", out)
		}
	})
}

func TestStartCanceled(t *testing.T) {
	t.Parallel()

	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// Cancel once the child is known to run, so that the test can see it go.
		go func() {
			h.waitProc("child", 10*time.Second)
			cancel()
		}()
		up, err := StartExec(ctx, h.childSpec(false), h.opts()) // never listens
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("StartExec succeeded")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want one that wraps context.Canceled", err)
		}
		if errors.Is(err, ErrLeftBehind) {
			t.Fatalf("error wraps ErrLeftBehind: %v", err)
		}
		requireGone(t, "the child", h.proc("child").witness)
	})

	t.Run("deadline", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		began := time.Now()
		up, err := StartExec(ctx, h.childSpec(false), h.opts()) // never listens
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("StartExec succeeded")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want one that wraps context.DeadlineExceeded", err)
		}
		if errors.Is(err, ErrLeftBehind) {
			t.Fatalf("error wraps ErrLeftBehind: %v", err)
		}
		if elapsed := time.Since(began); elapsed > 10*time.Second {
			t.Errorf("StartExec took %v after its ctx ended", elapsed)
		}
		h.requireAnnouncedGone()
	})

	t.Run("before the start", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		up, err := StartExec(ctx, h.childSpec(true), h.opts())
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("StartExec succeeded")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want one that wraps context.Canceled", err)
		}
		time.Sleep(200 * time.Millisecond)
		if out := h.out.String(); out != "" {
			t.Errorf("a child was started:\n%s", out)
		}
	})
}

func TestContextEndAfterStartDoesNotStop(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	up, err := StartExec(ctx, h.childSpec(true), h.opts())
	if err != nil {
		cancel()
		t.Fatalf("StartExec: %v", err)
	}
	h.stopAtCleanup(up)
	child := h.proc("child")

	cancel()
	time.Sleep(500 * time.Millisecond)
	requireNotDone(t, up)
	requireAlive(t, "the child", child.witness)
	if status, _ := h.get(up.URL().String() + "/ready"); status != http.StatusOK {
		t.Fatalf("GET /ready after the start ctx ended: status %d", status)
	}
}

// childEnv asks the child for its environment.
func childEnv(t *testing.T, h *harness, up Upstream) []string {
	t.Helper()
	status, body := h.get(up.URL().String() + "/env")
	if status != http.StatusOK {
		t.Fatalf("GET /env: status %d", status)
	}
	var env []string
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("GET /env: %v", err)
	}
	slices.Sort(env)
	return env
}

// The two tests below set a variable in the test process to prove that the
// child does not inherit it, so they cannot run in parallel.

func TestChildGetsOnlyTheGivenEnv(t *testing.T) {
	t.Setenv("UPSTREAM_TEST_PARENT_ONLY", "from-the-test-process")
	h := newHarness(t)
	spec := h.childSpec(true)
	spec.Env = Env{"UPSTREAM_TEST_B=two words", "UPSTREAM_TEST_A=1", "UPSTREAM_TEST_EMPTY="}
	up := h.start(spec, h.opts())

	want := []string{"UPSTREAM_TEST_A=1", "UPSTREAM_TEST_B=two words", "UPSTREAM_TEST_EMPTY="}
	if got := childEnv(t, h, up); !slices.Equal(got, want) {
		t.Fatalf("environment of the child = %q, want %q", got, want)
	}
}

func TestChildGetsNoEnvFromNil(t *testing.T) {
	t.Setenv("UPSTREAM_TEST_PARENT_ONLY", "from-the-test-process")
	h := newHarness(t)
	spec := h.childSpec(true)
	spec.Env = nil
	up := h.start(spec, h.opts())

	if got := childEnv(t, h, up); len(got) != 0 {
		t.Fatalf("environment of the child = %q, want none (a nil Env is empty, not inherited)", got)
	}
}

func TestChildRunsInDir(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	spec := h.childSpec(true)
	spec.Dir = dir
	up := h.start(spec, h.opts())

	status, body := h.get(up.URL().String() + "/cwd")
	if status != http.StatusOK {
		t.Fatalf("GET /cwd: status %d", status)
	}
	got, err := filepath.EvalSymlinks(body)
	if err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Fatalf("working directory of the child = %q, want %q", got, dir)
	}
}

// A child that exits while a grandchild keeps its stdout open: Done must
// still close (after WaitDelay), Err must be the exit of the child, nothing
// may be written to Output after Done, and Stop must remove the grandchild.
func TestGrandchildKeepsOutputOpen(t *testing.T) {
	t.Parallel()
	for _, code := range []int{0, 7} {
		t.Run(fmt.Sprintf("child exits with code %d", code), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			up := h.start(h.childSpec(true, "-linger"), h.opts())
			child := h.proc("child")
			linger := h.proc("linger")

			began := time.Now()
			h.get(up.URL().String() + "/exit?code=" + strconv.Itoa(code))
			waitDone(t, up)
			elapsed := time.Since(began)
			if elapsed < waitDelay {
				t.Errorf("Done closed %v after the exit request, before WaitDelay (%v): was the grandchild holding the output?", elapsed, waitDelay)
			}
			if elapsed > 10*time.Second {
				t.Errorf("Done closed only %v after the exit request", elapsed)
			}
			requireExitError(t, up.Err(), code, "")
			requireGone(t, "the child", child.witness)
			requireAlive(t, "the grandchild", linger.witness)

			// The grandchild keeps writing every 20ms; none of it may arrive.
			writes := h.out.Writes()
			time.Sleep(300 * time.Millisecond)
			if after := h.out.Writes(); after != writes {
				t.Errorf("Output was written to %d times after Done closed", after-writes)
			}
			requireAlive(t, "the grandchild", linger.witness)

			if _, err := stopNow(t, up); err != nil {
				t.Fatalf("Stop after Done: %v", err)
			}
			requireGone(t, "the grandchild", linger.witness)
			requireExitError(t, up.Err(), code, "")
		})
	}
}

// With an *os.File as Output, os/exec would hand the file itself to the
// child, and a grandchild could write to it for as long as it lives.
func TestOutputFileIsNotWrittenAfterDone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	path := filepath.Join(t.TempDir(), "output.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	h.text = func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			return ""
		}
		return string(data)
	}
	opts := h.opts()
	opts.Output = file
	up := h.start(h.childSpec(true, "-linger"), opts)
	linger := h.proc("linger")

	h.get(up.URL().String() + "/exit?code=0")
	waitDone(t, up)
	requireAlive(t, "the grandchild", linger.witness)
	size := len(h.text())
	time.Sleep(300 * time.Millisecond)
	if after := len(h.text()); after != size {
		t.Errorf("the output file grew by %d bytes after Done closed", after-size)
	}
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop after Done: %v", err)
	}
	requireGone(t, "the grandchild", linger.witness)
}

func TestStopRemovesTheWholeGroup(t *testing.T) {
	t.Parallel()

	t.Run("a grandchild that stops on SIGTERM", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		up := h.start(h.childSpec(true, "-linger"), opts)
		child, linger := h.proc("child"), h.proc("linger")

		elapsed, err := stopNow(t, up)
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if elapsed > 5*time.Second {
			t.Errorf("Stop took %v; child and grandchild stop on SIGTERM, long before StopGrace (%v)", elapsed, opts.StopGrace)
		}
		requireGone(t, "the child", child.witness)
		requireGone(t, "the grandchild", linger.witness)
		if err := up.Err(); err != nil {
			t.Errorf("Err() = %v, want nil", err)
		}
	})

	t.Run("a grandchild that ignores SIGTERM", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.StopGrace = 500 * time.Millisecond
		up := h.start(h.childSpec(true, "-linger", "-linger-ignore-term"), opts)
		child, linger := h.proc("child"), h.proc("linger")

		elapsed, err := stopNow(t, up)
		if err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if elapsed > 5*time.Second {
			t.Errorf("Stop took %v", elapsed)
		}
		requireGone(t, "the child", child.witness)
		requireGone(t, "the grandchild", linger.witness)
		if err := up.Err(); err != nil {
			t.Errorf("Err() = %v, want nil", err)
		}
	})
}

func TestInvalidSpecAndOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(s *ExecSpec, o *Options)
	}{
		{"empty ready path", func(_ *ExecSpec, o *Options) { o.ReadyPath = "" }},
		{"ready path without a leading slash", func(_ *ExecSpec, o *Options) { o.ReadyPath = "no-leading-slash" }},
		{"ready path that is not a URL path", func(_ *ExecSpec, o *Options) { o.ReadyPath = "/%zz" }},
		{"zero ready timeout", func(_ *ExecSpec, o *Options) { o.ReadyTimeout = 0 }},
		{"negative ready timeout", func(_ *ExecSpec, o *Options) { o.ReadyTimeout = -time.Second }},
		{"negative stop grace", func(_ *ExecSpec, o *Options) { o.StopGrace = -time.Second }},
		{"zero port", func(s *ExecSpec, _ *Options) { s.Port = 0 }},
		{"port out of range", func(s *ExecSpec, _ *Options) { s.Port = 65536 }},
		{"empty path", func(s *ExecSpec, _ *Options) { s.Path = "" }},
		{"relative path", func(s *ExecSpec, _ *Options) { s.Path = "bin/" + filepath.Base(s.Path) }},
		{"bare name", func(s *ExecSpec, _ *Options) { s.Path = "some-tool" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			spec, opts := h.childSpec(true), h.opts()
			tt.change(&spec, &opts)
			up, err := StartExec(context.Background(), spec, opts)
			if err == nil {
				h.stopAtCleanup(up)
				t.Fatal("StartExec succeeded")
			}
			_ = requireStartError(t, err, StageSpawn)
			for _, value := range []string{spec.Path, opts.ReadyPath} {
				if value != "" && strings.Contains(err.Error(), value) {
					t.Errorf("the error contains the value %q: %v", value, err)
				}
			}
			time.Sleep(100 * time.Millisecond)
			if out := h.out.String(); out != "" {
				t.Errorf("a child was started:\n%s", out)
			}
		})
	}
}

func TestSpawnFailure(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing")
	tests := []struct {
		name   string
		change func(s *ExecSpec)
	}{
		{"executable does not exist", func(s *ExecSpec) { s.Path = missing }},
		// Go names this "chdir" on some systems and "fork/exec" on others.
		{"working directory does not exist", func(s *ExecSpec) { s.Dir = missing }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			spec := h.childSpec(true)
			tt.change(&spec)
			up, err := StartExec(context.Background(), spec, h.opts())
			if err == nil {
				h.stopAtCleanup(up)
				t.Fatal("StartExec succeeded")
			}
			_ = requireStartError(t, err, StageSpawn)
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("error = %v, want one that wraps fs.ErrNotExist", err)
			}
			if !strings.Contains(err.Error(), "fork/exec: ") && !strings.Contains(err.Error(), "chdir: ") {
				t.Errorf("the error does not name the operation: %v", err)
			}
			if strings.Contains(err.Error(), missing) {
				t.Errorf("the error contains the path: %v", err)
			}
		})
	}
}

// A real SIGKILL cannot fail, so these tests take it away: the group never
// gets the forced stop, and the cleanup has to say that it could not confirm
// that the process is gone.
func TestLeftBehind(t *testing.T) {
	t.Parallel()

	noGroupKill := func() execHooks {
		return execHooks{
			kill: func(pid int, sig syscall.Signal) error {
				if pid < 0 && sig == syscall.SIGKILL {
					return nil
				}
				return syscall.Kill(pid, sig)
			},
			killWait: 300 * time.Millisecond,
		}
	}
	requireLeftBehind := func(t *testing.T, err error, pid int) {
		t.Helper()
		if !errors.Is(err, ErrLeftBehind) {
			t.Fatalf("error = %v, want one that wraps ErrLeftBehind", err)
		}
		if hint := "pid " + strconv.Itoa(pid); !strings.Contains(err.Error(), hint) {
			t.Errorf("the error does not name what may be left (%q): %v", hint, err)
		}
	}
	// kill ends the child for real, after the test has seen the error.
	kill := func(t *testing.T, child proc) {
		t.Helper()
		requireAlive(t, "the child", child.witness)
		if err := syscall.Kill(-child.pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		requireGone(t, "the child", child.witness)
	}

	t.Run("Stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.StopGrace = 100 * time.Millisecond
		up, err := startExec(context.Background(), h.childSpec(true, "-ignore-term"), opts, noGroupKill())
		if err != nil {
			t.Fatalf("startExec: %v", err)
		}
		child := h.proc("child")

		first := up.Stop(context.Background())
		requireLeftBehind(t, first, child.pid)
		if second := up.Stop(context.Background()); !errors.Is(second, ErrLeftBehind) || second.Error() != first.Error() {
			t.Errorf("second Stop = %v, want the result of the first (%v)", second, first)
		}
		requireNotDone(t, up)
		kill(t, child)
		waitDone(t, up)
		if err := up.Err(); err != nil {
			t.Errorf("Err() = %v, want nil (Stop came before Done)", err)
		}
	})

	t.Run("cleanup after a failed start", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		opts := h.opts()
		opts.ReadyTimeout = 300 * time.Millisecond
		opts.StopGrace = 100 * time.Millisecond
		up, err := startExec(context.Background(), h.childSpec(false, "-ignore-term"), opts, noGroupKill())
		if err == nil {
			h.stopAtCleanup(up)
			t.Fatal("startExec succeeded")
		}
		child := h.proc("child")
		requireLeftBehind(t, err, child.pid)
		var startErr *StartError
		if !errors.As(err, &startErr) || startErr.Stage != StageReady {
			t.Errorf("error = %v, want one that also is a *StartError of StageReady", err)
		}
		kill(t, child)
	})
}
