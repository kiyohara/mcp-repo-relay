package ops

import (
	"errors"
	"math"
	"syscall"
)

// The range of a pid of a record or a health answer that is looked at: 0 is
// no process, 1 is init (as in internal/state), and pid_t is a signed 32-bit
// integer on Linux and macOS, so a larger value would be cut to another pid
// (or a process group) by kill(2).
const (
	minPID = 2
	maxPID = math.MaxInt32
)

// validPID reports whether pid is in the range of a process that may be
// looked at (minPID to maxPID).
func validPID[T int | int64](pid T) bool {
	return int64(pid) >= minPID && int64(pid) <= maxPID
}

// pidState is what signal 0 tells of a pid of a record.
type pidState int

const (
	pidUnknown pidState = iota // it could not be told
	pidExists                  // a process has the pid: maybe another one that reused it
	pidGone                    // no process has the pid
)

// lookPID tells whether a process with pid exists, with signal 0
// (kill(pid, 0)), which delivers nothing (docs/dev/design/m3-lifecycle/ §2.2,
// §13.2: of the two ways the memo allows, the simpler one, the same on Linux
// and macOS). A pid out of the range of validPID is never looked at (it is
// unknown): 0 and negative values would be a process group or every process,
// 1 is init, and a value over the range of pid_t would be cut to another pid.
// EPERM means that the process exists and belongs to another user. A zombie
// exists too.
func lookPID(pid int) pidState {
	if !validPID(pid) {
		return pidUnknown
	}
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM):
		return pidExists
	case errors.Is(err, syscall.ESRCH):
		return pidGone
	}
	return pidUnknown
}
