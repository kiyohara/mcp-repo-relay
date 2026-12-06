package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of relay mode (docs/design/m2-relay.md §12.1, §12.2): the relay runs
// as a child process (the cli-test-relay role of this test binary), and
// starts its hub as in production, as [os.Executable(), "hub", ...]: the
// "hub" role of TestMain. The hub runs the fake upstream (exec) or the fake
// docker command (docker), and reads its secret with the op mock; git is the
// fake git. Every relay gets an environment built here, never the test
// process's, and the test checks that op, git (and docker) resolve to the
// test doubles in its PATH before the relay runs.
//
// Hubs are detached from the relays and outlive them. Every fixture stops
// the hubs of its state directories when the test ends (relayFixture.stopHubs).

// relaySignalGraceEnv sets signalGrace in the relay role (a Go duration).
const relaySignalGraceEnv = "CLI_TEST_RELAY_SIGNAL_GRACE"

// relayRole is the cli-test-relay role: Run in relay mode, as main runs it.
// The only change is signalGrace, from relaySignalGraceEnv, which no
// production entry can change (docs/design/m2-relay.md §12.1 has the same
// pattern for the limits of Q5b).
func relayRole(args []string) int {
	if value := os.Getenv(relaySignalGraceEnv); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: invalid %s\n", relayRoleArg, relaySignalGraceEnv)
			return 64
		}
		signalGrace = d
	}
	return Run(context.Background(), args, os.Stdin, os.Stdout, os.Stderr)
}

const (
	// relayName is the server name of the tests.
	relayName = "srv"
	// relayTokenRef is the reference of the token in the op mock.
	relayTokenRef = "op://Vault/Item/token"
	// relayDockerImage is the image of the docker definitions.
	relayDockerImage = "example.test/fake-mcp:1"
	// relayWait bounds the wait for one relay process to end, and for most
	// other things a test waits for. Under the race detector every process
	// that exits with 0 sleeps about one second (D42).
	relayWait = 90 * time.Second
	// approvalDelay is the delay of the op mock in the tests where a relay
	// does something while the hub waits for the approval. The test does not
	// rely on it for its result, only for the case it means to show.
	approvalDelay = 5 * time.Second
	// parallelRelays is N of the completion criterion.
	parallelRelays = 8
)

// relayExecConfig is an exec upstream: the fake upstream, with the token
// from the op mock. @LIFETIME@ is FAKE_UPSTREAM_MAX_LIFETIME.
const relayExecConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["` + fakeupstream.ChildArg + `", "http", "--listen-host", "127.0.0.1", "--port", "${port}"]
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[secrets]
TOKEN = "@REF@"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"

[inject.env]
` + fakeupstream.EnvExpectedAuthorization + ` = "Bearer ${secrets.TOKEN}"
` + fakeupstream.EnvMaxLifetime + ` = "@LIFETIME@"
` + raceexit.Name + ` = "` + raceexit.Value + `"
`

// relayDockerConfig is a docker upstream: the fake docker command runs the
// fake upstream (docs/test-doubles.md §6).
const relayDockerConfig = `
[upstream]
kind = "docker"
image = "` + relayDockerImage + `"
args = ["http", "--port", "${port}"]
port = 9000
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[secrets]
TOKEN = "@REF@"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"

[inject.env]
` + fakeupstream.EnvExpectedAuthorization + ` = "Bearer ${secrets.TOKEN}"
`

// relayFixture is the setting of the relays of one test: a repository with
// a server definition, the test doubles, and the homes of the state.
type relayFixture struct {
	t      *testing.T
	exe    string
	kind   config.Kind
	op     *opmock.Mock
	git    *fakegit.Fake
	docker *fakedocker.Fake // nil for exec

	home      string
	stateHome string
	tmpDir    string
	root      string // the repo root, resolved

	mu   sync.Mutex
	keys []string // the keys whose hubs the test may have started
}

// fixtureOptions changes a fixture.
type fixtureOptions struct {
	// lifetime is FAKE_UPSTREAM_MAX_LIFETIME of an exec upstream; "" is 10m.
	lifetime string
	// ref is the reference of the token; "" is relayTokenRef.
	ref string
	// shortStateHome puts XDG_STATE_HOME in a short directory, so that
	// hub.sock fits; otherwise it is below t.TempDir(), and on macOS the
	// fallback socket below TMPDIR is used (§12.2).
	shortStateHome bool
}

// newRelayFixture prepares the relays of a test, of kind exec or docker.
func newRelayFixture(t *testing.T, kind config.Kind, o fixtureOptions) *relayFixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := &relayFixture{t: t, exe: exe, kind: kind}
	base := realDir(t, t.TempDir())
	f.home = filepath.Join(base, "home")
	f.root = filepath.Join(base, "repo")
	for _, dir := range []string{f.home, f.root} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// TMPDIR is a short directory (§12.2): the fallback socket below it fits.
	// It is removed after the hubs have stopped (the cleanups run in the
	// reverse order).
	f.tmpDir = shortDir(t, "t", tmpDirExtra)
	if o.shortStateHome {
		f.stateHome = shortDir(t, "s", stateHomeExtra)
	} else {
		f.stateHome = filepath.Join(base, "state")
	}

	f.op = opmock.New(t)
	f.op.SetSecret(relayTokenRef, testToken)
	f.git = fakegit.New(t)
	f.git.SetToplevel(f.root)
	if kind == config.KindDocker {
		f.docker = fakedocker.New(t)
	}
	f.writeConfig(f.root, f.configText(o))
	t.Cleanup(f.stopHubs)
	return f
}

// configText returns the server definition of the fixture.
func (f *relayFixture) configText(o fixtureOptions) string {
	text := relayExecConfig
	if f.kind == config.KindDocker {
		text = relayDockerConfig
	}
	ref := o.ref
	if ref == "" {
		ref = relayTokenRef
	}
	lifetime := o.lifetime
	if lifetime == "" {
		lifetime = "10m"
	}
	return strings.NewReplacer("@EXE@", strconv.Quote(f.exe), "@REF@", ref, "@LIFETIME@", lifetime).Replace(text)
}

// configPath returns the default server definition below root.
func (f *relayFixture) configPath(root string) string {
	return state.ConfigPath(root, relayName)
}

// writeConfig writes the server definition below root.
func (f *relayFixture) writeConfig(root, text string) {
	f.t.Helper()
	path := f.configPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// key returns the key of the server definition below root as it is now,
// and remembers it for the cleanup.
func (f *relayFixture) key(root string) string {
	f.t.Helper()
	data, err := os.ReadFile(f.configPath(root))
	if err != nil {
		f.t.Fatal(err)
	}
	key := state.Key(root, relayName, data)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.keys, key) {
		f.keys = append(f.keys, key)
	}
	return key
}

// dir opens the state directory of the key of root (state.Open), as the
// relay does.
func (f *relayFixture) dir(root string) *state.Dir {
	f.t.Helper()
	dir, err := state.Open(f.stateHome, f.key(root))
	if err != nil {
		f.t.Fatal(err)
	}
	return dir
}

// env returns the environment of a relay: nothing of the test process. PATH
// has the op mock, the fake git (and the fake docker) first, and only then
// /usr/bin:/bin for the scripts of the mocks; the test checks that `op`,
// `git` (and `docker`) resolve to the test doubles in it. The relay passes
// it to the hub as it is. It has no GORACE: the relay and the hub are
// product code (D42).
func (f *relayFixture) env(extra ...string) []string {
	f.t.Helper()
	base := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + f.home,
		"XDG_STATE_HOME=" + f.stateHome,
		"TMPDIR=" + f.tmpDir,
	}
	env := f.git.Env(f.op.Env(base))
	if f.docker != nil {
		env = f.docker.Env(env)
	}
	env = append(env, extra...)
	f.requireDoubles(env)
	return env
}

// requireDoubles checks the PATH of env, as the relay and the hub clean it:
// `op` and `git` resolve to the test doubles, and so does `docker` for a
// docker fixture. env has no GORACE.
func (f *relayFixture) requireDoubles(env []string) {
	f.t.Helper()
	clean, _ := procenv.CleanPath(env)
	path := pathOf(clean)
	f.op.RequireFirstInPath(f.t, path)
	f.git.RequireFirstInPath(f.t, path)
	if f.docker != nil {
		f.docker.RequireFirstInPath(f.t, path)
	}
	if _, ok := procenv.Get(env, raceexit.Name); ok {
		f.t.Fatalf("the environment of the relay has %s", raceexit.Name)
	}
}

// pathOf returns the value of PATH in env.
func pathOf(env []string) string {
	value, _ := procenv.Get(env, "PATH")
	return value
}

// command returns the command of a relay process with args (after the role)
// in dir, with env. Its stderr goes to the returned buffer.
func (f *relayFixture) command(dir string, env []string, args ...string) (*exec.Cmd, *syncBuffer) {
	f.t.Helper()
	if env == nil {
		f.t.Fatal("a relay process needs an environment of its own")
	}
	cmd := exec.Command(f.exe, append([]string{relayRoleArg}, args...)...)
	cmd.Env = env
	cmd.Dir = dir
	stderr := &syncBuffer{}
	cmd.Stderr = stderr
	return cmd, stderr
}

// stopHubs stops the hubs of the fixture's keys (§12.2): for each state
// directory whose lock is held, it reads the pid in the health of the hub,
// sends it SIGTERM, and waits until the lock is free. A hub that does not
// end in time fails the test, and gets SIGKILL. hub.log must have no report
// of the race detector.
func (f *relayFixture) stopHubs() {
	f.mu.Lock()
	keys := slices.Clone(f.keys)
	f.mu.Unlock()
	for _, key := range keys {
		dir, err := state.Open(f.stateHome, key)
		if err != nil {
			f.t.Errorf("state directory of %s: %v", key, err)
			continue
		}
		f.stopHub(dir)
		if data, err := os.ReadFile(dir.LogPath()); err == nil {
			if f.t.Failed() {
				f.t.Logf("hub.log of %s:\n%s", key, data)
			}
			raceexit.RequireNoReport(f.t, "hub.log of "+key, string(data))
		}
	}
}

// stopHub stops the hub of dir, if one runs (see stopHubs).
func (f *relayFixture) stopHub(dir *state.Dir) {
	// A hub that is still starting has no health yet: it gets the time of a
	// start first.
	deadline := time.Now().Add(relayWait)
	pid := 0
	for {
		lock, got, err := dir.TryLock()
		if err != nil {
			f.t.Errorf("lock of %s: %v", dir.Key, err)
			return
		}
		if got {
			_ = lock.Close()
			return
		}
		if pid == 0 {
			if pid = healthPID(dir); pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGTERM)
				deadline = time.Now().Add(hub.StopBudget(f.kind) + 5*time.Second)
			}
		}
		if time.Now().After(deadline) {
			f.t.Errorf("the hub of %s did not end", dir.Key)
			if pid > 0 {
				f.t.Logf("sending SIGKILL to the hub of %s (pid %d)", dir.Key, pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// healthPID returns the pid in the health of the hub of dir, or 0.
func healthPID(dir *state.Dir) int {
	health, ok := dirHealth(dir)
	if !ok || health.Key != dir.Key {
		return 0
	}
	return health.PID
}

// dirHealth reads the health of the hub of dir, at the socket the relay
// uses.
func dirHealth(dir *state.Dir) (hub.Health, bool) {
	path, ok, err := dir.SocketPath(hub.SocketPathLimit())
	if err != nil || !ok {
		return hub.Health{}, false
	}
	client := unixClient(path)
	defer client.CloseIdleConnections()
	client.Timeout = 2 * time.Second
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		return hub.Health{}, false
	}
	defer func() { _ = resp.Body.Close() }()
	var health hub.Health
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return hub.Health{}, false
	}
	return health, resp.StatusCode == http.StatusOK
}

// holdLock takes the lock of dir, as a session that starts the hub does:
// the relays of the key wait. release gives it back.
func holdLock(t *testing.T, dir *state.Dir) (release func()) {
	t.Helper()
	lock, got, err := dir.TryLock()
	if err != nil || !got {
		t.Fatalf("TryLock = %v, %v; want the lock", got, err)
	}
	var once sync.Once
	release = func() { once.Do(func() { _ = lock.Close() }) }
	t.Cleanup(release)
	return release
}

// realDir resolves the symbolic links of dir (macOS: /var is /private/var).
func realDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// shortDir returns a private (0700) directory below which a socket path of
// extra more bytes fits: <t.TempDir()>/<name> when that is short enough, and
// only otherwise a directory with a short name of its own (os.MkdirTemp),
// removed when the test ends (CLAUDE.md, §12.2). As in internal/relay
// (socketDir), the path is not resolved: on macOS, /private would take 8 of
// the few bytes left below TMPDIR.
func shortDir(t *testing.T, name string, extra int) string {
	t.Helper()
	limit := hub.SocketPathLimit()
	dir := filepath.Join(t.TempDir(), name)
	if len(dir)+extra <= limit {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	short, err := os.MkdirTemp("", name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	if len(short)+extra > limit {
		t.Fatalf("no short directory for a socket: %s (%d bytes more)", short, extra)
	}
	return short
}

// The bytes that a socket path adds to its directory: <home>/mcp-repo-relay/
// <key>/hub.sock below the state home, and <TMPDIR>/mcp-repo-relay-<uid>/
// <16 digits>.sock below TMPDIR (§4.4).
var (
	stateHomeExtra = len("/mcp-repo-relay/") + 16 + len("/hub.sock")
	tmpDirExtra    = len(fmt.Sprintf("/mcp-repo-relay-%d/", os.Geteuid())) + 16 + len(".sock")
)

// waitFor waits until cond holds, at most relayWait.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(relayWait)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, relayWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// countIn returns how often text occurs in the file at path.
func countIn(path, text string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return strings.Count(string(data), text)
}

// readyLines is how many hubs became ready with the hub.log of dir.
func readyLines(dir *state.Dir) int {
	return countIn(dir.LogPath(), `msg="hub is ready"`)
}

// ---- a relay process, as the host sees it ----

// relayProc is a relay process whose stdin and stdout the test holds, as a
// host does: two pipes, or (socket) three socket pairs, as Claude Code and
// Cursor pass them (docs/host-protocol-probe.md, C7).
type relayProc struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdin  *os.File // the host's end
	stdout *os.File // the host's end
	stderr *syncBuffer
	done   chan struct{}
	copied chan struct{} // stderr is complete

	readOnce sync.Once
	lines    chan string
	seen     syncBuffer // every line read from stdout
}

// relayStart describes a relay process.
type relayStart struct {
	dir    string   // the working directory; "" is the repo root
	env    []string // nil is f.env()
	args   []string // after the server name
	socket bool     // stdio as socket pairs, not pipes
}

// start starts a relay process for relayName.
func (f *relayFixture) start(s relayStart) *relayProc {
	f.t.Helper()
	if s.dir == "" {
		s.dir = f.root
	}
	env := s.env
	if env == nil {
		env = f.env()
	}
	cmd, _ := f.command(s.dir, env, append([]string{relayName}, s.args...)...)
	return startRelayCmd(f.t, cmd, s.socket)
}

// startRelayCmd starts cmd with the host's ends of its stdio kept here.
func startRelayCmd(t *testing.T, cmd *exec.Cmd, socket bool) *relayProc {
	t.Helper()
	p := &relayProc{t: t, cmd: cmd, stderr: &syncBuffer{}, done: make(chan struct{}), copied: make(chan struct{})}
	pair := os.Pipe
	if socket {
		pair = socketPair
	}
	// [0] is the reading end, [1] the writing end.
	inR, inW, err := pair()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := pair()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := pair()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	err = cmd.Start()
	for _, child := range []*os.File{inR, outW, errW} {
		_ = child.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	p.stdin, p.stdout = inW, outR
	go func() {
		_, _ = io.Copy(p.stderr, errR)
		_ = errR.Close()
		close(p.copied)
	}()
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = cmd.Process.Kill()
			<-p.done
		}
		_ = p.stdin.Close()
		_ = p.stdout.Close()
		<-p.copied
		if t.Failed() {
			t.Logf("stderr of the relay:\n%s", p.stderr.String())
		}
		raceexit.RequireNoReport(t, "stderr of the relay", p.stderr.String())
		requireNoToken(t, "stderr of the relay", p.stderr.String())
		requireNoToken(t, "stdout of the relay", p.seen.String())
	})
	return p
}

// socketPair returns the two ends of a stream socket pair, with
// close-on-exec set before any other child can inherit them.
func socketPair() (r, w *os.File, err error) {
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	return os.NewFile(uintptr(fds[0]), "socket"), os.NewFile(uintptr(fds[1]), "socket"), nil
}

// send writes one line to the relay's stdin.
func (p *relayProc) send(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.stdin, line+"\n"); err != nil {
		p.t.Fatalf("writing to the relay: %v", err)
	}
}

// request sends a request with id and method (params may be nil).
func (p *relayProc) request(id int, method string, params any) {
	p.t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	data, err := json.Marshal(msg)
	if err != nil {
		p.t.Fatal(err)
	}
	p.send(string(data))
}

// closeStdin closes the host's end of stdin: the relay reads EOF.
func (p *relayProc) closeStdin() {
	_ = p.stdin.Close()
}

// next returns the next line on the relay's stdout.
func (p *relayProc) next() string {
	p.t.Helper()
	p.readOnce.Do(func() {
		p.lines = make(chan string, 64)
		go func() {
			defer close(p.lines)
			r := bufio.NewReaderSize(p.stdout, 64<<10)
			for {
				line, err := r.ReadString('\n')
				if line != "" {
					_, _ = p.seen.Write([]byte(line))
					p.lines <- strings.TrimSuffix(line, "\n")
				}
				if err != nil {
					return
				}
			}
		}()
	})
	select {
	case line, ok := <-p.lines:
		if !ok {
			p.t.Fatalf("the relay closed stdout; stderr:\n%s", p.stderr.String())
		}
		return line
	case <-time.After(relayWait):
		p.t.Fatalf("no line from the relay in %s; stderr:\n%s", relayWait, p.stderr.String())
		return ""
	}
}

// answer returns the next message on stdout that answers id.
func (p *relayProc) answer(id int) map[string]any {
	p.t.Helper()
	for {
		line := p.next()
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			p.t.Fatalf("the relay wrote a line that is not JSON: %q", line)
		}
		if got, ok := msg["id"].(float64); ok && int(got) == id {
			return msg
		}
	}
}

// call sends a request and returns its answer.
func (p *relayProc) call(id int, method string, params any) map[string]any {
	p.t.Helper()
	p.request(id, method, params)
	return p.answer(id)
}

// wait returns the exit code of the relay.
func (p *relayProc) wait() int {
	p.t.Helper()
	select {
	case <-p.done:
		<-p.copied
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(relayWait):
		p.t.Fatalf("the relay did not end in %s; stderr:\n%s", relayWait, p.stderr.String())
		return -1
	}
}

// requireExit waits for the relay and checks its exit code.
func (p *relayProc) requireExit(want int) {
	p.t.Helper()
	if code := p.wait(); code != want {
		p.t.Fatalf("exit code of the relay = %d, want %d; stderr:\n%s", code, want, p.stderr.String())
	}
}

// waitStderr waits until the relay's stderr contains text.
func (p *relayProc) waitStderr(text string) {
	p.t.Helper()
	waitFor(p.t, fmt.Sprintf("%q on the relay's stderr", text), func() bool { return strings.Contains(p.stderr.String(), text) })
}

// result returns the result of an answer, and fails on an error.
func result(t *testing.T, msg map[string]any) map[string]any {
	t.Helper()
	res, ok := msg["result"].(map[string]any)
	if !ok {
		t.Fatalf("answer %v has no result", msg)
	}
	return res
}

// errorOf returns the code and data.reason of an error answer.
func errorOf(t *testing.T, msg map[string]any) (code int, reason string) {
	t.Helper()
	e, ok := msg["error"].(map[string]any)
	if !ok {
		t.Fatalf("answer %v has no error", msg)
	}
	c, _ := e["code"].(float64)
	if data, ok := e["data"].(map[string]any); ok {
		reason, _ = data["reason"].(string)
	}
	return int(c), reason
}

// initializeParams are the params of initialize with version.
func initializeParams(version string) map[string]any {
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "cli-test-host", "version": "0"},
	}
}

// requireEcho checks that a tools/call of the echo tool reached the upstream
// with the injected Authorization.
func requireEcho(t *testing.T, res map[string]any) {
	t.Helper()
	data, err := json.Marshal(res["structuredContent"])
	if err != nil {
		t.Fatal(err)
	}
	var echo fakeupstream.EchoResult
	if err := json.Unmarshal(data, &echo); err != nil {
		t.Fatal(err)
	}
	if !echo.Authorization.MatchesExpected {
		t.Errorf("the upstream did not get the injected Authorization (result %s)", data)
	}
}

// ---- an MCP client of the Go SDK, as the host ----

// sdkSession runs the flow of the completion criterion through a relay
// process started by the MCP Go SDK (mcp.CommandTransport): the SDK's
// handshake (it asks server/discover first, then initialize), tools/list,
// and tools/call of the echo tool, whose Authorization must match. It
// returns the exit code of the relay after the SDK closed it (stdin EOF).
func (f *relayFixture) sdkSession(env []string) (code int, stderr string) {
	f.t.Helper()
	if env == nil {
		env = f.env()
	}
	cmd, errBuf := f.command(f.root, env, relayName)
	f.t.Cleanup(func() {
		if cmd.Process != nil && cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
		}
		raceexit.RequireNoReport(f.t, "stderr of the relay", errBuf.String())
		requireNoToken(f.t, "stderr of the relay", errBuf.String())
	})
	ctx, cancel := context.WithTimeout(context.Background(), relayWait)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test-host", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd, TerminateDuration: relayWait}, nil)
	if err != nil {
		f.t.Errorf("connecting through the relay: %v; stderr:\n%s", err, errBuf.String())
		return -1, errBuf.String()
	}
	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	switch {
	case err != nil:
		f.t.Errorf("tools/list through the relay: %v", err)
	case len(tools.Tools) != 1 || tools.Tools[0].Name != fakeupstream.ToolName:
		f.t.Errorf("tools/list returned %d tools, want only %s", len(tools.Tools), fakeupstream.ToolName)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: fakeupstream.ToolName})
	if err != nil || res.IsError {
		f.t.Errorf("tools/call through the relay: %v (error result: %v)", err, res != nil && res.IsError)
	} else {
		data, err := json.Marshal(res)
		if err != nil {
			f.t.Fatal(err)
		}
		var raw map[string]any
		if err := json.Unmarshal(data, &raw); err != nil {
			f.t.Fatal(err)
		}
		requireEcho(f.t, raw)
	}
	_ = session.Close()
	if cmd.ProcessState == nil {
		f.t.Errorf("the relay did not end after the session was closed")
		return -1, errBuf.String()
	}
	return cmd.ProcessState.ExitCode(), errBuf.String()
}

// requireSDKSession runs sdkSession and checks that the relay ended with 0.
func (f *relayFixture) requireSDKSession() string {
	f.t.Helper()
	code, stderr := f.sdkSession(nil)
	if code != ExitOK {
		f.t.Fatalf("exit code of the relay = %d, want %d; stderr:\n%s", code, ExitOK, stderr)
	}
	return stderr
}

// ---- the tests ----

// TestHubRoleDispatch checks the "hub" role of TestMain: the test binary
// started as a relay starts its hub ("hub --help" here) runs the hub
// subcommand, not the tests (§12.2). Without the dispatch, the guard of
// TestMain ends the child at once, instead of running the tests again; the
// wait has a limit all the same.
func TestHubRoleDispatch(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), relayWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "hub", "--help")
	cmd.Env = []string{"PATH=" + t.TempDir()}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("hub --help: %v; stdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty (the tests ran?)", stdout.String())
	}
	if !strings.HasPrefix(stderr.String(), hubUsage) {
		t.Errorf("stderr = %q, want the usage of the hub subcommand", stderr.String())
	}
}

// TestRelayArgs covers the steps of relay mode before relay.Run (§3.3, §3.5,
// §4): a wrong command line, a reserved or invalid name, no repo root, no or
// a wrong server definition, a state directory that is not private. Each
// ends with its exit code, writes nothing to stdout, and starts nothing.
func TestRelayArgs(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	gitLess := t.TempDir()

	tests := []struct {
		name  string
		args  []string
		setup func(t *testing.T) (dir string, env []string)
		want  int
		lines []string // on stderr
		not   []string // not on stderr
	}{
		{name: "reserved", args: []string{"run"}, want: ExitError, lines: []string{`mcp-repo-relay: "run" is a reserved name`}},
		{name: "reserved status", args: []string{"status"}, want: ExitError, lines: []string{"reserved name"}},
		{name: "dash", args: []string{"-x"}, want: ExitError, lines: []string{"mcp-repo-relay: the first argument must be a server name", "Usage:"}},
		{name: "invalid name", args: []string{"a/b"}, want: ExitError, lines: []string{`"a/b" is not a valid server name`}},
		{name: "unknown flag", args: []string{relayName, "--bogus"}, want: ExitError, lines: []string{"mcp-repo-relay: the flags are not valid\n", "Usage:"}, not: []string{"bogus"}},
		// The text of flag would quote the argument, line break and all.
		{name: "flag with a line break", args: []string{relayName, "--bo\ngus=" + testToken}, want: ExitError, lines: []string{"mcp-repo-relay: the flags are not valid\n", "Usage:"}, not: []string{"gus"}},
		{name: "flag without its value", args: []string{relayName, "--root"}, want: ExitError, lines: []string{"mcp-repo-relay: the flags are not valid\n", "Usage:"}},
		{name: "extra argument", args: []string{relayName, "extra"}, want: ExitError, lines: []string{"unexpected arguments after the flags", "Usage:"}},
		{name: "help", args: []string{relayName, "--help"}, want: ExitOK, lines: []string{"Usage:\n  mcp-repo-relay <name>"}},
		{name: "empty config", args: []string{relayName, "--config", ""}, want: ExitError, lines: []string{"--config must not be empty"}},
		{name: "root missing", args: []string{relayName, "--root", filepath.Join(f.root, "missing")}, want: ExitError, lines: []string{"mcp-repo-relay: "}},
		{name: "no config", args: []string{"other"}, want: ExitError, lines: []string{"mcp-repo-relay: ", "other.toml"}},
		{
			name: "bad config", args: []string{relayName, "--config", "bad.toml"}, want: ExitError,
			setup: func(t *testing.T) (string, []string) {
				dir := realDir(t, t.TempDir())
				text := "[upstream]\nkind = \"exec\"\ncommand = \"relative/" + testToken + "\"\nbogus = 1\n"
				if err := os.WriteFile(filepath.Join(dir, "bad.toml"), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				return dir, nil
			},
			lines: []string{"mcp-repo-relay: " + filepath.Join("@DIR@", "bad.toml") + ": "},
		},
		{
			// "link/.." is the parent of the link's target, not the working
			// directory: the path is not cleaned before the file is opened.
			// The definition there has an error, which shows that it is the
			// one read; the working directory has none.
			name: "config through a link", args: []string{relayName, "--config", "link/../srv.toml"}, want: ExitError,
			setup: func(t *testing.T) (string, []string) {
				base := realDir(t, t.TempDir())
				wd, target := filepath.Join(base, "wd"), filepath.Join(base, "other", "sub")
				for _, dir := range []string{wd, target} {
					if err := os.MkdirAll(dir, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink(target, filepath.Join(wd, "link")); err != nil {
					t.Fatal(err)
				}
				text := "[upstream]\nkind = \"exec\"\ncommand = \"/bin/true\"\nbogus = 1\n"
				if err := os.WriteFile(filepath.Join(base, "other", "srv.toml"), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
				return wd, nil
			},
			lines: []string{"mcp-repo-relay: @DIR@/link/../srv.toml: "},
			not:   []string{"no such file", "does not exist"},
		},
		{
			name: "no git", args: []string{relayName}, want: ExitError,
			setup: func(t *testing.T) (string, []string) {
				env := slices.DeleteFunc(f.env(), func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
				env = append(env, "PATH="+f.op.BinDir()+":"+gitLess)
				// The check is on the PATH that the relay uses: the one it
				// gets, cleaned (D29).
				clean, _ := procenv.CleanPath(env)
				if found, ok := fakegit.Resolve(pathOf(clean)); ok {
					t.Fatalf("git resolves to %s in the PATH of the relay", found)
				}
				f.op.RequireFirstInPath(t, pathOf(clean))
				return "", env
			},
			lines: []string{"git is not in PATH", "use --root"},
		},
		{
			name: "git fails", args: []string{relayName}, want: ExitError,
			setup: func(t *testing.T) (string, []string) {
				g := fakegit.New(t)
				g.SetExit(128, "fatal: MARKER-OF-GIT")
				env := g.Env(f.op.Env([]string{"PATH=/usr/bin:/bin", "HOME=" + f.home, "XDG_STATE_HOME=" + f.stateHome, "TMPDIR=" + f.tmpDir}))
				clean, _ := procenv.CleanPath(env)
				g.RequireFirstInPath(t, pathOf(clean))
				f.op.RequireFirstInPath(t, pathOf(clean))
				return "", env
			},
			lines: []string{"status 128"},
			not:   []string{"MARKER-OF-GIT"},
		},
		{
			name: "state not private", args: []string{relayName}, want: ExitError,
			setup: func(t *testing.T) (string, []string) {
				home := t.TempDir()
				app := filepath.Join(home, "mcp-repo-relay")
				if err := os.Mkdir(app, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(app, 0o777); err != nil {
					t.Fatal(err)
				}
				env := slices.DeleteFunc(f.env(), func(kv string) bool { return strings.HasPrefix(kv, "XDG_STATE_HOME=") })
				return "", append(env, "XDG_STATE_HOME="+home)
			},
			lines: []string{"mcp-repo-relay: "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, env := "", []string(nil)
			if tt.setup != nil {
				dir, env = tt.setup(t)
			}
			if dir == "" {
				dir = f.root
			}
			if env == nil {
				env = f.env()
			}
			cmd, stderr := f.command(dir, env, tt.args...)
			var stdout bytes.Buffer
			cmd.Stdout = &stdout
			err := cmd.Run()
			code := cmd.ProcessState.ExitCode()
			if err != nil && code < 0 {
				t.Fatal(err)
			}
			if code != tt.want {
				t.Errorf("exit code = %d, want %d; stderr:\n%s", code, tt.want, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			for _, line := range tt.lines {
				if line = strings.ReplaceAll(line, "@DIR@", realDir(t, dir)); !strings.Contains(stderr.String(), line) {
					t.Errorf("stderr does not contain %q:\n%s", line, stderr.String())
				}
			}
			for _, text := range tt.not {
				if strings.Contains(stderr.String(), text) {
					t.Errorf("stderr contains %q:\n%s", text, stderr.String())
				}
			}
			// Every line before the usage has the prefix (§9.3).
			before, _, _ := strings.Cut(stderr.String(), "Usage:")
			for line := range strings.Lines(before) {
				if !strings.HasPrefix(line, "mcp-repo-relay: ") {
					t.Errorf("stderr line without the prefix: %q", line)
				}
			}
			requireNoToken(t, "stderr", stderr.String())
			if calls := f.op.Calls(); len(calls) != 0 {
				t.Errorf("op was called: %q", calls)
			}
		})
	}
}

// TestRelayHostSequence is what the hosts send (docs/host-protocol-probe.md):
// server/discover, initialize, notifications/initialized, tools/list (and
// tools/call), for both protocol versions, exec and docker, stdio as pipes
// and as sockets. server/discover comes while the relay waits for the hub
// (a session that holds the lock is starting it), and is answered at once
// with the error of §10.2; it never reaches the hub.
func TestRelayHostSequence(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		kind    config.Kind
		socket  bool
		version string
	}{
		{config.KindExec, false, "2025-11-25"},
		{config.KindExec, true, "2025-06-18"},
		{config.KindDocker, false, "2025-06-18"},
		{config.KindDocker, true, "2025-11-25"},
	} {
		stdio := "pipe"
		if tt.socket {
			stdio = "socket"
		}
		t.Run(string(tt.kind)+"/"+stdio+"/"+tt.version, func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, tt.kind, fixtureOptions{})
			dir := f.dir(f.root)
			release := holdLock(t, dir)
			p := f.start(relayStart{socket: tt.socket})
			p.waitStderr("waiting for the hub for")

			// The answer of §10.2 (docs/design/m2-relay.md: code -32601; the
			// relay's own tests pin its constant).
			code, _ := errorOf(t, p.call(1, "server/discover", map[string]any{}))
			if code != -32601 {
				t.Errorf("server/discover: code %d, want -32601", code)
			}
			release()

			res := result(t, p.call(2, "initialize", initializeParams(tt.version)))
			if got := res["protocolVersion"]; got != tt.version {
				t.Errorf("protocolVersion = %v, want %s", got, tt.version)
			}
			p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			tools, _ := result(t, p.call(3, "tools/list", map[string]any{}))["tools"].([]any)
			if len(tools) != 1 {
				t.Errorf("tools/list: %d tools, want 1", len(tools))
			}
			requireEcho(t, result(t, p.call(4, "tools/call", map[string]any{"name": fakeupstream.ToolName, "arguments": map[string]any{}})))
			p.closeStdin()
			p.requireExit(ExitOK)

			// initialize, the notification, tools/list, tools/call: four
			// POSTs reached the upstream, and server/discover did not.
			waitFor(t, "the requests in hub.log", func() bool { return countIn(dir.LogPath(), "POST /mcp") >= 4 })
			if n := countIn(dir.LogPath(), "POST /mcp"); n != 4 {
				t.Errorf("the upstream got %d POSTs, want 4", n)
			}
			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1", n)
			}
		})
	}
}

// TestRelayParallel is the first completion criterion: N relays of the same
// root and server start at once; all succeed, through one hub.
func TestRelayParallel(t *testing.T) {
	t.Parallel()
	for _, kind := range []config.Kind{config.KindExec, config.KindDocker} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, kind, fixtureOptions{})
			dir := f.dir(f.root)
			env := f.env()
			var wg sync.WaitGroup
			for range parallelRelays {
				wg.Go(func() {
					if code, stderr := f.sdkSession(env); code != ExitOK {
						t.Errorf("exit code of a relay = %d, want %d; stderr:\n%s", code, ExitOK, stderr)
					}
				})
			}
			wg.Wait()

			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1", n)
			}
			if kind == config.KindExec {
				if n := readyLines(dir); n != 1 {
					t.Errorf("hub.log has %d ready lines, want 1", n)
				}
			} else if n := len(f.docker.RunCalls()); n != 1 {
				t.Errorf("docker run was called %d times, want 1", n)
			}
			// The one hub still holds the lock of the key, and answers.
			if health, ok := dirHealth(dir); !ok || health.PID <= 0 || health.Key != dir.Key {
				t.Errorf("health of the hub = %+v, %v; want the hub of %s", health, ok, dir.Key)
			}
		})
	}
}

// TestRelayRoots: two repo roots (one from git, one from --root) give two
// keys, two state directories and two hubs.
func TestRelayRoots(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	other := filepath.Join(realDir(t, t.TempDir()), "repo2")
	data, err := os.ReadFile(f.configPath(f.root))
	if err != nil {
		t.Fatal(err)
	}
	f.writeConfig(other, string(data))

	f.requireSDKSession()
	cmd, _ := f.command(t.TempDir(), f.env(), relayName, "--root", other)
	p := startRelayCmd(t, cmd, false)
	result(t, p.call(1, "initialize", initializeParams("2025-11-25")))
	p.closeStdin()
	p.requireExit(ExitOK)

	first, second := f.dir(f.root), f.dir(other)
	if first.Key == second.Key || first.Path == second.Path {
		t.Fatalf("the roots share the key %s", first.Key)
	}
	for _, dir := range []*state.Dir{first, second} {
		if n := readyLines(dir); n != 1 {
			t.Errorf("hub.log of %s has %d ready lines, want 1", dir.Key, n)
		}
	}
	if n := len(f.op.ReadCalls()); n != 2 {
		t.Errorf("op read was called %d times, want 2", n)
	}
}

// TestRelayConfigChange: a changed server definition (one more line break)
// is another key, so the next relay starts another hub; the first one goes
// on.
func TestRelayConfigChange(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	f.requireSDKSession()
	first := f.dir(f.root)
	data, err := os.ReadFile(f.configPath(f.root))
	if err != nil {
		t.Fatal(err)
	}
	f.writeConfig(f.root, string(data)+"\n")
	f.requireSDKSession()
	second := f.dir(f.root)

	if first.Key == second.Key {
		t.Fatalf("the changed definition has the same key %s", first.Key)
	}
	if n := len(f.op.ReadCalls()); n != 2 {
		t.Errorf("op read was called %d times, want 2", n)
	}
	if health, ok := dirHealth(first); !ok || health.Key != first.Key {
		t.Errorf("the first hub does not answer any more: %+v, %v", health, ok)
	}
}

// TestRelayApprovalWait: while the hub waits for the approval (the delay of
// the op mock), a second relay does not start a hub; it waits, and both
// succeed.
func TestRelayApprovalWait(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	f.op.SetDelay(approvalDelay)
	env := f.env()
	var wg sync.WaitGroup
	wg.Go(func() {
		if code, stderr := f.sdkSession(env); code != ExitOK {
			t.Errorf("exit code of the first relay = %d, want %d; stderr:\n%s", code, ExitOK, stderr)
		}
	})
	waitFor(t, "op read", func() bool { return len(f.op.ReadCalls()) == 1 })
	stderr := f.requireSDKSession()
	wg.Wait()

	if !strings.Contains(stderr, "waiting for the hub for") {
		t.Errorf("the second relay did not wait for the hub; stderr:\n%s", stderr)
	}
	if n := len(f.op.ReadCalls()); n != 1 {
		t.Errorf("op read was called %d times, want 1", n)
	}
	if n := readyLines(f.dir(f.root)); n != 1 {
		t.Errorf("hub.log has %d ready lines, want 1", n)
	}
}

// TestRelayEndWhileWaiting: a relay whose stdin closes while its hub waits
// for the approval ends with 0 and leaves the hub starting (B1 = L1); the
// next relay uses that hub.
func TestRelayEndWhileWaiting(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	f.op.SetDelay(approvalDelay)
	dir := f.dir(f.root)
	p := f.start(relayStart{})
	p.request(1, "initialize", initializeParams("2025-11-25"))
	waitFor(t, "op read", func() bool { return len(f.op.ReadCalls()) == 1 })
	p.closeStdin()
	p.requireExit(ExitOK)
	if n := readyLines(dir); n != 0 {
		t.Fatalf("the hub was ready before the relay ended (%d ready lines); the case is not shown", n)
	}

	f.requireSDKSession()
	if n := len(f.op.ReadCalls()); n != 1 {
		t.Errorf("op read was called %d times, want 1", n)
	}
	if n := readyLines(dir); n != 1 {
		t.Errorf("hub.log has %d ready lines, want 1", n)
	}
}

// unsetTokenEnv is the variable of an env: reference that no relay gets.
const unsetTokenEnv = "CLI_TEST_UNSET_TOKEN"

// TestRelayStartFailure: a start that fails ends the relay that started the
// hub and the relay that waited for it, each after it answered the
// initialize of its host with the error of §7.4 (§5.7, §5.8, B7 = F1): exit
// 2 when op is denied, 1 when the hub ends with 1 (an env: variable that is
// not set). The hub is started once. The relay that started it copies the
// hub's error lines and names hub.log.
func TestRelayStartFailure(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		kind     config.Kind
		ref      string
		denied   bool
		want     int
		hubLine  string
		opCalls  int
		waitLine string
	}{
		{name: "denied/exec", kind: config.KindExec, denied: true, want: ExitRelayStartFailed, hubLine: "reading a secret failed", opCalls: 1, waitLine: "failed (exit status 2)"},
		{name: "denied/docker", kind: config.KindDocker, denied: true, want: ExitRelayStartFailed, hubLine: "reading a secret failed", opCalls: 1, waitLine: "failed (exit status 2)"},
		{name: "exit1", kind: config.KindExec, ref: "env:" + unsetTokenEnv, want: ExitError, hubLine: "the environment variable is not set", opCalls: 0, waitLine: "failed (exit status 1)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, tt.kind, fixtureOptions{ref: tt.ref})
			if tt.denied {
				f.op.SetFail(opmock.FailDenied)
			}
			dir := f.dir(f.root)
			// Both relays wait for "another session" (the test holds the
			// lock), with their initialize queued. Once the lock is free,
			// one of them starts the hub; the other waits for it.
			release := holdLock(t, dir)
			relays := []*relayProc{f.start(relayStart{}), f.start(relayStart{})}
			for _, p := range relays {
				p.request(1, "initialize", initializeParams("2025-11-25"))
				p.waitStderr("waiting for the hub for")
			}
			release()

			starters := 0
			for _, p := range relays {
				if code, reason := errorOf(t, p.answer(1)); code != -32603 || reason != "hub_unavailable" {
					t.Errorf("initialize: code %d, reason %q; want -32603, hub_unavailable", code, reason)
				}
				p.requireExit(tt.want)
				stderr := p.stderr.String()
				if strings.Contains(stderr, "the log of the hub: ") {
					starters++
					if !strings.Contains(stderr, tt.hubLine) || !strings.Contains(stderr, dir.LogPath()) {
						t.Errorf("stderr of the relay that started the hub has not the hub's line %q and hub.log:\n%s", tt.hubLine, stderr)
					}
				} else if !strings.Contains(stderr, "that another session started "+tt.waitLine) {
					t.Errorf("stderr of the relay that waited does not tell the failure of the other start:\n%s", stderr)
				}
				if strings.Contains(stderr, unsetTokenEnv) {
					t.Errorf("stderr names the variable of the env: reference:\n%s", stderr)
				}
			}
			if starters != 1 {
				t.Errorf("%d relays started the hub, want 1", starters)
			}
			if n := len(f.op.ReadCalls()); n != tt.opCalls {
				t.Errorf("op read was called %d times, want %d", n, tt.opCalls)
			}
		})
	}
}

// TestRelayKilledHub: after SIGKILL of the hub, the next relay takes the
// lock, removes the stale socket and starts a new hub (§5.6).
func TestRelayKilledHub(t *testing.T) {
	t.Parallel()
	// The upstream outlives the killed hub; it ends by itself.
	f := newRelayFixture(t, config.KindExec, fixtureOptions{lifetime: "60s"})
	dir := f.dir(f.root)
	f.requireSDKSession()
	pid := healthPID(dir)
	if pid <= 0 {
		t.Fatal("no pid in the health of the hub")
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the lock of the killed hub", func() bool {
		lock, got, err := dir.TryLock()
		if err != nil {
			t.Fatal(err)
		}
		if got {
			_ = lock.Close()
		}
		return got
	})

	f.requireSDKSession()
	if n := len(f.op.ReadCalls()); n != 2 {
		t.Errorf("op read was called %d times, want 2", n)
	}
	if got := healthPID(dir); got <= 0 || got == pid {
		t.Errorf("pid of the new hub = %d (the killed one was %d)", got, pid)
	}
}

// TestRelayLostHub: when the hub ends while the relay runs (its upstream
// ended), the next request gets the error of §7.4, and the relay ends with 3
// without starting a hub again (Q5a; Q5b adds the respawn).
func TestRelayLostHub(t *testing.T) {
	t.Parallel()
	for _, kind := range []config.Kind{config.KindExec, config.KindDocker} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			// Long enough for initialize and tools/list after ready.
			const lifetime = 8 * time.Second
			f := newRelayFixture(t, kind, fixtureOptions{lifetime: lifetime.String()})
			if f.docker != nil {
				f.docker.SetCrashAfter(lifetime)
			}
			dir := f.dir(f.root)
			p := f.start(relayStart{})
			result(t, p.call(1, "initialize", initializeParams("2025-11-25")))
			p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			result(t, p.call(2, "tools/list", map[string]any{}))

			waitFor(t, "the end of the hub", func() bool {
				lock, got, err := dir.TryLock()
				if err != nil {
					t.Fatal(err)
				}
				if got {
					_ = lock.Close()
				}
				return got
			})
			if code, reason := errorOf(t, p.call(3, "tools/list", map[string]any{})); code != -32603 || reason != "hub_unavailable" {
				t.Errorf("tools/list after the end of the hub: code %d, reason %q; want -32603, hub_unavailable", code, reason)
			}
			p.requireExit(ExitRelayLost)
			if !strings.Contains(p.stderr.String(), "does not start it again") {
				t.Errorf("stderr does not say that the hub was lost:\n%s", p.stderr.String())
			}
			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1 (no new hub)", n)
			}
			if n := readyLines(dir); kind == config.KindExec && n != 1 {
				t.Errorf("hub.log has %d ready lines, want 1", n)
			}
		})
	}
}

// ---- a hub of the test process, for what a real hub does not do ----

// fakeHub serves the socket of a state directory as a usable hub of its key
// (the relay then starts none): GET of the health, and POST /mcp, whose
// answer depends on the mode.
type fakeHub struct {
	t      *testing.T
	key    string
	huge   bool        // the answer to a request is a message of hugeSize bytes
	events *syncBuffer // "wrote\n" or "closed\n" after each unsolicited write
}

// hugeSize is the size of the huge answer: far more than a pipe or a socket
// holds, far less than the relay's limit of a message.
const hugeSize = 16 << 20

// startFakeHub listens on hub.sock of dir, which must fit.
func startFakeHub(t *testing.T, dir *state.Dir, huge bool) *fakeHub {
	t.Helper()
	path := filepath.Join(dir.Path, "hub.sock")
	if found, ok, err := dir.SocketPath(hub.SocketPathLimit()); err != nil || !ok || found != path {
		t.Fatalf("the relay would not use %s (%s, %v, %v)", path, found, ok, err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHub{t: t, key: dir.Key, huge: huge, events: &syncBuffer{}}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			wg.Go(func() { h.serve(conn) })
		}
	})
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return h
}

// serve answers the requests on one connection.
func (h *fakeHub) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	reader := bufio.NewReader(conn)
	for {
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		body, _ := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if req.URL.Path == hub.HealthPath {
			health := fmt.Sprintf(`{"status":"ok","name":%q,"pid":0,"key":%q}`, relayName, h.key)
			if _, err := fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(health), health); err != nil {
				return
			}
			continue
		}
		var msg struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(body, &msg) != nil || msg.ID == nil {
			_, _ = io.WriteString(conn, "HTTP/1.1 202 Accepted\r\nContent-Length: 0\r\n\r\n")
			continue
		}
		if h.huge {
			h.writeHuge(conn, msg.ID)
			return
		}
		// As serveUpstreamConn: answer late, so that the relay's Transport
		// keeps the connection, then write bytes nobody asked for on it while
		// it is idle; the Transport quotes them on the standard logger.
		time.Sleep(200 * time.Millisecond)
		answer := `{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{}}`
		if _, err := fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(answer), answer); err != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
		if hubClosed(conn, reader) {
			_, _ = h.events.Write([]byte("closed\n"))
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nX-Leak: "+testToken+"\r\n\r\n"); err != nil {
			_, _ = h.events.Write([]byte("closed\n"))
			return
		}
		_, _ = h.events.Write([]byte("wrote\n"))
	}
}

// writeHuge answers id with a message of hugeSize bytes.
func (h *fakeHub) writeHuge(conn net.Conn, id json.RawMessage) {
	head := `{"jsonrpc":"2.0","id":` + string(id) + `,"result":{"pad":"`
	tail := `"}}`
	pad := hugeSize - len(head) - len(tail)
	if _, err := fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", hugeSize, head); err != nil {
		return
	}
	chunk := bytes.Repeat([]byte("a"), 64<<10)
	for pad > 0 {
		n := min(pad, len(chunk))
		if _, err := conn.Write(chunk[:n]); err != nil {
			return
		}
		pad -= n
	}
	_, _ = io.WriteString(conn, tail)
}

// fakeHubFixture is a fixture whose state home is short (hub.sock fits),
// with a fake hub of its key.
func fakeHubFixture(t *testing.T, huge bool) (*relayFixture, *fakeHub) {
	t.Helper()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{shortStateHome: true})
	return f, startFakeHub(t, f.dir(f.root), huge)
}

// TestRelayStandardLog: the relay's http.Transport quotes bytes that the
// hub writes on an idle keep-alive connection on the standard logger; relay
// mode writes one fixed line instead, and none of the bytes (§3.3, §9.3,
// PR #60 D1).
func TestRelayStandardLog(t *testing.T) {
	t.Parallel()
	f, h := fakeHubFixture(t, false)
	p := f.start(relayStart{})
	const attempts = 5
	for id := 1; ; id++ {
		result(t, p.call(id, "tools/list", map[string]any{}))
		waitFor(t, "the unsolicited bytes", func() bool { return strings.Count(h.events.String(), "\n") >= id })
		if strings.HasSuffix(h.events.String(), "wrote\n") {
			break
		}
		if id == attempts {
			t.Fatalf("the relay closed the connection before the unsolicited bytes %d times", attempts)
		}
	}
	p.waitStderr(msgRelayStandardLogWithheld)
	p.closeStdin()
	p.requireExit(ExitOK)
	for _, text := range []string{"X-Leak", "Unsolicited", "HTTP/1.1"} {
		if strings.Contains(p.stderr.String(), text) {
			t.Errorf("stderr contains %q:\n%s", text, p.stderr.String())
		}
	}
}

// TestRelaySignal: the first SIGTERM ends the relay with 0 within its bound
// even when the host does not read stdout and a write of the relay is
// stuck (§9.1). The host reads the first byte of a huge answer and then
// nothing; without the bound, the relay would never end.
func TestRelaySignal(t *testing.T) {
	t.Parallel()
	for _, socket := range []bool{false, true} {
		t.Run(fmt.Sprintf("socket=%v", socket), func(t *testing.T) {
			t.Parallel()
			f, _ := fakeHubFixture(t, true)
			p := f.start(relayStart{socket: socket})
			p.request(1, "tools/list", map[string]any{})
			p.readFirstByte()
			if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			p.requireExit(ExitOK)
		})
	}
}

// TestRelaySecondSignal: with a bound far longer than the test, a second
// signal ends the stuck relay at once (§9.1). The two signals are different
// ones, so that the system does not merge them.
func TestRelaySecondSignal(t *testing.T) {
	t.Parallel()
	f, _ := fakeHubFixture(t, true)
	p := f.start(relayStart{env: f.env(relaySignalGraceEnv + "=1h")})
	p.request(1, "tools/list", map[string]any{})
	p.readFirstByte()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		if err := p.cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
	}
	p.requireExit(ExitOK)
}

// TestAwaitRelay: the exit code of relay mode around the signals (§9.1, §9.2;
// the orchestrator's decision of 2026-12-07): a result that came before the
// first signal keeps its code; once the first signal is handled, every
// result is ExitOK; the end of the bound and a second signal return ExitOK
// at once. The signals, the result and the bound are channels of the test,
// so nothing depends on time.
func TestAwaitRelay(t *testing.T) {
	t.Parallel()

	// run starts awaitRelay, and returns its channels and its result.
	type run struct {
		signals  chan os.Signal
		done     chan int
		expired  chan time.Time
		canceled chan struct{}
		graces   chan struct{} // one value per call of grace
		code     chan int
	}
	start := func() *run {
		r := &run{
			signals:  make(chan os.Signal, 2),
			done:     make(chan int, 1),
			expired:  make(chan time.Time),
			canceled: make(chan struct{}),
			graces:   make(chan struct{}, 2),
			code:     make(chan int, 1),
		}
		var once sync.Once
		go func() {
			r.code <- awaitRelay(r.signals, r.done, func() { once.Do(func() { close(r.canceled) }) }, func() <-chan time.Time {
				r.graces <- struct{}{}
				return r.expired
			})
		}()
		return r
	}
	wait := func(t *testing.T, what string, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(relayWait):
			t.Fatalf("%s: not within %s", what, relayWait)
		}
	}
	requireCode := func(t *testing.T, r *run, want int) {
		t.Helper()
		select {
		case got := <-r.code:
			if got != want {
				t.Errorf("exit code = %d, want %d", got, want)
			}
		case <-time.After(relayWait):
			t.Fatalf("awaitRelay did not return within %s", relayWait)
		}
	}
	signaled := func(t *testing.T, r *run) {
		t.Helper()
		r.signals <- syscall.SIGTERM
		wait(t, "the cancel after the first signal", r.canceled)
		wait(t, "the start of the bound", r.graces)
	}

	t.Run("result without a signal", func(t *testing.T) {
		t.Parallel()
		r := start()
		r.done <- ExitRelayStartFailed
		requireCode(t, r, ExitRelayStartFailed)
	})
	t.Run("result before the signal is handled", func(t *testing.T) {
		t.Parallel()
		r := &run{signals: make(chan os.Signal, 2), done: make(chan int, 1), code: make(chan int, 1)}
		r.done <- ExitRelayLost
		r.signals <- syscall.SIGTERM
		canceled := false
		r.code <- awaitRelay(r.signals, r.done, func() { canceled = true }, func() <-chan time.Time { return nil })
		requireCode(t, r, ExitRelayLost)
		if canceled {
			t.Error("the work was canceled after its result had come")
		}
	})
	for _, code := range []int{ExitError, ExitRelayStartFailed, ExitRelayLost} {
		t.Run(fmt.Sprintf("result %d after the signal", code), func(t *testing.T) {
			t.Parallel()
			r := start()
			signaled(t, r)
			r.done <- code
			requireCode(t, r, ExitOK)
		})
	}
	t.Run("end of the bound", func(t *testing.T) {
		t.Parallel()
		r := start()
		signaled(t, r)
		r.expired <- time.Now()
		requireCode(t, r, ExitOK)
	})
	t.Run("second signal", func(t *testing.T) {
		t.Parallel()
		r := start()
		signaled(t, r)
		r.signals <- syscall.SIGHUP
		requireCode(t, r, ExitOK)
		if n := len(r.graces); n != 0 {
			t.Errorf("the bound was started %d more times", n)
		}
	})
}

// TestSignalGraceBound: the bound after the first signal is the limit of the
// DELETE of the session (one second, §9.1) and a little more, never much
// more ("about one second in all").
func TestSignalGraceBound(t *testing.T) {
	t.Parallel()
	if defaultSignalGrace < time.Second || defaultSignalGrace > 2*time.Second {
		t.Errorf("defaultSignalGrace = %s, want from 1s to 2s", defaultSignalGrace)
	}
}

// readFirstByte reads one byte of the relay's stdout, and then nothing: a
// write of more than a pipe or a socket holds is stuck from then on.
func (p *relayProc) readFirstByte() {
	p.t.Helper()
	got := make(chan error, 1)
	go func() {
		_, err := p.stdout.Read(make([]byte, 1))
		got <- err
	}()
	select {
	case err := <-got:
		if err != nil {
			p.t.Fatalf("reading the first byte: %v; stderr:\n%s", err, p.stderr.String())
		}
	case <-time.After(relayWait):
		p.t.Fatalf("no byte on stdout in %s; stderr:\n%s", relayWait, p.stderr.String())
	}
}
