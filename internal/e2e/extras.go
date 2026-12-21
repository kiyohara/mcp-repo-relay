package e2e

// This file holds three entries for the harness (internal/e2e/harness), which
// uses the exported entries of this package only: the not-run rows of the
// steps of a group that the run did not reach (SkipRest), the results of the
// extra stage (RecordExtra), and the notes of what the run could not check
// (RecordNote). None sends a call: they write to the tracker and to the
// record only, with fixed words.

// SkipRest records the steps of the group g that have no row yet as not run
// for reason, and keeps them from running later. It is not SkipGroup, which
// adds a row for every step of the group, those that ran included: a group
// that the run stopped in the middle of, or whose creation failed, keeps the
// rows of the steps that ran.
//
// The closes of rows 22 and 23 (StepIssueClose, StepPullClose) are the
// recovery's and the sweep's: SkipRest leaves them alone until RecoverAll has
// run in this session, and then records the one that has no row (no item of
// its kind was closed).
//
// reason is one of ReasonDependency, ReasonStopped, ReasonPrecondition and
// ReasonNotSelected, and g one of the groups; otherwise nothing is recorded
// and the error is errBadArgs. After Finish, the error is errFinished.
func (s *Session) SkipRest(g Group, reason NotRunReason) error {
	if s.isFinished() {
		return errFinished
	}
	switch reason {
	case ReasonDependency, ReasonStopped, ReasonPrecondition, ReasonNotSelected:
	default:
		return errBadArgs
	}
	steps := groupSteps(g)
	if len(steps) == 0 {
		return errBadArgs
	}
	s.mu.Lock()
	recovered := s.recoveryRan
	s.mu.Unlock()

	t := s.tracker
	t.mu.Lock()
	defer t.mu.Unlock()
	has := map[StepID]bool{}
	for _, r := range t.rows {
		has[r.Step] = true
	}
	for _, st := range steps {
		if has[st] || (!recovered && (st == StepIssueClose || st == StepPullClose)) {
			continue
		}
		t.blocked[st] = reason
		r := RowResult{Step: st, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: reason, Status: StatusNone}
		t.rows = append(t.rows, r)
		t.last[st] = r.Outcome
	}
	return nil
}

// Extra is one check of the extra stage (docs/design/m4-github-e2e.md §3.4
// item 8, §11.1).
type Extra int

// The checks of the extra stage.
const (
	// ExtraPauseForPort is --pause-for-port: the upstream container is shown
	// and the run waits for the user (docker port, lsof).
	ExtraPauseForPort Extra = iota + 1
	// ExtraWaitIdle is --wait-idle: tools/list after a time without a
	// request (#52).
	ExtraWaitIdle
	// ExtraKillUpstream is --kill-upstream: tools/list after the upstream
	// container was killed (#50).
	ExtraKillUpstream
)

var extraNames = map[Extra]string{
	ExtraPauseForPort: "pause-for-port",
	ExtraWaitIdle:     "wait-idle",
	ExtraKillUpstream: "kill-upstream",
}

// String returns the fixed word of the check.
func (e Extra) String() string {
	if n, ok := extraNames[e]; ok {
		return n
	}
	return "unknown"
}

// ExtraResult is the fixed class of the result of a check of the extra
// stage.
type ExtraResult int

const (
	// ExtraPassed means that the check was made, and went as expected.
	ExtraPassed ExtraResult = iota + 1
	// ExtraFailed means that the check was made, and did not go as expected.
	ExtraFailed
	// ExtraNotRun means that the check was asked for and not made (what it
	// needs was not there, or the run had ended before it).
	ExtraNotRun
)

var extraResultNames = map[ExtraResult]string{
	ExtraPassed: "passed",
	ExtraFailed: "failed",
	ExtraNotRun: "not-run",
}

// String returns the fixed word of the result.
func (r ExtraResult) String() string {
	if n, ok := extraResultNames[r]; ok {
		return n
	}
	return "unknown"
}

// lineExtra is the line of run.txt with the result of a check of the extra
// stage: "extra", the check, the result.
const lineExtra = "extra"

// RecordExtra writes the result r of the check e of the extra stage to the
// record. Each check is recorded once. e and r are constants of this file;
// otherwise, or for a check recorded already, nothing is written and the
// error is errBadArgs. After Finish, the error is errFinished. It sends no
// call; the result does not change the verdict of the run.
func (s *Session) RecordExtra(e Extra, r ExtraResult) error {
	if _, ok := extraNames[e]; !ok {
		return errBadArgs
	}
	if _, ok := extraResultNames[r]; !ok {
		return errBadArgs
	}
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return errFinished
	}
	if s.extras == nil {
		s.extras = map[Extra]bool{}
	}
	if s.extras[e] {
		s.mu.Unlock()
		return errBadArgs
	}
	s.extras[e] = true
	s.mu.Unlock()
	return s.journal.append(lineExtra, e.String(), r.String())
}

// parseExtraLine reads the fields of an extra line of a run.txt: the check
// and the result, both known words, and a check that seen (the checks of the
// lines before it in the same run) does not have yet. It adds the check to
// seen.
func parseExtraLine(f []string, seen map[Extra]bool) bool {
	if len(f) != 3 || f[0] != lineExtra {
		return false
	}
	e, ok := wordOf(extraNames, f[1])
	if !ok || seen[e] {
		return false
	}
	if _, ok := wordOf(extraResultNames, f[2]); !ok {
		return false
	}
	seen[e] = true
	return true
}

// wordOf returns the key of names whose word is w.
func wordOf[K comparable](names map[K]string, w string) (K, bool) {
	for k, n := range names {
		if n == w {
			return k, true
		}
	}
	var zero K
	return zero, false
}

// Note is a fixed class of something that the run could not check, and that
// the reader of the record must know (the review of PR #91, F-2 and F-5).
type Note int

// The notes.
const (
	// NoteIdentityNotChecked: the read-only stage read no issue nor pull
	// request whose identity (the repository, the head and base of a pull
	// request) the recovery reads, so the form of those members was not
	// checked before the first creation.
	NoteIdentityNotChecked Note = iota + 1
	// NotePagingNotChecked: the read-only stage saw one page of each list
	// and search; the form of a next page was not checked.
	NotePagingNotChecked
	// NoteWriteMayApplyLate: a write that may have been sent got no answer
	// (by its deadline, or lost with the relay or its output). The operation
	// may still be applied on GitHub later, after the recovery.
	NoteWriteMayApplyLate
)

var noteNames = map[Note]string{
	NoteIdentityNotChecked: "identity-not-checked",
	NotePagingNotChecked:   "paging-not-checked",
	NoteWriteMayApplyLate:  "write-may-apply-late",
}

// String returns the fixed word of the note.
func (n Note) String() string {
	if w, ok := noteNames[n]; ok {
		return w
	}
	return "unknown"
}

// lineNote is the line of run.txt with a note: "note", the note.
const lineNote = "note"

// RecordNote writes the note n to the record. Each note is recorded once. n
// is a constant of this file; otherwise, or for a note recorded already,
// nothing is written and the error is errBadArgs. After Finish, the error is
// errFinished. It sends no call; the note does not change the verdict of the
// run.
func (s *Session) RecordNote(n Note) error {
	if _, ok := noteNames[n]; !ok {
		return errBadArgs
	}
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return errFinished
	}
	if s.notes == nil {
		s.notes = map[Note]bool{}
	}
	if s.notes[n] {
		s.mu.Unlock()
		return errBadArgs
	}
	s.notes[n] = true
	s.mu.Unlock()
	return s.journal.append(lineNote, n.String())
}

// parseNoteLine reads the fields of a note line of a run.txt: a known note
// that seen (the notes of the lines before it in the same run) does not have
// yet. It adds the note to seen.
func parseNoteLine(f []string, seen map[Note]bool) bool {
	if len(f) != 2 || f[0] != lineNote {
		return false
	}
	n, ok := wordOf(noteNames, f[1])
	if !ok || seen[n] {
		return false
	}
	seen[n] = true
	return true
}
