package relay

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
)

// Tests of the respawn while running (docs/dev/design/m2-relay/ §8, §13.3
// Q5b): the mark (iii) in hub.log, the gate (respawnGate), and connect as Run
// builds it (newConnect) with the session and the second call of D8. The
// flows through a real hub are the cli's (internal/cli,
// relay_respawn_test.go). Like the tests of the start, those with a state
// directory are not parallel (start_test.go).

const (
	// testTime is the time field of the lines of hub.log in these tests.
	testTime = "time=2026-12-07T07:00:00.000+09:00"
	// testReady is a ready line of the hub, as internal/hub writes it.
	testReady = testTime + ` level=INFO msg="hub is ready" name=srv socket=/tmp/x.sock key=0123456789abcdef`
	// testFixed is the fixed line of the mark (iii).
	testFixed = testTime + ` level=ERROR msg="the upstream was stopped because its port could not be verified"`
)

// writeLog writes lines, each with a line break, to path.
func writeLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(line + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// filler returns an INFO line of exactly n bytes with its line break.
func filler(t *testing.T, n int) string {
	t.Helper()
	head := testTime + ` level=INFO msg="upstream output" line=`
	if n < len(head)+2 {
		t.Fatalf("a filler line of %d bytes is too short", n)
	}
	return head + strings.Repeat("y", n-len(head)-1)
}

// TestStoppedNotVerified: which hub.log has the mark (iii) of §8: a fixed
// line after the last ready line in the range that is read (the last
// markReadLimit bytes, without a line that the range cuts), or in all of
// that range when it has no ready line. Lines of another form, the
// upstream's output that quotes the line among them, are no mark.
func TestStoppedNotVerified(t *testing.T) {
	t.Parallel()
	upstreamOutput := testTime + ` level=INFO msg="upstream output" line="` + strings.ReplaceAll(testFixed, `"`, `\"`) + `"`
	for _, tt := range []struct {
		name  string
		lines []string
		want  bool
	}{
		{"empty", nil, false},
		{"fixed only", []string{testFixed}, true},
		{"after ready", []string{testReady, testFixed}, true},
		{"ready without attributes", []string{testFixed, testTime + ` level=INFO msg="hub is ready"`}, false},
		{"before ready", []string{testFixed, testReady}, false},
		{"between readies", []string{testReady, testFixed, testReady}, false},
		{"cleanup error after", []string{testReady, testFixed, testTime + ` level=ERROR msg="stopping the upstream failed" phase=cleanup`}, true},
		{"upstream output", []string{testReady, upstreamOutput}, false},
		{"no time", []string{testReady, strings.TrimPrefix(testFixed, testTime+" ")}, false},
		{"more after", []string{testReady, testFixed + " pid=1"}, false},
		{"other level", []string{testReady, strings.Replace(testFixed, "level=ERROR", "level=WARN", 1)}, false},
		{"level later", []string{testReady, testTime + ` level=INFO msg="x" ` + strings.TrimPrefix(testFixed, testTime+" ")}, false},
		{"line of the cli", []string{testReady, prefix + "hub: the upstream was stopped because its port could not be verified: the listener on 127.0.0.1:1 is gone"}, false},
		{"not a ready line", []string{testFixed, testTime + ` level=INFO msg="hub is ready now"`}, true},
		{"ready line quoted", []string{testFixed, testTime + ` level=INFO msg="upstream output" line="time=x level=INFO msg=\"hub is ready\""`}, true},
		{"ready line of another level", []string{testFixed, testTime + ` level=WARN msg="hub is ready"`}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "hub.log")
			writeLog(t, path, tt.lines...)
			got, err := stoppedNotVerified(path)
			if err != nil || got != tt.want {
				t.Errorf("stoppedNotVerified = %v, %v; want %v", got, err, tt.want)
			}
		})
	}

	t.Run("missing", func(t *testing.T) {
		t.Parallel()
		got, err := stoppedNotVerified(filepath.Join(t.TempDir(), "hub.log"))
		if err != nil || got {
			t.Errorf("stoppedNotVerified = %v, %v; want false, nil", got, err)
		}
	})
	t.Run("last line without a line break", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "hub.log")
		if err := os.WriteFile(path, []byte(testReady+"\n"+testFixed), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := stoppedNotVerified(path); err != nil || !got {
			t.Errorf("stoppedNotVerified = %v, %v; want true", got, err)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "hub.log")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := stoppedNotVerified(path); err == nil {
			t.Error("stoppedNotVerified of a directory: nil error")
		}
	})
	t.Run("not private", func(t *testing.T) {
		// hub.log is read with state.OpenPrivate (docs/dev/design/m3-lifecycle/
		// §9.2): a link (even to a log with the mark), a log that the group
		// or others may read, and a FIFO are errors, never "no mark".
		t.Parallel()
		dir := t.TempDir()
		marked := filepath.Join(dir, "marked.log")
		writeLog(t, marked, testReady, testFixed)
		link := filepath.Join(dir, "link.log")
		if err := os.Symlink(marked, link); err != nil {
			t.Fatal(err)
		}
		open := filepath.Join(dir, "open.log")
		writeLog(t, open, testReady, testFixed)
		if err := os.Chmod(open, 0o640); err != nil {
			t.Fatal(err)
		}
		fifo := filepath.Join(dir, "fifo.log")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{link, open, fifo} {
			err := returnsWithoutWriter(t, fifo, func() error {
				_, err := stoppedNotVerified(path)
				return err
			})
			if err == nil {
				t.Errorf("stoppedNotVerified(%s): nil error", filepath.Base(path))
			}
		}
	})

	// The range is at least 64 KiB (§8), whatever markReadLimit says: a mark
	// 32 KiB before the end is read.
	if markReadLimit < 64<<10 {
		t.Errorf("markReadLimit = %d, want at least %d", markReadLimit, 64<<10)
	}
	t.Run("mark 32 KiB before the end", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "hub.log")
		writeLog(t, path, testReady, testFixed, filler(t, 32<<10))
		if got, err := stoppedNotVerified(path); err != nil || !got {
			t.Errorf("stoppedNotVerified = %v, %v; want true", got, err)
		}
	})

	// The range: the last markReadLimit bytes.
	big := filler(t, markReadLimit)
	for _, tt := range []struct {
		name  string
		lines []string
		want  bool
	}{
		{"mark before the range", []string{testFixed, big}, false},
		{"ready before the range", []string{testReady, big, testFixed}, true},
		{"mark and ready before the range", []string{testReady, testFixed, big}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "hub.log")
			writeLog(t, path, tt.lines...)
			got, err := stoppedNotVerified(path)
			if err != nil || got != tt.want {
				t.Errorf("stoppedNotVerified = %v, %v; want %v", got, err, tt.want)
			}
		})
	}

	// The range starts at the time of a fixed line: after a line break, the
	// line is whole and read; within a line, the cut line is dropped.
	tail := testFixed + "\n" + filler(t, markReadLimit-len(testFixed)-1) + "\n"
	if len(tail) != markReadLimit {
		t.Fatalf("the tail has %d bytes, want %d", len(tail), markReadLimit)
	}
	for _, tt := range []struct {
		name string
		head string
		want bool
	}{
		{"range at a line start", "xxxxxxxxxx\n", true},
		{"range within a line", "xxxxxxxxxx ", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "hub.log")
			if err := os.WriteFile(path, []byte(tt.head+tail), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := stoppedNotVerified(path)
			if err != nil || got != tt.want {
				t.Errorf("stoppedNotVerified = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

// respawnsPath returns the record of respawns of the fixture.
func (f *fixture) respawnsPath() string { return f.dir.RespawnsPath() }

// respawnRecord returns the record of respawns, nil without one.
func (f *fixture) respawnRecord() []byte {
	f.t.Helper()
	data, err := os.ReadFile(f.respawnsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return data
}

// writeRespawns writes the record of respawns with times, one per line.
func (f *fixture) writeRespawns(times ...time.Time) {
	f.t.Helper()
	var b strings.Builder
	for _, at := range times {
		b.WriteString(at.UTC().Format(time.RFC3339Nano) + "\n")
	}
	if err := os.WriteFile(f.respawnsPath(), []byte(b.String()), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// requireRefused checks that err is a refusal of kind that names texts, and
// that the record of respawns is still before.
func (f *fixture) requireRefused(err *Error, kind Kind, before []byte, texts ...string) {
	f.t.Helper()
	if err == nil {
		f.t.Fatalf("allow = nil, want a refusal of kind %d", kind)
	}
	if err.Kind != kind {
		f.t.Errorf("allow = %v of kind %d, want kind %d", err, err.Kind, kind)
	}
	for _, text := range append([]string{`"` + testName + `"`}, texts...) {
		if !strings.Contains(err.Error(), text) {
			f.t.Errorf("error %q does not have %q", err, text)
		}
	}
	if strings.Contains(err.Error(), "\n") {
		f.t.Errorf("error %q has more than one line", err)
	}
	if got := f.respawnRecord(); !bytes.Equal(got, before) {
		f.t.Errorf("the record of respawns is %q, want %q as before", got, before)
	}
}

// TestRespawnGate: the gate of §8 in its order. The first start passes
// without a look; then the session, the mark (iii) and the limit (K1b, with
// the defaults of 3 in 10 minutes or the values of Options) refuse with
// KindLost, without a record; otherwise the respawn is recorded. A failure of
// the state is KindPrecondition, without a record.
func TestRespawnGate(t *testing.T) {
	now := time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC)
	gate := func(f *fixture, change func(*Options)) *respawnGate {
		s, _ := f.starter()
		o := s.o
		if change != nil {
			change(&o)
		}
		return &respawnGate{o: o, now: func() time.Time { return now }}
	}
	full := []time.Time{now.Add(-time.Minute), now.Add(-2 * time.Minute), now.Add(-3 * time.Minute)}

	t.Run("first start", func(t *testing.T) {
		f := newFixture(t, true)
		writeLog(t, f.dir.LogPath(), testReady, testFixed)
		f.writeRespawns(full...)
		before := f.respawnRecord()
		g := gate(f, nil)
		g.session = true
		if err := g.allow(false); err != nil {
			t.Fatalf("allow(false) = %v, want nil", err)
		}
		if got := f.respawnRecord(); !bytes.Equal(got, before) {
			t.Errorf("the first start changed the record: %q, before %q", got, before)
		}
	})
	t.Run("session", func(t *testing.T) {
		f := newFixture(t, true)
		writeLog(t, f.dir.LogPath(), testReady, testFixed)
		g := gate(f, nil)
		g.session = true
		f.requireRefused(g.allow(true), KindLost, nil, "session")
	})
	t.Run("mark", func(t *testing.T) {
		f := newFixture(t, true)
		writeLog(t, f.dir.LogPath(), testReady, testFixed)
		f.writeRespawns(full...)
		before := f.respawnRecord()
		f.requireRefused(gate(f, nil).allow(true), KindLost, before, "could not be verified", f.dir.LogPath())
	})
	t.Run("defaults", func(t *testing.T) {
		f := newFixture(t, true)
		writeLog(t, f.dir.LogPath(), testReady)
		// Two in the window, one just out of it: the third respawn goes.
		f.writeRespawns(now.Add(-time.Minute), now.Add(-2*time.Minute), now.Add(-10*time.Minute))
		g := gate(f, nil)
		if err := g.allow(true); err != nil {
			t.Fatalf("the third respawn: %v, want nil", err)
		}
		want := []byte(now.Add(-time.Minute).Format(time.RFC3339Nano) + "\n" + now.Add(-2*time.Minute).Format(time.RFC3339Nano) + "\n" + now.Format(time.RFC3339Nano) + "\n")
		if got := f.respawnRecord(); !bytes.Equal(got, want) {
			t.Errorf("record = %q, want %q", got, want)
		}
		before := f.respawnRecord()
		f.requireRefused(g.allow(true), KindLost, before,
			"reached the limit of 3 starts within 10m0s", f.dir.LogPath(), `"`+f.respawnsPath()+`"`)
	})
	t.Run("no record", func(t *testing.T) {
		f := newFixture(t, true)
		if err := gate(f, nil).allow(true); err != nil {
			t.Fatalf("allow(true) without hub.log and record = %v, want nil", err)
		}
		if got, want := f.respawnRecord(), []byte(now.Format(time.RFC3339Nano)+"\n"); !bytes.Equal(got, want) {
			t.Errorf("record = %q, want %q", got, want)
		}
	})
	t.Run("options", func(t *testing.T) {
		f := newFixture(t, true)
		f.writeRespawns(now.Add(-20 * time.Minute))
		before := f.respawnRecord()
		g := gate(f, func(o *Options) { o.RespawnWindow, o.MaxRespawns = time.Hour, 1 })
		f.requireRefused(g.allow(true), KindLost, before, "reached the limit of 1 starts within 1h0m0s")
		g = gate(f, func(o *Options) { o.RespawnWindow, o.MaxRespawns = time.Hour, 2 })
		if err := g.allow(true); err != nil {
			t.Fatalf("below a limit of 2: %v, want nil", err)
		}
		if n := strings.Count(string(f.respawnRecord()), "\n"); n != 2 {
			t.Errorf("the record has %d lines, want 2", n)
		}
	})
	t.Run("unreadable hub.log", func(t *testing.T) {
		f := newFixture(t, true)
		if err := os.Mkdir(f.dir.LogPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		f.requireRefused(gate(f, nil).allow(true), KindPrecondition, nil, f.dir.LogPath())
	})
	t.Run("unreadable record", func(t *testing.T) {
		f := newFixture(t, true)
		if err := os.Mkdir(f.respawnsPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		err := gate(f, nil).allow(true)
		if err == nil || err.Kind != KindPrecondition {
			t.Fatalf("allow = %v, want KindPrecondition", err)
		}
	})
	t.Run("record cannot be written", func(t *testing.T) {
		f := newFixture(t, true)
		// Empty lines count as in the window, and each becomes a time when
		// the record is written again: more than the record may hold.
		before := []byte(strings.Repeat("\n", 4000))
		if err := os.WriteFile(f.respawnsPath(), before, 0o600); err != nil {
			t.Fatal(err)
		}
		g := gate(f, func(o *Options) { o.MaxRespawns = 1 << 20 })
		f.requireRefused(g.allow(true), KindPrecondition, before, "cannot record")
	})
}

// TestConnectRespawn: connect as Run builds it. A relay with a session does
// not start the hub again, also in the second call of D8 (respawn and
// session): KindLost, no start, no record, the lock free. A hub that is
// usable is used without asking the gate: the second call of D8 after the
// first one started a hub.
func TestConnectRespawn(t *testing.T) {
	t.Run("session", func(t *testing.T) {
		f := newFixture(t, true)
		s, _ := f.starter()
		connect := newConnect(s)
		_, err := connect(f.ctx, true, true)
		requireKind(t, err, KindLost)
		if n := len(f.starts()); n != 0 {
			t.Errorf("the hub was started %d times, want 0", n)
		}
		if !f.lockFree() || f.record() != "" || f.respawnRecord() != nil {
			t.Errorf("lock free %v, record of a failed start %q, record of respawns %q; want free and none", f.lockFree(), f.record(), f.respawnRecord())
		}
	})
	t.Run("D8", func(t *testing.T) {
		f := newFixture(t, true)
		s, _ := f.starter()
		connect := newConnect(s)
		first, err := connect(f.ctx, false, false)
		if err != nil {
			t.Fatal(err)
		}
		if f.respawnRecord() != nil {
			t.Error("the first start was recorded")
		}
		f.stop(syscall.SIGTERM)

		// The look after the hub was lost, without a session: a respawn.
		second, err := connect(f.ctx, true, false)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(f.waitStarts(2)); n != 2 {
			t.Fatalf("%d starts, want 2", n)
		}
		record := f.respawnRecord()
		if n := strings.Count(string(record), "\n"); n != 1 {
			t.Fatalf("the record has %d lines, want 1", n)
		}
		// The second call of D8, with the session that came meanwhile: the
		// new hub is there, and is used.
		again, err := connect(f.ctx, true, true)
		if err != nil || again != second || second != first {
			t.Fatalf("second call of D8 = %q, %v; want %q (the path of the first hub: %q)", again, err, second, first)
		}
		// The new hub ends too: with the session, no start.
		f.stop(syscall.SIGTERM)
		_, err = connect(f.ctx, true, true)
		requireKind(t, err, KindLost)
		if n := len(f.starts()); n != 2 {
			t.Errorf("%d starts, want 2", n)
		}
		if !f.lockFree() || f.record() != "" || !bytes.Equal(f.respawnRecord(), record) {
			t.Errorf("lock free %v, record of a failed start %q, record of respawns %q (before %q)", f.lockFree(), f.record(), f.respawnRecord(), record)
		}
	})
}

// TestRunRespawnOptions: a negative RespawnWindow or MaxRespawns ends Run
// with KindPrecondition and a fixed text at once, before stdin is read
// (§3.2), as the other wrong Options do (TestRunOptions). 0 is the default
// (TestRespawnGate, "defaults").
func TestRunRespawnOptions(t *testing.T) {
	f := newFixture(t, true)
	for name, change := range map[string]func(*Options){
		"negative window": func(o *Options) { o.RespawnWindow = -time.Minute },
		"negative limit":  func(o *Options) { o.MaxRespawns = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			o := Options{
				Name: testName, Root: f.root, Config: f.config, Kind: config.KindExec, Dir: f.dir, Env: f.env,
				StartBudget: time.Minute, StopBudget: time.Second,
			}
			change(&o)
			stdin := &countingReader{}
			stderr := newStderrBuffer()
			var stdout strings.Builder
			o.Stdin, o.Stdout, o.Stderr = stdin, &stdout, stderr
			err := Run(context.Background(), o)
			requireKind(t, err, KindPrecondition)
			if err != nil && !strings.HasPrefix(err.Error(), "the relay was called wrongly: a negative ") {
				t.Errorf("error %q, want the fixed text of wrong Options", err)
			}
			if stdin.reads != 0 || stdout.Len() != 0 || stderr.String() != "" {
				t.Errorf("Run read stdin %d times, wrote %q to stdout and %q to stderr; want nothing", stdin.reads, stdout.String(), stderr.String())
			}
			if n := len(f.starts()); n != 0 || f.respawnRecord() != nil {
				t.Errorf("%d starts, record of respawns %q; want none", n, f.respawnRecord())
			}
		})
	}
}
