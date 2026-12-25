package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// Tests of the hub subcommand (docs/dev/design/m1-hub/ §7, §8 "I のテスト").
// What reaches hub.Run runs in a hub process (the cli-test-hub role of this
// test binary), never in the test process: the subcommand points the
// standard logger elsewhere and catches signals for the whole process. The
// behaviour of hub.Run itself is tested in internal/hub. Names of tests that
// listen on a socket are short: t.TempDir() contains them, and a socket path
// on macOS has at most 103 bytes.

// Dummy values (docs/dev/test-doubles/ §3).
const (
	testToken = "github_pat_dummyCLI"
	tokenEnv  = "CLI_TEST_TOKEN"
)

// hubWait bounds the wait for a hub process to end. A hub stops within about
// 28s (spec §8); under the race detector every process that exits with 0
// takes about a second more (D42).
const hubWait = 60 * time.Second

// readyWait bounds the wait for a hub process to serve its health endpoint.
const readyWait = 30 * time.Second

// portAttempts is how often startReady starts a hub again when the port that
// the hub picked for its upstream was taken (docs/dev/design/m1-hub/ §5.1).
const portAttempts = 3

// ---- the command line, without a hub ----

func TestHubArgs(t *testing.T) {
	// None of these reach hub.Run, so they may run in the test process.
	tests := []struct {
		name string
		args []string
		code int
		want string // in stderr
	}{
		{"none", nil, ExitError, "--config is required"},
		{"empty config", []string{"--config", "", "--socket", "s"}, ExitError, "--config is required"},
		{"no socket", []string{"--config", "c.toml"}, ExitError, "--socket is required"},
		{"extra", []string{"--config", "c.toml", "--socket", "s", "more"}, ExitError, "unexpected arguments"},
		{"unknown flag", []string{"--config", "c.toml", "--socket", "s", "--bogus", "k"}, ExitError, "flag provided but not defined"},
		{"no value", []string{"--config"}, ExitError, "flag needs an argument"},
		// The flags of the relay (docs/dev/design/m2-relay/ §3.4).
		{"stdin without digest", []string{"--config", "c.toml", "--socket", "s", "--config-stdin"}, ExitError, "--config-sha256 is required with --config-stdin"},
		{"digest without stdin", []string{"--config", "c.toml", "--socket", "s", "--config-sha256", strings.Repeat("0", 64)}, ExitError, "--config-sha256 is used only with --config-stdin"},
		{"empty digest without stdin", []string{"--config", "c.toml", "--socket", "s", "--config-sha256="}, ExitError, "--config-sha256 is used only with --config-stdin"},
		{"empty digest", []string{"--config", "c.toml", "--socket", "s", "--config-stdin", "--config-sha256="}, ExitError, "--config-sha256 must be 64 hexadecimal digits"},
		{"digest too short", []string{"--config", "c.toml", "--socket", "s", "--config-stdin", "--config-sha256", strings.Repeat("0", 63)}, ExitError, "--config-sha256 must be 64 hexadecimal digits"},
		{"digest too long", []string{"--config", "c.toml", "--socket", "s", "--config-stdin", "--config-sha256", strings.Repeat("0", 66)}, ExitError, "--config-sha256 must be 64 hexadecimal digits"},
		{"digest not hex", []string{"--config", "c.toml", "--socket", "s", "--config-stdin", "--config-sha256", strings.Repeat("g", 64)}, ExitError, "--config-sha256 must be 64 hexadecimal digits"},
		{"negative lock fd", []string{"--config", "c.toml", "--socket", "s", "--lock-fd", "-1"}, ExitError, "--lock-fd must be a descriptor number"},
		{"lock fd not a number", []string{"--config", "c.toml", "--socket", "s", "--lock-fd", "x"}, ExitError, "invalid value"},
		// The key: lowercase hexadecimal, at most 64 digits; empty is none.
		{"key upper case", []string{"--config", "c.toml", "--socket", "s", "--key", "0123456789ABCDEF"}, ExitError, "--key must be lowercase hexadecimal digits"},
		{"key too long", []string{"--config", "c.toml", "--socket", "s", "--key", strings.Repeat("a", 65)}, ExitError, "--key must be lowercase hexadecimal digits"},
		{"key not hex", []string{"--config", "c.toml", "--socket", "s", "--key", "0123456789abcdeg"}, ExitError, "--key must be lowercase hexadecimal digits"},
		{"key a path", []string{"--config", "c.toml", "--socket", "s", "--key", "../ab"}, ExitError, "--key must be lowercase hexadecimal digits"},
		{"help", []string{"--help"}, ExitOK, "Usage:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), append([]string{"hub"}, tt.args...), nil, &stdout, &stderr)
			if code != tt.code {
				t.Errorf("exit code = %d, want %d (stderr %q)", code, tt.code, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.want)
			}
			if tt.code != ExitOK && !strings.HasPrefix(stderr.String(), errorPrefix+"hub: ") {
				t.Errorf("stderr = %q, want prefix %q", stderr.String(), errorPrefix+"hub: ")
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

// ---- the exit codes ----

func TestExitCode(t *testing.T) {
	phaseErr := func(p hub.Phase, err error) error { return &hub.Error{Phase: p, Err: err} }
	cause := errors.New("cause")
	exited := &upstream.ExitError{Code: 3}
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, ExitOK},
		{"config", phaseErr(hub.PhaseConfig, cause), ExitError},
		{"precondition", phaseErr(hub.PhasePrecondition, cause), ExitError},
		{"secrets", phaseErr(hub.PhaseSecrets, cause), ExitStartFailed},
		{"upstream", phaseErr(hub.PhaseUpstream, cause), ExitStartFailed},
		{"listen", phaseErr(hub.PhaseListen, cause), ExitStartFailed},
		{"runtime", phaseErr(hub.PhaseRuntime, exited), ExitUpstreamExited},
		// The owner check failed while the hub served (spec §10 D56).
		{"runtime not verified", phaseErr(hub.PhaseRuntime, &upstream.OwnerError{Reason: upstream.OwnerChanged, Port: 1}), ExitUpstreamExited},
		{"cleanup", phaseErr(hub.PhaseCleanup, errors.Join(exited, cause)), ExitCleanupFailed},
		{"config joined", phaseErr(hub.PhaseConfig, errors.Join(cause, errors.New("other"))), ExitError},
		{"wrapped", fmt.Errorf("wrapped: %w", phaseErr(hub.PhaseRuntime, exited)), ExitUpstreamExited},
		{"joined", errors.Join(cause, phaseErr(hub.PhaseSecrets, cause)), ExitStartFailed},
		// Cleanup wins wherever it is in the tree.
		{"cleanup joined last", errors.Join(phaseErr(hub.PhaseRuntime, exited), phaseErr(hub.PhaseCleanup, cause)), ExitCleanupFailed},
		{"cleanup joined first", errors.Join(phaseErr(hub.PhaseCleanup, cause), phaseErr(hub.PhaseRuntime, exited)), ExitCleanupFailed},
		{"cleanup nested", phaseErr(hub.PhaseUpstream, phaseErr(hub.PhaseCleanup, cause)), ExitCleanupFailed},
		{"cleanup in a join in a wrap", fmt.Errorf("x: %w", errors.Join(phaseErr(hub.PhaseListen, cause), phaseErr(hub.PhaseCleanup, cause))), ExitCleanupFailed},
		// Without a known phase nobody can say that nothing is left.
		{"no phase", cause, ExitCleanupFailed},
		{"unknown phase", phaseErr(hub.Phase(99), cause), ExitCleanupFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitCode(tt.err); got != tt.want {
				t.Errorf("exitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestPrintError(t *testing.T) {
	var stderr bytes.Buffer
	printError(&stderr, &hub.Error{Phase: hub.PhaseConfig, Err: errors.New("a.toml: upstream.command: is required\na.toml: x: unknown key")})
	want := errorPrefix + "invalid server definition: a.toml: upstream.command: is required\n" +
		errorPrefix + "a.toml: x: unknown key\n"
	if stderr.String() != want {
		t.Errorf("printed %q, want %q", stderr.String(), want)
	}

	// An error that is not a *hub.Error: only its type.
	stderr.Reset()
	printError(&stderr, fmt.Errorf("wrapped: %w", errors.New("Bearer "+testToken)))
	want = errorPrefix + "internal error: the hub ended with an error of type *fmt.wrapError\n"
	if stderr.String() != want {
		t.Errorf("printed %q, want %q", stderr.String(), want)
	}
}

// ---- hub processes ----

// TestHubExit runs a hub process to each end that a server definition can
// reach from outside internal/hub (PhaseListen and PhaseCleanup cannot be
// made from here; TestExitCode covers their codes).
func TestHubExit(t *testing.T) {
	tests := []struct {
		name  string
		args  string // more arguments of the upstream role, TOML
		setup func(s *hubSetup)
		ready bool // wait for the hub to serve before it ends
		code  int
		want  string // in stderr, if not empty
	}{
		{
			name: "config",
			setup: func(s *hubSetup) {
				// Three problems (upstream.args, upstream.bogus,
				// upstream.command): one line each.
				s.writeConfig("[upstream]\nkind = \"exec\"\nbogus = 1\n")
			},
			code: ExitError,
		},
		{
			name:  "precondition",
			setup: func(s *hubSetup) { s.sock = filepath.Join(s.t.TempDir(), "none", "h.sock") },
			code:  ExitError,
		},
		{
			name: "secrets",
			// A value that cannot be an HTTP header value.
			setup: func(s *hubSetup) { s.token = testToken + "\tX" },
			code:  ExitStartFailed,
		},
		{
			name: "name",
			// --name reaches hub.Run: a name of the wrong form is refused.
			setup: func(s *hubSetup) { s.hubArgs = []string{"--name", "a b"} },
			code:  ExitError,
			want:  "the server name must match",
		},
		{name: "upstream", args: `, "-exit"`, code: ExitStartFailed},
		{name: "runtime", args: `, "-lifetime", "4s"`, ready: true, code: ExitUpstreamExited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newHubSetup(t, tt.args)
			if tt.setup != nil {
				tt.setup(s)
			}
			var p *hubProcess
			if tt.ready {
				p = s.startReady()
			} else {
				p = s.start()
			}
			code := p.wait()
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, tt.code, p.stderr.String())
			}
			p.requireClean()
			requireErrorLines(t, p.stderr.String(), tt.name == "config")
			if tt.want != "" && !strings.Contains(p.stderr.String(), tt.want) {
				t.Errorf("stderr does not contain %q; stderr:\n%s", tt.want, p.stderr.String())
			}
		})
	}
}

// requireErrorLines checks that every line of a hub's stderr is either a log
// record or a line of the error with the prefix of the CLI, and that there is
// an error line (two or more with several).
func requireErrorLines(t *testing.T, stderr string, several bool) {
	t.Helper()
	errorLines := 0
	for line := range strings.Lines(stderr) {
		switch {
		case strings.HasPrefix(line, "time="):
		case strings.HasPrefix(line, errorPrefix):
			errorLines++
		default:
			t.Errorf("stderr has a line that is neither a log record nor an error line: %q", line)
		}
	}
	if errorLines == 0 || (several && errorLines < 2) {
		t.Errorf("stderr has %d error lines; stderr:\n%s", errorLines, stderr)
	}
}

// TestHubLog is D34: the upstream writes bytes that repeat the injected
// Authorization on an idle connection, and net/http's Transport in the hub
// quotes them on the standard logger. The hub's stderr must have the fixed
// line instead, and no piece of the token. The fixed line also shows that
// the Transport did write there, so the test is not vacuous.
func TestHubLog(t *testing.T) {
	t.Parallel()
	s := newHubSetup(t, `, "-unsolicited"`)
	p := s.startReady()

	client := unixClient(s.sock)
	defer client.CloseIdleConnections()
	// Each request makes the upstream write its bytes once. The hub's
	// Transport may have closed the connection before (it does so, without a
	// word, when its writeLoop reports the request as written more than 50ms
	// after the response was read); the upstream role answers late to avoid
	// that, and reports msgHubClosedConn when it happened anyway. Only then
	// is the request sent again. Without that report, a missing fixed line
	// fails the test at once: the bytes reached an idle connection and went
	// somewhere other than the standard logger.
	for attempt := 1; ; attempt++ {
		closedBefore := strings.Count(p.stderr.String(), msgHubClosedConn)
		postMCP(t, client)
		closed := func(stderr string) bool { return strings.Count(stderr, msgHubClosedConn) > closedBefore }
		p.waitStderrFunc(10*time.Second, func(stderr string) bool {
			return strings.Contains(stderr, msgStandardLogWithheld) || closed(stderr)
		})
		stderr := p.stderr.String()
		if strings.Contains(stderr, msgStandardLogWithheld) {
			if !strings.Contains(stderr, "source=standard_log") {
				t.Errorf("the fixed line has no source=standard_log")
			}
			break
		}
		if closed(stderr) && attempt < 3 {
			t.Logf("attempt %d: the hub had closed the connection before the upstream wrote its bytes; sending again", attempt)
			continue
		}
		if closed(stderr) {
			t.Errorf("the hub closed the connection before the upstream wrote its bytes, %d times", attempt)
		} else {
			t.Errorf("the hub did not log %q, and the upstream did not report a closed connection", msgStandardLogWithheld)
		}
		break
	}
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
	if t.Failed() {
		t.Logf("stderr of the hub:\n%s", p.stderr.String())
	}
}

// postMCP sends one MCP request through the hub and expects the answer of
// the upstream role.
func postMCP(t *testing.T, client *http.Client) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://hub/mcp", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "{}" {
		t.Fatalf("POST /mcp: status %d, body %q; want 200 and {}", resp.StatusCode, body)
	}
}

// TestHubStop stops a hub with SIGINT, and sends SIGINT again while the
// upstream takes its time to stop: the hub logs it, keeps cleaning up and
// ends with 0.
func TestHubStop(t *testing.T) {
	t.Parallel()
	s := newHubSetup(t, `, "-slowstop", "3s"`)
	p := s.startReady()

	p.signal(syscall.SIGINT)
	if !p.waitStderr(msgStopping, 10*time.Second) {
		t.Fatalf("the hub did not log %q; stderr:\n%s", msgStopping, p.stderr.String())
	}
	p.signal(syscall.SIGINT)
	if !p.waitStderr(msgAlreadyStopping, 10*time.Second) {
		t.Fatalf("the hub did not log %q; stderr:\n%s", msgAlreadyStopping, p.stderr.String())
	}
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
}

// TestHubPipe stops a hub whose stderr is a pipe that nobody reads any
// more (`hub ... 2>&1 | tee` after Ctrl-C has ended tee first). Its writes
// to stderr fail with EPIPE; the hub must not die of SIGPIPE, but clean up
// and end with 0: no upstream process and no socket are left.
func TestHubPipe(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "upstream.pid")
	s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile))
	s.stderrPipe = true
	p := s.startReady()
	pid := readPID(t, pidFile)

	p.closeStderr()
	p.signal(syscall.SIGINT)
	if code := p.wait(); code != ExitOK {
		t.Errorf("exit code = %d (%s), want %d", code, p.cmd.ProcessState, ExitOK)
	}
	requireNoSocket(t, s.sock)
	requireGone(t, "the upstream", pid)
	if out := p.stdout.String(); out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
}

// TestHubHangup stops a hub with SIGHUP, as closing its terminal does: it
// cleans up and ends with 0, leaving no upstream process and no socket.
func TestHubHangup(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "upstream.pid")
	s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile))
	p := s.startReady()
	pid := readPID(t, pidFile)

	p.signal(syscall.SIGHUP)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d (%s), want %d; stderr:\n%s", code, p.cmd.ProcessState, ExitOK, p.stderr.String())
	}
	if !strings.Contains(p.stderr.String(), msgStopping) {
		t.Errorf("the hub did not log %q; stderr:\n%s", msgStopping, p.stderr.String())
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
	requireGone(t, "the upstream", pid)
}

// readPID reads the process id that the upstream role wrote.
func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the pid of the upstream: %v", err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil || pid <= 0 {
		t.Fatalf("pid file has %q", data)
	}
	return pid
}

// requireGone fails unless the process pid is gone within a few seconds.
// A hub that ended has waited for its upstream, so it is not a zombie.
func requireGone(t *testing.T, what string, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			// Do not leave it running for the other tests.
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("%s (pid %d) is still running (kill 0: %v)", what, pid, err)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ---- harness ----

// hubSetup is the setting of one hub process.
type hubSetup struct {
	t      *testing.T
	exe    string
	dir    string
	config string
	sock   string
	token  string // the value of tokenEnv

	hubArgs    []string   // more arguments of the hub subcommand
	stderrPipe bool       // the hub's stderr is a pipe (see hubProcess.closeStderr)
	stderrGone bool       // the hub's stderr is a pipe whose read end is closed before the start
	stdin      []byte     // what the hub reads on stdin; nil: /dev/null
	extraFiles []*os.File // descriptors 3, 4, ... of the hub

	// completeDirs, when not nil, runs the hub in the cli-test-completing
	// role with these directories as completeDirs (path_test.go).
	completeDirs []string
	// environ, when not nil, is the environment of the hub instead of env();
	// the test checks the doubles in it itself.
	environ []string
}

// The server definition. The upstream is the cli-test-upstream role; the
// token comes from an env: reference, so op is never looked up. The
// upstream role exits with status 0 when the hub stops it, and GORACE turns
// off its sleep at exit under the race detector (raceexit).
const hubConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["` + upstreamRoleArg + `", "-port", "${port}"@ARGS@]
ready_path = "` + upstreamReadyPath + `"
ready_timeout = "20s"

[secrets]
TOKEN = "env:` + tokenEnv + `"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"

[inject.env]
` + raceexit.Name + ` = "` + raceexit.Value + `"
`

// newHubSetup writes the server definition with more arguments for the
// upstream role (TOML, starting with a comma, or empty).
func newHubSetup(t *testing.T, upstreamArgs string) *hubSetup {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &hubSetup{t: t, exe: exe, dir: t.TempDir(), sock: testSocketPath(t), token: testToken}
	config := strings.ReplaceAll(hubConfig, "@EXE@", strconv.Quote(exe))
	s.writeConfig(strings.ReplaceAll(config, "@ARGS@", upstreamArgs))
	return s
}

func (s *hubSetup) writeConfig(text string) {
	s.t.Helper()
	s.config = filepath.Join(s.dir, "srv.toml")
	if err := os.WriteFile(s.config, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// env returns the environment of the hub process: nothing of the test
// process. PATH is an empty directory, and the test makes sure that `op`
// resolves to nothing there (the definitions use no op:// reference, so
// the hub does not look for it either). It has no GORACE on purpose: the
// hub role is product code, and the sleep of the race detector at exit is
// the only chance to catch a race that starts late in it (raceexit).
func (s *hubSetup) env() []string {
	s.t.Helper()
	env := []string{"PATH=" + s.t.TempDir(), "HOME=" + s.dir, tokenEnv + "=" + s.token}
	// The PATH that the hub uses: completed (with no completeDirs in the hub
	// role) and cleaned (D20, D29).
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, completeDirs))
	if found, ok := opmock.Resolve(pathOf(clean)); ok {
		s.t.Fatalf("op resolves to %s in a PATH that should have none", found)
	}
	return env
}

// hubProcess is a running hub process.
type hubProcess struct {
	t      *testing.T
	cmd    *exec.Cmd
	sock   string
	stdout *syncBuffer
	stderr *syncBuffer // what the hub wrote to stderr (also with stderrPipe)
	done   chan struct{}

	stderrReader *os.File // with stderrPipe: the read end of the hub's stderr
	stderrCopied chan struct{}
}

// start starts a hub process: the cli-test-hub role with the command line of
// the hub subcommand. A process that is still running when the test ends is
// killed.
func (s *hubSetup) start() *hubProcess {
	s.t.Helper()
	args := append([]string{hubRoleArg, "hub", "--config", s.config, "--socket", s.sock}, s.hubArgs...)
	if s.completeDirs != nil {
		args = append([]string{completingRoleArg, strings.Join(s.completeDirs, ":")}, args...)
	}
	cmd := exec.Command(s.exe, args...)
	cmd.Env = s.environ
	if cmd.Env == nil {
		cmd.Env = s.env()
	}
	cmd.Dir = s.dir
	if s.stdin != nil {
		cmd.Stdin = bytes.NewReader(s.stdin)
	}
	cmd.ExtraFiles = s.extraFiles
	p := &hubProcess{t: s.t, cmd: cmd, sock: s.sock, stdout: &syncBuffer{}, stderr: &syncBuffer{}, done: make(chan struct{})}
	// Registered before the cleanups below, so it runs once the hub has
	// ended and its stderr is complete. That stderr has the reports of the
	// hub itself and, through its log, of the upstream role: a race in
	// either does not always fail the test on its own (raceexit).
	s.t.Cleanup(func() { raceexit.RequireNoReport(s.t, "stderr of the hub process", p.stderr.String()) })
	cmd.Stdout = p.stdout
	var stderrWriter *os.File
	switch {
	case s.stderrGone:
		// Every write of the hub to stderr fails with EPIPE; p.stderr stays
		// empty.
		r, w, err := os.Pipe()
		if err != nil {
			s.t.Fatal(err)
		}
		_ = r.Close()
		stderrWriter = w
		cmd.Stderr = w
	case s.stderrPipe:
		// The hub writes to the pipe itself, as to a `| tee`; the test reads
		// it until closeStderr.
		r, w, err := os.Pipe()
		if err != nil {
			s.t.Fatal(err)
		}
		p.stderrReader, stderrWriter = r, w
		p.stderrCopied = make(chan struct{})
		cmd.Stderr = w
	default:
		cmd.Stderr = p.stderr
	}
	err := cmd.Start()
	if stderrWriter != nil {
		_ = stderrWriter.Close()
	}
	if p.stderrReader != nil {
		go func() {
			_, _ = io.Copy(p.stderr, p.stderrReader)
			close(p.stderrCopied)
		}()
		s.t.Cleanup(p.closeStderr)
	}
	if err != nil {
		s.t.Fatal(err)
	}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	s.t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = cmd.Process.Kill()
			<-p.done
		}
	})
	return p
}

// closeStderr closes the read end of the hub's stderr (stderrPipe): the
// hub's next write to stderr fails with EPIPE.
func (p *hubProcess) closeStderr() {
	if p.stderrReader == nil {
		return
	}
	_ = p.stderrReader.Close()
	<-p.stderrCopied
}

// startReady starts a hub process and returns once it serves its health
// endpoint. When the upstream could not bind the port the hub picked, the
// hub is started again: that race (§5.1) is not what these tests are about.
func (s *hubSetup) startReady() *hubProcess {
	s.t.Helper()
	for attempt := 1; ; attempt++ {
		p := s.start()
		if p.waitReady() {
			return p
		}
		code := p.wait()
		if attempt < portAttempts && code == ExitStartFailed && strings.Contains(p.stderr.String(), "address already in use") {
			s.t.Logf("the port of the upstream was taken; starting the hub again")
			continue
		}
		s.t.Fatalf("the hub ended with %d before it was ready; stderr:\n%s", code, p.stderr.String())
	}
}

// waitReady reports whether the hub serves its health endpoint before it
// ends and within readyWait.
func (p *hubProcess) waitReady() bool {
	client := unixClient(p.sock)
	defer client.CloseIdleConnections()
	deadline := time.Now().Add(readyWait)
	for time.Now().Before(deadline) {
		select {
		case <-p.done:
			return false
		default:
		}
		if resp, err := client.Get("http://hub/_relay/health"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	p.t.Fatalf("the hub was not ready in %s; stderr:\n%s", readyWait, p.stderr.String())
	return false
}

// waitStderr reports whether text appears in the hub's stderr within d.
func (p *hubProcess) waitStderr(text string, d time.Duration) bool {
	return p.waitStderrFunc(d, func(stderr string) bool { return strings.Contains(stderr, text) })
}

// waitStderrFunc reports whether the hub's stderr satisfies ok within d.
func (p *hubProcess) waitStderrFunc(d time.Duration, ok func(stderr string) bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ok(p.stderr.String()) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ok(p.stderr.String())
}

func (p *hubProcess) signal(sig os.Signal) {
	p.t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		p.t.Fatalf("signal %s: %v", sig, err)
	}
}

// wait returns the exit code of the hub process.
func (p *hubProcess) wait() int {
	p.t.Helper()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(hubWait):
		p.t.Fatalf("the hub did not end in %s; stderr:\n%s", hubWait, p.stderr.String())
		return -1
	}
}

// requireClean checks what an ended hub process wrote: nothing on stdout
// (spec §15), and no piece of the token on stderr.
func (p *hubProcess) requireClean() {
	p.t.Helper()
	if out := p.stdout.String(); out != "" {
		p.t.Errorf("stdout = %q, want empty", out)
	}
	requireNoToken(p.t, "stdout", p.stdout.String())
	requireNoToken(p.t, "stderr", p.stderr.String())
}

// requireNoToken fails if text contains any 8-byte piece of testToken.
func requireNoToken(t testing.TB, what, text string) {
	t.Helper()
	for i := 0; i+8 <= len(testToken); i++ {
		if piece := testToken[i : i+8]; strings.Contains(text, piece) {
			t.Errorf("%s contains %q, a piece of the token", what, piece)
			return
		}
	}
}

func requireNoSocket(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket %s is still there (Lstat: %v)", path, err)
	}
}

// unixClient returns an HTTP client that talks to the hub on sock.
func unixClient(sock string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
		Timeout: 10 * time.Second,
	}
}

// maxSocketPath is the longest socket path the OS takes (docs/dev/design/m1-hub/ §6.4).
func maxSocketPath() int {
	if runtime.GOOS == "darwin" {
		return 103
	}
	return 107
}

// testSocketPath returns <dir>/s/h.sock in a directory of the test; s is
// private, as the hub requires. Only when that path is too long for the OS
// does it use a short directory of its own (U7).
func testSocketPath(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "s")
	if len(filepath.Join(dir, "h.sock")) > maxSocketPath() {
		short, err := os.MkdirTemp("", "cli")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(short) })
		dir = filepath.Join(short, "s")
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "h.sock")
}

// TestHubConfigStdinFromRun: with --config-stdin, the hub subcommand reads
// the stdin that Run gets, not the process's (docs/dev/design/m2-relay/ §3.3).
// The child gets the definition through Run, and /dev/null as its own stdin.
// The definition matches its digest and is wrong (no command), so the hub
// ends with 1 at the check of the definition, after the read, with the line
// of that check; had it read /dev/null, it would end at the digest, and had
// it ignored the definition, it would fail on the missing file instead.
func TestHubConfigStdinFromRun(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	definition := []byte("[upstream]\nkind = \"exec\"\n")
	input := filepath.Join(dir, "definition")
	if err := os.WriteFile(input, definition, 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "srv.toml")
	digest := sha256.Sum256(definition)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, hubReaderRoleArg, input,
		"--config", configPath, "--socket", testSocketPath(t), "--key", "ab12",
		"--config-stdin", "--config-sha256", hex.EncodeToString(digest[:]))
	cmd.Env = []string{"PATH=" + t.TempDir(), "HOME=" + t.TempDir()}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != ExitError {
		t.Fatalf("exit code = %d (%v), want %d; stderr:\n%s", code, err, ExitError, stderr.String())
	}
	if strings.Contains(stderr.String(), msgConfigIncomplete) || strings.Contains(stderr.String(), "from stdin") {
		t.Errorf("the hub did not get the definition that Run got; stderr:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), configPath) {
		t.Errorf("stderr does not report the definition %s:\n%s", configPath, stderr.String())
	}
	// Only the check of the definition that Run got says this; a hub that
	// read nothing and went to configPath (which does not exist) would not.
	if want := `upstream.command: is required when upstream.kind is "exec"`; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr does not have %q, of the check of the definition that Run got:\n%s", want, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}
