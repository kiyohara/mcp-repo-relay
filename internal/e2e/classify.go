package e2e

import (
	"sync"
	"time"
)

// Outcome is the class of the result of one call: one of the six classes of
// docs/design/m4-github-e2e.md §3.8.
type Outcome int

const (
	// OutcomeOK is a result that is not an error.
	OutcomeOK Outcome = iota + 1
	// OutcomeExpectedRejection is an error that the table expects (the -32602
	// of the probe, the 404 of a missing artifact).
	OutcomeExpectedRejection
	// OutcomePermission403 is a tool error of the fixed form with HTTP 403
	// and the message of a missing permission of the PAT, on a call whose 403
	// a permission can fix. Only a group with one of these is run again with
	// more permissions.
	OutcomePermission403
	// OutcomeUnfixable403 is the refusal, for a missing permission, of a call
	// that no permission of a fine-grained PAT is known to fix: the 403 of
	// get_check_runs, and the refusal of GraphQL to make a pull request a
	// draft (row 15), which shows no HTTP status.
	OutcomeUnfixable403
	// OutcomeUnexpected is every other failure: no answer, a JSON-RPC error,
	// a tool error that is not of the fixed form, a 403 of a rate limit or of
	// another message, another HTTP status. It never changes the
	// permissions.
	OutcomeUnexpected
	// OutcomeNotRun is a call that was not made (see NotRunReason).
	OutcomeNotRun
)

var outcomeNames = map[Outcome]string{
	OutcomeOK:                "ok",
	OutcomeExpectedRejection: "expected-rejection",
	OutcomePermission403:     "permission-403",
	OutcomeUnfixable403:      "unfixable-403",
	OutcomeUnexpected:        "unexpected",
	OutcomeNotRun:            "not-run",
}

// String returns the fixed word of the outcome.
func (o Outcome) String() string {
	if s, ok := outcomeNames[o]; ok {
		return s
	}
	return "unknown"
}

// NotRunReason is the fixed reason of an OutcomeNotRun.
type NotRunReason int

const (
	// ReasonNone is the reason of a call that ran.
	ReasonNone NotRunReason = iota
	// ReasonDependency means that a step this one needs was not ok (§3.5).
	ReasonDependency
	// ReasonStopped means that the run had stopped (writes closed) before
	// this call.
	ReasonStopped
	// ReasonPrecondition means that the premise of a test was not there (the
	// probe's number was not a 404; no finished workflow run).
	ReasonPrecondition
	// ReasonNotSelected means that the group was not selected for this run
	// (--only).
	ReasonNotSelected
)

var reasonNames = map[NotRunReason]string{
	ReasonNone:         "-",
	ReasonDependency:   "dependency",
	ReasonStopped:      "stopped",
	ReasonPrecondition: "precondition",
	ReasonNotSelected:  "not-selected",
}

// String returns the fixed word of the reason.
func (r NotRunReason) String() string {
	if s, ok := reasonNames[r]; ok {
		return s
	}
	return "unknown"
}

// Purpose is why a call was made: to test the tool, or to recover what the
// E2E created (§3.8, §13). A call used for both is recorded with the purpose
// of that call.
type Purpose int

const (
	// PurposeTest is a call of the table, made to see how it goes.
	PurposeTest Purpose = iota + 1
	// PurposeRecovery is a call of the sweep or of the recovery.
	PurposeRecovery
)

// String returns the fixed word of the purpose.
func (p Purpose) String() string {
	switch p {
	case PurposeTest:
		return "test"
	case PurposeRecovery:
		return "recovery"
	}
	return "unknown"
}

// StatusNone is the HTTP status of a result that shows none.
const StatusNone = 0

// validStatus reports whether n is a status that a record may hold: none, or
// three digits from 100 to 599.
func validStatus(n int) bool { return n == StatusNone || (n >= 100 && n <= 599) }

// classify returns the class and the HTTP status of the answer to a call of
// step s. err is the error of the Caller (no answer). The status is read only
// from a tool error of the fixed form, or of the same form with field errors
// (answers.go).
func classify(s StepID, r Reply, err error) (Outcome, int) {
	info := s.info()
	switch {
	case err != nil:
		return OutcomeUnexpected, StatusNone
	case r.RPCError != nil:
		// An answer with a JSON-RPC error and a result besides it is not
		// one answer: it is unexpected, whatever its parts say.
		if info.expectUnknownTool && isMergeRefusal(r) {
			return OutcomeExpectedRejection, StatusNone
		}
		return OutcomeUnexpected, StatusNone
	case r.IsError:
		if info.expectNoArtifact && r.Text == artifactNotFound {
			return OutcomeExpectedRejection, 404
		}
		te, ok := readToolError(r.Text)
		if !ok {
			if info.unfixableGraphQL != "" && r.Text == graphQLRefusal(info.unfixableGraphQL) {
				return OutcomeUnfixable403, StatusNone
			}
			if status, ok := readFieldErrors(r.Text); ok {
				return OutcomeUnexpected, status
			}
			return OutcomeUnexpected, StatusNone
		}
		switch {
		case te.permission && info.unfixable403:
			return OutcomeUnfixable403, te.status
		case te.permission:
			return OutcomePermission403, te.status
		case te.notFound && info.expect404:
			return OutcomeExpectedRejection, te.status
		}
		return OutcomeUnexpected, te.status
	case info.expectUnknownTool:
		// The probe's tool answered: it was not refused.
		return OutcomeUnexpected, StatusNone
	}
	return OutcomeOK, StatusNone
}

// RowResult is one line of summary.tsv: what one call was, why it was made,
// and how it went. Every field is a constant of the harness, a fixed class,
// a number or a duration (§3.10).
type RowResult struct {
	Step    StepID
	Purpose Purpose
	Outcome Outcome
	// Reason is why a call was not made, and Failure why the answer of one
	// that was made is an unexpected failure, or a refusal of GraphQL that no
	// permission is known to fix (README §10, D102, D104).
	Reason  NotRunReason
	Failure AnswerFailure
	Status  int
	// Duration is the time of the call; for row 10, the time from its first
	// request to its last answer.
	Duration time.Duration
	// Repeats are the requests that the row sent besides the one that Outcome
	// is of (row 10; for a row that is not run, all that it sent). The count of
	// the calls has them.
	Repeats int
}

// ReasonWord returns the fixed words of the reason column of summary.tsv: the
// reason of a call that was not made, or the words of its Failure.
func (r RowResult) ReasonWord() string {
	if r.Outcome == OutcomeUnexpected || r.Outcome == OutcomeUnfixable403 {
		return r.Failure.String()
	}
	return r.Reason.String()
}

// tracker keeps the results of the calls of a run, in order, and tells
// whether a step may run (its premises were ok). It is safe for concurrent
// use (the read calls go out from two relays at once). Only this package
// adds to it: a caller cannot make a premise ok.
type tracker struct {
	mu      sync.Mutex
	rows    []RowResult
	last    map[StepID]Outcome
	blocked map[StepID]NotRunReason
}

func newTracker() *tracker {
	return &tracker{last: map[StepID]Outcome{}, blocked: map[StepID]NotRunReason{}}
}

// add appends r.
func (t *tracker) add(r RowResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rows = append(t.rows, r)
	t.last[r.Step] = r.Outcome
}

// ready reports whether every step that s needs has an ok result and s is not
// blocked (§3.5: a row whose premise is not ok is not run).
func (t *tracker) ready(s StepID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !s.valid() {
		return false
	}
	if _, ok := t.blocked[s]; ok {
		return false
	}
	for _, d := range s.info().deps {
		if t.last[d] != OutcomeOK {
			return false
		}
	}
	return true
}

// block marks s as not to run, for reason. A later ready(s) is false.
func (t *tracker) block(s StepID, reason NotRunReason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.blocked[s] = reason
}

// skip adds a not-run row for s.
func (t *tracker) skip(s StepID, reason NotRunReason) {
	t.add(RowResult{Step: s, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: reason, Status: StatusNone})
}

// snapshot returns a copy of the results, in order.
func (t *tracker) snapshot() []RowResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]RowResult(nil), t.rows...)
}

// Permission403Groups returns the groups with a permission 403 among rows,
// each once, in the order of the table: the only groups that a second run
// with more permissions repeats (§3.8; [Groups] adds what they depend on). A
// 403 that no permission fixes, and every other failure, adds none.
func Permission403Groups(rows []RowResult) []Group {
	has := map[Group]bool{}
	for _, r := range rows {
		if r.Outcome == OutcomePermission403 {
			has[r.Step.Group()] = true
		}
	}
	var out []Group
	for _, g := range []Group{GroupRead, GroupActions, GroupIssue, GroupPull, GroupReview} {
		if has[g] {
			out = append(out, g)
		}
	}
	return out
}
