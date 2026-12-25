package hub

import (
	"context"
	"errors"
	"fmt"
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

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Tests of Run with an upstream of kind docker (docs/dev/design/m1-hub/ §5, §7,
// §8), against the fake docker command (docs/dev/test-doubles/ §6), never the
// real one: PATH has only the directories of the fakes, and every test checks
// that `docker` resolves to the fake before Run runs it by name.
//
// The fake checks the arguments after the image like the real upstream: the
// port it listens on (--port, 8082 without it) has to be the published
// container port. The hub does not read the arguments; these definitions
// keep them in line with upstream.port (§5), and pass no --listen-host.

const dockerImage = "example.test/fake-mcp:1"

// dockerConfig passes upstream.port to the upstream with ${port}.
const dockerConfig = `
[upstream]
kind = "docker"
image = "` + dockerImage + `"
args = ["http", "--port", "${port}"]
port = 9000
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[secrets]
GITHUB_TOKEN = "op://Vault/Item/token"

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools" = "issue_read,list_issues"

[inject.env]
FAKE_UPSTREAM_EXPECT_AUTHORIZATION = "Bearer ${secrets.GITHUB_TOKEN}"
`

// presetConfig has the form of the GitHub preset: no --port, port 8082, the
// default port of the upstream. No secrets.
const presetConfig = `
[upstream]
kind = "docker"
image = "` + dockerImage + `"
args = ["http"]
port = 8082
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"
`

// crashAfter is how long the fake container runs after its first answer (the
// ready request of the hub): enough for what Run does after ready.
const crashAfter = time.Second

// dockerEnv is a runEnv with a fake docker.
type dockerEnv struct {
	*runEnv
	docker *fakedocker.Fake
}

// newDockerEnv writes config and prepares a Run whose PATH has the op mock
// and the fake docker only. Settings of the fake take effect with useFake.
func newDockerEnv(t *testing.T, config string) *dockerEnv {
	t.Helper()
	h := newRunEnv(t, config)
	h.wait = runWaitDocker
	d := &dockerEnv{runEnv: h, docker: fakedocker.New(t)}
	d.useFake()
	return d
}

// useFake puts the current settings of the fake into the environment of Run:
// PATH is the op mock's directory and the fake's, nothing else. It checks
// that `docker` resolves to the fake in the PATH that Run will use.
func (d *dockerEnv) useFake() {
	d.t.Helper()
	base := slices.DeleteFunc(slices.Clone(d.base), func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	d.base = d.docker.Env(base)
	clean, _ := procenv.CleanPath(d.options().Env)
	d.docker.RequireFirstInPath(d.t, pathOf(clean))
}

// runArgs returns the arguments of the first `docker run`, and the name of
// its container.
func (d *dockerEnv) runArgs() (args []string, name string) {
	d.t.Helper()
	runs := d.docker.RunCalls()
	if len(runs) == 0 {
		d.t.Fatal("docker run was not called")
	}
	args = runs[0].Args
	if i := slices.Index(args, "--name"); i >= 0 && i+1 < len(args) {
		name = args[i+1]
	}
	return args, name
}

// requireRemovedLast fails unless the last docker command was `rm -f name`
// (the cleanup confirms on every path) and no container is running.
func (d *dockerEnv) requireRemovedLast(name string) {
	d.t.Helper()
	calls := d.docker.Calls()
	if len(calls) == 0 || !slices.Equal(calls[len(calls)-1], []string{"rm", "-f", name}) {
		d.t.Errorf("docker commands %q, want rm -f %s last", calls, name)
	}
	if containers := d.docker.Containers(); len(containers) != 0 {
		d.t.Errorf("containers are left: %v", containers)
	}
}

// requireNoValueInCalls fails if a docker command line has a piece of one of
// values.
func (d *dockerEnv) requireNoValueInCalls(values ...string) {
	d.t.Helper()
	var lines []string
	for _, call := range d.docker.Calls() {
		lines = append(lines, strings.Join(call, "\t"))
	}
	requireNoValue(d.t, "the docker command lines", strings.Join(lines, "\n"), values...)
}

// requireLeftDocker checks the result and the log of a Run whose cleanup could
// not confirm that the container is gone.
func (d *dockerEnv) requireLeftDocker(err error, name string) {
	d.t.Helper()
	requirePhase(d.t, err, PhaseCleanup)
	if !errors.Is(err, upstream.ErrLeftBehind) {
		d.t.Errorf("%v: want upstream.ErrLeftBehind", err)
	}
	record, ok := d.record(msgLeftBehind)
	if !ok || record["level"] != "ERROR" || name == "" || !strings.Contains(fmt.Sprint(record["error"]), name) {
		d.t.Errorf("the log has no error record that names the container %q: %v", name, record)
	}
	requireNoSocket(d.t, d.opts.SocketPath)
}

var containerNamePattern = regexp.MustCompile(`^mcp-repo-relay-srv-[0-9a-f]{8}$`)

// ---- the completion criterion of M1 (spec §12), over docker ----

func TestDockerFlow(t *testing.T) {
	// initialize → tools/list → tools/call through the hub to the fake
	// upstream in the fake container, with the secret from op.
	t.Parallel()
	d := newDockerEnv(t, dockerConfig)
	d.op.SetSecret(tokenRef, runToken)
	r := d.startReady()

	containers := d.docker.Containers()
	if len(containers) != 1 {
		t.Fatalf("%d containers are running, want 1", len(containers))
	}
	c := containers[0]
	if !containerNamePattern.MatchString(c.Name) || c.ContainerPort != 9000 || c.Image != dockerImage {
		t.Errorf("container %+v, want mcp-repo-relay-srv-<8 hex digits>, port 9000, image %s", c, dockerImage)
	}

	session := mcpSession(t, d.opts.SocketPath)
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
	if want := net.JoinHostPort("127.0.0.1", strconv.Itoa(c.HostPort)); echo.Host != want {
		t.Errorf("Host at the upstream is %q, want %q", echo.Host, want)
	}
	if echo.Path != "/mcp" {
		t.Errorf("path at the upstream is %q, want /mcp", echo.Path)
	}

	var health Health
	if status := getJSON(t, unixClient(t, d.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK {
		t.Errorf("health: status %d", status)
	}
	// The activity (M3) is checked by the tests of the idle watch.
	if health.Activity == nil {
		t.Error("health has no activity")
	}
	health.Activity = nil
	want := Health{Status: "ok", Name: "srv", Version: version.String(), PID: os.Getpid(), Upstream: HealthUpstream{Kind: "docker"}}
	if health != want {
		t.Errorf("health is %+v, want %+v", health, want)
	}
	if calls := d.opCalls(); !slices.Equal(calls, []string{tokenRef}) {
		t.Errorf("op read calls: %q, want one for %s", calls, tokenRef)
	}

	// The image was checked first, then the container started as §5 says:
	// the variable by name only, ${port} is upstream.port.
	args, name := d.runArgs()
	wantArgs := []string{
		"run", "--rm", "--pull=never", "--name", c.Name, "--label", "mcp-repo-relay.server=srv",
		"-p", "127.0.0.1::9000", "-e", "FAKE_UPSTREAM_EXPECT_AUTHORIZATION", dockerImage, "http", "--port", "9000",
	}
	if !slices.Equal(args, wantArgs) {
		t.Errorf("docker run %q, want %q", args, wantArgs)
	}
	if runs := d.docker.RunCalls(); !runs[0].Env["FAKE_UPSTREAM_EXPECT_AUTHORIZATION"] {
		t.Error("the variable of -e was not in the environment of docker run")
	}
	if calls := d.docker.Calls(); !slices.Equal(calls[0], []string{"image", "inspect", dockerImage}) {
		t.Errorf("first docker command %q, want image inspect %s", calls[0], dockerImage)
	}

	// Stop: docker stop with the default grace, rm -f last, nothing left.
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
	if !slices.ContainsFunc(d.docker.Calls(), func(call []string) bool {
		return slices.Equal(call, []string{"stop", "-t", "5", name})
	}) {
		t.Errorf("docker commands %q, want stop -t 5 %s", d.docker.Calls(), name)
	}
	d.requireRemovedLast(name)
	requireNoSocket(t, d.opts.SocketPath)
	d.requireNoLeak(nil, runToken, clientToken)
	d.requireNoValueInCalls(runToken, clientToken)
}

func TestDockerExited(t *testing.T) {
	// The container exits on its own while the hub runs: PhaseRuntime with
	// the exit, after the cleanup (which ends with rm -f).
	t.Parallel()
	d := newDockerEnv(t, presetConfig)
	d.docker.SetCrashAfter(crashAfter)
	d.useFake()
	err := d.runOnce(context.Background())
	requirePhase(t, err, PhaseRuntime)
	var exitErr *upstream.ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Errorf("Run returned %v, want the exit with code 1 of docker run", err)
	}
	_, name := d.runArgs()
	d.requireRemovedLast(name)
	requireNoSocket(t, d.opts.SocketPath)
	if _, ok := d.record(msgReady); !ok {
		t.Errorf("the log has no %q record: the exit came before the hub was ready", msgReady)
	}
}

// ---- the cleanup fails (U2): PhaseCleanup wins ----

func TestDockerLeft(t *testing.T) {
	// docker rm -f fails, so nothing confirms that the container is gone.
	t.Parallel()
	t.Run("cancel", func(t *testing.T) {
		// A stop by the caller is not nil.
		t.Parallel()
		d := newDockerEnv(t, presetConfig)
		d.docker.SetFail(fakedocker.FailRmFails)
		d.useFake()
		r := d.startReady()
		r.cancel()
		err := r.wait(t)
		_, name := d.runArgs()
		d.requireLeftDocker(err, name)
	})
	t.Run("exited", func(t *testing.T) {
		// Nor is an exit of the upstream PhaseRuntime; the exit is kept.
		t.Parallel()
		d := newDockerEnv(t, presetConfig)
		d.docker.SetFail(fakedocker.FailRmFails)
		d.docker.SetCrashAfter(crashAfter)
		d.useFake()
		err := d.runOnce(context.Background())
		_, name := d.runArgs()
		d.requireLeftDocker(err, name)
		var exitErr *upstream.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("%v: want the exit of docker run too", err)
		}
	})
	t.Run("start", func(t *testing.T) {
		// Nor is a failed start PhaseUpstream.
		t.Parallel()
		d := newDockerEnv(t, presetConfig)
		d.docker.SetFail(fakedocker.FailRmFails, fakedocker.FailExitEarly)
		d.useFake()
		err := d.runOnce(context.Background())
		_, name := d.runArgs()
		d.requireLeftDocker(err, name)
		var startErr *upstream.StartError
		if !errors.As(err, &startErr) || startErr.Stage != upstream.StageExited {
			t.Errorf("%v: want the failed start too", err)
		}
	})
}

// ---- the image (§7 step 4) ----

func TestDockerImage(t *testing.T) {
	// The image is checked before the secrets: op is never asked for an
	// upstream that cannot start, and the user is told how to get the image.
	t.Parallel()
	for _, tc := range []struct {
		name string
		fail fakedocker.FailKind
	}{
		{name: "missing", fail: fakedocker.FailImageMissing},
		{name: "daemon", fail: fakedocker.FailDaemonDown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := newDockerEnv(t, dockerConfig)
			d.op.SetSecret(tokenRef, runToken)
			d.docker.SetFail(tc.fail)
			d.useFake()
			err := d.runOnce(context.Background())
			requirePhase(t, err, PhasePrecondition)
			if !strings.Contains(err.Error(), "docker pull "+dockerImage) {
				t.Errorf("%v: want the hint to pull the image", err)
			}
			var startErr *upstream.StartError
			if !errors.As(err, &startErr) || startErr.Stage != upstream.StagePreflight {
				t.Errorf("%v: want the failed preflight check", err)
			}
			if calls := d.opCalls(); len(calls) != 0 {
				t.Errorf("op was called %d times", len(calls))
			}
			if calls := d.docker.Calls(); len(calls) != 1 || !slices.Equal(calls[0], []string{"image", "inspect", dockerImage}) {
				t.Errorf("docker commands %q, want only image inspect", calls)
			}
			requireNoSocket(t, d.opts.SocketPath)
		})
	}
	t.Run("broken", func(t *testing.T) {
		// A docker that cannot be started is not a missing image: no hint.
		t.Parallel()
		d := newDockerEnv(t, dockerConfig)
		d.op.SetSecret(tokenRef, runToken)
		dir := t.TempDir()
		broken := filepath.Join(dir, "docker")
		// Neither a binary nor a script: exec fails with "exec format error".
		if err := os.WriteFile(broken, []byte("not an executable\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		d.base = []string{"PATH=" + dir, "HOME=" + t.TempDir()}
		clean, _ := procenv.CleanPath(d.options().Env)
		// `docker` resolves to this file, which cannot run: not the real one.
		if found, ok := fakedocker.Resolve(pathOf(clean)); !ok || found != broken {
			t.Fatalf("docker resolves to %q, want %s", found, broken)
		}
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhasePrecondition)
		if strings.Contains(err.Error(), "docker pull") {
			t.Errorf("%v: the hint to pull the image is wrong here", err)
		}
		var errno syscall.Errno
		if !errors.As(err, &errno) {
			t.Errorf("%v: want the error of the start", err)
		}
		if calls := d.opCalls(); len(calls) != 0 {
			t.Errorf("op was called %d times", len(calls))
		}
	})
}

func TestDockerImageStop(t *testing.T) {
	// Run's ctx ends while the image is checked: that is a stop (nil), not a
	// missing image, although the check reports it as a failure.
	t.Parallel()
	for _, tc := range []struct {
		name  string
		ctx   func() (context.Context, context.CancelFunc)
		check func(cancel context.CancelFunc) func(context.Context, upstream.DockerSpec) error
	}{
		{
			name: "cancel",
			ctx:  func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			check: func(cancel context.CancelFunc) func(context.Context, upstream.DockerSpec) error {
				return func(ctx context.Context, s upstream.DockerSpec) error {
					cancel()
					return upstream.CheckDockerImage(ctx, s)
				}
			},
		},
		{
			name: "deadline",
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 300*time.Millisecond)
			},
			check: func(context.CancelFunc) func(context.Context, upstream.DockerSpec) error {
				return func(ctx context.Context, s upstream.DockerSpec) error {
					<-ctx.Done()
					return upstream.CheckDockerImage(ctx, s)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := newDockerEnv(t, dockerConfig)
			d.op.SetSecret(tokenRef, runToken)
			ctx, cancel := tc.ctx()
			defer cancel()
			var checkErr error
			check := tc.check(cancel)
			d.hooks.checkDockerImage = func(ctx context.Context, s upstream.DockerSpec) error {
				checkErr = check(ctx, s)
				return checkErr
			}
			if err := d.runOnce(ctx); err != nil {
				t.Errorf("Run returned %v, want nil", err)
			}
			// The check did fail, as a preflight error.
			var startErr *upstream.StartError
			if !errors.As(checkErr, &startErr) || startErr.Stage != upstream.StagePreflight {
				t.Errorf("the check returned %v, want a preflight error", checkErr)
			}
			if calls := d.opCalls(); len(calls) != 0 {
				t.Errorf("op was called %d times", len(calls))
			}
			requireNoSocket(t, d.opts.SocketPath)
		})
	}
}

func TestDockerImageLimit(t *testing.T) {
	// The check fails with a context error of its own while Run's ctx is
	// alive (a time limit of the check): that is a failed check, not a stop.
	// A docker that hangs must not end with exit code 0.
	t.Parallel()
	for name, ctxErr := range map[string]error{"deadline": context.DeadlineExceeded, "cancel": context.Canceled} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDockerEnv(t, dockerConfig)
			d.op.SetSecret(tokenRef, runToken)
			d.hooks.checkDockerImage = func(context.Context, upstream.DockerSpec) error {
				return &upstream.StartError{Stage: upstream.StagePreflight, Err: fmt.Errorf("test: %w", ctxErr)}
			}
			err := d.runOnce(context.Background())
			requirePhase(t, err, PhasePrecondition)
			if calls := d.opCalls(); len(calls) != 0 {
				t.Errorf("op was called %d times", len(calls))
			}
		})
	}
}

func TestDockerCollect(t *testing.T) {
	// docker missing from PATH comes together with the other problems that
	// need no child process.
	t.Parallel()
	h := newRunEnv(t, presetConfig+`
[secrets]
A = "env:HUB_TEST_UNSET_A"

[inject.headers]
"X-A" = "${secrets.A}"
`)
	h.wait = runWaitDocker
	h.withoutOp()
	if found, ok := fakedocker.Resolve(pathOf(h.base)); ok {
		t.Fatalf("docker resolves to %s in a PATH that should have none", found)
	}
	if err := os.WriteFile(h.opts.SocketPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhasePrecondition)
	if !errors.Is(err, procenv.ErrNotFound) || !strings.Contains(err.Error(), "docker command") {
		t.Errorf("%v: want the missing docker", err)
	}
	if problems := secretErrors(err); len(problems) != 1 || problems[0].Name != "A" {
		t.Errorf("secret problems %v, want A not set", problems)
	}
	if !errors.Is(err, ErrSocketExists) {
		t.Errorf("%v: want the socket path that exists", err)
	}
}

func TestContainerName(t *testing.T) {
	// The random part differs from one hub to the next.
	t.Parallel()
	a, b := containerName("srv"), containerName("srv")
	for _, name := range []string{a, b} {
		if !containerNamePattern.MatchString(name) {
			t.Errorf("container name %q, want mcp-repo-relay-srv-<8 hex digits>", name)
		}
	}
	if a == b {
		t.Errorf("two container names are both %q", a)
	}
}

func TestDockerPortHint(t *testing.T) {
	// No answer on the published port: Run says to check upstream.port.
	// Other failed starts do not get that hint.
	t.Parallel()
	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		// The ready timeout leaves room for docker port, with some to spare:
		// the fake docker is slower under the race detector, though no
		// longer by a second per call (D42, raceexit). The container does
		// not answer before the timeout has passed.
		d := newDockerEnv(t, strings.ReplaceAll(presetConfig, `"20s"`, `"8s"`))
		d.docker.SetReadyDelay(30 * time.Second)
		d.useFake()
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhaseUpstream)
		var startErr *upstream.StartError
		if !errors.As(err, &startErr) || startErr.Stage != upstream.StageReady {
			t.Errorf("%v: want no ready answer", err)
		}
		if !strings.Contains(err.Error(), portHint) {
			t.Errorf("%v: want the hint about upstream.port", err)
		}
		_, name := d.runArgs()
		d.requireRemovedLast(name)
	})
	for _, tc := range []struct {
		name  string
		fail  fakedocker.FailKind
		stage upstream.Stage
	}{
		{name: "exited", fail: fakedocker.FailExitEarly, stage: upstream.StageExited},
		// docker port does not report one address on 127.0.0.1: the port
		// inside the container has nothing to do with it.
		{name: "port", fail: fakedocker.FailPortWildcard, stage: upstream.StagePort},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := newDockerEnv(t, presetConfig)
			d.docker.SetFail(tc.fail)
			d.useFake()
			err := d.runOnce(context.Background())
			requirePhase(t, err, PhaseUpstream)
			var startErr *upstream.StartError
			if !errors.As(err, &startErr) || startErr.Stage != tc.stage {
				t.Errorf("%v: want stage %s", err, tc.stage)
			}
			if strings.Contains(err.Error(), portHint) {
				t.Errorf("%v: the hint about upstream.port is wrong here", err)
			}
		})
	}
}

func TestDockerNoDocker(t *testing.T) {
	// docker is not in PATH: a precondition, found before anything runs.
	t.Parallel()
	h := newRunEnv(t, presetConfig)
	h.wait = runWaitDocker
	h.withoutOp() // PATH is an empty directory; the definition needs no op
	if found, ok := fakedocker.Resolve(pathOf(h.base)); ok {
		t.Fatalf("docker resolves to %s in a PATH that should have none", found)
	}
	err := h.runOnce(context.Background())
	requirePhase(t, err, PhasePrecondition)
	if !errors.Is(err, procenv.ErrNotFound) || !strings.Contains(err.Error(), "docker command") {
		t.Errorf("%v: want the missing docker", err)
	}
	requireNoSocket(t, h.opts.SocketPath)
}

// ---- what the container gets ----

// dockerEchoConfig passes a resolved secret into the container.
const dockerEchoConfig = presetConfig + `
[secrets]
T = "env:HUB_TEST_TOKEN"

[inject.env]
TOK = "${secrets.T}"
`

func TestDockerEnvNUL(t *testing.T) {
	// A secret whose value cannot go into a variable of the container: the
	// error names the variable, not the value, and docker run is not called.
	t.Parallel()
	d := newDockerEnv(t, dockerEchoConfig)
	d.base = append(d.base, "HUB_TEST_TOKEN="+envToken)
	d.useFake()
	// The value with the NUL comes from the resolver only: in the
	// environment of the hub it would reach the docker commands too, which
	// no real environment can do.
	d.hooks.newResolver = func(env []string, opPath string) *secret.Resolver {
		return secret.NewResolver(
			&secret.EnvProvider{Env: []string{"HUB_TEST_TOKEN=" + envToken + "\x00x"}},
			&secret.OpProvider{Path: opPath, Env: env},
		)
	}
	err := d.runOnce(context.Background())
	requirePhase(t, err, PhaseSecrets)
	if !strings.Contains(err.Error(), "inject.env.TOK") {
		t.Errorf("%v: want the name of the variable", err)
	}
	if calls := d.docker.Calls(); len(calls) != 1 || calls[0][0] != "image" {
		t.Errorf("docker commands %q, want only image inspect", calls)
	}
	d.requireNoLeak(err, envToken)
}

func TestDockerChildEnv(t *testing.T) {
	// The docker commands get the hub's environment as cleaned in step 1,
	// nothing more and nothing cleaned twice; [inject.env] goes into the
	// container only.
	t.Parallel()
	d := newDockerEnv(t, dockerEchoConfig)
	d.base = append(d.base, "HUB_TEST_TOKEN="+envToken, "UNRELATED=1")
	d.useFake()
	// PATH with an empty and a relative entry after the fakes.
	for i, kv := range d.base {
		if strings.HasPrefix(kv, "PATH=") {
			d.base[i] = kv + "::rel/dir"
		}
	}
	var (
		mu   sync.Mutex
		spec upstream.DockerSpec
	)
	d.hooks.startDocker = func(ctx context.Context, s upstream.DockerSpec, o upstream.Options) (upstream.Upstream, error) {
		mu.Lock()
		spec = s
		mu.Unlock()
		return upstream.StartDocker(ctx, s, o)
	}
	want, _ := procenv.CleanPath(d.options().Env)
	d.docker.RequireFirstInPath(t, pathOf(want))
	r := d.startReady()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v, want nil", err)
	}

	mu.Lock()
	defer mu.Unlock()
	got := slices.Sorted(slices.Values(spec.CLIEnv))
	if slices.Sort(want); !slices.Equal(got, want) {
		// Names only: the values may be secrets.
		t.Errorf("the docker commands got %d variables, want the %d of the cleaned environment of the hub", len(got), len(want))
	}
	if path := pathOf(spec.CLIEnv); strings.Contains(path, "rel/dir") || strings.Contains(path, "::") {
		t.Errorf("PATH of the docker commands is %q, want it cleaned", path)
	}
	var names []string
	for _, kv := range spec.ContainerEnv {
		name, _, _ := strings.Cut(kv, "=")
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"TOK"}) {
		t.Errorf("the container got %q, want only TOK", names)
	}
	hubWarnings, injectWarnings := 0, 0
	for _, record := range d.attemptRecords() {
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
	if runs := d.docker.RunCalls(); len(runs) != 1 || !runs[0].Env["TOK"] {
		t.Error("TOK was not in the environment of docker run")
	}
	d.requireNoValueInCalls(envToken)
}

// ---- nothing leaks ----

// dockerLeakConfig writes tokens straight into the definition, where
// validation lets them through: a header value and an [inject.env] value.
// SECRET is the reference of the secret, ARGS more arguments.
const dockerLeakConfig = `
[upstream]
kind = "docker"
image = "` + dockerImage + `"
args = ["http", "--port", "${port}"ARGS]
port = 9000
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
TOKEN = "SECRET"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"
"X-Raw" = "` + rawHeader + `"

[inject.env]
RAW_ENV = "` + rawEnv + `"
FAKE_UPSTREAM_EXPECT_AUTHORIZATION = "Bearer ${secrets.TOKEN}"
`

func TestDockerLeak(t *testing.T) {
	t.Parallel()
	values := []string{runToken, envToken, rawHeader, rawArg, rawEnv}
	newLeak := func(t *testing.T, secretRef, args string) *dockerEnv {
		c := strings.ReplaceAll(dockerLeakConfig, "SECRET", secretRef)
		d := newDockerEnv(t, strings.ReplaceAll(c, "ARGS", args))
		d.op.SetSecret(tokenRef, runToken)
		d.base = append(d.base, "HUB_TEST_TOKEN="+envToken)
		return d
	}

	t.Run("ok", func(t *testing.T) {
		t.Parallel()
		d := newLeak(t, tokenRef, "")
		d.useFake()
		r := d.startReady()
		echo := callEcho(t, mcpSession(t, d.opts.SocketPath))
		if !echo.Authorization.MatchesExpected || !slices.Equal(echo.Headers["X-Raw"], []string{rawHeader}) {
			t.Error("the upstream did not get the injected headers")
		}
		r.cancel()
		err := r.wait(t)
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
		d.requireNoLeak(err, values...)
		// The values of [inject.env] reach the container through the
		// environment of docker run, never on its command line.
		d.requireNoValueInCalls(values...)
		if runs := d.docker.RunCalls(); len(runs) != 1 || !runs[0].Env["RAW_ENV"] || !runs[0].Env["FAKE_UPSTREAM_EXPECT_AUTHORIZATION"] {
			t.Error("the variables of -e were not in the environment of docker run")
		}
	})
	t.Run("args", func(t *testing.T) {
		// A token among the arguments, on the path that succeeds. The fake
		// would print an argument it does not know (as the upstream's own
		// output, which is not redacted), so the arguments are put back to
		// what it accepts on the way to docker run, after Run has built the
		// spec with the token.
		t.Parallel()
		d := newLeak(t, tokenRef, `, "`+rawArg+`"`)
		d.useFake()
		var (
			mu   sync.Mutex
			args []string
		)
		d.hooks.startDocker = func(ctx context.Context, s upstream.DockerSpec, o upstream.Options) (upstream.Upstream, error) {
			mu.Lock()
			args = slices.Clone(s.Args)
			mu.Unlock()
			s.Args = []string{"http", "--port", "9000"}
			return upstream.StartDocker(ctx, s, o)
		}
		r := d.startReady()
		echo := callEcho(t, mcpSession(t, d.opts.SocketPath))
		if !echo.Authorization.MatchesExpected {
			t.Error("the upstream did not get the injected Authorization")
		}
		r.cancel()
		err := r.wait(t)
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
		mu.Lock()
		if !slices.Contains(args, rawArg) {
			t.Error("the spec of Run did not have the argument: the test tests nothing")
		}
		mu.Unlock()
		d.requireNoLeak(err, values...)
	})
	t.Run("start", func(t *testing.T) {
		// docker run fails (125) with a token among the arguments. An
		// argument is on the command line of docker run by nature; it must
		// not reach the log or the error of the hub. The fake would print
		// an argument it does not know (the upstream's own output, which
		// is not redacted), so docker run fails before it reads them: the
		// check of the image is skipped to get there.
		t.Parallel()
		d := newLeak(t, tokenRef, `, "`+rawArg+`"`)
		d.docker.SetFail(fakedocker.FailImageMissing)
		d.useFake()
		d.hooks.checkDockerImage = func(context.Context, upstream.DockerSpec) error { return nil }
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhaseUpstream)
		var startErr *upstream.StartError
		if !errors.As(err, &startErr) || startErr.Stage != upstream.StageSpawn {
			t.Errorf("%v: want docker run failing", err)
		}
		if args, _ := d.runArgs(); !slices.Contains(args, rawArg) {
			t.Error("the argument did not reach docker run: the test tests nothing")
		}
		d.requireNoLeak(err, values...)
	})
	t.Run("secrets", func(t *testing.T) {
		t.Parallel()
		d := newLeak(t, tokenRef, "")
		d.op.SetFail(opmock.FailNotFound)
		d.useFake()
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhaseSecrets)
		d.requireNoLeak(err, values...)
	})
	t.Run("image", func(t *testing.T) {
		t.Parallel()
		d := newLeak(t, "env:HUB_TEST_TOKEN", "")
		d.docker.SetFail(fakedocker.FailImageMissing)
		d.useFake()
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhasePrecondition)
		d.requireNoLeak(err, values...)
	})
	t.Run("value", func(t *testing.T) {
		// A secret whose value cannot go into a header.
		t.Parallel()
		d := newLeak(t, "env:HUB_TEST_TOKEN", "")
		d.base = append(d.base, "HUB_TEST_TOKEN="+envToken+"\x01")
		d.useFake()
		err := d.runOnce(context.Background())
		requirePhase(t, err, PhaseSecrets)
		d.requireNoLeak(err, values...)
	})
}
