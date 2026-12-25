package fakedocker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// The tests follow the table in docs/dev/design/m1-hub/ §5.3, one group per row.
//
// They never run `docker` by name, except in TestResolvesThroughPATH after
// the PATH was checked: everything else starts the shim by its absolute path
// (Fake.Path). A developer's Mac has the real docker, and the tests must not
// reach it.

func TestMain(m *testing.M) {
	fakedocker.RunIfChild()
	os.Exit(m.Run())
}

// Dummy values look like GitHub tokens but are far too short to be real ones
// (docs/dev/test-doubles/ §3).
const (
	dummyToken    = "github_pat_dummyA1"
	dummyAuth     = "Bearer " + dummyToken
	image         = "ghcr.io/example/fake-mcp-server:test"
	containerPort = 8082
	portArg       = "8082/tcp"
	toolsCallMsg  = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo_headers","arguments":{}}}`
	wellKnown     = "/.well-known/oauth-protected-resource"
	authEnvName   = fakeupstream.EnvExpectedAuthorization
	mockPrefix    = "docker mock: "
	waitLimit     = 30 * time.Second
	pollEvery     = 10 * time.Millisecond
)

// baseEnv is deliberately narrow. On a Mac it has no directory that holds a
// real `docker` (Docker Desktop and Homebrew install it in /usr/local/bin or
// /opt/homebrew/bin). On Linux /usr/bin can hold one, for example on a CI
// runner; the tests do not depend on its absence, because the directory of
// the fake always comes first and nothing else is run by name.
var baseEnv = []string{"PATH=/usr/bin:/bin"}

// containerID is the shape of the id of a container: 64 hexadecimal digits.
var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

type result struct {
	stdout, stderr string
	code           int
}

// docker runs the fake by absolute path until it exits.
func docker(t *testing.T, f *fakedocker.Fake, env []string, args ...string) result {
	t.Helper()
	// A command line that should be rejected but is accepted would serve
	// until it is killed; do not wait for that.
	ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.Path(), args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("docker %q did not exit and was killed; stderr: %s", args, stderr.String())
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("docker %q: %v", args, err)
	}
	// A command that is expected to fail exits with its own status even
	// when the race detector found something (raceexit).
	raceexit.RequireNoReport(t, "stderr of a docker command", stderr.String())
	return result{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

func wantMisuse(t *testing.T, got result) {
	t.Helper()
	if got.code != fakedocker.ExitMockMisuse {
		t.Errorf("exit code = %d, want %d; stderr: %s", got.code, fakedocker.ExitMockMisuse, got.stderr)
	}
	if got.stdout != "" {
		t.Errorf("stdout = %q, want empty", got.stdout)
	}
	if !strings.HasPrefix(got.stderr, mockPrefix) {
		t.Errorf("stderr = %q, want prefix %q", got.stderr, mockPrefix)
	}
}

// wantDockerError checks a failure that is docker's (or the container's), not
// a misuse of the mock.
func wantDockerError(t *testing.T, got result, code int) {
	t.Helper()
	if got.code != code {
		t.Errorf("exit code = %d, want %d; stderr: %s", got.code, code, got.stderr)
	}
	if got.stderr == "" {
		t.Error("stderr is empty, want a message")
	}
	if strings.Contains(got.stderr, mockPrefix) {
		t.Errorf("stderr = %q, must not look like a misuse of the mock", got.stderr)
	}
}

// syncBuffer collects output that a test reads while the process still runs.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// container is a `docker run` process started by a test.
type container struct {
	cmd    *exec.Cmd
	stdout bytes.Buffer // read it only after wait
	stderr syncBuffer
	done   chan struct{}
}

// start runs `docker run` in the background and kills it when the test ends.
func start(t *testing.T, f *fakedocker.Fake, env []string, args ...string) *container {
	t.Helper()
	c := startUnmanaged(t, f, env, args...)
	t.Cleanup(func() {
		_ = c.cmd.Process.Kill()
		<-c.done
		// A race in docker run does not fail the test on its own (raceexit).
		raceexit.RequireNoReport(t, "stderr of docker run", c.stderr.String())
	})
	return c
}

// startUnmanaged is start without the kill at the end of the test.
func startUnmanaged(t *testing.T, f *fakedocker.Fake, env []string, args ...string) *container {
	t.Helper()
	c := &container{cmd: exec.Command(f.Path(), args...), done: make(chan struct{})}
	c.cmd.Env = env
	c.cmd.Stdout, c.cmd.Stderr = &c.stdout, &c.stderr
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = c.cmd.Wait()
		close(c.done)
	}()
	return c
}

// wait returns the exit code of the process (-1 if a signal ended it).
func (c *container) wait(t *testing.T) int {
	t.Helper()
	select {
	case <-c.done:
		return c.cmd.ProcessState.ExitCode()
	case <-time.After(waitLimit):
		t.Fatal("the `docker run` process did not exit")
		return 0
	}
}

// wantKilled checks that SIGKILL ended the process.
func (c *container) wantKilled(t *testing.T) {
	t.Helper()
	c.wait(t)
	status, ok := c.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Errorf("process state = %v, want killed by SIGKILL", c.cmd.ProcessState)
	}
}

// runArgs builds the command line of §5: the one shape the hub uses.
func runArgs(name string, envNames []string, upstreamArgs ...string) []string {
	args := []string{"run", "--rm", "--pull=never", "--name", name, "--label", "mcp-repo-relay.server=test", "-p", "127.0.0.1::" + strconv.Itoa(containerPort)}
	for _, envName := range envNames {
		args = append(args, "-e", envName)
	}
	args = append(args, image)
	if len(upstreamArgs) == 0 {
		upstreamArgs = []string{"http"}
	}
	return append(args, upstreamArgs...)
}

// waitContainer waits until the container shows up in the state directory. It
// does not call the fake, so it leaves no trace in the call log.
func waitContainer(t *testing.T, f *fakedocker.Fake, name string) fakedocker.Container {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for {
		for _, c := range f.Containers() {
			if c.Name == name {
				return c
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("container %s did not appear", name)
		}
		time.Sleep(pollEvery)
	}
}

func wantNoContainers(t *testing.T, f *fakedocker.Fake) {
	t.Helper()
	if got := f.Containers(); len(got) != 0 {
		t.Errorf("containers = %+v, want none", got)
	}
}

func baseURL(c fakedocker.Container) string {
	return "http://127.0.0.1:" + strconv.Itoa(c.HostPort)
}

// get sends the readiness request the hub uses.
func get(url string, timeout time.Duration) (int, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url + wellKnown)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func waitReady(t *testing.T, c fakedocker.Container) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for {
		status, err := get(baseURL(c), 2*time.Second)
		if err == nil && status == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("container %s is not ready: status %d, %v", c.Name, status, err)
		}
		time.Sleep(pollEvery)
	}
}

// callEcho calls the echo tool of the fake upstream in the container.
func callEcho(t *testing.T, c fakedocker.Container, authorization string) fakeupstream.EchoResult {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL(c)+"/mcp", strings.NewReader(toolsCallMsg))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", authorization)
	req.Header.Set("X-MCP-Tools", "issue_read")
	resp, err := (&http.Client{Timeout: waitLimit}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tools/call: status = %d, body: %s", resp.StatusCode, body)
	}
	for _, line := range strings.Split(string(body), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var msg struct {
			Result struct {
				StructuredContent fakeupstream.EchoResult `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			t.Fatal(err)
		}
		return msg.Result.StructuredContent
	}
	t.Fatalf("tools/call: no message in the body: %s", body)
	return fakeupstream.EchoResult{}
}

// pathOf returns the value of PATH in env.
func pathOf(env []string) string {
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			return value
		}
	}
	return ""
}

func wantNoToken(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(text, dummyToken) {
		t.Errorf("%s contains the token:\n%s", what, text)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ---- docker run ----

// `docker run` with the command line of §5 is the container: it serves the
// fake upstream on a loopback port, records itself, and stops with status 0
// on SIGTERM.
func TestRunServesTheFakeUpstream(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(append(slices.Clone(baseEnv), authEnvName+"="+dummyAuth))
	c := start(t, f, env, runArgs("c1", []string{authEnvName})...)

	info := waitContainer(t, f, "c1")
	// The container is a process of its own, apart from the CLI (`docker
	// run`), with an id of 64 hexadecimal digits.
	want := fakedocker.Container{Name: "c1", ID: info.ID, PID: info.PID, CLIPID: c.cmd.Process.Pid, HostPort: info.HostPort, ContainerPort: containerPort, Image: image}
	if info != want || info.HostPort <= 0 || info.PID <= 1 || info.PID == info.CLIPID || !containerID.MatchString(info.ID) {
		t.Errorf("container = %+v, want %+v with a host port, a pid of its own and an id", info, want)
	}

	waitReady(t, info)
	echo := callEcho(t, info, dummyAuth)
	if !echo.Authorization.MatchesExpected {
		t.Error("matches_expected = false, want true: the expectation was passed with -e")
	}
	if wantHost := "127.0.0.1:" + strconv.Itoa(info.HostPort); echo.Host != wantHost {
		t.Errorf("host = %q, want %q", echo.Host, wantHost)
	}
	if values := echo.Headers["X-Mcp-Tools"]; len(values) != 1 || values[0] != "issue_read" {
		t.Errorf("X-Mcp-Tools = %q, want [issue_read]", values)
	}

	// SIGTERM to the `docker run` process (the CLI forwards it to the
	// container): a graceful stop with status 0, and --rm removes the state.
	if err := c.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code after SIGTERM = %d, want 0; stderr: %s", code, c.stderr.String())
	}
	wantNoContainers(t, f)
	if c.stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", c.stdout.String())
	}
	if !strings.Contains(c.stderr.String(), "POST /mcp") {
		t.Errorf("stderr does not show the request (the output of the container):\n%s", c.stderr.String())
	}
	wantNoToken(t, "stderr", c.stderr.String())
	wantNoToken(t, "the call log", readFile(t, f.CallLogPath()))
}

// Only the hub's command line is accepted. Everything else is a mistake of
// the caller and is reported as a misuse of the mock (64), not as a docker
// failure.
func TestRunRejectsOtherCommandLines(t *testing.T) {
	t.Parallel()
	valid := []string{"run", "--rm", "--pull=never", "--name", "c1", "--label", "a=b", "-p", "127.0.0.1::8082", "-e", "NAME", image, "http"}
	replace := func(old string, replacement ...string) []string {
		args := slices.Clone(valid)
		i := slices.Index(args, old)
		return slices.Replace(args, i, i+1, replacement...)
	}
	// drop removes old and the n-1 arguments after it.
	drop := func(old string, n int) []string {
		args := slices.Clone(valid)
		i := slices.Index(args, old)
		return slices.Delete(args, i, i+n)
	}
	insert := func(extra ...string) []string {
		return slices.Insert(slices.Clone(valid), 1, extra...)
	}

	tests := []struct {
		name string
		args []string
	}{
		{"-e NAME=value", replace("NAME", authEnvName+"="+dummyAuth)},
		{"-eNAME=value", replace("-e", "-e"+authEnvName+"="+dummyAuth)},
		{"--env NAME", replace("-e", "--env")},
		{"--env=NAME=value", insert("--env=" + authEnvName + "=" + dummyAuth)},
		{"-e without a name", replace("NAME", "9NAME")},
		{"-d", insert("-d")},
		{"--detach", insert("--detach")},
		{"-i", insert("-i")},
		{"-t", insert("-t")},
		{"-it", insert("-it")},
		{"-p without an address", replace("127.0.0.1::8082", "8082")},
		{"-p on all interfaces", replace("127.0.0.1::8082", "0.0.0.0::8082")},
		{"-p with an empty address", replace("127.0.0.1::8082", "::8082")},
		{"-p with a host name", replace("127.0.0.1::8082", "localhost::8082")},
		{"-p with a fixed host port", replace("127.0.0.1::8082", "127.0.0.1:18082:8082")},
		{"-p with a protocol", replace("127.0.0.1::8082", "127.0.0.1::8082/tcp")},
		{"-p with port 0", replace("127.0.0.1::8082", "127.0.0.1::0")},
		{"-p with a port that is too large", replace("127.0.0.1::8082", "127.0.0.1::65536")},
		{"-p twice", insert("-p", "127.0.0.1::8083")},
		{"no -p", drop("-p", 2)},
		{"no --rm", drop("--rm", 1)},
		{"no --pull=never", drop("--pull=never", 1)},
		{"--pull=always", replace("--pull=never", "--pull=always")},
		{"--pull never", replace("--pull=never", "--pull", "never")},
		{"no --name", drop("--name", 2)},
		{"--name=c1", replace("--name", "--name=c1")},
		{"--name twice", insert("--name", "c2")},
		{"invalid name", replace("c1", "../c1")},
		{"--label without a key", replace("a=b", "=b")},
		{"--label without =", replace("a=b", "a")},
		{"--network", insert("--network", "host")},
		{"-v", insert("-v", "/a:/b")},
		{"--privileged", insert("--privileged")},
		{"--publish", replace("-p", "--publish")},
		{"no image", drop(image, 2)},
		{"flag without its value", []string{"run", "--rm", "--pull=never", "--name"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			got := docker(t, f, f.Env(append(slices.Clone(baseEnv), authEnvName+"="+dummyAuth)), tt.args...)
			wantMisuse(t, got)
			wantNoContainers(t, f)
			// The call is on record, but a value given with -e is not.
			if calls := f.Calls(); len(calls) != 1 || calls[0][0] != "run" {
				t.Errorf("Calls() = %q, want the one run call", calls)
			}
			if runs := f.RunCalls(); len(runs) != 1 || runs[0].Env != nil {
				t.Errorf("RunCalls() = %+v, want one call without Env", runs)
			}
			wantNoToken(t, "stderr", got.stderr)
			wantNoToken(t, "the call log", readFile(t, f.CallLogPath()))
		})
	}

	// The valid command line itself is accepted (the table is built from it).
	f := fakedocker.New(t)
	c := start(t, f, f.Env(baseEnv), valid...)
	waitContainer(t, f, "c1")
	if got := docker(t, f, f.Env(baseEnv), "stop", "c1"); got.code != 0 {
		t.Errorf("stop: %+v", got)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code = %d, want 0; stderr: %s", code, c.stderr.String())
	}
}

// A mistaken -e NAME=value is recorded without the value.
func TestCallLogRedactsEnvValues(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	args := []string{"run", "--rm", "-e", authEnvName + "=" + dummyAuth, "--env=A=" + dummyToken, "-eB=" + dummyToken, image}
	wantMisuse(t, docker(t, f, f.Env(baseEnv), args...))
	want := [][]string{{"run", "--rm", "-e", authEnvName + "=[REDACTED]", "--env=A=[REDACTED]", "-eB=[REDACTED]", image}}
	if got := f.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("Calls() = %q, want %q", got, want)
	}
}

// ---- the environment of the container ----

// Only variables named with -e are the environment of the container. The
// expected Authorization reaches the fake upstream through -e, the way
// [inject.env] passes it.
func TestContainerEnvironmentComesFromDashE(t *testing.T) {
	t.Parallel()
	withValue := append(slices.Clone(baseEnv), authEnvName+"="+dummyAuth)

	tests := []struct {
		name        string
		base        []string
		envNames    []string
		wantMatches bool
		wantEnv     map[string]bool
	}{
		{"named and set", withValue, []string{authEnvName, "OTHER"}, true, map[string]bool{authEnvName: true, "OTHER": false}},
		// In the environment of the docker command, but not passed on.
		{"set but not named", withValue, nil, false, map[string]bool{}},
		// Docker passes nothing for a name that is not in its environment.
		{"named but not set", baseEnv, []string{authEnvName}, false, map[string]bool{authEnvName: false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			start(t, f, f.Env(tt.base), runArgs("c1", tt.envNames)...)
			info := waitContainer(t, f, "c1")
			waitReady(t, info)
			if got := callEcho(t, info, dummyAuth).Authorization.MatchesExpected; got != tt.wantMatches {
				t.Errorf("matches_expected = %v, want %v", got, tt.wantMatches)
			}
			runs := f.RunCalls()
			if len(runs) != 1 || !reflect.DeepEqual(runs[0].Env, tt.wantEnv) {
				t.Errorf("RunCalls() = %+v, want one call with Env %v", runs, tt.wantEnv)
			}
			if !reflect.DeepEqual(runs[0].Args, runArgs("c1", tt.envNames)) {
				t.Errorf("RunCalls()[0].Args = %q, want %q", runs[0].Args, runArgs("c1", tt.envNames))
			}
			wantNoToken(t, "the call log", readFile(t, f.CallLogPath()))
		})
	}
}

// ---- the arguments after the image ----

// They are read like the command line of the fake upstream. What the upstream
// would not accept makes the container fail with status 2: that is the
// upstream's failure, not a misuse of the mock.
func TestImageArguments(t *testing.T) {
	t.Parallel()
	accepted := [][]string{
		{"http"},
		{"http", "--port", "8082"},
		{"http", "--listen-host", "127.0.0.1"},
		{"http", "--listen-host", "127.0.0.1", "--port", "8082"},
	}
	for _, args := range accepted {
		t.Run("accepted "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			start(t, f, f.Env(baseEnv), runArgs("c1", nil, args...)...)
			waitReady(t, waitContainer(t, f, "c1"))
		})
	}

	rejected := [][]string{
		{"stdio"},
		{"http", "--port", "9000"}, // not the container port of -p
		{"http", "--port", "0"},
		{"http", "--read-only"}, // filtering belongs in the injected headers
		{"http", "extra"},
		{"http", "--listen-host", "0.0.0.0"},
		{"http", "--listen-host", "localhost"},
	}
	for _, args := range rejected {
		t.Run("rejected "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			got := docker(t, f, f.Env(baseEnv), runArgs("c1", nil, args...)...)
			wantDockerError(t, got, fakedocker.ExitUpstreamUsage)
			wantNoContainers(t, f)
		})
	}

	t.Run("rejected: no arguments", func(t *testing.T) {
		t.Parallel()
		f := fakedocker.New(t)
		args := runArgs("c1", nil)
		got := docker(t, f, f.Env(baseEnv), args[:len(args)-1]...)
		wantDockerError(t, got, fakedocker.ExitUpstreamUsage)
	})

	// Another container port: the port the upstream listens on has to be the
	// same. Without --port that is 8082, like the real server, so a container
	// port of 9000 needs --port 9000.
	port9000 := []string{"run", "--pull=never", "--rm", "-p", "127.0.0.1::9000", "--name", "c1", image}
	t.Run("container port 9000: http --port 9000", func(t *testing.T) {
		t.Parallel()
		f := fakedocker.New(t)
		env := f.Env(baseEnv)
		start(t, f, env, append(slices.Clone(port9000), "http", "--port", "9000")...)
		info := waitContainer(t, f, "c1")
		if info.ContainerPort != 9000 {
			t.Errorf("container port = %d, want 9000", info.ContainerPort)
		}
		got := docker(t, f, env, "port", "c1", "9000/tcp")
		if want := (result{stdout: fmt.Sprintf("127.0.0.1:%d\n", info.HostPort)}); got != want {
			t.Errorf("port: got %+v, want %+v", got, want)
		}
		wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
	})
	for _, args := range [][]string{{"http"}, {"http", "--port", "8082"}} {
		t.Run("container port 9000: rejected "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			got := docker(t, f, f.Env(baseEnv), append(slices.Clone(port9000), args...)...)
			wantDockerError(t, got, fakedocker.ExitUpstreamUsage)
			wantNoContainers(t, f)
		})
	}
}

// SIGINT stops the container like SIGTERM does.
func TestRunStopsOnSIGINT(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	c := start(t, f, f.Env(baseEnv), runArgs("c1", nil)...)
	waitReady(t, waitContainer(t, f, "c1"))
	if err := c.cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code after SIGINT = %d, want 0; stderr: %s", code, c.stderr.String())
	}
	wantNoContainers(t, f)
}

// ---- docker port ----

func TestPort(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)

	// Before the container exists: status 1, so the hub keeps asking.
	wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)

	c := start(t, f, env, runArgs("c1", nil)...)
	info := waitContainer(t, f, "c1")
	got := docker(t, f, env, "port", "c1", portArg)
	if want := (result{stdout: fmt.Sprintf("127.0.0.1:%d\n", info.HostPort)}); got != want {
		t.Errorf("port: got %+v, want %+v", got, want)
	}

	// A port that is not published, and another container.
	wantDockerError(t, docker(t, f, env, "port", "c1", "9999/tcp"), fakedocker.ExitDockerError)
	wantDockerError(t, docker(t, f, env, "port", "c2", portArg), fakedocker.ExitDockerError)

	// The failures that the hub must not accept as an address.
	f.SetFail(fakedocker.FailPortWildcard)
	got = docker(t, f, f.Env(baseEnv), "port", "c1", portArg)
	if want := (result{stdout: fmt.Sprintf("0.0.0.0:%d\n", info.HostPort)}); got != want {
		t.Errorf("port_wildcard: got %+v, want %+v", got, want)
	}
	f.SetFail(fakedocker.FailPortMultiline)
	got = docker(t, f, f.Env(baseEnv), "port", "c1", portArg)
	if want := (result{stdout: fmt.Sprintf("0.0.0.0:%d\n[::]:%d\n", info.HostPort, info.HostPort)}); got != want {
		t.Errorf("port_multiline: got %+v, want %+v", got, want)
	}

	// After the container is gone.
	if got := docker(t, f, env, "stop", "c1"); got.code != 0 {
		t.Fatalf("stop: %+v", got)
	}
	c.wait(t)
	wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
}

// ---- docker stop ----

func TestStop(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"stop", "-t", "5", "c1"}, {"stop", "c1"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			env := f.Env(baseEnv)
			c := start(t, f, env, runArgs("c1", nil)...)
			waitContainer(t, f, "c1")

			began := time.Now()
			got := docker(t, f, env, args...)
			if want := (result{stdout: "c1\n"}); got != want {
				t.Errorf("stop: got %+v, want %+v", got, want)
			}
			// It returns only after the process is gone, and well before the
			// timeout: the container handles SIGTERM.
			select {
			case <-c.done:
			case <-time.After(waitLimit):
				t.Fatal("the container was still running when stop returned")
			}
			if elapsed := time.Since(began); elapsed > 4*time.Second {
				t.Errorf("stop took %v, want a graceful stop", elapsed)
			}
			if code := c.wait(t); code != 0 {
				t.Errorf("exit code of `docker run` = %d, want 0", code)
			}
			wantNoContainers(t, f)
		})
	}
}

func TestStopOfMissingContainer(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	wantDockerError(t, docker(t, f, f.Env(baseEnv), "stop", "-t", "1", "c1"), fakedocker.ExitDockerError)
}

// A container that does not react to SIGTERM is killed after -t seconds. The
// container ignores SIGTERM (ignore_term); it is never frozen, so it keeps
// its lifetime limit even if the test dies.
func TestStopKillsAfterTheTimeout(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailIgnoreTerm)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	waitReady(t, waitContainer(t, f, "c1"))

	began := time.Now()
	got := docker(t, f, env, "stop", "-t", "1", "c1")
	if want := (result{stdout: "c1\n"}); got != want {
		t.Errorf("stop: got %+v, want %+v", got, want)
	}
	// -t is the limit: not sooner, and not the 10s that apply without -t.
	if elapsed := time.Since(began); elapsed < time.Second || elapsed > 5*time.Second {
		t.Errorf("stop took %v, want the 1s of -t", elapsed)
	}
	c.wantKilled(t)
	wantNoContainers(t, f)
	wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
}

// `docker stop` returns only when the process is gone. The test keeps the
// graceful shutdown of the container busy with a request whose body is not
// complete yet, so the process cannot exit before the test lets it.
func TestStopWaitsForTheProcess(t *testing.T) {
	t.Parallel()
	const hold = 700 * time.Millisecond
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	info := waitContainer(t, f, "c1")
	waitReady(t, info)

	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(info.HostPort))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	half := len(toolsCallMsg) / 2
	if _, err := fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nAuthorization: %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\n\r\n%s",
		info.HostPort, dummyAuth, len(toolsCallMsg), toolsCallMsg[:half]); err != nil {
		t.Fatal(err)
	}
	// The container logs a request when its handler starts.
	deadline := time.Now().Add(waitLimit)
	for !strings.Contains(c.stderr.String(), "POST /mcp") {
		if time.Now().After(deadline) {
			t.Fatalf("the request did not reach the container; stderr: %s", c.stderr.String())
		}
		time.Sleep(pollEvery)
	}

	began := time.Now()
	released := make(chan error, 1)
	go func() {
		time.Sleep(hold)
		_, err := io.WriteString(conn, toolsCallMsg[half:])
		released <- err
	}()
	got := docker(t, f, env, "stop", "-t", "20", "c1")
	elapsed := time.Since(began)
	if want := (result{stdout: "c1\n"}); got != want {
		t.Errorf("stop: got %+v, want %+v", got, want)
	}
	if err := <-released; err != nil {
		t.Errorf("sending the rest of the request: %v", err)
	}
	if elapsed < hold {
		t.Errorf("stop returned after %v, while the container was still busy for %v", elapsed, hold)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code of `docker run` = %d, want 0 (a graceful stop); stderr: %s", code, c.stderr.String())
	}
	wantNoContainers(t, f)
}

// stop_fails: `docker stop` does nothing and exits 1; `docker rm -f` is what
// then removes the container.
func TestStopFails(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailStopFails)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	waitContainer(t, f, "c1")

	wantDockerError(t, docker(t, f, env, "stop", "-t", "1", "c1"), fakedocker.ExitDockerError)
	if got := f.Containers(); len(got) != 1 {
		t.Fatalf("containers after the failed stop = %+v, want c1 still running", got)
	}
	if got := docker(t, f, env, "rm", "-f", "c1"); got.code != 0 {
		t.Errorf("rm -f: %+v", got)
	}
	c.wantKilled(t)
	wantNoContainers(t, f)
}

// ---- docker rm -f ----

func TestRm(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)

	// No container: status 0 and no output. The hub uses status 0 as the
	// confirmation that nothing is left.
	if got := docker(t, f, env, "rm", "-f", "c1"); got != (result{}) {
		t.Errorf("rm -f of a missing container: got %+v, want status 0 and no output", got)
	}

	c := start(t, f, env, runArgs("c1", nil)...)
	waitContainer(t, f, "c1")
	got := docker(t, f, env, "rm", "-f", "c1")
	if want := (result{stdout: "c1\n"}); got != want {
		t.Errorf("rm -f: got %+v, want %+v", got, want)
	}
	// The process is gone when rm returns, not some time later.
	select {
	case <-c.done:
	case <-time.After(waitLimit):
		t.Fatal("the container was still running when rm -f returned")
	}
	c.wantKilled(t)
	wantNoContainers(t, f)

	// Again, and right after a stop: still status 0 and no output.
	if got := docker(t, f, env, "rm", "-f", "c1"); got != (result{}) {
		t.Errorf("second rm -f: got %+v, want status 0 and no output", got)
	}
	c2 := start(t, f, env, runArgs("c2", nil)...)
	waitContainer(t, f, "c2")
	if got := docker(t, f, env, "stop", "c2"); got.code != 0 {
		t.Fatalf("stop: %+v", got)
	}
	if got := docker(t, f, env, "rm", "-f", "c2"); got != (result{}) {
		t.Errorf("rm -f after stop: got %+v, want status 0 and no output", got)
	}
	if code := c2.wait(t); code != 0 {
		t.Errorf("exit code of `docker run` = %d, want 0", code)
	}
}

// rm_fails: the container starts normally and only the cleanup fails. A hub
// that ignores the exit status of `docker rm -f` would report success here.
func TestRmFails(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailRmFails)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	info := waitContainer(t, f, "c1")
	waitReady(t, info)

	wantDockerError(t, docker(t, f, env, "rm", "-f", "c1"), fakedocker.ExitDockerError)
	// Nothing was done: the container still serves.
	if status, err := get(baseURL(info), 2*time.Second); err != nil || status != http.StatusOK {
		t.Errorf("after the failed rm -f: status %d, %v; want the container still serving", status, err)
	}
	// Also for a name without a container.
	wantDockerError(t, docker(t, f, env, "rm", "-f", "c2"), fakedocker.ExitDockerError)

	// `docker stop` still works, and the container is then gone.
	if got := docker(t, f, env, "stop", "-t", "5", "c1"); got.code != 0 {
		t.Errorf("stop: %+v", got)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code of `docker run` = %d, want 0", code)
	}
	wantNoContainers(t, f)
}

// ---- docker image inspect ----

func TestImageInspect(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	got := docker(t, f, f.Env(baseEnv), "image", "inspect", image)
	if got.code != 0 || got.stderr != "" || !json.Valid([]byte(got.stdout)) {
		t.Errorf("image inspect: got %+v, want status 0 and JSON on stdout", got)
	}

	f.SetFail(fakedocker.FailImageMissing)
	wantDockerError(t, docker(t, f, f.Env(baseEnv), "image", "inspect", image), fakedocker.ExitDockerError)
}

// ---- FAKE_DOCKER_FAIL ----

// image_missing: `docker run --pull=never` fails with 125, docker's own
// status.
func TestImageMissing(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailImageMissing)
	wantDockerError(t, docker(t, f, f.Env(baseEnv), runArgs("c1", nil)...), fakedocker.ExitRunFailed)
	wantNoContainers(t, f)
}

// daemon_down: every command exits 1, `docker run` included, and does
// nothing.
func TestDaemonDown(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	up := f.Env(baseEnv)
	c := start(t, f, up, runArgs("c1", nil)...)
	waitContainer(t, f, "c1")

	f.SetFail(fakedocker.FailDaemonDown)
	down := f.Env(baseEnv)
	for _, args := range [][]string{
		runArgs("c2", nil),
		{"port", "c1", portArg},
		{"stop", "-t", "1", "c1"},
		{"rm", "-f", "c1"},
		{"rm", "-f", "c2"},
		{"image", "inspect", image},
	} {
		got := docker(t, f, down, args...)
		wantDockerError(t, got, fakedocker.ExitDockerError)
		if got.stdout != "" {
			t.Errorf("%q: stdout = %q, want empty", args, got.stdout)
		}
	}
	if got := f.Containers(); len(got) != 1 || got[0].Name != "c1" {
		t.Errorf("containers = %+v, want c1 untouched", got)
	}

	if got := docker(t, f, up, "stop", "c1"); got.code != 0 {
		t.Errorf("stop: %+v", got)
	}
	c.wait(t)
}

// exit_early: the container is gone with status 1 before it is ready. With
// rm_fails on top, the cleanup after the failed start fails as well.
func TestExitEarly(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailRmFails, fakedocker.FailExitEarly)
	env := f.Env(baseEnv)
	if !slices.Contains(env, fakedocker.EnvFail+"=rm_fails,exit_early") {
		t.Fatalf("Env() = %q, want %s=rm_fails,exit_early", env, fakedocker.EnvFail)
	}

	wantDockerError(t, docker(t, f, env, runArgs("c1", nil)...), fakedocker.ExitDockerError)
	wantNoContainers(t, f)
	wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
	wantDockerError(t, docker(t, f, env, "rm", "-f", "c1"), fakedocker.ExitDockerError)
}

// exit_early with a ready delay: the container exists and `docker port`
// succeeds, and then `docker run` ends with status 1 without ever accepting a
// connection. This is how a test gets "the port is known, but the container
// is gone before it is ready".
func TestExitEarlyAfterReadyDelay(t *testing.T) {
	t.Parallel()
	const delay = 3 * time.Second
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailExitEarly)
	f.SetReadyDelay(delay)
	env := f.Env(baseEnv)

	began := time.Now()
	c := start(t, f, env, runArgs("c1", nil)...)
	var info fakedocker.Container
	for found := false; !found; {
		for _, running := range f.Containers() {
			if running.Name == "c1" {
				info, found = running, true
			}
		}
		select {
		case <-c.done:
			if !found {
				t.Fatalf("`docker run` ended before the container existed; stderr: %s", c.stderr.String())
			}
		case <-time.After(pollEvery):
		}
	}
	got := docker(t, f, env, "port", "c1", portArg)
	status, err := get(baseURL(info), 300*time.Millisecond)
	if early := time.Since(began); early >= delay {
		t.Skipf("the machine is too slow for this test: %v had passed before the first request", early)
	}
	if want := (result{stdout: fmt.Sprintf("127.0.0.1:%d\n", info.HostPort)}); got != want {
		t.Errorf("port during the delay: got %+v, want %+v", got, want)
	}
	var netErr net.Error
	if err == nil || !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Errorf("request during the delay: status %d, error %v; want a timeout", status, err)
	}

	if code := c.wait(t); code != fakedocker.ExitDockerError {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, fakedocker.ExitDockerError, c.stderr.String())
	}
	if elapsed := time.Since(began); elapsed < delay {
		t.Errorf("the container ended after %v, want at least %v", elapsed, delay)
	}
	if strings.Contains(c.stderr.String(), "accepts connections") {
		t.Errorf("the container accepted connections:\n%s", c.stderr.String())
	}
	wantNoContainers(t, f)
	wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
}

// crash_after: the container serves, and exits with status 1 once the
// duration has passed since it answered its first request. A test of the hub
// therefore cannot lose a race against it: the readiness check is the first
// request. With rm_fails on top, the cleanup after the crash fails.
func TestCrashAfter(t *testing.T) {
	t.Parallel()
	const crashAfter = 300 * time.Millisecond
	f := fakedocker.New(t)
	f.SetFail(fakedocker.FailRmFails)
	f.SetCrashAfter(crashAfter)
	env := f.Env(baseEnv)
	if !slices.Contains(env, fakedocker.EnvFail+"=rm_fails,crash_after=300ms") {
		t.Fatalf("Env() = %q, want %s=rm_fails,crash_after=300ms", env, fakedocker.EnvFail)
	}

	c := start(t, f, env, runArgs("c1", nil)...)
	info := waitContainer(t, f, "c1")
	// Without a request the clock does not run: the container is still there
	// after more than the duration.
	select {
	case <-c.done:
		t.Fatalf("the container ended before its first request; stderr: %s", c.stderr.String())
	case <-time.After(3 * crashAfter):
	}

	began := time.Now()
	if status, err := get(baseURL(info), waitLimit); err != nil || status != http.StatusOK {
		t.Fatalf("first request: status %d, %v", status, err)
	}
	if code := c.wait(t); code != fakedocker.ExitDockerError {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, fakedocker.ExitDockerError, c.stderr.String())
	}
	if elapsed := time.Since(began); elapsed < crashAfter {
		t.Errorf("the container crashed %v after its first request, want at least %v", elapsed, crashAfter)
	}
	wantNoContainers(t, f)
	wantDockerError(t, docker(t, f, env, "rm", "-f", "c1"), fakedocker.ExitDockerError)
}

// ---- FAKE_DOCKER_READY_DELAY ----

// During the delay the container exists and `docker port` succeeds, but a
// request gets no answer: the port is bound and nothing accepts yet. The
// readiness check of the hub then fails by its own per-request timeout.
func TestReadyDelay(t *testing.T) {
	t.Parallel()
	const delay = 3 * time.Second
	f := fakedocker.New(t)
	f.SetReadyDelay(delay)
	env := f.Env(baseEnv)

	began := time.Now()
	start(t, f, env, runArgs("c1", nil)...)
	info := waitContainer(t, f, "c1")
	got := docker(t, f, env, "port", "c1", portArg)
	if want := (result{stdout: fmt.Sprintf("127.0.0.1:%d\n", info.HostPort)}); got != want {
		t.Errorf("port during the delay: got %+v, want %+v", got, want)
	}

	status, err := get(baseURL(info), 300*time.Millisecond)
	if early := time.Since(began); early >= delay {
		t.Skipf("the machine is too slow for this test: %v had passed before the first request", early)
	}
	var netErr net.Error
	if err == nil || !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Errorf("request during the delay: status %d, error %v; want a timeout", status, err)
	}

	waitReady(t, info)
	if elapsed := time.Since(began); elapsed < delay {
		t.Errorf("the container was ready after %v, want at least %v", elapsed, delay)
	}
}

// A stop during the delay is still a graceful stop with status 0.
func TestStopDuringReadyDelay(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	f.SetReadyDelay(5 * time.Minute)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	waitContainer(t, f, "c1")
	if got := docker(t, f, env, "stop", "-t", "5", "c1"); got != (result{stdout: "c1\n"}) {
		t.Errorf("stop: %+v", got)
	}
	if code := c.wait(t); code != 0 {
		t.Errorf("exit code = %d, want 0; stderr: %s", code, c.stderr.String())
	}
	wantNoContainers(t, f)
}

// ---- FAKE_DOCKER_MAX_LIFETIME ----

// A container that a failed test leaves behind ends by itself.
func TestMaxLifetime(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := append(f.Env(baseEnv), fakedocker.EnvMaxLifetime+"=300ms")
	began := time.Now()
	c := start(t, f, env, runArgs("c1", nil)...)
	if code := c.wait(t); code != fakedocker.ExitLifetime {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, fakedocker.ExitLifetime, c.stderr.String())
	}
	if elapsed := time.Since(began); elapsed < 300*time.Millisecond {
		t.Errorf("the container ended after %v, want at least 300ms", elapsed)
	}
	wantNoContainers(t, f)

	// The limit cannot be turned off: "0" is a misuse, and nothing starts.
	env = append(f.Env(baseEnv), fakedocker.EnvMaxLifetime+"=0")
	wantMisuse(t, docker(t, f, env, runArgs("c2", nil)...))
	wantNoContainers(t, f)
}

// The lifetime also ends a container whose CLI never sends the go-ahead (it
// counts from before the handshake).
func TestMaxLifetimeBeforeTheGoAhead(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	gate := t.TempDir()
	env := append(f.Env(baseEnv), fakedocker.EnvMaxLifetime+"=300ms", fakedocker.EnvPauseBeforeGoAhead+"="+gate)
	c := start(t, f, env, runArgs("c1", nil)...)
	// The CLI stays at the gate; the container ends on its lifetime.
	waitGate(t, gate, c.cmd.Process.Pid)
	if code := c.wait(t); code != fakedocker.ExitLifetime {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, fakedocker.ExitLifetime, c.stderr.String())
	}
	// The limit ran out during the handshake, not after it: a limit counted
	// from the go-ahead would also end with ExitLifetime, but only after the
	// container served.
	stderr := c.stderr.String()
	if !strings.Contains(stderr, "elapsed before the docker run CLI saw container c1") {
		t.Errorf("stderr does not say that the limit ran out before the go-ahead: %s", stderr)
	}
	if strings.Contains(stderr, "accepts connections") {
		t.Errorf("the container served before its limit ran out: %s", stderr)
	}
	wantNoContainers(t, f)
}

// The helper kills what a test leaves running, also when the test made
// `docker rm -f` fail.
func TestCleanupKillsLeftovers(t *testing.T) {
	t.Parallel()
	var c *container
	t.Run("a test that leaves a container", func(t *testing.T) {
		f := fakedocker.New(t)
		f.SetFail(fakedocker.FailRmFails, fakedocker.FailStopFails)
		c = startUnmanaged(t, f, f.Env(baseEnv), runArgs("c1", nil)...)
		waitContainer(t, f, "c1")
	})
	t.Cleanup(func() { _ = c.cmd.Process.Kill() })
	// The cleanup of the subtest has run: the process is already gone.
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the container outlived the test that started it")
	}
	c.wantKilled(t)
}

// ---- the state ----

func TestContainerNameInUse(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	start(t, f, env, runArgs("c1", nil)...)
	first := waitContainer(t, f, "c1")

	wantDockerError(t, docker(t, f, env, runArgs("c1", nil)...), fakedocker.ExitRunFailed)
	if got := f.Containers(); len(got) != 1 || got[0] != first {
		t.Errorf("containers = %+v, want the first c1 untouched (%+v)", got, first)
	}
}

// A container process that was killed leaves its state file behind. That is
// not a container: whether one is running is decided by the process, not by
// the file. (The test kills the container process; killing the `docker run`
// CLI would leave the container running, TestCLIAndContainerEndApart.)
func TestKilledContainerIsGone(t *testing.T) {
	t.Parallel()
	// Each case is the first thing that looks at the leftover file: whoever
	// looks first also removes it.
	tests := []struct {
		name  string
		check func(t *testing.T, f *fakedocker.Fake, env []string)
	}{
		{"Containers", func(t *testing.T, f *fakedocker.Fake, _ []string) {
			wantNoContainers(t, f)
		}},
		{"port", func(t *testing.T, f *fakedocker.Fake, env []string) {
			wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
		}},
		{"stop", func(t *testing.T, f *fakedocker.Fake, env []string) {
			wantDockerError(t, docker(t, f, env, "stop", "c1"), fakedocker.ExitDockerError)
		}},
		{"rm -f", func(t *testing.T, f *fakedocker.Fake, env []string) {
			if got := docker(t, f, env, "rm", "-f", "c1"); got != (result{}) {
				t.Errorf("rm -f: got %+v, want status 0 and no output", got)
			}
		}},
		// The name is free again: a new container replaces the leftover.
		{"run with the same name", func(t *testing.T, f *fakedocker.Fake, env []string) {
			c := start(t, f, env, runArgs("c1", nil)...)
			info := waitContainer(t, f, "c1")
			if info.CLIPID != c.cmd.Process.Pid {
				t.Errorf("container = %+v, want the one of the new process %d", info, c.cmd.Process.Pid)
			}
			waitReady(t, info)
			if got := docker(t, f, env, "stop", "c1"); got != (result{stdout: "c1\n"}) {
				t.Errorf("stop: %+v", got)
			}
			if code := c.wait(t); code != 0 {
				t.Errorf("exit code = %d, want 0; stderr: %s", code, c.stderr.String())
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			env := f.Env(baseEnv)
			c := start(t, f, env, runArgs("c1", nil)...)
			info := waitContainer(t, f, "c1")
			if err := syscall.Kill(info.PID, syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			// The CLI ends the way its container ended.
			c.wantKilled(t)
			// The file is still there; nothing has looked at it yet.
			leftover := filepath.Join(f.StatePath(), "c1.json")
			if _, err := os.Stat(leftover); err != nil {
				t.Fatalf("the state file of the killed container: %v", err)
			}

			tt.check(t, f, env)
			wantNoContainers(t, f)
			// After the first look, every command agrees.
			wantDockerError(t, docker(t, f, env, "port", "c1", portArg), fakedocker.ExitDockerError)
			if got := docker(t, f, env, "rm", "-f", "c1"); got != (result{}) {
				t.Errorf("rm -f afterwards: got %+v, want status 0 and no output", got)
			}
		})
	}
}

// The CLI (`docker run`) and the container are separate processes: a SIGKILL
// to the process group of the CLI, which is what the hub sends to an
// upstream that does not stop, ends the CLI only. The container keeps its
// state, its port and its lock, and goes on serving, also with nobody left
// to read its output; `docker rm -f` ends it.
func TestCLIAndContainerEndApart(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	c := &container{cmd: exec.Command(f.Path(), runArgs("c1", nil)...), done: make(chan struct{})}
	c.cmd.Env = env
	c.cmd.Stdout, c.cmd.Stderr = &c.stdout, &c.stderr
	// A process group of its own, as the hub starts the CLI.
	c.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// This test is the only waiter of the CLI, and it starts to wait only
	// after the signal to the group: until then the CLI is not reaped, so its
	// pid and its group id are its own. (The container answering is no proof
	// of that: it is another process.)
	waiting := false
	t.Cleanup(func() {
		if waiting {
			<-c.done
			return
		}
		// Not reaped yet: the pid is still the CLI's.
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	})

	info := waitContainer(t, f, "c1")
	waitReady(t, info)
	if err := syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waiting = true
	go func() {
		_ = c.cmd.Wait()
		close(c.done)
	}()
	c.wantKilled(t)

	// The container is still there, the same one, and still serves. Each
	// request makes it write a line of log to the pipe that nobody reads
	// any more.
	if got := f.Containers(); len(got) != 1 || got[0] != info {
		t.Fatalf("containers = %+v, want %+v still running", got, info)
	}
	for range 3 {
		if status, err := get(baseURL(info), waitLimit); err != nil || status != http.StatusOK {
			t.Fatalf("after the end of the CLI: status %d, %v", status, err)
		}
	}
	if got := docker(t, f, env, "port", "c1", portArg); got.code != 0 {
		t.Errorf("port after the end of the CLI: %+v", got)
	}
	if got := docker(t, f, env, "ps", "--format", "{{.Names}}"); got != (result{stdout: "c1\n"}) {
		t.Errorf("ps after the end of the CLI: %+v", got)
	}

	if got := docker(t, f, env, "rm", "-f", "c1"); got != (result{stdout: "c1\n"}) {
		t.Errorf("rm -f: got %+v, want status 0 and the name", got)
	}
	wantNoContainers(t, f)
	if status, err := get(baseURL(info), 2*time.Second); err == nil {
		t.Errorf("the port still answers (status %d) after rm -f", status)
	}
}

// A CLI that cannot mark the gate does not wait there for a test that cannot
// see it: its container goes without the go-ahead, and the CLI reports a
// misuse once it has reaped the container.
func TestGateThatCannotBeMarked(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	gate := filepath.Join(t.TempDir(), "missing")
	env := append(f.Env(baseEnv), fakedocker.EnvPauseBeforeGoAhead+"="+gate)
	c := start(t, f, env, runArgs("c1", nil)...)
	if code := c.wait(t); code != fakedocker.ExitMockMisuse {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, fakedocker.ExitMockMisuse, c.stderr.String())
	}
	stderr := c.stderr.String()
	if !strings.Contains(stderr, "cannot write the gate file") {
		t.Errorf("stderr does not say that the gate could not be marked: %s", stderr)
	}
	if strings.Contains(stderr, "accepts connections") {
		t.Errorf("the container went ahead: %s", stderr)
	}
	wantNoContainers(t, f)
}

// lockFree reports whether a shared lock on f can be taken without waiting,
// that is, whether no process holds the exclusive lock of a container on it.
// The lock is let go at once.
func lockFree(f *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		case !errors.Is(err, syscall.EINTR):
			return false, err
		}
	}
}

// waitGate waits until the CLI pid stops at the gate of
// EnvPauseBeforeGoAhead in dir.
func waitGate(t *testing.T, dir string, pid int) {
	t.Helper()
	path := filepath.Join(dir, strconv.Itoa(pid))
	deadline := time.Now().Add(waitLimit)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the docker run CLI (pid %d) did not reach the gate", pid)
		}
		time.Sleep(pollEvery)
	}
}

// A `docker run` CLI that ends after its container has published itself but
// before the go-ahead leaves no container behind: the container, which was
// already visible, removes its state and ends by itself, and its lock is
// released. The gate stops the CLI exactly there.
func TestCLIGoneBeforeTheGoAheadLeavesNothing(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	gate := t.TempDir()
	env := append(f.Env(baseEnv), fakedocker.EnvPauseBeforeGoAhead+"="+gate)
	c := start(t, f, env, runArgs("c1", nil)...)
	waitGate(t, gate, c.cmd.Process.Pid)

	// The state is published: the container is visible and holds its lock.
	info := waitContainer(t, f, "c1")
	if info.CLIPID != c.cmd.Process.Pid {
		t.Fatalf("container = %+v, want the one of the CLI %d", info, c.cmd.Process.Pid)
	}
	// The state file is opened before the kill, so that the checks below
	// look at this file, and not at whatever the name points to later:
	// Containers() removes a file whose lock is free by itself, and does not
	// list a file that was unlinked while its lock is still held.
	statePath := filepath.Join(f.StatePath(), "c1.json")
	state, err := os.Open(statePath)
	if err != nil {
		t.Fatalf("the state file: %v", err)
	}
	defer func() { _ = state.Close() }()
	if free, err := lockFree(state); err != nil || free {
		t.Fatalf("the lock of the state file: free %v, %v; want held by the container", free, err)
	}

	// Kill the CLI itself (not its group, which the container is not in).
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	c.wantKilled(t)

	// Nothing else touches the container (no docker command, no signal): it
	// removes its state file itself (--rm)...
	deadline := time.Now().Add(waitLimit)
	for {
		_, err := os.Stat(statePath)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the state file is still there (%v): the container did not remove it", err)
		}
		time.Sleep(pollEvery)
	}
	// ...and ends, which releases the lock on the file it had.
	for {
		free, err := lockFree(state)
		if err != nil {
			t.Fatal(err)
		}
		if free {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the lock of the state file is still held: the container outlived a CLI that never saw it")
		}
		time.Sleep(pollEvery)
	}
	if got := f.Containers(); len(got) != 0 {
		t.Errorf("containers = %+v, want none", got)
	}
	if calls := f.Calls(); len(calls) != 1 || calls[0][0] != "run" {
		t.Errorf("calls = %q, want only the docker run", calls)
	}
}

// ---- docker ps ----

// psRunArgs is `docker run` with labels besides the one of runArgs.
func psRunArgs(name string, labels ...string) []string {
	args := runArgs(name, nil)
	var extra []string
	for _, l := range labels {
		extra = append(extra, "--label", l)
	}
	// After --name <name> and before -p.
	at := slices.Index(args, "-p")
	return slices.Concat(args[:at], extra, args[at:])
}

func TestPs(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	start(t, f, env, psRunArgs("b", "mcp-repo-relay.key=k2")...)
	start(t, f, env, psRunArgs("a", "mcp-repo-relay.key=k1")...)
	start(t, f, env, psRunArgs("other", "mcp-repo-relay.server=other")...)
	a, b, other := waitContainer(t, f, "a"), waitContainer(t, f, "b"), waitContainer(t, f, "other")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"all, sorted by name", []string{"ps", "--format", "{{.Names}}"}, "a\nb\nother\n"},
		{"a label with a value", []string{"ps", "--filter", "label=mcp-repo-relay.server=test", "--format", "{{.Names}}"}, "a\nb\n"},
		{"a label without a value", []string{"ps", "--filter", "label=mcp-repo-relay.key", "--format", "{{.Names}}"}, "a\nb\n"},
		{"filters are ANDed", []string{"ps", "-a", "--filter=label=mcp-repo-relay.server=test", "--filter", "label=mcp-repo-relay.key=k2", "--format={{.Names}}"}, "b\n"},
		{"nothing matches", []string{"ps", "--filter", "label=mcp-repo-relay.key=k3", "--format", "{{.Names}}"}, ""},
		{"a short id", []string{"ps", "--filter", "label=mcp-repo-relay.key=k1", "--format", "{{.ID}}"}, a.ID[:12] + "\n"},
		{"the full id", []string{"ps", "--all", "--no-trunc", "--filter", "label=mcp-repo-relay.key=k1", "--format", "{{.ID}}"}, a.ID + "\n"},
		{"the other fields", []string{"ps", "--filter", "label=mcp-repo-relay.key=k2", "--format", "{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}"}, "b\t" + image + "\trunning\tUp\n"},
		{"every label", []string{"ps", "--filter", "label=mcp-repo-relay.key=k1", "--format", "{{.Labels}}"}, "mcp-repo-relay.key=k1,mcp-repo-relay.server=test\n"},
		// A later --label with the same key wins.
		{"one label", []string{"ps", "--format", `{{.Names}}={{.Label "mcp-repo-relay.server"}}/{{.Label "mcp-repo-relay.key"}}`}, "a=test/k1\nb=test/k2\nother=other/\n"},
	}
	for _, tt := range tests {
		if got := docker(t, f, env, tt.args...); got != (result{stdout: tt.want}) {
			t.Errorf("%s: docker %q = %+v, want stdout %q", tt.name, tt.args, got, tt.want)
		}
	}
	if a.ID == b.ID || b.ID == other.ID {
		t.Errorf("ids are not unique: %s %s %s", a.ID, b.ID, other.ID)
	}
}

// ps lists only running containers: -a shows no ended one (--rm), and a
// killed one is not listed either.
func TestPsAfterTheEnd(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	c := start(t, f, env, runArgs("c1", nil)...)
	waitReady(t, waitContainer(t, f, "c1"))
	if got := docker(t, f, env, "stop", "c1"); got.code != 0 {
		t.Fatalf("stop: %+v", got)
	}
	c.wait(t)
	if got := docker(t, f, env, "ps", "-a", "--format", "{{.Names}}"); got != (result{}) {
		t.Errorf("ps -a after stop = %+v, want nothing", got)
	}
	// A container killed without its cleanup is not listed either.
	c = start(t, f, env, runArgs("c2", nil)...)
	info := waitContainer(t, f, "c2")
	if err := syscall.Kill(info.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	c.wantKilled(t)
	if got := docker(t, f, env, "ps", "--format", "{{.Names}}"); got != (result{}) {
		t.Errorf("ps after a kill = %+v, want nothing", got)
	}
}

func TestPsFailures(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	start(t, f, env, runArgs("a", nil)...)
	start(t, f, env, runArgs("b", nil)...)
	waitContainer(t, f, "a")
	waitContainer(t, f, "b")
	format := []string{"ps", "--format", "{{.Names}}:{{.Image}}"}
	full := "a:" + image + "\nb:" + image + "\n"
	if got := docker(t, f, env, format...); got != (result{stdout: full}) {
		t.Fatalf("ps = %+v, want stdout %q", got, full)
	}

	t.Run("ps_fails", func(t *testing.T) {
		f.SetFail(fakedocker.FailPsFails)
		got := docker(t, f, f.Env(baseEnv), format...)
		wantDockerError(t, got, fakedocker.ExitDockerError)
		if got.stdout != "" {
			t.Errorf("stdout = %q, want empty", got.stdout)
		}
	})
	t.Run("daemon_down", func(t *testing.T) {
		f.SetFail(fakedocker.FailDaemonDown)
		got := docker(t, f, f.Env(baseEnv), format...)
		wantDockerError(t, got, fakedocker.ExitDockerError)
	})
	t.Run("ps_duplicate", func(t *testing.T) {
		f.SetFail(fakedocker.FailPsDuplicate)
		want := "a:" + image + "\na:" + image + "\nb:" + image + "\nb:" + image + "\n"
		if got := docker(t, f, f.Env(baseEnv), format...); got != (result{stdout: want}) {
			t.Errorf("ps = %+v, want stdout %q", got, want)
		}
	})
	t.Run("ps_truncated", func(t *testing.T) {
		f.SetFail(fakedocker.FailPsTruncated)
		got := docker(t, f, f.Env(baseEnv), format...)
		// The first line whole, the last one cut in the middle, without its
		// line break, and status 0.
		last := "b:" + image
		want := "a:" + image + "\n" + last[:(len(last)+1)/2]
		if got != (result{stdout: want}) {
			t.Errorf("ps = %+v, want stdout %q", got, want)
		}
		// Nothing to cut: still nothing.
		empty := []string{"ps", "--filter", "label=none", "--format", "{{.Names}}"}
		if got := docker(t, f, f.Env(baseEnv), empty...); got != (result{}) {
			t.Errorf("ps without a match = %+v, want nothing", got)
		}
	})
	f.SetFail()
}

func TestPsMisuse(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	// An unknown field fails only on a row: give the template one.
	start(t, f, env, runArgs("p", nil)...)
	waitContainer(t, f, "p")
	for _, args := range [][]string{
		{"ps"},
		{"ps", "-q"},
		{"ps", "--format", "table {{.Names}}"},
		{"ps", "--format", "{{.Names"},
		{"ps", "--format", "{{.Ports}}"},
		{"ps", "--format", "{{.Names}}", "--format", "{{.ID}}"},
		{"ps", "--filter", "name=a", "--format", "{{.Names}}"},
		{"ps", "--filter", "label=", "--format", "{{.Names}}"},
		{"ps", "--filter"},
		{"ps", "--no-trunc=true", "--format", "{{.Names}}"},
		{"ps", "--format", "{{.Names}}", "extra"},
	} {
		got := docker(t, f, env, args...)
		wantMisuse(t, got)
		if !strings.Contains(got.stderr, "docker ps") {
			t.Errorf("docker %q: stderr = %q, want it to name docker ps", args, got.stderr)
		}
	}
}

func TestTwoContainers(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	a := start(t, f, env, runArgs("a", nil)...)
	b := start(t, f, env, runArgs("b", nil)...)
	infoA, infoB := waitContainer(t, f, "a"), waitContainer(t, f, "b")
	if infoA.HostPort == infoB.HostPort {
		t.Errorf("both containers have host port %d", infoA.HostPort)
	}
	if got := f.Containers(); len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Errorf("containers = %+v, want a and b", got)
	}

	if got := docker(t, f, env, "rm", "-f", "a"); got.code != 0 {
		t.Errorf("rm -f a: %+v", got)
	}
	a.wantKilled(t)
	waitReady(t, infoB)
	if got := docker(t, f, env, "stop", "b"); got.code != 0 {
		t.Errorf("stop b: %+v", got)
	}
	if code := b.wait(t); code != 0 {
		t.Errorf("exit code of b = %d, want 0", code)
	}
}

// ---- the call log ----

func TestCallLog(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	if calls := f.Calls(); len(calls) != 0 {
		t.Fatalf("calls before any invocation = %q, want none", calls)
	}
	env := f.Env(append(slices.Clone(baseEnv), authEnvName+"="+dummyAuth))
	run := runArgs("c1", []string{authEnvName, "OTHER"})
	odd := "image\twith\nodd\rcharacters%and%09more"

	docker(t, f, env, "image", "inspect", image)
	docker(t, f, env, "run", "-d", image) // rejected, but recorded
	c := start(t, f, env, run...)
	waitContainer(t, f, "c1")
	docker(t, f, env, "port", "c1", portArg)
	docker(t, f, env, "stop", "-t", "5", "c1")
	docker(t, f, env, "rm", "-f", "c1")
	docker(t, f, env, "image", "inspect", odd)
	docker(t, f, env, "ps") // rejected (no --format), but recorded
	docker(t, f, env)
	c.wait(t)

	want := [][]string{
		{"image", "inspect", image},
		{"run", "-d", image},
		run,
		{"port", "c1", portArg},
		{"stop", "-t", "5", "c1"},
		{"rm", "-f", "c1"},
		{"image", "inspect", odd},
		{"ps"},
		{},
	}
	if got := f.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("Calls() =\n%q\nwant\n%q", got, want)
	}
	wantRuns := []fakedocker.RunCall{
		{Args: []string{"run", "-d", image}},
		{Args: run, Env: map[string]bool{authEnvName: true, "OTHER": false}},
	}
	if got := f.RunCalls(); !reflect.DeepEqual(got, wantRuns) {
		t.Errorf("RunCalls() = %+v, want %+v", got, wantRuns)
	}

	// One line per call, and no value.
	log := readFile(t, f.CallLogPath())
	if n := strings.Count(log, "\n"); n != len(want) {
		t.Errorf("the call log has %d lines, want %d:\n%s", n, len(want), log)
	}
	wantNoToken(t, "the call log", log)
}

// ---- misuse of the mock ----

// Mistakes in the test setup, and commands the hub is not supposed to run,
// must not look like a failure of docker.
func TestMisuse(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing")
	tests := []struct {
		name  string
		extra []string
		args  []string
	}{
		{name: "no command"},
		{name: "unsupported command", args: []string{"kill", "c1"}},
		{name: "pull", args: []string{"pull", image}},
		{name: "inspect without image", args: []string{"inspect", "c1"}},
		{name: "port without a port", args: []string{"port", "c1"}},
		{name: "port without a protocol", args: []string{"port", "c1", "8082"}},
		{name: "port with udp", args: []string{"port", "c1", "8082/udp"}},
		{name: "port that is not a number", args: []string{"port", "c1", "http/tcp"}},
		{name: "stop without a name", args: []string{"stop"}},
		{name: "stop with two names", args: []string{"stop", "c1", "c2"}},
		{name: "stop with --time", args: []string{"stop", "--time", "5", "c1"}},
		{name: "stop with -t after the name", args: []string{"stop", "c1", "-t", "5"}},
		{name: "stop with a timeout that is not a number", args: []string{"stop", "-t", "5s", "c1"}},
		{name: "stop with a negative timeout", args: []string{"stop", "-t", "-1", "c1"}},
		// The hub rounds its grace period up to whole seconds, at least 1.
		{name: "stop with a timeout of zero", args: []string{"stop", "-t", "0", "c1"}},
		{name: "rm without -f", args: []string{"rm", "c1"}},
		{name: "rm with --force", args: []string{"rm", "--force", "c1"}},
		{name: "rm without a name", args: []string{"rm", "-f"}},
		{name: "rm with two names", args: []string{"rm", "-f", "c1", "c2"}},
		{name: "image ls", args: []string{"image", "ls"}},
		{name: "image inspect without an image", args: []string{"image", "inspect"}},
		{name: "image inspect with a flag", args: []string{"image", "inspect", "--format", "{{.Id}}"}},
		{name: "unknown failure", extra: []string{fakedocker.EnvFail + "=bogus"}, args: []string{"image", "inspect", image}},
		{name: "failure with an unexpected parameter", extra: []string{fakedocker.EnvFail + "=rm_fails=1"}, args: []string{"image", "inspect", image}},
		{name: "empty failure in the list", extra: []string{fakedocker.EnvFail + "=rm_fails,,exit_early"}, args: []string{"image", "inspect", image}},
		{name: "crash_after without a duration", extra: []string{fakedocker.EnvFail + "=crash_after"}, args: []string{"image", "inspect", image}},
		{name: "crash_after that is not a duration", extra: []string{fakedocker.EnvFail + "=crash_after=soon"}, args: []string{"image", "inspect", image}},
		{name: "crash_after of zero", extra: []string{fakedocker.EnvFail + "=crash_after=0s"}, args: []string{"image", "inspect", image}},
		{name: "invalid ready delay", extra: []string{fakedocker.EnvReadyDelay + "=soon"}, args: []string{"image", "inspect", image}},
		{name: "negative ready delay", extra: []string{fakedocker.EnvReadyDelay + "=-1s"}, args: []string{"image", "inspect", image}},
		{name: "invalid lifetime", extra: []string{fakedocker.EnvMaxLifetime + "=soon"}, args: []string{"image", "inspect", image}},
		{name: "lifetime turned off", extra: []string{fakedocker.EnvMaxLifetime + "=0"}, args: []string{"image", "inspect", image}},
		{name: "negative lifetime", extra: []string{fakedocker.EnvMaxLifetime + "=-1s"}, args: []string{"image", "inspect", image}},
		{name: "relative pause directory", extra: []string{fakedocker.EnvPauseBeforeGoAhead + "=gate"}, args: []string{"image", "inspect", image}},
		{name: "state directory that does not exist", extra: []string{fakedocker.EnvState + "=" + missing}, args: []string{"image", "inspect", image}},
		{name: "relative state directory", extra: []string{fakedocker.EnvState + "=state"}, args: []string{"image", "inspect", image}},
		{name: "no state directory", extra: []string{fakedocker.EnvState + "="}, args: []string{"image", "inspect", image}},
		{name: "call log that cannot be written", extra: []string{fakedocker.EnvCallLog + "=" + filepath.Join(missing, "calls.log")}, args: []string{"image", "inspect", image}},
		// A misuse is reported even when a failure is selected.
		{name: "misuse wins over daemon_down", extra: []string{fakedocker.EnvFail + "=daemon_down"}, args: []string{"run", "-d", image}},
		{name: "misuse wins over image_missing", extra: []string{fakedocker.EnvFail + "=image_missing"}, args: []string{"image", "ls"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := fakedocker.New(t)
			wantMisuse(t, docker(t, f, append(f.Env(baseEnv), tt.extra...), tt.args...))
		})
	}
}

// The shim cannot work without the test binary to hand over to.
func TestShimNeedsTheTestBinary(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.test")
	for _, bin := range []string{"", "relative.test", missing, dir} {
		env := append(f.Env(baseEnv), fakedocker.EnvBin+"="+bin)
		wantMisuse(t, docker(t, f, env, "image", "inspect", image))
	}
}

// ---- the helper ----

func TestEnv(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	toMap := func(env []string) map[string]string {
		t.Helper()
		got := map[string]string{}
		for _, kv := range env {
			name, value, _ := strings.Cut(kv, "=")
			if _, dup := got[name]; dup {
				t.Errorf("%s appears twice", name)
			}
			got[name] = value
		}
		return got
	}

	want := map[string]string{
		"PATH":                f.BinDir(),
		fakedocker.EnvBin:     exe,
		fakedocker.EnvState:   f.StatePath(),
		fakedocker.EnvCallLog: f.CallLogPath(),
	}
	if got := toMap(f.Env(nil)); !reflect.DeepEqual(got, want) {
		t.Errorf("Env(nil) = %v, want %v", got, want)
	}

	f.SetFail(fakedocker.FailStopFails, fakedocker.FailRmFails)
	f.SetCrashAfter(1500 * time.Millisecond)
	f.SetReadyDelay(2 * time.Second)
	got := toMap(f.Env([]string{
		"HOME=/home/someone",
		"PATH=/usr/bin:/bin",
		fakedocker.EnvFail + "=daemon_down",
		fakedocker.EnvMaxLifetime + "=1s",
		fakedocker.EnvBin + "=/somewhere/else",
	}))
	want = map[string]string{
		"HOME":                   "/home/someone",
		"PATH":                   f.BinDir() + ":/usr/bin:/bin",
		fakedocker.EnvBin:        exe,
		fakedocker.EnvState:      f.StatePath(),
		fakedocker.EnvCallLog:    f.CallLogPath(),
		fakedocker.EnvFail:       "stop_fails,rm_fails,crash_after=1.5s",
		fakedocker.EnvReadyDelay: "2s",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}

	// Only crash_after, and then nothing.
	f.SetFail()
	f.SetReadyDelay(0)
	if got := toMap(f.Env(nil))[fakedocker.EnvFail]; got != "crash_after=1.5s" {
		t.Errorf("%s = %q, want crash_after=1.5s", fakedocker.EnvFail, got)
	}
	f.SetCrashAfter(0)
	env := toMap(f.Env(nil))
	for _, name := range []string{fakedocker.EnvFail, fakedocker.EnvReadyDelay} {
		if value, ok := env[name]; ok {
			t.Errorf("%s = %q, want it unset", name, value)
		}
	}

	// Absolute paths: a relative PATH entry would pass RequireFirstInPath
	// and then be ignored by the hub, which on a Mac leads to the real
	// docker.
	if !filepath.IsAbs(f.BinDir()) {
		t.Errorf("BinDir() = %q, want an absolute path", f.BinDir())
	}
	if f.Path() != filepath.Join(f.BinDir(), "docker") || !filepath.IsAbs(f.Path()) {
		t.Errorf("Path() = %q, want the absolute path of docker in BinDir()", f.Path())
	}
	for _, path := range []string{f.StatePath(), f.CallLogPath()} {
		if !filepath.IsAbs(path) {
			t.Errorf("%q is not an absolute path", path)
		}
	}
}

// Resolve tells which `docker` a PATH leads to without running it. This is
// how a test notices that the real docker would be found before the fake.
func TestResolve(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	empty, notExecutable, other := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(notExecutable, "docker"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stands in for the real docker that is installed on the machine. It is
	// never run.
	otherDocker := filepath.Join(other, "docker")
	if err := os.WriteFile(otherDocker, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(empty, "docker"), 0o755); err != nil { // a directory is not a command
		t.Fatal(err)
	}
	join := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }

	tests := []struct {
		name     string
		pathList string
		want     string
	}{
		{"fake first", join(f.BinDir(), other), f.Path()},
		{"fake after directories without a usable docker", join(empty, notExecutable, f.BinDir(), other), f.Path()},
		// The dangerous order: something else is found before the fake.
		{"other first", join(other, f.BinDir()), otherDocker},
		{"no docker at all", join(empty, notExecutable), ""},
		{"empty PATH", "", ""},
	}
	for _, tt := range tests {
		got, ok := fakedocker.Resolve(tt.pathList)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: Resolve = %q, %v, want %q", tt.name, got, ok, tt.want)
		}
	}
	// What Env returns always leads to the fake, whatever the base holds.
	f.RequireFirstInPath(t, pathOf(f.Env([]string{"PATH=" + join(other, "/usr/bin", "/bin")})))

	// RequireFirstInPath stops the test in exactly the cases above that do
	// not lead to the fake.
	for _, tt := range tests {
		msg, failed := fatalMessage(func(tb testing.TB) { f.RequireFirstInPath(tb, tt.pathList) })
		if failed != (tt.want != f.Path()) {
			t.Errorf("%s: RequireFirstInPath failed = %v (%q), want %v", tt.name, failed, msg, tt.want != f.Path())
		}
		if failed && !strings.HasPrefix(msg, "fakedocker: ") {
			t.Errorf("%s: message = %q, want the prefix %q", tt.name, msg, "fakedocker: ")
		}
	}
}

// recordingTB stands in for the *testing.T of a test that is expected to
// fail. Only the methods that RequireFirstInPath uses are implemented.
type recordingTB struct {
	testing.TB
	msg    string
	failed bool
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Fatalf(format string, args ...any) {
	r.msg, r.failed = fmt.Sprintf(format, args...), true
	runtime.Goexit() // like the real Fatalf, it does not return
}

// fatalMessage runs fn and reports whether it called Fatalf, and with what.
func fatalMessage(fn func(tb testing.TB)) (msg string, failed bool) {
	rec := &recordingTB{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(rec)
	}()
	<-done
	return rec.msg, rec.failed
}

// The way the hub reaches the fake: by name, through PATH. This is the only
// test that runs `docker` by name, and it checks the PATH first.
func TestResolvesThroughPATH(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	env := f.Env(baseEnv)
	f.RequireFirstInPath(t, pathOf(env))

	sh := func(script string) string {
		t.Helper()
		cmd := exec.Command("/bin/sh", "-c", script)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("sh -c %q: %v", script, err)
		}
		return string(out)
	}
	if got := strings.TrimSpace(sh("command -v docker")); got != f.Path() {
		t.Fatalf("`docker` resolves to %q, want %q", got, f.Path())
	}
	if got := sh("docker image inspect " + image); !json.Valid([]byte(got)) {
		t.Errorf("docker image inspect = %q, want JSON", got)
	}
	if want := [][]string{{"image", "inspect", image}}; !reflect.DeepEqual(f.Calls(), want) {
		t.Errorf("Calls() = %q, want %q", f.Calls(), want)
	}
}

// The fake and the op mock share one environment: each puts its directory in
// front of PATH, and both names lead to the test doubles.
func TestEnvCombinesWithOpMock(t *testing.T) {
	t.Parallel()
	f := fakedocker.New(t)
	m := opmock.New(t)
	for _, env := range [][]string{f.Env(m.Env(baseEnv)), m.Env(f.Env(baseEnv))} {
		f.RequireFirstInPath(t, pathOf(env))
		m.RequireFirstInPath(t, pathOf(env))
	}
}
