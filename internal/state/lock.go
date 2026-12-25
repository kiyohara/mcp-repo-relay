package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// startFailedName is the record of a failed start.
	startFailedName = "start-failed"
	// maxStartFailedRecord bounds what is read of that record. A record
	// written by MarkStartFailed is about 45 bytes.
	maxStartFailedRecord = 4 << 10
	// maxExitCode is the largest exit code in a start failure.
	maxExitCode = 255
)

// errStartFailure is returned for a start failure that is not one of the
// recorded forms. It does not quote what was given.
var errStartFailure = errors.New(`invalid start failure: want "exit <code>" (0 to 255), "timeout" or "signal"`)

// Lock is the flock (LOCK_EX) on hub.lock. While some process holds it, a
// hub of the key is alive: starting, running or stopping
// (docs/dev/design/m2-relay/ §5.1). hub.lock is never removed by anyone:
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
		return nil, false, pathError("open the lock file", d.LockPath(), err)
	}
	locked, err := flockNB(f)
	if err != nil || !locked {
		_ = f.Close()
		if err != nil {
			return nil, false, pathError("take the lock", d.LockPath(), err)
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
// exec.Cmd.ExtraFiles (docs/dev/design/m2-relay/ §5.1). The flock belongs to
// the open file description, which the hub's descriptor then shares.
func (l *Lock) File() *os.File { return l.f }

// Close closes this process's descriptor of the lock file. It does not
// unlock (no LOCK_UN, which would release the lock for the hub too): once
// the file has been handed to a hub, the hub keeps holding the lock until
// it exits. Without a hub, closing releases the lock. Closing again gives
// an error that is fs.ErrClosed.
func (l *Lock) Close() error {
	if err := l.f.Close(); err != nil {
		return opError("close the lock file", err)
	}
	return nil
}

// MarkStartFailed writes the record of a failed start to <Path>/start-failed
// (mode 0600, replaced with a rename). Only a relay that holds the lock
// calls it (docs/dev/design/m2-relay/ §5.7, §5.8).
//
// what tells how the hub ended, in one of three forms: "exit <code>", the
// exit code of the hub in decimal (0 to 255, no leading zeros);
// "timeout", the wait for the hub ran out; "signal", the hub ended on a
// signal and has no exit code. Anything else is an error that does not
// quote what.
//
// The record is one line: the time of the call in UTC (RFC 3339 with
// nanoseconds), a space, and what. [Dir.StartFailedSince] compares that
// time, from the clock of this process. The file also gets it as its
// modification time, which is not compared: a file system may keep it only
// to the second.
func (d *Dir) MarkStartFailed(what string) error {
	if !validStartFailure(what) {
		return errStartFailure
	}
	now := time.Now()
	line := now.UTC().Format(time.RFC3339Nano) + " " + what + "\n"
	return d.writeFileAtomic(startFailedName, []byte(line), now)
}

// validStartFailure reports whether what is one of the forms of
// [Dir.MarkStartFailed].
func validStartFailure(what string) bool {
	switch what {
	case "timeout", "signal":
		return true
	}
	code, ok := strings.CutPrefix(what, "exit ")
	if !ok || code == "" || len(code) > 3 || (len(code) > 1 && code[0] == '0') {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(code)
	return err == nil && n <= maxExitCode
}

// ClearStartFailed removes the record of a failed start. A missing record is
// not an error.
func (d *Dir) ClearStartFailed() error {
	path := filepath.Join(d.Path, startFailedName)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pathError("remove", path, err)
	}
	return nil
}

// StartFailedSince reports whether the record of a failed start was written
// at t or later, by the time in its line (not the modification time of the
// file, which a file system may keep only to the second), and returns the
// line then (without the line break; "<time> <what>", as
// [Dir.MarkStartFailed] wrote it, so that what is strings.Cut(line, " ")).
// Without a record, or with an older one, it returns false and "".
//
// A record that cannot be read, or that [Dir.MarkStartFailed] would not have
// written, is an error, whatever its time; the error does not quote it. The
// caller treats such an error as "do not start the hub again" and reports
// it (docs/dev/design/m2-relay/ §5.8).
//
// It assumes that only the current user can write in the state directory
// ([Open] checks that it is owned by the current user and that the group
// and others have no bits), and that only [Dir.MarkStartFailed] puts
// start-failed there, as a regular file with a rename. So a missing file is
// taken as "no record". The file is opened with [OpenPrivate]: a symbolic
// link, a FIFO, or a file that is not private is an error.
//
// The time in the line is taken before the rename, and the clock may be
// set back: a relay that starts to wait in between can take a fresh record
// for an old one. It then starts the hub once more (one more approval); this
// is accepted (§5.8).
func (d *Dir) StartFailedSince(t time.Time) (bool, string, error) {
	path := filepath.Join(d.Path, startFailedName)
	data, err := d.readSmallFile(startFailedName, maxStartFailedRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	line, ok := strings.CutSuffix(string(data), "\n")
	field, what, cut := strings.Cut(line, " ")
	if !ok || !cut || strings.Contains(line, "\n") || !validStartFailure(what) {
		return false, "", fmt.Errorf("the record %q is not one that a relay writes; remove it", path)
	}
	stamp, err := time.Parse(time.RFC3339Nano, field)
	if err != nil || stamp.UTC().Format(time.RFC3339Nano) != field {
		return false, "", fmt.Errorf("the record %q is not one that a relay writes; remove it", path)
	}
	if stamp.Before(t) {
		return false, "", nil
	}
	return true, line, nil
}
