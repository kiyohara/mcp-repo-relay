package state

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

// fsError is an error of this package that has a cause from another
// package (mostly the operating system). Its text is made here only: what
// was being done, the path when there is one, and a fixed class of the
// cause. The relay writes these errors to stderr, where the words of other
// packages do not belong (docs/dev/design/m2-relay/ §3.2); the cause stays
// available to errors.Is and errors.As.
type fsError struct {
	msg string
	err error
}

func (e *fsError) Error() string { return e.msg }
func (e *fsError) Unwrap() error { return e.err }

// pathError returns an fsError for doing what with path. The path is one
// that the relay may show: the root, the config path, the state directory
// or a socket path (§3.2).
func pathError(what, path string, err error) error {
	return &fsError{msg: fmt.Sprintf("%s %q: %s", what, path, errorClass(err)), err: err}
}

// opError returns an fsError for doing what, without a path.
func opError(what string, err error) error {
	return &fsError{msg: what + ": " + errorClass(err), err: err}
}

// errorClass returns fixed words for err. An error that none of the
// classes fit gives its number (for a system error) or its type.
func errorClass(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "does not exist"
	case errors.Is(err, fs.ErrExist):
		return "already exists"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, fs.ErrClosed):
		return "already closed"
	case errors.Is(err, syscall.ENOTDIR):
		return "a part of the path is not a directory"
	case errors.Is(err, syscall.EISDIR):
		return "is a directory"
	case errors.Is(err, syscall.ELOOP):
		return "too many levels of symbolic links"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return "name too long"
	case errors.Is(err, syscall.ENOSPC):
		return "no space left on the device"
	case errors.Is(err, syscall.EROFS):
		return "read-only file system"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &errno):
		return fmt.Sprintf("system error %d", int(errno))
	default:
		return fmt.Sprintf("failed (%T)", err)
	}
}
