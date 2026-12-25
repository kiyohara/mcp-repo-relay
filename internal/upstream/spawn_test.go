package upstream

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
)

// The tests of Options.OnSpawn (docs/dev/design/m3-lifecycle/ §3.3, §11.2).
// None of them depends on how long anything takes: "before ready" is shown
// with upstreams that never become ready, and the error of OnSpawn is
// returned only once the child (or the container) is known to run.

// errRecord stands for an error of the caller that could not record the
// started process. Its text must not reach the log of this package.
var errRecord = errors.New("the record could not be written (text of the caller)")

// spawnCalls collects the calls of OnSpawn. The callback runs in the
// goroutine of the start, which is the goroutine of the test here.
type spawnCalls struct {
	infos []SpawnInfo
}

func (c *spawnCalls) record(info SpawnInfo) { c.infos = append(c.infos, info) }

func (c *spawnCalls) requireOne(t *testing.T) SpawnInfo {
	t.Helper()
	if len(c.infos) != 1 {
		t.Fatalf("OnSpawn was called %d times, want once: %+v", len(c.infos), c.infos)
	}
	if c.infos[0].PID <= 1 {
		t.Fatalf("OnSpawn got pid %d", c.infos[0].PID)
	}
	return c.infos[0]
}

// requireRecordError checks that err is a *StartError of StageRecord whose
// cause is errRecord.
func requireRecordError(t *testing.T, err error) {
	t.Helper()
	var startErr *StartError
	if !errors.As(err, &startErr) || startErr.Stage != StageRecord {
		t.Fatalf("error = %v, want a *StartError of StageRecord", err)
	}
	if !errors.Is(err, errRecord) {
		t.Fatalf("error = %v, want one that wraps the error of OnSpawn", err)
	}
}

// requireNoRecordText fails the test if the log has the text of errRecord.
func requireNoRecordText(t *testing.T, log string) {
	t.Helper()
	if strings.Contains(log, errRecord.Error()) {
		t.Errorf("the log has the text of the error of OnSpawn:\n%s", log)
	}
}

// errNotSeen is what a callback returns when what it waits for did not come.
// OnSpawn runs in the goroutine of the start, which is the goroutine of the
// test: a t.Fatal there would end it before the start cleans up after the
// error. So the callback reports with t.Error and returns this error, and the
// start stops what it started as for any error of OnSpawn.
var errNotSeen = errors.New("what the callback waits for did not come")

// childInCallback waits, inside OnSpawn, until the child has announced itself
// and holds its witness lock.
func (h *harness) childInCallback() (proc, error) {
	h.t.Helper()
	p, ok := h.waitProc("child", 10*time.Second)
	if !ok {
		h.t.Error("the child process did not announce itself")
		return proc{}, errNotSeen
	}
	if !alive(p.witness) {
		h.t.Errorf("the child is not running (%s is not locked)", filepath.Base(p.witness))
		return proc{}, errNotSeen
	}
	return p, nil
}

// ---- exec ----

// OnSpawn comes before the wait for ready: a child that never becomes ready
// is still reported, once, with its own pid. The callback waits until the
// child has announced itself, so the check does not depend on how soon the
// child runs; the ready timeout starts only after the callback.
func TestExecOnSpawnBeforeReady(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.ReadyTimeout = 300 * time.Millisecond
	opts.StopGrace = time.Second
	var calls spawnCalls
	var announced int
	opts.OnSpawn = func(info SpawnInfo) error {
		calls.record(info)
		child, err := h.childInCallback()
		announced = child.pid
		return err
	}
	spec := h.childSpec(false) // never listens, so never retried for its port
	up, err := h.run(context.Background(), &spec, opts, defaultExecHooks)
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("startExec succeeded")
	}
	_ = requireStartError(t, err, StageReady)
	info := calls.requireOne(t)
	if info.PID != announced {
		t.Errorf("OnSpawn got pid %d, the child announced %d", info.PID, announced)
	}
	h.requireAnnouncedGone()
}

// A ready upstream: OnSpawn was called once per start of a process (the
// harness starts again when the port was taken), the last time with the pid
// of the child that became the upstream, and the start succeeded.
func TestExecOnSpawnReady(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.ReadyPath = fakeReadyPath
	var calls spawnCalls
	opts.OnSpawn = func(info SpawnInfo) error {
		calls.record(info)
		return nil
	}
	spec := h.fakeSpec()
	up := h.startSpec(&spec, opts)
	starts := strings.Count(h.logs.String(), `msg="upstream process started"`)
	if starts < 1 || len(calls.infos) != starts {
		t.Fatalf("OnSpawn was called %d times for %d started processes: %+v", len(calls.infos), starts, calls.infos)
	}
	if last, pid := calls.infos[len(calls.infos)-1], up.(*execUpstream).pid; last.PID != pid {
		t.Errorf("the last call of OnSpawn got pid %d, the child is %d", last.PID, pid)
	}
}

// An error of OnSpawn stops the child and fails the start with StageRecord,
// also when ctx has ended meanwhile.
func TestExecOnSpawnErrorStopsTheChild(t *testing.T) {
	t.Parallel()
	for _, cancelInside := range []bool{false, true} {
		name := "error"
		if cancelInside {
			name = "error after the end of ctx"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opts := h.opts()
			opts.StopGrace = time.Second
			var calls spawnCalls
			opts.OnSpawn = func(info SpawnInfo) error {
				calls.record(info)
				// The child is known to run (it holds its witness lock) when
				// the error comes.
				if _, err := h.childInCallback(); err != nil {
					return err
				}
				if cancelInside {
					cancel()
				}
				return errRecord
			}
			spec := h.childSpec(true) // would become ready
			up, err := h.run(ctx, &spec, opts, defaultExecHooks)
			if err == nil {
				h.stopAtCleanup(up)
				t.Fatal("startExec succeeded although OnSpawn failed")
			}
			if up != nil {
				t.Error("startExec returned an Upstream together with an error")
			}
			requireRecordError(t, err)
			if errors.Is(err, ErrLeftBehind) {
				t.Errorf("error wraps ErrLeftBehind: %v", err)
			}
			if errors.Is(err, context.Canceled) {
				t.Errorf("error wraps context.Canceled: %v", err)
			}
			calls.requireOne(t)
			requireGone(t, "the child", h.proc("child").witness)
			requireNoRecordText(t, h.logs.String())
			if strings.Contains(h.text(), "request GET /ready") {
				t.Error("the child got a readiness request: the start went on after the error of OnSpawn")
			}
		})
	}
}

// When the stop after the error of OnSpawn cannot confirm the end, the error
// also wraps ErrLeftBehind.
func TestExecOnSpawnErrorLeftBehind(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	opts := h.opts()
	opts.StopGrace = 100 * time.Millisecond
	hooks := execHooks{
		kill: func(pid int, sig syscall.Signal) error {
			if pid < 0 && sig == syscall.SIGKILL {
				return nil // swallowed: the group survives
			}
			return syscall.Kill(pid, sig)
		},
		killWait: 300 * time.Millisecond,
		owner:    defaultOwnerHooks(),
	}
	opts.OnSpawn = func(SpawnInfo) error {
		if _, err := h.childInCallback(); err != nil {
			return err
		}
		return errRecord
	}
	// The child is ended through a file, not by a signal: the waiter of the
	// package may already have reaped it, and its pid and group id may
	// belong to someone else by then. The cleanup ends it also when the test
	// fails before.
	stopFile := filepath.Join(t.TempDir(), "stop")
	t.Cleanup(func() { _ = os.WriteFile(stopFile, nil, 0o600) })
	spec := h.childSpec(true, "-ignore-term", "-stop-file", stopFile)
	up, err := h.run(context.Background(), &spec, opts, hooks)
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("startExec succeeded although OnSpawn failed")
	}
	child := h.proc("child")
	requireRecordError(t, err)
	if !errors.Is(err, ErrLeftBehind) {
		t.Fatalf("error = %v, want one that also wraps ErrLeftBehind", err)
	}
	requireNoRecordText(t, h.logs.String())
	// The child was left behind, as the error says; now end it for real.
	requireAlive(t, "the child", child.witness)
	if err := os.WriteFile(stopFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	requireGone(t, "the child", child.witness)
}

// OnSpawn is not called when nothing was started.
func TestExecOnSpawnNotCalledWithoutAProcess(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		spec ExecSpec
	}{
		{"invalid spec", context.Background(), ExecSpec{Path: "relative", Port: 1}},
		{"ctx ended", canceled, h.childSpec(false)},
		{"start fails", context.Background(), ExecSpec{Path: "/nonexistent/upstream-binary", Port: 1}},
	}
	for _, tt := range tests {
		opts := h.opts()
		var calls spawnCalls
		opts.OnSpawn = func(info SpawnInfo) error {
			calls.record(info)
			return nil
		}
		up, err := startExec(tt.ctx, tt.spec, opts, defaultExecHooks)
		if err == nil {
			h.stopAtCleanup(up)
			t.Errorf("%s: startExec succeeded", tt.name)
			continue
		}
		if len(calls.infos) != 0 {
			t.Errorf("%s: OnSpawn was called: %+v", tt.name, calls.infos)
		}
	}
}

// ---- docker ----

// OnSpawn comes before the wait for the port: when it is called, no `docker
// port` has run yet. A container that never becomes ready is still reported,
// with the pid of the `docker run` CLI.
func TestDockerOnSpawnBeforePortAndReady(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	h.fake.SetReadyDelay(time.Minute)
	opts := h.opts()
	opts.ReadyTimeout = 3 * time.Second
	var calls spawnCalls
	var portsAtSpawn int
	opts.OnSpawn = func(info SpawnInfo) error {
		calls.record(info)
		portsAtSpawn = len(h.commands("port"))
		return nil
	}
	err := h.mustFail(context.Background(), h.spec(), opts)
	var startErr *StartError
	if !errors.As(err, &startErr) || (startErr.Stage != StageReady && startErr.Stage != StagePort) {
		t.Fatalf("error = %v, want a *StartError of StageReady or StagePort", err)
	}
	calls.requireOne(t)
	if portsAtSpawn != 0 {
		t.Errorf("%d docker port commands had run when OnSpawn was called, want none", portsAtSpawn)
	}
	runs := h.fake.RunCalls()
	if len(runs) != 1 {
		t.Fatalf("%d docker run calls, want 1", len(runs))
	}
	h.requireNoContainers()
}

// A ready upstream: OnSpawn was called once, with the pid of the CLI.
func TestDockerOnSpawnReady(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	opts := h.opts()
	var calls spawnCalls
	opts.OnSpawn = func(info SpawnInfo) error {
		calls.record(info)
		return nil
	}
	up := h.mustStart(h.spec(), opts)
	info := calls.requireOne(t)
	if pid := up.(*dockerUpstream).pid; info.PID != pid {
		t.Errorf("OnSpawn got pid %d, the docker run CLI is %d", info.PID, pid)
	}
	containers := h.fake.Containers()
	if len(containers) != 1 || containers[0].CLIPID != info.PID {
		t.Errorf("containers = %+v, want one whose CLI is pid %d", containers, info.PID)
	}
}

// containerInCallback waits, inside OnSpawn, until the fake shows a
// container, for a callback that must fail only once the container runs. It
// does not end the goroutine of the test (see errNotSeen).
func containerInCallback(t *testing.T, f *fakedocker.Fake) error {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for len(f.Containers()) == 0 {
		if time.Now().After(deadline) {
			t.Error("the container did not start")
			return errNotSeen
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil
}

// An error of OnSpawn removes the container and fails the start with
// StageRecord.
func TestDockerOnSpawnErrorRemovesTheContainer(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	opts := h.opts()
	var calls spawnCalls
	opts.OnSpawn = func(info SpawnInfo) error {
		calls.record(info)
		if err := containerInCallback(t, h.fake); err != nil {
			return err
		}
		return errRecord
	}
	err := h.mustFail(context.Background(), h.spec(), opts)
	requireRecordError(t, err)
	if errors.Is(err, ErrLeftBehind) {
		t.Errorf("error wraps ErrLeftBehind: %v", err)
	}
	calls.requireOne(t)
	h.requireNoContainers()
	h.requireLastCall("rm", "-f", testContainer)
	if ports := h.commands("port"); len(ports) != 0 {
		t.Errorf("docker port ran after the error of OnSpawn: %q", ports)
	}
	requireNoRecordText(t, h.logs.String())
}

// When rm -f cannot confirm the removal, the error also wraps ErrLeftBehind
// and names the container.
func TestDockerOnSpawnErrorLeftBehind(t *testing.T) {
	t.Parallel()
	h := newDockerHarness(t)
	h.allowLeft = true
	h.hooks.rmPause = 50 * time.Millisecond
	h.hooks.runExitWait = time.Second
	h.fake.SetFail(fakedocker.FailRmFails)
	opts := h.opts()
	opts.OnSpawn = func(SpawnInfo) error {
		if err := containerInCallback(t, h.fake); err != nil {
			return err
		}
		return errRecord
	}
	_, err := startDocker(context.Background(), h.spec(), opts, h.hooks)
	if err == nil {
		t.Fatal("StartDocker succeeded although OnSpawn failed")
	}
	requireRecordError(t, err)
	requireLeftBehind(t, err)
	requireNoRecordText(t, h.logs.String())
	if !slices.ContainsFunc(h.fake.Calls(), func(call []string) bool { return len(call) > 0 && call[0] == "rm" }) {
		t.Errorf("no docker rm -f ran:\n%s", formatCalls(h.fake.Calls()))
	}
}
