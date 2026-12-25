package e2e

// Verdict is the result of a whole run (docs/dev/design/m4-github-e2e/ §3.8).
// It is decided in one place, judge, which Session.Finish calls.
type Verdict int

const (
	// VerdictSuccess means that every condition of §3.8 holds. The only
	// verdict with exit code 0.
	VerdictSuccess Verdict = iota + 1
	// VerdictStopped means that tools/list or the allowlist probe did not
	// pass, that the sweep found something it may not close, or that the run
	// stopped its test writes (a marker that could not be saved, a lost
	// create answer).
	VerdictStopped
	// VerdictUnrecovered means that something the E2E created was not
	// recovered (or its recovery could not be confirmed), whatever else
	// happened.
	VerdictUnrecovered
	// VerdictFailed means that a row is an unexpected failure. The
	// permissions are not changed for it.
	VerdictFailed
	// VerdictPermission403 means that a row is a permission 403 and no row is
	// an unexpected failure: the material of the second run (§3.8).
	VerdictPermission403
)

var verdictNames = map[Verdict]string{
	VerdictSuccess:       "success",
	VerdictStopped:       "stopped",
	VerdictUnrecovered:   "unrecovered",
	VerdictFailed:        "failed",
	VerdictPermission403: "permission-403",
}

// String returns the fixed word of the verdict.
func (v Verdict) String() string {
	if s, ok := verdictNames[v]; ok {
		return s
	}
	return "unknown"
}

// ExitCode returns 0 for VerdictSuccess and 1 for every other verdict.
func (v Verdict) ExitCode() int {
	if v == VerdictSuccess {
		return 0
	}
	return 1
}

// verdictInput is what judge looks at. Only the session makes one, from its
// own state: the verdict of a run comes from Session.Finish alone.
type verdictInput struct {
	// ToolListPassed and ProbePassed are the results of rows 1 and 1a.
	ToolListPassed bool
	ProbePassed    bool
	// Stopped is true when the run stopped (the session's Stop, or a halt):
	// before its first write (the sweep found something it may not close, a
	// marker could not be saved, ...), or after writes (a creation whose
	// result is not known, a recovery of the sweep that found another item).
	Stopped bool
	// Unrecovered is the number of items whose recovery was not confirmed
	// (all three re-reads of §3.9): created or swept, and settled by number
	// but not taken on by a sweep yet.
	Unrecovered int
	// Rows are the results of the calls.
	Rows []RowResult
}

// judge returns the verdict of a run (§3.8). In this order: a run with an
// unrecovered item is unrecovered, whatever else happened; a run whose
// tools/list or probe did not pass, or that stopped, is stopped; a run with an
// unexpected failure has failed; a run with a permission 403 is
// permission-403; and only then is the run a success. A 403 that no
// permission fixes and a row skipped for a dependency do not by themselves
// fail the run; run.txt counts them (J12).
func judge(in verdictInput) Verdict {
	if in.Unrecovered > 0 {
		return VerdictUnrecovered
	}
	if !in.ToolListPassed || !in.ProbePassed || in.Stopped {
		return VerdictStopped
	}
	unexpected, permission := false, false
	for _, r := range in.Rows {
		switch r.Outcome {
		case OutcomeUnexpected:
			unexpected = true
		case OutcomePermission403:
			permission = true
		}
	}
	switch {
	case unexpected:
		return VerdictFailed
	case permission:
		return VerdictPermission403
	}
	return VerdictSuccess
}
