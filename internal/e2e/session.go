package e2e

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	// errWritesClosed: a write was asked for while writes are closed (before
	// tools/list and the probe passed, or after the run stopped).
	errWritesClosed = errors.New("writes are closed: tools/list and the allowlist probe have not both passed, or the run has stopped")
	// errNotVerified: the get of an item did not confirm that it is one the
	// E2E may write (its repository, its marker).
	errNotVerified = errors.New("the item could not be confirmed as one of this run in the E2E repository")
	// errBadArgs: the caller passed an argument that only this package may
	// set (the repository, the number, the method, the query).
	errBadArgs = errors.New("an argument that the harness sets was passed by the caller")
	// errNotReady: a premise of the step was not ok; the step was skipped.
	errNotReady = errors.New("a premise of the step was not ok; it was skipped")
)

// Session is one run of the E2E as this package sees it: the calls, their
// results, the record, and the gate that keeps writes closed until rows 1
// and 1a have passed (docs/design/m4-github-e2e.md §3.5, §3.6). It sends
// every call through a [Caller]; [Session.Via] gives a view that sends
// through another relay and shares everything else.
type Session struct {
	*shared
	caller Caller
}

// shared is the state of a run that every view shares.
type shared struct {
	mu      sync.Mutex
	journal *Journal
	tracker *Tracker
	now     func() time.Time

	toolListPassed bool
	probePassed    bool
	// stopped closes the calls of the table: the run goes on only to recover
	// what it created. halted closes every write, the recovery's too: it is
	// set before anything was created (the sweep found what it may not
	// close).
	stopped bool
	halted  bool

	// pending are the items created (or swept) whose recovery is not
	// confirmed yet.
	pending map[Item]bool
	// unrecovered are the items whose recovery ended without the three
	// confirmations.
	unrecovered map[Item]bool
	// markers are the markers of the titles of the pending and unrecovered
	// items.
	markers map[Item]Marker
}

// NewSession returns a session that calls through c, keeps its record in j,
// and takes the time from now (the durations of the calls and the times of
// the stages).
func NewSession(c Caller, j *Journal, now func() time.Time) *Session {
	return &Session{
		shared: &shared{
			journal:     j,
			tracker:     NewTracker(),
			now:         now,
			pending:     map[Item]bool{},
			unrecovered: map[Item]bool{},
			markers:     map[Item]Marker{},
		},
		caller: c,
	}
}

// Via returns a view of s that sends its calls through c.
func (s *Session) Via(c Caller) *Session { return &Session{shared: s.shared, caller: c} }

// Tracker returns the results of the calls.
func (s *Session) Tracker() *Tracker { return s.tracker }

// Journal returns the record of the run.
func (s *Session) Journal() *Journal { return s.journal }

// Stop ends the calls of the table: from now on only the recovery of what
// the run created writes.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
}

// halt closes every write for the rest of the run.
func (s *Session) halt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped, s.halted = true, true
}

// Stopped reports whether the run has stopped (or never opened its writes).
func (s *Session) Stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped || s.halted || !s.toolListPassed || !s.probePassed
}

// writesOpen reports whether a write of purpose p may be sent: rows 1 and 1a
// passed, the run is not halted, and for a call of the table, the run has
// not stopped.
func (s *Session) writesOpen(p Purpose) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.toolListPassed || !s.probePassed || s.halted {
		return false
	}
	return p == PurposeRecovery || !s.stopped
}

// VerdictInput returns what [Judge] needs, from the state of the session.
func (s *Session) VerdictInput() VerdictInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return VerdictInput{
		ToolListPassed: s.toolListPassed,
		ProbePassed:    s.probePassed,
		Stopped:        s.stopped || s.halted,
		// recoverItem takes an item off pending before it puts it on
		// unrecovered, so an item is counted once.
		Unrecovered: len(s.unrecovered) + len(s.pending),
		Rows:        s.tracker.Rows(),
	}
}

// Unrecovered returns the items whose recovery is not confirmed, created or
// swept in this run, issues first, by number.
func (s *Session) Unrecovered() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Item
	for it := range s.unrecovered {
		out = append(out, it)
	}
	for it := range s.pending {
		if !s.unrecovered[it] {
			out = append(out, it)
		}
	}
	sortItems(out)
	return out
}

// call sends one call of step and records its result. A write while the
// writes are closed is not sent: it is recorded as not run, and the error is
// errWritesClosed.
func (s *Session) call(ctx context.Context, step StepID, purpose Purpose, args map[string]any) (Reply, Outcome, error) {
	return s.callCheck(ctx, step, purpose, args, nil)
}

// callCheck is call with a check of the answer: when the answer is ok but
// check returns false, the row is an unexpected failure (row 6 sees the
// issue but not its label).
func (s *Session) callCheck(ctx context.Context, step StepID, purpose Purpose, args map[string]any, check func(Reply) bool) (Reply, Outcome, error) {
	if step.IsWrite() && !s.writesOpen(purpose) {
		s.tracker.Add(RowResult{Step: step, Purpose: purpose, Outcome: OutcomeNotRun, Reason: ReasonStopped, Status: StatusNone})
		return Reply{}, OutcomeNotRun, errWritesClosed
	}
	start := s.now()
	r, err := s.caller.CallTool(ctx, step.Tool(), args)
	d := s.now().Sub(start)
	o, status := classify(step, r, err)
	if o == OutcomeOK && check != nil && !check(r) {
		o = OutcomeUnexpected
	}
	s.tracker.Add(RowResult{Step: step, Purpose: purpose, Outcome: o, Reason: ReasonNone, Status: status, Duration: d})
	return r, o, err
}

// args builds the arguments of a call of step on the item it (nil for a
// call that takes no item): the repository from the constants, the number of
// it under the name of the table, the method of the table, and then extra.
// extra must not set any of those.
func args(step StepID, it *Item, extra map[string]any) (map[string]any, error) {
	info := step.info()
	a := repoArgs()
	if info.methodArg {
		a["method"] = info.method
	}
	switch {
	case info.numberArg != "" && it == nil:
		return nil, errBadArgs
	case info.numberArg != "":
		if info.target != 0 && info.target != it.Kind {
			return nil, errBadArgs
		}
		a[info.numberArg] = it.Number
	case it != nil:
		return nil, errBadArgs
	}
	for k, v := range extra {
		if _, taken := a[k]; taken || k == "query" || k == "owner" || k == "repo" {
			return nil, errBadArgs
		}
		a[k] = v
	}
	return a, nil
}

// searchArgs builds the arguments of a search: the query with the repo:
// qualifier of the E2E repository, and nothing that names a repository.
func searchArgs(terms string) map[string]any {
	return map[string]any{"query": SearchQuery(terms)}
}

// Verified is an item whose get answer, read in this run, showed the E2E
// repository (and for a pull request, the head and base of §3.9) and the
// marker of the run in its title. Only this package makes one; a write on a
// number takes one, so a number from a list, a search or a create answer is
// never written to before it is read again (§3.4).
type Verified struct {
	item   Item
	marker Marker
}

// Item returns the item.
func (v Verified) Item() Item { return v.item }

// verify reads it with step (a get) and returns it as Verified when the
// answer is that item of the E2E repository and its title starts with the
// marker want (exactly). It also returns what the answer showed. When
// needLabel is true, the answer must also list Label among the labels;
// otherwise the row is a failure and the error is errNotVerified.
func (s *Session) verify(ctx context.Context, step StepID, purpose Purpose, it Item, want Marker, needLabel bool) (Verified, itemView, error) {
	a, err := args(step, &it, nil)
	if err != nil {
		return Verified{}, itemView{}, err
	}
	var v itemView
	confirmed := false
	check := func(r Reply) bool {
		view, err := readItem(it, r.Text)
		if err != nil {
			return false
		}
		m, ok := titleMarker(view.title)
		if !ok || !sameMarker(m, want) {
			return false
		}
		if needLabel && (!view.labels || !view.labeled) {
			return false
		}
		v, confirmed = view, true
		return true
	}
	if _, o, err := s.callCheck(ctx, step, purpose, a, check); err != nil || o != OutcomeOK || !confirmed {
		return Verified{}, itemView{}, errNotVerified
	}
	return Verified{item: it, marker: want}, v, nil
}

// Call sends a call of step for the rows of the table that this package does
// not run itself (rows 2 to 5, 7 to 10 and 13 to 21). target is the item of
// the call (nil for a call that takes none); extra are the other arguments,
// which must not set the repository, the number, the method or a query.
//
// A step whose premises (§3.5) are not ok is not sent: it is recorded as not
// run for a dependency, and the error is errNotReady. A write while the
// writes are closed is not sent either.
func (s *Session) Call(ctx context.Context, step StepID, target *Verified, extra map[string]any) (Reply, Outcome, error) {
	if !step.valid() || step.info().search {
		return Reply{}, OutcomeNotRun, errBadArgs
	}
	var it *Item
	if target != nil {
		item := target.item
		it = &item
	}
	a, err := args(step, it, extra)
	if err != nil {
		return Reply{}, OutcomeNotRun, err
	}
	if !s.tracker.Ready(step) {
		s.tracker.Skip(step, ReasonDependency)
		return Reply{}, OutcomeNotRun, errNotReady
	}
	return s.call(ctx, step, PurposeTest, a)
}

// Search sends a search of step (rows 2 and 10) with the repo: qualifier of
// the E2E repository and terms. Its premises are checked as in Call.
func (s *Session) Search(ctx context.Context, step StepID, terms string) (Reply, Outcome, error) {
	if !step.valid() || !step.info().search {
		return Reply{}, OutcomeNotRun, errBadArgs
	}
	if !s.tracker.Ready(step) {
		s.tracker.Skip(step, ReasonDependency)
		return Reply{}, OutcomeNotRun, errNotReady
	}
	return s.call(ctx, step, PurposeTest, searchArgs(terms))
}

// Finish ends the record of the run: the items still pending (never
// recovered) as unrecovered, the versions, the counts, the verdict, the
// class of the cleanup, summary.tsv and the end line. It returns the verdict
// of the run (Judge) and the first error of the record; a run whose record
// could not be written is not a success.
func (s *Session) Finish(v Versions, c Counts, cleanup Cleanup, end End) (Verdict, error) {
	s.mu.Lock()
	var pending []Item
	for it := range s.pending {
		pending = append(pending, it)
	}
	s.mu.Unlock()
	sortItems(pending)

	verdict := Judge(s.VerdictInput())
	rows := s.tracker.Rows()
	var first error
	keep := func(err error) {
		if first == nil && err != nil {
			first = err
		}
	}
	for _, it := range pending {
		keep(s.journal.unrecovered(it, FailureNotAttempted))
	}
	keep(s.journal.WriteVersions(v))
	keep(s.journal.WriteCounts(c, rows))
	keep(s.journal.writeVerdict(verdict))
	keep(s.journal.WriteCleanup(cleanup))
	keep(s.journal.WriteSummary(rows))
	keep(s.journal.WriteEnd(end))
	if first != nil && verdict == VerdictSuccess {
		verdict = VerdictFailed
	}
	return verdict, first
}

// SkipGroup records every step of g as not run for reason (a group that a
// failed creation, or --only, leaves out).
func (s *Session) SkipGroup(g Group, reason NotRunReason) {
	for _, st := range GroupSteps(g) {
		s.tracker.Skip(st, reason)
	}
}
