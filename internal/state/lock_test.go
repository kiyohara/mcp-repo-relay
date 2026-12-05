package state

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// requireLock takes the lock of d and fails unless that works.
func requireLock(t *testing.T, d *Dir) *Lock {
	t.Helper()
	l, ok, err := d.TryLock()
	if err != nil || !ok || l == nil {
		t.Fatalf("TryLock = %v, %v, %v; want a lock", l, ok, err)
	}
	return l
}

// requireBusy fails unless the lock of d is held by someone else.
func requireBusy(t *testing.T, d *Dir) {
	t.Helper()
	l, ok, err := d.TryLock()
	if l != nil {
		_ = l.Close()
	}
	if err != nil || ok || l != nil {
		t.Fatalf("TryLock = %v, %v, %v; want nil, false, nil (held by another process)", l, ok, err)
	}
}

func TestTryLock(t *testing.T) {
	d := openTestDir(t)

	// Free: it can be taken, and the file is created with 0600.
	l := requireLock(t, d)
	requireMode(t, d.LockPath(), 0o600)
	if l.File() == nil || l.File().Name() != d.LockPath() {
		t.Errorf("File() = %v, want the open lock file", l.File())
	}
	// While this process holds it, another process cannot take it.
	if h := startHolder(t, nil, holderTake, d.LockPath()); h.first != "busy" {
		t.Errorf("the other process printed %q, want busy", h.first)
	} else if code := h.wait(); code != 1 {
		t.Errorf("the other process exited %d, want 1", code)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	// Another process holds it: TryLock reports that without an error.
	h := startHolder(t, nil, holderTake, d.LockPath())
	if h.first != "locked" {
		t.Fatalf("the holder printed %q, want locked", h.first)
	}
	requireBusy(t, d)

	// The holder is killed: the kernel releases its lock.
	h.kill(t)
	l = requireLock(t, d)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	// Nobody removed the lock file.
	if _, err := os.Lstat(d.LockPath()); err != nil {
		t.Errorf("the lock file is gone: %v", err)
	}
}

func TestLockHandOver(t *testing.T) {
	// The relay takes the lock, hands the file to the hub as fd 3 and closes
	// its own descriptor: the hub keeps the lock until it dies
	// (docs/design/m2-relay.md §5.1, L1).
	d := openTestDir(t)
	l := requireLock(t, d)
	h := startHolder(t, l.File(), holderInherit)
	if h.first != "holding" {
		t.Fatalf("the holder printed %q, want holding", h.first)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	requireBusy(t, d)

	h.kill(t)
	l = requireLock(t, d)
	_ = l.Close()
}

func TestLockCloseReleases(t *testing.T) {
	// Without a hub, closing the descriptor releases the lock: another
	// process can take it.
	d := openTestDir(t)
	l := requireLock(t, d)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	h := startHolder(t, nil, holderTake, d.LockPath())
	if h.first != "locked" {
		t.Errorf("the other process printed %q, want locked", h.first)
	}
	h.wait()
}

// startFailedLine is the form of the record: the time in UTC, a space, what.
var startFailedLine = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z) (.+)$`)

func TestStartFailed(t *testing.T) {
	d := openTestDir(t)
	path := filepath.Join(d.Path, "start-failed")

	// No record.
	if failed, line, err := d.StartFailedSince(time.Time{}); failed || line != "" || err != nil {
		t.Errorf("StartFailedSince without a record = %v, %q, %v", failed, line, err)
	}

	before := time.Now()
	if err := d.MarkStartFailed("exit 1"); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	requireMode(t, path, 0o600)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") || strings.Count(string(data), "\n") != 1 {
		t.Errorf("record %q, want one line", data)
	}
	m := startFailedLine.FindStringSubmatch(strings.TrimSuffix(string(data), "\n"))
	if m == nil || m[3] != "exit 1" {
		t.Fatalf("record %q, want \"<RFC 3339 time in UTC> exit 1\"", data)
	}
	// The time in the line is the time of the call (from the clock of this
	// process, so it can be compared with time.Now).
	if stamp, err := time.Parse(time.RFC3339Nano, m[1]); err != nil || stamp.Before(before.Truncate(time.Second)) || stamp.After(after) {
		t.Errorf("time in the record %q (%v), want between %v and %v", m[1], err, before, after)
	}

	// The comparison is with the modification time of the file, which the
	// test sets: the clock of the file system can be coarser than time.Now.
	mtime := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(mtime) {
		t.Fatalf("mtime is %v after Chtimes, want %v", info.ModTime(), mtime)
	}
	want := strings.TrimSuffix(string(data), "\n")
	for _, tc := range []struct {
		t      time.Time
		failed bool
	}{
		{mtime.Add(-time.Hour), true},
		{mtime.Add(-time.Nanosecond), true},
		{mtime, true}, // "at t or later"
		{mtime.Add(time.Nanosecond), false},
		{mtime.Add(time.Hour), false},
	} {
		failed, line, err := d.StartFailedSince(tc.t)
		wantLine := ""
		if tc.failed {
			wantLine = want
		}
		if failed != tc.failed || line != wantLine || err != nil {
			t.Errorf("StartFailedSince(mtime%+v) = %v, %q, %v; want %v, %q, nil", tc.t.Sub(mtime), failed, line, err, tc.failed, wantLine)
		}
	}

	// A new failure replaces the record.
	if err := d.MarkStartFailed("timeout"); err != nil {
		t.Fatal(err)
	}
	if failed, line, err := d.StartFailedSince(time.Time{}); !failed || !strings.HasSuffix(line, " timeout") || err != nil {
		t.Errorf("after the second failure: %v, %q, %v", failed, line, err)
	}

	// Cleared: no record, and clearing again is fine.
	for range 2 {
		if err := d.ClearStartFailed(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the record is still there: %v", err)
	}
	if failed, line, err := d.StartFailedSince(time.Time{}); failed || line != "" || err != nil {
		t.Errorf("StartFailedSince after Clear = %v, %q, %v", failed, line, err)
	}

	// what must be one line.
	for _, bad := range []string{"", "exit 1\nexit 2", "exit\r"} {
		if err := d.MarkStartFailed(bad); err == nil {
			t.Errorf("MarkStartFailed(%q): no error", bad)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused failure was recorded: %v", err)
	}
	// Nothing is left in the state directory (no temporary files).
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("state directory holds %v, want nothing", entries)
	}
}
