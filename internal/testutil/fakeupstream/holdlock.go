package fakeupstream

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// The -hold-lock DIR flag of the process (docs/dev/design/m3-lifecycle/ §11.1
// and §11.4) lets a test see whether one particular upstream process still
// runs, and end it, without a signal to its pid:
//
//   - Before it listens, the process takes an exclusive flock on
//     DIR/<its pid>.lock and keeps it until it exits. Once the port answers,
//     the lock is held; when the lock can be taken, the process has ended (or
//     is past its last step). The file stays.
//   - When DIR/stop appears, the process stops as on SIGTERM, with status 0.
//     Every process that holds a lock in DIR stops; a stop file that is there
//     at the start stops the process as soon as it listens.
//   - A write to a closed stdout or stderr fails, and does not end the
//     process with SIGPIPE: the upstream outlives a hub that was killed and
//     with it the reader of its output.
//
// SIGTERM and SIGINT still stop it as without the flag.

// HoldLockFlag is the flag that turns the behaviour on. Its value is an
// absolute path of an existing directory.
const HoldLockFlag = "-hold-lock"

// StopFileName is the name of the file in the directory of [HoldLockFlag]
// that stops the processes; [RequestStop] creates it.
const StopFileName = "stop"

// stopPoll is how often the process looks for the stop file.
const stopPoll = 20 * time.Millisecond

// HoldLockArgs returns [ChildArgs] followed by [HoldLockFlag] dir. An empty
// dir is passed on as it is, and the process rejects it (exit code 2).
func HoldLockArgs(host string, port int, dir string) []string {
	return append(ChildArgs(host, port), HoldLockFlag, dir)
}

// flockRetry calls flock(2) and retries when a signal interrupts it.
func flockRetry(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// LockPath returns the lock file of the process pid in dir.
func LockPath(dir string, pid int) string {
	return filepath.Join(dir, strconv.Itoa(pid)+".lock")
}

// HoldsLock reports whether the process pid, started with [HoldLockFlag]
// dir, still holds its lock, that is whether it still runs. It fails when
// the lock file does not exist (an error that matches fs.ErrNotExist): the
// process never got as far as taking it, or pid is not one of dir. It sends
// nothing to the process.
func HoldsLock(dir string, pid int) (bool, error) {
	f, err := os.Open(LockPath(dir, pid))
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	// Shared: two looks at the same file at once do not take each other for
	// the process; only its exclusive lock blocks this one.
	switch err := flockRetry(f, syscall.LOCK_SH|syscall.LOCK_NB); {
	case err == nil:
		// Closing the file releases it at once.
		return false, nil
	case errors.Is(err, syscall.EWOULDBLOCK):
		return true, nil
	default:
		return false, fmt.Errorf("fakeupstream: flock %s: %w", f.Name(), err)
	}
}

// RequestStop creates the stop file in dir: every process started with
// [HoldLockFlag] dir stops.
func RequestStop(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, StopFileName), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// holdLock takes the lock of this process in dir. The caller keeps the file
// open (and reachable) until the process ends.
func holdLock(dir string) (*os.File, error) {
	if dir == "" {
		return nil, fmt.Errorf("%s needs a directory, got an empty value", HoldLockFlag)
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%s must be an absolute path, got %q", HoldLockFlag, dir)
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("%s: %w", HoldLockFlag, err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("%s: %s is not a directory", HoldLockFlag, dir)
	}
	f, err := os.OpenFile(LockPath(dir, os.Getpid()), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", HoldLockFlag, err)
	}
	// Blocking: a test that looks with HoldsLock holds a shared lock only for
	// a moment.
	if err := flockRetry(f, syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: flock: %w", HoldLockFlag, err)
	}
	return f, nil
}

// watchStop returns a channel that is closed when the stop file appears in
// dir.
func watchStop(dir string) <-chan struct{} {
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(stopPoll)
		defer ticker.Stop()
		for {
			if _, err := os.Stat(filepath.Join(dir, StopFileName)); err == nil {
				close(stop)
				return
			}
			<-ticker.C
		}
	}()
	return stop
}
