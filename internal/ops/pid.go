package ops

import (
	"errors"
	"syscall"
)

// pidState is what signal 0 tells of a pid of a record.
type pidState int

const (
	pidUnknown pidState = iota // it could not be told
	pidExists                  // a process has the pid: maybe another one that reused it
	pidGone                    // no process has the pid
)

// lookPID tells whether a process with pid exists, with signal 0
// (kill(pid, 0)), which delivers nothing (docs/design/m3-lifecycle.md §2.2,
// §13.2: of the two ways the memo allows, the simpler one, the same on Linux
// and macOS). A pid below 2 is never looked at: 0 and -1 would be a process
// group or every process, and 1 is init. EPERM means that the process exists
// and belongs to another user. A zombie exists too.
func lookPID(pid int) pidState {
	if pid < minPID {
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
