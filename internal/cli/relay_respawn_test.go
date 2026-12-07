package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the respawn of the hub while relays run (docs/design/m2-relay.md
// §8, §12.1 "運転中に hub が終わる" and "起動し直しの上限と口 (iii)"). The
// success with the limit of production is TestRelayLostHub (relay_test.go).
// The session and the second call of D8 are tested in internal/relay: the
// fake upstream gives no session (§12.1).

const (
	// relayRespawnWindowEnv sets respawnWindow in the relay role (a Go
	// duration), and relayMaxRespawnsEnv sets maxRespawns (a number).
	relayRespawnWindowEnv = "CLI_TEST_RELAY_RESPAWN_WINDOW"
	relayMaxRespawnsEnv   = "CLI_TEST_RELAY_MAX_RESPAWNS"
	// respawnsName is the record of respawns in a state directory
	// (internal/state).
	respawnsName = "respawns"
)

// endHub ends the hub of dir while relays use it: SIGTERM to the pid in the
// health of a usable hub of the key, read right before, and a wait until the
// lock is free, that is, until the hub has ended. A relay does not watch its
// hub (§8): it finds out with its next request.
func (f *relayFixture) endHub(dir *state.Dir) {
	f.t.Helper()
	pid := healthPID(dir)
	if pid <= 0 {
		f.t.Fatal("no usable hub to end")
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		f.t.Fatal(err)
	}
	waitFor(f.t, "the end of the hub", func() bool { return f.lockFree(dir) })
}

// respawnRecord returns the record of respawns of dir, nil without one.
func respawnRecord(t *testing.T, dir *state.Dir) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir.Path, respawnsName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// respawnLines returns the lines of the record of respawns of dir.
func respawnLines(t *testing.T, dir *state.Dir) []string {
	t.Helper()
	var lines []string
	for line := range strings.Lines(string(respawnRecord(t, dir))) {
		lines = append(lines, line)
	}
	return lines
}

// appendHubLog appends lines to hub.log of dir, as a hub that has ended
// would have written them last.
func appendHubLog(t *testing.T, dir *state.Dir, lines ...string) {
	t.Helper()
	file, err := os.OpenFile(dir.LogPath(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		if _, err := file.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// requireLost checks that the request with id gets the error of §7.4 that a
// relay without a session writes when it cannot reach a hub, and that the
// relay then ends with 3, with one line on stderr that starts with the
// prefix of the cli and has the parts of want in this order.
func requireLost(t *testing.T, p *relayProc, id int, want ...string) {
	t.Helper()
	if code, reason := errorOf(t, p.call(id, "tools/list", map[string]any{})); code != -32603 || reason != "hub_unavailable" {
		t.Errorf("tools/list after the end of the hub: code %d, reason %q; want -32603, hub_unavailable", code, reason)
	}
	p.requireExit(ExitRelayLost)
	if !hasLine(p.stderr.String(), errorPrefix, want...) {
		t.Errorf("stderr of the relay has no line that starts with %q and has %q in this order:\n%s", errorPrefix, want, p.stderr.String())
	}
}

// hasLine reports whether a line of text starts with prefix and has parts
// after it, in this order.
func hasLine(text, prefix string, parts ...string) bool {
	for line := range strings.Lines(text) {
		rest, ok := strings.CutPrefix(line, prefix)
		for _, part := range parts {
			if !ok {
				break
			}
			_, rest, ok = strings.Cut(rest, part)
		}
		if ok {
			return true
		}
	}
	return false
}

// lineUpstreamExited is the line of hub.log of a hub whose upstream exited
// while it ran: the path of exit code 3 (internal/hub, Run).
const lineUpstreamExited = `level=ERROR msg="the upstream exited while the hub was running"` + "\n"

// endUpstream ends the upstream of the hub of dir while relays use it, so
// that the hub ends with exit code 3 (§12.1 "運転中に hub が終わる"): exec
// through stopFile (fixtureOptions.stopFile), docker through `docker stop`
// of the fake docker. It waits until the lock is free, that is, until the
// hub has ended, and checks in hub.log that it ended because its upstream
// exited, with nothing left behind: what makes the hub subcommand exit with
// 3 (ExitUpstreamExited). Then it removes stopFile, so that the upstream of
// the next hub lives on. A relay does not watch its hub (§8): it finds out
// with its next request.
func (f *relayFixture) endUpstream(dir *state.Dir, stopFile string) {
	f.t.Helper()
	if healthPID(dir) <= 0 {
		f.t.Fatal("no usable hub whose upstream to end")
	}
	before := countIn(dir.LogPath(), lineUpstreamExited)
	switch f.kind {
	case config.KindExec:
		if stopFile == "" {
			f.t.Fatal("an exec upstream is ended through the stop file")
		}
		if err := os.WriteFile(stopFile, nil, 0o600); err != nil {
			f.t.Fatal(err)
		}
	case config.KindDocker:
		containers := f.docker.Containers()
		if len(containers) != 1 {
			f.t.Fatalf("%d containers are running, want 1", len(containers))
		}
		// The fake's own `docker stop`, by its path: it ends the container
		// (and with it `docker run`) once it has checked its lock.
		cmd := exec.Command(f.docker.Path(), "stop", containers[0].Name)
		cmd.Env = f.docker.Env([]string{"PATH=/usr/bin:/bin"})
		if out, err := cmd.CombinedOutput(); err != nil {
			f.t.Fatalf("docker stop of the fake: %v\n%s", err, out)
		}
	default:
		f.t.Fatalf("unknown kind %q", f.kind)
	}
	waitFor(f.t, "the end of the hub", func() bool { return f.lockFree(dir) })
	if stopFile != "" {
		if err := os.Remove(stopFile); err != nil {
			f.t.Fatal(err)
		}
	}
	if got := countIn(dir.LogPath(), lineUpstreamExited); got != before+1 {
		f.t.Errorf("hub.log has %d lines %q, want %d", got, lineUpstreamExited, before+1)
	}
	if countIn(dir.LogPath(), "upstream cleanup failed") > 0 {
		f.t.Error("hub.log says that the upstream may be left running")
	}
}

// requireOpReads checks the number of calls of op read.
func (f *relayFixture) requireOpReads(n int) {
	f.t.Helper()
	if got := len(f.op.ReadCalls()); got != n {
		f.t.Errorf("op read was called %d times, want %d", got, n)
	}
}

// TestRelayRespawnLimit: with a limit of 1 in the window (§12.1), one respawn
// is allowed; after the hub that it started ended too, neither relay of the
// key starts it again: the next request of each gets the error of §7.4, and
// each ends with 3, with the hint of §8 on stderr (hub.log and the record to
// remove). The record stays as it was. The first start of a new relay is not
// counted, also at the limit; once its hub ends, that relay stops as well.
func TestRelayRespawnLimit(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, kind, fixtureOptions{})
			dir := f.dir(f.root)
			env := f.env(relayMaxRespawnsEnv + "=1")
			a := f.start(relayStart{env: env})
			b := f.start(relayStart{env: env})
			for _, p := range []*relayProc{a, b} {
				result(t, p.call(1, "initialize", initializeParams("2025-11-25")))
			}

			// One respawn, within the limit.
			f.endHub(dir)
			result(t, a.call(2, "tools/list", map[string]any{}))
			record := respawnRecord(t, dir)
			if n := len(respawnLines(t, dir)); n != 1 {
				t.Fatalf("the record of respawns has %d lines, want 1", n)
			}

			// The limit: both relays stop, with the hint of §8 in one line:
			// hub.log, and how to count again.
			f.endHub(dir)
			hint := []string{
				"reached the limit of 1 starts",
				"see " + strconv.Quote(dir.LogPath()),
				"to count again, remove " + strconv.Quote(filepath.Join(dir.Path, respawnsName)),
			}
			requireLost(t, a, 3, hint...)
			requireLost(t, b, 2, hint...)
			f.requireOpReads(2)
			if got := respawnRecord(t, dir); !bytes.Equal(got, record) {
				t.Errorf("the record of respawns changed at the limit: %q, before %q", got, record)
			}
			f.requireUpstreamStarts(dir, 2)

			// A new relay: its first start goes through, and is not recorded.
			c := f.start(relayStart{env: env})
			result(t, c.call(1, "initialize", initializeParams("2025-11-25")))
			f.requireOpReads(3)
			f.endHub(dir)
			requireLost(t, c, 2, hint...)
			f.requireOpReads(3)
			if got := respawnRecord(t, dir); !bytes.Equal(got, record) {
				t.Errorf("the record of respawns changed: %q, before %q", got, record)
			}
			f.requireUpstreamStarts(dir, 3)
		})
	}
}

// TestRelayRespawnWindow: the window of the limit comes from the relay role
// (respawnWindow): with a window of one hour and a limit of 1, a line of the
// record that is no time (counted in any window, whatever the clock says)
// stops the next respawn, and the hint names the window of one hour. That a
// time 20 minutes ago is in a window of one hour, and not in the default one,
// internal/relay tests with a clock of its own (TestRespawnGate).
func TestRelayRespawnWindow(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	dir := f.dir(f.root)
	record := []byte("not a time\n")
	if err := os.WriteFile(filepath.Join(dir.Path, respawnsName), record, 0o600); err != nil {
		t.Fatal(err)
	}
	p := f.start(relayStart{env: f.env(relayRespawnWindowEnv+"=1h", relayMaxRespawnsEnv+"=1")})
	result(t, p.call(1, "initialize", initializeParams("2025-11-25")))
	f.endHub(dir)
	requireLost(t, p, 2, "reached the limit of 1 starts within 1h0m0s")
	f.requireOpReads(1)
	if got := respawnRecord(t, dir); !bytes.Equal(got, record) {
		t.Errorf("the record of respawns changed: %q, before %q", got, record)
	}
}

// TestRelayStoppedNotVerified: the mark (iii) of §8, with lines that the test
// writes to hub.log after the hub has ended. When the last line is the fixed
// ERROR line of a hub that stopped its upstream because its port could not be
// verified (msgStoppedNotVerified), the relay does not start the hub again:
// the request gets the error of §7.4, the relay ends with 3, nothing is
// recorded, and op is not asked again. The limit is not reached. That the
// real hub writes the line so that the relay finds it is
// TestRelayNotVerifiedHub (exec: the owner check is only for exec, D55).
//
// A new relay then starts a hub (a first start does not look at the mark),
// which ends too: the mark is before the ready line of that hub now, and the
// lines of the upstream's output that quote the fixed line, or the fixed line
// without its time or with more after it, are no mark: the hub is started
// again.
func TestRelayStoppedNotVerified(t *testing.T) {
	t.Parallel()
	for _, kind := range relayKinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, kind, fixtureOptions{})
			dir := f.dir(f.root)
			a := f.start(relayStart{})
			result(t, a.call(1, "initialize", initializeParams("2025-11-25")))
			f.endHub(dir)
			stamp := "time=" + time.Now().Format(time.RFC3339Nano) + " "
			fixed := strings.TrimSuffix(msgStoppedNotVerified, "\n")
			appendHubLog(t, dir, stamp+fixed)
			requireLost(t, a, 2, "could not be verified", dir.LogPath())
			f.requireOpReads(1)
			if record := respawnRecord(t, dir); record != nil {
				t.Errorf("a record of respawns was written: %q", record)
			}
			f.requireUpstreamStarts(dir, 1)

			b := f.start(relayStart{})
			result(t, b.call(1, "initialize", initializeParams("2025-11-25")))
			f.requireOpReads(2)
			f.endHub(dir)
			// The output of an upstream, as the hub writes it (a text handler
			// of slog, msg "upstream output" and the attribute line).
			var quoted bytes.Buffer
			slog.New(slog.NewTextHandler(&quoted, nil)).Info("upstream output", "line", stamp+fixed)
			appendHubLog(t, dir, strings.TrimSuffix(quoted.String(), "\n"), fixed, stamp+fixed+" pid=1")
			result(t, b.call(2, "tools/list", map[string]any{}))
			f.requireOpReads(3)
			if n := len(respawnLines(t, dir)); n != 1 {
				t.Errorf("the record of respawns has %d lines, want 1", n)
			}
			b.closeStdin()
			b.requireExit(ExitOK)
			f.requireUpstreamStarts(dir, 3)
		})
	}
}

// TestRelayRespawnShared: two relays of the key lose their hub at the same
// time; the hub is started again once, through the lock, and recorded once:
// the other relay uses that hub.
func TestRelayRespawnShared(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	dir := f.dir(f.root)
	relays := []*relayProc{f.start(relayStart{}), f.start(relayStart{})}
	for _, p := range relays {
		result(t, p.call(1, "initialize", initializeParams("2025-11-25")))
	}
	f.endHub(dir)
	for _, p := range relays {
		p.request(2, "tools/list", map[string]any{})
	}
	for i, p := range relays {
		if res := result(t, p.answer(2)); res == nil {
			t.Errorf("relay %d: no result", i)
		}
	}
	f.requireOpReads(2)
	if n := len(respawnLines(t, dir)); n != 1 {
		t.Errorf("the record of respawns has %d lines, want 1", n)
	}
	for i, p := range relays {
		p.closeStdin()
		if code := p.wait(); code != ExitOK {
			t.Errorf("relay %d: exit code %d, want %d; stderr:\n%s", i, code, ExitOK, p.stderr.String())
		}
	}
	f.requireUpstreamStarts(dir, 2)
}

// relayNotVerifiedConfig is an exec upstream that closes its listener once
// the file @GATE@ exists, and lives on (cli-test-upstream -close-after; R3 of
// docs/design/m2-owner-check.md §8.3): the owner check of the next dial of
// its hub fails. It writes its pid to @PID@, stops once @STOP@ exists, and
// writes @STOPPED@ last when it stops on a signal. The token comes from the op
// mock.
const relayNotVerifiedConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["` + upstreamRoleArg + `", "-port", "${port}", "-lifetime", "10m", "-close-after", @GATE@, "-pidfile", @PID@, "-stop-file", @STOP@, "-stopped-file", @STOPPED@]
ready_path = "` + upstreamReadyPath + `"
ready_timeout = "20s"

[secrets]
TOKEN = "` + relayTokenRef + `"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"

[inject.env]
` + raceexit.Name + ` = "` + raceexit.Value + `"
`

// TestRelayNotVerifiedHub: the mark (iii) of §8 as the real hub writes it. A
// relay starts the hub, and the upstream closes its listener. The first
// request of the relay makes the hub dial the upstream, which fails the owner
// check: the hub answers 502 upstream_not_verified (the request gets the
// error hub_error, §7.4), stops its upstream, writes its fixed ERROR line and
// ends. Once the hub has ended, the next request of the relay finds no hub,
// and the relay does not start it again: the request gets the error of §7.4,
// and the relay ends with 3, with the hint on stderr; op is not asked again,
// and nothing is recorded. The relay has no session (the upstream is no MCP
// server), so the mark, not the session, refuses. The hub writes the same
// fixed line when it could not confirm that its upstream stopped (and ends
// with 4), so the test checks that the upstream is gone, and that hub.log has
// no failed cleanup.
func TestRelayNotVerifiedHub(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	files := t.TempDir()
	gate := filepath.Join(files, "close")
	pidFile := filepath.Join(files, "pid")
	stopFile := filepath.Join(files, "stop")
	stoppedFile := filepath.Join(files, "stopped")
	f.writeConfig(f.root, strings.NewReplacer(
		"@EXE@", strconv.Quote(f.exe), "@GATE@", strconv.Quote(gate),
		"@PID@", strconv.Quote(pidFile), "@STOP@", strconv.Quote(stopFile),
		"@STOPPED@", strconv.Quote(stoppedFile),
	).Replace(relayNotVerifiedConfig))
	dir := f.dir(f.root)
	// Before the hub starts, so that it runs on every path (before the hubs
	// are stopped and files is removed: the cleanups run in the reverse
	// order): an upstream that is still there stops through the stop file,
	// and the test waits for its end, which it only looks at. The end is the
	// upstream's own stopped file, or signal 0 finding no process; a process
	// that its hub left behind is not reaped in the dev container (no init),
	// so signal 0 alone could wait for a zombie. Without a pid file the
	// upstream never listened.
	t.Cleanup(func() {
		if err := os.WriteFile(stopFile, nil, 0o600); err != nil {
			t.Error(err)
			return
		}
		ended := func() bool {
			if _, err := os.Stat(stoppedFile); err == nil {
				return true
			}
			pid, ok := upstreamPID(t, pidFile)
			return !ok || processGone(pid)
		}
		deadline := time.Now().Add(relayWait)
		for !ended() {
			if time.Now().After(deadline) {
				t.Errorf("the upstream (pid file %s) did not end within %s of its stop file", pidFile, relayWait)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	p := f.start(relayStart{})
	// The relay starts the hub when it starts (§5.5), before any request.
	// The listener closes only after the hub found its upstream ready.
	waitFor(t, "a usable hub", func() bool { return healthPID(dir) > 0 })
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the upstream to close its listener", func() bool {
		return countIn(dir.LogPath(), upstreamRoleArg+": closed") > 0
	})

	if code, reason := errorOf(t, p.call(1, "tools/list", map[string]any{})); code != -32603 || reason != "hub_error" {
		t.Errorf("tools/list when the check fails: code %d, reason %q; want -32603, hub_error", code, reason)
	}
	waitFor(t, "the end of the hub", func() bool { return f.lockFree(dir) })
	if countIn(dir.LogPath(), "code=upstream_not_verified") != 1 || countIn(dir.LogPath(), msgStoppedNotVerified) != 1 {
		t.Errorf("hub.log has not one failed check and one line ending in %q", msgStoppedNotVerified)
	}
	// The hub stopped its upstream and confirmed it: no failed cleanup (exit
	// code 4), and the process is gone (signal 0 only; the hub reaped it
	// before it ended).
	if countIn(dir.LogPath(), "upstream cleanup failed") > 0 {
		t.Error("hub.log says that the upstream may be left running")
	}
	if pid, ok := upstreamPID(t, pidFile); !ok {
		t.Error("the upstream wrote no pid file")
	} else if !processGone(pid) {
		t.Error("the upstream is still there after its hub ended")
	}

	requireLost(t, p, 2, "could not be verified", "see "+strconv.Quote(dir.LogPath()))
	f.requireOpReads(1)
	if record := respawnRecord(t, dir); record != nil {
		t.Errorf("a record of respawns was written: %q", record)
	}
	if got := len(upstreamStarted.FindAll([]byte(readFile(t, dir.LogPath())), -1)); got != 1 {
		t.Errorf("hub.log has %d starts of an upstream, want 1", got)
	}
}

// upstreamPID returns the process id that the upstream wrote to pidFile
// (-pidfile), and false when there is no such file (the upstream never
// listened).
func upstreamPID(t *testing.T, pidFile string) (int, bool) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil || pid <= 0 {
		t.Fatalf("pid file %s: %q", pidFile, data)
	}
	return pid, true
}

// processGone reports whether signal 0 finds no process with the id pid. It
// sends no other signal. A zombie is still found.
func processGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// readFile returns the content of the file at path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
