package upstream

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// The tests of StartDocker run the fake docker (docs/dev/test-doubles/ §6),
// never the real one: DockerPath is the absolute path of the shim, and the
// PATH of every docker command holds only the directory of the shim, which
// the harness checks before anything runs.

const (
	testImage     = "example.invalid/upstream:test"
	testContainer = "mcp-repo-relay-test-0123abcd"
	// testToken is a dummy token (docs/dev/test-doubles/ §3).
	testToken = "github_pat_dummyD1"
)

// dockerHarness holds what one test gives to StartDocker and checks at the
// end of the test that no container is left.
type dockerHarness struct {
	t     *testing.T
	fake  *fakedocker.Fake
	out   *recorder // Options.Output
	logs  *recorder // Options.Logger, at debug level
	hooks dockerHooks
	// allowLeft is set by the tests in which the cleanup fails on purpose;
	// fakedocker.New kills what they leave.
	allowLeft bool
}

func newDockerHarness(t *testing.T) *dockerHarness {
	t.Helper()
	h := &dockerHarness{t: t, fake: fakedocker.New(t), out: &recorder{}, logs: &recorder{}, hooks: defaultDockerHooks}
	// Registered after fakedocker.New, so it runs before the fake kills what
	// is left, and after every Stop that the test registered later.
	t.Cleanup(func() {
		if !h.allowLeft {
			for _, c := range h.fake.Containers() {
				t.Errorf("container %s (pid %d) was left running", c.Name, c.PID)
			}
		}
		// A race in docker run does not fail the test on its own (raceexit).
		raceexit.RequireNoReport(t, "output of docker run", h.out.String())
		if t.Failed() || testing.Verbose() {
			t.Logf("log of the upstream package:\n%s", h.logs.String())
		}
		if t.Failed() {
			t.Logf("docker commands:\n%s", formatCalls(h.fake.Calls()))
			t.Logf("output of docker run:\n%s", truncate(h.out.String(), 4000))
		}
	})
	return h
}

func formatCalls(calls [][]string) string {
	var b strings.Builder
	for _, call := range calls {
		b.WriteString("docker " + strings.Join(call, " ") + "\n")
	}
	return b.String()
}

// pathOf returns the value of PATH in env.
func pathOf(env []string) string {
	path := ""
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "PATH="); ok {
			path = value
		}
	}
	return path
}

// cliEnv is the environment of the docker commands for the current settings
// of the fake. Its PATH is only the directory of the shim.
func (h *dockerHarness) cliEnv() Env {
	h.t.Helper()
	env := h.fake.Env(nil)
	if got, want := pathOf(env), h.fake.BinDir(); got != want {
		h.t.Fatalf("PATH = %q, want only the directory of the fake %q", got, want)
	}
	h.fake.RequireFirstInPath(h.t, pathOf(env))
	return env
}

// spec is a spec for the current settings of the fake. Configure the fake
// before calling it: the settings travel in CLIEnv.
func (h *dockerHarness) spec() DockerSpec {
	h.t.Helper()
	return DockerSpec{
		DockerPath:    h.fake.Path(),
		CLIEnv:        h.cliEnv(),
		Image:         testImage,
		Args:          []string{"http"},
		ContainerPort: 8082,
		Name:          testContainer,
		Labels:        map[string]string{"mcp-repo-relay.server": "test"},
	}
}

func (h *dockerHarness) opts() Options {
	return Options{
		ReadyPath:    fakeReadyPath,
		ReadyTimeout: 20 * time.Second,
		StopGrace:    2 * time.Second,
		Output:       h.out,
		Logger:       slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
}

// start calls startDocker and, if it succeeded, stops the upstream at the
// end of the test.
func (h *dockerHarness) start(ctx context.Context, s DockerSpec, o Options) (Upstream, error) {
	h.t.Helper()
	up, err := startDocker(ctx, s, o, h.hooks)
	if err == nil {
		h.t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_ = up.Stop(ctx)
		})
	}
	return up, err
}

func (h *dockerHarness) mustStart(s DockerSpec, o Options) Upstream {
	h.t.Helper()
	up, err := h.start(context.Background(), s, o)
	if err != nil {
		h.t.Fatalf("StartDocker: %v", err)
	}
	return up
}

// mustFail calls startDocker and fails the test if it succeeds.
func (h *dockerHarness) mustFail(ctx context.Context, s DockerSpec, o Options) error {
	h.t.Helper()
	up, err := h.start(ctx, s, o)
	if err == nil {
		h.t.Fatal("StartDocker succeeded")
	}
	if up != nil {
		h.t.Error("StartDocker returned an Upstream together with an error")
	}
	return err
}

func (h *dockerHarness) requireNoContainers() {
	h.t.Helper()
	if containers := h.fake.Containers(); len(containers) != 0 {
		h.t.Fatalf("%d containers are running, want none: %v", len(containers), containers)
	}
}

// requireLastCall checks that the last docker command was want.
func (h *dockerHarness) requireLastCall(want ...string) {
	h.t.Helper()
	calls := h.fake.Calls()
	if len(calls) == 0 || !slices.Equal(calls[len(calls)-1], want) {
		h.t.Fatalf("the last docker command is not %q:\n%s", want, formatCalls(calls))
	}
}

// commands returns the docker commands that start with verb.
func (h *dockerHarness) commands(verb string) [][]string {
	var found [][]string
	for _, call := range h.fake.Calls() {
		if len(call) > 0 && call[0] == verb {
			found = append(found, call)
		}
	}
	return found
}

// requireNoValue fails the test if any docker command, the log or the
// output contains value.
func (h *dockerHarness) requireNoValue(value string) {
	h.t.Helper()
	for _, call := range h.fake.Calls() {
		for _, arg := range call {
			if strings.Contains(arg, value) {
				h.t.Errorf("a docker command line contains a secret value: docker %s", call[0])
			}
		}
	}
	if strings.Contains(h.logs.String(), value) {
		h.t.Error("the log contains a secret value")
	}
	if strings.Contains(h.out.String(), value) {
		h.t.Error("the output contains a secret value")
	}
}

func TestDockerRunArgs(t *testing.T) {
	t.Parallel()
	s := DockerSpec{
		DockerPath:    "/usr/bin/docker",
		Image:         testImage,
		Args:          []string{"http", "--port", "9000"},
		ContainerPort: 9000,
		ContainerEnv:  Env{"ZED=" + testToken, "ALPHA=a=b", "ZED=" + testToken + "x"},
		Name:          testContainer,
		Labels:        map[string]string{"z.key": "last", "a.key": "first"},
	}
	if err := s.validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	want := []string{
		"run", "--rm", "--pull=never", "--name", testContainer,
		"--label", "a.key=first", "--label", "z.key=last",
		"-p", "127.0.0.1::9000",
		"-e", "ALPHA", "-e", "ZED",
		testImage, "http", "--port", "9000",
	}
	if got := dockerRunArgs(s); !slices.Equal(got, want) {
		t.Errorf("dockerRunArgs =\n%q\nwant\n%q", got, want)
	}
}

func TestDockerRunEnv(t *testing.T) {
	t.Parallel()
	cli := Env{"PATH=/fake/bin", "ZED=from-cli", "KEEP=1", "ZED=from-cli-again"}
	container := Env{"ZED=" + testToken, "ALPHA=a=b", "ZED=" + testToken + "x"}
	want := []string{"PATH=/fake/bin", "KEEP=1", "ALPHA=a=b", "ZED=" + testToken + "x"}
	if got := dockerRunEnv(cli, container); !slices.Equal(got, want) {
		t.Errorf("dockerRunEnv = %q, want %q", got, want)
	}
	if got := dockerRunEnv(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("dockerRunEnv(nil, nil) = %#v, want an empty, non-nil slice", got)
	}
}

func TestDockerStopSeconds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		grace time.Duration
		want  int
	}{
		{time.Nanosecond, 1},
		{300 * time.Millisecond, 1},
		{time.Second, 1},
		{time.Second + time.Nanosecond, 2},
		{1500 * time.Millisecond, 2},
		{5 * time.Second, 5},
	}
	for _, tt := range tests {
		if got := dockerStopSeconds(tt.grace); got != tt.want {
			t.Errorf("dockerStopSeconds(%v) = %d, want %d", tt.grace, got, tt.want)
		}
	}
}

func TestParseDockerPort(t *testing.T) {
	t.Parallel()
	tests := []struct {
		out      string
		overflow bool
		port     int
		ok       bool
	}{
		{"127.0.0.1:55001\n", false, 55001, true},
		{"127.0.0.1:55001", false, 0, false}, // no end of line: cut off
		{"127.0.0.1:55001\r\n", false, 0, false},
		{"0.0.0.0:55001\n", false, 0, false},
		{"[::]:55001\n", false, 0, false},
		{"0.0.0.0:55001\n[::]:55001\n", false, 0, false},
		{"127.0.0.1:55001\n127.0.0.1:55002\n", false, 0, false},
		{"127.0.0.1:0\n", false, 0, false},
		{"127.0.0.1:65536\n", false, 0, false},
		{"127.0.0.1:+80\n", false, 0, false},
		{"127.0.0.1:080\n", false, 0, false},
		{"localhost:55001\n", false, 0, false},
		{"\n", false, 0, false},
		{"", false, 0, false},
		{"127.0.0.1:55001\n", true, 0, false},
	}
	for _, tt := range tests {
		port, ok := parseDockerPort([]byte(tt.out), tt.overflow)
		if port != tt.port || ok != tt.ok {
			t.Errorf("parseDockerPort(%q, %v) = %d, %v; want %d, %v", tt.out, tt.overflow, port, ok, tt.port, tt.ok)
		}
	}
}

// The limit of a docker command must not look like the end of the caller's
// ctx; only the error of a start is kept for errors.Is.
func TestCLIResultFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		res  cliResult
		want string
	}{
		{cliResult{code: 1}, "docker port exited with code 1"},
		{cliResult{code: -1, err: context.DeadlineExceeded}, "docker port did not finish in time"},
		{cliResult{code: -1, err: context.Canceled}, "docker port was canceled"},
		{cliResult{code: -1, err: spawnError(&fs.PathError{Op: "fork/exec", Path: "/secret/path", Err: fs.ErrNotExist})}, "docker port could not be started: fork/exec: file does not exist"},
	}
	for _, tt := range tests {
		err := tt.res.failure("docker port")
		if err.Error() != tt.want {
			t.Errorf("failure = %q, want %q", err, tt.want)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			t.Errorf("failure %q wraps the error of a context", err)
		}
	}
	if err := (cliResult{code: -1, err: spawnError(&fs.PathError{Op: "fork/exec", Path: "/x", Err: fs.ErrNotExist})}).failure("docker"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("failure %q does not wrap the error of the start", err)
	}
}

func TestBoundedBuffer(t *testing.T) {
	t.Parallel()
	b := &boundedBuffer{limit: 4}
	for _, chunk := range []string{"ab", "cdef", "gh"} {
		if n, err := b.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write(%q) = %d, %v; want %d, nil", chunk, n, err, len(chunk))
		}
	}
	if string(b.buf) != "abcd" || !b.overflow {
		t.Errorf("buffer = %q, overflow %v; want \"abcd\", true", b.buf, b.overflow)
	}
}

func TestStartDockerReadyAndStop(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	spec, opts := h.spec(), h.opts()
	up := h.mustStart(spec, opts)

	containers := h.fake.Containers()
	if len(containers) != 1 || containers[0].Name != testContainer {
		t.Fatalf("containers = %v, want one named %s", containers, testContainer)
	}
	hostPort := strconv.Itoa(containers[0].HostPort)
	if got, want := up.URL().String(), "http://127.0.0.1:"+hostPort; got != want {
		t.Fatalf("URL() = %q, want %q (the port that docker port reports)", got, want)
	}
	up.URL().Path = "/changed" // the caller gets its own copy
	if got := up.URL().Path; got != "" {
		t.Fatalf("URL() after changing a returned value has path %q", got)
	}
	if status, _ := (&harness{t: t}).get(up.URL().String() + fakeReadyPath); status != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200", fakeReadyPath, status)
	}
	requireNotDone(t, up)
	if err := up.Err(); err != nil {
		t.Fatalf("Err() while running = %v, want nil", err)
	}

	runs := h.fake.RunCalls()
	wantRun := []string{
		"run", "--rm", "--pull=never", "--name", testContainer,
		"--label", "mcp-repo-relay.server=test",
		"-p", "127.0.0.1::8082",
		testImage, "http",
	}
	if len(runs) != 1 || !slices.Equal(runs[0].Args, wantRun) {
		t.Fatalf("docker run calls = %v, want one with %q", runs, wantRun)
	}
	for _, call := range h.commands("port") {
		if want := []string{"port", testContainer, "8082/tcp"}; !slices.Equal(call, want) {
			t.Errorf("docker port call = %q, want %q", call, want)
		}
	}

	elapsed, err := stopNow(t, up)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed > 10*time.Second {
		t.Errorf("Stop took %v; the fake stops on SIGTERM at once", elapsed)
	}
	if !isClosed(up.Done()) {
		t.Fatal("Done is not closed after Stop returned")
	}
	if err := up.Err(); err != nil {
		t.Fatalf("Err() after a requested stop = %v, want nil", err)
	}
	h.requireNoContainers()
	// docker stop with the grace period in seconds, and rm -f last.
	stops := h.commands("stop")
	if want := []string{"stop", "-t", "2", testContainer}; len(stops) != 1 || !slices.Equal(stops[0], want) {
		t.Errorf("docker stop calls = %q, want one %q", stops, want)
	}
	h.requireLastCall("rm", "-f", testContainer)
	if strings.Contains(h.logs.String(), testImage) {
		t.Error("the log contains the image (a value of the configuration)")
	}

	// The second call returns the result of the first and runs nothing.
	before := len(h.fake.Calls())
	if err := up.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	if after := len(h.fake.Calls()); after != before {
		t.Errorf("the second Stop ran %d more docker commands", after-before)
	}

	// The output of docker run reaches Output; that of the other docker
	// commands does not (docker stop and rm -f print the name, docker port
	// the address, each on a line of its own).
	out := h.out.String()
	if !strings.Contains(out, "accepts connections") {
		t.Errorf("Output does not have the output of docker run:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if line == testContainer || line == "127.0.0.1:"+hostPort || strings.HasPrefix(line, "[") {
			t.Errorf("Output has a line of another docker command: %q", line)
		}
	}
}

func TestStartDockerWithoutOutputAndLogger(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	up := h.mustStart(h.spec(), Options{ReadyPath: fakeReadyPath, ReadyTimeout: 20 * time.Second, StopGrace: 2 * time.Second})
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	h.requireNoContainers()
}

// echoHeaders calls the echo_headers tool of the fake upstream directly.
func echoHeaders(t *testing.T, base, authorization string) fakeupstream.EchoResult {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + fakeupstream.ToolName + `","arguments":{}}}`
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, base+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", authorization)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST /mcp: status %d: %s", resp.StatusCode, data)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var msg struct {
			Result struct {
				StructuredContent fakeupstream.EchoResult `json:"structuredContent"`
			} `json:"result"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			t.Fatalf("POST /mcp: %v", err)
		}
		if msg.Error != nil {
			t.Fatalf("tools/call: %s", msg.Error.Message)
		}
		return msg.Result.StructuredContent
	}
	t.Fatalf("POST /mcp: no data in the response (scan error: %v)", sc.Err())
	return fakeupstream.EchoResult{}
}

// The variables of the container go to docker run by name; their values
// reach the container through the environment of docker run, over CLIEnv,
// and never through a command line.
func TestDockerContainerEnv(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	spec := h.spec()
	authorization := "Bearer " + testToken
	// CLIEnv has the name too, with another value: ContainerEnv wins.
	spec.CLIEnv = append(spec.CLIEnv, fakeupstream.EnvExpectedAuthorization+"=Bearer github_pat_dummyCLI")
	spec.ContainerEnv = Env{fakeupstream.EnvExpectedAuthorization + "=" + authorization, "EXTRA_SETTING=1"}
	up := h.mustStart(spec, h.opts())

	runs := h.fake.RunCalls()
	if len(runs) != 1 {
		t.Fatalf("%d docker run calls, want 1", len(runs))
	}
	wantEnv := map[string]bool{fakeupstream.EnvExpectedAuthorization: true, "EXTRA_SETTING": true}
	if len(runs[0].Env) != len(wantEnv) {
		t.Errorf("docker run got -e for %v, want %v", runs[0].Env, wantEnv)
	}
	for name, set := range wantEnv {
		if runs[0].Env[name] != set {
			t.Errorf("-e %s: set in the environment of docker run = %v, want %v", name, runs[0].Env[name], set)
		}
	}
	if !slices.Contains(runs[0].Args, "-e") {
		t.Errorf("docker run has no -e: %q", runs[0].Args)
	}

	if result := echoHeaders(t, up.URL().String(), authorization); !result.Authorization.MatchesExpected {
		t.Error("the container did not get the value of ContainerEnv as its expected Authorization")
	}
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	h.requireNoValue(testToken)
}

// The test sets FAKE_DOCKER_FAIL in its own process: a docker command that
// inherited it would fail. So it cannot run in parallel.
func TestDockerCommandsGetOnlyCLIEnv(t *testing.T) {
	t.Setenv(fakedocker.EnvFail, string(fakedocker.FailImageMissing)+","+string(fakedocker.FailRmFails))
	h := newDockerHarness(t)
	spec := h.spec()
	if err := CheckDockerImage(context.Background(), spec); err != nil {
		t.Fatalf("CheckDockerImage: %v", err)
	}
	up := h.mustStart(spec, h.opts())
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestDockerExitWhileRunning(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	h.fake.SetCrashAfter(200 * time.Millisecond)
	up := h.mustStart(h.spec(), h.opts())

	waitDone(t, up)
	requireExitError(t, up.Err(), fakedocker.ExitDockerError, "")
	// Stop after Done confirms that nothing is left with rm -f, and leaves
	// Err alone. (Here the container ended first and docker run with it, so
	// nothing is left; a docker run that ends on its own, for example after
	// a SIGKILL, could leave the container.)
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop after Done: %v", err)
	}
	requireExitError(t, up.Err(), fakedocker.ExitDockerError, "")
	h.requireLastCall("rm", "-f", testContainer)
	if stops := h.commands("stop"); len(stops) != 0 {
		t.Errorf("docker stop was called for a container whose docker run had exited: %q", stops)
	}
	h.requireNoContainers()
}

func TestDockerExitBeforeReady(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(h *dockerHarness, s *DockerSpec)
		stage Stage
		code  int
	}{
		{
			// docker run ends before the container exists: docker port never
			// succeeds.
			name:  "before the port is known",
			setup: func(h *dockerHarness, _ *DockerSpec) { h.fake.SetFail(fakedocker.FailExitEarly) },
			stage: StageExited,
			code:  fakedocker.ExitDockerError,
		},
		{
			// docker port succeeds, then docker run ends without ever
			// accepting a connection.
			name: "after the port is known",
			setup: func(h *dockerHarness, _ *DockerSpec) {
				h.fake.SetFail(fakedocker.FailExitEarly)
				h.fake.SetReadyDelay(500 * time.Millisecond)
			},
			stage: StageExited,
			code:  fakedocker.ExitDockerError,
		},
		{
			// The upstream rejects its arguments (the container port does not
			// match the port it listens on).
			name:  "upstream fails",
			setup: func(_ *dockerHarness, s *DockerSpec) { s.Args = []string{"http", "--port", "9000"} },
			stage: StageExited,
			code:  fakedocker.ExitUpstreamUsage,
		},
		{
			// Exit code 125: docker itself failed.
			name:  "image missing",
			setup: func(h *dockerHarness, _ *DockerSpec) { h.fake.SetFail(fakedocker.FailImageMissing) },
			stage: StageSpawn,
			code:  fakedocker.ExitRunFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newDockerHarness(t)
			spec := DockerSpec{}
			tt.setup(h, &spec)
			args := spec.Args
			spec = h.spec()
			if args != nil {
				spec.Args = args
			}
			opts := h.opts()

			began := time.Now()
			err := h.mustFail(context.Background(), spec, opts)
			elapsed := time.Since(began)
			requireExitError(t, requireStartError(t, err, tt.stage), tt.code, "")
			if elapsed > opts.ReadyTimeout/2 {
				t.Errorf("StartDocker took %v; it did not notice the exit long before ReadyTimeout (%v)", elapsed, opts.ReadyTimeout)
			}
			h.requireNoContainers()
			h.requireLastCall("rm", "-f", testContainer)
		})
	}
}

func TestDockerReadyTimeout(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	h.fake.SetReadyDelay(time.Minute)
	opts := h.opts()
	// Long enough for docker port to succeed first. Every docker command
	// starts the test binary again, which is slower under the race
	// detector; it no longer sleeps a second at exit (raceexit), so this is
	// room to spare rather than what it needs.
	opts.ReadyTimeout = 5 * time.Second

	began := time.Now()
	err := h.mustFail(context.Background(), h.spec(), opts)
	elapsed := time.Since(began)
	_ = requireStartError(t, err, StageReady)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Errorf("the error looks like the end of a context: %v", err)
	}
	if elapsed < opts.ReadyTimeout || elapsed > opts.ReadyTimeout+10*time.Second {
		t.Errorf("StartDocker took %v, want a little more than ReadyTimeout (%v)", elapsed, opts.ReadyTimeout)
	}
	h.requireNoContainers()
	if len(h.commands("stop")) != 1 {
		t.Errorf("docker stop was not called once:\n%s", formatCalls(h.fake.Calls()))
	}
	h.requireLastCall("rm", "-f", testContainer)
}

func TestDockerReadyStatus(t *testing.T) {
	t.Parallel()

	t.Run("only 200 is ready", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		opts := h.opts()
		opts.ReadyPath = "/missing" // 401: the fake upstream wants Authorization
		// The timeout may cut an attempt short (with a probability of about
		// t / (100ms + t), t the time of one attempt: around 1% in CI, more
		// with a slow upstream); the error still
		// names the status of the last attempt that ended in time
		// (waitReadyWith, TestWaitReadyKeepsTheCauseWhenTheTimeoutCutsAnAttempt).
		// No length of the timeout avoids the cut. The length leaves room for docker
		// port, which is slower under the race detector, though no longer
		// by a second per call (raceexit).
		opts.ReadyTimeout = 10 * time.Second
		err := h.mustFail(context.Background(), h.spec(), opts)
		_ = requireStartError(t, err, StageReady)
		if !strings.Contains(err.Error(), "status 401") {
			t.Errorf("the error does not name the status: %v", err)
		}
		h.requireNoContainers()
	})

	t.Run("any status is ready when asked", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		opts := h.opts()
		opts.ReadyPath = "/missing"
		opts.ReadyAnyStatus = true
		requireNotDone(t, h.mustStart(h.spec(), opts))
	})
}

func TestDockerPortNotOnLoopback(t *testing.T) {
	t.Parallel()
	for _, fail := range []fakedocker.FailKind{fakedocker.FailPortWildcard, fakedocker.FailPortMultiline} {
		t.Run(string(fail), func(t *testing.T) {
			t.Parallel()
			h := newDockerHarness(t)
			h.fake.SetFail(fail)
			began := time.Now()
			err := h.mustFail(context.Background(), h.spec(), h.opts())
			_ = requireStartError(t, err, StagePort)
			if elapsed := time.Since(began); elapsed > 10*time.Second {
				t.Errorf("StartDocker took %v; an answer of docker port that is not one loopback address should fail at once", elapsed)
			}
			for _, value := range []string{"0.0.0.0", "[::]"} {
				if strings.Contains(err.Error(), value) {
					t.Errorf("the error contains the output of docker port (%q): %v", value, err)
				}
			}
			h.requireNoContainers()
			h.requireLastCall("rm", "-f", testContainer)
		})
	}
}

func TestDockerStopFails(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	// Long, so that only the rm -f while waiting can end docker run before
	// it runs out (then the CLI would be killed instead).
	h.hooks.runExitWait = 8 * time.Second
	h.fake.SetFail(fakedocker.FailStopFails)
	up := h.mustStart(h.spec(), h.opts())
	elapsed, err := stopNow(t, up)
	if err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if elapsed >= h.hooks.runExitWait {
		t.Errorf("Stop took %v: docker run did not end before runExitWait (%v), so the rm -f while waiting did not remove it", elapsed, h.hooks.runExitWait)
	}
	if strings.Contains(h.logs.String(), "sending SIGKILL") {
		t.Error("the docker run CLI was killed: the rm -f while waiting did not remove the container")
	}
	if err := up.Err(); err != nil {
		t.Errorf("Err() = %v, want nil (Stop came before Done)", err)
	}
	if len(h.commands("stop")) != 1 {
		t.Errorf("docker stop was not called once:\n%s", formatCalls(h.fake.Calls()))
	}
	h.requireLastCall("rm", "-f", testContainer)
	h.requireNoContainers()
}

// When the caller of Stop cannot wait, Stop does not ask for a graceful stop,
// but it still confirms with rm -f.
func TestDockerStopForcesWhenContextEnds(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	up := h.mustStart(h.spec(), h.opts())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := up.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !isClosed(up.Done()) {
		t.Fatal("Done is not closed after Stop returned")
	}
	if stops := h.commands("stop"); len(stops) != 0 {
		t.Errorf("docker stop was called although the ctx of Stop had ended: %q", stops)
	}
	h.requireLastCall("rm", "-f", testContainer)
	h.requireNoContainers()
}

func TestDockerStopFromManyGoroutines(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	up := h.mustStart(h.spec(), h.opts())
	var wg sync.WaitGroup
	var failed atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := up.Stop(context.Background()); err != nil {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := failed.Load(); n != 0 {
		t.Fatalf("%d calls of Stop failed", n)
	}
	if got := len(h.commands("stop")); got != 1 {
		t.Errorf("docker stop was called %d times, want 1", got)
	}
	h.requireNoContainers()
}

func requireLeftBehind(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrLeftBehind) {
		t.Fatalf("error = %v, want one that wraps ErrLeftBehind", err)
	}
	if !strings.Contains(err.Error(), testContainer) {
		t.Errorf("the error does not name the container: %v", err)
	}
}

// docker rm -f is the confirmation that the container is gone. When it does
// not exit with 0, the cleanup says that something may be left.
func TestDockerLeftBehind(t *testing.T) {
	t.Parallel()
	fastHooks := func() dockerHooks {
		hooks := defaultDockerHooks
		hooks.rmPause = 50 * time.Millisecond
		hooks.runExitWait = time.Second
		return hooks
	}

	t.Run("Stop", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.fake.SetFail(fakedocker.FailRmFails)
		up := h.mustStart(h.spec(), h.opts())

		first := up.Stop(context.Background())
		requireLeftBehind(t, first)
		if second := up.Stop(context.Background()); !errors.Is(second, ErrLeftBehind) || second.Error() != first.Error() {
			t.Errorf("second Stop = %v, want the result of the first (%v)", second, first)
		}
		if got, want := len(h.commands("rm")), h.hooks.rmAttempts; got < want {
			t.Errorf("docker rm -f was called %d times, want at least %d (the attempts of the confirmation)", got, want)
		}
		// docker stop worked: the container has ended (only rm -f fails),
		// and docker run with it.
		waitDone(t, up)
		h.requireNoContainers()
		if err := up.Err(); err != nil {
			t.Errorf("Err() = %v, want nil (Stop came before Done)", err)
		}
	})

	t.Run("Stop after the upstream exited", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.fake.SetFail(fakedocker.FailRmFails)
		h.fake.SetCrashAfter(200 * time.Millisecond)
		up := h.mustStart(h.spec(), h.opts())
		waitDone(t, up)
		requireLeftBehind(t, up.Stop(context.Background()))
		requireExitError(t, up.Err(), fakedocker.ExitDockerError, "")
	})

	// Neither docker stop nor rm -f does anything, so docker run does not
	// exit: the cleanup kills the CLI, and still cannot confirm. Done tells
	// only that the CLI has ended; the container is a process of its own and
	// is still there, which is what ErrLeftBehind says (the fake shows it).
	t.Run("Stop when docker run does not exit", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.hooks.runExitWait = 300 * time.Millisecond
		h.fake.SetFail(fakedocker.FailStopFails, fakedocker.FailRmFails)
		up := h.mustStart(h.spec(), h.opts())
		cli := up.(*dockerUpstream).pid
		requireLeftBehind(t, up.Stop(context.Background()))
		if !isClosed(up.Done()) {
			t.Error("Done is not closed: the docker run CLI was not killed")
		}
		if containers := h.fake.Containers(); len(containers) != 1 || containers[0].Name != testContainer || containers[0].CLIPID != cli {
			t.Errorf("containers = %+v, want %s, started by the killed CLI (pid %d), still running", containers, testContainer, cli)
		}
		if err := up.Err(); err != nil {
			t.Errorf("Err() = %v, want nil (Stop came before Done)", err)
		}
		h.requireLastCall("rm", "-f", testContainer)
		if !strings.Contains(h.logs.String(), "sending SIGKILL to its process group") {
			t.Error("the log does not say that the CLI was killed")
		}
	})

	// The CLI does not go even after SIGKILL (the signal is swallowed here):
	// the cleanup says so, and still ends with rm -f.
	t.Run("docker run does not exit after SIGKILL", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.hooks.runExitWait = 300 * time.Millisecond
		h.hooks.killWait = 300 * time.Millisecond
		var runPID atomic.Int64
		h.hooks.kill = func(pid int, sig syscall.Signal) error {
			if sig == syscall.SIGKILL && pid == -int(runPID.Load()) {
				return nil
			}
			return syscall.Kill(pid, sig)
		}
		h.fake.SetFail(fakedocker.FailStopFails, fakedocker.FailRmFails)
		up := h.mustStart(h.spec(), h.opts())
		runPID.Store(int64(up.(*dockerUpstream).pid))

		err := up.Stop(context.Background())
		requireLeftBehind(t, err)
		if !strings.Contains(err.Error(), "did not exit after SIGKILL") {
			t.Errorf("the error does not say that docker run did not exit: %v", err)
		}
		// The final rm -f ran too (rm_fails makes it fail): an rm -f while
		// waiting for docker run would not put this into the error.
		if !strings.Contains(err.Error(), "docker rm -f did not confirm") {
			t.Errorf("the error does not report the final docker rm -f: %v", err)
		}
		requireNotDone(t, up)
		h.requireLastCall("rm", "-f", testContainer)
	})

	t.Run("cleanup after a failed start", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.fake.SetFail(fakedocker.FailRmFails, fakedocker.FailExitEarly)
		_, err := startDocker(context.Background(), h.spec(), h.opts(), h.hooks)
		if err == nil {
			t.Fatal("StartDocker succeeded")
		}
		requireLeftBehind(t, err)
		var startErr *StartError
		if !errors.As(err, &startErr) || startErr.Stage != StageExited {
			t.Errorf("error = %v, want one that also is a *StartError of StageExited", err)
		}
	})

	t.Run("daemon down", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.allowLeft = true
		h.hooks = fastHooks()
		h.fake.SetFail(fakedocker.FailDaemonDown)
		_, err := startDocker(context.Background(), h.spec(), h.opts(), h.hooks)
		if err == nil {
			t.Fatal("StartDocker succeeded")
		}
		// Without the daemon, nothing can confirm that no container is left.
		requireLeftBehind(t, err)
		var startErr *StartError
		if !errors.As(err, &startErr) || startErr.Stage != StageExited {
			t.Errorf("error = %v, want one that also is a *StartError of StageExited", err)
		}
		h.requireNoContainers()
	})
}

func TestDockerStartCanceled(t *testing.T) {
	t.Parallel()

	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.fake.SetReadyDelay(time.Minute)
		spec, opts := h.spec(), h.opts()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		type result struct {
			up  Upstream
			err error
		}
		done := make(chan result, 1)
		go func() {
			up, err := startDocker(ctx, spec, opts, h.hooks)
			done <- result{up, err}
		}()
		// Cancel once the container is known to run, so that the test can
		// see it go.
		deadline := time.Now().Add(10 * time.Second)
		for len(h.fake.Containers()) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("the container did not start")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		var res result
		select {
		case res = <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("StartDocker did not return after its ctx was canceled")
		}
		if res.err == nil {
			_ = res.up.Stop(context.Background())
			t.Fatal("StartDocker succeeded")
		}
		if !errors.Is(res.err, context.Canceled) {
			t.Fatalf("error = %v, want one that wraps context.Canceled", res.err)
		}
		if errors.Is(res.err, ErrLeftBehind) {
			t.Fatalf("error wraps ErrLeftBehind: %v", res.err)
		}
		h.requireNoContainers()
		h.requireLastCall("rm", "-f", testContainer)
	})

	t.Run("deadline", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.fake.SetReadyDelay(time.Minute)
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		err := h.mustFail(ctx, h.spec(), h.opts())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want one that wraps context.DeadlineExceeded", err)
		}
		if errors.Is(err, ErrLeftBehind) {
			t.Fatalf("error wraps ErrLeftBehind: %v", err)
		}
		h.requireNoContainers()
	})

	t.Run("before the start", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := h.mustFail(ctx, h.spec(), h.opts())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want one that wraps context.Canceled", err)
		}
		if calls := h.fake.Calls(); len(calls) != 0 {
			t.Errorf("docker commands were run:\n%s", formatCalls(calls))
		}
	})
}

func TestDockerContextEndAfterStartDoesNotStop(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	up, err := h.start(ctx, h.spec(), h.opts())
	if err != nil {
		cancel()
		t.Fatalf("StartDocker: %v", err)
	}
	cancel()
	time.Sleep(500 * time.Millisecond)
	requireNotDone(t, up)
	if got := len(h.fake.Containers()); got != 1 {
		t.Fatalf("%d containers are running, want 1", got)
	}
	if stops := h.commands("stop"); len(stops) != 0 {
		t.Errorf("docker stop was called after the start ctx ended: %q", stops)
	}
}

func TestDockerInvalidSpecAndOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(s *DockerSpec, o *Options)
	}{
		{"empty ready path", func(_ *DockerSpec, o *Options) { o.ReadyPath = "" }},
		{"zero ready timeout", func(_ *DockerSpec, o *Options) { o.ReadyTimeout = 0 }},
		{"negative stop grace", func(_ *DockerSpec, o *Options) { o.StopGrace = -time.Second }},
		{"empty docker path", func(s *DockerSpec, _ *Options) { s.DockerPath = "" }},
		{"relative docker path", func(s *DockerSpec, _ *Options) { s.DockerPath = "bin/docker" }},
		{"bare docker name", func(s *DockerSpec, _ *Options) { s.DockerPath = "docker-cli" }},
		{"empty image", func(s *DockerSpec, _ *Options) { s.Image = "" }},
		{"image that looks like an option", func(s *DockerSpec, _ *Options) { s.Image = "--privileged" }},
		{"empty name", func(s *DockerSpec, _ *Options) { s.Name = "" }},
		{"name that looks like an option", func(s *DockerSpec, _ *Options) { s.Name = "-rm" }},
		{"name of one character", func(s *DockerSpec, _ *Options) { s.Name = "Q" }},
		{"name with a slash", func(s *DockerSpec, _ *Options) { s.Name = "a/b" }},
		{"zero container port", func(s *DockerSpec, _ *Options) { s.ContainerPort = 0 }},
		{"container port out of range", func(s *DockerSpec, _ *Options) { s.ContainerPort = 65536 }},
		{"empty label key", func(s *DockerSpec, _ *Options) { s.Labels = map[string]string{"": "x"} }},
		{"label key with an equals sign", func(s *DockerSpec, _ *Options) { s.Labels = map[string]string{"a=b": "x"} }},
		{"container env without a value", func(s *DockerSpec, _ *Options) { s.ContainerEnv = Env{testToken} }},
		{"container env with an invalid name", func(s *DockerSpec, _ *Options) { s.ContainerEnv = Env{"1A=" + testToken} }},
		{"container env with an empty name", func(s *DockerSpec, _ *Options) { s.ContainerEnv = Env{"=" + testToken} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newDockerHarness(t)
			spec, opts := h.spec(), h.opts()
			tt.change(&spec, &opts)
			err := h.mustFail(context.Background(), spec, opts)
			_ = requireStartError(t, err, StageSpawn)
			for _, value := range []string{spec.DockerPath, spec.Image, spec.Name, opts.ReadyPath, testToken} {
				if value != "" && strings.Contains(err.Error(), value) {
					t.Errorf("the error contains the value %q: %v", value, err)
				}
			}
			if calls := h.fake.Calls(); len(calls) != 0 {
				t.Errorf("docker commands were run:\n%s", formatCalls(calls))
			}
		})
	}
}

func TestDockerSpawnFailure(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	spec := h.spec()
	missing := filepath.Join(t.TempDir(), "docker")
	spec.DockerPath = missing
	err := h.mustFail(context.Background(), spec, h.opts())
	_ = requireStartError(t, err, StageSpawn)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v, want one that wraps fs.ErrNotExist", err)
	}
	if strings.Contains(err.Error(), missing) {
		t.Errorf("the error contains the path: %v", err)
	}
}

func TestCheckDockerImage(t *testing.T) {
	t.Parallel()
	// Only DockerPath, CLIEnv and Image are used.
	specOf := func(h *dockerHarness) DockerSpec {
		return DockerSpec{DockerPath: h.fake.Path(), CLIEnv: h.cliEnv(), Image: testImage}
	}

	t.Run("present", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		if err := CheckDockerImage(context.Background(), specOf(h)); err != nil {
			t.Fatalf("CheckDockerImage: %v", err)
		}
		if calls, want := h.fake.Calls(), []string{"image", "inspect", testImage}; len(calls) != 1 || !slices.Equal(calls[0], want) {
			t.Errorf("docker commands = %q, want one %q", calls, want)
		}
	})

	for _, fail := range []fakedocker.FailKind{fakedocker.FailImageMissing, fakedocker.FailDaemonDown} {
		t.Run(string(fail), func(t *testing.T) {
			t.Parallel()
			h := newDockerHarness(t)
			h.fake.SetFail(fail)
			err := CheckDockerImage(context.Background(), specOf(h))
			_ = requireStartError(t, err, StagePreflight)
			if !strings.Contains(err.Error(), "exited with code 1") {
				t.Errorf("the error does not name the exit code: %v", err)
			}
			if strings.Contains(err.Error(), "No such image") || strings.Contains(err.Error(), "daemon") {
				t.Errorf("the error contains the output of docker: %v", err)
			}
		})
	}

	t.Run("invalid spec", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		for _, change := range []func(s *DockerSpec){
			func(s *DockerSpec) { s.DockerPath = "docker" },
			func(s *DockerSpec) { s.Image = "" },
			func(s *DockerSpec) { s.Image = "-x" },
		} {
			spec := specOf(h)
			change(&spec)
			_ = requireStartError(t, CheckDockerImage(context.Background(), spec), StagePreflight)
		}
		if calls := h.fake.Calls(); len(calls) != 0 {
			t.Errorf("docker commands were run:\n%s", formatCalls(calls))
		}
	})

	t.Run("docker cannot be started", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		spec := specOf(h)
		spec.DockerPath = filepath.Join(t.TempDir(), "docker")
		err := CheckDockerImage(context.Background(), spec)
		_ = requireStartError(t, err, StagePreflight)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("error = %v, want one that wraps fs.ErrNotExist", err)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := CheckDockerImage(ctx, specOf(h))
		_ = requireStartError(t, err, StagePreflight)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want one that wraps context.Canceled", err)
		}
	})
}

// Docker's port forwarding may accept a connection and close it at once
// while nothing in the container listens yet. The fake cannot show that, so
// this test does: readiness is retried after an EOF and after a reset.
func TestWaitReadyRetriesAfterEOFAndReset(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	var accepted atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			switch accepted.Add(1) {
			case 1: // EOF: closed without a byte
				_ = conn.Close()
			case 2: // reset
				if tcp, ok := conn.(*net.TCPConn); ok {
					_ = tcp.SetLinger(0)
				}
				_ = conn.Close()
			default:
				go func() {
					defer func() { _ = conn.Close() }()
					req, err := http.ReadRequest(bufio.NewReader(conn))
					if err != nil {
						return
					}
					_ = req.Body.Close()
					_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
				}()
			}
		}
	}()
	outcome, err := waitReady(context.Background(), "http://"+listener.Addr().String()+"/ready", false, 10*time.Second, make(chan struct{}))
	if outcome != readyOK || err != nil {
		t.Fatalf("waitReady = %v, %v; want readyOK", outcome, err)
	}
	if n := accepted.Load(); n < 3 {
		t.Errorf("%d connections were accepted, want at least 3", n)
	}
}

// hangingSpec is h.spec() with the test binary as the docker command: the
// subcommands in hang never finish (a daemon that does not answer), and
// every other one goes to the fake docker. The hanging commands keep their
// witness lock files in dir.
func (h *dockerHarness) hangingSpec(dir string, hang ...string) DockerSpec {
	h.t.Helper()
	s := h.spec()
	s.DockerPath = fakeupstream.Executable(h.t)
	// This docker is the test binary itself, without the shim that turns off
	// the sleep at exit under the race detector: the environment does it
	// here (raceexit).
	s.CLIEnv = append(s.CLIEnv, testDockerHangEnv+"="+strings.Join(hang, ","), testDockerWitnessEnv+"="+dir, raceexit.Entry)
	return s
}

// A daemon that stops answering after the start: docker stop and docker rm
// never finish. The cleanup still ends within StopGrace + the cleanup
// margin, kills what it started, and says that it could not confirm.
func TestDockerCleanupDeadline(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	h.allowLeft = true
	h.hooks.cleanupMargin = 3 * time.Second
	h.hooks.confirmReserve = time.Second
	h.hooks.rmPause = 50 * time.Millisecond
	dir := t.TempDir()
	opts := h.opts()
	up := h.mustStart(h.hangingSpec(dir, "stop", "rm"), opts)

	began := time.Now()
	err := up.Stop(context.Background())
	elapsed := time.Since(began)
	requireLeftBehind(t, err)
	// Where the time ran out: at the final rm -f. The docker run CLI went
	// right after SIGKILL, even though docker stop had used up the time of
	// the steps before.
	if !strings.Contains(err.Error(), "docker rm -f did not confirm") {
		t.Errorf("the error does not say that the final docker rm -f did not confirm: %v", err)
	}
	if strings.Contains(err.Error(), "did not exit after SIGKILL") {
		t.Errorf("the error says that docker run survived SIGKILL, which it did not: %v", err)
	}
	if limit := opts.StopGrace + h.hooks.cleanupMargin; elapsed > limit+2*time.Second {
		t.Errorf("Stop took %v, want about StopGrace + the cleanup margin (%v)", elapsed, limit)
	}
	requireGone(t, "the hanging docker stop", witnessPath(dir, "docker-stop"))
	requireGone(t, "the hanging docker rm", witnessPath(dir, "docker-rm"))
	if !isClosed(up.Done()) {
		t.Error("Done is not closed: the docker run CLI was not killed")
	}
	// Done says only that the CLI ended. The container is a process of its
	// own; neither docker stop nor rm finished, so it is still there, as
	// ErrLeftBehind says.
	if containers := h.fake.Containers(); len(containers) != 1 || containers[0].Name != testContainer {
		t.Errorf("containers = %+v, want %s still running", containers, testContainer)
	}
}

// A docker command that does not finish within its limit gets SIGKILL (to
// its process group), and run returns.
func TestDockerCommandOverItsLimitIsKilled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logs := &recorder{}
	cli := dockerCLI{
		path: fakeupstream.Executable(t),
		env:  Env{testDockerHangEnv + "=port", testDockerWitnessEnv + "=" + dir},
		kill: syscall.Kill,
		log:  slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	const limit = 500 * time.Millisecond
	results := make(chan cliResult, 1)
	began := time.Now()
	go func() { results <- cli.run(context.Background(), limit, 16, "port", testContainer, "8082/tcp") }()
	var res cliResult
	select {
	case res = <-results:
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return: the command over its limit was not killed")
	}
	if elapsed := time.Since(began); elapsed < limit {
		t.Errorf("run returned after %v, before its limit (%v)", elapsed, limit)
	}
	if !errors.Is(res.err, context.DeadlineExceeded) {
		t.Errorf("result error = %v, want context.DeadlineExceeded", res.err)
	}
	if got, want := res.failure("docker port").Error(), "docker port did not finish in time"; got != want {
		t.Errorf("failure = %q, want %q", got, want)
	}
	requireGone(t, "the hanging docker port", witnessPath(dir, "docker-port"))
}

// The image and the arguments come from the configuration: they never reach
// the log or an error (the output of docker run is another matter: it goes to
// Options.Output, which the hub redacts).
func TestDockerLogsHaveNoImageOrArgs(t *testing.T) {
	t.Parallel()
	const (
		imageValue = "github_pat_dummyIMG"
		argValue   = "github_pat_dummyARG"
	)
	image := "example.invalid/" + imageValue + ":test"

	t.Run("started", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		spec := h.spec()
		spec.Image = image
		up := h.mustStart(spec, h.opts())
		if _, err := stopNow(t, up); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if strings.Contains(h.logs.String(), imageValue) {
			t.Error("the log contains the image")
		}
	})

	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		spec := h.spec()
		spec.Image = image
		spec.Args = []string{"http", "--" + argValue} // the upstream rejects it
		err := h.mustFail(context.Background(), spec, h.opts())
		_ = requireStartError(t, err, StageExited)
		for _, value := range []string{imageValue, argValue} {
			if strings.Contains(err.Error(), value) {
				t.Errorf("the error contains %q", value)
			}
			if strings.Contains(h.logs.String(), value) {
				t.Errorf("the log contains %q", value)
			}
		}
	})
}
