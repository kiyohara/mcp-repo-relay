package ops

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// lookPIDFunc is lookPID; the tests replace it, so that they never look at
// the pid of a process that they have reaped.
var lookPIDFunc = lookPID

// beforeSecondProbe is nil except in tests: readView calls it with the
// directory after it has read the records and before its second look at the
// lock, so that a test can change the lock in between (§5.4).
var beforeSecondProbe func(d *state.Dir)

// probe is one look at hub.lock (state.ProbeLock).
type probe struct {
	state state.LockState // 0 when err is set
	err   error
}

// held reports whether the lock was held.
func (p probe) held() bool { return p.err == nil && p.state == state.LockHeld }

// free reports whether nobody held the lock, or there was none.
func (p probe) free() bool {
	return p.err == nil && (p.state == state.LockFree || p.state == state.LockMissing)
}

// metaClass is how the upstream of meta.json is told (§5.4, §7.2).
type metaClass int

const (
	// metaNothing: no meta.json, one that cannot be used, or an upstream that
	// is none (and no answer of another hub): nothing to tell of it.
	metaNothing metaClass = iota
	// metaLeft: the lock was free both before and after the records were
	// read, or missing both times, and the upstream is not none: it may be
	// left (§5.4).
	metaLeft
	// metaCurrent: the lock was held both times, and the upstream is of the
	// hub that holds it (its health has the pid of the record, or no health
	// answer says otherwise).
	metaCurrent
	// metaOther: a hub of the key answered with another pid than the record
	// (pidMismatch), whatever the lock did and whatever the upstream of the
	// record is: the record is of another hub (§7.2).
	metaOther
	// metaUnknown: the two looks at the lock did not give the same state
	// (held and free, missing and free: a hub or a relay came or went), or
	// it could not be looked at: it cannot be told whether the upstream is
	// left (§5.4). No guidance is given.
	metaUnknown
)

// view is what a command sees of one state directory, read in the order of
// §5.4: the lock, meta.json, leftovers, the lock again; then the .rejected
// records, hub.log, and (when a lock was held) the health of the hub.
type view struct {
	target Target

	first, second probe

	meta    *state.Meta
	metaErr error
	left    *state.Leftovers
	leftErr error

	// rejected holds, per record name (meta.json, leftovers), whether its
	// .rejected file exists (Lstat only; it is never read), and rejectedErr
	// the error of a Lstat that failed otherwise.
	rejected    map[string]bool
	rejectedErr map[string]error

	// logSize is the size of hub.log; logState says whether it is there.
	logSize  int64
	logState fileState

	health   healthResult // zero (healthNone) when no look saw the lock held
	metaKind metaClass
}

// fileState is what Lstat told of a file.
type fileState int

const (
	fileMissing fileState = iota
	fileThere
	fileUnknown // Lstat failed otherwise, or it is not a regular file
)

// rejectedNames are the records that a hub may set aside (Y10), in the order
// in which they are shown.
var rejectedNames = []string{state.MetaName, state.LeftoversName}

// readView reads the view of t. It creates, removes and changes nothing; the
// lock is only tried for a moment (ProbeLock), and health is asked only when
// a look saw the lock held.
func readView(ctx context.Context, t Target) *view {
	v := &view{target: t, rejected: map[string]bool{}, rejectedErr: map[string]error{}}
	d := t.Dir
	if d == nil {
		return v
	}
	v.first = lookLock(d)
	v.meta, v.metaErr = d.ReadMeta()
	v.left, v.leftErr = d.ReadLeftovers()
	if beforeSecondProbe != nil {
		beforeSecondProbe(d)
	}
	v.second = lookLock(d)

	for _, name := range rejectedNames {
		_, err := os.Lstat(filepath.Join(d.Path, name+".rejected"))
		switch {
		case err == nil:
			v.rejected[name] = true
		case !errors.Is(err, fs.ErrNotExist):
			v.rejectedErr[name] = err
		}
	}
	switch info, err := os.Lstat(d.LogPath()); {
	case errors.Is(err, fs.ErrNotExist):
		v.logState = fileMissing
	case err != nil || !info.Mode().IsRegular():
		v.logState = fileUnknown
	default:
		v.logState = fileThere
		v.logSize = info.Size()
	}

	if v.first.held() || v.second.held() {
		v.health = lookHealth(ctx, d)
	}
	v.metaKind = v.classifyMeta()
	return v
}

// lookLock is one ProbeLock of d.
func lookLock(d *state.Dir) probe {
	s, err := d.ProbeLock()
	return probe{state: s, err: err}
}

// classifyMeta tells the upstream of meta.json (§5.4). A pid mismatch is
// told first, apart from the rest; then the lock: a look that failed, or two
// looks that differ, leave it unknown before any answer of a hub is taken
// for the record's.
func (v *view) classifyMeta() metaClass {
	m := v.meta
	switch {
	case m == nil:
		return metaNothing
	case v.pidMismatch():
		return metaOther
	case m.Upstream.State == state.UpstreamNone:
		return metaNothing
	case !v.lockKnown(), v.first.state != v.second.state:
		return metaUnknown
	case v.first.free():
		// Free both times, or missing both times.
		return metaLeft
	}
	// Held both times; the hub that answered has the pid of the record, or
	// no answer says whose record it is.
	return metaCurrent
}

// pidMismatch reports whether a hub of the key answered (an answer that
// passed the checks of §7.1) with another pid than meta.json's hub_pid: the
// record is then of another hub, and its STARTED and UPSTREAM are not shown
// as the answering hub's (§7.2).
func (v *view) pidMismatch() bool {
	return v.meta != nil && v.health.answered() && v.health.pid != v.meta.HubPID
}

// lockKnown reports whether both looks at the lock gave a state that is not
// invalid.
func (v *view) lockKnown() bool {
	for _, p := range []probe{v.first, v.second} {
		if p.err != nil || p.state == state.LockInvalid {
			return false
		}
	}
	return true
}

// leftovers returns the entries of leftovers (none when it cannot be used).
func (v *view) leftovers() []state.Leftover {
	if v.left == nil {
		return nil
	}
	return v.left.Entries
}

// dropped returns the dropped count of leftovers.
func (v *view) dropped() int {
	if v.left == nil {
		return 0
	}
	return v.left.Dropped
}

// rowState is the STATE of ps for v (§7.2), and why it is unknown.
func (v *view) rowState() (string, string) {
	t := v.target
	switch {
	case t.Err != nil:
		return stateUnknown, "the state directory cannot be used: " + errorClass(t.Err)
	case t.Dir == nil:
		return stateStopped, ""
	case v.first.err != nil:
		return stateUnknown, "the lock cannot be looked at: " + errorClass(v.first.err)
	case v.second.err != nil:
		return stateUnknown, "the lock cannot be looked at: " + errorClass(v.second.err)
	case v.first.state == state.LockInvalid || v.second.state == state.LockInvalid:
		return stateUnknown, "hub.lock is not a regular file of the user"
	case v.second.held():
		switch v.health.kind {
		case healthOK:
			return stateRunning, ""
		case healthStopping, healthExited:
			return stateStopping, ""
		case healthNone:
			return stateBusy, ""
		case healthNoSocket:
			return stateUnknown, "the socket of the state directory cannot be told: " + errorClass(v.health.socketErr)
		}
		return stateUnknown, "the hub's health answer cannot be used"
	case v.first.held():
		return stateUnknown, "the lock was let go while the records were read; a hub may be stopping"
	case v.first.state != v.second.state:
		return stateUnknown, "hub.lock appeared or went away while the records were read; a relay may be starting a hub"
	case v.metaKind == metaLeft || len(v.leftovers()) > 0:
		return stateLeft, ""
	}
	return stateStopped, ""
}

// The values of the STATE column of ps (§7.2).
const (
	stateRunning  = "running"
	stateStopping = "stopping"
	stateBusy     = "busy"
	stateLeft     = "left"
	stateStopped  = "stopped"
	stateUnknown  = "unknown"
)

// worthShowing reports whether ps shows v: every row but one of a directory
// whose lock was free both times or missing both times, with no upstream of
// meta.json that is not none, no entry or dropped count in leftovers, no
// .rejected, no record that cannot be used and no error (§7.2; O-3's O2). A
// lock file that appeared or went away between the two looks is a change,
// and its row (unknown) is shown.
func (v *view) worthShowing() bool {
	t := v.target
	if t.Err != nil || t.Dir == nil {
		return t.Err != nil
	}
	return !v.first.free() || !v.second.free() || v.first.state != v.second.state ||
		v.metaKind != metaNothing ||
		len(v.leftovers()) > 0 || v.dropped() > 0 ||
		len(v.rejected) > 0 || len(v.rejectedErr) > 0 ||
		v.metaErr != nil || v.leftErr != nil || v.logState == fileUnknown
}

// upstreamText describes an upstream of a record: "exec pid=<pid>", "exec
// (pending)", "docker <name>" or "-".
func upstreamText(kind string, u state.MetaUpstream) string {
	switch {
	case u.State == state.UpstreamNone:
		return "-"
	case kind == "docker":
		return fmt.Sprintf("docker %q", u.Container)
	case u.State == state.UpstreamPending:
		return "exec (pending)"
	}
	return fmt.Sprintf("exec pid=%d", u.PID)
}

// pidText describes what signal 0 told of pid (§5.4): s.
func pidText(what string, pid int, s pidState) string {
	switch s {
	case pidExists:
		return fmt.Sprintf("%s pid %d exists (it may be another process that reused the pid)", what, pid)
	case pidGone:
		return fmt.Sprintf("%s pid %d does not exist", what, pid)
	}
	return fmt.Sprintf("%s pid %d: it cannot be told whether it exists", what, pid)
}

// leftText describes an upstream that may be left (§5.4): the hub that
// started it, and what can be told of it without Docker. The docker container
// is described by the caller (ps: not checked; doctor: what docker ps told).
// Guidance is given only for an exec pid that exists: a way to look at it
// that shows neither the arguments nor the environment.
func leftText(hubPID int, started, name, kind string, u state.MetaUpstream) string {
	head := fmt.Sprintf("hub pid %d (started %s), server %q", hubPID, started, name)
	switch {
	case kind == "docker":
		text := fmt.Sprintf("%s, docker container %q", head, u.Container)
		if u.State == state.UpstreamRunning {
			text += "; " + pidText("docker CLI", u.PID, lookPIDFunc(u.PID))
		}
		return text
	case u.State == state.UpstreamPending:
		return head + ", exec: an upstream whose pid is unknown may be running"
	}
	s := lookPIDFunc(u.PID)
	text := head + ", exec: " + pidText("upstream", u.PID, s)
	if s == pidExists {
		text += fmt.Sprintf("; to tell whether it is the upstream, look at its start time and command name with: ps -p %d -o lstart=,comm=", u.PID)
	}
	return text
}

// leftItem is one upstream that may be left: an entry of leftovers, or the
// upstream of meta.json when it is metaLeft.
type leftItem struct {
	source   string // state.LeftoversName or state.MetaName
	hubPID   int
	started  string
	name     string
	kind     string
	upstream state.MetaUpstream
}

// leftItems returns what may be left in v, oldest first: the entries of
// leftovers, then the upstream of meta.json when it is metaLeft. An entry
// with the hub pid and start time of meta.json is told once (§5.4).
func (v *view) leftItems() []leftItem {
	var items []leftItem
	for _, e := range v.leftovers() {
		items = append(items, leftItem{source: state.LeftoversName, hubPID: e.HubPID, started: timeText(e.Started), name: e.Name, kind: e.Kind, upstream: e.Upstream})
	}
	if m := v.meta; v.metaKind == metaLeft {
		dup := false
		for _, e := range v.leftovers() {
			if e.HubPID == m.HubPID && e.Started.Equal(m.Started) {
				dup = true
			}
		}
		if !dup {
			items = append(items, leftItem{source: state.MetaName, hubPID: m.HubPID, started: timeText(m.Started), name: m.Name, kind: m.Kind, upstream: m.Upstream})
		}
	}
	return items
}

// noteLines are the lines that ps and doctor show under a state directory,
// besides what may be left: the record of meta.json when it is not left and
// not the current one, the dropped count, the .rejected records, the records
// that cannot be used, and hub.log when it cannot be looked at.
func (v *view) noteLines() []string {
	var lines []string
	if m := v.meta; m != nil {
		switch v.metaKind {
		case metaOther:
			lines = append(lines, fmt.Sprintf("%s is the record of another hub (pid %d, started %s): upstream %s", state.MetaName, m.HubPID, timeText(m.Started), upstreamText(m.Kind, m.Upstream)))
		case metaUnknown:
			why := "the lock changed while the records were read; a hub may be starting or stopping"
			if !v.lockKnown() {
				why = "the lock cannot be looked at"
			}
			lines = append(lines, fmt.Sprintf("%s: hub pid %d (started %s), upstream %s: it cannot be told whether it is left (%s)", state.MetaName, m.HubPID, timeText(m.Started), upstreamText(m.Kind, m.Upstream), why))
		}
	}
	if n := v.dropped(); n > 0 {
		lines = append(lines, fmt.Sprintf("%s: %d older entries were dropped (at most %d are kept)", state.LeftoversName, n, state.MaxLeftovers))
	}
	if len(v.leftovers()) > 0 || v.dropped() > 0 {
		lines = append(lines, fmt.Sprintf("once what may be left is dealt with, and no session uses the server, remove %q", filepath.Join(v.target.Path, state.LeftoversName)))
	}
	for _, name := range rejectedNames {
		path := filepath.Join(v.target.Path, name+".rejected")
		if v.rejected[name] {
			lines = append(lines, fmt.Sprintf("%q exists: a record that could not be used was set aside (its content is not read)", path))
		}
		if err := v.rejectedErr[name]; err != nil {
			lines = append(lines, fmt.Sprintf("%q cannot be looked at: %s", path, errorClass(err)))
		}
	}
	for _, r := range []struct {
		name string
		err  error
	}{{state.MetaName, v.metaErr}, {state.LeftoversName, v.leftErr}} {
		if r.err != nil {
			lines = append(lines, fmt.Sprintf("%q cannot be used: %s", filepath.Join(v.target.Path, r.name), recordClass(r.err)))
		}
	}
	if v.logState == fileUnknown {
		lines = append(lines, fmt.Sprintf("%q cannot be looked at, or is not a regular file", filepath.Join(v.target.Path, "hub.log")))
	}
	return lines
}
