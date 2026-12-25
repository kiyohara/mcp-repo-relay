package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The times are passed as arguments, so nothing here waits.
var (
	t0     = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	window = 10 * time.Minute
)

const respawnLimit = 3 // the limit of K1b (docs/dev/design/m2-relay/ §8)

// stamp formats a time as RecordRespawn writes it.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// writeRespawns writes the record by hand, one line per entry.
func writeRespawns(t *testing.T, d *Dir, lines ...string) {
	t.Helper()
	content := strings.Join(lines, "\n")
	if len(lines) > 0 {
		content += "\n"
	}
	if err := os.WriteFile(filepath.Join(d.Path, "respawns"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readRespawnLines returns the lines of the record.
func readRespawnLines(t *testing.T, d *Dir) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.Path, "respawns"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		t.Fatalf("record %q does not end with a line break", data)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// requireCount fails unless RespawnsWithin(now, window) is want.
func requireCount(t *testing.T, d *Dir, now time.Time, want int) {
	t.Helper()
	got, err := d.RespawnsWithin(now, window)
	if err != nil || got != want {
		t.Errorf("RespawnsWithin(t0%+v) = %d, %v; want %d", now.Sub(t0), got, err, want)
	}
}

// record calls RecordRespawn and fails on an error.
func record(t *testing.T, d *Dir, now time.Time) {
	t.Helper()
	if err := d.RecordRespawn(now, window); err != nil {
		t.Fatalf("RecordRespawn(t0%+v): %v", now.Sub(t0), err)
	}
}

func TestRespawnsWindow(t *testing.T) {
	d := openTestDir(t)

	// No record: 0.
	requireCount(t, d, t0, 0)

	record(t, d, t0)
	requireMode(t, filepath.Join(d.Path, "respawns"), 0o600)
	if got := readRespawnLines(t, d); len(got) != 1 || got[0] != stamp(t0) {
		t.Errorf("record = %q, want [%s]", got, stamp(t0))
	}
	requireCount(t, d, t0, 1)
	requireCount(t, d, t0.Add(window-time.Nanosecond), 1)
	// Exactly one window old: out.
	requireCount(t, d, t0.Add(window), 0)

	// Only the lines in the window are counted.
	record(t, d, t0.Add(4*time.Minute))
	record(t, d, t0.Add(8*time.Minute))
	requireCount(t, d, t0.Add(8*time.Minute), 3)
	requireCount(t, d, t0.Add(12*time.Minute), 2)
	requireCount(t, d, t0.Add(16*time.Minute), 1)
	requireCount(t, d, t0.Add(18*time.Minute), 0)

	// Writing drops the lines out of the window.
	record(t, d, t0.Add(15*time.Minute))
	want := []string{stamp(t0.Add(8 * time.Minute)), stamp(t0.Add(15 * time.Minute))}
	if got := readRespawnLines(t, d); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("record = %q, want %q", got, want)
	}

	// No temporary file is left.
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "respawns" {
		t.Errorf("state directory holds %v, want only respawns", entries)
	}
}

func TestRespawnsFuture(t *testing.T) {
	// The clock went back: a time after now counts as in the window, and
	// writing keeps it as it is.
	d := openTestDir(t)
	future := "2026-12-05T14:00:00+01:00" // t0 + 1h, written with an offset
	writeRespawns(t, d, future, stamp(t0.Add(-time.Hour)))
	requireCount(t, d, t0, 1)
	requireCount(t, d, t0.Add(time.Hour+window-time.Nanosecond), 1)
	requireCount(t, d, t0.Add(time.Hour+window), 0)

	record(t, d, t0)
	want := []string{future, stamp(t0)}
	if got := readRespawnLines(t, d); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("record = %q, want %q", got, want)
	}
	requireCount(t, d, t0, 2)
}

func TestRespawnsUnreadable(t *testing.T) {
	d := openTestDir(t)
	// Lines that are not a time count as in the window, whatever now is.
	// An empty line is one of them.
	writeRespawns(t, d, "garbage", "", "2026-12-05 11:59:00", stamp(t0.Add(-time.Minute)))
	requireCount(t, d, t0, 4)
	requireCount(t, d, t0.Add(1000*time.Hour), 3)

	// Writing replaces each of them with now and adds now: the count does
	// not go down. The line out of the window is dropped.
	now := t0.Add(5 * time.Minute)
	record(t, d, now)
	want := []string{stamp(now), stamp(now), stamp(now), stamp(t0.Add(-time.Minute)), stamp(now)}
	if got := readRespawnLines(t, d); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("record = %q, want %q", got, want)
	}
	// Counted: the three replaced lines and the new one (the old line is
	// still in the window at now).
	requireCount(t, d, now, 5)
	requireCount(t, d, now.Add(window), 0)
}

func TestRespawnsUnreadableKeepsStopping(t *testing.T) {
	// docs/dev/design/m2-relay/ §8, the first case: unreadable lines alone
	// reach the limit. Moving now beyond the window changes nothing, and
	// nothing calls RecordRespawn while the limit is reached.
	d := openTestDir(t)
	writeRespawns(t, d, "x", "y", "z")
	for _, now := range []time.Time{t0, t0.Add(window), t0.Add(24 * time.Hour)} {
		requireCount(t, d, now, respawnLimit)
	}
}

func TestRespawnsUnreadableStopsForAWhile(t *testing.T) {
	// docs/dev/design/m2-relay/ §8, the second case: fewer unreadable lines
	// than the limit, the rest readable. Once the readable lines leave the
	// window the count is under the limit; RecordRespawn then turns the
	// unreadable line into a line with now, which leaves the window in turn.
	d := openTestDir(t)
	writeRespawns(t, d, "x", stamp(t0.Add(-5*time.Minute)), stamp(t0.Add(-4*time.Minute)))
	requireCount(t, d, t0, respawnLimit)

	later := t0.Add(6 * time.Minute) // both readable lines are out
	requireCount(t, d, later, 1)
	record(t, d, later)
	requireCount(t, d, later, 2) // the replaced line and the new one

	requireCount(t, d, later.Add(window), 0)
}

func TestRespawnsErrors(t *testing.T) {
	d := openTestDir(t)
	for _, w := range []time.Duration{0, -time.Minute} {
		if _, err := d.RespawnsWithin(t0, w); err == nil {
			t.Errorf("RespawnsWithin with window %v: no error", w)
		}
		if err := d.RecordRespawn(t0, w); err == nil {
			t.Errorf("RecordRespawn with window %v: no error", w)
		}
	}
	if _, err := os.Lstat(filepath.Join(d.Path, "respawns")); err == nil {
		t.Error("a refused call wrote the record")
	}

	// A record far larger than RecordRespawn ever writes is an error.
	big := strings.Repeat(stamp(t0)+"\n", maxRespawnsRecord/len(stamp(t0))+1)
	if err := os.WriteFile(filepath.Join(d.Path, "respawns"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.RespawnsWithin(t0, window); err == nil {
		t.Error("RespawnsWithin accepted a record over the limit")
	}
	if err := d.RecordRespawn(t0, window); err == nil {
		t.Error("RecordRespawn accepted a record over the limit")
	}
}

func TestRecordRespawnKeepsTheRecordReadable(t *testing.T) {
	// Many empty lines fit into the limit, but replaced by times they would
	// not: RecordRespawn must not write a record that it cannot read back.
	// It refuses and leaves the record as it was.
	d := openTestDir(t)
	writeRespawns(t, d, make([]string, 4000)...)
	before, err := os.ReadFile(filepath.Join(d.Path, "respawns"))
	if err != nil {
		t.Fatal(err)
	}
	requireCount(t, d, t0, 4000)

	err = d.RecordRespawn(t0, window)
	if got, readErr := d.RespawnsWithin(t0, window); readErr != nil || got < 4000 {
		t.Fatalf("after RecordRespawn (error %v): RespawnsWithin = %d, %v; want at least 4000 and no error", err, got, readErr)
	}
	if err == nil {
		t.Fatal("RecordRespawn wrote a record over the limit")
	}
	after, readErr := os.ReadFile(filepath.Join(d.Path, "respawns"))
	if readErr != nil || string(after) != string(before) {
		t.Errorf("the refused RecordRespawn changed the record (%v)", readErr)
	}
}
