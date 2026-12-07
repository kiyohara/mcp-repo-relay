package state

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenPrivateClearsNonblock(t *testing.T) {
	// OpenPrivate opens with O_NONBLOCK and clears it on the open file. The
	// flag is read back with fcntl(F_GETFL) (on linux only: the syscall
	// package of darwin has no exported fcntl).
	path := filepath.Join(t.TempDir(), "file")
	writeMode(t, path, []byte("x"), 0o600)
	f, err := OpenPrivate(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	raw, err := f.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var flags uintptr
	var errno syscall.Errno
	if err := raw.Control(func(fd uintptr) {
		flags, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFL, 0)
	}); err != nil {
		t.Fatal(err)
	}
	if errno != 0 {
		t.Fatal(errno)
	}
	if flags&syscall.O_NONBLOCK != 0 {
		t.Errorf("O_NONBLOCK is still set (flags %#x)", flags)
	}
}
