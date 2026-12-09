package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the completion criterion of M3 (README §12;
// docs/design/m3-lifecycle.md §11.1, P9): "after idle_timeout the hub and its
// upstream are gone; after a kill -9 of the hub the next request through the
// relay recovers, the next hub tells the count of what may be left in
// hub.log, and ps and doctor tell what it is and where to look; nothing is
// removed by itself". And the stop of a hub that a relay started (§7.3,
// D64).
//
// Everything runs as in production: a relay process (the cli-test-relay
// role) starts its hub (the hub role), and ps, doctor and stop run as main
// runs them (startOps). The test sees the hubs through the points of
// observation of the hub role, which the relay passes on in its environment:
// the exit file (hubExitDirEnv), the clock gate (hubClockDirEnv) and the
// self-kill (hubKill9DirEnv). An exec upstream is the fake upstream with
// -hold-lock: whether it runs is seen by its lock, and it ends on the stop
// file. A docker upstream is a container of the fake docker.
//
// These tests send no signal to any process or process group. A hub ends by
// the idle watch (the clock gate), by the stop request (the stop command),
// or by SIGKILL that it sends to itself (the self-kill); what a killed hub
// left ends on the stop file of -hold-lock, or by `docker rm -f` through the
// fake docker. The only signals are those of the cleanups of the shared
// helpers on a failure path (see the report of P9).
//
// "Unrelated" things are placed beside every path (§11.1): a state
// directory of the same key in another state home, with its record and its
// upstream (exec: a fake upstream; docker: a container with the key's
// label), and a hub in the foreground (started by hand: no relay, no state
// directory). Every path leaves them as they were.

// acceptIdleTimeout is the idle_timeout of the definitions here. Every hub
// runs on the clock gate, which stands still: the time is never waited for.
const acceptIdleTimeout = "30m"

// acceptIdleLine is the fixed line of an end by idle (§4.6), as the memo
// gives it.
const acceptIdleLine = `level=INFO msg="stopping the hub because it was idle" idle_timeout=30m0s`

// acceptOtherContainer is the name of the container of the other state
// home: of the form of the hub's names (D50), which a record must have.
const acceptOtherContainer = "mcp-repo-relay-srv-0123abcd"

// acceptance is the relay of one test and the observation of the hubs that
// it starts.
type acceptance struct {
	t    *testing.T
	f    *relayFixture
	kind config.Kind
	dir  *state.Dir
	// sock is the socket of the state directory, as the relay and the hub
	// use it (set by running).
	sock string
	// holdDir is the -hold-lock directory of the exec upstreams.
	holdDir string
	// The directories of hubExitDirEnv, hubClockDirEnv and hubKill9DirEnv.
	exitDir, clockDir, kill9Dir string

	relay *relayProc
	id    int // the id of the last request
}

// newAcceptance prepares a relay of kind (no process yet): the fixture of
// the relay tests (shortHome puts the state home where hub.sock fits;
// otherwise, on macOS, the fallback socket below TMPDIR is used), with an
// exec upstream that holds a lock in holdDir, and an idle_timeout.
func newAcceptance(t *testing.T, kind config.Kind, shortHome bool) *acceptance {
	t.Helper()
	a := &acceptance{t: t, kind: kind, exitDir: t.TempDir(), clockDir: t.TempDir(), kill9Dir: t.TempDir()}
	if kind == config.KindExec {
		a.holdDir = t.TempDir()
		// Registered before the hubs start, so it runs after the cleanups that
		// end them, also when a check fails: every upstream of holdDir, left
		// or not, ends on the stop file.
		t.Cleanup(func() { stopHoldLock(t, a.holdDir) })
	}
	a.f = newRelayFixture(t, kind, fixtureOptions{shortStateHome: shortHome})
	text := a.f.configText(fixtureOptions{})
	if kind == config.KindExec {
		port := `"--port", "${port}"]`
		if !strings.Contains(text, port) {
			t.Fatal("the definition has no --port of the fake upstream")
		}
		text = strings.Replace(text, port, `"--port", "${port}", "`+fakeupstream.HoldLockFlag+`", `+strconv.Quote(a.holdDir)+`]`, 1)
	}
	a.f.writeConfig(a.f.root, text+"\n[lifecycle]\nidle_timeout = \""+acceptIdleTimeout+"\"\n")
	a.dir = a.f.dir(a.f.root)
	// After the fixture's cleanup, so it runs before it: a hub that a failed
	// test left is asked to stop by the stop command first, and the fixture's
	// stopHubs finds the lock free.
	t.Cleanup(a.stopLeftHub)
	return a
}

// startRelay starts the relay with the points of observation in its
// environment (the relay passes them to its hubs; the operation commands do
// not get them), and sends initialize and a ping.
func (a *acceptance) startRelay() {
	a.t.Helper()
	env := a.f.env(hubExitDirEnv+"="+a.exitDir, hubClockDirEnv+"="+a.clockDir, hubKill9DirEnv+"="+a.kill9Dir)
	a.relay = a.f.start(relayStart{env: env})
	a.id++
	result(a.t, a.relay.call(a.id, "initialize", initializeParams("2025-11-25")))
	a.relay.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	a.ping()
}

// ping sends a ping through the relay and checks its answer.
func (a *acceptance) ping() {
	a.t.Helper()
	a.id++
	if res := result(a.t, a.relay.call(a.id, "ping", nil)); len(res) != 0 {
		a.t.Errorf("the answer of ping is %v, want an empty result", res)
	}
}

// running returns meta.json of the hub that answered the last request, after
// it checked that this hub runs: the record names a running upstream, the
// lock is held, and health answers with the pid of the record.
func (a *acceptance) running() *state.Meta {
	a.t.Helper()
	m := readMeta(a.t, a.dir)
	u := m.Upstream
	if m.HubPID <= 1 || u.State != state.UpstreamRunning || u.PID <= 1 || (a.kind == config.KindDocker && u.Container == "") {
		a.t.Fatalf("meta.json = %+v, want a hub with its upstream running", m)
	}
	if a.f.lockFree(a.dir) {
		a.t.Fatal("nobody holds the lock of the state directory while its hub runs")
	}
	if pid := healthPID(a.dir); pid != m.HubPID {
		a.t.Fatalf("health answers with the pid %d, meta.json has %d", pid, m.HubPID)
	}
	path, ok, err := a.dir.SocketPath(hub.SocketPathLimit())
	if err != nil || !ok {
		a.t.Fatalf("SocketPath = %q, %v, %v; want the socket of the hub", path, ok, err)
	}
	a.sock = path
	return m
}

// containerRuns reports whether the fake docker has the container name.
func (a *acceptance) containerRuns(name string) bool {
	return slices.ContainsFunc(a.f.docker.Containers(), func(c fakedocker.Container) bool { return c.Name == name })
}

// requireRunning checks, at once, that the upstream of m still runs: its
// lock is held (exec), or its container is there (docker).
func (a *acceptance) requireRunning(m *state.Meta, when string) {
	a.t.Helper()
	switch a.kind {
	case config.KindExec:
		holds, err := fakeupstream.HoldsLock(a.holdDir, m.Upstream.PID)
		if err != nil || !holds {
			a.t.Errorf("%s: the upstream %d does not run (holds its lock: %v, %v)", when, m.Upstream.PID, holds, err)
		}
	case config.KindDocker:
		if !a.containerRuns(m.Upstream.Container) {
			a.t.Errorf("%s: the container %q is not there", when, m.Upstream.Container)
		}
	}
}

// requireUpstreamEnded checks that the upstream of m has ended: its lock can
// be taken (exec), or its container is gone (docker).
func (a *acceptance) requireUpstreamEnded(m *state.Meta) {
	a.t.Helper()
	switch a.kind {
	case config.KindExec:
		waitHoldsLock(a.t, a.holdDir, m.Upstream.PID, false)
	case config.KindDocker:
		waitFor(a.t, "the end of the container "+m.Upstream.Container, func() bool { return !a.containerRuns(m.Upstream.Container) })
	}
}

// waitEnded waits for the end of the hub pid: its exit file, with the exit
// code want, and the lock free.
func (a *acceptance) waitEnded(pid, want int) {
	a.t.Helper()
	if code := readExitFile(a.t, a.exitDir, pid); code != want {
		a.t.Errorf("the hub %d ended with %d, want %d", pid, code, want)
	}
	waitFor(a.t, "the lock after the end of the hub", func() bool { return a.f.lockFree(a.dir) })
}

// requireStoppedRecord checks what an end of the hub of m by idle or by the
// stop request leaves: its exit code 0 (Y1) and the lock free, meta.json of
// that hub with the upstream none, the upstream ended, and no socket.
func (a *acceptance) requireStoppedRecord(m *state.Meta) {
	a.t.Helper()
	a.waitEnded(m.HubPID, ExitOK)
	if after := readMeta(a.t, a.dir); after.HubPID != m.HubPID || after.Upstream.State != state.UpstreamNone {
		a.t.Errorf("meta.json after the end = %+v, want the hub %d with the upstream none", after, m.HubPID)
	}
	a.requireUpstreamEnded(m)
	requireNoSocket(a.t, a.sock)
}

// stopLine is the line of the stop command for a hub of the key that it
// stopped (§7.3; P7b).
func (a *acceptance) stopLine(rest string) string {
	return "mcp-repo-relay: stop: key " + a.dir.Key + " (server " + relayName + "): " + rest + "\n"
}

// stoppedLine is the line of the stop command for the hub pid that it
// stopped.
func (a *acceptance) stoppedLine(pid int) string {
	return a.stopLine("stopped: the hub pid " + strconv.Itoa(pid) + " has ended (nobody holds hub.lock)")
}

// stopHub runs stop with args, as main runs it, in the repo, with the
// environment of the relays without the points of observation, and waits for
// the end of the hub pid (exit code 0). It returns what stop wrote to stderr.
func (a *acceptance) stopHub(pid int, args ...string) string {
	a.t.Helper()
	p := startOps(a.t, a.f.env(), a.f.root, append([]string{hubRoleArg, "stop"}, args...)...)
	if code := p.wait(a.t); code != ExitOK {
		a.t.Fatalf("stop %v = %d, want %d; stderr %q", args, code, ExitOK, p.stderr.String())
	}
	if out := p.stdout.String(); out != "" {
		a.t.Errorf("stop wrote to stdout: %q", out)
	}
	a.waitEnded(pid, ExitOK)
	return p.stderr.String()
}

// finish stops the hub of m with stop --all, and ends the relay as a host
// does (its stdin ends): it exits with 0.
func (a *acceptance) finish(m *state.Meta) string {
	a.t.Helper()
	out := a.stopHub(m.HubPID, "--all")
	a.relay.closeStdin()
	a.relay.requireExit(ExitOK)
	return out
}

// stopLeftHub is the cleanup of a test that did not get to finish: when the
// lock of the state directory is held, stop --all asks the hub to stop, and
// the lock is waited for. It sends no signal.
func (a *acceptance) stopLeftHub() {
	if a.f.lockFree(a.dir) {
		return
	}
	a.t.Logf("a hub of the test still runs; asking it to stop with the stop command")
	p := startOps(a.t, a.f.env(), a.f.root, hubRoleArg, "stop", "--all")
	if code := p.wait(a.t); code != ExitOK {
		a.t.Errorf("stop --all in the cleanup = %d; stderr %q", code, p.stderr.String())
	}
	deadline := time.Now().Add(relayWait)
	for !a.f.lockFree(a.dir) {
		if time.Now().After(deadline) {
			a.t.Errorf("the lock is still held %s after stop --all", relayWait)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// requireNoCallOn fails when the fake docker was asked to remove, stop or
// kill the container name.
func (a *acceptance) requireNoCallOn(name, when string) {
	a.t.Helper()
	for _, call := range a.f.docker.Calls() {
		if len(call) > 0 && (call[0] == "rm" || call[0] == "stop" || call[0] == "kill") && slices.Contains(call, name) {
			a.t.Errorf("%s: docker was called on the container %q: %q", when, name, call)
		}
	}
}

// removeContainer removes the container name through the fake docker
// (`docker rm -f`), as a user would after reading doctor, and waits until it
// is gone.
func (a *acceptance) removeContainer(name string) {
	a.t.Helper()
	cmd := exec.Command(a.f.docker.Path(), "rm", "-f", name)
	cmd.Env = a.f.docker.Env([]string{"PATH=/usr/bin:/bin"})
	if out, err := cmd.CombinedOutput(); err != nil {
		a.t.Errorf("docker rm -f %s: %v; output %q", name, err, out)
	}
	waitFor(a.t, "the end of the container "+name, func() bool { return !a.containerRuns(name) })
}

// ---- unrelated things ----

// unrelated are the things beside the hubs of a test that no path may touch
// (§11.1): a state directory of the same key in another state home, with
// meta.json naming a running upstream that runs (exec: a fake upstream with
// -hold-lock; docker: a container with the key's label), and a hub in the
// foreground (started by hand, without the flags of a relay).
type unrelated struct {
	a *acceptance

	otherDir   *state.Dir
	otherMeta  []byte   // meta.json of otherDir, as written
	otherFiles []string // the names in otherDir
	otherHold  string   // exec: -hold-lock of the other upstream
	other      *opsProc // the other upstream (exec), or its docker run CLI (docker)

	fg     *unreapedHub
	fgSock string
	fgStop string // the stop file of the foreground hub's upstream
}

// placeUnrelated places the unrelated things, before the relay starts.
func (a *acceptance) placeUnrelated() *unrelated {
	a.t.Helper()
	t := a.t
	u := &unrelated{a: a}
	var err error
	if u.otherDir, err = state.Open(t.TempDir(), a.dir.Key); err != nil {
		t.Fatal(err)
	}
	up := state.MetaUpstream{State: state.UpstreamRunning}
	switch a.kind {
	case config.KindExec:
		u.otherHold = t.TempDir()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		u.other = startChildProc(t, []string{"PATH=/usr/bin:/bin", raceexit.Name + "=" + raceexit.Value}, t.TempDir(), exe, fakeupstream.HoldLockArgs("127.0.0.1", 0, u.otherHold)...)
		up.PID = u.other.cmd.Process.Pid
		waitHoldsLock(t, u.otherHold, up.PID, true)
	case config.KindDocker:
		u.other = startChildProc(t, a.f.docker.Env([]string{"PATH=/usr/bin:/bin"}), t.TempDir(), a.f.docker.Path(),
			"run", "--rm", "--pull=never", "--name", acceptOtherContainer,
			"--label", "mcp-repo-relay.key="+a.dir.Key, "--label", "mcp-repo-relay.server="+relayName,
			"-p", "127.0.0.1::9000", relayDockerImage, "http", "--port", "9000")
		up.PID, up.Container = u.other.cmd.Process.Pid, acceptOtherContainer
		waitFor(t, "the container of the other state home", func() bool { return a.containerRuns(acceptOtherContainer) })
	}
	// The hub pid of that record is never looked at here: the pid of the
	// test process stands for it.
	m := &state.Meta{Version: 1, Key: a.dir.Key, Root: a.f.root, Name: relayName, Kind: string(a.kind), HubPID: os.Getpid(),
		Started: time.Date(2026, 12, 9, 1, 2, 3, 0, time.UTC), Upstream: up}
	if err := u.otherDir.WriteMeta(m); err != nil {
		t.Fatal(err)
	}
	u.otherMeta, u.otherFiles = u.readOther()

	u.fgStop = filepath.Join(t.TempDir(), "stop")
	s := newHubSetup(t, `, "-stop-file", `+strconv.Quote(u.fgStop)+`, "-lifetime", "10m"`)
	u.fgSock = s.sock
	u.fg = (&boundHub{hubSetup: s}).startReadyUnreaped()
	return u
}

// readOther returns meta.json of the other state directory and the names in
// that directory.
func (u *unrelated) readOther() ([]byte, []string) {
	u.a.t.Helper()
	data, err := os.ReadFile(filepath.Join(u.otherDir.Path, state.MetaName))
	if err != nil {
		u.a.t.Fatal(err)
	}
	entries, err := os.ReadDir(u.otherDir.Path)
	if err != nil {
		u.a.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return data, names
}

// require checks that the unrelated things are as they were placed: the
// other state directory has the same files and meta.json, its upstream runs
// and nothing was asked of its container, and the foreground hub answers
// health with its own pid.
func (u *unrelated) require(when string) {
	a := u.a
	a.t.Helper()
	if data, names := u.readOther(); string(data) != string(u.otherMeta) || !slices.Equal(names, u.otherFiles) {
		a.t.Errorf("%s: the other state home changed: files %q (before %q), meta.json %s (before %s)", when, names, u.otherFiles, data, u.otherMeta)
	}
	switch a.kind {
	case config.KindExec:
		pid := u.other.cmd.Process.Pid
		if holds, err := fakeupstream.HoldsLock(u.otherHold, pid); err != nil || !holds {
			a.t.Errorf("%s: the upstream of the other state home does not run (holds its lock: %v, %v)", when, holds, err)
		}
	case config.KindDocker:
		if !a.containerRuns(acceptOtherContainer) {
			a.t.Errorf("%s: the container of the other state home is gone", when)
		}
		a.requireNoCallOn(acceptOtherContainer, when)
	}
	select {
	case <-u.fg.done:
		a.t.Fatalf("%s: the foreground hub ended; stderr:\n%s", when, u.fg.stderr.String())
	default:
	}
	if h := hubHealth(a.t, u.fgSock); h.Status != hub.HealthOK || h.PID != u.fg.cmd.Process.Pid {
		a.t.Errorf("%s: the foreground hub answers health %+v, want ok with the pid %d", when, h, u.fg.cmd.Process.Pid)
	}
}

// end ends the unrelated things from their own side: the foreground hub's
// upstream on its stop file (the hub then ends with 3), the other upstream on
// the stop file of -hold-lock, the other container by `docker rm -f` through
// the fake docker. Each process that the test started is reaped once.
func (u *unrelated) end() {
	a := u.a
	a.t.Helper()
	if err := os.WriteFile(u.fgStop, nil, 0o600); err != nil {
		a.t.Fatal(err)
	}
	u.fg.reap()
	select {
	case <-u.fg.done:
		if code := u.fg.cmd.ProcessState.ExitCode(); code != ExitUpstreamExited {
			a.t.Errorf("the foreground hub ended with %d, want %d; stderr:\n%s", code, ExitUpstreamExited, u.fg.stderr.String())
		}
	case <-time.After(hubWait):
		a.t.Errorf("the foreground hub did not end in %s after its upstream", hubWait)
	}
	switch a.kind {
	case config.KindExec:
		if err := fakeupstream.RequestStop(u.otherHold); err != nil {
			a.t.Fatal(err)
		}
		if code := u.other.wait(a.t); code != 0 {
			a.t.Errorf("the upstream of the other state home ended with %d, want 0", code)
		}
	case config.KindDocker:
		a.removeContainer(acceptOtherContainer)
		// The CLI ends as its container did (by SIGKILL; docs/test-doubles.md
		// §6.5): its exit code is not looked at.
		u.other.wait(a.t)
	}
}

// startChildProc starts path with args in dir with env, as startOps does
// (nobody waits for it until wait): a process that nobody has started to
// reap when the test ends is killed, and only then reaped; one that is being
// reaped gets no signal. Its stderr is checked for race reports.
func startChildProc(t *testing.T, env []string, dir, path string, args ...string) *opsProc {
	t.Helper()
	p := &opsProc{cmd: exec.Command(path, args...), done: make(chan struct{})}
	p.cmd.Env, p.cmd.Dir = env, dir
	p.cmd.Stdout, p.cmd.Stderr = &p.stdout, &p.stderr
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !p.reaping.Load() {
			// Nobody has started to reap it: the pid is still this process's.
			_ = p.cmd.Process.Kill()
		}
		p.reap()
		select {
		case <-p.done:
		case <-time.After(hubWait):
			t.Errorf("the process %s did not end; it is left running", filepath.Base(path))
			return
		}
		raceexit.RequireNoReport(t, "stderr of "+filepath.Base(path), p.stderr.String())
	})
	return p
}

// ---- the tests ----

// TestAcceptIdle is T-idle (R13): after initialize and a ping through the
// relay, the clock gate moves the hub's clock by idle_timeout once nothing
// is in flight. The hub ends with 0, the lock is free, hub.log has the fixed
// line of §4.6 once, meta.json says none, the upstream has ended, and the
// socket is gone. The next ping through the same relay starts a new hub
// (another pid) and gets its answer. The unrelated things stay.
func TestAcceptIdle(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			a := newAcceptance(t, kind, true)
			u := a.placeUnrelated()
			a.startRelay()
			m := a.running()
			a.requireRunning(m, "after the first ping")

			// The conditions of the clock gate (gateClock): the ready line is in
			// hub.log, health says that nothing is in flight, and no request is
			// sent until the end.
			waitFor(t, "the ready line in hub.log", func() bool { return readyLines(a.dir) == 1 })
			waitFor(t, "health with nothing in flight", func() bool {
				h, status, ok := dirHealth(a.dir)
				return ok && status == http.StatusOK && h.Status == hub.HealthOK && h.PID == m.HubPID && h.Activity != nil && h.Activity.InFlight == 0
			})
			writeTick(t, filepath.Join(a.clockDir, strconv.Itoa(m.HubPID)), 1, acceptIdleTimeout)

			a.requireStoppedRecord(m)
			if n := countIn(a.dir.LogPath(), acceptIdleLine); n != 1 {
				t.Errorf("hub.log has the line of the idle end %d times, want once", n)
			}
			u.require("after the idle end")

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after the idle end has the pid %d of the one that ended", next.HubPID)
			}
			if n := readyLines(a.dir); n != 2 {
				t.Errorf("hub.log has %d ready lines, want 2", n)
			}
			u.require("after the new hub")
			a.finish(next)
			u.end()
		})
	}
}

// TestAcceptKill9 is T-kill9 (R14): the hub that a relay started is killed
// with SIGKILL (it sends it to itself, on the test's file, once the test has
// seen that it holds the lock and answers with the pid of meta.json). Its
// upstream goes on. The next ping through the same relay starts a new hub
// and gets its answer; the new hub carries the record over to leftovers and
// tells the count in hub.log (§5.4); ps and doctor tell what may be left
// (doctor: for docker, the recorded container and the README). Nothing is
// done to what was left: no docker rm, stop or kill of its container, and an
// exec upstream still runs, also after the new hub is stopped. The test then
// ends it from its own side.
func TestAcceptKill9(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			a := newAcceptance(t, kind, true)
			u := a.placeUnrelated()
			a.startRelay()
			m := a.running()
			a.requireRunning(m, "before the kill")

			// (a) the lock is held, (b) health has the pid of meta.json (both
			// checked by running); then the hub kills itself.
			if a.f.lockFree(a.dir) || healthPID(a.dir) != m.HubPID {
				t.Fatalf("the hub %d does not hold the lock or does not answer just before the kill", m.HubPID)
			}
			if err := writeRenamed(filepath.Join(a.kill9Dir, strconv.Itoa(m.HubPID)+".kill9"), nil); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the lock after the kill", func() bool { return a.f.lockFree(a.dir) })
			if _, err := os.Stat(filepath.Join(a.exitDir, strconv.Itoa(m.HubPID)+".exit")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the killed hub wrote its exit file (Stat: %v): it was not killed", err)
			}
			if got := readMeta(t, a.dir); *got != *m {
				t.Errorf("meta.json after the kill = %+v, want it as the hub left it (%+v)", got, m)
			}
			a.requireRunning(m, "after the kill")

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after the kill has the pid %d of the killed one", next.HubPID)
			}
			want := state.Leftover{HubPID: m.HubPID, Started: m.Started, Name: relayName, Kind: string(kind), Upstream: m.Upstream}
			if l := readLeftovers(t, a.dir); l == nil || len(l.Entries) != 1 || l.Entries[0] != want || l.Dropped != 0 {
				t.Errorf("leftovers = %+v, want the one entry %+v", l, want)
			}
			log, err := os.ReadFile(a.dir.LogPath())
			if err != nil {
				t.Fatal(err)
			}
			requireWarn(t, string(log), 1, 0)

			left := a.leftText(m)
			leftoversPath := strconv.Quote(filepath.Join(a.dir.Path, state.LeftoversName))
			psLeft, doctorLeft := left, left
			if kind == config.KindDocker {
				psLeft += "; the container is not checked (doctor checks it)"
				doctorLeft += "; it is the recorded container, on the current Docker; to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used"
			}
			a.requirePS([]string{
				"  may be left (from leftovers): " + psLeft,
				"  once what may be left is dealt with, and no session uses the server, remove " + leftoversPath,
			})
			who := "warn  hub of key " + a.dir.Key + " (server " + relayName + "): "
			doctorWant := []string{
				who + "may be left (from leftovers): " + doctorLeft,
				who + "once what may be left is dealt with, and no session uses the server, remove " + leftoversPath,
			}
			if kind == config.KindDocker {
				doctorWant = append(doctorWant, who+"the container "+strconv.Quote(acceptOtherContainer)+" is not in the records (it may be of a hub of another state home, or of a hub started by hand)")
			}
			a.requireDoctor(doctorWant)

			a.requireLeftAlone(m, "after ps and doctor")
			u.require("after the recovery")

			// The final read of stop tells what may be left, and stop does
			// nothing to it either.
			if out, want := a.finish(next), a.stoppedLine(next.HubPID)+a.stopLine("may be left (from leftovers): "+psLeft); out != want {
				t.Errorf("stop --all wrote %q, want %q", out, want)
			}
			a.requireLeftAlone(m, "after the new hub was stopped")
			u.require("after the new hub was stopped")
			u.end()

			// What was left ends from its own side.
			switch kind {
			case config.KindExec:
				if err := fakeupstream.RequestStop(a.holdDir); err != nil {
					t.Fatal(err)
				}
				waitHoldsLock(t, a.holdDir, m.Upstream.PID, false)
			case config.KindDocker:
				a.removeContainer(m.Upstream.Container)
			}
		})
	}
}

// leftText is the text of ps, doctor and stop for the upstream of m, left by
// its killed hub (internal/ops leftText): an exec pid or a docker CLI pid
// that exists.
func (a *acceptance) leftText(m *state.Meta) string {
	head := fmt.Sprintf("hub pid %d (started %s), server %q, ", m.HubPID, m.Started.UTC().Format(time.RFC3339), relayName)
	pid := m.Upstream.PID
	if a.kind == config.KindDocker {
		return head + fmt.Sprintf("docker container %q; docker CLI pid %d exists (it may be another process that reused the pid)", m.Upstream.Container, pid)
	}
	return head + fmt.Sprintf("exec: upstream pid %d exists (it may be another process that reused the pid); to tell whether it is the upstream, look at its start time and command name with: ps -p %d -o lstart=,comm=", pid, pid)
}

// requireLeftAlone checks that nothing was done to the upstream of m, which
// its killed hub left: it still runs, and (docker) nothing removed, stopped
// or killed its container. For exec this says only that it runs.
func (a *acceptance) requireLeftAlone(m *state.Meta, when string) {
	a.t.Helper()
	a.requireRunning(m, when)
	if a.kind == config.KindDocker {
		a.requireNoCallOn(m.Upstream.Container, when)
	}
}

// requirePS runs ps as main runs it, and checks its one row (the key, the
// server, running) and the lines under it (notes), all of them.
func (a *acceptance) requirePS(notes []string) {
	a.t.Helper()
	p := startOps(a.t, a.f.env(), a.t.TempDir(), hubRoleArg, "ps")
	if code := p.wait(a.t); code != ExitOK {
		a.t.Fatalf("ps = %d, stderr %q", code, p.stderr.String())
	}
	out := p.stdout.String()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "KEY ") {
		a.t.Fatalf("ps wrote %q, want the header and a row", out)
	}
	if cells := strings.Fields(lines[1]); len(cells) < 4 || cells[0] != a.dir.Key || cells[2] != relayName || cells[3] != "running" {
		a.t.Errorf("the row of ps is %q, want the key %s, the server %s, running", lines[1], a.dir.Key, relayName)
	}
	if got := lines[2:]; !slices.Equal(got, notes) {
		a.t.Errorf("the lines under the row of ps are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(notes, "\n"))
	}
	if errOut := p.stderr.String(); errOut != "" {
		a.t.Errorf("ps wrote to stderr: %q", errOut)
	}
}

// requireDoctor runs doctor as main runs it, in the repo, and checks the
// warnings of the hub of the key (all of them, in order), that no line is an
// error, and that doctor never writes `docker rm -f`.
func (a *acceptance) requireDoctor(want []string) {
	a.t.Helper()
	p := startOps(a.t, a.f.env(), a.f.root, hubRoleArg, "doctor")
	code := p.wait(a.t)
	out := p.stdout.String()
	if code != ExitOK {
		a.t.Errorf("doctor = %d, stdout:\n%s\nstderr %q", code, out, p.stderr.String())
	}
	prefix := "warn  hub of key " + a.dir.Key
	var got []string
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(line, "error") {
			a.t.Errorf("doctor wrote an error: %q", line)
		}
		if strings.HasPrefix(line, prefix) {
			got = append(got, line)
		}
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("the warnings of doctor for the key are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(out, "rm -f") {
		a.t.Errorf("doctor wrote a docker rm -f:\n%s", out)
	}
}

// TestAcceptStop: stop asks the hub that a relay started to stop (the hub is
// bound to its state directory, on its socket; the state home is the long
// one, so on macOS the socket is the fallback below TMPDIR). stop says that
// the hub of its pid stopped, with 0, which it says only after the hub
// answered the request with 202 and that pid; the hub ends with 0 and no
// signal line, its upstream has ended, meta.json says none, and the socket is
// gone. The next ping through the same relay starts a new hub (D64). The
// unrelated things stay.
func TestAcceptStop(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			a := newAcceptance(t, kind, false)
			u := a.placeUnrelated()
			a.startRelay()
			m := a.running()
			a.requireRunning(m, "before stop")
			if a.sock == filepath.Join(a.dir.Path, "hub.sock") {
				t.Logf("the socket is hub.sock of the state directory")
			} else {
				t.Logf("the socket is the fallback below TMPDIR")
			}

			// stop of the servers of the repo (it runs the fake git).
			if out, want := a.stopHub(m.HubPID), a.stoppedLine(m.HubPID); out != want {
				t.Errorf("stop wrote %q, want %q", out, want)
			}
			a.requireStoppedRecord(m)
			if n := countIn(a.dir.LogPath(), `msg="stopping the hub"`); n != 1 {
				t.Errorf("hub.log has the line of the stop %d times, want once", n)
			}
			for _, msg := range []string{msgStopping, msgAlreadyStopping} {
				if n := countIn(a.dir.LogPath(), msg); n != 0 {
					t.Errorf("hub.log has %q: the hub got a signal", msg)
				}
			}
			u.require("after stop")

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after stop has the pid %d of the stopped one", next.HubPID)
			}
			u.require("after the new hub")
			a.finish(next)
			u.end()
		})
	}
}
