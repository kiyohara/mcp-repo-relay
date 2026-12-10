package e2e

import (
	"regexp"
	"strings"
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
	// OutcomePermission403 is a tool error whose text shows HTTP 403, on a
	// call whose 403 a permission of the PAT can fix. Only a group with one
	// of these is run again with more permissions.
	OutcomePermission403
	// OutcomeUnfixable403 is the 403 of a call that no permission of a
	// fine-grained PAT fixes (get_check_runs).
	OutcomeUnfixable403
	// OutcomeUnexpected is every other failure: no answer, a JSON-RPC error,
	// a tool error without a readable 403, another HTTP status. It never
	// changes the permissions.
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

// statusPattern finds an HTTP status in the text of a tool error: three
// digits, not glued to a word on the left, followed by a space and a
// capitalized word ("403 Forbidden", "404 Not Found"), the form in which
// go-github quotes a response [guess: the form of the errors of v2.3.0 is
// not checked; S1 records what comes].
var statusPattern = regexp.MustCompile(`(?:^|[^0-9A-Za-z_])([1-5][0-9][0-9]) [A-Z][a-z]`)

// extractStatus returns the HTTP status that text shows, or StatusNone when
// it shows none, or when it shows several different ones. Only the three
// digits leave this function; nothing else of text does.
func extractStatus(text string) int {
	status := StatusNone
	for _, m := range statusPattern.FindAllStringSubmatch(text, -1) {
		n := int(m[1][0]-'0')*100 + int(m[1][1]-'0')*10 + int(m[1][2]-'0')
		switch status {
		case StatusNone:
			status = n
		case n:
		default:
			return StatusNone
		}
	}
	return status
}

// classify returns the class and the HTTP status of the answer to a call of
// step s. err is the error of the Caller (no answer).
func classify(s StepID, r Reply, err error) (Outcome, int) {
	info := s.info()
	switch {
	case err != nil:
		return OutcomeUnexpected, StatusNone
	case r.RPCError != nil:
		if info.expectUnknownTool && isUnknownToolError(r.RPCError) {
			return OutcomeExpectedRejection, StatusNone
		}
		return OutcomeUnexpected, StatusNone
	case r.IsError:
		status := extractStatus(r.Text)
		switch {
		case status == 403 && info.unfixable403:
			return OutcomeUnfixable403, status
		case status == 403:
			return OutcomePermission403, status
		case status == 404 && info.expect404:
			return OutcomeExpectedRejection, status
		}
		return OutcomeUnexpected, status
	case info.expectUnknownTool:
		// The probe's tool answered: it was not refused.
		return OutcomeUnexpected, StatusNone
	}
	return OutcomeOK, StatusNone
}

// isUnknownToolError reports whether e is the refusal of a tool that is not
// in the list: code -32602 with "unknown tool" in the message (§3.6).
func isUnknownToolError(e *RPCError) bool {
	return e.Code == codeInvalidParams && strings.Contains(e.Message, "unknown tool")
}

// RowResult is one line of summary.tsv: what one call was, why it was made,
// and how it went. Every field is a constant of the harness, a fixed class,
// a number or a duration (§3.10).
type RowResult struct {
	Step     StepID
	Purpose  Purpose
	Outcome  Outcome
	Reason   NotRunReason
	Status   int
	Duration time.Duration
}

// Tracker keeps the results of the calls of a run, in order, and tells
// whether a step may run (its premises were ok). It is safe for concurrent
// use (the read calls go out from two relays at once).
type Tracker struct {
	mu      sync.Mutex
	rows    []RowResult
	last    map[StepID]Outcome
	blocked map[StepID]NotRunReason
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker {
	return &Tracker{last: map[StepID]Outcome{}, blocked: map[StepID]NotRunReason{}}
}

// Add appends r.
func (t *Tracker) Add(r RowResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rows = append(t.rows, r)
	t.last[r.Step] = r.Outcome
}

// Ready reports whether every step that s needs has an ok result (§3.5: a
// row whose premise is not ok is not run).
func (t *Tracker) Ready(s StepID) bool {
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

// Block marks s as not to run, for reason: a premise that is not a result of
// a step (no finished workflow run for row 4; a label that row 6 did not
// see). A later Ready(s) is false.
func (t *Tracker) Block(s StepID, reason NotRunReason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.blocked[s] = reason
}

// Skip adds a not-run row for s.
func (t *Tracker) Skip(s StepID, reason NotRunReason) {
	t.Add(RowResult{Step: s, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: reason, Status: StatusNone})
}

// Rows returns a copy of the results, in order.
func (t *Tracker) Rows() []RowResult {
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
