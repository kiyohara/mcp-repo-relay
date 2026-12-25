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
)

// Errors of [ListenUnix] and [CheckSocketPath]. Test for them with errors.Is;
// the returned errors add details such as the path.
var (
	// ErrSocketExists: something already exists at the socket path (a
	// socket, a file, a symlink, anything). Nothing is removed.
	ErrSocketExists = errors.New("socket path already exists")
	// ErrSocketPathTooLong: the path does not fit into a unix socket address
	// on this operating system.
	ErrSocketPathTooLong = errors.New("socket path is too long")
	// ErrSocketDirNotPrivate: the directory that would hold the socket is
	// owned by someone else, or its mode lets the group or others in.
	ErrSocketDirNotPrivate = errors.New("socket directory must be owned by the current user and not accessible to others")
)

// errSocketPathInvalid is returned for an empty path, for a path that starts
// with "@" and for a path that contains a NUL byte. Linux turns a name that
// starts with "@" or NUL into an abstract socket: one that has no file and
// therefore no permissions.
var errSocketPathInvalid = errors.New("socket path must name a file")

// socketMode is the mode of the socket file: the current user only.
const socketMode fs.FileMode = 0o600

// SocketPathLimit returns the longest socket path, in bytes, that the
// operating system accepts: the size of sockaddr_un.sun_path without the
// terminating NUL. It is 108-1 on Linux and 104-1 on macOS and the BSDs.
// [CheckSocketPath] refuses a longer path; the relay uses it to choose the
// place of the socket (docs/dev/design/m2-relay/ §4.4).
func SocketPathLimit() int {
	if runtime.GOOS == "linux" {
		return 107
	}
	return 103
}

// ListenUnix listens on a new unix socket at path and makes it readable and
// writable by the current user only (mode 0600).
//
// It first does the checks of [CheckSocketPath]. The directory has to be
// private because the socket exists with the mode the umask gives it for a
// moment, between bind and chmod; in a directory that nobody else can enter,
// nobody else can connect during that moment.
//
// Closing the returned listener removes the socket file.
func ListenUnix(path string) (net.Listener, error) {
	if err := CheckSocketPath(path); err != nil {
		return nil, err
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			// Something appeared between the check and the bind.
			return nil, fmt.Errorf("%w: %s", ErrSocketExists, path)
		}
		return nil, fmt.Errorf("listen on socket: %w", err)
	}
	if err := os.Chmod(path, socketMode); err != nil {
		_ = l.Close()
		return nil, fmt.Errorf("restrict socket permissions: %w", err)
	}
	return l, nil
}

// CheckSocketPath does the checks of [ListenUnix] without creating anything:
//
//   - The path fits into a socket address ([ErrSocketPathTooLong]).
//   - The directory of the path is owned by the current user and its mode has
//     no bits for the group or others ([ErrSocketDirNotPrivate]).
//   - Nothing exists at the path ([ErrSocketExists]). Whatever is there is
//     left alone, also a stale socket.
//
// When the directory does not exist the error is the one from the operating
// system (errors.Is(err, fs.ErrNotExist) is true) and none of the three.
//
// Only the directory itself is looked at, and a symlink in its place is
// followed: the directories above it are not checked. Whoever chooses the
// path has to choose one below a directory of the current user (the state
// directory is).
func CheckSocketPath(path string) error {
	if path == "" || strings.HasPrefix(path, "@") || strings.ContainsRune(path, 0) {
		return errSocketPathInvalid
	}
	if n, limit := len(path), SocketPathLimit(); n > limit {
		return fmt.Errorf("%w: %d bytes, and the limit on this system is %d", ErrSocketPathTooLong, n, limit)
	}

	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("check socket directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("check socket directory: %w", &fs.PathError{Op: "stat", Path: dir, Err: syscall.ENOTDIR})
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("check socket directory: cannot tell the owner of %s", dir)
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %s is owned by another user", ErrSocketDirNotPrivate, dir)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o", ErrSocketDirNotPrivate, dir, perm)
	}

	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%w: %s", ErrSocketExists, path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check socket path: %w", err)
	}
	return nil
}
