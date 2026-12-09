package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
// On the passing path, these tests send no signal to any process or process
// group. A hub ends by the idle watch (the clock gate), by the stop request
// (the stop command), or by SIGKILL that it sends to itself (the self-kill);
// what a killed hub left ends on the stop file of -hold-lock, or by `docker rm
// -f` through the fake docker. Every process that a test starts gets, right
// after its start, a cleanup that ends it from its own side (the relay: its
// stdin; an upstream: its stop file; a container: `docker rm -f`), so a test
// that fails half-way leaves no fake behind. A process of the test that
// nobody has started to reap may still get SIGKILL in a cleanup (the pid is
// this process's); one that is being reaped gets no signal. The cleanups of
// the shared helpers (the relay fixture's stopHubs, fakedocker.New) have
// signals of their own on a failure path; see the PR of P9.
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
// gives it, after its time: a line of hub.log must be exactly this.
const acceptIdleLine = `level=INFO msg="stopping the hub because it was idle" idle_timeout=30m0s`

// acceptStopLine is the line of the hub that took the stop request, after its
// time.
const acceptStopLine = `level=INFO msg="stopping the hub"`

// The lines of a hub that got a signal (internal/cli hub.go), written here so
// that a change of the product's text shows.
const (
	acceptSignalMsg       = `msg="stopping on a signal"`
	acceptSecondSignalMsg = `msg="already stopping; waiting for the cleanup of the upstream (SIGKILL would leave the upstream running)"`
)

// logLines returns how many lines of the file at path are exactly
// "time=<one field> " followed by rest. A file that cannot be read fails the
// test (it is no "0").
func logLines(t *testing.T, path, rest string) int {
	t.Helper()
	n := 0
	for line := range strings.Lines(readLog(t, path)) {
		line = strings.TrimSuffix(line, "\n")
		stamp, after, ok := strings.Cut(line, " ")
		if ok && strings.HasPrefix(stamp, "time=") && len(stamp) > len("time=") && after == rest {
			n++
		}
	}
	return n
}

// readLog returns the file at path; an error fails the test.
func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	return string(data)
}

// The state homes of newAcceptance.
const (
	// homeShort: hub.sock of the state directory fits.
	homeShort = iota
	// homeLong: the state home has a long element, so that hub.sock of the
	// state directory is over the limit of the OS on Linux and macOS, and the
	// hub listens on the fallback socket below the fixture's TMPDIR.
	homeLong
)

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

	relay *acceptRelay
	id    int // the id of the last request

	// ops is the environment of the operation commands (opsEnv).
	ops []string
}

// newAcceptance prepares a relay of kind (no process yet): the fixture of
// the relay tests, with the state home of home (homeShort or homeLong), an
// exec upstream that holds a lock in holdDir, and an idle_timeout.
func newAcceptance(t *testing.T, kind config.Kind, home int) *acceptance {
	t.Helper()
	a := &acceptance{t: t, kind: kind, exitDir: t.TempDir(), clockDir: t.TempDir(), kill9Dir: t.TempDir()}
	if kind == config.KindExec {
		a.holdDir = t.TempDir()
		// Registered before the hubs start, so it runs after the cleanups that
		// end them, also when a check fails: every upstream of holdDir, left
		// or not, ends on the stop file.
		t.Cleanup(func() { stopHoldLock(t, a.holdDir) })
	}
	a.f = newRelayFixture(t, kind, fixtureOptions{shortStateHome: home == homeShort})
	if home == homeLong {
		// Every user of the fixture reads stateHome when it runs (env, dir,
		// stopHubs): the relays and the hubs get this one.
		a.f.stateHome = filepath.Join(a.f.stateHome, strings.Repeat("l", 120))
	}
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
	a.ops = a.opsEnv()
	// After the fixture's cleanup, so it runs before it: a hub that a failed
	// test left is asked to stop by the stop command first, and the fixture's
	// stopHubs finds the lock free.
	t.Cleanup(a.stopLeftHub)
	return a
}

// opsEnv returns the environment of the operation commands (ps, doctor,
// stop): that of the relays, without the points of observation, and with a
// PATH of the test's directories only: the fake git, the op mock, the fake
// docker (docker only) and an empty directory. No directory of the system is
// in it, so what doctor finds by name does not depend on the machine: for
// exec, `docker` is found nowhere (a CI runner has a real one in /usr/bin).
// The doubles' scripts use only builtins of sh and bash, so they need no
// command from PATH.
//
// It checks, before anything runs, the PATH that the command uses after its
// completion and cleaning: exactly these directories, `git` and `op` resolve
// to the doubles, and `docker` to the fake (docker) or to nothing (exec).
func (a *acceptance) opsEnv() []string {
	a.t.Helper()
	dirs := []string{a.f.git.BinDir(), a.f.op.BinDir()}
	if a.kind == config.KindDocker {
		dirs = append(dirs, a.f.docker.BinDir())
	}
	dirs = append(dirs, a.t.TempDir())
	want := strings.Join(dirs, string(filepath.ListSeparator))
	env := withPath(a.f.env(), want)
	path := completedPath(env, completeDirs)
	if path != want {
		a.t.Fatalf("the PATH of the operation commands is %q, want only the test's directories %q", path, want)
	}
	a.f.git.RequireFirstInPath(a.t, path)
	a.f.op.RequireFirstInPath(a.t, path)
	if a.kind == config.KindDocker {
		a.f.docker.RequireFirstInPath(a.t, path)
	} else if found, ok := fakedocker.Resolve(path); ok {
		a.t.Fatalf("docker resolves to %s on the PATH of the operation commands; want none", found)
	}
	return env
}

// startRelay starts the relay with the points of observation in its
// environment (the relay passes them to its hubs; the operation commands do
// not get them), and sends initialize and a ping.
func (a *acceptance) startRelay() {
	a.t.Helper()
	env := a.f.env(hubExitDirEnv+"="+a.exitDir, hubClockDirEnv+"="+a.clockDir, hubKill9DirEnv+"="+a.kill9Dir)
	a.relay = startAcceptRelay(a.t, a.f, env)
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

// acceptRelay is a relay process as startRelayCmd starts it (two pipes; the
// test holds the host's ends), but nobody waits for it until reap: as
// opsProc and startUnreaped, a signal can only reach it before its reaping
// has begun.
type acceptRelay struct {
	*relayProc
	reapOnce sync.Once
	// reaping is set before the one Wait starts: from then on the pid may be
	// reaped at any moment, and no signal is sent to it.
	reaping atomic.Bool

	drainOnce sync.Once
	drained   chan struct{} // closed once stdout has ended, after drain
}

// drain starts, once, to read the relay's stdout to its end and to drop the
// lines (they still go to seen, which the cleanup checks for the token). It
// is called when the test stops reading answers: from then on the relay can
// write as much as it wants while it ends. Nothing reads the answers after
// it.
func (p *acceptRelay) drain() {
	p.drainOnce.Do(func() {
		p.startReader()
		go func() {
			for range p.lines {
			}
			close(p.drained)
		}()
	})
}

// startAcceptRelay starts the relay of f in the repo with env. Its cleanup
// ends it as a host does: it closes stdin, and waits, within relayWait, for
// its stderr to end (the relay has ended). Only a relay that did not end then
// and that nobody has started to reap gets SIGKILL (the pid is still this
// process's); it is then reaped once, and waited for within relayWait, with
// no signal. Its output is checked as startRelayCmd checks it.
func startAcceptRelay(t *testing.T, f *relayFixture, env []string) *acceptRelay {
	t.Helper()
	cmd, _ := f.command(f.root, env, relayName)
	p := &acceptRelay{
		relayProc: &relayProc{t: t, cmd: cmd, stderr: &syncBuffer{}, done: make(chan struct{}), copied: make(chan struct{})},
		drained:   make(chan struct{}),
	}
	var ends [6]*os.File // [0] reading, [1] writing: stdin, stdout, stderr
	for i := 0; i < len(ends); i += 2 {
		r, w, err := os.Pipe()
		if err != nil {
			for _, taken := range ends[:i] {
				_ = taken.Close()
			}
			t.Fatal(err)
		}
		ends[i], ends[i+1] = r, w
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = ends[0], ends[3], ends[5]
	err := cmd.Start()
	for _, child := range []*os.File{ends[0], ends[3], ends[5]} {
		_ = child.Close()
	}
	if err != nil {
		for _, own := range []*os.File{ends[1], ends[2], ends[4]} {
			_ = own.Close()
		}
		t.Fatal(err)
	}
	p.stdin, p.stdout = ends[1], ends[2]
	errR := ends[4]
	go func() {
		_, _ = io.Copy(p.stderr, errR)
		_ = errR.Close()
		close(p.copied)
	}()
	t.Cleanup(func() {
		// The relay must never stop on a full stdout while it ends.
		p.drain()
		_ = p.stdin.Close()
		if !p.reaping.Load() {
			select {
			case <-p.copied:
			case <-time.After(relayWait):
				t.Errorf("the relay did not end within %s after its stdin was closed", relayWait)
				// Nobody has started to reap it: the pid is still this
				// process's.
				_ = cmd.Process.Kill()
			}
		}
		p.reap()
		select {
		case <-p.done:
		case <-time.After(relayWait):
			t.Errorf("the relay %d was not reaped within %s; it is left running", cmd.Process.Pid, relayWait)
			_ = p.stdout.Close() // the pipe is let go
			return
		}
		select {
		case <-p.drained:
		case <-time.After(relayWait):
			t.Errorf("the relay's stdout did not end within %s (another process holds it?)", relayWait)
		}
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

// reap starts the one Wait of the relay; later calls do nothing. Its done is
// closed once it has been reaped (relayProc.wait waits for that).
func (p *acceptRelay) reap() {
	p.reapOnce.Do(func() {
		p.reaping.Store(true)
		go func() {
			_ = p.cmd.Wait()
			close(p.done)
		}()
	})
}

// running returns meta.json of the hub that answered the last request, after
// it checked that this hub runs: the record names a running upstream, the
// lock is held, and health answers with the pid of the record.
func (a *acceptance) running() *state.Meta {
	a.t.Helper()
	m := readMeta(a.t, a.dir)
	u := m.Upstream
	if m.HubPID <= 1 || u.State != "running" || u.PID <= 1 || (a.kind == config.KindDocker && u.Container == "") {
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
	a.waitEnded(m.HubPID, 0)
	if after := readMeta(a.t, a.dir); after.HubPID != m.HubPID || after.Upstream.State != "none" {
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
	p := startOps(a.t, a.ops, a.f.root, append([]string{hubRoleArg, "stop"}, args...)...)
	if code := p.wait(a.t); code != 0 {
		a.t.Fatalf("stop %v = %d, want 0; stderr %q", args, code, p.stderr.String())
	}
	if out := p.stdout.String(); out != "" {
		a.t.Errorf("stop wrote to stdout: %q", out)
	}
	a.waitEnded(pid, 0)
	return p.stderr.String()
}

// finish stops the hub of m with stop --all, and ends the relay as a host
// does (its stdin ends): it exits with 0.
func (a *acceptance) finish(m *state.Meta) string {
	a.t.Helper()
	out := a.stopHub(m.HubPID, "--all")
	a.relay.drain()
	a.relay.closeStdin()
	a.relay.reap()
	a.relay.requireExit(0)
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
	p := startOps(a.t, a.ops, a.f.root, hubRoleArg, "stop", "--all")
	if code := p.wait(a.t); code != 0 {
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
	dockerRm(a.t, a.f.docker, name)
	waitFor(a.t, "the end of the container "+name, func() bool { return !a.containerRuns(name) })
}

// dockerRm runs `docker rm -f name` through the fake docker d (it succeeds
// also for a name that is not there), and waits for it within hubWait. It
// does not stop the test, so a cleanup can use it: the fake CLI is a process
// of startChildProc (SIGKILL only before its reaping), and its output is
// checked for race reports.
func dockerRm(t *testing.T, d *fakedocker.Fake, name string) {
	t.Helper()
	// The working directory does not matter to the fake; "/" is there also
	// in a cleanup.
	p := startChildProc(t, d.Env([]string{"PATH=/usr/bin:/bin"}), "/", d.Path(), "rm", "-f", name)
	code, ok := waitChild(t, p, "docker rm -f "+name)
	if !ok {
		return
	}
	if code != 0 {
		t.Errorf("docker rm -f %s = %d; stdout %q, stderr %q", name, code, p.stdout.String(), p.stderr.String())
	}
	raceexit.RequireNoReport(t, "stdout of docker rm -f", p.stdout.String())
}

// waitChild reaps p and waits for it within hubWait: its exit code, and
// false (with an error of the test) when it did not end. It sends no signal.
func waitChild(t *testing.T, p *opsProc, what string) (int, bool) {
	t.Helper()
	p.reap()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode(), true
	case <-time.After(hubWait):
		t.Errorf("%s did not end within %s", what, hubWait)
		return 0, false
	}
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
	up := state.MetaUpstream{State: "running"}
	switch a.kind {
	case config.KindExec:
		u.otherHold = t.TempDir()
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		u.other = startChildProc(t, []string{"PATH=/usr/bin:/bin", raceexit.Name + "=" + raceexit.Value}, t.TempDir(), exe, fakeupstream.HoldLockArgs("127.0.0.1", 0, u.otherHold)...)
		// Right after the start (it runs before the cleanup of
		// startChildProc): the upstream ends on its stop file, and is reaped
		// with no signal. It may be asked twice.
		t.Cleanup(func() {
			if err := fakeupstream.RequestStop(u.otherHold); err != nil {
				t.Errorf("the stop file of the other upstream: %v", err)
			}
			waitChild(t, u.other, "the upstream of the other state home")
		})
		up.PID = u.other.cmd.Process.Pid
		waitHoldsLock(t, u.otherHold, up.PID, true)
	case config.KindDocker:
		u.other = startChildProc(t, a.f.docker.Env([]string{"PATH=/usr/bin:/bin"}), t.TempDir(), a.f.docker.Path(),
			"run", "--rm", "--pull=never", "--name", acceptOtherContainer,
			"--label", "mcp-repo-relay.key="+a.dir.Key, "--label", "mcp-repo-relay.server="+relayName,
			"-p", "127.0.0.1::9000", relayDockerImage, "http", "--port", "9000")
		// Right after the start: the container is removed through the fake
		// docker, also one that the CLI makes late, and the CLI, which ends
		// with it, is reaped with no signal.
		t.Cleanup(u.endOtherContainer)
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
	u.fg = u.startForeground(&boundHub{hubSetup: s})
	return u
}

// endOtherContainer ends the docker run CLI of the other state home and its
// container from their own side, within one hubWait: it reaps the CLI (no
// signal from then on), and until the CLI has ended, removes the container
// with `docker rm -f` whenever the fake docker shows it, also one that the
// CLI makes only now. Once the CLI has ended, a container still there is
// removed too. It may be called again.
func (u *unrelated) endOtherContainer() {
	a := u.a
	t := a.t
	t.Helper()
	u.other.reap()
	deadline := time.After(hubWait)
	for ended := false; !ended; {
		if a.containerRuns(acceptOtherContainer) {
			dockerRm(t, a.f.docker, acceptOtherContainer)
		}
		select {
		case <-u.other.done:
			ended = true
		case <-deadline:
			t.Errorf("the docker run CLI of the other state home did not end within %s; it is left running", hubWait)
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	if a.containerRuns(acceptOtherContainer) {
		dockerRm(t, a.f.docker, acceptOtherContainer)
	}
	if a.containerRuns(acceptOtherContainer) {
		t.Errorf("the container %q of the other state home is still there", acceptOtherContainer)
	}
}

// startForeground is startReadyUnreaped of b, with a cleanup registered
// right after each start, before the wait for ready: it writes the stop file
// of the upstream (the hub then ends with it), and reaps the hub with no
// signal. It runs before the cleanup of startUnreaped, which then sends no
// signal either.
func (u *unrelated) startForeground(b *boundHub) *unreapedHub {
	t := u.a.t
	t.Helper()
	for attempt := 1; ; attempt++ {
		p := b.startUnreaped()
		t.Cleanup(func() { u.endForeground(p) })
		client := unixClient(p.sock)
		deadline := time.Now().Add(readyWait)
		for time.Now().Before(deadline) {
			if resp, err := client.Get("http://hub" + hub.HealthPath); err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					client.CloseIdleConnections()
					return p
				}
			}
			if strings.Contains(p.stderr.String(), errorPrefix) {
				break // the hub ends by itself
			}
			time.Sleep(50 * time.Millisecond)
		}
		client.CloseIdleConnections()
		if !strings.Contains(p.stderr.String(), errorPrefix) {
			// Not ready in time, and no error: the cleanup registered above
			// ends it (the stop file, then the reaping).
			t.Fatalf("the foreground hub was not ready within %s; stderr:\n%s", readyWait, p.stderr.String())
		}
		// The hub ends by itself. Not the stop file here: it would stop the
		// upstream of the next attempt too.
		code, ok := reapHub(t, p)
		if !ok {
			t.FailNow()
		}
		if attempt < portAttempts && code == ExitStartFailed && strings.Contains(p.stderr.String(), "address already in use") {
			t.Logf("the port of the upstream was taken; starting the hub again")
			continue
		}
		t.Fatalf("the hub ended with %d before it was ready; stderr:\n%s", code, p.stderr.String())
	}
}

// endForeground ends the foreground hub p from its own side: the stop file
// of its upstream (the hub then ends with ExitUpstreamExited), and a reaping
// with no signal, within hubWait. It may be called again.
func (u *unrelated) endForeground(p *unreapedHub) (int, bool) {
	t := u.a.t
	t.Helper()
	if err := os.WriteFile(u.fgStop, nil, 0o600); err != nil {
		t.Errorf("the stop file of the foreground hub's upstream: %v", err)
	}
	return reapHub(t, p)
}

// reapHub reaps p and waits for it within hubWait: its exit code, and false
// (with an error of the test) when it did not end. It sends no signal.
func reapHub(t *testing.T, p *unreapedHub) (int, bool) {
	t.Helper()
	p.reap()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode(), true
	case <-time.After(hubWait):
		t.Errorf("the hub %d did not end within %s", p.cmd.Process.Pid, hubWait)
		return 0, false
	}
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
	if h, status, err := sockHealth(u.fgSock); err != nil || status != http.StatusOK || h.Status != "ok" || h.PID != u.fg.cmd.Process.Pid {
		a.t.Errorf("%s: the foreground hub answers health %d %+v (%v), want 200, ok with the pid %d; stderr:\n%s", when, status, h, err, u.fg.cmd.Process.Pid, u.fg.stderr.String())
	}
}

// sockHealth reads the health of the hub on sock: the answer and its HTTP
// status.
func sockHealth(sock string) (hub.Health, int, error) {
	client := unixClient(sock)
	defer client.CloseIdleConnections()
	client.Timeout = 2 * time.Second
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		return hub.Health{}, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	var h hub.Health
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		return hub.Health{}, resp.StatusCode, err
	}
	return h, resp.StatusCode, nil
}

// end ends the unrelated things from their own side: the foreground hub's
// upstream on its stop file (the hub then ends with 3), the other upstream on
// the stop file of -hold-lock, the other container by `docker rm -f` through
// the fake docker. Each process that the test started is reaped once.
func (u *unrelated) end() {
	a := u.a
	a.t.Helper()
	if code, ok := u.endForeground(u.fg); ok && code != ExitUpstreamExited {
		a.t.Errorf("the foreground hub ended with %d, want %d; stderr:\n%s", code, ExitUpstreamExited, u.fg.stderr.String())
	}
	switch a.kind {
	case config.KindExec:
		if err := fakeupstream.RequestStop(u.otherHold); err != nil {
			a.t.Fatal(err)
		}
		if code, ok := waitChild(a.t, u.other, "the upstream of the other state home"); ok && code != 0 {
			a.t.Errorf("the upstream of the other state home ended with %d, want 0", code)
		}
	case config.KindDocker:
		// The CLI ends as its container did (by SIGKILL; docs/test-doubles.md
		// §6.5): its exit code is not looked at.
		u.endOtherContainer()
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
			a := newAcceptance(t, kind, homeShort)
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
				return ok && status == http.StatusOK && h.Status == "ok" && h.PID == m.HubPID && h.Activity != nil && h.Activity.InFlight == 0
			})
			if n := logLines(t, a.dir.LogPath(), acceptIdleLine); n != 0 {
				t.Fatalf("hub.log has the line of the idle end %d times before the tick", n)
			}
			writeTick(t, filepath.Join(a.clockDir, strconv.Itoa(m.HubPID)), 1, acceptIdleTimeout)

			a.requireStoppedRecord(m)
			// Before the next hub starts: the line is the ended hub's.
			if n := logLines(t, a.dir.LogPath(), acceptIdleLine); n != 1 {
				t.Errorf("hub.log has the line %q (after its time) %d times, want once", acceptIdleLine, n)
			}
			u.require("after the idle end")

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after the idle end has the pid %d of the one that ended", next.HubPID)
			}
			// The hub serves before it writes its ready line (§8): the line
			// may come just after the answer.
			waitFor(t, "the ready line of the new hub in hub.log", func() bool { return readyLines(a.dir) == 2 })
			u.require("after the new hub")
			a.finish(next)
			u.require("after the new hub was stopped")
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
			a := newAcceptance(t, kind, homeShort)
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
			if kind == config.KindDocker {
				// What the killed hub leaves is removed through the fake docker
				// also when the test fails before its end (an exec upstream ends
				// on the stop file of holdDir; see newAcceptance).
				t.Cleanup(func() { dockerRm(t, a.f.docker, m.Upstream.Container) })
			}
			waitFor(t, "the lock after the kill", func() bool { return a.f.lockFree(a.dir) })
			if _, err := os.Stat(filepath.Join(a.exitDir, strconv.Itoa(m.HubPID)+".exit")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the killed hub wrote its exit file (Stat: %v): it was not killed", err)
			}
			if got := readMeta(t, a.dir); *got != *m {
				t.Errorf("meta.json after the kill = %+v, want it as the hub left it (%+v)", got, m)
			}
			a.requireRunning(m, "after the kill")
			before := readLog(t, a.dir.LogPath())
			if lines := warnLines(before); len(lines) != 0 {
				t.Fatalf("hub.log has the warning of an earlier hub before the next hub: %q", lines)
			}

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after the kill has the pid %d of the killed one", next.HubPID)
			}
			want := state.Leftover{HubPID: m.HubPID, Started: m.Started, Name: relayName, Kind: string(kind), Upstream: m.Upstream}
			if l := readLeftovers(t, a.dir); l == nil || len(l.Entries) != 1 || l.Entries[0] != want || l.Dropped != 0 {
				t.Errorf("leftovers = %+v, want the one entry %+v", l, want)
			}
			// The hub serves before it writes its ready line (§8): hub.log is
			// read, and later sized for ps and doctor, once the new hub's
			// ready line is in what it added.
			waitFor(t, "the ready line of the new hub in hub.log", func() bool { return readyLines(a.dir) == 2 })
			log := readLog(t, a.dir.LogPath())
			if !strings.HasPrefix(log, before) {
				t.Fatal("hub.log after the next hub does not begin with hub.log before it")
			}
			added := log[len(before):]
			if n := strings.Count(added, `msg="hub is ready"`); n != 1 {
				t.Fatalf("the new hub added %d ready lines to hub.log, want 1", n)
			}
			// The warning is in what the next hub added, once, and nowhere else.
			requireWarn(t, added, 1, 0)
			requireWarn(t, log, 1, 0)

			left := a.leftText(m)
			leftoversPath := strconv.Quote(filepath.Join(a.dir.Path, "leftovers"))
			psLeft, doctorLeft := left, left
			if kind == config.KindDocker {
				psLeft += "; the container is not checked (doctor checks it)"
				doctorLeft += "; it is the recorded container, on the current Docker; to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used"
			}
			a.requirePS(next, []string{
				"may be left (from leftovers): " + psLeft,
				"once what may be left is dealt with, and no session uses the server, remove " + leftoversPath,
			})
			doctorWarn := []string{
				"may be left (from leftovers): " + doctorLeft,
				"once what may be left is dealt with, and no session uses the server, remove " + leftoversPath,
			}
			if kind == config.KindDocker {
				doctorWarn = append(doctorWarn, "the container "+strconv.Quote(acceptOtherContainer)+" is not in the records (it may be of a hub of another state home, or of a hub started by hand)")
			}
			a.requireDoctor(doctorWarn)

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
//
// For docker, "the docker CLI pid exists" is what this fake docker shows: its
// CLI ignores SIGPIPE and waits until its container ends (docs/test-doubles.md
// §6), so it outlives the killed hub. It says nothing of what the real
// `docker run` CLI does when only the hub is killed (T30; to be seen by hand
// in M4): with the real one, the text may say that the pid does not exist.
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

// fileSize returns the size of the file at path in bytes.
func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// acceptSize is a size of n bytes as ps and doctor write it (§7.2): bytes
// below 1 KiB, KiB with one decimal below 1 MiB.
func acceptSize(t *testing.T, n int64) string {
	t.Helper()
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	if n >= 1024*1024 {
		t.Fatalf("hub.log has %d bytes; the expected text knows only B and KiB", n)
	}
	return fmt.Sprintf("%.1fKiB", float64(n)/1024)
}

// stableRun runs run, and checks that hub.log has the same number of bytes
// before and after it: the size in the expected output of ps and doctor,
// made from that number, is the one they saw. The caller has waited for the
// ready line of the hub (it may come after the hub's first answer).
func (a *acceptance) stableRun(what string, run func()) string {
	a.t.Helper()
	n := fileSize(a.t, a.dir.LogPath())
	run()
	if after := fileSize(a.t, a.dir.LogPath()); after != n {
		a.t.Fatalf("hub.log changed from %d to %d bytes while %s ran", n, after, what)
	}
	return acceptSize(a.t, n)
}

// requirePS runs ps as main runs it, and compares all of its stdout with the
// table of §7.2, filled with the values of the fixture: the header, the one
// row of the hub of m (the key, the repo, the server, running, its start,
// the last request of its health, its upstream, the size of hub.log), and
// the notes under it, each indented by two spaces. Its stderr is empty and
// its exit code 0.
func (a *acceptance) requirePS(m *state.Meta, notes []string) {
	a.t.Helper()
	h, status, ok := dirHealth(a.dir)
	if !ok || status != http.StatusOK || h.PID != m.HubPID || h.Activity == nil {
		a.t.Fatalf("health of the hub %d before ps: %d %+v (answered: %v)", m.HubPID, status, h, ok)
	}
	// ps runs after requests through the relay: the hub had one.
	at, err := time.Parse(time.RFC3339Nano, h.Activity.LastRequest)
	if err != nil {
		a.t.Fatalf("last_request of health = %q, want the time of the last request: %v", h.Activity.LastRequest, err)
	}
	last := at.UTC().Format(time.RFC3339)
	var p *opsProc
	var code int
	size := a.stableRun("ps", func() {
		p = startOps(a.t, a.ops, a.t.TempDir(), hubRoleArg, "ps")
		code = p.wait(a.t)
	})
	upstream := fmt.Sprintf("exec pid=%d", m.Upstream.PID)
	if a.kind == config.KindDocker {
		upstream = fmt.Sprintf("docker %q", m.Upstream.Container)
	}
	rows := [][]string{
		{"KEY", "REPO", "SERVER", "STATE", "STARTED", "LAST REQUEST", "UPSTREAM", "LOG"},
		{a.dir.Key, strconv.Quote(a.f.root), relayName, "running", m.Started.UTC().Format(time.RFC3339), last, upstream, size},
	}
	// Each column is as wide as its widest cell, two spaces apart; the last
	// cell is not padded.
	widths := make([]int, len(rows[0]))
	for _, cells := range rows {
		for i, c := range cells {
			widths[i] = max(widths[i], len(c))
		}
	}
	var want strings.Builder
	for _, cells := range rows {
		for i, c := range cells {
			want.WriteString(c)
			if i < len(cells)-1 {
				want.WriteString(strings.Repeat(" ", widths[i]-len(c)+2))
			}
		}
		want.WriteString("\n")
	}
	for _, n := range notes {
		want.WriteString("  " + n + "\n")
	}
	if out := p.stdout.String(); out != want.String() {
		a.t.Errorf("ps wrote\n%s\nwant\n%s", out, want.String())
	}
	if errOut := p.stderr.String(); errOut != "" || code != 0 {
		a.t.Errorf("ps = %d, stderr %q; want 0 and nothing on stderr", code, errOut)
	}
}

// requireDoctor runs doctor as main runs it, in the repo, and compares all
// of its stdout with the checks of §7.5 for the fixture, filled with its
// values, where the hub of the key runs on hub.sock and warns are the
// warnings of its records, in order. Its stderr is empty and its exit code 0.
// Nothing in it is an error, and nothing tells to remove a container.
func (a *acceptance) requireDoctor(warns []string) {
	a.t.Helper()
	limit := maxSocketPath() // the test's own value, not the product's
	sock := filepath.Join(a.dir.Path, "hub.sock")
	if len(sock) > limit {
		a.t.Fatalf("hub.sock (%d bytes) is over the limit of %d bytes: the expected text is that of a short state home", len(sock), limit)
	}
	var p *opsProc
	var code int
	size := a.stableRun("doctor", func() {
		p = startOps(a.t, a.ops, a.f.root, hubRoleArg, "doctor")
		code = p.wait(a.t)
	})
	who := "hub of key " + a.dir.Key + " (server " + relayName + "): "
	want := []string{"ok    git: " + strconv.Quote(a.f.git.Path())}
	if a.kind == config.KindDocker {
		want = append(want, "ok    docker: "+strconv.Quote(a.f.docker.Path()))
	} else {
		want = append(want, "ok    docker: not found in PATH (no server here needs it)")
	}
	want = append(want,
		"ok    op: "+strconv.Quote(a.f.op.Path()),
		"ok    config "+relayName+": "+strconv.Quote(a.f.configPath(a.f.root)),
	)
	if a.kind == config.KindDocker {
		want = append(want, "ok    upstream "+relayName+": the image "+strconv.Quote(relayDockerImage)+" is present")
	} else {
		want = append(want, "ok    upstream "+relayName+": command "+strconv.Quote(a.f.exe))
	}
	want = append(want,
		"ok    state home "+strconv.Quote(a.f.stateHome),
		"ok    state directory "+relayName+": "+strconv.Quote(a.dir.Path),
		fmt.Sprintf("ok    socket %s: %q fits (%d of %d bytes)", relayName, sock, len(sock), limit),
		"ok    "+who+"running",
	)
	for _, w := range warns {
		want = append(want, "warn  "+who+w)
	}
	want = append(want, "ok    "+who+"hub.log is "+size)
	if a.kind == config.KindExec {
		want = append(want, "ok    owner check: it works")
	}
	wantText := strings.Join(want, "\n") + "\n"
	if out := p.stdout.String(); out != wantText {
		a.t.Errorf("doctor wrote\n%s\nwant\n%s", out, wantText)
	}
	if errOut := p.stderr.String(); errOut != "" || code != 0 {
		a.t.Errorf("doctor = %d, stderr %q; want 0 and nothing on stderr", code, errOut)
	}
}

// requireFallbackSocket checks that the hub of the state directory listens
// on the fallback socket below the fixture's TMPDIR (§4.4): hub.sock of the
// state directory is over the limit, it is not there, and the socket that
// the relay and the hub use is <TMPDIR>/mcp-repo-relay-<uid>/<16>.sock.
func (a *acceptance) requireFallbackSocket() {
	a.t.Helper()
	limit := maxSocketPath() // the test's own value, not the product's
	direct := filepath.Join(a.dir.Path, "hub.sock")
	if len(direct) <= limit {
		a.t.Fatalf("hub.sock of the state directory has %d bytes, within the limit of %d: the fallback is not used", len(direct), limit)
	}
	if _, err := os.Lstat(direct); !errors.Is(err, fs.ErrNotExist) {
		a.t.Errorf("hub.sock of the state directory is there (Lstat: %v)", err)
	}
	dir, base := filepath.Split(a.sock)
	wantDir := filepath.Join(a.f.tmpDir, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid())) + string(filepath.Separator)
	if dir != wantDir || len(base) != 16+len(".sock") || !strings.HasSuffix(base, ".sock") {
		a.t.Fatalf("the socket of the hub is %q, want the fallback <%s><16>.sock", a.sock, wantDir)
	}
	if info, err := os.Lstat(a.sock); err != nil || info.Mode().Type() != fs.ModeSocket {
		a.t.Fatalf("the fallback socket %q is not a socket (Lstat: %v)", a.sock, err)
	}
}

// TestAcceptStop: stop asks the hub that a relay started to stop (the hub is
// bound to its state directory, on its socket; the state home is long, so
// that the socket is the fallback below TMPDIR, on Linux and macOS). stop says that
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
			a := newAcceptance(t, kind, homeLong)
			u := a.placeUnrelated()
			a.startRelay()
			m := a.running()
			a.requireRunning(m, "before stop")
			a.requireFallbackSocket()

			// stop of the servers of the repo (it runs the fake git).
			if out, want := a.stopHub(m.HubPID), a.stoppedLine(m.HubPID); out != want {
				t.Errorf("stop wrote %q, want %q", out, want)
			}
			a.requireStoppedRecord(m)
			if n := logLines(t, a.dir.LogPath(), acceptStopLine); n != 1 {
				t.Errorf("hub.log has the line %q (after its time) %d times, want once", acceptStopLine, n)
			}
			log := readLog(t, a.dir.LogPath())
			for _, msg := range []string{acceptSignalMsg, acceptSecondSignalMsg} {
				if n := strings.Count(log, msg); n != 0 {
					t.Errorf("hub.log has %s: the hub got a signal", msg)
				}
			}
			u.require("after stop")

			a.ping()
			next := a.running()
			if next.HubPID == m.HubPID {
				t.Errorf("the hub after stop has the pid %d of the stopped one", next.HubPID)
			}
			a.requireFallbackSocket()
			u.require("after the new hub")
			a.finish(next)
			u.require("after the new hub was stopped")
			u.end()
		})
	}
}
