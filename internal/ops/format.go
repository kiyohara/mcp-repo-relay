package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// errorClass returns fixed words for an error of internal/state, or of the
// operating system, without its text: the text and the chain of an error of
// internal/state may hold a path read from a record (§10.2; PR #76, Known
// limits).
func errorClass(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, state.ErrNotPrivate):
		return "it is not private to the user (another owner, or bits for the group or others)"
	case errors.Is(err, fs.ErrNotExist):
		return "it does not exist"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.ELOOP):
		return "it is a symbolic link, or there are too many of them"
	case errors.Is(err, syscall.ENOTDIR):
		return "a part of the path is not a directory"
	case errors.Is(err, syscall.EISDIR):
		return "it is a directory"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return "the name is too long"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &errno):
		return fmt.Sprintf("system error %d", int(errno))
	}
	return classOther
}

// classOther is the class of an error that no other class fits.
const classOther = "it cannot be used (it is not what the program expects)"

// recordClass is errorClass for an error of ReadMeta or ReadLeftovers: a
// record that breaks a rule of §3.1 has no class of the operating system.
func recordClass(err error) string {
	if c := errorClass(err); c != classOther {
		return c
	}
	return "it is not a valid record of this state directory (it was left as it is)"
}

// timeText writes t in UTC, to the second.
func timeText(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// sizeText writes a size of a file in bytes, KiB, MiB or GiB.
func sizeText(n int64) string {
	const unit = 1024
	switch {
	case n < unit:
		return fmt.Sprintf("%dB", n)
	case n < unit*unit:
		return fmt.Sprintf("%.1fKiB", float64(n)/unit)
	case n < unit*unit*unit:
		return fmt.Sprintf("%.1fMiB", float64(n)/(unit*unit))
	}
	return fmt.Sprintf("%.1fGiB", float64(n)/(unit*unit*unit))
}

// trackOutput returns o with its Stdout and Stderr wrapped so that the first
// write that fails is kept (later writes to that writer are not tried), and
// a function that reports whether a write failed. A command that wrote less
// than it meant to ends with ExitIncomplete (§7.6).
func trackOutput(o Options) (Options, func() bool) {
	out := &trackedWriter{w: o.Stdout}
	errOut := &trackedWriter{w: o.Stderr}
	o.Stdout, o.Stderr = out, errOut
	return o, func() bool { return out.err != nil || errOut.err != nil }
}

// trackedWriter passes writes on to w and keeps the first error.
type trackedWriter struct {
	w   io.Writer
	err error
}

func (t *trackedWriter) Write(p []byte) (int, error) {
	if t.err != nil {
		return 0, t.err
	}
	n, err := t.w.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		t.err = err
	}
	return n, err
}

// errLine writes one line to w with the prefix of the cli.
func errLine(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, errorPrefix+format+"\n", args...)
}
