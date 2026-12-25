package state

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// hangLimit bounds the wait for a call that must not block on a FIFO. It is
// a guard against a hang only; no result depends on the time.
const hangLimit = 10 * time.Second

// returnsWithoutWriter runs f, which opens fifo, and returns its error. When
// f has not returned within hangLimit, it lets the blocked open finish (it
// opens fifo for writing) and fails the test.
func returnsWithoutWriter(t *testing.T, fifo string, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(hangLimit):
		if w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
		select {
		case err := <-done:
			t.Fatalf("blocked on a FIFO without a writer (it returned %v after the writer came)", err)
		case <-time.After(hangLimit):
			t.Fatal("blocked on a FIFO without a writer, and still blocked after a writer came")
		}
		return nil
	}
}

// writeMode writes content to path with exactly mode, whatever the umask is.
func writeMode(t testing.TB, path string, content []byte, mode fs.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// mkfifo makes a FIFO of mode 0600 at path.
func mkfifo(t testing.TB, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	requireMode(t, path, 0o600)
}

// snapshot is what a path is, without following a link: its type, its
// content (a regular file) or its target (a link).
type snapshot struct {
	typ     fs.FileMode
	content []byte
	target  string
}

func takeSnapshot(t testing.TB, path string) snapshot {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	s := snapshot{typ: info.Mode().Type()}
	switch {
	case info.Mode().IsRegular():
		if s.content, err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	case s.typ == fs.ModeSymlink:
		if s.target, err = os.Readlink(path); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// requireSame fails unless path is still what before was.
func requireSame(t testing.TB, path string, before snapshot) {
	t.Helper()
	after := takeSnapshot(t, path)
	if after.typ != before.typ || !bytes.Equal(after.content, before.content) || after.target != before.target {
		t.Errorf("%s changed: %+v, was %+v", path, after, before)
	}
}

func TestOpenPrivate(t *testing.T) {
	dir := realTempDir(t)
	content := []byte("private content\n")

	t.Run("private", func(t *testing.T) {
		for _, mode := range []fs.FileMode{0o600, 0o400, 0o700, 0o000} {
			path := filepath.Join(dir, "private-"+mode.String())
			writeMode(t, path, content, mode)
			f, err := OpenPrivate(path)
			if mode&0o400 == 0 && os.Geteuid() != 0 {
				// Not readable by its owner: the open fails with permission
				// denied. Root (the dev container) opens it, and it passes:
				// it has no bits for the group or others.
				if !errors.Is(err, fs.ErrPermission) {
					t.Errorf("mode %04o: error %v, want permission denied", mode, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("mode %04o: %v", mode, err)
			}
			got, err := io.ReadAll(f)
			_ = f.Close()
			if err != nil || !bytes.Equal(got, content) {
				t.Errorf("mode %04o: read %q, %v", mode, got, err)
			}
		}
	})

	t.Run("missing", func(t *testing.T) {
		_, err := OpenPrivate(filepath.Join(dir, "missing"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("error %v, want fs.ErrNotExist", err)
		}
	})

	target := filepath.Join(dir, "target")
	writeMode(t, target, content, 0o600)
	cases := map[string]struct {
		make       func(path string)
		notPrivate bool
	}{
		"link to a private file": {make: func(path string) { symlink(t, target, path) }},
		"link without a target":  {make: func(path string) { symlink(t, filepath.Join(dir, "nothing"), path) }},
		"directory":              {make: func(path string) { mkdirMode(t, path, 0o700) }},
		"group read":             {make: func(path string) { writeMode(t, path, content, 0o640) }, notPrivate: true},
		"group write":            {make: func(path string) { writeMode(t, path, content, 0o620) }, notPrivate: true},
		"other read":             {make: func(path string) { writeMode(t, path, content, 0o604) }, notPrivate: true},
		"other write":            {make: func(path string) { writeMode(t, path, content, 0o602) }, notPrivate: true},
		"everyone":               {make: func(path string) { writeMode(t, path, content, 0o666) }, notPrivate: true},
		"group execute":          {make: func(path string) { writeMode(t, path, content, 0o610) }, notPrivate: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, "refused-"+filepath.Base(t.Name()))
			tc.make(path)
			before := takeSnapshot(t, path)
			f, err := OpenPrivate(path)
			if err == nil {
				_ = f.Close()
				t.Fatal("OpenPrivate accepted it")
			}
			if errors.Is(err, fs.ErrNotExist) {
				t.Errorf("error %v is fs.ErrNotExist: it would read as no file", err)
			}
			if tc.notPrivate && !errors.Is(err, ErrNotPrivate) {
				t.Errorf("error %v, want ErrNotPrivate", err)
			}
			requireSame(t, path, before)
		})
	}

	t.Run("FIFO", func(t *testing.T) {
		// A FIFO without a writer: an ordinary open would wait for one.
		fifo := filepath.Join(dir, "fifo")
		mkfifo(t, fifo)
		err := returnsWithoutWriter(t, fifo, func() error {
			f, err := OpenPrivate(fifo)
			if err == nil {
				_ = f.Close()
			}
			return err
		})
		if err == nil {
			t.Fatal("OpenPrivate accepted a FIFO")
		}
		requireSame(t, fifo, snapshot{typ: fs.ModeNamedPipe})
	})

	t.Run("other owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a file to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		path := filepath.Join(dir, "theirs")
		writeMode(t, path, content, 0o600)
		if err := os.Chown(path, 12345, -1); err != nil {
			t.Fatal(err)
		}
		before := takeSnapshot(t, path)
		_, err := OpenPrivate(path)
		if !errors.Is(err, ErrNotPrivate) {
			t.Errorf("error %v, want ErrNotPrivate", err)
		}
		requireSame(t, path, before)
	})
}

func TestReadSmallFileIsPrivate(t *testing.T) {
	// The M2 records (start-failed, respawns, socket-path) are read with
	// OpenPrivate now (docs/dev/design/m3-lifecycle/ §9.2).
	d := openTestDir(t)
	now := time.Now()
	writeMode(t, filepath.Join(d.Path, "respawns"), []byte(stamp(now)+"\n"), 0o644)
	if _, err := d.RespawnsWithin(now, time.Minute); !errors.Is(err, ErrNotPrivate) {
		t.Errorf("RespawnsWithin of a record of mode 0644: %v, want ErrNotPrivate", err)
	}
	// A link to a valid, private record of a failed start.
	elsewhere := filepath.Join(d.Path, "elsewhere")
	writeMode(t, elsewhere, []byte(stamp(now)+" exit 1\n"), 0o600)
	symlink(t, elsewhere, filepath.Join(d.Path, "start-failed"))
	if _, _, err := d.StartFailedSince(now); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("StartFailedSince of a link: %v, want an error that is not fs.ErrNotExist", err)
	}
	fifo := filepath.Join(d.Path, "socket-path")
	mkfifo(t, fifo)
	limit := len(filepath.Join(d.Path, "hub.sock")) - 1
	err := returnsWithoutWriter(t, fifo, func() error {
		_, _, err := d.SocketPath(limit)
		return err
	})
	if err == nil {
		t.Error("SocketPath accepted a FIFO as the record")
	}
}

func TestRespawnsPath(t *testing.T) {
	d := openTestDir(t)
	if got, want := d.RespawnsPath(), filepath.Join(d.Path, "respawns"); got != want {
		t.Errorf("RespawnsPath = %q, want %q", got, want)
	}
	// It is the file that RecordRespawn writes.
	now := time.Now()
	if err := d.RecordRespawn(now, time.Minute); err != nil {
		t.Fatal(err)
	}
	requireMode(t, d.RespawnsPath(), 0o600)
}
