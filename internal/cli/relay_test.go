package cli

import (
	"bufio"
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
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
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

// Tests of relay mode (docs/dev/design/m2-relay/ §12.1, §12.2): the relay runs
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
// The only changes are signalGrace, from relaySignalGraceEnv, and the limit
// on respawns, which no production entry can change (docs/dev/design/m2-relay/
// §12.1).
func relayRole(args []string) int {
	if value := os.Getenv(relaySignalGraceEnv); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: invalid %s\n", relayRoleArg, relaySignalGraceEnv)
			return 64
		}
		signalGrace = d
	}
	// The limit on respawns (§12.1): relayRespawnWindowEnv (a Go duration) and
	// relayMaxRespawnsEnv (a number), in relay_respawn_test.go.
	if value := os.Getenv(relayRespawnWindowEnv); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: invalid %s\n", relayRoleArg, relayRespawnWindowEnv)
			return 64
		}
		respawnWindow = d
	}
	if value := os.Getenv(relayMaxRespawnsEnv); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: invalid %s\n", relayRoleArg, relayMaxRespawnsEnv)
			return 64
		}
		maxRespawns = n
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
// fake upstream (docs/dev/test-doubles/ §6).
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
}

// fixtureOptions changes a fixture.
type fixtureOptions struct {
	// ref is the reference of the token; "" is relayTokenRef.
	ref string
	// shortStateHome puts XDG_STATE_HOME in a short directory, so that
	// hub.sock fits; otherwise it is below t.TempDir(), and on macOS the
	// fallback socket below TMPDIR is used (§12.2).
	shortStateHome bool
	// stopFile (exec only) runs the upstream as cli-test-stoppable-upstream:
	// every upstream of the definition stops once this file exists.
	stopFile string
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
	if o.stopFile != "" {
		if f.kind != config.KindExec {
			f.t.Fatal("a stop file is for an exec upstream")
		}
		fakeArg := `args = ["` + fakeupstream.ChildArg + `", `
		if !strings.Contains(text, fakeArg) {
			f.t.Fatal("the definition has no args of the fake upstream")
		}
		text = strings.Replace(text, fakeArg, `args = ["`+stoppableUpstreamRoleArg+`", `+strconv.Quote(o.stopFile)+`, `, 1)
	}
	return strings.NewReplacer("@EXE@", strconv.Quote(f.exe), "@REF@", ref, "@LIFETIME@", "10m").Replace(text)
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

// key returns the key of the server definition below root as it is now.
func (f *relayFixture) key(root string) string {
	f.t.Helper()
	data, err := os.ReadFile(f.configPath(root))
	if err != nil {
		f.t.Fatal(err)
	}
	return state.Key(root, relayName, data)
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
// it to the hub with only PWD set. It has no GORACE: the relay and the hub are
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

// requireDoubles checks the PATH of env, as the relay and the hub complete
// and clean it (completeDirs is nil in the test process and in the relay
// role; D20, D29): `op` and `git` resolve to the test doubles, and so does
// `docker` for a docker fixture. env has no GORACE.
func (f *relayFixture) requireDoubles(env []string) {
	f.t.Helper()
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, completeDirs))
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
	// Every state directory below the state home, not only those the test
	// asked for: a test that ended early must not leave a hub behind.
	entries, err := os.ReadDir(filepath.Join(f.stateHome, "mcp-repo-relay"))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			f.t.Errorf("listing the state directories: %v", err)
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		key := entry.Name()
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
	for !f.lockFree(dir) {
		if pid == 0 {
			if pid = hubPID(dir); pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGTERM)
				deadline = time.Now().Add(hub.StopBudget(f.kind) + 5*time.Second)
			}
		}
		if time.Now().After(deadline) {
			f.killHub(dir, pid)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// killHub is the last resort of stopHub: SIGKILL to the hub of dir, if the
// lock is still held and the health (also "stopping") still names the same
// process, and a wait until the lock is free.
func (f *relayFixture) killHub(dir *state.Dir, pid int) {
	f.t.Errorf("the hub of %s did not end", dir.Key)
	if f.lockFree(dir) {
		return
	}
	again := hubPID(dir)
	if again <= 0 || (pid > 0 && again != pid) {
		f.t.Errorf("no hub to send SIGKILL to (health pid %d, before %d)", again, pid)
		return
	}
	f.t.Logf("sending SIGKILL to the hub of %s (pid %d)", dir.Key, again)
	_ = syscall.Kill(again, syscall.SIGKILL)
	deadline := time.Now().Add(relayWait)
	for !f.lockFree(dir) {
		if time.Now().After(deadline) {
			f.t.Errorf("the lock of %s is still held %s after SIGKILL", dir.Key, relayWait)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// lockFree reports whether nobody holds the lock of dir (it takes the lock
// and releases it). An error fails the test and counts as free.
func (f *relayFixture) lockFree(dir *state.Dir) bool {
	lock, got, err := dir.TryLock()
	if err != nil {
		f.t.Errorf("lock of %s: %v", dir.Key, err)
		return true
	}
	if got {
		_ = lock.Close()
	}
	return got
}

// healthPID returns the pid in the health of a usable hub of dir (200), or 0.
func healthPID(dir *state.Dir) int {
	health, status, ok := dirHealth(dir)
	if !ok || status != http.StatusOK || health.Key != dir.Key {
		return 0
	}
	return health.PID
}

// hubPID returns the pid in the health of the hub of dir, also while it
// stops (503 "stopping", or after its upstream exited): the process that
// holds the lock, for the cleanup. 0 when there is no answer of the key.
func hubPID(dir *state.Dir) int {
	health, status, ok := dirHealth(dir)
	if !ok || health.Key != dir.Key || health.PID <= 0 {
		return 0
	}
	if status != http.StatusOK && status != http.StatusServiceUnavailable {
		return 0
	}
	return health.PID
}

// dirHealth reads the health of the hub of dir, at the socket the relay
// uses: the answer, its status, and whether there was an answer that could
// be read.
func dirHealth(dir *state.Dir) (hub.Health, int, bool) {
	path, ok, err := dir.SocketPath(hub.SocketPathLimit())
	if err != nil || !ok {
		return hub.Health{}, 0, false
	}
	client := unixClient(path)
	defer client.CloseIdleConnections()
	client.Timeout = 2 * time.Second
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		return hub.Health{}, 0, false
	}
	defer func() { _ = resp.Body.Close() }()
	var health hub.Health
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return hub.Health{}, 0, false
	}
	return health, resp.StatusCode, true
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
	// MkdirTemp makes it 0700. Below TMPDIR first; only when that is too long
	// as well, below /tmp.
	for _, base := range []string{"", "/tmp"} {
		short, err := os.MkdirTemp(base, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(short) })
		if len(short)+extra <= limit {
			return short
		}
	}
	t.Fatalf("no short directory for a socket of %d bytes more, below TMPDIR or /tmp", extra)
	return ""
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
// Cursor pass them (docs/dev/host-protocol-probe/, C7).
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
	// partial is what stdout had after its last line break, at its end: not
	// a line. Set before lines is closed.
	partial string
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
		p.waitCopied()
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
	p.startReader()
	select {
	case line, ok := <-p.lines:
		if !ok {
			p.t.Fatalf("the relay closed stdout (after %q without a line break); stderr:\n%s", p.partial, p.stderr.String())
		}
		return line
	case <-time.After(relayWait):
		p.t.Fatalf("no line from the relay in %s; stderr:\n%s", relayWait, p.stderr.String())
		return ""
	}
}

// startReader starts the reader of the relay's stdout, once: every complete
// line goes to p.lines (and to p.seen), which is closed at the end of
// stdout. Bytes after the last line break are no line: they go to p.partial
// (and p.seen).
func (p *relayProc) startReader() {
	p.readOnce.Do(func() {
		p.lines = make(chan string, 64)
		go func() {
			defer close(p.lines)
			r := bufio.NewReaderSize(p.stdout, 64<<10)
			for {
				line, err := r.ReadString('\n')
				if line != "" {
					_, _ = p.seen.Write([]byte(line))
				}
				if err != nil {
					p.partial = line
					return
				}
				p.lines <- strings.TrimSuffix(line, "\n")
			}
		}()
	})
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
		p.waitCopied()
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(relayWait):
		p.t.Fatalf("the relay did not end in %s; stderr:\n%s", relayWait, p.stderr.String())
		return -1
	}
}

// waitCopied waits until the relay's stderr has ended (its last holder
// closed it), at most relayWait: a descendant that kept it would hold the
// test otherwise.
func (p *relayProc) waitCopied() {
	p.t.Helper()
	select {
	case <-p.copied:
	case <-time.After(relayWait):
		p.t.Errorf("the relay's stderr did not end within %s (another process holds it?)", relayWait)
	}
}

// rest reads the relay's stdout until its end (EOF), and returns the lines
// that were not read yet. Bytes after the last line break fail the test.
func (p *relayProc) rest() []string {
	p.t.Helper()
	p.startReader()
	var lines []string
	deadline := time.After(relayWait)
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				if p.partial != "" {
					p.t.Errorf("stdout ends with %q, without a line break", p.partial)
				}
				return lines
			}
			lines = append(lines, line)
		case <-deadline:
			p.t.Fatalf("the relay's stdout did not end within %s; stderr:\n%s", relayWait, p.stderr.String())
			return nil
		}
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
	if err := echoError(res); err != nil {
		t.Error(err)
	}
}

// echoError returns why res, the result of a tools/call of the echo tool, does
// not show the injected Authorization at the upstream, or nil.
func echoError(res any) error {
	data, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("the result of the echo tool: %w", err)
	}
	var raw struct {
		IsError           bool                    `json:"isError"`
		StructuredContent fakeupstream.EchoResult `json:"structuredContent"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("the result of the echo tool: %w", err)
	}
	if raw.IsError {
		return fmt.Errorf("the echo tool returned an error result (result %s)", data)
	}
	if !raw.StructuredContent.Authorization.MatchesExpected {
		return fmt.Errorf("the upstream did not get the injected Authorization (result %s)", data)
	}
	return nil
}

// ---- an MCP client of the Go SDK, as the host ----

// sdkHost is a host of the MCP Go SDK whose server is a relay process,
// started by mcp.CommandTransport.
type sdkHost struct {
	cmd     *exec.Cmd
	stderr  *syncBuffer
	ctx     context.Context
	cancel  context.CancelFunc
	session *mcp.ClientSession
}

// openSDK runs the flow of the completion criterion through a new relay
// process, and leaves the session open: the SDK's handshake (it asks
// server/discover first, then initialize), tools/list, and tools/call of the
// echo tool, whose Authorization must match. It returns an error instead of
// failing the test, so that other goroutines than the test's may call it
// (env must not be nil then); after an error the relay is ended.
func (f *relayFixture) openSDK(env []string) (*sdkHost, error) {
	cmd, errBuf := f.command(f.root, env, relayName)
	f.t.Cleanup(func() {
		if cmd.Process != nil && cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
		}
		raceexit.RequireNoReport(f.t, "stderr of the relay", errBuf.String())
		requireNoToken(f.t, "stderr of the relay", errBuf.String())
	})
	h := &sdkHost{cmd: cmd, stderr: errBuf}
	h.ctx, h.cancel = context.WithTimeout(context.Background(), relayWait)
	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test-host", Version: "0"}, nil)
	session, err := client.Connect(h.ctx, &mcp.CommandTransport{Command: cmd, TerminateDuration: relayWait}, nil)
	if err != nil {
		h.cancel()
		return nil, fmt.Errorf("connecting through the relay: %w; stderr:\n%s", err, errBuf.String())
	}
	h.session = session
	if err := h.flow(); err != nil {
		_, _ = h.close()
		return nil, fmt.Errorf("%w; stderr:\n%s", err, errBuf.String())
	}
	return h, nil
}

// flow is tools/list and tools/call of the echo tool.
func (h *sdkHost) flow() error {
	tools, err := h.session.ListTools(h.ctx, &mcp.ListToolsParams{})
	switch {
	case err != nil:
		return fmt.Errorf("tools/list through the relay: %w", err)
	case len(tools.Tools) != 1 || tools.Tools[0].Name != fakeupstream.ToolName:
		return fmt.Errorf("tools/list returned %d tools, want only %s", len(tools.Tools), fakeupstream.ToolName)
	}
	res, err := h.session.CallTool(h.ctx, &mcp.CallToolParams{Name: fakeupstream.ToolName})
	if err != nil {
		return fmt.Errorf("tools/call through the relay: %w", err)
	}
	if res.IsError {
		return errors.New("tools/call through the relay: an error result")
	}
	return echoError(res)
}

// close closes the session (stdin of the relay ends) and returns the exit
// code of the relay.
func (h *sdkHost) close() (int, error) {
	defer h.cancel()
	_ = h.session.Close()
	if h.cmd.ProcessState == nil {
		return -1, fmt.Errorf("the relay did not end after the session was closed; stderr:\n%s", h.stderr.String())
	}
	return h.cmd.ProcessState.ExitCode(), nil
}

// sdkSession runs the flow through a new relay process and closes it; it
// returns an error unless all went well and the relay ended with 0, and the
// stderr of the relay. Any goroutine may call it (env must not be nil).
func (f *relayFixture) sdkSession(env []string) (stderr string, err error) {
	h, err := f.openSDK(env)
	if err != nil {
		return "", err
	}
	code, err := h.close()
	if err != nil {
		return h.stderr.String(), err
	}
	if code != ExitOK {
		return h.stderr.String(), fmt.Errorf("exit code of the relay = %d, want %d; stderr:\n%s", code, ExitOK, h.stderr.String())
	}
	return h.stderr.String(), nil
}

// requireSDKSession runs sdkSession in the test's goroutine, and fails the
// test on an error, unless the port of an upstream was taken (portTaken, for
// the current definition of f.root): then it returns true, for
// retryTakenPort.
func (f *relayFixture) requireSDKSession() (taken bool) {
	f.t.Helper()
	_, err := f.sdkSession(f.env())
	if f.portTaken(f.dir(f.root)) {
		return true
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return false
}

// ---- the port of an exec upstream, taken by something else ----

// retryTakenPort returns the function of a parallel test that runs body, and
// runs it again from the start, up to portAttempts times in all, when body
// returns true: something else (an upstream of a parallel test, say) took the
// port that a hub had picked for its exec upstream, before the upstream bound
// it (docs/dev/design/m1-hub/ §5.1). The hub does not try again, and no relay
// test is about that. body makes a new fixture each time: the relay starts
// hubs by itself, and the tests count their starts and the calls of op read,
// so an attempt cannot go on halfway.
//
// body returns true only when portTaken says so, which it asks once a relay
// has answered (or a session is over) and before it checks anything that
// depends on the start of a hub. Any other failure fails the test at once.
func retryTakenPort(body func(t *testing.T) (taken bool)) func(t *testing.T) {
	return func(t *testing.T) {
		t.Parallel()
		for attempt := 1; body(t); attempt++ {
			if attempt == portAttempts {
				t.Fatalf("the port of the upstream was taken in each of %d attempts", attempt)
			}
			t.Log("the port of the upstream was taken; running the test again from the start")
		}
	}
}

// portTaken reports whether hub.log of dir tells that an exec upstream could
// not bind its port. The fake docker binds the port itself and keeps it, so a
// docker fixture has no such race.
func (f *relayFixture) portTaken(dir *state.Dir) bool {
	f.t.Helper()
	if f.kind != config.KindExec {
		return false
	}
	data, err := os.ReadFile(dir.LogPath())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			f.t.Errorf("hub.log: %v", err)
		}
		return false
	}
	return bindFailedLine.Match(data)
}

// bindFailedLine matches the line of hub.log for the failed bind of an
// upstream: its own output, not what the hub says (a failed bind of hub.sock,
// say, is not this race).
var bindFailedLine = regexp.MustCompile(`(?m)^time=\S+ level=INFO msg="upstream output" .*address already in use`)

// TestBindFailedLine: only an upstream that says that its port is taken makes
// a test run again.
func TestBindFailedLine(t *testing.T) {
	t.Parallel()
	const bind = "listen tcp 127.0.0.1:4242: bind: address already in use"
	for _, tt := range []struct {
		name string
		log  func(l *slog.Logger)
		want bool
	}{
		{"output of the upstream", func(l *slog.Logger) {
			l.Info("upstream process started", "pid", 1)
			l.Info("upstream output", "line", "fake: "+bind)
		}, true},
		{"other output", func(l *slog.Logger) { l.Info("upstream output", "line", "listening on 127.0.0.1:4242") }, false},
		{"a line of the hub", func(l *slog.Logger) { l.Error("the hub cannot listen", "err", bind) }, false},
		{"on two lines", func(l *slog.Logger) {
			l.Info("upstream output", "line", "x")
			l.Error("the hub cannot listen", "err", bind)
		}, false},
		{"nothing", func(*slog.Logger) {}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			tt.log(slog.New(slog.NewTextHandler(&log, nil)))
			if got := bindFailedLine.Match(log.Bytes()); got != tt.want {
				t.Errorf("match = %v, want %v:\n%s", got, tt.want, log.String())
			}
		})
	}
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

// TestRelayHostSequence is what the hosts send (docs/dev/host-protocol-probe/):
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
		t.Run(string(tt.kind)+"/"+stdio+"/"+tt.version, retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, tt.kind, fixtureOptions{})
			dir := f.dir(f.root)
			release := holdLock(t, dir)
			p := f.start(relayStart{socket: tt.socket})
			p.waitStderr("waiting for the hub for")

			// The answer of §10.2 (docs/dev/design/m2-relay/: code -32601; the
			// relay's own tests pin its constant).
			code, _ := errorOf(t, p.call(1, "server/discover", map[string]any{}))
			if code != -32601 {
				t.Errorf("server/discover: code %d, want -32601", code)
			}
			release()

			answer := p.call(2, "initialize", initializeParams(tt.version))
			if f.portTaken(dir) {
				return true
			}
			res := result(t, answer)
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
			return false
		}))
	}
}

// relayKinds are the kinds of upstream of the completion criteria: every
// test of §12.1 runs with both (docs/dev/design/m2-relay/ §12.1).
var relayKinds = []config.Kind{config.KindExec, config.KindDocker}

// TestRelayParallel is the first completion criterion: N relays of the same
// root and server start at once; all succeed, through one hub. While all N
// sessions are open, the health of the hub that the relays use (the socket
// recorded in their state directory, the only path a relay uses) is asked N
// times: one positive pid every time, with the lock held; SIGTERM to that
// pid frees the lock. (Which hub each relay used is not visible from outside
// the relay; the test sees one key, one state directory and socket, one op
// read, one upstream start, and that pid.)
func TestRelayParallel(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, kind, fixtureOptions{})
			dir := f.dir(f.root)
			env := f.env()
			hosts := make([]*sdkHost, parallelRelays)
			errs := make([]error, parallelRelays)
			var wg sync.WaitGroup
			for i := range parallelRelays {
				wg.Go(func() { hosts[i], errs[i] = f.openSDK(env) })
			}
			wg.Wait()
			if f.portTaken(dir) {
				for _, h := range hosts {
					if h != nil {
						_, _ = h.close()
					}
				}
				return true
			}
			for i, err := range errs {
				if err != nil {
					t.Errorf("relay %d: %v", i, err)
				}
			}

			pids := map[int]int{}
			for _, h := range hosts {
				if h != nil {
					pids[healthPID(dir)]++
				}
			}
			hubPid := 0
			for pid := range pids {
				hubPid = pid
			}
			if len(pids) != 1 || hubPid <= 0 {
				t.Errorf("the health of the hub, once per open session, gave the pids %v; want all the same, and positive", pids)
			}
			if f.lockFree(dir) {
				t.Error("nobody holds the lock of the key while the sessions are open")
			}

			for i, h := range hosts {
				if h == nil {
					continue
				}
				code, err := h.close()
				if err != nil || code != ExitOK {
					t.Errorf("relay %d: exit code %d (%v), want %d; stderr:\n%s", i, code, err, ExitOK, h.stderr.String())
				}
			}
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

			// The process of that pid is the one that holds the lock: once it
			// gets SIGTERM, the lock becomes free. The health is read again
			// just before, so that the signal goes to the hub of the key.
			if hubPid > 0 {
				if again := healthPID(dir); again != hubPid {
					t.Fatalf("after the sessions, the health gives the pid %d, before %d", again, hubPid)
				}
				if err := syscall.Kill(hubPid, syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "the lock after SIGTERM to the hub of the health's pid", func() bool { return f.lockFree(dir) })
			}
			return false
		}))
	}
}

// TestRelayRoots: two repo roots (one from git, one from --root) give two
// keys, two state directories and two hubs.
func TestRelayRoots(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, kind, fixtureOptions{})
			other := filepath.Join(realDir(t, t.TempDir()), "repo2")
			data, err := os.ReadFile(f.configPath(f.root))
			if err != nil {
				t.Fatal(err)
			}
			f.writeConfig(other, string(data))

			if f.requireSDKSession() {
				return true
			}
			cmd, _ := f.command(t.TempDir(), f.env(), relayName, "--root", other)
			p := startRelayCmd(t, cmd, false)
			answer := p.call(1, "initialize", initializeParams("2025-11-25"))
			first, second := f.dir(f.root), f.dir(other)
			if f.portTaken(second) {
				return true
			}
			result(t, answer)
			p.closeStdin()
			p.requireExit(ExitOK)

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
			return false
		}))
	}
}

// TestRelayRootSpelling: the hub gets the root in the spelling of the relay,
// whatever the relay's PWD and working directory are, so it computes the same
// key and starts (bindStateDir). On a volume that ignores case (the default
// on macOS), one folder has several spellings, and each spelling of the root
// is a key of its own; the rows with another case are skipped on a volume
// that does not. A symbolic link to the root gives the key of its target.
func TestRelayRootSpelling(t *testing.T) {
	t.Parallel()
	// The folder is <base>/repo on the disk.
	disk := func(f *relayFixture) string { return f.root }
	upper := func(f *relayFixture) string { return filepath.Join(filepath.Dir(f.root), "REPO") }
	link := func(f *relayFixture) string { return filepath.Join(filepath.Dir(f.root), "linked-root") }
	elsewhere := func(f *relayFixture) string { return f.home }
	for _, tt := range []struct {
		name string
		// foldsCase: the row needs a volume that ignores case.
		foldsCase bool
		// wd is the working directory of the relay, and its PWD, as after cd
		// in a shell.
		wd func(*relayFixture) string
		// rootFlag is --root; nil is none (the fake git prints the spelling on
		// the disk, as git does).
		rootFlag func(*relayFixture) string
		// want is the root whose key the hub has.
		want func(*relayFixture) string
	}{
		{"root flag in another case from another folder", true, elsewhere, upper, upper},
		{"git from the folder in another case", true, upper, nil, disk},
		{"root flag and folder in another case", true, upper, upper, upper},
		{"root flag from the folder in another case", true, upper, disk, disk},
		{"root flag of a link from the link", false, link, link, disk},
		{"git from the link", false, link, nil, disk},
	} {
		t.Run(tt.name, retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, config.KindExec, fixtureOptions{})
			if tt.foldsCase {
				requireFoldsCase(t, f.root, upper(f))
			}
			if err := os.Symlink(f.root, link(f)); err != nil {
				t.Fatal(err)
			}
			wd := tt.wd(f)
			var args []string
			if tt.rootFlag != nil {
				args = []string{"--root", tt.rootFlag(f)}
			}
			p := f.start(relayStart{dir: wd, env: f.env("PWD=" + wd), args: args})
			answer := p.call(1, "initialize", initializeParams("2025-11-25"))
			want := tt.want(f)
			dir := f.dir(want)
			if f.portTaken(dir) {
				return true
			}
			result(t, answer)
			p.closeStdin()
			p.requireExit(ExitOK)

			if n := readyLines(dir); n != 1 {
				t.Errorf("hub.log of the key of %q has %d ready lines, want 1", want, n)
			}
			if m, err := dir.ReadMeta(); err != nil || m == nil || m.Root != want {
				t.Errorf("meta.json = %+v, %v; want the root %q", m, err, want)
			}
			return false
		}))
	}
}

// requireFoldsCase skips the test when other, the path of the folder dir with
// another case, does not exist: the volume of the test tells case apart.
func requireFoldsCase(t *testing.T, dir, other string) {
	t.Helper()
	want, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(other)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("the volume of the temporary directory is case-sensitive")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(want, got) {
		t.Fatalf("%q is not the folder %q", other, dir)
	}
}

// TestRelayConfigChange: a changed server definition (one more line break)
// is another key, so the next relay starts another hub; the first one goes
// on.
func TestRelayConfigChange(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, kind, fixtureOptions{})
			if f.requireSDKSession() {
				return true
			}
			first := f.dir(f.root)
			data, err := os.ReadFile(f.configPath(f.root))
			if err != nil {
				t.Fatal(err)
			}
			f.writeConfig(f.root, string(data)+"\n")
			if f.requireSDKSession() {
				return true
			}
			second := f.dir(f.root)

			if first.Key == second.Key {
				t.Fatalf("the changed definition has the same key %s", first.Key)
			}
			if n := len(f.op.ReadCalls()); n != 2 {
				t.Errorf("op read was called %d times, want 2", n)
			}
			if health, status, ok := dirHealth(first); !ok || status != http.StatusOK || health.Key != first.Key {
				t.Errorf("the first hub does not answer any more: %+v, %d, %v", health, status, ok)
			}
			return false
		}))
	}
}

// gatedTokenRef is the reference of the token in the tests that hold `op
// read` at the gate of the op mock. It has no value until the test sets one
// right before it opens the gate: a mock that read it earlier, without
// waiting, cannot succeed.
const gatedTokenRef = "op://Vault/Gated/token"

// TestRelayApprovalWait: while the hub waits for the approval (the op mock
// holds `op read` at its gate), a second relay does not start a hub; it
// waits, and both succeed. The test opens the gate only after it saw the
// second relay wait.
func TestRelayApprovalWait(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, kind, fixtureOptions{ref: gatedTokenRef})
			f.op.SetGate()
			env := f.env()
			first := f.start(relayStart{env: env})
			first.request(1, "initialize", initializeParams("2025-11-25"))
			waitFor(t, "op read held at the gate", func() bool { return f.op.GateWaits() == 1 })
			second := f.start(relayStart{env: env})
			second.request(1, "initialize", initializeParams("2025-11-25"))
			second.waitStderr("waiting for the hub for")
			if n := readyLines(f.dir(f.root)); n != 0 {
				t.Fatalf("the hub was ready before the gate was opened (%d ready lines); the case is not shown", n)
			}
			select {
			case <-first.done:
				t.Fatal("the first relay ended before the gate was opened")
			default:
			}
			f.op.SetSecret(gatedTokenRef, testToken)
			f.op.OpenGate()

			for _, p := range []*relayProc{first, second} {
				answer := p.answer(1)
				if f.portTaken(f.dir(f.root)) {
					return true
				}
				result(t, answer)
				p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
				tools, _ := result(t, p.call(2, "tools/list", map[string]any{}))["tools"].([]any)
				var name any
				if len(tools) == 1 {
					tool, _ := tools[0].(map[string]any)
					name = tool["name"]
				}
				if name != fakeupstream.ToolName {
					t.Errorf("tools/list: %v, want only %s", tools, fakeupstream.ToolName)
				}
				requireEcho(t, result(t, p.call(3, "tools/call", map[string]any{"name": fakeupstream.ToolName, "arguments": map[string]any{}})))
				p.closeStdin()
				p.requireExit(ExitOK)
			}

			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1", n)
			}
			if n := readyLines(f.dir(f.root)); n != 1 {
				t.Errorf("hub.log has %d ready lines, want 1", n)
			}
			return false
		}))
	}
}

// TestRelayEndWhileWaiting: a relay whose stdin closes while its hub waits
// for the approval ends with 0 and leaves the hub starting (B1 = L1); the
// next relay uses that hub. The op mock holds `op read` at its gate until
// the relay has ended.
func TestRelayEndWhileWaiting(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			f := newRelayFixture(t, kind, fixtureOptions{ref: gatedTokenRef})
			f.op.SetGate()
			dir := f.dir(f.root)
			p := f.start(relayStart{})
			p.request(1, "initialize", initializeParams("2025-11-25"))
			waitFor(t, "op read held at the gate", func() bool { return f.op.GateWaits() == 1 })
			p.closeStdin()
			p.requireExit(ExitOK)
			if n := readyLines(dir); n != 0 {
				t.Fatalf("the hub was ready before the relay ended (%d ready lines); the case is not shown", n)
			}
			if f.lockFree(dir) {
				t.Fatal("the hub that the relay started did not outlive it")
			}
			f.op.SetSecret(gatedTokenRef, testToken)
			f.op.OpenGate()

			if f.requireSDKSession() {
				return true
			}
			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1", n)
			}
			if n := readyLines(dir); n != 1 {
				t.Errorf("hub.log has %d ready lines, want 1", n)
			}
			return false
		}))
	}
}

// unsetTokenEnv is the variable of an env: reference that no relay gets.
const unsetTokenEnv = "CLI_TEST_UNSET_TOKEN"

// requireStartError checks that line is the complete error of §7.4 for a
// start that failed, for the request with id 1: the members jsonrpc, id and
// error, and in error the code, the message and the data, and nothing else.
func requireStartError(t *testing.T, line string) {
	t.Helper()
	var msg map[string]any
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Errorf("not JSON: %q", line)
		return
	}
	want := map[string]any{
		"jsonrpc": "2.0",
		"id":      float64(1),
		"error": map[string]any{
			"code":    float64(-32603),
			"message": "mcp-repo-relay: the hub is not available",
			"data":    map[string]any{"reason": "hub_unavailable", "source": "mcp-repo-relay"},
		},
	}
	if !reflect.DeepEqual(msg, want) {
		t.Errorf("answer = %s, want %v", line, want)
	}
}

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
		want     int // the exit code, as a number (§9.2)
		hubLine  string
		opCalls  int
		waitLine string
	}{
		{name: "denied/exec", kind: config.KindExec, denied: true, want: 2, hubLine: "reading a secret failed", opCalls: 1, waitLine: "failed (exit status 2)"},
		{name: "denied/docker", kind: config.KindDocker, denied: true, want: 2, hubLine: "reading a secret failed", opCalls: 1, waitLine: "failed (exit status 2)"},
		{name: "exit1/exec", kind: config.KindExec, ref: "env:" + unsetTokenEnv, want: 1, hubLine: "the environment variable is not set", opCalls: 0, waitLine: "failed (exit status 1)"},
		{name: "exit1/docker", kind: config.KindDocker, ref: "env:" + unsetTokenEnv, want: 1, hubLine: "the environment variable is not set", opCalls: 0, waitLine: "failed (exit status 1)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, tt.kind, fixtureOptions{ref: tt.ref})
			if tt.denied {
				f.op.SetFail(opmock.FailDenied)
			}
			dir := f.dir(f.root)
			// Both relays wait for "another session" (the test holds the
			// lock). The answer to server/discover, sent after initialize,
			// shows that the relay has read initialize and keeps it for
			// the hub. Once the lock is free, one of them starts the hub;
			// the other waits for it.
			release := holdLock(t, dir)
			relays := []*relayProc{f.start(relayStart{}), f.start(relayStart{})}
			for _, p := range relays {
				p.request(1, "initialize", initializeParams("2025-11-25"))
				p.waitStderr("waiting for the hub for")
				// The very next line of stdout is the answer to
				// server/discover: nothing for initialize came before it.
				p.request(2, "server/discover", map[string]any{})
				line := p.next()
				var msg map[string]any
				if err := json.Unmarshal([]byte(line), &msg); err != nil {
					t.Fatalf("the relay wrote a line that is not JSON: %q", line)
				}
				if id, _ := msg["id"].(float64); id != 2 {
					t.Fatalf("the first line on stdout is %s, want the answer to server/discover (id 2)", line)
				}
				if code, _ := errorOf(t, msg); code != -32601 {
					t.Fatalf("server/discover: code %d, want -32601", code)
				}
			}
			release()

			starters := 0
			for _, p := range relays {
				// Everything the relay writes to stdout until it ends: one
				// complete error of §7.4 for initialize, and nothing else.
				lines := p.rest()
				if len(lines) != 1 {
					t.Errorf("after server/discover, the relay wrote %d lines, want 1:\n%s", len(lines), strings.Join(lines, "\n"))
				}
				for _, line := range lines {
					requireStartError(t, line)
				}
				if code := p.wait(); code != tt.want {
					t.Errorf("exit code of the relay = %d, want %d; stderr:\n%s", code, tt.want, p.stderr.String())
				}
				stderr := p.stderr.String()
				requireNoToken(t, "stdout of the relay", p.seen.String())
				requireNoToken(t, "stderr of the relay", stderr)
				if strings.Contains(stderr, "the log of the hub: ") {
					starters++
					if !strings.Contains(stderr, tt.hubLine) || !strings.Contains(stderr, dir.LogPath()) {
						t.Errorf("stderr of the relay that started the hub has not the hub's line %q and hub.log:\n%s", tt.hubLine, stderr)
					}
					// The start writes the hub's lines and the path of
					// hub.log; the error of the relay comes after them.
					logLine := strings.Index(stderr, "mcp-repo-relay: the log of the hub: ")
					errLine := strings.Index(stderr, "mcp-repo-relay: the hub for \""+relayName+"\" ")
					if errLine < 0 || errLine < logLine {
						t.Errorf("the error of the relay is not after the path of hub.log:\n%s", stderr)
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
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			// The upstream of the killed hub is left behind (its cleanup is
			// M3's): the test ends it. An exec upstream stops by itself once
			// the stop file exists (made before the hubs are stopped: the
			// cleanups run in the reverse order); the fake docker ends its
			// containers at the end of the test.
			var o fixtureOptions
			if kind == config.KindExec {
				o.stopFile = filepath.Join(t.TempDir(), "stop")
			}
			f := newRelayFixture(t, kind, o)
			if o.stopFile != "" {
				t.Cleanup(func() {
					if err := os.WriteFile(o.stopFile, nil, 0o600); err != nil {
						t.Error(err)
					}
				})
			}
			dir := f.dir(f.root)
			if f.requireSDKSession() {
				return true
			}
			pid := healthPID(dir)
			if pid <= 0 {
				t.Fatal("no pid in the health of the hub")
			}
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the lock of the killed hub", func() bool { return f.lockFree(dir) })

			if f.requireSDKSession() {
				return true
			}
			if n := len(f.op.ReadCalls()); n != 2 {
				t.Errorf("op read was called %d times, want 2", n)
			}
			if got := healthPID(dir); got <= 0 || got == pid {
				t.Errorf("pid of the new hub = %d (the killed one was %d)", got, pid)
			}
			return false
		}))
	}
}

// upstreamStarted matches the line of hub.log for the start of an upstream:
// the upstream process (exec) or `docker run` (docker).
var upstreamStarted = regexp.MustCompile(`(?m)^time=\S+ level=INFO msg="(?:upstream process started|docker run started)" `)

// requireUpstreamStarts checks that the hubs of dir started n upstreams and
// became ready n times, as hub.log tells (and, for docker, `docker run` was
// called n times).
func (f *relayFixture) requireUpstreamStarts(dir *state.Dir, n int) {
	f.t.Helper()
	data, err := os.ReadFile(dir.LogPath())
	if err != nil {
		f.t.Fatal(err)
	}
	if got := len(upstreamStarted.FindAll(data, -1)); got != n {
		f.t.Errorf("hub.log has %d starts of an upstream, want %d", got, n)
	}
	if got := readyLines(dir); got != n {
		f.t.Errorf("hub.log has %d ready lines, want %d", got, n)
	}
	if f.docker != nil {
		if got := len(f.docker.RunCalls()); got != n {
			f.t.Errorf("docker run was called %d times, want %d", got, n)
		}
	}
}

// TestRelayLostHub: when the upstream ends while the relay runs, the hub ends
// with exit code 3 (§12.1), and the next request makes the relay start the
// hub again, and gets its answer from the new hub (§8, B2 = K1), with the
// limit of production (3 in 10 minutes): op read twice, one line in the
// record of respawns, and the relay ends with 0 when stdin ends. The test
// ends the upstream once the relay has used it (endUpstream: the stop file
// for exec, `docker stop` of the fake docker); the upstream of the new hub
// lives on.
func TestRelayLostHub(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), retryTakenPort(func(t *testing.T) (taken bool) {
			var o fixtureOptions
			if kind == config.KindExec {
				o.stopFile = filepath.Join(t.TempDir(), "stop")
			}
			f := newRelayFixture(t, kind, o)
			dir := f.dir(f.root)
			p := f.start(relayStart{})
			answer := p.call(1, "initialize", initializeParams("2025-11-25"))
			if f.portTaken(dir) {
				return true
			}
			result(t, answer)
			p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			result(t, p.call(2, "tools/list", map[string]any{}))
			first := healthPID(dir)

			f.endUpstream(dir, o.stopFile)
			answer = p.call(3, "tools/call", map[string]any{"name": fakeupstream.ToolName})
			if f.portTaken(dir) {
				return true
			}
			requireEcho(t, result(t, answer))
			if got := healthPID(dir); got <= 0 || got == first {
				t.Errorf("pid of the new hub = %d (the first one was %d)", got, first)
			}
			p.closeStdin()
			p.requireExit(ExitOK)
			if n := len(f.op.ReadCalls()); n != 2 {
				t.Errorf("op read was called %d times, want 2", n)
			}
			if n := len(respawnLines(t, dir)); n != 1 {
				t.Errorf("the record of respawns has %d lines, want 1", n)
			}
			f.requireUpstreamStarts(dir, 2)
			return false
		}))
	}
}

// ---- a hub of the test process, for what a real hub does not do ----

// fakeHub serves the socket of a state directory as a usable hub of its key
// (the relay then starts none): GET of the health, POST /mcp and DELETE
// /mcp, as its mode says. What it sees goes to events, one line each.
type fakeHub struct {
	t      *testing.T
	key    string
	mode   fakeHubMode
	events *syncBuffer
}

// fakeHubMode is what a fakeHub does. A request with an id gets an empty
// result (initialize: a result of initialize) unless a field says otherwise;
// a message without an id gets 202.
type fakeHubMode struct {
	// session is the Mcp-Session-Id of the answer to initialize ("": none).
	session string
	// hold are the ids (as JSON) that get no answer: "held <id>" when one
	// comes, "canceled <id>" when the relay closes its connection.
	hold []string
	// huge are the ids that get a message of hugeSize bytes.
	huge []string
	// unsolicited: the answer comes late, and then bytes that nobody asked
	// for on the idle connection: "wrote" or "closed" after each.
	unsolicited bool
}

// Every DELETE is the event "delete <Mcp-Session-Id>", and gets 200.

// event records one line of what the fake hub saw.
func (h *fakeHub) event(line string) { _, _ = h.events.Write([]byte(line + "\n")) }

// waitEvent waits until the fake hub saw line.
func (h *fakeHub) waitEvent(line string) {
	h.t.Helper()
	waitFor(h.t, fmt.Sprintf("%q at the fake hub", line), func() bool {
		return slices.Contains(strings.Split(h.events.String(), "\n"), line)
	})
}

// hugeSize is the size of the huge answer: far more than a pipe or a socket
// holds, far less than the relay's limit of a message.
const hugeSize = 16 << 20

// startFakeHub listens on hub.sock of dir, which must fit.
func startFakeHub(t *testing.T, dir *state.Dir, mode fakeHubMode) *fakeHub {
	t.Helper()
	path := filepath.Join(dir.Path, "hub.sock")
	if found, ok, err := dir.SocketPath(hub.SocketPathLimit()); err != nil || !ok || found != path {
		t.Fatalf("the relay would not use %s (%s, %v, %v)", path, found, ok, err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHub{t: t, key: dir.Key, mode: mode, events: &syncBuffer{}}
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
		if req.Method == http.MethodDelete {
			h.event("delete " + req.Header.Get("Mcp-Session-Id"))
			if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"); err != nil {
				return
			}
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(body, &msg) != nil || msg.ID == nil {
			_, _ = io.WriteString(conn, "HTTP/1.1 202 Accepted\r\nContent-Length: 0\r\n\r\n")
			continue
		}
		id := string(msg.ID)
		switch {
		case slices.Contains(h.mode.hold, id):
			// No answer: the connection stays until the relay closes it.
			h.event("held " + id)
			_, _ = reader.Peek(1)
			h.event("canceled " + id)
			return
		case slices.Contains(h.mode.huge, id):
			h.writeHuge(conn, msg.ID)
			return
		}
		header := ""
		answer := `{"jsonrpc":"2.0","id":` + id + `,"result":{}}`
		if msg.Method == "initialize" {
			answer = `{"jsonrpc":"2.0","id":` + id + `,"result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"fake-hub","version":"0"}}}`
			if h.mode.session != "" {
				header = "Mcp-Session-Id: " + h.mode.session + "\r\n"
			}
		}
		if h.mode.unsolicited {
			// As serveUpstreamConn: answer late, so that the relay's Transport
			// keeps the connection.
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n%sContent-Length: %d\r\n\r\n%s", header, len(answer), answer); err != nil {
			return
		}
		if !h.mode.unsolicited {
			continue
		}
		// Then write bytes nobody asked for on the idle connection; the
		// Transport quotes them on the standard logger.
		time.Sleep(100 * time.Millisecond)
		if hubClosed(conn, reader) {
			h.event("closed")
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nX-Leak: "+testToken+"\r\n\r\n"); err != nil {
			h.event("closed")
			return
		}
		h.event("wrote")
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
func fakeHubFixture(t *testing.T, mode fakeHubMode) (*relayFixture, *fakeHub) {
	t.Helper()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{shortStateHome: true})
	return f, startFakeHub(t, f.dir(f.root), mode)
}

// TestRelayStandardLog: the relay's http.Transport quotes bytes that the
// hub writes on an idle keep-alive connection on the standard logger; relay
// mode writes one fixed line instead, and none of the bytes (§3.3, §9.3,
// PR #60 D1). The fixed line is all that the relay writes on stderr, once
// at least and at most once per unsolicited write.
func TestRelayStandardLog(t *testing.T) {
	t.Parallel()
	f, h := fakeHubFixture(t, fakeHubMode{unsolicited: true})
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
	want := strings.TrimSuffix(msgRelayStandardLogWithheld, "\n")
	lines := strings.Split(strings.TrimSuffix(p.stderr.String(), "\n"), "\n")
	for _, line := range lines {
		if line != want {
			t.Errorf("stderr has the line %q; only %q is allowed", line, want)
		}
	}
	if wrote := strings.Count(h.events.String(), "wrote\n"); len(lines) > wrote {
		t.Errorf("stderr has %d lines for %d unsolicited writes:\n%s", len(lines), wrote, p.stderr.String())
	}
}

// signalSession starts a relay on a fake hub with an MCP session, and leaves
// it with one request that the hub holds (id 2): initialize (id 1) and its
// answer, read here byte by byte, so that nothing else of stdout is read.
func signalSession(t *testing.T, mode fakeHubMode, socket bool, extraEnv ...string) (*fakeHub, *relayProc) {
	t.Helper()
	mode.session = "session-1"
	mode.hold = []string{"2"}
	f, h := fakeHubFixture(t, mode)
	p := f.start(relayStart{socket: socket, env: f.env(extraEnv...)})
	p.request(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "0"}})
	line := p.readLineRaw()
	var msg map[string]any
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		t.Fatalf("the answer to initialize is not JSON: %q", line)
	}
	result(t, msg)
	p.request(2, "tools/list", map[string]any{})
	h.waitEvent("held 2")
	return h, p
}

// TestRelaySignalCleanup: the first SIGTERM cancels what is in flight and
// ends the MCP session with DELETE, and the relay ends with 0 (§9.1).
func TestRelaySignalCleanup(t *testing.T) {
	t.Parallel()
	h, p := signalSession(t, fakeHubMode{}, false)
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	h.waitEvent("canceled 2")
	h.waitEvent("delete session-1")
	p.requireExit(ExitOK)
}

// stuckRelay is signalSession with a third request (id 3) whose answer is
// huge: the host reads its first byte and then nothing, so that the write of
// the relay is stuck and the relay's cleanup cannot end (it waits for the
// exchanges before the DELETE).
func stuckRelay(t *testing.T, socket bool, extraEnv ...string) (*fakeHub, *relayProc) {
	t.Helper()
	h, p := signalSession(t, fakeHubMode{huge: []string{"3"}}, socket, extraEnv...)
	p.request(3, "tools/list", map[string]any{})
	p.readFirstByte()
	return h, p
}

// TestRelaySignal: the first SIGTERM starts the cleanup (the held request is
// canceled) and ends the relay with 0 within its bound even when the host
// does not read stdout and a write of the relay is stuck (§9.1).
func TestRelaySignal(t *testing.T) {
	t.Parallel()
	for _, socket := range []bool{false, true} {
		t.Run(fmt.Sprintf("socket=%v", socket), func(t *testing.T) {
			t.Parallel()
			h, p := stuckRelay(t, socket)
			sent := time.Now()
			if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			h.waitEvent("canceled 2")
			p.requireExit(ExitOK)
			// The bound is defaultSignalGrace; a slow machine may take a few
			// seconds more, but not the minutes of relayWait.
			if elapsed := time.Since(sent); elapsed > defaultSignalGrace+20*time.Second {
				t.Errorf("the relay ended %s after the signal; the bound is %s", elapsed, defaultSignalGrace)
			}
			// The DELETE waits for the stuck write (proxy.stop), so it is
			// not expected here; the log says whether it came.
			t.Logf("DELETE of the session seen: %v", slices.Contains(strings.Split(h.events.String(), "\n"), "delete session-1"))
		})
	}
}

// TestRelaySecondSignal: with a bound far longer than the test, a second
// signal ends the relay at once while the cleanup of the first is stuck
// (§9.1). The second signal is sent after the fake hub saw the cleanup
// begin, and is a different one, so that the system does not merge them.
func TestRelaySecondSignal(t *testing.T) {
	t.Parallel()
	h, p := stuckRelay(t, false, relaySignalGraceEnv+"=1h")
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	h.waitEvent("canceled 2")
	if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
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

	// run starts awaitRelay, and returns its channels and its result. Every
	// send of the test fits in its channel, so that an awaitRelay that does
	// not read one (the change to find) fails the test at requireCode instead
	// of holding the test.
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
			expired:  make(chan time.Time, 1),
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
		r := &run{signals: make(chan os.Signal, 2), done: make(chan int, 1), canceled: make(chan struct{}, 1), code: make(chan int, 1)}
		r.done <- ExitRelayLost
		r.signals <- syscall.SIGTERM
		go func() {
			r.code <- awaitRelay(r.signals, r.done, func() {
				select {
				case r.canceled <- struct{}{}:
				default:
				}
			}, func() <-chan time.Time { return nil })
		}()
		requireCode(t, r, ExitRelayLost)
		if len(r.canceled) != 0 {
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

// readLineRaw reads one line of the relay's stdout byte by byte, so that
// nothing after it is read (unlike next, whose reader reads on).
func (p *relayProc) readLineRaw() string {
	p.t.Helper()
	type read struct {
		line string
		err  error
	}
	got := make(chan read, 1)
	go func() {
		var line []byte
		b := make([]byte, 1)
		for {
			if _, err := p.stdout.Read(b); err != nil {
				got <- read{string(line), err}
				return
			}
			if b[0] == '\n' {
				got <- read{string(line), nil}
				return
			}
			line = append(line, b[0])
		}
	}()
	select {
	case r := <-got:
		_, _ = p.seen.Write([]byte(r.line + "\n"))
		if r.err != nil {
			p.t.Fatalf("reading a line of stdout: %v; stderr:\n%s", r.err, p.stderr.String())
		}
		return r.line
	case <-time.After(relayWait):
		p.t.Fatalf("no line on stdout in %s; stderr:\n%s", relayWait, p.stderr.String())
		return ""
	}
}
