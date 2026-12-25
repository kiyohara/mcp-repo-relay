package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Tests of Run (docs/dev/design/m1-hub/ §7, §8). Run starts real processes: the
// op mock (a script) and, as the exec upstream, this test binary in the role
// of the fake upstream or of hub-test-child (main_test.go). Names of tests
// that listen on a socket are short: t.TempDir() contains them, and a socket
// path on macOS has at most 103 bytes.

// Dummy values (docs/dev/test-doubles/ §3).
const (
	runToken    = dummyTokenPrefix + "RUN"    // what op returns
	envToken    = dummyTokenPrefix + "ENV"    // what an env: reference reads
	rawHeader   = dummyTokenPrefix + "RAWHDR" // written into [inject.headers] as it is
	rawArg      = dummyTokenPrefix + "RAWARG" // written into upstream.args as it is
	rawEnv      = dummyTokenPrefix + "RAWENV" // written into [inject.env] as it is
	tokenRef    = "op://Vault/Item/token"
	runTools    = "issue_read,list_issues"
	wellKnown   = "/.well-known/oauth-protected-resource"
	unsetEnvVar = "HUB_TEST_UNSET"
)

// runWait and runWaitDocker bound the wait for Run to return after it was
// asked to stop: the drain (5s, and about 1s more), the stop of the upstream
// (StopGrace + 10s for exec, StopGrace + 30s for docker), the shutdown (2s)
// and the return of Serve (5s), with some room.
const (
	runWait       = 30 * time.Second
	runWaitDocker = 60 * time.Second
)

// bindAttempts is how often startReady starts Run again when the port it
// picked for the upstream was taken (docs/dev/design/m1-hub/ §5.1).
const bindAttempts = 5

// The server definitions. @EXE@ is replaced with the path of the test binary,
// @LIFETIME@ with how long the fake upstream lives.
const (
	flowConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["fake-upstream", "http", "--listen-host", "127.0.0.1", "--port", "${port}"]
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[secrets]
GITHUB_TOKEN = "op://Vault/Item/token"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools" = "issue_read,list_issues"

[inject.env]
FAKE_UPSTREAM_EXPECT_AUTHORIZATION = "Bearer ${secrets.GITHUB_TOKEN}"
FAKE_UPSTREAM_MAX_LIFETIME = "@LIFETIME@"
` + raceExitEnv

	// envConfig serves the environment of the upstream on the hub's /mcp.
	// It has no raceExitEnv: the tests that read that environment compare
	// it exactly. quietEnvConfig is for the others.
	envConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["hub-test-child", "-port", "${port}"]
path = "/_test/env"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"
`
	quietEnvConfig = envConfig + "\n[inject.env]\n" + raceExitEnv
)

// raceExitEnv is an [inject.env] line that turns off the sleep of the
// upstream at exit under the race detector: the fake upstream and
// hub-test-child exit with status 0 when the hub stops them (raceexit).
const raceExitEnv = raceexit.Name + ` = "` + raceexit.Value + `"` + "\n"

// ---- harness ----

// runEnv is the setting of one Run.
type runEnv struct {
	t     *testing.T
	exe   string
	op    *opmock.Mock // nil: no op mock in PATH
	base  []string     // the environment before the op mock's settings
	logs  *logBuffer   // the log as JSON
	text  *logBuffer   // the same log as text
	opts  RunOptions
	hooks runHooks
	wait  time.Duration // runWait or runWaitDocker

	opBase    int                // op read calls before the latest attempt
	logBase   int                // bytes of the JSON log before the latest attempt
	cancelRun context.CancelFunc // cancels the Run of the latest startReady
}

// newRunEnv writes config (with @EXE@ and @LIFETIME@ replaced) and prepares the
// options. PATH starts with the op mock; the environment has nothing else of
// the test process.
func newRunEnv(t *testing.T, config string) *runEnv {
	t.Helper()
	h := &runEnv{
		t:     t,
		exe:   fakeupstream.Executable(t),
		op:    opmock.New(t),
		logs:  &logBuffer{},
		text:  &logBuffer{},
		hooks: defaultRunHooks,
		wait:  runWait,
	}
	// The self-test of the owner check must run while the process starts no
	// other process (upstream.CheckOwnerSupport): a child that was just
	// forked holds a copy of the self-test's listeners until it calls exec.
	// The tests here run in parallel and start children all the time, so
	// they skip the self-test; the check at ready and on every dial stays the
	// real one. TestRunSelfTest runs the real self-test, not in parallel.
	h.hooks.checkOwnerSupport = func() error { return nil }
	// Registered before any Run, so it runs after Run has stopped the upstream: the
	// output of the upstream is in the log, and a race in it does not fail
	// the test on its own (raceexit).
	t.Cleanup(func() { raceexit.RequireNoReport(t, "output of the upstream in the log", h.text.String()) })
	dir := t.TempDir()
	h.base = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
	config = strings.ReplaceAll(config, "@EXE@", strconv.Quote(h.exe))
	config = strings.ReplaceAll(config, "@LIFETIME@", "60s")
	path := filepath.Join(dir, "srv.toml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	h.opts = RunOptions{
		ConfigPath: path,
		SocketPath: testSocketPath(t),
		Logger:     runLogger(h.logs, h.text),
	}
	return h
}

// runLogger writes every record of Run as JSON to jsonLog (which the tests
// decode) and as text to textLog. Both are checked for leaks: the text
// handler prints a struct with %+v, unexported fields included (a
// config.Template, for one), where JSON shows {}. The CLI may choose either.
func runLogger(jsonLog, textLog io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelDebug}
	return slog.New(slog.NewMultiHandler(slog.NewJSONHandler(jsonLog, opts), slog.NewTextHandler(textLog, opts)))
}

// withoutOp takes the op mock out: PATH is only an empty directory, and the
// test makes sure that `op` resolves to nothing there.
func (h *runEnv) withoutOp() {
	h.t.Helper()
	h.op = nil
	h.base = []string{"PATH=" + h.t.TempDir(), "HOME=" + h.t.TempDir()}
	if found, ok := opmock.Resolve(pathOf(h.base)); ok {
		h.t.Fatalf("op resolves to %s in a PATH that should have none", found)
	}
}

// options returns RunOptions with the environment as it is now (the op
// mock's settings are read at this point). Before Run can run `op` by name,
// it checks that `op` resolves to the mock in the PATH that Run will use.
func (h *runEnv) options() RunOptions {
	h.t.Helper()
	o := h.opts
	o.Env = slices.Clone(h.base)
	if h.op != nil {
		o.Env = h.op.Env(h.base)
		clean, _ := procenv.CleanPath(o.Env)
		h.op.RequireFirstInPath(h.t, pathOf(clean))
	}
	return o
}

// opCalls returns the op read calls of the latest attempt.
func (h *runEnv) opCalls() []string {
	if h.op == nil {
		return nil
	}
	return h.op.ReadCalls()[h.opBase:]
}

// attemptRecords returns the JSON log records of the latest attempt. A test
// that counts records uses it: when startReady or runOnce started Run again
// after a taken port, the attempt before logged the same records. The log
// itself keeps every attempt, so the leak checks see all of them.
func (h *runEnv) attemptRecords() []map[string]any {
	h.t.Helper()
	return h.logs.recordsFrom(h.t, h.logBase)
}

// runOnce runs Run and returns its result, for runs that end by themselves.
// Like startReady, it starts Run again when the port of the upstream was
// taken.
func (h *runEnv) runOnce(ctx context.Context) error {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(ctx, testTimeout+h.wait)
	defer cancel()
	for attempt := 1; ; attempt++ {
		h.logBase = len(h.logs.String())
		if h.op != nil {
			h.opBase = len(h.op.ReadCalls())
		}
		err := run(ctx, h.options(), h.hooks)
		if attempt < bindAttempts && portTaken(err, h.logs.recordsFrom(h.t, h.logBase)) {
			h.t.Logf("the port of the upstream was taken; starting Run again")
			continue
		}
		return err
	}
}

// runningHub is a Run that became ready.
type runningHub struct {
	cancel context.CancelFunc
	done   chan error
	sock   string        // must be gone once Run has returned
	limit  time.Duration // how long wait waits

	once sync.Once
	err  error
}

// wait returns what Run returned.
func (r *runningHub) wait(t testing.TB) error {
	t.Helper()
	r.once.Do(func() {
		select {
		case r.err = <-r.done:
			// Every way Run ends removes the socket.
			requireNoSocket(t, r.sock)
		case <-time.After(r.limit):
			t.Fatal("Run did not return in time")
		}
	})
	return r.err
}

// startReady starts Run and returns once it is listening. When the upstream
// could not bind the port Run picked, because something else had it, Run
// is started again: that race (§5.1) is not what any test here is about.
// Run itself never retries.
//
// For an exec upstream, being ready is not enough: the readiness check
// takes a 200 from whatever listens on the port while the child is alive,
// and right after the start the child is alive but has not tried to bind
// yet. Another listener of this test binary (an upstream of a parallel Run,
// a fake docker container, a test server) can take the port between
// PickLoopbackPort and the child's bind, answer the check, and leave the
// child to exit with "address already in use" just after OnReady: Run then
// ends with PhaseRuntime and removes the socket under the test. So
// startReady also waits for the child's own "listening on" line.
func (h *runEnv) startReady() *runningHub {
	h.t.Helper()
	for attempt := 1; ; attempt++ {
		h.logBase = len(h.logs.String())
		if h.op != nil {
			h.opBase = len(h.op.ReadCalls())
		}
		ctx, cancel := context.WithCancel(context.Background())
		// Set before Run starts, read by hooks inside Run.
		h.cancelRun = cancel
		r := &runningHub{cancel: cancel, done: make(chan error, 1), sock: h.opts.SocketPath, limit: h.wait}
		ready := make(chan struct{})
		o := h.options()
		o.OnReady = func() { close(ready) }
		go func() { r.done <- run(ctx, o, h.hooks) }()

		select {
		case <-ready:
			if ended, err := h.waitChildListening(r); ended {
				if attempt < bindAttempts && portTaken(err, h.logs.recordsFrom(h.t, h.logBase)) {
					cancel()
					h.t.Logf("the port of the upstream was taken after it was ready; starting Run again")
					continue
				}
				// Not this race: the test sees the result as it is.
				r.done <- err
			}
			base := h.logBase
			h.t.Cleanup(func() {
				r.cancel()
				err := r.wait(h.t)
				// When the test failed, what Run returned and what it logged
				// tell why (a failed dial, for one, says only that the
				// socket was gone).
				if h.t.Failed() {
					h.t.Logf("Run returned %s; the log of the attempt: %s", runResult(err), h.logTrace(base))
				}
			})
			return r
		case err := <-r.done:
			cancel()
			if attempt < bindAttempts && portTaken(err, h.logs.recordsFrom(h.t, h.logBase)) {
				h.t.Logf("the port of the upstream was taken; starting Run again")
				continue
			}
			h.t.Fatalf("Run returned %s before it was ready; the log of the attempt: %s", runResult(err), h.logTrace(h.logBase))
		case <-time.After(testTimeout + h.wait):
			h.abandon(r, "Run did not become ready in time")
		}
	}
}

// abandon stops a Run that the test gives up on, waits until it has
// returned (so that the upstream and the socket are gone before the test
// ends), and fails the test with msg.
func (h *runEnv) abandon(r *runningHub, msg string) {
	h.t.Helper()
	r.cancel()
	err := r.wait(h.t)
	h.t.Fatalf("%s (Run returned %s; the log of the attempt: %s)", msg, runResult(err), h.logTrace(h.logBase))
}

// runResult describes what Run returned by its shape only: the type, the
// phase, the stage of a failed start, the exit code of the upstream. No
// text of an error, which could quote the upstream.
func runResult(err error) string {
	if err == nil {
		return "nil"
	}
	s := fmt.Sprintf("an error of type %T", err)
	var hubErr *Error
	if errors.As(err, &hubErr) {
		s += ", phase " + hubErr.Phase.String()
	}
	var startErr *upstream.StartError
	if errors.As(err, &startErr) {
		s += ", stage " + startErr.Stage.String()
	}
	var exitErr *upstream.ExitError
	if errors.As(err, &exitErr) {
		s += fmt.Sprintf(", exit code %d", exitErr.Code)
	}
	return s
}

// logTrace lists the messages of the JSON log after offset, in order. The
// lines of the upstream's output are not shown (a test may have it print a
// dummy token); only whether one said "address already in use".
func (h *runEnv) logTrace(offset int) string {
	var msgs []string
	for _, rec := range h.logs.recordsFrom(h.t, offset) {
		msg, _ := rec["msg"].(string)
		if line, ok := rec["line"].(string); ok && strings.Contains(line, "address already in use") {
			msg += " (address already in use)"
		}
		msgs = append(msgs, msg)
	}
	return fmt.Sprintf("%q", msgs)
}

// waitChildListening waits, for an exec upstream, until the attempt's log
// has the child's own "listening on 127.0.0.1:<port>" line (the fake
// upstream and hub-test-child both write one), or until Run returns. In the
// second case it returns true and what Run returned. A docker upstream has
// no "upstream process started" record and is not waited for: the fake
// docker binds the host port itself and keeps it.
func (h *runEnv) waitChildListening(r *runningHub) (ended bool, runErr error) {
	h.t.Helper()
	started, ok := h.record("upstream process started")
	if !ok {
		return false, nil
	}
	port, ok := started["port"].(float64)
	if !ok {
		h.abandon(r, "the record of the upstream process has no port")
	}
	want := "listening on " + net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	listening := func() bool {
		for _, rec := range h.attemptRecords() {
			if line, ok := rec["line"].(string); ok && rec["msg"] == "upstream output" && strings.Contains(line, want) {
				return true
			}
		}
		return false
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	limit := time.After(testTimeout)
	for !listening() {
		select {
		case err := <-r.done:
			return true, err
		case <-tick.C:
		case <-limit:
			h.abandon(r, fmt.Sprintf("the upstream did not write %q in time", want))
		}
	}
	return false, nil
}

// portTaken reports whether err is the end of a Run whose upstream exited
// because its port was taken: before it was ready (PhaseUpstream), or after
// another listener on that port had answered the readiness check
// (PhaseRuntime; see startReady). records is the log of that attempt: the
// child must have written its failed bind ("address already in use") as an
// upstream output line. The text elsewhere in the log (a path, say) does not
// count.
func portTaken(err error, records []map[string]any) bool {
	bindFailed := false
	for _, record := range records {
		line, _ := record["line"].(string)
		if record["msg"] == msgUpstreamOutput && strings.Contains(line, "address already in use") {
			bindFailed = true
			break
		}
	}
	if !bindFailed {
		return false
	}
	var hubErr *Error
	if !errors.As(err, &hubErr) {
		return false
	}
	var startErr *upstream.StartError
	var exitErr *upstream.ExitError
	switch hubErr.Phase {
	case PhaseUpstream:
		if !errors.As(err, &startErr) {
			return false
		}
		// With the owner check, the other listener's answer to the readiness
		// check can be followed by the check at ready, before the child has
		// exited: StageOwner, no_listener. Only together with the child's
		// own "address already in use" line (required above): a no_listener
		// without it may be a child that listens and was not found, which a
		// new attempt must not hide.
		var ownerErr *upstream.OwnerError
		return startErr.Stage == upstream.StageExited ||
			startErr.Stage == upstream.StageOwner && errors.As(err, &ownerErr) && ownerErr.Reason == upstream.OwnerNoListener
	case PhaseRuntime:
		return errors.As(err, &exitErr)
	default:
		return false
	}
}

// pathOf returns the value of PATH in env.
func pathOf(env []string) string {
	path, _ := procenv.Get(env, "PATH")
	return path
}

// requirePhase fails unless err is an *Error of phase.
func requirePhase(t testing.TB, err error, phase Phase) {
	t.Helper()
	var hubErr *Error
	if !errors.As(err, &hubErr) {
		t.Fatalf("Run returned %v, want an *Error of phase %s", err, phase)
	}
	if hubErr.Phase != phase {
		t.Fatalf("Run failed in phase %s (%v), want %s", hubErr.Phase, err, phase)
	}
}

// secretErrors returns the *secret.Error values among the problems of err.
func secretErrors(err error) []*secret.Error {
	var out []*secret.Error
	var hubErr *Error
	if errors.As(err, &hubErr) {
		err = hubErr.Err
	}
	for _, problem := range unjoin(err) {
		var se *secret.Error
		if errors.As(problem, &se) {
			out = append(out, se)
		}
	}
	return out
}

// requireNoValue fails if text contains any 8-byte piece of one of values.
// It does not print text, which would show the value.
func requireNoValue(t testing.TB, what, text string, values ...string) {
	t.Helper()
	for _, v := range values {
		for i := 0; i+8 <= len(v); i++ {
			if strings.Contains(text, v[i:i+8]) {
				t.Errorf("%s contains %q, a piece of a dummy value", what, v[i:i+8])
				break
			}
		}
	}
}

// requireNoLeak checks the log and the error of a Run for the values.
func (h *runEnv) requireNoLeak(err error, values ...string) {
	h.t.Helper()
	requireNoValue(h.t, "the JSON log", h.logs.String(), values...)
	requireNoValue(h.t, "the text log", h.text.String(), values...)
	if err != nil {
		requireNoValue(h.t, "Error()", err.Error(), values...)
		requireNoValue(h.t, "%+v", fmt.Sprintf("%+v", err), values...)
		requireNoValue(h.t, "%#v", fmt.Sprintf("%#v", err), values...)
	}
}

// record returns the first log record with message msg in the latest attempt.
func (h *runEnv) record(msg string) (map[string]any, bool) {
	for _, r := range h.attemptRecords() {
		if r["msg"] == msg {
			return r, true
		}
	}
	return nil, false
}

// upstreamPID returns the pid of the latest upstream process, from the log of
// the upstream package.
func (h *runEnv) upstreamPID() int {
	h.t.Helper()
	pid := 0
	for _, r := range h.logs.records(h.t) {
		if r["msg"] == "upstream process started" {
			if p, ok := r["pid"].(float64); ok {
				pid = int(p)
			}
		}
	}
	if pid <= 1 {
		h.t.Fatal("the log has no pid of an upstream process")
	}
	return pid
}

// upstreamPort returns the port of the latest upstream process.
func (h *runEnv) upstreamPort() int {
	h.t.Helper()
	port := 0
	for _, r := range h.logs.records(h.t) {
		if r["msg"] == "upstream process started" {
			if p, ok := r["port"].(float64); ok {
				port = int(p)
			}
		}
	}
	if port == 0 {
		h.t.Fatal("the log has no port of an upstream process")
	}
	return port
}

// requireGone fails unless the process pid has exited and been reaped.
func requireGone(t testing.TB, what string, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("%s (pid %d) is still there: signal 0 answered %v", what, pid, err)
	}
}

// requireNoSocket fails unless nothing is at path.
func requireNoSocket(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: Lstat error %v", err)
	}
}

// unixClient is an HTTP client that reaches the hub's socket and sets the
// headers of set on every request.
func unixClient(t testing.TB, sock string, set http.Header) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Timeout: testTimeout, Transport: headerSetter{base: transport, set: set}}
}

type headerSetter struct {
	base http.RoundTripper
	set  http.Header
}

func (h headerSetter) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for name, values := range h.set {
		r.Header[name] = values
	}
	return h.base.RoundTrip(r)
}

// getJSON sends GET to the hub and decodes the JSON body into v.
func getJSON(t testing.TB, client *http.Client, path string, v any) int {
	t.Helper()
	resp, err := client.Get("http://hub.test" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatalf("GET %s: status %d, body is not JSON: %v", path, resp.StatusCode, err)
	}
	return resp.StatusCode
}

// mcpSession connects an MCP client of the Go SDK to the hub. The client
// brings its own Authorization and X-MCP-Toolsets, which must not reach the
// upstream.
func mcpSession(t testing.TB, sock string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "hub-test", Version: "0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint: "http://hub.test/mcp",
		HTTPClient: unixClient(t, sock, http.Header{
			"Authorization":  {"Bearer " + clientToken},
			"X-Mcp-Toolsets": {"all"},
		}),
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("initialize through the hub: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// callEcho calls the echo tool through session.
func callEcho(t testing.TB, session *mcp.ClientSession) fakeupstream.EchoResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: fakeupstream.ToolName})
	if err != nil {
		t.Fatalf("tools/call through the hub: %v", err)
	}
	if res.IsError {
		t.Fatal("tools/call returned an error result")
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var echo fakeupstream.EchoResult
	if err := json.Unmarshal(data, &echo); err != nil {
		t.Fatal(err)
	}
	return echo
}

// TestRunTakenAfterReady: another listener takes the port Run picked and
// answers the readiness check while the child is alive but not yet
// listening (docs/dev/design/m1-hub/ §5.1, §8). Before the owner check
// (spec §10 D53, docs/dev/design/m2-owner-check/), Run became ready with
// that listener as its upstream, and only the child's failed bind after
// OnReady ended it. Now StartExec does not find the child's listener on the
// port: Run ends before it is ready, with PhaseUpstream and StageOwner, and
// the other listener gets only the readiness check, without the injected
// header.
//
// Nothing here depends on time or on the port Run picked: the other listener
// holds a port of its own from the start, the spec is pointed at that port,
// and the child waits for a gate that is never opened.
func TestRunTakenAfterReady(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "bind")
	config := strings.ReplaceAll(envConfig, `"${port}"]`, `"${port}", "-listen-after", `+strconv.Quote(gate)+`]`) +
		"\n[inject.headers]\n\"X-Raw\" = \"" + rawHeader + "\"\n\n[inject.env]\n" + raceExitEnv
	h := newRunEnv(t, config)
	var (
		mu       sync.Mutex
		requests int
		beyond   []string // paths of requests that were not the plain readiness check
	)
	h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		// This runs in Run's goroutine, so no t.Fatal here.
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Error(err)
			return nil, err
		}
		taken := l.Addr().(*net.TCPAddr).Port
		args := slices.Clone(s.Args)
		i := slices.Index(args, "-port")
		if i < 0 || i+1 >= len(args) {
			_ = l.Close()
			t.Error("the arguments of the upstream have no -port")
			return nil, errors.New("no -port")
		}
		args[i+1] = strconv.Itoa(taken)
		s.Args, s.Port = args, taken
		other := &http.Server{
			// Answers every request with an empty 200.
			Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				requests++
				if r.URL.Path != wellKnown || r.Header.Get("X-Raw") != "" {
					beyond = append(beyond, r.URL.Path)
				}
			}),
			ErrorLog: log.New(io.Discard, "", 0),
		}
		go func() { _ = other.Serve(l) }()
		t.Cleanup(func() { _ = other.Close() })
		return upstream.StartExec(ctx, s, o)
	}

	ctx, cancel := context.WithTimeout(context.Background(), testTimeout+h.wait)
	defer cancel()
	o := h.options()
	o.OnReady = cancel // a Run that became ready is the failure; stop it
	err := run(ctx, o, h.hooks)
	requireNoSocket(t, h.opts.SocketPath)

	var hubErr *Error
	var startErr *upstream.StartError
	if !errors.As(err, &hubErr) || hubErr.Phase != PhaseUpstream ||
		!errors.As(err, &startErr) || startErr.Stage != upstream.StageOwner || !errors.Is(err, upstream.ErrNotVerified) {
		t.Fatalf("Run returned %s, want phase upstream, stage owner; the log: %s", runResult(err), h.logTrace(0))
	}
	mu.Lock()
	defer mu.Unlock()
	if requests == 0 {
		t.Error("the other listener did not answer the readiness check")
	}
	if len(beyond) > 0 {
		t.Errorf("the other listener got more than the readiness check: %q", beyond)
	}
}

// ---- the completion criterion of M1 (spec §12) ----

func TestRunFlow(t *testing.T) {
	// initialize → tools/list → tools/call through the hub to the fake
	// upstream, started as an exec upstream, with the secret from op.
	t.Parallel()
	h := newRunEnv(t, flowConfig)
	h.op.SetSecret(tokenRef, runToken)
	r := h.startReady()

	session := mcpSession(t, h.opts.SocketPath)
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("tools/list through the hub: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != fakeupstream.ToolName {
		t.Errorf("tools/list returned %d tools, want only %s", len(tools.Tools), fakeupstream.ToolName)
	}

	echo := callEcho(t, session)
	if !echo.Authorization.MatchesExpected {
		t.Error("the upstream did not get the injected Authorization (or got the client's)")
	}
	if got := echo.Headers["X-Mcp-Tools"]; !slices.Equal(got, []string{runTools}) {
		t.Errorf("X-MCP-Tools at the upstream is %q, want %q", got, runTools)
	}
	if _, ok := echo.Headers["X-Mcp-Toolsets"]; ok {
		t.Error("the client's X-MCP-Toolsets reached the upstream")
	}
	if want := net.JoinHostPort("127.0.0.1", strconv.Itoa(h.upstreamPort())); echo.Host != want {
		t.Errorf("Host at the upstream is %q, want %q", echo.Host, want)
	}
	if echo.Path != "/mcp" {
		t.Errorf("path at the upstream is %q, want /mcp", echo.Path)
	}

	var health Health
	if status := getJSON(t, unixClient(t, h.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK {
		t.Errorf("health: status %d", status)
	}
	// The activity (M3) is checked by the tests of the idle watch.
	if health.Activity == nil {
		t.Error("health has no activity")
	}
	health.Activity = nil
	want := Health{Status: "ok", Name: "srv", Version: version.String(), PID: os.Getpid(), Upstream: HealthUpstream{Kind: "exec"}}
	if health != want {
		t.Errorf("health is %+v, want %+v", health, want)
	}

	if calls := h.opCalls(); !slices.Equal(calls, []string{tokenRef}) {
		t.Errorf("op read calls: %q, want one for %s", calls, tokenRef)
	}

	// Stop: the upstream is gone before Run returns nil, and so is the socket.
	pid := h.upstreamPID()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	h.requireNoLeak(nil, runToken, clientToken)
	if _, ok := h.record(msgReady); !ok {
		t.Errorf("the log has no %q record", msgReady)
	}
}

func TestRunExited(t *testing.T) {
	// The upstream exits on its own while the hub runs: PhaseRuntime with
	// the exit, after the cleanup.
	t.Parallel()
	h := newRunEnv(t, strings.ReplaceAll(flowConfig, "@LIFETIME@", "3s"))
	h.op.SetSecret(tokenRef, runToken)
	r := h.startReady()
	pid := h.upstreamPID()

	err := r.wait(t)
	requirePhase(t, err, PhaseRuntime)
	var exitErr *upstream.ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 3 {
		t.Errorf("Run returned %v, want the exit with code 3 of the fake upstream", err)
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	if r, ok := h.record("the upstream exited while the hub was running"); !ok || r["level"] != "ERROR" {
		t.Errorf("the log has no error record about the exit: %v", r)
	}
	h.requireNoLeak(err, runToken)
}

// cancelOnStop is a real upstream whose Stop first cancels the Run.
type cancelOnStop struct {
	upstream.Upstream
	cancel context.CancelFunc
}

func (u cancelOnStop) Stop(ctx context.Context) error {
	u.cancel()
	return u.Upstream.Stop(ctx)
}

func TestRunLate(t *testing.T) {
	// The upstream exits on its own, and Run's ctx ends while Run cleans up:
	// still PhaseRuntime. What counts is the moment the end was seen.
	t.Parallel()
	h := newRunEnv(t, strings.ReplaceAll(envConfig, `"${port}"]`, `"${port}", "-lifetime", "3s"]`))
	h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		up, err := upstream.StartExec(ctx, s, o)
		if err != nil {
			return nil, err
		}
		return cancelOnStop{Upstream: up, cancel: h.cancelRun}, nil
	}
	r := h.startReady()
	err := r.wait(t)
	requirePhase(t, err, PhaseRuntime)
	var exitErr *upstream.ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 3 {
		t.Errorf("%v: want the exit with code 3", err)
	}
}

// ---- PATH (U1) ----

func TestRunPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, path string
		removed    []any
		remaining  float64
	}{
		// The op mock's directory comes first.
		{name: "dirty", path: ":rel/dir:/usr/bin:.", removed: []any{"", "rel/dir", "."}, remaining: 2},
		{name: "clean", path: "/usr/bin:/bin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newRunEnv(t, envConfig)
			h.base = []string{"PATH=" + tc.path, "HOME=/nonexistent/home", "LANG=C", "UNRELATED=1"}
			r := h.startReady()

			removed := 0
			for _, record := range h.attemptRecords() {
				if record["msg"] != msgPathEntriesRemoved {
					continue
				}
				removed++
				if record["level"] != "WARN" {
					t.Errorf("level %v, want WARN", record["level"])
				}
				got, _ := record["removed"].([]any)
				if !slices.Equal(got, tc.removed) || record["removed_count"] != float64(len(tc.removed)) || record["remaining_count"] != tc.remaining {
					t.Errorf("removed %q (%v), remaining %v; want %q (%d), %v",
						got, record["removed_count"], record["remaining_count"], tc.removed, len(tc.removed), tc.remaining)
				}
			}
			if want := min(len(tc.removed), 1); removed != want {
				t.Errorf("%d records about removed PATH entries, want %d", removed, want)
			}

			// What the upstream got: the cleaned PATH and only the base
			// variables (J7).
			var env []string
			getJSON(t, unixClient(t, h.opts.SocketPath, nil), MCPPath, &env)
			wantPath := h.op.BinDir() + ":/usr/bin"
			if tc.removed == nil {
				wantPath = h.op.BinDir() + ":" + tc.path
			}
			if got := pathOf(env); got != wantPath {
				t.Errorf("PATH of the upstream is %q, want %q", got, wantPath)
			}
			for _, kv := range env {
				name, _, _ := strings.Cut(kv, "=")
				if !slices.Contains([]string{"PATH", "HOME", "LANG"}, name) {
					t.Errorf("the upstream got %s, which is not one of the variables it should get", name)
				}
			}
			r.cancel()
			if err := r.wait(t); err != nil {
				t.Errorf("Run returned %v, want nil", err)
			}
		})
	}
}

// ---- checks before anything runs ----

// collectConfig refers to two unset env: variables and to op.
const collectConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["hub-test-child", "-port", "${port}"]

[secrets]
A = "env:HUB_TEST_UNSET_A"
B = "env:HUB_TEST_UNSET_B"
C = "op://Vault/Item/token"

[inject.headers]
"X-A" = "${secrets.A}"
"X-B" = "${secrets.B}"
"X-C" = "${secrets.C}"
`

func TestRunCollect(t *testing.T) {
	// Every problem that needs no child process comes at once: two unset
	// variables, op missing from PATH, a socket path that is taken.
	t.Parallel()
	h := newRunEnv(t, collectConfig)
	h.withoutOp()
	if err := os.WriteFile(h.opts.SocketPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	err := h.runOnce(context.Background())
	requirePhase(t, err, PhasePrecondition)
	var names []string
	for _, se := range secretErrors(err) {
		if se.Kind != secret.KindNotSet {
			t.Errorf("secret %s: kind %s, want %s", se.Name, se.Kind, secret.KindNotSet)
		}
		names = append(names, se.Name)
	}
	if !slices.Equal(names, []string{"A", "B"}) {
		t.Errorf("secret problems for %q, want A and B", names)
	}
	if !errors.Is(err, procenv.ErrNotFound) {
		t.Errorf("%v: want the missing op", err)
	}
	if !errors.Is(err, ErrSocketExists) {
		t.Errorf("%v: want the socket path that exists", err)
	}
}

func TestRunNotSet(t *testing.T) {
	// An unset env: variable is found before op runs, and is a
	// precondition, not a failure of the secrets.
	t.Parallel()
	h := newRunEnv(t, strings.ReplaceAll(collectConfig, "HUB_TEST_UNSET_B", "HUB_TEST_SET_B"))
	h.op.SetSecret(tokenRef, runToken)
	h.base = append(h.base, "HUB_TEST_SET_B="+envToken)

	err := h.runOnce(context.Background())
	requirePhase(t, err, PhasePrecondition)
	problems := secretErrors(err)
	if len(problems) != 1 || problems[0].Name != "A" || problems[0].Kind != secret.KindNotSet {
		t.Errorf("secret problems %v, want only A not set", problems)
	}
	if calls := h.opCalls(); len(calls) != 0 {
		t.Errorf("op was called %d times before the precondition was reported", len(calls))
	}
	h.requireNoLeak(err, runToken, envToken)
}

func TestRunConfig(t *testing.T) {
	t.Parallel()
	badRef := strings.ReplaceAll(flowConfig, tokenRef, "op://Vault/Item")
	for _, tc := range []struct {
		name   string
		config string
		modify func(t *testing.T, o *RunOptions)
		phase  Phase
		check  func(t *testing.T, err error)
	}{
		{
			// A reference of the wrong form (the definition accepts any
			// "op://") and a socket directory others can enter: both, at
			// once, as a problem of the definition.
			name:   "ref",
			config: badRef,
			modify: func(t *testing.T, o *RunOptions) {
				dir := filepath.Join(t.TempDir(), "open")
				mkdirMode(t, dir, 0o755)
				o.SocketPath = filepath.Join(dir, "h.sock")
			},
			phase: PhaseConfig,
			check: func(t *testing.T, err error) {
				problems := secretErrors(err)
				if len(problems) != 1 || problems[0].Kind != secret.KindInvalidRef {
					t.Errorf("secret problems %v, want one invalid reference", problems)
				}
				if !errors.Is(err, ErrSocketDirNotPrivate) {
					t.Errorf("%v: want the socket directory too", err)
				}
			},
		},
		{
			name:   "name",
			config: flowConfig,
			modify: func(_ *testing.T, o *RunOptions) { o.Name = "-bad" },
			phase:  PhaseConfig,
		},
		{
			name:   "file",
			config: flowConfig,
			modify: func(t *testing.T, o *RunOptions) { o.ConfigPath = filepath.Join(t.TempDir(), "none.toml") },
			phase:  PhaseConfig,
			check: func(t *testing.T, err error) {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%v: want the missing file", err)
				}
			},
		},
		{
			name:   "nosock",
			config: flowConfig,
			modify: func(_ *testing.T, o *RunOptions) { o.SocketPath = "" },
			phase:  PhasePrecondition,
		},
		{
			name:   "nodir",
			config: flowConfig,
			modify: func(t *testing.T, o *RunOptions) { o.SocketPath = filepath.Join(t.TempDir(), "none", "h.sock") },
			phase:  PhasePrecondition,
			check: func(t *testing.T, err error) {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%v: want the missing directory", err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newRunEnv(t, tc.config)
			h.op.SetSecret(tokenRef, runToken)
			tc.modify(t, &h.opts)
			err := h.runOnce(context.Background())
			requirePhase(t, err, tc.phase)
			if tc.check != nil {
				tc.check(t, err)
			}
			if calls := h.opCalls(); len(calls) != 0 {
				t.Errorf("op was called %d times", len(calls))
			}
		})
	}
}

// The docker upstream is tested in run_docker_test.go.

// ---- secrets ----

func TestRunOpFail(t *testing.T) {
	// op exits 1: PhaseSecrets, and one error record with the detail and
	// the exit code, but not the reference.
	t.Parallel()
	h := newRunEnv(t, flowConfig)
	h.op.SetFail(opmock.FailDenied)
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhaseSecrets)
	problems := secretErrors(err)
	if len(problems) != 1 || problems[0].Kind != secret.KindFailed || problems[0].ExitCode != opmock.ExitOpError {
		t.Errorf("secret problems %v, want one failure with exit code %d", problems, opmock.ExitOpError)
	}
	if calls := h.opCalls(); len(calls) != 1 {
		t.Errorf("op was called %d times, want 1", len(calls))
	}
	record, ok := h.record(msgSecretFailed)
	switch {
	case !ok:
		t.Fatalf("the log has no %q record", msgSecretFailed)
	case record["level"] != "ERROR" || record["secret"] != "GITHUB_TOKEN" || record["exit_code"] != float64(opmock.ExitOpError):
		t.Errorf("record %v, want level ERROR, the secret's name and exit code %d", record, opmock.ExitOpError)
	}
	if detail, _ := record["detail"].(string); !strings.Contains(detail, opmock.MsgDenied) {
		t.Errorf("detail %q, want the message of op", detail)
	}
	if strings.Contains(fmt.Sprint(record), tokenRef) {
		t.Error("the record has the reference")
	}
}

// The tests below hold op read at the gate of the op mock (SetGate) and
// never open it: when Run returns, Run stopped op. The reference of
// flowConfig has no value in the mock, so an op that answers (after the
// gate was opened at the end of a test that failed, or a mock that did not
// wait) fails, and Run starts no upstream.

// SecretTimeout is a timer inside Run, started before op is: it cannot be
// made to pass at the moment op read is held at the gate. TestRunOpTimeout
// therefore starts with firstSecretTimeout. When the test did not see op
// read held at the gate while the context of SecretTimeout was still alive,
// the case was not shown, and the test runs again with twice the time, at
// most timeoutAttempts times in all.
const (
	firstSecretTimeout = 300 * time.Millisecond
	timeoutAttempts    = 6
)

// ctxRecorder is the real op provider, and it also hands the context of
// each Resolve to the test (only the first one; ctx is buffered). In Run,
// that is the context resolveSecrets made with SecretTimeout.
type ctxRecorder struct {
	secret.Provider
	ctx chan context.Context
}

func (p *ctxRecorder) Resolve(ctx context.Context, refs []string) ([]secret.Value, error) {
	select {
	case p.ctx <- ctx:
	default:
	}
	return p.Provider.Resolve(ctx, refs)
}

// recordResolveCtx makes Run use, through the newResolver hook, the
// resolver that newResolver returns, with the op provider wrapped in a
// ctxRecorder. It returns the channel of the recorded context.
func (h *runEnv) recordResolveCtx() <-chan context.Context {
	ctxs := make(chan context.Context, 1)
	h.hooks.newResolver = func(env []string, opPath string) *secret.Resolver {
		// As newResolver: env: first, then op.
		return secret.NewResolver(
			&secret.EnvProvider{Env: env},
			&ctxRecorder{Provider: &secret.OpProvider{Path: opPath, Env: env}, ctx: ctxs},
		)
	}
	return ctxs
}

// expiringCtx is a context whose deadline the test makes pass, at a moment
// it chooses (expire): from then on, Done is closed and Err is
// context.DeadlineExceeded, as for a context.WithDeadline whose deadline has
// passed. Run, up to the end of the secrets, looks only at Err and Done (and
// resolveSecrets puts its own timeout below it), never at Deadline, which
// reports none, or at Value.
type expiringCtx struct {
	done chan struct{}
	once sync.Once
	mu   sync.Mutex
	err  error
}

func newExpiringCtx() *expiringCtx { return &expiringCtx{done: make(chan struct{})} }

func (c *expiringCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *expiringCtx) Done() <-chan struct{}       { return c.done }
func (c *expiringCtx) Value(any) any               { return nil }

func (c *expiringCtx) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// expire makes the deadline pass. Err is set before Done is closed.
func (c *expiringCtx) expire() {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = context.DeadlineExceeded
		c.mu.Unlock()
		close(c.done)
	})
}

// heldRun is a Run whose op the op mock holds at its gate.
type heldRun struct {
	h        *runEnv
	done     chan error
	returned bool // the test goroutine has received from done
}

// startHeld starts Run in the background with a context that ends when ctx
// ends or at the cleanup. Call SetGate on h.op before. The cleanup ends that
// context and opens the gate (the one SetGate registers runs after it), so
// that a Run that waits for either goes on, and then waits until Run has
// returned: a test that failed leaves no op mock and no Run behind.
func (h *runEnv) startHeld(ctx context.Context) *heldRun {
	h.t.Helper()
	h.logBase = len(h.logs.String())
	h.opBase = len(h.op.ReadCalls())
	o := h.options()
	ctx, cancel := context.WithCancel(ctx)
	r := &heldRun{h: h, done: make(chan error, 1)}
	go func() { r.done <- run(ctx, o, h.hooks) }()
	h.t.Cleanup(func() {
		cancel()
		if r.returned {
			return
		}
		h.op.OpenGate()
		select {
		case err := <-r.done:
			// Only a test that gave up on Run gets here.
			h.t.Logf("after the gate was opened, Run returned %s", runResult(err))
		case <-time.After(testTimeout):
			h.t.Errorf("Run did not return within %v of the opening of the gate", testTimeout)
		}
	})
	return r
}

// waitHeld waits until op read is held at the gate. Run must not return
// before. Each round reads GateWaits first and looks for a result after, so
// a result that came between the start of the wait at the gate and the round
// that sees it is not missed.
func (r *heldRun) waitHeld() {
	t := r.h.t
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for {
		held := r.h.op.GateWaits() > 0
		select {
		case err := <-r.done:
			r.returned = true
			t.Fatalf("Run returned %s before the test saw op read held at the gate (held: %v); the log of the attempt: %s", runResult(err), held, r.h.logTrace(r.h.logBase))
		default:
		}
		if held {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("op read was not held at the gate within %v", testTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// wait returns what Run returned. The gate stays closed: when Run returns,
// it stopped op.
func (r *heldRun) wait() error {
	t := r.h.t
	t.Helper()
	select {
	case err := <-r.done:
		r.returned = true
		requireNoSocket(t, r.h.opts.SocketPath)
		return err
	case <-time.After(testTimeout):
		t.Fatalf("Run did not return within %v; op was not stopped (the log of the attempt: %s)", testTimeout, r.h.logTrace(r.h.logBase))
		return nil
	}
}

// waitSeeingHeld is wait, and also reports whether the test saw op read held
// at the gate while the context of the resolver (from ctxs, see
// recordResolveCtx) was still alive: before SecretTimeout passed, and before
// resolveSecrets ended it. Each round reads GateWaits first and the Err of
// that context after: a count read in a round that found Err nil was read
// while the context was alive.
func (r *heldRun) waitSeeingHeld(ctxs <-chan context.Context) (seen bool, err error) {
	t := r.h.t
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	var resolveCtx context.Context
	for {
		held := r.h.op.GateWaits() > 0
		if resolveCtx == nil {
			select {
			case resolveCtx = <-ctxs:
			default:
			}
		}
		if held && resolveCtx != nil && resolveCtx.Err() == nil {
			seen = true
		}
		select {
		case err := <-r.done:
			r.returned = true
			requireNoSocket(t, r.h.opts.SocketPath)
			return seen, err
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("Run did not return within %v; op was not stopped (the log of the attempt: %s)", testTimeout, r.h.logTrace(r.h.logBase))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunOpTimeout(t *testing.T) {
	// SecretTimeout passes while op read is held at the gate: PhaseSecrets.
	// Run's own ctx is still alive.
	t.Parallel()
	timeout := firstSecretTimeout
	for attempt := 1; ; attempt++ {
		h := newRunEnv(t, flowConfig)
		h.op.SetGate()
		h.opts.SecretTimeout = timeout
		ctxs := h.recordResolveCtx()
		seen, err := h.startHeld(context.Background()).waitSeeingHeld(ctxs)
		// The result must be right in every attempt; only whether op read
		// was held in time may differ.
		requirePhase(t, err, PhaseSecrets)
		if problems := secretErrors(err); len(problems) != 1 || problems[0].Kind != secret.KindTimeout {
			t.Fatalf("secret problems %v, want one timeout", problems)
		}
		// Run returned after op had ended, so the counts are final. An
		// attempt in which op read was not seen held may have none.
		calls, held := len(h.opCalls()), h.op.GateWaits()
		if calls > 1 || held > 1 {
			t.Fatalf("op was called %d times and held at the gate %d times, want at most 1", calls, held)
		}
		if !seen && attempt < timeoutAttempts {
			t.Logf("SecretTimeout of %v passed before op read was seen held at the gate; trying again with %v", timeout, 2*timeout)
			timeout *= 2
			continue
		}

		if !seen {
			t.Errorf("op read was not seen held at the gate while the context of SecretTimeout was alive (SecretTimeout passed before op read was held in all %d attempts)", attempt)
		}
		if held != 1 {
			t.Errorf("op read was held at the gate %d times, want 1", held)
		}
		if calls != 1 {
			t.Errorf("op was called %d times, want 1", calls)
		}
		return
	}
}

func TestRunOpStop(t *testing.T) {
	// Run's ctx ends while op read is held at the gate: that is a stop, not
	// a failure of the secrets, whether it is a cancellation or a deadline.
	t.Parallel()
	t.Run("cancel", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, flowConfig)
		h.op.SetGate()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := h.startHeld(ctx)
		r.waitHeld()
		cancel()
		if err := r.wait(); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		if n := h.op.GateWaits(); n != 1 {
			t.Errorf("op read was held at the gate %d times, want 1", n)
		}
		if calls := h.opCalls(); len(calls) != 1 {
			t.Errorf("op was called %d times, want 1", len(calls))
		}
	})
	t.Run("deadline", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, flowConfig)
		h.op.SetGate()
		ctx := newExpiringCtx()
		r := h.startHeld(ctx)
		r.waitHeld()
		ctx.expire()
		if err := r.wait(); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		if n := h.op.GateWaits(); n != 1 {
			t.Errorf("op read was held at the gate %d times, want 1", n)
		}
		if calls := h.opCalls(); len(calls) != 1 {
			t.Errorf("op was called %d times, want 1", len(calls))
		}
	})
}

func TestRunOpBroken(t *testing.T) {
	// op is found but cannot be started: a precondition.
	t.Parallel()
	h := newRunEnv(t, flowConfig)
	h.withoutOp()
	dir := t.TempDir()
	broken := filepath.Join(dir, "op")
	// Neither a binary nor a script: exec fails with "exec format error".
	if err := os.WriteFile(broken, []byte("not an executable\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.base = []string{"PATH=" + dir}
	// `op` resolves to this file, which cannot run: not the real CLI.
	if found, ok := opmock.Resolve(dir); !ok || found != broken {
		t.Fatalf("op resolves to %q, want %s", found, broken)
	}
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhasePrecondition)
	if problems := secretErrors(err); len(problems) != 1 || problems[0].Kind != secret.KindUnavailable {
		t.Errorf("secret problems %v, want op unavailable", problems)
	}
}

// ---- the upstream and the socket ----

func TestRunStartFail(t *testing.T) {
	// The fake upstream refuses to start without --listen-host.
	t.Parallel()
	h := newRunEnv(t, `
[upstream]
kind = "exec"
command = @EXE@
args = ["fake-upstream", "http"]
ready_path = "/.well-known/oauth-protected-resource"

[inject.env]
PORT = "${port}"
`)
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhaseUpstream)
	var startErr *upstream.StartError
	if !errors.As(err, &startErr) || startErr.Stage != upstream.StageExited {
		t.Errorf("%v: want the upstream exiting before it was ready", err)
	}
	requireNoSocket(t, h.opts.SocketPath)
}

// startFunc starts an upstream, as upstream.StartExec does.
type startFunc = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error)

// listenTaken returns a start that starts the upstream with start and then
// puts a file at the socket path, so that ListenUnix fails.
func listenTaken(sock string, start startFunc) startFunc {
	return func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		up, err := start(ctx, s, o)
		if err == nil {
			err = os.WriteFile(sock, nil, 0o600)
			if err != nil {
				_ = up.Stop(context.Background())
				return nil, err
			}
		}
		return up, err
	}
}

func TestRunListen(t *testing.T) {
	// Listening fails after the upstream has started: it is stopped, and
	// the result is PhaseListen.
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	h.hooks.startExec = listenTaken(h.opts.SocketPath, upstream.StartExec)
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhaseListen)
	if !errors.Is(err, ErrSocketExists) {
		t.Errorf("%v: want the socket that exists", err)
	}
	requireGone(t, "the upstream", h.upstreamPID())
}

func TestRunStartCancel(t *testing.T) {
	// The start of the upstream fails because Run's ctx ended: nil.
	t.Parallel()
	h := newRunEnv(t, envConfig)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.hooks.startExec = func(ctx context.Context, _ upstream.ExecSpec, _ upstream.Options) (upstream.Upstream, error) {
		cancel()
		return nil, fmt.Errorf("upstream start canceled: %w", ctx.Err())
	}
	if err := h.runOnce(ctx); err != nil {
		t.Errorf("Run returned %v, want nil", err)
	}
}

// ---- the cleanup fails (U2): PhaseCleanup wins ----

// errTestLeft stands for what the upstream package returns when it cannot
// confirm that nothing is left.
var errTestLeft = fmt.Errorf("upstream process (pid 0): test: %w", upstream.ErrLeftBehind)

// leftUpstream is a real upstream whose Stop stops it and then reports that
// something may be left, which an exec upstream cannot be made to do.
type leftUpstream struct{ upstream.Upstream }

func (u leftUpstream) Stop(ctx context.Context) error {
	if err := u.Upstream.Stop(ctx); err != nil {
		return err
	}
	return errTestLeft
}

func startLeft(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
	up, err := upstream.StartExec(ctx, s, o)
	if err != nil {
		return nil, err
	}
	return leftUpstream{up}, nil
}

// requireLeft checks the result and the log of a Run whose cleanup failed.
func (h *runEnv) requireLeft(err error) {
	h.t.Helper()
	requirePhase(h.t, err, PhaseCleanup)
	if !errors.Is(err, upstream.ErrLeftBehind) {
		h.t.Errorf("%v: want upstream.ErrLeftBehind", err)
	}
	record, ok := h.record(msgLeftBehind)
	if !ok || record["level"] != "ERROR" || !strings.Contains(fmt.Sprint(record["error"]), "pid 0") {
		h.t.Errorf("the log has no error record that names what may be left: %v", record)
	}
	requireNoSocket(h.t, h.opts.SocketPath)
}

func TestRunLeft(t *testing.T) {
	t.Parallel()
	t.Run("cancel", func(t *testing.T) {
		// A stop by the caller is not nil when the cleanup failed.
		t.Parallel()
		h := newRunEnv(t, quietEnvConfig)
		h.hooks.startExec = startLeft
		r := h.startReady()
		r.cancel()
		h.requireLeft(r.wait(t))
	})
	t.Run("exited", func(t *testing.T) {
		// Nor is an exit of the upstream PhaseRuntime; the exit is kept.
		t.Parallel()
		h := newRunEnv(t, strings.ReplaceAll(envConfig, `"${port}"]`, `"${port}", "-lifetime", "3s"]`))
		h.hooks.startExec = startLeft
		r := h.startReady()
		err := r.wait(t)
		h.requireLeft(err)
		var exitErr *upstream.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Errorf("%v: want the exit of the upstream too", err)
		}
	})
	t.Run("start", func(t *testing.T) {
		// Nor is a failed start PhaseUpstream when its cleanup failed.
		t.Parallel()
		h := newRunEnv(t, envConfig)
		h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
			return nil, errors.Join(&upstream.StartError{Stage: upstream.StageReady, Err: errors.New("test")}, errTestLeft)
		}
		err := h.runOnce(context.Background())
		h.requireLeft(err)
		var startErr *upstream.StartError
		if !errors.As(err, &startErr) {
			t.Errorf("%v: want the failed start too", err)
		}
	})
	t.Run("listen", func(t *testing.T) {
		// Nor is a failed listen PhaseListen.
		t.Parallel()
		h := newRunEnv(t, quietEnvConfig)
		h.hooks.startExec = listenTaken(h.opts.SocketPath, startLeft)
		err := h.runOnce(context.Background())
		requirePhase(t, err, PhaseCleanup)
		if !errors.Is(err, ErrSocketExists) || !errors.Is(err, upstream.ErrLeftBehind) {
			t.Errorf("%v: want the failed listen and the failed cleanup", err)
		}
	})
}

// ---- nothing leaks ----

// leakConfig writes tokens straight into the definition, where validation
// lets them through: a header value, an argument (hub-test-child ignores it
// and does not print it) and an [inject.env] value. SECRET is the reference
// of the secret.
const leakConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["hub-test-child", "-port", "${port}", "ARGS"]
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
TOKEN = "SECRET"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"
"X-Raw" = "` + rawHeader + `"

[inject.env]
RAW_ENV = "` + rawEnv + `"
FAKE_UPSTREAM_EXPECT_AUTHORIZATION = "Bearer ${secrets.TOKEN}"
` + raceExitEnv

func TestRunLeak(t *testing.T) {
	t.Parallel()
	values := []string{runToken, envToken, rawHeader, rawArg, rawEnv}
	config := func(secretRef, args string) string {
		c := strings.ReplaceAll(leakConfig, "SECRET", secretRef)
		return strings.ReplaceAll(c, `"ARGS"`, args)
	}
	newLeak := func(t *testing.T, secretRef, args string) *runEnv {
		h := newRunEnv(t, config(secretRef, args))
		h.op.SetSecret(tokenRef, runToken)
		h.base = append(h.base, "HUB_TEST_TOKEN="+envToken)
		return h
	}

	t.Run("ok", func(t *testing.T) {
		t.Parallel()
		h := newLeak(t, "env:HUB_TEST_TOKEN", strconv.Quote(rawArg))
		r := h.startReady()
		echo := callEcho(t, mcpSession(t, h.opts.SocketPath))
		if !echo.Authorization.MatchesExpected || !slices.Equal(echo.Headers["X-Raw"], []string{rawHeader}) {
			t.Error("the upstream did not get the injected headers")
		}
		r.cancel()
		err := r.wait(t)
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
		h.requireNoLeak(err, values...)
	})
	t.Run("upstream", func(t *testing.T) {
		t.Parallel()
		// The flags end at the first argument that is not one, so -exit
		// comes before the token.
		h := newLeak(t, tokenRef, `"-exit", `+strconv.Quote(rawArg))
		err := h.runOnce(context.Background())
		requirePhase(t, err, PhaseUpstream)
		h.requireNoLeak(err, values...)
	})
	t.Run("secrets", func(t *testing.T) {
		t.Parallel()
		h := newLeak(t, tokenRef, strconv.Quote(rawArg))
		h.op.SetFail(opmock.FailNotFound)
		err := h.runOnce(context.Background())
		requirePhase(t, err, PhaseSecrets)
		h.requireNoLeak(err, values...)
	})
	t.Run("precond", func(t *testing.T) {
		t.Parallel()
		h := newLeak(t, "env:"+unsetEnvVar, strconv.Quote(rawArg))
		if err := os.WriteFile(h.opts.SocketPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		err := h.runOnce(context.Background())
		requirePhase(t, err, PhasePrecondition)
		h.requireNoLeak(err, values...)
	})
	t.Run("value", func(t *testing.T) {
		// A secret whose value cannot go into a header: the error names the
		// header, not the value.
		t.Parallel()
		h := newLeak(t, "env:HUB_TEST_TOKEN", strconv.Quote(rawArg))
		h.base = append(h.base, "HUB_TEST_TOKEN="+envToken+"\x01")
		err := h.runOnce(context.Background())
		requirePhase(t, err, PhaseSecrets)
		if !strings.Contains(err.Error(), "inject.headers.Authorization") {
			t.Errorf("%v: want the name of the header", err)
		}
		h.requireNoLeak(err, values...)
	})
}

// ---- what the upstream gets, and what it prints ----

// echoConfig passes a resolved secret to hub-test-child, which prints it.
const echoConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["hub-test-child", "-port", "${port}", "-echo-env", "TOK"]
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
T = "env:HUB_TEST_TOKEN"

[inject.env]
TOK = "${secrets.T}"
` + raceExitEnv

func TestRunRedact(t *testing.T) {
	// The output of the upstream reaches the log through the Redactor, one
	// Info record per line, also a value cut over two writes and a last
	// line without a line break.
	t.Parallel()
	const outToken = dummyTokenPrefix + "OUT"
	h := newRunEnv(t, echoConfig)
	h.base = append(h.base, "HUB_TEST_TOKEN="+outToken)
	r := h.startReady()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v, want nil", err)
	}

	var lines []string
	for _, record := range h.attemptRecords() {
		if record["msg"] == msgUpstreamOutput {
			if record["level"] != "INFO" {
				t.Errorf("upstream output at level %v, want INFO", record["level"])
			}
			line, _ := record["line"].(string)
			lines = append(lines, line)
		}
	}
	for _, want := range []string{"tok=[REDACTED]", "split=[REDACTED]"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no upstream output line %q in %q", want, lines)
		}
	}
	h.requireNoLeak(nil, outToken)
}

func TestRunEnvNUL(t *testing.T) {
	// A secret whose value cannot go into an environment variable: the
	// error names the variable, not the value.
	t.Parallel()
	h := newRunEnv(t, echoConfig)
	h.base = append(h.base, "HUB_TEST_TOKEN="+envToken+"\x00x")
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhaseSecrets)
	if !strings.Contains(err.Error(), "inject.env.TOK") {
		t.Errorf("%v: want the name of the variable", err)
	}
	h.requireNoLeak(err, envToken)
}

func TestRunChildEnv(t *testing.T) {
	t.Parallel()
	base := []string{
		"PATH=/usr/bin:/bin", "HOME=/hub/home", "TMPDIR=/hub/tmp", "USER=hubuser", "LANG=C", "UNRELATED=1",
	}
	t.Run("base", func(t *testing.T) {
		// The base variables of J7 reach the upstream, nothing else of the
		// hub's environment does, and [inject.env] wins over a base
		// variable of the same name.
		t.Parallel()
		h := newRunEnv(t, envConfig+"\n[inject.env]\nHOME = \"/from/config\"\nEXTRA = \"1\"\n")
		h.base = slices.Clone(base)
		h.startReady()
		var env []string
		getJSON(t, unixClient(t, h.opts.SocketPath, nil), MCPPath, &env)
		slices.Sort(env)
		want := []string{
			"EXTRA=1", "HOME=/from/config", "LANG=C", "PATH=" + h.op.BinDir() + ":/usr/bin:/bin", "TMPDIR=/hub/tmp", "USER=hubuser",
		}
		if !slices.Equal(env, want) {
			t.Errorf("environment of the upstream:\n got %q\nwant %q", env, want)
		}
	})
	t.Run("path", func(t *testing.T) {
		// A PATH from [inject.env] is cleaned too (U1). The warning has the
		// numbers only: the entries are values of the definition.
		t.Parallel()
		h := newRunEnv(t, envConfig+"\n[inject.env]\nPATH = \":rel/dir:/usr/bin:.\"\n")
		h.base = slices.Clone(base)
		h.startReady()
		var env []string
		getJSON(t, unixClient(t, h.opts.SocketPath, nil), MCPPath, &env)
		if got := pathOf(env); got != "/usr/bin" {
			t.Errorf("PATH of the upstream is %q, want /usr/bin", got)
		}
		record, ok := h.record(msgInjectPathRemoved)
		switch {
		case !ok:
			t.Errorf("the log has no %q record", msgInjectPathRemoved)
		case record["level"] != "WARN" || record["removed_count"] != float64(3) || record["remaining_count"] != float64(1):
			t.Errorf("record %v, want WARN with removed_count 3 and remaining_count 1", record)
		}
		if _, ok := record["removed"]; ok {
			t.Error("the record lists the removed entries")
		}
		if _, ok := h.record(msgPathEntriesRemoved); ok {
			t.Error("the PATH of the hub was clean, but its warning is there")
		}
		requireNoValue(t, "the JSON log", h.logs.String(), "rel/dir")
		requireNoValue(t, "the text log", h.text.String(), "rel/dir")
	})
	for name, path := range map[string]string{"hubempty": "", "hubrel": ".:rel"} {
		t.Run(name, func(t *testing.T) {
			// A PATH of the hub with nothing usable in it is reported once,
			// as the hub's: "PATH=" is left, and it is not reported again as
			// if it came from [inject.env], which has no PATH.
			t.Parallel()
			h := newRunEnv(t, envConfig)
			h.withoutOp() // the definition needs no op
			h.base = []string{"PATH=" + path, "HOME=/hub/home"}
			if found, ok := opmock.Resolve(path); ok {
				t.Fatalf("op resolves to %s", found)
			}
			h.startReady()
			var env []string
			getJSON(t, unixClient(t, h.opts.SocketPath, nil), MCPPath, &env)
			if got, ok := procenv.Get(env, "PATH"); !ok || got != "" {
				t.Errorf("PATH of the upstream is %q (set: %v), want empty", got, ok)
			}
			hubWarnings, injectWarnings := 0, 0
			for _, record := range h.attemptRecords() {
				switch record["msg"] {
				case msgPathEntriesRemoved:
					hubWarnings++
				case msgInjectPathRemoved:
					injectWarnings++
				}
			}
			if hubWarnings != 1 || injectWarnings != 0 {
				t.Errorf("%d warnings about the hub's PATH and %d about inject.env.PATH, want 1 and 0", hubWarnings, injectWarnings)
			}
		})
	}
}

func TestRunOpEnv(t *testing.T) {
	// op gets the environment with the cleaned PATH, for the checks and for
	// the resolution.
	t.Parallel()
	h := newRunEnv(t, flowConfig)
	h.base = []string{"PATH=:rel/dir:/usr/bin", "HOME=" + t.TempDir()}
	h.op.SetFail(opmock.FailDenied)
	var seen [][]string
	h.hooks.newResolver = func(env []string, opPath string) *secret.Resolver {
		seen = append(seen, slices.Clone(env))
		return newResolver(env, opPath)
	}
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhaseSecrets)
	if calls := h.opCalls(); len(calls) != 1 {
		t.Errorf("op was called %d times, want 1", len(calls))
	}
	if len(seen) != 2 {
		t.Fatalf("%d resolvers were made, want 2 (check, resolve)", len(seen))
	}
	want := h.op.BinDir() + ":/usr/bin"
	for i, env := range seen {
		if got := pathOf(env); got != want {
			t.Errorf("resolver %d got PATH %q, want %q", i, got, want)
		}
	}
}
