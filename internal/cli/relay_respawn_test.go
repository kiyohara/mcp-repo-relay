package cli

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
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
// relay then ends with 3, with want on stderr.
func requireLost(t *testing.T, p *relayProc, id int, want ...string) {
	t.Helper()
	if code, reason := errorOf(t, p.call(id, "tools/list", map[string]any{})); code != -32603 || reason != "hub_unavailable" {
		t.Errorf("tools/list after the end of the hub: code %d, reason %q; want -32603, hub_unavailable", code, reason)
	}
	p.requireExit(ExitRelayLost)
	for _, text := range want {
		if !strings.Contains(p.stderr.String(), text) {
			t.Errorf("stderr of the relay does not have %q:\n%s", text, p.stderr.String())
		}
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

			// The limit: both relays stop.
			f.endHub(dir)
			hint := []string{"reached the limit of 1 starts", dir.LogPath(), filepath.Join(dir.Path, respawnsName)}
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
// (respawnWindow): with a window of one hour and a limit of 1, a respawn 20
// minutes ago (outside the default window of 10 minutes) stops the next one.
func TestRelayRespawnWindow(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	dir := f.dir(f.root)
	record := []byte(time.Now().Add(-20*time.Minute).UTC().Format(time.RFC3339Nano) + "\n")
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

// TestRelayStoppedNotVerified: the mark (iii) of §8. When the hub wrote the
// fixed ERROR line of a hub that stopped its upstream because its port could
// not be verified (msgStoppedNotVerified, the line that TestHubNotVerified
// sees the real hub write) and ended, the relay does not start it again: the
// request gets the error of §7.4, the relay ends with 3, nothing is recorded,
// and op is not asked again. The limit is not reached. The test writes the
// line to hub.log after the hub has ended (a hub of the tests cannot be made
// to write it in the cli).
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
