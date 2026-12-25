package state

import (
	"fmt"
	"os"
	"syscall"
)

// OpenPrivate opens path for reading without blocking (O_NONBLOCK) and
// without following a symbolic link (O_NOFOLLOW). On the open file it checks
// that it is a regular file of the current user whose group and other bits
// are all 0, and then clears O_NONBLOCK.
//
// It is how the files in a state directory are read (docs/dev/design/m3-lifecycle/
// §9.2): a FIFO does not stop the reader (the open does not wait for a
// writer, and the check on the open file refuses it), and a symbolic link,
// with or without a target, is refused (the error is ELOOP, so it is not
// fs.ErrNotExist). [ErrNotPrivate] comes only from the checks on the open
// file: a file of another user, or one with bits for the group or others,
// that could be opened. A file that cannot be opened fails before the
// checks, with the error of the open (permission denied, say: a file of
// another user that the current user may not read, or a file of the current
// user of mode 0040). The errors name path and give a fixed class of the
// cause; they quote nothing of the file.
func OpenPrivate(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, pathError("read", path, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, pathError("read", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file", path)
	}
	stat, isStat := info.Sys().(*syscall.Stat_t)
	if !isStat {
		return nil, fmt.Errorf("cannot tell the owner of %q", path)
	}
	if int(stat.Uid) != os.Geteuid() {
		return nil, fmt.Errorf("%w: %q is owned by another user", ErrNotPrivate, path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("%w: %q has mode %04o; remove the permissions of the group and others from it (chmod go-rwx)", ErrNotPrivate, path, perm)
	}
	if err := setBlocking(f); err != nil {
		return nil, pathError("read", path, err)
	}
	ok = true
	return f, nil
}

// setBlocking clears O_NONBLOCK on the descriptor of f, a regular file. A
// regular file is not in the poller of the runtime (on darwin os.OpenFile
// leaves it out; on linux epoll refuses it), so the flag is only what
// open(2) set, and the runtime does not rely on it.
func setBlocking(f *os.File) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var setErr error
	if err := raw.Control(func(fd uintptr) {
		setErr = syscall.SetNonblock(int(fd), false)
	}); err != nil {
		return err
	}
	return setErr
}
