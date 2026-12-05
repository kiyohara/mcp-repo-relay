package state

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	// startFailedName is the record of a failed start.
	startFailedName = "start-failed"
	// maxStartFailedRecord bounds what is read of that record.
	maxStartFailedRecord = 4 << 10
)

// Lock is the flock (LOCK_EX) on hub.lock. While some process holds it, a
// hub of the key is alive: starting, running or stopping
// (docs/design/m2-relay.md §5.1). hub.lock is never removed by anyone:
// a relay that opened a new file at the same path could take a lock on it
// while the hub still holds the lock on the old one.
type Lock struct{ f *os.File }

// TryLock tries to take the lock without waiting (LOCK_NB). When another
// open file description holds it, l is nil and ok is false, which is not an
// error. The file is created with mode 0600 when it is missing.
func (d *Dir) TryLock() (l *Lock, ok bool, err error) {
	// os.OpenFile sets close-on-exec: only a file handed over explicitly
	// (exec.Cmd.ExtraFiles) reaches a child.
	f, err := os.OpenFile(d.LockPath(), os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return nil, false, fmt.Errorf("open the lock file: %w", err)
	}
	locked, err := flockNB(f)
	if err != nil || !locked {
		_ = f.Close()
		if err != nil {
			return nil, false, fmt.Errorf("take the lock: %w", err)
		}
		return nil, false, nil
	}
	return &Lock{f: f}, true, nil
}

// flockNB takes an exclusive flock on f without waiting. locked is false
// when someone else holds it.
func flockNB(f *os.File) (locked bool, err error) {
	raw, err := f.SyscallConn()
	if err != nil {
		return false, err
	}
	var flockErr error
	if err := raw.Control(func(fd uintptr) {
		for {
			flockErr = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB)
			if !errors.Is(flockErr, syscall.EINTR) {
				return
			}
		}
	}); err != nil {
		return false, err
	}
	switch {
	case flockErr == nil:
		return true, nil
	case errors.Is(flockErr, syscall.EWOULDBLOCK):
		return false, nil
	default:
		return false, flockErr
	}
}

// File returns the open lock file, to hand to the hub in
// exec.Cmd.ExtraFiles (docs/design/m2-relay.md §5.1). The flock belongs to
// the open file description, which the hub's descriptor then shares.
func (l *Lock) File() *os.File { return l.f }

// Close closes this process's descriptor of the lock file. It does not
// unlock (no LOCK_UN, which would release the lock for the hub too): once
// the file has been handed to a hub, the hub keeps holding the lock until
// it exits. Without a hub, closing releases the lock.
func (l *Lock) Close() error { return l.f.Close() }

// MarkStartFailed writes the record of a failed start to <Path>/start-failed
// (mode 0600, replaced with a rename): one line, made of the time in UTC
// (RFC 3339 with nanoseconds), a space, and what, which tells how the hub
// ended (its exit code, or "timeout"; the caller chooses the words). what
// must be one line, not empty. Only a relay that holds the lock calls it
// (docs/design/m2-relay.md §5.8).
//
// The time in the line is for people; [Dir.StartFailedSince] compares the
// modification time of the file.
func (d *Dir) MarkStartFailed(what string) error {
	if what == "" || strings.ContainsAny(what, "\r\n") {
		return fmt.Errorf("invalid start failure %q: want one line", what)
	}
	line := time.Now().UTC().Format(time.RFC3339Nano) + " " + what + "\n"
	return d.writeFileAtomic(startFailedName, []byte(line))
}

// ClearStartFailed removes the record of a failed start. A missing record is
// not an error.
func (d *Dir) ClearStartFailed() error {
	err := os.Remove(filepath.Join(d.Path, startFailedName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", startFailedName, err)
	}
	return nil
}

// StartFailedSince reports whether the record of a failed start was written
// at t or later, by the modification time of the file, and returns its line
// then (without the line break; "<time> <what>", as [Dir.MarkStartFailed]
// wrote it). Without a record, or with an older one, it returns false and "".
func (d *Dir) StartFailedSince(t time.Time) (bool, string, error) {
	path := filepath.Join(d.Path, startFailedName)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("check %s: %w", startFailedName, err)
	}
	if info.ModTime().Before(t) {
		return false, "", nil
	}
	data, err := d.readSmallFile(startFailedName, maxStartFailedRecord)
	if errors.Is(err, fs.ErrNotExist) {
		// Removed between the two looks: the hub became ready meanwhile.
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("read %s: %w", startFailedName, err)
	}
	line, _, _ := bytes.Cut(data, []byte("\n"))
	return true, string(line), nil
}
