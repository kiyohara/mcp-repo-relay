package e2e

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// The errors that the entries of a Session return. Each is a fixed text:
// nothing of an answer, of an error of the Caller, of an argument or of the
// reference reaches one (docs/dev/design/m4-github-e2e/ §3.10).
var (
	// errWritesClosed: a write was asked for while writes are closed (before
	// tools/list and the allowlist probe passed, after a gate failed, or
	// after the run stopped).
	errWritesClosed = errors.New("writes are closed: the gate did not pass, or the run has stopped")
	// errNotVerified: the item is not one that this session created or took
	// on and still holds, or its get did not confirm it (its repository, its
	// marker).
	errNotVerified = errors.New("the item is not one of this run that the session holds, confirmed in the E2E repository")
	// errBadArgs: an argument that this package does not allow for the
	// step.
	errBadArgs = errors.New("an argument that the step does not allow")
	// errNotReady: a premise of the step was not ok; the step was skipped.
	errNotReady = errors.New("a premise of the step was not ok; it was skipped")
	// errFinished: the record of the run is ended; the session takes no
	// more calls.
	errFinished = errors.New("the run has ended; the session takes no more calls")
	// errNoAnswer: the call was sent and no answer came back. The error of
	// the Caller is not returned (it may quote anything).
	errNoAnswer = errors.New("the call got no answer")
	// errSearchStopped: the run was interrupted or stopped while row 10
	// waited for the search to show the new issue.
	errSearchStopped = errors.New("the run stopped before the search showed the new issue")
	// errJournalInUse: NewSession was given a journal that CreateJournal
	// did not make, that is closed, or that another session took. One
	// journal has one session: a second relay is reached through Via.
	errJournalInUse = errors.New("the record of the run is not usable for a new session: one record has one session")
)

// Session is one run of the E2E as this package sees it: the calls, their
// results, the record, and the gate that keeps writes closed until rows 1
// and 1a have passed (docs/dev/design/m4-github-e2e/ §3.5, §3.6). It sends
// every call through a [Caller]; [Session.Via] gives a view that sends
// through another relay and shares everything else.
//
// A Session sends only the calls of the table, each from the entry of its
// row, with the arguments that the row allows. Nothing exported takes a
// step, a map of arguments, a query, a title or a body: the marker in the
// titles, the texts and the searches are built here.
//
// The contract of the caller (doc.go has the whole of it). A Session holds
// against any answer of the server, against a crash at any point, and
// against a caller that calls its entries in a wrong order, twice, or with an
// old value. It does not hold against a caller that works against it:
//
//   - one caller sends the writes: the entries are not called from the
//     Caller, from the clock given to NewSession, or from another goroutine
//     while a write of the run is out;
//   - Finish is called after every call of the run has returned;
//   - a Session, a Journal and a Verified are used only as the pointers that
//     this package returned: not copied, not overwritten, not the zero value
//     (a zero Session panics);
//   - the clock and the random source are the real ones (time.Now and
//     crypto/rand.Reader), and the records root is the one of the worktree;
//   - SettleCreationNone is called only when the user confirmed that the
//     creation made nothing.
type Session struct {
	*shared
	caller Caller
}

// shared is the state of a run that every view shares.
type shared struct {
	mu      sync.Mutex
	journal *Journal
	tracker *tracker
	now     func() time.Time

	// The gate. toolListRan and probeRan make each check run once;
	// gateFailed is set when either did not pass, and never cleared.
	toolListRan    bool
	toolListPassed bool
	probeRan       bool
	probePassed    bool
	gateFailed     bool

	// stopped closes the calls of the table: the run goes on only to recover
	// what it created. halted closes every write, the recovery's too: it is
	// set when the gate failed and when the sweep found what it may not
	// close. finished is set by Finish: no call at all after it.
	stopped  bool
	halted   bool
	finished bool

	// pending are the items created (or swept) whose recovery is not
	// confirmed yet; unrecovered are those whose recovery ended without the
	// three confirmations. markers are the markers of their titles.
	pending     map[Item]bool
	unrecovered map[Item]bool
	markers     map[Item]Marker
	// settledOpen are the items that SettleCreation named and that no
	// sweep of this run has checked and taken on yet. They are not pending
	// (RecoverAll does not touch them: only the sweep, after its checks,
	// does), but they count as not recovered until the sweep takes them on.
	settledOpen map[Item]bool

	// reviewComment is the id of the comment of row 17, read by row 19, for
	// row 20.
	reviewComment map[Item]int64

	// recoveryRan is set when RecoverAll has run (SkipRest); extras are the
	// checks of the extra stage recorded so far (RecordExtra); notes are the
	// notes recorded so far (RecordNote).
	recoveryRan bool
	extras      map[Extra]bool
	notes       map[Note]bool
}

// NewSession returns a session that calls through c, keeps its record in j,
// and takes the time from now (the durations of the calls and the times of
// the stages). j must be a journal that CreateJournal made and that no
// session took: one record has one session (errJournalInUse), so the gate,
// the creations and the items of a run are in one place. A second relay of
// the same run is reached through Via.
func NewSession(c Caller, j *Journal, now func() time.Time) (*Session, error) {
	if c == nil || now == nil || !j.bind() {
		return nil, errJournalInUse
	}
	return &Session{
		shared: &shared{
			journal:       j,
			tracker:       newTracker(),
			now:           now,
			pending:       map[Item]bool{},
			unrecovered:   map[Item]bool{},
			markers:       map[Item]Marker{},
			settledOpen:   map[Item]bool{},
			reviewComment: map[Item]int64{},
		},
		caller: c,
	}, nil
}

// Via returns a view of s that sends its calls through c.
func (s *Session) Via(c Caller) *Session { return &Session{shared: s.shared, caller: c} }

// Rows returns the results of the calls so far, in order.
func (s *Session) Rows() []RowResult { return s.tracker.snapshot() }

// RecordDir returns the record folder of the run.
func (s *Session) RecordDir() string { return s.journal.Dir() }

// Stage writes to the record that stage st starts now.
func (s *Session) Stage(st Stage) error {
	if s.isFinished() {
		return errFinished
	}
	return s.journal.stage(st)
}

// Stop ends the calls of the table: from now on only the recovery of what
// the run created writes (when the gate had passed).
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
}

// halt closes every write for the rest of the run.
func (s *Session) halt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.haltLocked()
}

func (s *shared) haltLocked() { s.stopped, s.halted = true, true }

// failGate records that the gate did not pass: every write, the
// recovery's included, stays closed for the rest of the session.
func (s *Session) failGate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gateFailed = true
	s.haltLocked()
}

// Stopped reports whether the run has stopped (or never opened its writes).
func (s *Session) Stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped || s.halted || s.gateFailed || !s.toolListPassed || !s.probePassed
}

func (s *Session) isFinished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finished
}

// writesOpen reports whether a write of purpose p may be sent: rows 1 and 1a
// passed and the gate never failed, the run is not halted or finished, and
// for a call of the table, the run has not stopped.
func (s *Session) writesOpen(p Purpose) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gateFailed || !s.toolListPassed || !s.probePassed || s.halted || s.finished {
		return false
	}
	return p == PurposeRecovery || !s.stopped
}

// verdictInput returns what judge needs, from the state of the session.
func (s *Session) verdictInput() verdictInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return verdictInput{
		ToolListPassed: s.toolListPassed && !s.gateFailed,
		ProbePassed:    s.probePassed && !s.gateFailed,
		Stopped:        s.stopped || s.halted,
		Unrecovered:    len(s.unrecoveredLocked()),
		Rows:           s.tracker.snapshot(),
	}
}

// Unrecovered returns the items whose recovery is not confirmed, issues
// first, by number: created or swept in this run, and settled by
// SettleCreation in this run but not taken on by a sweep yet.
func (s *Session) Unrecovered() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unrecoveredLocked()
}

// unrecoveredLocked returns the items of Unrecovered, each once. The caller
// holds s.mu.
func (s *Session) unrecoveredLocked() []Item {
	return s.itemsLocked(s.unrecovered, s.pending, s.settledOpen)
}

// itemsLocked returns the items of the sets, each once, sorted. The caller
// holds s.mu.
func (s *Session) itemsLocked(sets ...map[Item]bool) []Item {
	seen := map[Item]bool{}
	var out []Item
	for _, m := range sets {
		for it, ok := range m {
			if ok && !seen[it] {
				seen[it] = true
				out = append(out, it)
			}
		}
	}
	sortItems(out)
	return out
}

// call sends one call of step and records its result.
func (s *Session) call(ctx context.Context, step StepID, purpose Purpose, args map[string]any) (Reply, Outcome, error) {
	return s.callCheck(ctx, step, purpose, args, nil)
}

// callCheck sends one call of step and records its result. A write while the
// writes are closed is not sent: it is recorded as not run, and the error is
// errWritesClosed. When the answer is ok but check returns an error, the row
// is an unexpected failure (row 6 sees the issue but not its label). The error
// is errNoAnswer when the Caller failed, and nil for any answer.
func (s *Session) callCheck(ctx context.Context, step StepID, purpose Purpose, args map[string]any, check func(Reply) error) (Reply, Outcome, error) {
	if s.isFinished() {
		return Reply{}, OutcomeNotRun, errFinished
	}
	if step.IsWrite() && !s.writesOpen(purpose) {
		s.tracker.add(RowResult{Step: step, Purpose: purpose, Outcome: OutcomeNotRun, Reason: ReasonStopped, Status: StatusNone})
		return Reply{}, OutcomeNotRun, errWritesClosed
	}
	r, row, err := s.send(ctx, step, purpose, args, check)
	s.tracker.add(row)
	return r, row.Outcome, err
}

// send is the part of callCheck that sends the call: it returns the row of
// its result, which the caller adds to the tracker. It checks nothing before
// it sends.
func (s *Session) send(ctx context.Context, step StepID, purpose Purpose, args map[string]any, check func(Reply) error) (Reply, RowResult, error) {
	start := s.now()
	r, err := s.caller.CallTool(ctx, step.Tool(), args)
	d := s.now().Sub(start)
	o, status := classify(step, r, err)
	var fail AnswerFailure
	switch {
	case o == OutcomeUnexpected, o == OutcomeUnfixable403 && status == StatusNone:
		// The second one is a refusal of GraphQL, which shows no status: the
		// words tell it apart from the 403 of get_check_runs.
		fail = replyFailure(step, r, err)
	case o == OutcomeOK && check != nil:
		if cerr := check(r); cerr != nil {
			o, fail = OutcomeUnexpected, failureOf(cerr)
		}
	}
	row := RowResult{Step: step, Purpose: purpose, Outcome: o, Reason: ReasonNone, Failure: fail, Status: status, Duration: d}
	if err != nil {
		return Reply{}, row, errNoAnswer
	}
	return r, row, nil
}

// args builds the arguments of a call of step on the item it (nil for a
// call that takes none): the repository from the constants, the number of
// it under the name of the table, the method of the table, and then extra,
// whose names must be among the extras of the row.
func args(step StepID, it *Item, extra map[string]any) (map[string]any, error) {
	if !step.valid() {
		return nil, errBadArgs
	}
	info := step.info()
	a := repoArgs()
	if info.methodArg {
		a["method"] = info.method
	}
	switch {
	case info.numberArg != "" && it == nil:
		return nil, errBadArgs
	case info.numberArg != "":
		if (info.target != 0 && info.target != it.Kind) || it.Number <= 0 {
			return nil, errBadArgs
		}
		a[info.numberArg] = it.Number
	case it != nil:
		return nil, errBadArgs
	}
	for k, v := range extra {
		if _, taken := a[k]; taken || !slices.Contains(info.extras, k) {
			return nil, errBadArgs
		}
		a[k] = v
	}
	return a, nil
}

// Verified is an item that this session created (CreateIssue, CreatePull)
// and whose get answer, read in this run, showed the E2E repository (and for
// a pull request, the head and base of §3.9) and the marker of the run in
// its title. Only those two entries make one: an item that the sweep or the
// settling of a creation takes on is recovered inside the package, and no
// Verified is made for it. It is bound to the session that made it, and only
// while the session holds the item: after its recovery, or in another
// session, it is refused. A write on a number of a row takes one, so a
// number from a list, a search or a create answer is never written to before
// it is read again (§3.4).
type Verified struct {
	owner  *shared
	item   Item
	marker Marker
}

// Item returns the item.
func (v *Verified) Item() Item {
	if v == nil {
		return Item{}
	}
	return v.item
}

// held returns the item of v when v is one that this session made and still
// holds (pending, with the same marker).
func (s *Session) held(v *Verified) (Item, error) {
	if v == nil || v.owner != s.shared {
		return Item{}, errNotVerified
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pending[v.item] || !sameMarker(s.markers[v.item], v.marker) {
		return Item{}, errNotVerified
	}
	return v.item, nil
}

// verify reads it with step (a get) and returns what the answer showed when
// it is that item of the E2E repository and its title starts with the
// marker want (exactly). When needLabel is true, the answer must also list
// Label, or the row is a failure; confirmed is still true when only the
// label is missing, and the caller tells the two apart with view.
func (s *Session) verify(ctx context.Context, step StepID, purpose Purpose, it Item, want Marker, needLabel bool) (view itemView, confirmed bool) {
	a, err := args(step, &it, nil)
	if err != nil {
		return itemView{}, false
	}
	check := func(r Reply) error {
		v, err := identify(it, want, r)
		if err != nil {
			return err
		}
		view, confirmed = v, true
		if needLabel && !v.labeled {
			return badValue("labels")
		}
		return nil
	}
	if _, o, err := s.callCheck(ctx, step, purpose, a, check); err != nil || (o != OutcomeOK && !confirmed) {
		return itemView{}, false
	}
	return view, confirmed
}

// identify reads the answer r of a get of it; the error is nil only when it
// shows it, that item of the E2E repository, with the marker want at the start
// of its title.
func identify(it Item, want Marker, r Reply) (itemView, error) {
	v, err := readItem(it, r.Text)
	if err != nil {
		return itemView{}, err
	}
	if m, ok := titleMarker(v.title); !ok || !sameMarker(m, want) {
		return itemView{}, badValue("title")
	}
	return v, nil
}

// test sends the call of a row of the table on v (nil for a row that takes
// no item) with extra: v must be held, the premises of the row ok, and for a
// write, the writes open. It returns the answer and the class; the error is
// nil when the call was sent and answered, whatever the class.
func (s *Session) test(ctx context.Context, step StepID, v *Verified, extra map[string]any, check func(Reply) error) (Reply, Outcome, error) {
	if s.isFinished() {
		return Reply{}, OutcomeNotRun, errFinished
	}
	var it *Item
	if step.info().numberArg != "" {
		item, err := s.held(v)
		if err != nil {
			return Reply{}, OutcomeNotRun, err
		}
		it = &item
	} else if v != nil {
		return Reply{}, OutcomeNotRun, errBadArgs
	}
	a, err := args(step, it, extra)
	if err != nil {
		return Reply{}, OutcomeNotRun, err
	}
	if !s.tracker.ready(step) {
		s.tracker.skip(step, ReasonDependency)
		return Reply{}, OutcomeNotRun, errNotReady
	}
	return s.callCheck(ctx, step, PurposeTest, a, check)
}

// Finish ends the record of the run: the items still pending (never
// recovered) as unrecovered, the versions, the counts, the class of the
// cleanup and summary.tsv (the file and its folder synced); then the
// verdict, which is a success only when all of these were written; then the
// end line. The journal is closed, and the session takes no more calls. It
// returns the verdict of the run and the first error of the record. The
// verdict of the record counts only with the end line after it (journal.go).
//
// The arguments are checked first: with a cleanup or an end that is not one
// of the constants, nothing is written, the run is not ended, and the error
// is errBadArgs. Finish is called once, after every call of the run has
// returned (the contract of Session).
func (s *Session) Finish(v Versions, c Counts, cleanup Cleanup, end End) (Verdict, error) {
	if !cleanup.valid() || !end.valid() {
		return VerdictFailed, errBadArgs
	}
	s.mu.Lock()
	if s.finished {
		s.mu.Unlock()
		return VerdictFailed, errFinished
	}
	s.finished = true
	var pending []Item
	for it := range s.pending {
		pending = append(pending, it)
	}
	s.mu.Unlock()
	sortItems(pending)

	verdict := judge(s.verdictInput())
	rows := s.tracker.snapshot()
	var first error
	keep := func(err error) {
		if first == nil && err != nil {
			first = err
		}
	}
	for _, it := range pending {
		keep(s.journal.unrecovered(it, FailureNotAttempted))
	}
	keep(s.journal.writeVersions(v))
	keep(s.journal.writeCounts(c, rows))
	keep(s.journal.writeCleanup(cleanup))
	keep(s.journal.writeSummary(rows))
	if first != nil && verdict == VerdictSuccess {
		verdict = VerdictFailed
	}
	keep(s.journal.writeVerdict(verdict))
	keep(s.journal.writeEnd(end))
	keep(s.journal.Close())
	if first != nil && verdict == VerdictSuccess {
		verdict = VerdictFailed
	}
	return verdict, first
}

// SkipGroup records every step of g as not run for reason (a group that a
// failed creation, or --only, leaves out).
func (s *Session) SkipGroup(g Group, reason NotRunReason) {
	for _, st := range groupSteps(g) {
		s.tracker.block(st, reason)
		s.tracker.skip(st, reason)
	}
}
