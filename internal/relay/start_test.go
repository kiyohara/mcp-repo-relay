package relay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the start of the hub (docs/dev/design/m2-relay/ §5, §12.3 "relay
// (起動)"). The relay runs in the test process; the hub is the role of
// hubRoleMain. None of them is parallel: a child forked by a parallel test
// holds copies of the open lock files until its exec, which would make the
// checks of the lock flaky.

const testName = "srv"

// waitLimit bounds every wait of the tests for something that must happen.
// It is a bound for a failure, not a timing that a test depends on.
const waitLimit = 60 * time.Second

// stderrBuffer collects what the relay writes to stderr, and lets a test
// wait for a text.
type stderrBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	changed chan struct{}
}

func newStderrBuffer() *stderrBuffer { return &stderrBuffer{changed: make(chan struct{})} }

func (b *stderrBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	close(b.changed)
	b.changed = make(chan struct{})
	return len(p), nil
}

func (b *stderrBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitFor waits until the text has s.
func (b *stderrBuffer) waitFor(t *testing.T, s string) {
	t.Helper()
	timeout := time.After(waitLimit)
	for {
		b.mu.Lock()
		has := strings.Contains(b.buf.String(), s)
		changed := b.changed
		b.mu.Unlock()
		if has {
			return
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("stderr of the relay has no %q within %s:\n%s", s, waitLimit, b.String())
		}
	}
}

// fixture is one state directory with its environment.
type fixture struct {
	t       *testing.T
	exe     string
	root    string
	roleDir string
	tmp     string
	dir     *state.Dir
	env     []string
	config  []byte
	// ctx is canceled first in the cleanup, so that no relay of the test
	// goes on.
	ctx    context.Context
	cancel context.CancelFunc

	mu    sync.Mutex
	procs []trackedProc
	// runs are the goroutines of run.
	runs sync.WaitGroup
}

// trackedProc is a hub process that the test started (through a relay, or
// by hand), from the moment it was started. done is closed once it was
// waited for, so a signal never reaches a reused pid.
type trackedProc struct {
	p    *os.Process
	done <-chan struct{}
}

// stateHomeExtra is what <home>/mcp-repo-relay/<key>/hub.sock adds to the
// length of home.
const stateHomeExtra = len("/mcp-repo-relay/") + 16 + len("/hub.sock")

// newFixture makes a state directory whose hub.sock fits into the socket
// path limit (fits) or not (the fallback below TMPDIR is used then).
func newFixture(t *testing.T, fits bool) *fixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, exe: exe, roleDir: t.TempDir()}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	limit := hub.SocketPathLimit()
	f.root = t.TempDir()
	f.config = []byte("[upstream]\nkind = \"exec\"\ncommand = [\"true\"]\n")
	// The fallback socket <TMPDIR>/mcp-repo-relay-<uid>/<16 digits>.sock.
	fallback := len(fmt.Sprintf("/mcp-repo-relay-%d/", os.Geteuid())) + 16 + len(".sock")
	f.tmp = socketDir(t, "t", fallback)
	var home string
	if fits {
		home = socketDir(t, "h", stateHomeExtra)
	} else {
		base := t.TempDir()
		pad := max(limit-stateHomeExtra-len(base), 1)
		home = filepath.Join(base, strings.Repeat("h", pad))
		if err := os.Mkdir(home, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.dir, err = state.Open(home, state.Key(f.root, testName, f.config))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(f.ownSocket()) <= limit; got != fits {
		t.Fatalf("hub.sock fits = %v, want %v (%d bytes, limit %d)", got, fits, len(f.ownSocket()), limit)
	}
	f.env = []string{"HOME=" + home, "TMPDIR=" + f.tmp, "PATH=" + t.TempDir(), raceexit.Entry, "RELAY_TEST_MARK=1"}
	t.Cleanup(f.cleanup)
	return f
}

// socketDir returns a private (0700) directory in which a socket path of
// extra more bytes fits: <t.TempDir()>/<name> when that is short enough,
// and otherwise a directory with a short name made by os.MkdirTemp and
// removed at the end of the test (the paths below t.TempDir() can be over
// the limit of macOS).
func socketDir(t *testing.T, name string, extra int) string {
	t.Helper()
	limit := hub.SocketPathLimit()
	dir := filepath.Join(t.TempDir(), name)
	if len(dir)+extra <= limit {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	dir, err := os.MkdirTemp("", "q")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if len(dir)+extra > limit {
		t.Fatalf("no short directory for a socket: %s", dir)
	}
	return dir
}

// ownSocket is <state dir>/hub.sock.
func (f *fixture) ownSocket() string { return filepath.Join(f.dir.Path, "hub.sock") }

// starter returns a starter whose hub is the role with roleArgs.
func (f *fixture) starter(roleArgs ...string) (*starter, *stderrBuffer) {
	stderr := newStderrBuffer()
	command := append([]string{f.exe, hubRoleArg, "-role-dir", f.roleDir, "-role-lock", f.dir.LockPath()}, roleArgs...)
	return &starter{
		o: Options{
			Name:        testName,
			Root:        f.root,
			ConfigPath:  filepath.Join(f.root, testName+".toml"),
			Config:      f.config,
			Kind:        config.KindExec,
			Dir:         f.dir,
			Env:         f.env,
			HubCommand:  command,
			StartBudget: 2 * time.Minute,
			StopBudget:  30 * time.Second,
			Stderr:      stderr,
		},
		spawned: f.track,
	}, stderr
}

// track keeps a hub process that a relay of the test started.
func (f *fixture) track(p *os.Process, done <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.procs = append(f.procs, trackedProc{p, done})
}

// tracked returns the hub processes started so far.
func (f *fixture) tracked() []trackedProc {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.procs)
}

// startByHand starts the hub role with args as a relay would (Setsid,
// extra files from fd 3), outside a relay, and tracks it.
func (f *fixture) startByHand(extra []*os.File, args ...string) {
	f.t.Helper()
	cmd := exec.Command(f.exe, append([]string{hubRoleArg, "-role-dir", f.roleDir, "-role-lock", f.dir.LockPath()}, args...)...)
	cmd.Env = f.env
	cmd.ExtraFiles = extra
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	f.track(cmd.Process, done)
}

// starts returns the starts that the roles recorded.
func (f *fixture) starts() []roleStart {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.roleDir, roleStartsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	var out []roleStart
	for line := range strings.Lines(string(data)) {
		var r roleStart
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			f.t.Fatalf("a start record does not parse: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// waitStarts waits until the roles recorded n starts.
func (f *fixture) waitStarts(n int) []roleStart {
	f.t.Helper()
	deadline := time.Now().Add(waitLimit)
	for {
		if s := f.starts(); len(s) >= n {
			return s
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("the roles did not record %d starts within %s", n, waitLimit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// termed reports whether the role with pid got SIGTERM.
func (f *fixture) termed(pid int) bool {
	_, err := os.Stat(filepath.Join(f.roleDir, roleTermPrefix+strconv.Itoa(pid)))
	return err == nil
}

// lockFree reports whether the lock can be taken now (it is released again).
func (f *fixture) lockFree() bool {
	f.t.Helper()
	l, ok, err := f.dir.TryLock()
	if err != nil {
		f.t.Fatal(err)
	}
	if ok {
		_ = l.Close()
	}
	return ok
}

// waitLockFree waits until the lock can be taken, within limit.
func (f *fixture) waitLockFree(limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for !f.lockFree() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// takeLock takes the lock for the test.
func (f *fixture) takeLock() *state.Lock {
	f.t.Helper()
	l, ok, err := f.dir.TryLock()
	if err != nil || !ok {
		f.t.Fatalf("TryLock = %v, %v; want the lock", ok, err)
	}
	return l
}

// record returns the record of a failed start ("" without one).
func (f *fixture) record() string {
	f.t.Helper()
	failed, line, err := f.dir.StartFailedSince(time.Time{})
	if err != nil {
		f.t.Fatal(err)
	}
	if !failed {
		return ""
	}
	_, what, _ := strings.Cut(line, " ")
	return what
}

// cleanup cancels the relays of the test and waits until their goroutines
// have returned, so that every hub process they started is tracked. Then it
// stops the hub processes that have not ended (a process that was waited
// for gets no signal), waits for their end, and checks hub.log for reports
// of the race detector.
func (f *fixture) cleanup() {
	f.cancel()
	returned := make(chan struct{})
	go func() {
		f.runs.Wait()
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(waitLimit):
		f.t.Errorf("a relay of the test did not return within %s after the cancel", waitLimit)
	}
	procs := f.tracked()
	for _, p := range procs {
		_ = p.p.Signal(syscall.SIGTERM)
	}
	for _, p := range procs {
		select {
		case <-p.done:
		case <-time.After(20 * time.Second):
			_ = p.p.Signal(syscall.SIGKILL)
			f.t.Errorf("a hub process did not end on SIGTERM; it was killed")
			select {
			case <-p.done:
			case <-time.After(10 * time.Second):
				f.t.Errorf("a hub process was not reaped after SIGKILL")
			}
		}
	}
	if data, err := os.ReadFile(f.dir.LogPath()); err == nil {
		raceexit.RequireNoReport(f.t, "hub.log", string(data))
	}
}

// stop sends sig to every hub process of the test and waits for their end.
func (f *fixture) stop(sig syscall.Signal) {
	f.t.Helper()
	for _, p := range f.tracked() {
		_ = p.p.Signal(sig)
		select {
		case <-p.done:
		case <-time.After(waitLimit):
			f.t.Fatal("a hub process did not end")
		}
	}
}

// testClock is a clock for the deadlines that the test sets.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock { return &testClock{t: time.Now()} }

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

type startResult struct {
	path string
	err  error
}

// run runs s.start in a goroutine that the cleanup waits for. ctx must come
// from f.ctx, so that the cleanup's cancel ends it.
func (f *fixture) run(ctx context.Context, s *starter, respawn bool) <-chan startResult {
	ch := make(chan startResult, 1)
	f.runs.Add(1)
	go func() {
		defer f.runs.Done()
		path, err := s.start(ctx, respawn)
		ch <- startResult{path, err}
	}()
	return ch
}

// await waits for the result of run.
func await(t *testing.T, ch <-chan startResult) startResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(3 * waitLimit):
		t.Fatal("the relay did not return")
	}
	return startResult{}
}

// requireKind checks that err is an *Error of kind.
func requireKind(t *testing.T, err error, kind Kind) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v (%T), want *Error", err, err)
	}
	if e.Kind != kind {
		t.Fatalf("kind = %d, want %d (%v)", e.Kind, kind, err)
	}
}

// serveHealth answers the health on a socket at path, as a hub would.
func serveHealth(t *testing.T, path string, status int, h hub.Health) {
	t.Helper()
	serveHTTP(t, path, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(h)
	})
}

// serveHTTP serves handler on a socket at path until the end of the test.
func serveHTTP(t *testing.T, path string, handler http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(func() { _ = server.Close() })
}

// silentSocket listens on path and takes the connections, but never answers,
// until the end of the test.
func silentSocket(t *testing.T, path string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})
}

// writeHook is a writer that calls itself with what is written.
type writeHook func(p []byte)

func (h writeHook) Write(p []byte) (int, error) {
	h(p)
	return len(p), nil
}

// staleSocket leaves a socket at path that nobody listens on.
func staleSocket(t *testing.T, path string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = l.Close()
}

// isSocket reports whether a socket is at path.
func isSocket(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().Type() == fs.ModeSocket
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestRoleDispatch: the test binary with the role's argument runs the role,
// not the tests.
func TestRoleDispatch(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, hubRoleArg)
	cmd.Env = []string{raceexit.Entry}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || string(out) != "relay-test-hub: invalid flags\n" {
		t.Fatalf("role without flags: err=%v output=%q; want exit 2 and the role's line only", err, out)
	}
}

// TestStartReady: the relay starts the hub as §5.2 and §5.3 say, hands it
// the lock, waits until it is ready, clears an old record, and closes its
// own descriptor; the next relay uses that hub.
func TestStartReady(t *testing.T) {
	f := newFixture(t, true)
	// A record from before the relay began to wait is old: the relay starts
	// the hub, and removes it once the hub is ready.
	if err := f.dir.MarkStartFailed("exit 2"); err != nil {
		t.Fatal(err)
	}
	s, stderr := f.starter()
	path, err := s.start(f.ctx, false)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, stderr)
	}
	if path != f.ownSocket() {
		t.Fatalf("path = %q, want %q", path, f.ownSocket())
	}
	if want := prefix + `starting the hub for "srv"; 1Password may ask for approval (waiting up to 120s)` + "\n"; stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}

	starts := f.starts()
	if len(starts) != 1 {
		t.Fatalf("starts = %d, want 1", len(starts))
	}
	r := starts[0]
	if r.Pgrp != r.PID || r.Pgrp == syscall.Getpgrp() {
		t.Errorf("the hub's process group is %d (pid %d, the test's group %d); want a session of its own (Setsid)", r.Pgrp, r.PID, syscall.Getpgrp())
	}
	if !r.LockHeld || !r.LockSame {
		t.Errorf("fd 3 of the hub: lock held %v, the lock file %v; want both", r.LockHeld, r.LockSame)
	}
	if r.ConfigSHA256 != sha256Hex(f.config) {
		t.Errorf("the hub read a definition with SHA-256 %s on stdin, want %s", r.ConfigSHA256, sha256Hex(f.config))
	}
	wantArgs := []string{
		"-role-dir", f.roleDir, "-role-lock", f.dir.LockPath(),
		"--config", filepath.Join(f.root, "srv.toml"),
		"--config-stdin",
		"--config-sha256", sha256Hex(f.config),
		"--name", "srv",
		"--key", f.dir.Key,
		"--socket", f.ownSocket(),
		"--lock-fd", "3",
		"--state-dir", f.dir.Path,
	}
	if !slices.Equal(r.Args, wantArgs) {
		t.Errorf("args = %q\nwant %q", r.Args, wantArgs)
	}
	if got, want := evalSymlinks(t, r.Dir), evalSymlinks(t, f.root); got != want {
		t.Errorf("cwd of the hub = %q, want the root %q", got, want)
	}
	env := slices.DeleteFunc(slices.Clone(r.Env), func(kv string) bool { return strings.HasPrefix(kv, "PWD=") })
	if !slices.Equal(env, f.env) {
		t.Errorf("env of the hub = %q, want %q", env, f.env)
	}
	if what := f.record(); what != "" {
		t.Errorf("record after ready = %q, want none", what)
	}
	if f.lockFree() {
		t.Error("the lock is free while the hub runs; the hub must hold it")
	}

	s2, stderr2 := f.starter()
	path2, err := s2.start(f.ctx, false)
	if err != nil || path2 != f.ownSocket() {
		t.Fatalf("second relay: %q, %v", path2, err)
	}
	if n := len(f.starts()); n != 1 || stderr2.String() != "" {
		t.Fatalf("second relay: starts = %d, stderr %q; want 1 and nothing", n, stderr2)
	}

	f.stop(syscall.SIGTERM)
	if !f.waitLockFree(waitLimit) {
		t.Fatal("the lock stays held after the hub ended")
	}
}

// TestStartPWD: the hub gets PWD exactly once, set to the root as the relay
// has it, whatever PWD the relay has; so os.Getwd in the hub gives that same
// spelling, from which the hub computes its key again. The other spelling
// here is a symbolic link, which every file system has (the spellings of a
// volume that ignores case are in TestRelayRootSpelling of internal/cli).
func TestStartPWD(t *testing.T) {
	for _, tt := range []struct {
		name string
		pwd  func(t *testing.T, root string) []string
	}{
		{"another folder", func(t *testing.T, _ string) []string {
			return []string{"PWD=" + t.TempDir()}
		}},
		{"another spelling of the root", func(t *testing.T, root string) []string {
			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(root, link); err != nil {
				t.Fatal(err)
			}
			return []string{"PWD=" + link}
		}},
		{"none", func(*testing.T, string) []string { return nil }},
		{"twice", func(t *testing.T, root string) []string {
			return []string{"PWD=" + root, "PWD=" + t.TempDir()}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, true)
			// The root of the relay has no symbolic links (types.go).
			f.root = evalSymlinks(t, f.root)
			base := f.env
			f.env = append(tt.pwd(t, f.root), base...)
			given := slices.Clone(f.env)
			s, stderr := f.starter()
			if _, err := s.start(f.ctx, false); err != nil {
				t.Fatalf("start: %v\n%s", err, stderr)
			}
			starts := f.starts()
			if len(starts) != 1 {
				t.Fatalf("starts = %d, want 1", len(starts))
			}
			r := starts[0]
			var pwd, rest []string
			for _, kv := range r.Env {
				if strings.HasPrefix(kv, "PWD=") {
					pwd = append(pwd, kv)
				} else {
					rest = append(rest, kv)
				}
			}
			if want := []string{"PWD=" + f.root}; !slices.Equal(pwd, want) {
				t.Errorf("PWD of the hub = %q, want %q", pwd, want)
			}
			if !slices.Equal(rest, base) {
				t.Errorf("the rest of the hub's environment = %q, want %q", rest, base)
			}
			if r.Dir != f.root {
				t.Errorf("os.Getwd in the hub = %q, want the root as the relay has it, %q", r.Dir, f.root)
			}
			if !slices.Equal(f.env, given) {
				t.Errorf("Options.Env was changed: %q, want %q", f.env, given)
			}
		})
	}
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestStartFallback: when hub.sock does not fit, the relay chooses the
// socket below TMPDIR and records it; the next relay reads the record.
func TestStartFallback(t *testing.T) {
	f := newFixture(t, false)
	s, stderr := f.starter()
	path, err := s.start(f.ctx, false)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, stderr)
	}
	// The name is 16 hexadecimal digits of a hash of the state directory
	// (internal/state tests the exact name): not the key.
	wantDir := filepath.Join(f.tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
	name := filepath.Base(path)
	digits, isSock := strings.CutSuffix(name, ".sock")
	_, hexErr := hex.DecodeString(digits)
	if filepath.Dir(path) != wantDir || !isSock || len(digits) != 16 || hexErr != nil || digits != strings.ToLower(digits) || digits == f.dir.Key {
		t.Fatalf("path = %q, want <16 hexadecimal digits>.sock (not the key's) in %q", path, wantDir)
	}
	if recorded, ok, err := f.dir.SocketPath(hub.SocketPathLimit()); err != nil || !ok || recorded != path {
		t.Fatalf("SocketPath = %q, %v, %v; want the recorded %q", recorded, ok, err, path)
	}
	s2, _ := f.starter()
	if path2, err := s2.start(f.ctx, false); err != nil || path2 != path {
		t.Fatalf("second relay: %q, %v", path2, err)
	}
	if n := len(f.starts()); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

// TestStartRereadsRecord: a relay that waits reads socket-path on every
// round: the record written after it began to wait leads it to the hub.
func TestStartRereadsRecord(t *testing.T) {
	f := newFixture(t, false)
	lock := f.takeLock()
	defer func() { _ = lock.Close() }()
	s, stderr := f.starter()
	ch := f.run(f.ctx, s, false)
	stderr.waitFor(t, `waiting for the hub for "srv" that another session is starting`)

	path, err := f.dir.ChooseFallbackSocket(f.env, hub.SocketPathLimit())
	if err != nil {
		t.Fatal(err)
	}
	serveHealth(t, path, http.StatusOK, hub.Health{Status: hub.HealthOK, Key: f.dir.Key})
	r := await(t, ch)
	if r.err != nil || r.path != path {
		t.Fatalf("start = %q, %v; want %q", r.path, r.err, path)
	}
	if n := len(f.starts()); n != 0 {
		t.Fatalf("starts = %d, want 0", n)
	}
}

// TestStartOtherKey: a hub of another key, or one without a key, on the
// socket stops the relay with KindPrecondition; the socket stays.
func TestStartOtherKey(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		key    string
	}{
		{"200", http.StatusOK, "0123456789abcdef"},
		{"503", http.StatusServiceUnavailable, "0123456789abcdef"},
		{"nokey", http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, true)
			serveHealth(t, f.ownSocket(), tc.status, hub.Health{Status: hub.HealthOK, Key: tc.key})
			s, _ := f.starter()
			_, err := s.start(f.ctx, false)
			requireKind(t, err, KindPrecondition)
			if !strings.Contains(err.Error(), f.ownSocket()) {
				t.Errorf("error %q does not name the socket", err)
			}
			if !isSocket(f.ownSocket()) {
				t.Error("the socket was removed")
			}
			if n := len(f.starts()); n != 0 || !f.lockFree() {
				t.Errorf("starts = %d, lock free %v; want 0 and free", n, f.lockFree())
			}
		})
	}
}

// TestStartStaleSocket: with the lock free, a socket left by a hub that is
// gone is removed before the start (§5.6).
func TestStartStaleSocket(t *testing.T) {
	f := newFixture(t, true)
	staleSocket(t, f.ownSocket())
	s, stderr := f.starter()
	if _, err := s.start(f.ctx, false); err != nil {
		t.Fatalf("start: %v\n%s", err, stderr)
	}
}

// TestStartHubEnds: a hub of the relay that ends before it is ready
// (§5.7): the record, the kind, the socket and the lock.
func TestStartHubEnds(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		docker bool
		kind   Kind
		what   string
		text   string
	}{
		{"exit1", []string{"-role-mode", "exit", "-role-exit", "1"}, false, KindPrecondition, "exit 1", "did not start (exit status 1)"},
		{"exit0", []string{"-role-mode", "exit", "-role-exit", "0"}, false, KindStart, "exit 0", "failed before it was ready (exit status 0); its upstream process may be left"},
		{"exit2", []string{"-role-mode", "exit", "-role-exit", "2"}, true, KindStart, "exit 2", "(exit status 2); its container may be left (docker ps --filter label=mcp-repo-relay.key="},
		{"exit3", []string{"-role-mode", "exit", "-role-exit", "3"}, false, KindStart, "exit 3", "(exit status 3)"},
		{"signal", []string{"-role-mode", "signal"}, false, KindStart, "signal", "(ended by a signal)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, true)
			// The role leaves a dead socket, which the relay must remove.
			s, stderr := f.starter(append([]string{"-role-leave-socket"}, tc.args...)...)
			if tc.docker {
				s.o.Kind = config.KindDocker
			}
			_, err := s.start(f.ctx, false)
			requireKind(t, err, tc.kind)
			if !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error = %q, want %q in it", err, tc.text)
			}
			if what := f.record(); what != tc.what {
				t.Errorf("record = %q, want %q", what, tc.what)
			}
			if !f.lockFree() {
				t.Error("the lock is held after the failure")
			}
			if _, err := os.Lstat(f.ownSocket()); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("socket after the failure: %v", err)
			}
			if want := fmt.Sprintf("%sthe log of the hub: %q\n", prefix, f.dir.LogPath()); !strings.HasSuffix(stderr.String(), want) {
				t.Errorf("stderr does not end with the path of hub.log:\n%s", stderr)
			}
		})
	}
}

// TestStartLogCopy: after a failed start, the relay copies from hub.log the
// lines of this start that the hub wrote about problems, and nothing else
// (§5.7): not the upstream's output in level=INFO lines even when it holds
// "level=ERROR" and a token, not the lines of an earlier start.
func TestStartLogCopy(t *testing.T) {
	f := newFixture(t, true)
	if err := os.WriteFile(f.dir.LogPath(), []byte("time=t0 level=ERROR msg=\"an earlier start\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`time=t1 level=INFO msg="hub is starting"`,
		`time=t1 level=INFO msg="upstream output" line="x level=ERROR y github_pat_dummy_token_value"`,
		`time=t1 level=WARN msg="a warning"`,
		`time=t1 level=ERROR msg="reading a secret failed"`,
		`mcp-repo-relay: hub: reading a secret failed`,
		`panic: level=ERROR`,
		`goroutine 1 [running]:`,
		`time=t1 level=ERROR msg="` + strings.Repeat("x", maxCopiedBytes+1) + `"`,
		`time=t1 level=ERROR msg="the last line"`,
	}
	logFile := filepath.Join(f.roleDir, "log")
	if err := os.WriteFile(logFile, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, stderr := f.starter("-role-mode", "exit", "-role-exit", "2", "-role-log", logFile)
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindStart)

	want := prefix + `starting the hub for "srv"; 1Password may ask for approval (waiting up to 120s)` + "\n" +
		prefix + "the warnings and errors of the hub:\n" +
		lines[2] + "\n" + lines[3] + "\n" + lines[4] + "\n" + lines[8] + "\n" +
		fmt.Sprintf("%sthe log of the hub: %q\n", prefix, f.dir.LogPath())
	if stderr.String() != want {
		t.Fatalf("stderr =\n%s\nwant\n%s", stderr, want)
	}
	if strings.Contains(stderr.String()+err.Error(), "github_pat_dummy") {
		t.Fatal("the token reached the relay's output")
	}
}

// TestHubLogLines: what is kept when more lines qualify than fit: the last
// ones, by count and by bytes; a line longer than the limit is skipped; a
// last line without a line break counts.
func TestHubLogLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.log")
	var end int64
	write := func(head string, lines []string, tail string) int64 {
		t.Helper()
		data := head + strings.Join(lines, "\n") + tail
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		end = int64(len(data))
		return int64(len(head))
	}
	numbered := func(n, size int) []string {
		var out []string
		for i := range n {
			line := fmt.Sprintf("time=t level=ERROR msg=n%02d", i)
			out = append(out, line+strings.Repeat("x", max(size-len(line), 0)))
		}
		return out
	}

	all := numbered(60, 0)
	offset := write("time=t level=ERROR msg=before\n", all, "\n")
	got, err := hubLogLines(path, offset, end)
	if err != nil || !slices.Equal(got, all[10:]) {
		t.Fatalf("60 lines: %v, %q; want the last 50", err, got)
	}

	big := numbered(20, 1000)
	write("", big, "\n")
	got, _ = hubLogLines(path, 0, end)
	if !slices.Equal(got, big[4:]) {
		t.Fatalf("20 lines of 1000 bytes: kept %d, want the last 16", len(got))
	}

	first, last := "time=t level=WARN msg=first", "time=t level=WARN msg=last"
	long := "time=t level=ERROR msg=" + strings.Repeat("y", maxCopiedBytes)
	write("", []string{first, long, last}, "")
	got, _ = hubLogLines(path, 0, end)
	if !slices.Equal(got, []string{first, last}) {
		t.Fatalf("long line: %q", got)
	}

	// A line of exactly the limit does not fit with its line break: it is
	// skipped, and the lines kept before stay.
	exact := "time=t level=ERROR msg=" + strings.Repeat("z", maxCopiedBytes-len("time=t level=ERROR msg="))
	write("", []string{first, exact, last}, "\n")
	got, _ = hubLogLines(path, 0, end)
	if !slices.Equal(got, []string{first, last}) {
		t.Fatalf("line of exactly %d bytes: kept %d lines, want the two short ones", maxCopiedBytes, len(got))
	}

	// Only the range of this start: what was written after its end (by a
	// hub that started later) is not read.
	write("", []string{first}, "\n")
	stop := end
	if err := appendFile(path, []byte(last+"\n")); err != nil {
		t.Fatal(err)
	}
	got, _ = hubLogLines(path, 0, stop)
	if !slices.Equal(got, []string{first}) {
		t.Fatalf("range: %q; want only the line before the end", got)
	}
}

// returnsWithoutWriter runs f, which may open fifo, and returns its error.
// When f has not returned within 10 seconds, it lets a blocked open finish
// (it opens fifo for writing) and fails the test. The time is a guard
// against a hang only.
func returnsWithoutWriter(t *testing.T, fifo string, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		if w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
		select {
		case err := <-done:
			t.Fatalf("blocked on a FIFO without a writer (it returned %v after the writer came)", err)
		case <-time.After(10 * time.Second):
			t.Fatal("blocked on a FIFO without a writer, and still blocked after a writer came")
		}
		return nil
	}
}

// TestHubLogLinesPrivate: hub.log is read with state.OpenPrivate
// (docs/dev/design/m3-lifecycle/ §9.2): a link, a log that the group or others
// may read, and a FIFO are errors, and nothing of them is copied.
func TestHubLogLinesPrivate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	line := "time=t level=ERROR msg=private"
	plain := filepath.Join(dir, "plain.log")
	if err := os.WriteFile(plain, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := hubLogLines(plain, 0, int64(len(line)+1)); err != nil || !slices.Equal(got, []string{line}) {
		t.Fatalf("hubLogLines = %q, %v; want the line", got, err)
	}
	link := filepath.Join(dir, "link.log")
	if err := os.Symlink(plain, link); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(dir, "open.log")
	if err := os.WriteFile(open, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o604); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo.log")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, open, fifo} {
		var got []string
		err := returnsWithoutWriter(t, fifo, func() error {
			var err error
			got, err = hubLogLines(path, 0, int64(len(line)+1))
			return err
		})
		if err == nil || len(got) != 0 {
			t.Errorf("hubLogLines(%s) = %q, %v; want no lines and an error", filepath.Base(path), got, err)
		}
	}
}

// TestStartTimeout: the hub of the relay does not become ready in time: one
// SIGTERM, the record "timeout", KindStart, and the hub's end on stderr.
func TestStartTimeout(t *testing.T) {
	f := newFixture(t, true)
	s, stderr := f.starter("-role-mode", "hang")
	// The role must be up (its start recorded, SIGTERM caught) before the
	// budget runs out: a margin of seconds (§12.4).
	s.o.StartBudget = 3 * time.Second
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindStart)
	if !strings.Contains(err.Error(), "did not become ready within 3s") {
		t.Errorf("error = %q", err)
	}
	if what := f.record(); what != "timeout" {
		t.Errorf("record = %q, want timeout", what)
	}
	starts := f.starts()
	if len(starts) != 1 || !f.termed(starts[0].PID) {
		t.Fatalf("starts = %d; want one hub that got SIGTERM", len(starts))
	}
	if !strings.Contains(stderr.String(), prefix+"the hub ended after SIGTERM (exit status 0)\n") {
		t.Errorf("stderr:\n%s", stderr)
	}
	if !f.lockFree() {
		t.Error("the lock is held after the hub ended")
	}
}

// TestStartTimeoutHubStays: a hub that does not end within StopBudget after
// the SIGTERM keeps the lock and its socket; the relay records "timeout"
// and ends with KindStart.
func TestStartTimeoutHubStays(t *testing.T) {
	f := newFixture(t, true)
	s, stderr := f.starter("-role-mode", "hang", "-role-503", "-role-ignore-term")
	// A margin of seconds for the role to be up (§12.4); the StopBudget
	// bounds a wait for something that does not happen.
	s.o.StartBudget = 3 * time.Second
	s.o.StopBudget = 200 * time.Millisecond
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindStart)
	starts := f.starts()
	if len(starts) != 1 {
		t.Fatalf("starts = %d, want 1", len(starts))
	}
	defer f.stop(syscall.SIGKILL)
	if what := f.record(); what != "timeout" {
		t.Errorf("record = %q, want timeout", what)
	}
	if !f.termed(starts[0].PID) {
		t.Error("the hub got no SIGTERM")
	}
	if !isSocket(f.ownSocket()) {
		t.Error("the socket of the running hub was removed")
	}
	if f.lockFree() {
		t.Error("the lock is free while the hub runs")
	}
	if !strings.Contains(stderr.String(), "the hub has not ended 1s after SIGTERM") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

// TestStartTimeoutOther: the hub that another session starts does not
// become ready in time: KindStart, no signal, no record.
func TestStartTimeoutOther(t *testing.T) {
	f := newFixture(t, true)
	lock := f.takeLock()
	defer func() { _ = lock.Close() }()
	s, _ := f.starter()
	s.o.StartBudget = time.Second
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindStart)
	if want := fmt.Sprintf(`the hub for "srv" that another session is starting did not become ready within 1s; see %q`, f.dir.LogPath()); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if f.record() != "" || len(f.starts()) != 0 {
		t.Errorf("record %q, starts %d; want none", f.record(), len(f.starts()))
	}
}

// TestStartConfigWrite: the hub does not take the definition in time (the
// end of the wait), or ends before it took it (its exit code decides).
func TestStartConfigWrite(t *testing.T) {
	big := bytes.Repeat([]byte("#\n"), state.MaxConfigBytes/2)

	t.Run("deadline", func(t *testing.T) {
		f := newFixture(t, true)
		s, stderr := f.starter("-role-mode", "hang", "-role-no-stdin")
		s.o.Config = big
		// A margin of seconds for the role to be up (§12.4).
		s.configWriteLimit = 3 * time.Second
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if what := f.record(); what != "timeout" {
			t.Errorf("record = %q, want timeout", what)
		}
		if starts := f.starts(); len(starts) != 1 || !f.termed(starts[0].PID) {
			t.Error("the hub got no SIGTERM")
		}
		if !strings.Contains(stderr.String(), "the server definition could not be handed to the hub (not taken within 3s)") {
			t.Errorf("stderr:\n%s", stderr)
		}
	})

	t.Run("ended", func(t *testing.T) {
		f := newFixture(t, true)
		s, _ := f.starter("-role-mode", "exit", "-role-exit", "2", "-role-no-stdin")
		s.o.Config = big
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if what := f.record(); what != "exit 2" {
			t.Errorf("record = %q, want exit 2", what)
		}
	})

	t.Run("closed", func(t *testing.T) {
		// The hub closes its stdin and goes on to be ready: the definition
		// was not handed over (a broken pipe of a hub that runs), and the
		// ready answer of that hub is not taken.
		f := newFixture(t, true)
		s, stderr := f.starter("-role-close-stdin")
		s.o.Config = big
		// A margin of seconds for the role to be up (§12.4).
		s.configWriteLimit = 3 * time.Second
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if what := f.record(); what != "timeout" {
			t.Errorf("record = %q, want timeout", what)
		}
		if starts := f.starts(); len(starts) != 1 || !f.termed(starts[0].PID) {
			t.Error("the hub got no SIGTERM")
		}
		if !strings.Contains(stderr.String(), "the server definition could not be handed to the hub (it closed its stdin)") {
			t.Errorf("stderr:\n%s", stderr)
		}
	})
}

// TestStartShared: a relay that comes while another starts the hub waits,
// does not start one, and uses it.
func TestStartShared(t *testing.T) {
	f := newFixture(t, true)
	release := filepath.Join(f.roleDir, "release")
	a, _ := f.starter("-role-after", release)
	chA := f.run(f.ctx, a, false)
	f.waitStarts(1)
	b, stderrB := f.starter("-role-after", release)
	chB := f.run(f.ctx, b, false)
	stderrB.waitFor(t, `waiting for the hub for "srv" that another session is starting`)
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []startResult{await(t, chA), await(t, chB)} {
		if r.err != nil || r.path != f.ownSocket() {
			t.Fatalf("start = %q, %v", r.path, r.err)
		}
	}
	if n := len(f.starts()); n != 1 {
		t.Fatalf("starts = %d, want 1", n)
	}
}

// TestStartWaitersEnd: the start that a relay waited for fails; the relay
// does not start the hub again and ends as the record says (§5.8, B7 =
// F1): exit 1 is KindPrecondition, others KindStart.
func TestStartWaitersEnd(t *testing.T) {
	for _, tc := range []struct {
		code string
		kind Kind
	}{{"1", KindPrecondition}, {"2", KindStart}} {
		t.Run("exit"+tc.code, func(t *testing.T) {
			f := newFixture(t, true)
			release := filepath.Join(f.roleDir, "release")
			args := []string{"-role-mode", "exit", "-role-exit", tc.code, "-role-after", release}
			a, _ := f.starter(args...)
			chA := f.run(f.ctx, a, false)
			f.waitStarts(1)
			b, stderrB := f.starter(args...)
			chB := f.run(f.ctx, b, false)
			stderrB.waitFor(t, "that another session is starting")
			if err := os.WriteFile(release, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			requireKind(t, await(t, chA).err, tc.kind)
			rB := await(t, chB)
			requireKind(t, rB.err, tc.kind)
			if want := fmt.Sprintf("that another session started failed (exit status %s); see %q", tc.code, f.dir.LogPath()); !strings.Contains(rB.err.Error(), want) {
				t.Errorf("error = %q, want %q in it", rB.err, want)
			}
			if n := len(f.starts()); n != 1 {
				t.Fatalf("starts = %d, want 1: the relay that waited started the hub again", n)
			}
		})
	}
}

// TestStartCancel: when ctx is done while the relay waits for its hub, it
// returns without stopping the hub, which goes on and is used by the next
// relay.
func TestStartCancel(t *testing.T) {
	f := newFixture(t, true)
	release := filepath.Join(f.roleDir, "release")
	a, _ := f.starter("-role-after", release)
	ctx, cancel := context.WithCancel(f.ctx)
	chA := f.run(ctx, a, false)
	starts := f.waitStarts(1)
	cancel()
	if r := await(t, chA); !errors.Is(r.err, context.Canceled) {
		t.Fatalf("start after cancel = %v, want context.Canceled", r.err)
	}
	if f.lockFree() {
		t.Fatal("the lock is free: the hub must hold it")
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := f.starter()
	if path, err := b.start(f.ctx, false); err != nil || path != f.ownSocket() {
		t.Fatalf("next relay: %q, %v", path, err)
	}
	if n := len(f.starts()); n != 1 || f.termed(starts[0].PID) || f.record() != "" {
		t.Fatalf("starts = %d, SIGTERM %v, record %q; want 1, none, none", n, f.termed(starts[0].PID), f.record())
	}
}

// TestStartAllow: the hook for Q5b (§13.3 Q4).
func TestStartAllow(t *testing.T) {
	t.Run("deny", func(t *testing.T) {
		f := newFixture(t, true)
		staleSocket(t, f.ownSocket())
		s, _ := f.starter()
		deny := &Error{Kind: KindLost, Err: errors.New("denied")}
		var calls []bool
		held := false
		s.allowStart = func(respawn bool) *Error {
			calls = append(calls, respawn)
			held = !f.lockFree()
			return deny
		}
		_, err := s.start(f.ctx, true)
		var e *Error
		if !errors.As(err, &e) || e != deny {
			t.Fatalf("err = %v, want the hook's error", err)
		}
		if !slices.Equal(calls, []bool{true}) || !held {
			t.Fatalf("calls = %v, lock held in the hook %v; want [true] and held", calls, held)
		}
		if n := len(f.starts()); n != 0 || f.record() != "" || !isSocket(f.ownSocket()) || !f.lockFree() {
			t.Fatalf("starts = %d, record %q, socket kept %v, lock free %v; want 0, none, kept, free",
				n, f.record(), isSocket(f.ownSocket()), f.lockFree())
		}
	})

	t.Run("allow", func(t *testing.T) {
		f := newFixture(t, true)
		staleSocket(t, f.ownSocket())
		s, _ := f.starter()
		var calls []bool
		s.allowStart = func(respawn bool) *Error {
			calls = append(calls, respawn)
			return nil
		}
		if _, err := s.start(f.ctx, false); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(calls, []bool{false}) || len(f.starts()) != 1 {
			t.Fatalf("calls = %v, starts = %d; want [false] and 1", calls, len(f.starts()))
		}
	})

	t.Run("expired", func(t *testing.T) {
		// The deadline passes during the look with the lock held: the hook
		// is not asked, and nothing is started.
		f := newFixture(t, true)
		s, _ := f.starter()
		c := newTestClock()
		s.now = c.now
		t0 := c.now()
		looks, calls := 0, 0
		s.health = func(context.Context, string, string, time.Duration) (health, bool) {
			looks++
			if looks == 2 {
				c.set(t0.Add(s.o.StartBudget))
			}
			return healthWait, false
		}
		s.allowStart = func(bool) *Error {
			calls++
			return nil
		}
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if looks != 2 || calls != 0 || len(f.starts()) != 0 || !f.lockFree() {
			t.Fatalf("looks = %d, calls = %d, starts = %d, lock free %v; want 2, 0, 0, free", looks, calls, len(f.starts()), f.lockFree())
		}
	})

	t.Run("afterfailure", func(t *testing.T) {
		f := newFixture(t, true)
		lock := f.takeLock()
		s, stderr := f.starter()
		calls := 0
		s.allowStart = func(bool) *Error {
			calls++
			return nil
		}
		ch := f.run(f.ctx, s, false)
		stderr.waitFor(t, "that another session is starting")
		if err := f.dir.MarkStartFailed("exit 2"); err != nil {
			t.Fatal(err)
		}
		_ = lock.Close()
		requireKind(t, await(t, ch).err, KindStart)
		if calls != 0 || len(f.starts()) != 0 {
			t.Fatalf("calls = %d, starts = %d; want 0 and 0", calls, len(f.starts()))
		}
	})
}

// TestStartAfterNewSuccess: a start fails while a relay waits, and a new
// holder takes the lock over without a gap and starts a hub that becomes
// ready. The relay that waited connects to that hub without seeing the
// record (§5.8, "分かっている場合") and starts nothing.
func TestStartAfterNewSuccess(t *testing.T) {
	f := newFixture(t, true)
	lock := f.takeLock()
	w, stderr := f.starter()
	ch := f.run(f.ctx, w, false)
	stderr.waitFor(t, "that another session is starting")
	if err := f.dir.MarkStartFailed("exit 2"); err != nil {
		t.Fatal(err)
	}

	f.startByHand([]*os.File{lock.File()}, "--name", testName, "--key", f.dir.Key, "--socket", f.ownSocket(), "--lock-fd", "3")
	_ = lock.Close()

	r := await(t, ch)
	if r.err != nil || r.path != f.ownSocket() {
		t.Fatalf("start = %q, %v", r.path, r.err)
	}
	if n := len(f.starts()); n != 1 {
		t.Fatalf("starts = %d, want 1 (the new holder's)", n)
	}
}

// TestStartBadRecord: a record of a failed start that cannot be read stops
// the relay (KindPrecondition), without a start; the error names the
// record, not what it holds.
func TestStartBadRecord(t *testing.T) {
	f := newFixture(t, true)
	record := filepath.Join(f.dir.Path, "start-failed")
	if err := os.WriteFile(record, []byte("garbage\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := f.starter()
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindPrecondition)
	if !strings.Contains(err.Error(), record) || strings.Contains(err.Error(), "garbage") {
		t.Errorf("error = %q", err)
	}
	if n := len(f.starts()); n != 0 || !f.lockFree() {
		t.Fatalf("starts = %d, lock free %v", n, f.lockFree())
	}
}

// TestStartCannotRun: a hub command that cannot be run is KindPrecondition,
// without a record.
func TestStartCannotRun(t *testing.T) {
	f := newFixture(t, true)
	s, _ := f.starter()
	s.o.HubCommand = []string{filepath.Join(t.TempDir(), "missing")}
	_, err := s.start(f.ctx, false)
	requireKind(t, err, KindPrecondition)
	if !strings.Contains(err.Error(), "cannot start the hub") {
		t.Errorf("error = %q", err)
	}
	if f.record() != "" || !f.lockFree() {
		t.Fatalf("record %q, lock free %v; want none and free", f.record(), f.lockFree())
	}
}

// TestStartOptions: Options that the cli must not pass do nothing.
func TestStartOptions(t *testing.T) {
	for name, change := range map[string]func(*Options){
		"dir":         func(o *Options) { o.Dir = nil },
		"config":      func(o *Options) { o.Config = nil },
		"startbudget": func(o *Options) { o.StartBudget = 0 },
		"stopbudget":  func(o *Options) { o.StopBudget = -time.Second },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, true)
			s, _ := f.starter()
			change(&s.o)
			_, err := s.start(f.ctx, false)
			requireKind(t, err, KindPrecondition)
			if _, err := os.Lstat(f.dir.LogPath()); !errors.Is(err, fs.ErrNotExist) || len(f.starts()) != 0 {
				t.Fatalf("something was done: hub.log %v, starts %d", err, len(f.starts()))
			}
		})
	}
}

// unrecordedFallback returns the fallback socket path that the state
// directory of f chooses, with no socket-path record left behind: a relay
// of f then chooses this path again, and looks at it after the choice.
func unrecordedFallback(t *testing.T, f *fixture) string {
	t.Helper()
	path, err := f.dir.ChooseFallbackSocket(f.env, hub.SocketPathLimit())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.dir.Path, "socket-path")); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := f.dir.SocketPath(hub.SocketPathLimit()); got != "" || ok || err != nil {
		t.Fatalf("SocketPath = %q, %v, %v; want no record", got, ok, err)
	}
	return path
}

// TestStartFallbackTaken: something already answers on the fallback socket
// that the state directory chooses, with no record of it (a hub started by
// hand on that path, say). The relay reads it as the known path (§5.5,
// §5.6): a usable hub of the key is used at once, and a hub of another key
// stops the relay with KindPrecondition. Either way nothing is removed or
// started, the lock is released, and the body of the answer stays out of
// the relay's output. (Something that is neither, such as a socket that
// does not answer, is TestStartSilentSocket/fallback.)
func TestStartFallbackTaken(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		h      hub.Health
		same   bool
	}{
		{"200same", http.StatusOK, hub.Health{Status: hub.HealthOK}, true},
		{"503other", http.StatusServiceUnavailable, hub.Health{Status: hub.HealthStopping, Key: "0123456789abcdef"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, false)
			path := unrecordedFallback(t, f)
			h := tc.h
			h.Name = "body-marker"
			if tc.same {
				h.Key = f.dir.Key
			}
			serveHealth(t, path, tc.status, h)

			s, stderr := f.starter()
			got, err := s.start(f.ctx, false)
			if tc.same {
				if err != nil || got != path {
					t.Fatalf("start = %q, %v; want %q (the hub that answers)", got, err, path)
				}
			} else {
				// otherKeyError.
				requireKind(t, err, KindPrecondition)
				for _, want := range []string{path, "another hub"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q has no %q", err, want)
					}
				}
			}
			out := stderr.String()
			if err != nil {
				out += err.Error()
			}
			if strings.Contains(out, "body-marker") {
				t.Error("the body of the answer reached the relay's output")
			}
			if !isSocket(path) {
				t.Error("the socket that answers was removed")
			}
			if n := len(f.starts()); n != 0 || !f.lockFree() {
				t.Errorf("starts = %d, lock free %v; want 0 and free", n, f.lockFree())
			}
		})
	}
}

// TestStartEndedSocketAnswers: something else comes to answer on the socket
// while the hub of the relay starts. The relay waits on (the answer of
// another key is not its hub's), and when its hub ends it records the end
// and leaves the socket that answers (§5.6, §5.7).
func TestStartEndedSocketAnswers(t *testing.T) {
	for name, listen := range map[string]func(t *testing.T, path string){
		"otherkey": func(t *testing.T, path string) {
			serveHealth(t, path, http.StatusOK, hub.Health{Status: hub.HealthOK, Key: "0123456789abcdef"})
		},
		// Something that takes the connection and does not answer is there
		// too: only a socket that refuses the connection is stale.
		"silent": silentSocket,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, true)
			release := filepath.Join(f.roleDir, "release")
			s, stderr := f.starter("-role-mode", "exit", "-role-exit", "2", "-role-after", release)
			ch := f.run(f.ctx, s, false)
			f.waitStarts(1)
			listen(t, f.ownSocket())
			if err := os.WriteFile(release, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			requireKind(t, await(t, ch).err, KindStart)
			if what := f.record(); what != "exit 2" {
				t.Errorf("record = %q, want exit 2", what)
			}
			if !isSocket(f.ownSocket()) {
				t.Error("the socket that answers was removed")
			}
			if !strings.Contains(stderr.String(), "something else answers on the socket") {
				t.Errorf("stderr:\n%s", stderr)
			}
		})
	}
}

// TestStartSilentSocket: with the lock free, a socket that takes the
// connection but gives no answer (a hub started by hand that is slow to
// answer) is not stale: the relay removes nothing, starts nothing,
// releases the lock and stops with KindPrecondition (§5.6). Only a refused
// connection, or no socket, counts as nobody there.
func TestStartSilentSocket(t *testing.T) {
	check := func(t *testing.T, f *fixture, path string, err error) {
		t.Helper()
		requireKind(t, err, KindPrecondition)
		if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "XDG_STATE_HOME") {
			t.Errorf("error = %q", err)
		}
		if !isSocket(path) {
			t.Error("the socket was removed")
		}
		if n := len(f.starts()); n != 0 || !f.lockFree() {
			t.Errorf("starts = %d, lock free %v; want 0 and free", n, f.lockFree())
		}
	}

	t.Run("own", func(t *testing.T) {
		f := newFixture(t, true)
		silentSocket(t, f.ownSocket())
		s, _ := f.starter()
		_, err := s.start(f.ctx, false)
		check(t, f, f.ownSocket(), err)
	})

	t.Run("fallback", func(t *testing.T) {
		f := newFixture(t, false)
		path := unrecordedFallback(t, f)
		silentSocket(t, path)
		s, _ := f.starter()
		_, err := s.start(f.ctx, false)
		check(t, f, path, err)
	})
}

// TestStartBeforeSpawn: ctx is done, or the deadline passes, after the last
// checks of the steps under the lock (here: while the relay writes its
// "starting" line, as a stderr that blocks would). The relay looks again
// right before the start of the hub: nothing is started, the lock is
// released, and no record is written.
func TestStartBeforeSpawn(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		f := newFixture(t, true)
		s, _ := f.starter()
		ctx, cancel := context.WithCancel(f.ctx)
		defer cancel()
		s.o.Stderr = writeHook(func(p []byte) {
			if bytes.Contains(p, []byte("starting the hub")) {
				cancel()
			}
		})
		if _, err := s.start(ctx, false); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if n := len(f.tracked()); n != 0 || f.record() != "" || !f.lockFree() {
			t.Fatalf("hubs started = %d, record %q, lock free %v; want 0, none, free", n, f.record(), f.lockFree())
		}
	})

	t.Run("deadline", func(t *testing.T) {
		f := newFixture(t, true)
		s, _ := f.starter()
		c := newTestClock()
		s.now = c.now
		t0 := c.now()
		s.o.Stderr = writeHook(func(p []byte) {
			if bytes.Contains(p, []byte("starting the hub")) {
				c.set(t0.Add(s.o.StartBudget))
			}
		})
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if n := len(f.tracked()); n != 0 || f.record() != "" || !f.lockFree() {
			t.Fatalf("hubs started = %d, record %q, lock free %v; want 0, none, free", n, f.record(), f.lockFree())
		}
	})
}

// TestStartCancelInHealth: ctx is done while the relay looks at the health
// (§5.5): it returns ctx.Err() on the return of the look, before it takes the
// lock (the first look) or before it removes a stale socket and starts the
// hub (the look with the lock held).
func TestStartCancelInHealth(t *testing.T) {
	for _, call := range []int{1, 2} {
		t.Run(strconv.Itoa(call), func(t *testing.T) {
			f := newFixture(t, true)
			staleSocket(t, f.ownSocket())
			s, _ := f.starter()
			ctx, cancel := context.WithCancel(f.ctx)
			defer cancel()
			calls := 0
			s.health = func(context.Context, string, string, time.Duration) (health, bool) {
				calls++
				if calls == call {
					cancel()
				}
				return healthWait, false
			}
			_, err := s.start(ctx, false)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			if n := len(f.starts()); calls != call || n != 0 || !isSocket(f.ownSocket()) || !f.lockFree() {
				t.Fatalf("looks = %d, starts = %d, socket kept %v, lock free %v; want %d, 0, kept, free",
					calls, n, isSocket(f.ownSocket()), f.lockFree(), call)
			}
		})
	}
}

// TestStartCancelInWrite: ctx is done while the relay writes the definition
// to a hub that does not take it. On the return of the write, the relay
// returns ctx.Err() without stopping the hub (no SIGTERM, no record); the hub
// keeps the lock.
func TestStartCancelInWrite(t *testing.T) {
	f := newFixture(t, true)
	s, stderr := f.starter("-role-mode", "hang", "-role-no-stdin")
	s.o.Config = bytes.Repeat([]byte("#\n"), state.MaxConfigBytes/2)
	s.configWriteLimit = time.Second
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	// Done right after the start of the hub, before the write.
	s.spawned = func(p *os.Process, done <-chan struct{}) {
		f.track(p, done)
		cancel()
	}
	_, err := s.start(ctx, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	starts := f.waitStarts(1)
	if f.termed(starts[0].PID) || f.record() != "" || f.lockFree() {
		t.Fatalf("SIGTERM %v, record %q, lock free %v; want none, none, held by the hub",
			f.termed(starts[0].PID), f.record(), f.lockFree())
	}
	// ctx is looked at on the return of the write, before the failure of
	// the write is handled (not only right before the SIGTERM).
	if strings.Contains(stderr.String(), "could not be handed") {
		t.Errorf("the failed write was handled after the cancel:\n%s", stderr)
	}
}

// TestStartCancelBeforeTerm: when ctx is done by the time the relay would
// stop its hub that did not become ready in time, it sends no SIGTERM,
// writes no record, and returns ctx.Err(); the hub keeps the lock.
func TestStartCancelBeforeTerm(t *testing.T) {
	f := newFixture(t, true)
	s, stderr := f.starter("-role-mode", "hang")
	lock := f.takeLock()
	h, err := s.spawn(f.ctx, time.Now().Add(time.Hour), lock, f.ownSocket())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeConfig(h); err != nil {
		t.Fatal(err)
	}
	starts := f.waitStarts(1)
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if err := s.timedOut(ctx, h, stderr); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if f.termed(starts[0].PID) || f.record() != "" || f.lockFree() {
		t.Fatalf("SIGTERM %v, record %q, lock free %v; want none, none, held by the hub",
			f.termed(starts[0].PID), f.record(), f.lockFree())
	}
}

// TestStartInheritedFD: a descriptor that the process of the relay holds
// without close-on-exec does not reach the hub (§5.3): the read end of a pipe
// sees EOF once the test closes the write end, while the hub runs.
func TestStartInheritedFD(t *testing.T) {
	f := newFixture(t, true)
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(p[0])
	if err := syscall.SetNonblock(p[0], true); err != nil {
		t.Fatal(err)
	}
	r := os.NewFile(uintptr(p[0]), "pipe")
	defer func() { _ = r.Close() }()
	writeEnd := p[1]
	defer func() {
		if writeEnd >= 0 {
			_ = syscall.Close(writeEnd)
		}
	}()

	s, stderr := f.starter()
	if _, err := s.start(f.ctx, false); err != nil {
		t.Fatalf("start: %v\n%s", err, stderr)
	}
	if err := syscall.Close(writeEnd); err != nil {
		t.Fatal(err)
	}
	writeEnd = -1
	if err := r.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("read = %d, %v; want EOF (the hub holds the write end)", n, err)
	}
	if f.lockFree() {
		t.Fatal("the lock is free: the hub does not run")
	}
}

// TestCloseOnExecWhileClosing: closeOnExec does not fail when other
// goroutines open and close descriptors while it lists them (the bridge and
// the hub's connections do so while a hub is started). On darwin, the
// entries of /dev/fd have no type, and a stat of each entry fails with EBADF
// for one closed in between; the list takes the names only. The calls are
// counted, not timed.
func TestCloseOnExecWhileClosing(t *testing.T) {
	const (
		workers = 8
		calls   = 2000
	)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if file, err := os.Open(os.DevNull); err == nil {
					_ = file.Close()
				}
			}
		})
	}
	failed := 0
	var first error
	for range calls {
		if err := closeOnExec(); err != nil {
			if failed == 0 {
				first = err
			}
			failed++
		}
	}
	close(stop)
	wg.Wait()
	if failed > 0 {
		t.Errorf("closeOnExec failed %d of %d times; the first: %v", failed, calls, first)
	}
}

// TestStartDeadline: the deadline of the wait, by the clock of the relay
// and not by timing (§5.5). A lock freed just before the deadline is taken
// and the hub started; one freed just after it is not (no start after the
// deadline). A usable answer of the own hub that comes after the deadline is
// not taken. A look is bounded by the time left.
func TestStartDeadline(t *testing.T) {
	setup := func(t *testing.T, roleArgs ...string) (*fixture, *starter, *stderrBuffer, *testClock, time.Time) {
		f := newFixture(t, true)
		s, stderr := f.starter(roleArgs...)
		c := newTestClock()
		s.now = c.now
		return f, s, stderr, c, c.now()
	}

	for _, tc := range []struct {
		name  string
		after time.Duration
		ok    bool
	}{
		{"lockbefore", -time.Nanosecond, true},
		{"lockafter", time.Nanosecond, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, s, stderr, c, t0 := setup(t)
			lock := f.takeLock()
			t.Cleanup(func() { _ = lock.Close() })
			budget := s.o.StartBudget
			var free, freed atomic.Bool
			var looksAfter atomic.Int32
			s.health = func(ctx context.Context, path, key string, timeout time.Duration) (health, bool) {
				if free.CompareAndSwap(true, false) {
					// Within one round: the clock moves and the lock is
					// freed between the look and the try of the lock.
					c.set(t0.Add(budget + tc.after))
					_ = lock.Close()
					freed.Store(true)
					return healthWait, false
				}
				if freed.Load() {
					looksAfter.Add(1)
				}
				return checkHealth(ctx, path, key, timeout)
			}
			ch := f.run(f.ctx, s, false)
			stderr.waitFor(t, "that another session is starting")
			free.Store(true)
			r := await(t, ch)
			// No look after the one that freed the lock: a look with the
			// lock held would mean that the relay took the lock.
			if n := looksAfter.Load(); !tc.ok && n != 0 {
				t.Errorf("looks after the lock was freed = %d, want 0 (the lock was taken)", n)
			}
			if tc.ok {
				if r.err != nil || r.path != f.ownSocket() || len(f.starts()) != 1 {
					t.Fatalf("start = %q, %v, starts %d; want the own socket and 1", r.path, r.err, len(f.starts()))
				}
				return
			}
			requireKind(t, r.err, KindStart)
			if !strings.Contains(r.err.Error(), "that another session is starting did not become ready") {
				t.Errorf("error = %q", r.err)
			}
			if n := len(f.starts()); n != 0 || f.record() != "" {
				t.Fatalf("starts = %d, record %q; want 0 and none", n, f.record())
			}
		})
	}

	t.Run("readyacross", func(t *testing.T) {
		// A look begun before the deadline answers usable after it: the
		// answer is used (the deadline is when the wait stops; it does not
		// throw away an answer that came).
		f, s, stderr, c, t0 := setup(t)
		budget := s.o.StartBudget
		s.health = func(ctx context.Context, path, key string, timeout time.Duration) (health, bool) {
			h, present := checkHealth(ctx, path, key, timeout)
			if h == healthUsable && len(f.tracked()) > 0 {
				// The own hub's answer comes after its deadline.
				c.set(t0.Add(budget + time.Nanosecond))
			}
			return h, present
		}
		path, err := s.start(f.ctx, false)
		if err != nil || path != f.ownSocket() {
			t.Fatalf("start = %q, %v; want the own socket\n%s", path, err, stderr)
		}
		starts := f.starts()
		if len(starts) != 1 || f.termed(starts[0].PID) || f.record() != "" {
			t.Fatalf("starts = %d, record %q; want one hub without SIGTERM, and no record", len(starts), f.record())
		}
	})

	t.Run("bounded", func(t *testing.T) {
		f, s, _, c, t0 := setup(t)
		lock := f.takeLock()
		t.Cleanup(func() { _ = lock.Close() })
		budget := s.o.StartBudget
		var timeouts []time.Duration
		s.health = func(_ context.Context, _, _ string, timeout time.Duration) (health, bool) {
			timeouts = append(timeouts, timeout)
			switch len(timeouts) {
			case 1:
				c.set(t0.Add(budget - 250*time.Millisecond))
			case 2:
				c.set(t0.Add(budget + time.Nanosecond))
			}
			return healthWait, false
		}
		_, err := s.start(f.ctx, false)
		requireKind(t, err, KindStart)
		if !slices.Equal(timeouts, []time.Duration{healthTimeout, 250 * time.Millisecond}) {
			t.Fatalf("timeouts of the looks = %v, want [%v 250ms]", timeouts, healthTimeout)
		}
	})
}

// TestCheckHealth: one look at the health judges the first response: a
// redirect is not followed, and a body over the limit is not used even when
// its head is a usable answer.
func TestCheckHealth(t *testing.T) {
	const key = "0123456789abcdef"
	usable, err := json.Marshal(hub.Health{Status: hub.HealthOK, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	padded := func(n int) []byte {
		return append(slices.Clone(usable), bytes.Repeat([]byte(" "), n-len(usable))...)
	}
	body := func(data []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }
	}
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		want    health
	}{
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == hub.HealthPath {
				http.Redirect(w, r, "/ok", http.StatusFound)
				return
			}
			_, _ = w.Write(usable)
		}, healthWait},
		{"limit", body(padded(maxHealthBody)), healthUsable},
		{"overlimit", body(padded(maxHealthBody + 1)), healthWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(socketDir(t, "s", len("/h.sock")), "h.sock")
			serveHTTP(t, path, tc.handler)
			if h, answered := checkHealth(context.Background(), path, key, waitLimit); h != tc.want || !answered {
				t.Fatalf("checkHealth = %d, %v; want %d, true", h, answered, tc.want)
			}
		})
	}
}
