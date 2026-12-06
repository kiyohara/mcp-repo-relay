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
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the start of the hub (docs/design/m2-relay.md §5, §12.3 "relay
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
}

// newFixture makes a state directory whose hub.sock fits into the socket
// path limit (fits) or not (the fallback below TMPDIR is used then).
func newFixture(t *testing.T, fits bool) *fixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, exe: exe, root: t.TempDir(), roleDir: t.TempDir(), tmp: shortDir(t)}
	limit := hub.SocketPathLimit()
	var home string
	if fits {
		home = shortDir(t)
	} else {
		// <home>/mcp-repo-relay/<key>/hub.sock is len(home) + 41 bytes.
		base := t.TempDir()
		pad := max(limit-40-len(base)-1, 1)
		home = filepath.Join(base, strings.Repeat("h", pad))
		if err := os.Mkdir(home, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.config = []byte("[upstream]\nkind = \"exec\"\ncommand = [\"true\"]\n")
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

// shortDir makes a private directory with a short path, removed at the end:
// the paths of sockets below t.TempDir() can be over the limit of macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "q4")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// ownSocket is <state dir>/hub.sock.
func (f *fixture) ownSocket() string { return filepath.Join(f.dir.Path, "hub.sock") }

// starter returns a starter whose hub is the role with roleArgs.
func (f *fixture) starter(roleArgs ...string) (*starter, *stderrBuffer) {
	stderr := newStderrBuffer()
	command := append([]string{f.exe, hubRoleArg, "-role-dir", f.roleDir, "-role-lock", f.dir.LockPath()}, roleArgs...)
	return &starter{o: Options{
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
	}}, stderr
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

// cleanup stops the roles that still hold the lock, and checks hub.log for
// reports of the race detector.
func (f *fixture) cleanup() {
	starts := f.starts()
	if len(starts) > 0 && !f.lockFree() {
		// Only while the lock is held: a role is alive then.
		for _, s := range starts {
			_ = syscall.Kill(s.PID, syscall.SIGTERM)
		}
		if !f.waitLockFree(20 * time.Second) {
			for _, s := range starts {
				_ = syscall.Kill(s.PID, syscall.SIGKILL)
			}
			f.t.Errorf("a role did not end on SIGTERM; it was killed")
		}
	}
	if data, err := os.ReadFile(f.dir.LogPath()); err == nil {
		raceexit.RequireNoReport(f.t, "hub.log", string(data))
	}
}

type startResult struct {
	path string
	err  error
}

// run runs s.start in a goroutine.
func run(ctx context.Context, s *starter, respawn bool) <-chan startResult {
	ch := make(chan startResult, 1)
	go func() {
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
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(h)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(func() { _ = server.Close() })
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
	path, err := s.start(context.Background(), false)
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
	path2, err := s2.start(context.Background(), false)
	if err != nil || path2 != f.ownSocket() {
		t.Fatalf("second relay: %q, %v", path2, err)
	}
	if n := len(f.starts()); n != 1 || stderr2.String() != "" {
		t.Fatalf("second relay: starts = %d, stderr %q; want 1 and nothing", n, stderr2)
	}

	_ = syscall.Kill(r.PID, syscall.SIGTERM)
	if !f.waitLockFree(waitLimit) {
		t.Fatal("the lock stays held after the hub ended")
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
	path, err := s.start(context.Background(), false)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, stderr)
	}
	wantDir := filepath.Join(f.tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
	if path != filepath.Join(wantDir, f.dir.Key+".sock") {
		t.Fatalf("path = %q, want %q", path, filepath.Join(wantDir, f.dir.Key+".sock"))
	}
	if recorded, ok, err := f.dir.SocketPath(hub.SocketPathLimit()); err != nil || !ok || recorded != path {
		t.Fatalf("SocketPath = %q, %v, %v; want the recorded %q", recorded, ok, err, path)
	}
	s2, _ := f.starter()
	if path2, err := s2.start(context.Background(), false); err != nil || path2 != path {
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
	ch := run(context.Background(), s, false)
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
			_, err := s.start(context.Background(), false)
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
	if _, err := s.start(context.Background(), false); err != nil {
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
			_, err := s.start(context.Background(), false)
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
	_, err := s.start(context.Background(), false)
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
	write := func(head string, lines []string, tail string) int64 {
		t.Helper()
		data := head + strings.Join(lines, "\n") + tail
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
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
	got, err := hubLogLines(path, offset)
	if err != nil || !slices.Equal(got, all[10:]) {
		t.Fatalf("60 lines: %v, %q; want the last 50", err, got)
	}

	big := numbered(20, 1000)
	write("", big, "\n")
	got, _ = hubLogLines(path, 0)
	if !slices.Equal(got, big[4:]) {
		t.Fatalf("20 lines of 1000 bytes: kept %d, want the last 16", len(got))
	}

	long := "time=t level=ERROR msg=" + strings.Repeat("y", maxCopiedBytes)
	write("", []string{"time=t level=WARN msg=first", long, "time=t level=WARN msg=last"}, "")
	got, _ = hubLogLines(path, 0)
	if !slices.Equal(got, []string{"time=t level=WARN msg=first", "time=t level=WARN msg=last"}) {
		t.Fatalf("long line: %q", got)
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
	_, err := s.start(context.Background(), false)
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
	_, err := s.start(context.Background(), false)
	requireKind(t, err, KindStart)
	starts := f.starts()
	if len(starts) != 1 {
		t.Fatalf("starts = %d, want 1", len(starts))
	}
	defer func() { _ = syscall.Kill(starts[0].PID, syscall.SIGKILL) }()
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
	_, err := s.start(context.Background(), false)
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
		_, err := s.start(context.Background(), false)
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
		_, err := s.start(context.Background(), false)
		requireKind(t, err, KindStart)
		if what := f.record(); what != "exit 2" {
			t.Errorf("record = %q, want exit 2", what)
		}
	})
}

// TestStartShared: a relay that comes while another starts the hub waits,
// does not start one, and uses it.
func TestStartShared(t *testing.T) {
	f := newFixture(t, true)
	release := filepath.Join(f.roleDir, "release")
	a, _ := f.starter("-role-after", release)
	chA := run(context.Background(), a, false)
	f.waitStarts(1)
	b, stderrB := f.starter("-role-after", release)
	chB := run(context.Background(), b, false)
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
			chA := run(context.Background(), a, false)
			f.waitStarts(1)
			b, stderrB := f.starter(args...)
			chB := run(context.Background(), b, false)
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
	ctx, cancel := context.WithCancel(context.Background())
	chA := run(ctx, a, false)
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
	if path, err := b.start(context.Background(), false); err != nil || path != f.ownSocket() {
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
		_, err := s.start(context.Background(), true)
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
		if _, err := s.start(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(calls, []bool{false}) || len(f.starts()) != 1 {
			t.Fatalf("calls = %v, starts = %d; want [false] and 1", calls, len(f.starts()))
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
		ch := run(context.Background(), s, false)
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
	ch := run(context.Background(), w, false)
	stderr.waitFor(t, "that another session is starting")
	if err := f.dir.MarkStartFailed("exit 2"); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(f.exe, hubRoleArg, "-role-dir", f.roleDir, "-role-lock", f.dir.LockPath(),
		"--name", testName, "--key", f.dir.Key, "--socket", f.ownSocket(), "--lock-fd", "3")
	cmd.Env = f.env
	cmd.ExtraFiles = []*os.File{lock.File()}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
	})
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
	_, err := s.start(context.Background(), false)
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
	_, err := s.start(context.Background(), false)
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
			_, err := s.start(context.Background(), false)
			requireKind(t, err, KindPrecondition)
			if _, err := os.Lstat(f.dir.LogPath()); !errors.Is(err, fs.ErrNotExist) || len(f.starts()) != 0 {
				t.Fatalf("something was done: hub.log %v, starts %d", err, len(f.starts()))
			}
		})
	}
}
