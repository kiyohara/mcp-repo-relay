package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// testSocketPath returns a path for a unix socket that ListenUnix accepts:
// <t.TempDir()>/s/h.sock, where s is a new directory with mode 0700
// (t.TempDir() itself is 0755, which ListenUnix refuses).
//
// On macOS the limit for a socket path is short and $TMPDIR is long, and
// t.TempDir() contains the name of the test. A test that needs a socket
// therefore needs a short name; this helper fails the test with the numbers
// when the path does not fit.
func testSocketPath(t testing.TB) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "s")
	mkdirMode(t, dir, 0o700)
	path := filepath.Join(dir, "h.sock")
	if n, limit := len(path), SocketPathLimit(); n > limit {
		t.Fatalf("socket path %q is %d bytes, and the limit on %s is %d: give the test a shorter name (t.TempDir() contains it)",
			path, n, runtime.GOOS, limit)
	}
	return path
}

// mkdirMode creates a directory whose mode is exactly mode, whatever the
// umask is.
func mkdirMode(t testing.TB, dir string, mode fs.FileMode) {
	t.Helper()
	if err := os.Mkdir(dir, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

// requireNoSocketSentinel fails if err is one of the three socket errors.
func requireNoSocketSentinel(t *testing.T, err error) {
	t.Helper()
	for _, sentinel := range []error{ErrSocketExists, ErrSocketPathTooLong, ErrSocketDirNotPrivate} {
		if errors.Is(err, sentinel) {
			t.Errorf("error %q is %q, want none of the socket errors", err, sentinel)
		}
	}
}

func TestListenUnix(t *testing.T) {
	path := testSocketPath(t)
	l, err := ListenUnix(path)
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = l.Close()
		}
	}()

	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != fs.ModeSocket {
		t.Errorf("type of %s is %v, want a socket", path, info.Mode().Type())
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("mode of the socket is %04o, want 0600", perm)
	}

	// For the record (run with -v): the mode a socket has right after bind,
	// before ListenUnix restricts it. It depends on the umask, so nothing
	// is asserted. This window is why the directory has to be private.
	rawPath := filepath.Join(filepath.Dir(path), "raw.sock")
	if raw, err := net.Listen("unix", rawPath); err != nil {
		t.Errorf("net.Listen: %v", err)
	} else {
		if info, err := os.Lstat(rawPath); err != nil {
			t.Errorf("Lstat: %v", err)
		} else {
			t.Logf("mode of a socket right after bind on %s: %04o", runtime.GOOS, info.Mode().Perm())
		}
		_ = raw.Close()
	}

	// It is a working listener.
	accepted := make(chan error, 1)
	go func() {
		conn, err := l.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err
	}()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = conn.Close()
	if err := <-accepted; err != nil {
		t.Fatalf("accept: %v", err)
	}

	// A second listener on the same path is refused, and the first one's
	// socket is left alone.
	if _, err := ListenUnix(path); !errors.Is(err, ErrSocketExists) {
		t.Errorf("second ListenUnix: error %v, want ErrSocketExists", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("the socket is gone after the refused second ListenUnix: %v", err)
	}

	// Close removes the socket file.
	closed = true
	if err := l.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after Close: Lstat error %v, want not exist", err)
	}
}

func TestSocketExists(t *testing.T) {
	// Whatever is at the path, it is reported and not removed. A stale
	// socket is not cleaned up either (that is M2).
	cases := map[string]func(t *testing.T, path string){
		"file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"dir": func(t *testing.T, path string) {
			mkdirMode(t, path, 0o700)
		},
		"dangling_symlink": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(filepath.Dir(path), "nowhere"), path); err != nil {
				t.Fatal(err)
			}
		},
		"stale_socket": func(t *testing.T, path string) {
			l, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			// Close the listener but keep the file, as a killed hub does.
			l.(*net.UnixListener).SetUnlinkOnClose(false)
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
		},
	}
	// One directory for all cases: the subtest names would make the paths
	// too long for macOS.
	dir := filepath.Dir(testSocketPath(t))
	for name, create := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			create(t, path)
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}

			if err := CheckSocketPath(path); !errors.Is(err, ErrSocketExists) {
				t.Errorf("CheckSocketPath: error %v, want ErrSocketExists", err)
			}
			l, err := ListenUnix(path)
			if err == nil {
				_ = l.Close()
			}
			if !errors.Is(err, ErrSocketExists) {
				t.Errorf("ListenUnix: error %v, want ErrSocketExists", err)
			}

			after, err := os.Lstat(path)
			if err != nil {
				t.Fatalf("the existing entry is gone: %v", err)
			}
			if before.Mode() != after.Mode() {
				t.Errorf("mode of the existing entry changed from %v to %v", before.Mode(), after.Mode())
			}
		})
	}
}

func TestSocketPathLimit(t *testing.T) {
	limit := SocketPathLimit()
	if want := len(syscall.RawSockaddrUnix{}.Path) - 1; limit != want {
		t.Errorf("SocketPathLimit() = %d, and sockaddr_un on %s has room for %d", limit, runtime.GOOS, want)
	}

	dir := filepath.Dir(testSocketPath(t))
	pathOfLen := func(n int) string {
		pad := n - len(dir) - 1
		if pad < 1 {
			t.Fatalf("directory %q is too long to build a path of %d bytes", dir, n)
		}
		return filepath.Join(dir, strings.Repeat("a", pad))
	}

	// Exactly at the limit: accepted, and the operating system agrees.
	atLimit := pathOfLen(limit)
	if err := CheckSocketPath(atLimit); err != nil {
		t.Errorf("CheckSocketPath at the limit (%d bytes): %v", limit, err)
	}
	l, err := ListenUnix(atLimit)
	if err != nil {
		t.Fatalf("ListenUnix at the limit (%d bytes): %v", limit, err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}

	// One byte more: refused before anything is created.
	over := pathOfLen(limit + 1)
	if err := CheckSocketPath(over); !errors.Is(err, ErrSocketPathTooLong) {
		t.Errorf("CheckSocketPath over the limit: error %v, want ErrSocketPathTooLong", err)
	}
	l, err = ListenUnix(over)
	if err == nil {
		_ = l.Close()
	}
	if !errors.Is(err, ErrSocketPathTooLong) {
		t.Errorf("ListenUnix over the limit: error %v, want ErrSocketPathTooLong", err)
	}
	if _, err := os.Lstat(over); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("something was created at the path that is too long: Lstat error %v", err)
	}

	// The limit is the real one: without the check, the operating system
	// refuses the longer path itself.
	raw, err := net.Listen("unix", over)
	if err == nil {
		_ = raw.Close()
		t.Errorf("net.Listen accepted a path of %d bytes on %s: SocketPathLimit() is too low", limit+1, runtime.GOOS)
	}
}

func TestSocketDir(t *testing.T) {
	base := t.TempDir()

	t.Run("modes", func(t *testing.T) {
		for _, mode := range []fs.FileMode{0o755, 0o750, 0o710, 0o701, 0o704, 0o770, 0o777} {
			dir := filepath.Join(base, fmt.Sprintf("m%03o", mode))
			mkdirMode(t, dir, mode)
			path := filepath.Join(dir, "h.sock")
			if err := CheckSocketPath(path); !errors.Is(err, ErrSocketDirNotPrivate) {
				t.Errorf("CheckSocketPath in a %04o directory: error %v, want ErrSocketDirNotPrivate", mode, err)
			}
			l, err := ListenUnix(path)
			if err == nil {
				_ = l.Close()
			}
			if !errors.Is(err, ErrSocketDirNotPrivate) {
				t.Errorf("ListenUnix in a %04o directory: error %v, want ErrSocketDirNotPrivate", mode, err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a socket was created in a %04o directory: Lstat error %v", mode, err)
			}
		}
		// The owner's own bits do not matter beyond what the system needs.
		dir := filepath.Join(base, "ok")
		mkdirMode(t, dir, 0o700)
		if err := CheckSocketPath(filepath.Join(dir, "h.sock")); err != nil {
			t.Errorf("CheckSocketPath in a 0700 directory: %v", err)
		}
	})

	t.Run("tempdir_itself", func(t *testing.T) {
		// What t.TempDir() returns is 0755 under the usual umask: a socket
		// directly in it is refused, which is why testSocketPath makes a
		// directory.
		info, err := os.Stat(base)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 == 0 {
			t.Skipf("t.TempDir() has mode %04o here (unusual umask)", info.Mode().Perm())
		}
		if err := CheckSocketPath(filepath.Join(base, "h.sock")); !errors.Is(err, ErrSocketDirNotPrivate) {
			t.Errorf("error %v, want ErrSocketDirNotPrivate", err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		path := filepath.Join(base, "missing", "h.sock")
		for name, err := range map[string]error{
			"CheckSocketPath": CheckSocketPath(path),
			"ListenUnix":      listenError(path),
		} {
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s: error %v, want one that is fs.ErrNotExist", name, err)
			}
			requireNoSocketSentinel(t, err)
		}
		if _, err := os.Lstat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the missing directory was created: Lstat error %v", err)
		}
	})

	t.Run("not_a_directory", func(t *testing.T) {
		file := filepath.Join(base, "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		err := CheckSocketPath(filepath.Join(file, "h.sock"))
		if err == nil {
			t.Fatal("no error for a socket path below a regular file")
		}
		requireNoSocketSentinel(t, err)
	})

	t.Run("root_owned", func(t *testing.T) {
		// The owner check without being root (the Mac, CI): a directory
		// that exists already, belongs to root and has mode 0700, so that
		// only its owner can be what is wrong with it.
		if os.Geteuid() == 0 {
			t.Skip("running as root: other_owner covers the owner check")
		}
		for _, dir := range []string{"/root", "/var/root", "/var/audit", "/private/var/root"} {
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
				continue
			}
			if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Uid != 0 {
				continue
			}
			path := filepath.Join(dir, "h.sock")
			if err := CheckSocketPath(path); !errors.Is(err, ErrSocketDirNotPrivate) {
				t.Errorf("CheckSocketPath in %s: error %v, want ErrSocketDirNotPrivate", dir, err)
			}
			if err := listenError(path); !errors.Is(err, ErrSocketDirNotPrivate) {
				t.Errorf("ListenUnix in %s: error %v, want ErrSocketDirNotPrivate", dir, err)
			}
			return
		}
		t.Skip("no directory here that belongs to root and has mode 0700")
	})

	t.Run("other_owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a directory to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		dir := filepath.Join(base, "other")
		mkdirMode(t, dir, 0o700)
		if err := os.Chown(dir, 12345, -1); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "h.sock")
		if err := CheckSocketPath(path); !errors.Is(err, ErrSocketDirNotPrivate) {
			t.Errorf("CheckSocketPath: error %v, want ErrSocketDirNotPrivate", err)
		}
		if err := listenError(path); !errors.Is(err, ErrSocketDirNotPrivate) {
			t.Errorf("ListenUnix: error %v, want ErrSocketDirNotPrivate", err)
		}
	})
}

// listenError calls ListenUnix, closes the listener if there is one, and
// returns the error.
func listenError(path string) error {
	l, err := ListenUnix(path)
	if err == nil {
		_ = l.Close()
	}
	return err
}

func TestCheckSocketPath(t *testing.T) {
	path := testSocketPath(t)
	dir := filepath.Dir(path)

	// Passing the check creates nothing.
	if err := CheckSocketPath(path); err != nil {
		t.Fatalf("CheckSocketPath: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("CheckSocketPath created %d entries in %s", len(entries), dir)
	}

	// Paths that do not name a file. "@name" and a name that starts with
	// NUL would be an abstract socket on Linux, which has no file and no
	// permissions. They are refused as such, whatever the directory is.
	for _, bad := range []string{"", "@hub", "\x00hub", filepath.Join(dir, "h\x00.sock")} {
		err := CheckSocketPath(bad)
		if !errors.Is(err, errSocketPathInvalid) {
			t.Errorf("CheckSocketPath(%q): error %v, want %q", bad, err, errSocketPathInvalid)
		}
		requireNoSocketSentinel(t, err)
		if err := listenError(bad); err == nil {
			t.Errorf("ListenUnix(%q): no error", bad)
		}
	}
}
