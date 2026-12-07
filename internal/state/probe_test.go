package state

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func requireProbe(t *testing.T, d *Dir, want LockState) {
	t.Helper()
	got, err := d.ProbeLock()
	if got != want || err != nil {
		t.Errorf("ProbeLock = %v, %v; want %v, nil", got, err, want)
	}
}

func TestProbeLock(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		// No hub.lock: LockMissing, and none is created.
		d := openTestDir(t)
		requireProbe(t, d, LockMissing)
		if _, err := os.Lstat(d.LockPath()); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ProbeLock created %s (%v)", d.LockPath(), err)
		}
	})

	t.Run("free", func(t *testing.T) {
		d := openTestDir(t)
		l := requireLock(t, d)
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		requireProbe(t, d, LockFree)
		// The probe released the lock: it can be taken again.
		l = requireLock(t, d)
		_ = l.Close()
	})

	t.Run("held", func(t *testing.T) {
		d := openTestDir(t)
		h := startHolder(t, nil, holderTake, d.LockPath())
		if h.first != "locked" {
			t.Fatalf("lock holder: %q", h.first)
		}
		requireProbe(t, d, LockHeld)
		// The probe took nothing from the holder.
		requireBusy(t, d)
		if code := h.wait(); code != 0 {
			t.Fatalf("lock holder exited %d", code)
		}
		requireProbe(t, d, LockFree)
	})

	t.Run("invalid", func(t *testing.T) {
		for what, mk := range map[string]func(d *Dir){
			"link to a lock file": func(d *Dir) {
				target := filepath.Join(d.Path, "elsewhere")
				writeMode(t, target, nil, 0o600)
				symlink(t, target, d.LockPath())
			},
			"link without a target": func(d *Dir) { symlink(t, filepath.Join(d.Path, "nothing"), d.LockPath()) },
			"directory":             func(d *Dir) { mkdirMode(t, d.LockPath(), 0o700) },
			"FIFO":                  func(d *Dir) { mkfifo(t, d.LockPath()) },
		} {
			d := openTestDir(t)
			mk(d)
			before := takeSnapshot(t, d.LockPath())
			var got LockState
			err := returnsWithoutWriter(t, d.LockPath(), func() error {
				var err error
				got, err = d.ProbeLock()
				return err
			})
			if got != LockInvalid || err != nil {
				t.Errorf("%s: ProbeLock = %v, %v; want LockInvalid, nil", what, got, err)
			}
			requireSame(t, d.LockPath(), before)
		}
	})

	t.Run("socket", func(t *testing.T) {
		// A socket cannot be opened: it is classified with Lstat. The
		// directory is short, for the limit of a socket path.
		d := &Dir{Path: shortSocketDir(t), Key: "0123456789abcdef"}
		ln, err := net.Listen("unix", d.LockPath())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Close() }()
		before := takeSnapshot(t, d.LockPath())
		requireProbe(t, d, LockInvalid)
		requireSame(t, d.LockPath(), before)
	})

	t.Run("other owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a file to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		d := openTestDir(t)
		writeMode(t, d.LockPath(), nil, 0o600)
		if err := os.Chown(d.LockPath(), 12345, -1); err != nil {
			t.Fatal(err)
		}
		requireProbe(t, d, LockInvalid)
	})

	// requireError fails unless ProbeLock of d is an error with none of the
	// states.
	requireError := func(t *testing.T, d *Dir) {
		t.Helper()
		got, err := d.ProbeLock()
		if err == nil {
			t.Fatalf("ProbeLock = %v, nil; want an error", got)
		}
		if slices.Contains([]LockState{LockMissing, LockFree, LockHeld, LockInvalid}, got) {
			t.Errorf("ProbeLock = %v with the error %v; want none of the states", got, err)
		}
	}

	t.Run("error", func(t *testing.T) {
		// A path that runs through a regular file (ENOTDIR): none of the
		// states. (A file of mode 0000 would not do: root opens it.)
		file := filepath.Join(realTempDir(t), "file")
		writeMode(t, file, nil, 0o600)
		requireError(t, &Dir{Path: file, Key: "0123456789abcdef"})
	})

	t.Run("loop on the way", func(t *testing.T) {
		// ELOOP from a directory on the way, not from hub.lock: an error,
		// not LockInvalid.
		loop := filepath.Join(realTempDir(t), "loop")
		symlink(t, loop, loop)
		requireError(t, &Dir{Path: filepath.Join(loop, "sub"), Key: "0123456789abcdef"})
	})
}

func TestLookup(t *testing.T) {
	base := realTempDir(t)
	home := filepath.Join(base, "state")
	key := Key("/repo", "github", []byte(t.Name()))

	// Nothing there: (nil, nil), and nothing is created.
	if d, err := Lookup(home, key); d != nil || err != nil {
		t.Fatalf("Lookup = %v, %v; want nil, nil", d, err)
	}
	mkdirMode(t, home, 0o700)
	if d, err := Lookup(home, key); d != nil || err != nil {
		t.Fatalf("Lookup = %v, %v; want nil, nil", d, err)
	}
	if got := tree(t, home); !slices.Equal(got, []string{home}) {
		t.Fatalf("Lookup created %q", got)
	}
	app := filepath.Join(home, "mcp-repo-relay")
	mkdirMode(t, app, 0o700)
	if d, err := Lookup(home, key); d != nil || err != nil {
		t.Fatalf("Lookup = %v, %v; want nil, nil", d, err)
	}
	if got := tree(t, app); !slices.Equal(got, []string{app}) {
		t.Fatalf("Lookup created %q", got)
	}

	opened, err := Open(home, key)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Lookup(home, key)
	if err != nil || d == nil || *d != *opened {
		t.Fatalf("Lookup = %v, %v; want %v", d, err, opened)
	}

	// The checks of Open.
	if err := os.Chmod(opened.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Lookup(home, key); !errors.Is(err, ErrNotPrivate) {
		t.Errorf("a state directory of mode 0755: %v, want ErrNotPrivate", err)
	}
	if err := os.Chmod(opened.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	other := Key("/repo", "other", nil)
	symlink(t, opened.Path, filepath.Join(app, other))
	if _, err := Lookup(home, other); !errors.Is(err, ErrNotPrivate) {
		t.Errorf("a link to a state directory: %v, want ErrNotPrivate", err)
	}
	if err := os.Chmod(app, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Lookup(home, key); !errors.Is(err, ErrNotPrivate) {
		t.Errorf("%s of mode 0777: %v, want ErrNotPrivate", app, err)
	}
	if err := os.Chmod(app, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{"", ".", "..", "a/b", "../" + key} {
		if _, err := Lookup(home, bad); err == nil {
			t.Errorf("Lookup(%q) accepted the key", bad)
		}
	}
	if _, err := Lookup("state", key); err == nil {
		t.Error("Lookup accepted a relative home")
	}
}

func TestList(t *testing.T) {
	base := realTempDir(t)
	home := filepath.Join(base, "state")

	// Nothing there: an empty list, and nothing is created.
	for range 2 {
		entries, err := List(home)
		if err != nil || len(entries) != 0 {
			t.Fatalf("List = %v, %v; want an empty list", entries, err)
		}
		if _, err := os.Lstat(home); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("List created %s (%v)", home, err)
		}
		mkdirMode(t, home, 0o700)
		entries, err = List(home)
		if err != nil || len(entries) != 0 {
			t.Fatalf("List = %v, %v; want an empty list", entries, err)
		}
		if got := tree(t, home); !slices.Equal(got, []string{home}) {
			t.Fatalf("List created %q", got)
		}
		if err := os.Remove(home); err != nil {
			t.Fatal(err)
		}
	}

	good := Key("/repo", "a", nil)
	open := Key("/repo", "b", nil)
	link := Key("/repo", "c", nil)
	file := Key("/repo", "d", nil)
	dGood, err := Open(home, good)
	if err != nil {
		t.Fatal(err)
	}
	dOpen, err := Open(home, open)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dOpen.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Dir(dGood.Path)
	symlink(t, dGood.Path, filepath.Join(app, link))
	writeMode(t, filepath.Join(app, file), nil, 0o600)
	// Names that are not keys are not listed.
	mkdirMode(t, filepath.Join(app, "not-a-key"), 0o700)
	mkdirMode(t, filepath.Join(app, "0123456789ABCDEF"), 0o700)
	mkdirMode(t, filepath.Join(app, "0123456789abcdef0"), 0o700)

	entries, err := List(home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{good, open, link}
	slices.Sort(want)
	var got []string
	for _, e := range entries {
		got = append(got, e.Key)
		if e.Path != filepath.Join(app, e.Key) {
			t.Errorf("%s: Path %q", e.Key, e.Path)
		}
		switch e.Key {
		case good:
			if e.Err != nil || e.Dir == nil || *e.Dir != *dGood {
				t.Errorf("%s: Dir %v, Err %v; want %v", e.Key, e.Dir, e.Err, dGood)
			}
		default:
			if e.Dir != nil || !errors.Is(e.Err, ErrNotPrivate) {
				t.Errorf("%s: Dir %v, Err %v; want an error that is ErrNotPrivate", e.Key, e.Dir, e.Err)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("List gave the keys %q, want %q", got, want)
	}

	// <home>/mcp-repo-relay that others can write: no list.
	if err := os.Chmod(app, 0o777); err != nil {
		t.Fatal(err)
	}
	if entries, err := List(home); !errors.Is(err, ErrNotPrivate) || entries != nil {
		t.Errorf("List = %v, %v; want ErrNotPrivate", entries, err)
	}
	if err := os.Chmod(app, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := List("state"); err == nil {
		t.Error("List accepted a relative home")
	}

	// A directory that goes away between the listing and its look: an entry
	// with Err, Key and Path; the others are listed.
	listHook = func(name string) {
		if name == open {
			if err := os.Remove(dOpen.Path); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(func() { listHook = nil })
	entries, err = List(home)
	listHook = nil
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, e := range entries {
		got = append(got, e.Key)
		if e.Key == open && (e.Dir != nil || !errors.Is(e.Err, fs.ErrNotExist) || e.Path != dOpen.Path) {
			t.Errorf("the directory that went away: %+v", e)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("List gave the keys %q, want %q", got, want)
	}
}
