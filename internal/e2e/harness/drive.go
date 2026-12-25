// Package harness runs the E2E of the GitHub preset
// (docs/dev/design/m4-github-e2e/ §3) on the entries of package e2e. Its files
// without the e2e tag hold the decisions (the flags, the order of the calls,
// the environment of the relays, the client of the relays' stdio); the files
// with the tag (*_e2e_test.go) start the processes, and only
// scripts/manual/e2e/run.sh builds and runs them. It uses the exported names
// of package e2e only.
package harness

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file holds the order of the calls of a run (docs/dev/design/m4-github-e2e/
// §3.4 items 5 and 6, §3.5, and the read-only stage of the note of §11.1):
// what the files with the e2e tag run once the relays are up. It uses the
// exported entries of package e2e only, and sends every call through the
// entries of [e2e.Session]; the only request that it sends itself is
// tools/list (row 1) through [Relay]. It starts nothing.
//
// The order:
//
//  1. row 1 (tools/list) and row 1a (the allowlist probe), through relay A;
//  2. the marker is saved, and the read-only stage runs, in every mode (the
//     sweep and the settling write too): the reads of rows 2 to 5 (the
//     groups read and actions), from relays B and C at once. When one of
//     them is an unexpected failure (an answer whose form the package does
//     not read is one), nothing is written: no settling, no sweep, no group.
//     The run stops, and the answers of the stage that did not pass are shown
//     on the terminal only. The artifact download (row 4) is recorded as any
//     row; when it was answered, it does not decide whether the run goes on
//     to its writes;
//  3. with --shapes-only, the run ends here;
//  4. the settling of an earlier creation that the user named, and the sweep
//     (row 0), through relay A. With --sweep-only, the run ends here;
//  5. the issue group, the PR group and the review group, the writes through
//     relay A one after the other, and the reads of rows 10, 13 and 19 from
//     relays B and C;
//  6. the recovery of what the run created, with a context that the first
//     Ctrl-C does not end.
//
// One goroutine sends the writes. The reads of B and C go out together only
// while no write is out, and the run joins them before the next write and
// before it returns: Finish comes after every call has returned (the
// contract of package e2e, doc.go).
//
// The first Ctrl-C ends ctx. The run looks at it right before it starts
// each entry of package e2e: a cancelled run starts no new entry, and goes
// on to its recovery. A call that went out gets its answer (waiter.do), and
// an entry that has started goes on to its end: the get and the label after
// a creation, so that the item can be recovered, and the sweep, which is one
// entry, with every close of it.
//
// Every request has a deadline (CallTimeout). A call that gets no answer by
// then, or whose answer is lost before (the relay ended, or its output could
// not be read), is a call without an answer: a creation is unresolved (e2e
// handles it), any other call is an unexpected failure, and the run stops
// after it (only the recovery goes on, each of its calls with the same
// deadline). The writes among them are shown at the end: GitHub may have
// applied them, or apply them later.

// CallTimeout is the deadline of one request to a relay. A call of the table
// that GitHub answers takes seconds; the first request of a relay waits for
// the hub, which the harness starts before it asks.
const CallTimeout = 120 * time.Second

// toolsListMethod names tools/list on the terminal.
const toolsListMethod = "tools/list"

// waitNotice is how long a request runs before the terminal shows what it
// waits for.
const waitNotice = 10 * time.Second

// Relay is a connection to one relay: its tool calls, and tools/list.
type Relay interface {
	e2e.Caller
	ListTools(ctx context.Context) ([]byte, error)
}

// Result is what Run saw, for the end of the run.
type Result struct {
	// ToolList and Probe are the results of rows 1 and 1a.
	ToolList e2e.ToolListCheck
	Probe    e2e.ProbeResult
	// ShapesPassed is true when the read-only stage ran and none of its rows
	// (but the artifact download) was an unexpected failure.
	ShapesPassed bool
	// Interrupted is true when the context of the run ended before the calls
	// did (the first Ctrl-C).
	Interrupted bool
	// TimedOut is true when a request got no answer by its deadline.
	TimedOut bool
	// Unanswered is true when a request got no answer for another reason than
	// its deadline.
	Unanswered bool
	// Unrecovered are the items whose recovery was not confirmed.
	Unrecovered []e2e.Item
	// complete is set when Run returned it (a zero Result is the one of a
	// run that did not reach Run, or did not return from it).
	complete bool
}

// Driver runs the calls of one run.
type Driver struct {
	s, b, c *e2e.Session
	a       Relay
	plan    Plan
	term    io.Writer
	log     *answerLog
	rnd     io.Reader
	wait    *waiter
	// pause waits between two looks at something that takes a while (row 10,
	// the end of the hub): the function pause, but in the tests.
	pause func(context.Context, time.Duration) bool
	// ran is set once Run has started.
	ran bool
	// selected are the groups of the run (set by Run).
	selected map[e2e.Group]bool
	// depFailed are the groups whose premise (a creation) failed.
	depFailed map[e2e.Group]bool
	// marker is the marker of the run, once it is saved (the zero Marker
	// before).
	marker e2e.Marker
	// finished is set once Finish has been called.
	finished bool
	// notVerified is set when a creation was not confirmed by the get that
	// follows it (F-2): the item is left open, and only the user can close
	// it.
	notVerified bool
	// lateShown is set once the writes without an answer were shown (F-5).
	lateShown bool

	// Recovery, when set, is called before the recovery: when it returns a
	// Caller, the recovery goes through it (a new relay, when relay A has
	// ended or its client gets no answer any more). The harness sets it.
	Recovery func() e2e.Caller
}

// NewDriver makes the session of the run on the journal j: its calls go
// through relay a, and the reads of B and C through b and c. term is the
// user's terminal: the progress, and the only place where a text of the
// server is shown (toTerminal). The clock is time.Now and the random source
// crypto/rand.Reader (the contract of package e2e), and every request has
// the deadline CallTimeout.
func NewDriver(j *e2e.Journal, a Relay, b, c e2e.Caller, plan Plan, term io.Writer) (*Driver, error) {
	return newDriver(j, a, b, c, plan, term, time.Now, rand.Reader, newWaiter(CallTimeout, waitNotice))
}

// newDriver is NewDriver with the clock, the random source and the waiter of
// the tests (whose deadlines end where the test says).
func newDriver(j *e2e.Journal, a Relay, b, c e2e.Caller, plan Plan, term io.Writer, now func() time.Time, rnd io.Reader, w *waiter) (*Driver, error) {
	log := &answerLog{}
	term = &lockedWriter{w: term}
	w.term = term
	s, err := e2e.NewSession(&echoCaller{inner: a, log: log, wait: w}, j, now)
	if err != nil {
		return nil, err
	}
	return &Driver{
		s:     s,
		b:     s.Via(&echoCaller{inner: b, log: log, wait: w}),
		c:     s.Via(&echoCaller{inner: c, log: log, wait: w}),
		a:     a,
		plan:  plan,
		term:  term,
		log:   log,
		rnd:   rnd,
		wait:  w,
		pause: pause,
	}, nil
}

// Stage writes the start of stage st to the record.
func (d *Driver) Stage(st e2e.Stage) error { return d.s.Stage(st) }

// RecordDir returns the record folder of the run.
func (d *Driver) RecordDir() string { return d.s.RecordDir() }

// Rows returns the results of the calls so far.
func (d *Driver) Rows() []e2e.RowResult { return d.s.Rows() }

// RecordExtra writes the result of a check of the extra stage, and why it
// failed (the zero value when it did not).
func (d *Driver) RecordExtra(e e2e.Extra, r e2e.ExtraResult, f e2e.ExtraFailure) error {
	return d.s.RecordExtra(e, r, f)
}

// Finish ends the record (Session.Finish), with the counts of the tool list
// of row 1 added to c. It is called once, after Run has returned and after
// every other request to the relays has returned.
func (d *Driver) Finish(res Result, v e2e.Versions, c e2e.Counts, cleanup e2e.Cleanup, end e2e.End) (e2e.Verdict, error) {
	d.finished = true
	c.UncalledMethods = res.ToolList.UncalledMethods
	c.UncalledArgValues = res.ToolList.UncalledArgValues
	if res.ToolList.Unreadable || !d.ran || !res.complete {
		// The tool list could not be read, or Run did not run (the relays
		// did not start) or did not return: unknown.
		c.UncalledMethods, c.UncalledArgValues = -1, -1
	}
	return d.s.Finish(v, c, cleanup, end)
}

// Unrecovered returns the items of the run whose recovery is not confirmed
// (Session.Unrecovered).
func (d *Driver) Unrecovered() []e2e.Item { return d.s.Unrecovered() }

// say writes a line of the harness to the terminal: fixed words, constants
// and numbers only.
func (d *Driver) say(format string, args ...any) {
	fmt.Fprintf(d.term, "e2e: "+format+"\n", args...)
}

// stage records the start of st; a record that cannot take it stops the run.
func (d *Driver) stage(st e2e.Stage) {
	if err := d.s.Stage(st); err != nil {
		d.say("the record of the run could not take the stage %s; the run stops", st)
		d.s.Stop()
	}
}

// goOn reports whether the calls of the table may go on. A request that got
// no answer, by its deadline or for another reason, stops the run here.
func (d *Driver) goOn(ctx context.Context) bool {
	if !d.s.Stopped() {
		switch {
		case d.wait.timedOut.Load():
			d.say("a request got no answer within %s: the run stops (the recovery goes on)", d.wait.timeout)
			d.s.Stop()
		case d.wait.unanswered.Load():
			d.say("a request got no answer: the run stops (the recovery goes on)")
			d.s.Stop()
		}
	}
	return ctx.Err() == nil && !d.s.Stopped()
}

// Run runs the calls of the run with ctx, and the recovery with rctx (which
// the first Ctrl-C does not end). It returns when every call has returned.
func (d *Driver) Run(ctx, rctx context.Context) Result {
	var res Result
	d.ran = true
	selected := map[e2e.Group]bool{}
	for _, g := range d.plan.Selected() {
		selected[g] = true
	}
	d.selected = selected
	d.depFailed = map[e2e.Group]bool{}
	for _, g := range allGroups {
		if !selected[g] {
			d.skipRest(g, e2e.ReasonNotSelected)
		}
	}

	d.log.start()
	from := len(d.s.Rows())
	d.stage(e2e.StageToolList)
	// Before the gate, Session.Stopped is true: the first two entries look at
	// the cancel of the run only. A run cancelled before an entry does not
	// start it (F-4): the probe, once the session has stopped, sends nothing.
	var raw []byte
	if ctx.Err() == nil {
		var err error
		if raw, err = d.wait.listTools(ctx, d.a); err != nil {
			raw = nil
		}
	}
	res.ToolList = d.s.CheckToolList(raw)
	d.showToolList(res.ToolList)
	d.stage(e2e.StageProbe)
	if ctx.Err() != nil {
		d.s.Stop()
	}
	res.Probe = d.s.ProbeAllowlist(ctx, d.rnd)
	d.say("row 1a (allowlist probe): %s", res.Probe)
	if !res.ToolList.Passed || res.Probe != e2e.ProbePassed {
		d.say("rows 1 and 1a did not pass: nothing is written")
		d.showFailedAnswers(d.s.Rows()[from:])
		d.printRows(from)
		return d.end(ctx, rctx, res)
	}

	// The read-only stage runs before every write of every mode (F-1): the
	// settling, the sweep and the groups. Its searches need the marker.
	m, err := d.s.SaveMarker(d.rnd)
	if err != nil {
		d.say("the run marker could not be saved: nothing is written")
		return d.end(ctx, rctx, res)
	}
	d.marker = m
	d.stage(e2e.StageCalls)
	shapes := len(d.s.Rows())
	d.readStage(ctx)
	rows := d.s.Rows()[shapes:]
	res.ShapesPassed = ctx.Err() == nil && !d.wait.noAnswer() && !shapeFailed(rows)
	d.printRows(shapes)
	if !res.ShapesPassed {
		d.say("the read-only stage did not pass: nothing is written (no settling, no sweep, no group)")
		d.showFailedAnswers(rows)
		d.s.Stop()
		return d.end(ctx, rctx, res)
	}
	d.log.stop()
	d.showUnchecked()

	if d.plan.ShapesOnly {
		d.say("--shapes-only: the read-only stage passed; the run ends before any write")
		return d.end(ctx, rctx, res)
	}

	if d.plan.Settle != nil && d.goOn(ctx) {
		if !d.settle(ctx, *d.plan.Settle) {
			d.s.Stop()
			return d.end(ctx, rctx, res)
		}
	}
	if !d.goOn(ctx) {
		return d.end(ctx, rctx, res)
	}
	d.stage(e2e.StageSweep)
	// The stage is written to the record and synced, which takes a moment: a
	// run that was cancelled meanwhile does not start the sweep, whose closes
	// do not look at the cancel once it has started.
	if !d.goOn(ctx) {
		return d.end(ctx, rctx, res)
	}
	sw := d.s.Sweep(ctx, d.plan.Named)
	d.showSweep(sw)
	if sw.Stopped() || d.plan.SweepOnly {
		return d.end(ctx, rctx, res)
	}
	// A recovery of the sweep that failed does not stop the session (only a
	// blocked item does): the run stops here, so that it makes no new item
	// while one of an earlier run may be open. The recovery tries it again.
	if len(d.s.Unrecovered()) > 0 {
		d.say("the sweep could not confirm the recovery of an item: the run stops before it creates anything (the recovery goes on)")
		d.s.Stop()
		return d.end(ctx, rctx, res)
	}

	d.stage(e2e.StageCalls)
	calls := len(d.s.Rows())
	d.writeGroups(ctx, selected)
	d.printRows(calls)
	return d.end(ctx, rctx, res)
}

// shapeFailed reports whether a row of the read-only stage is an unexpected
// failure. The artifact download is the one exception, and only when it was
// answered (G-5): an answer that is not the 404 that the table expects reads
// nothing that a write uses (the id that it gets with no artifact is a
// guess). A download without an answer stops the run as any other request:
// the caller looks at waiter.noAnswer as well.
func shapeFailed(rows []e2e.RowResult) bool {
	return slices.ContainsFunc(rows, func(r e2e.RowResult) bool {
		return r.Outcome == e2e.OutcomeUnexpected && r.Step != e2e.StepActionsDownloadArtifact
	})
}

// end runs the recovery and fills the rest of res.
func (d *Driver) end(ctx, rctx context.Context, res Result) Result {
	res.complete = true
	res.Interrupted = ctx.Err() != nil
	if res.Interrupted {
		d.s.Stop()
	}
	d.stage(e2e.StageRecovery)
	rec := d.s
	if d.Recovery != nil {
		if c := d.Recovery(); c != nil {
			rec = d.s.Via(&echoCaller{inner: c, log: d.log, wait: d.wait})
		}
	}
	from := len(d.s.Rows())
	res.Unrecovered = rec.RecoverAll(rctx)
	res.TimedOut, res.Unanswered = d.wait.timedOut.Load(), d.wait.unanswered.Load()
	// The steps that have no row now did not run: those of the groups that
	// were not selected (the closes of rows 22 and 23 included, when nothing
	// of their kind was closed), and the rest of the selected groups, which
	// the run did not reach.
	for _, g := range allGroups {
		switch {
		case d.selected[g] && d.depFailed[g]:
			d.skipRest(g, e2e.ReasonDependency)
		case d.selected[g]:
			d.skipRest(g, e2e.ReasonStopped)
		default:
			d.skipRest(g, e2e.ReasonNotSelected)
		}
	}
	d.printRows(from)
	d.showUnrecovered(res.Unrecovered)
	d.showLateWrites()
	return res
}

// showUnchecked writes, once the read-only stage passed, what it checked and
// what it could not check before the first creation, and records the notes
// (F-2). The forms that the recovery reads of an item (its repository, the
// head and base of a pull request) are read only from an item: the stage
// reads none. The lists and searches are read on their first page only.
func (d *Driver) showUnchecked() {
	d.say("the read-only stage checked: the tool list, the probe, and the forms of rows 2 to 5 (the first page of each list and search)")
	d.say("not checked before the first creation: the identity of an item (its repository, the head and base of a pull request; the stage reads no item), and the next page of a list or a search")
	for _, n := range []e2e.Note{e2e.NoteIdentityNotChecked, e2e.NotePagingNotChecked} {
		if err := d.s.RecordNote(n); err != nil {
			d.say("the record could not take the note %s: %s", n, fixedError(err))
		}
	}
}

// nextStep is what the user does about anything that a run may have left on
// GitHub. The terminal never tells to close, to label or to delete by hand,
// nor which run comes next: whose item it is has to be checked first, and the
// runbook says how.
const nextStep = "change nothing on GitHub by hand yet, and start no other run: follow docs/dev/manual-test/ §8.6 (never merge)"

// showUnrecovered writes the items whose recovery was not confirmed, and
// where the next step is. After a creation that the get did not confirm
// (F-2), it is not known whether the item is open or has its label.
func (d *Driver) showUnrecovered(items []e2e.Item) {
	if len(items) == 0 {
		return
	}
	d.say("NOT RECOVERED: the recovery of these items was not confirmed:")
	for _, it := range items {
		d.say("  %s of %s/%s", it, e2e.Owner, e2e.Repo)
	}
	if d.notVerified {
		d.say("the run made an item and could not confirm it by reading it again: it may still be open, and it may not have the label %s", e2e.Label)
	}
	d.say(nextStep)
}

// showLateWrites writes, once, the writes that may have been sent and got no
// answer (by their deadline, or lost with the relay or its output), and
// records the note (F-5): the relay gives up the request, but GitHub may
// still apply it, after the recovery. The run is not a success (RunExit:
// request-without-answer).
//
// A creation has no number yet, and a pull request that is made late has no
// label (row 12 would put it): its title, which starts with the marker of the
// run, is what the user looks for.
func (d *Driver) showLateWrites() {
	late := d.wait.lateWrites()
	if len(late) == 0 || d.lateShown {
		return
	}
	d.lateShown = true
	d.say("a write got no answer: GitHub may still apply it later, after the recovery. Look at these on the GitHub page:")
	for _, l := range late {
		switch {
		case l.number > 0:
			d.say("  %s on #%d of %s/%s", l.what, l.number, e2e.Owner, e2e.Repo)
		case l.tool == e2e.StepPullCreate.Tool():
			d.say("  %s: look in %s/%s for a pull request from %s to %s, also one without the label %s, whose title starts with %s",
				l.what, e2e.Owner, e2e.Repo, e2e.HeadBranch, e2e.BaseBranch, e2e.Label, d.marker)
		default:
			d.say("  %s: look in %s/%s for an issue, also one without the label %s, whose title starts with %s",
				l.what, e2e.Owner, e2e.Repo, e2e.Label, d.marker)
		}
	}
	d.say(nextStep)
	if err := d.s.RecordNote(e2e.NoteWriteMayApplyLate); err != nil {
		d.say("the record could not take the note %s: %s", e2e.NoteWriteMayApplyLate, fixedError(err))
	}
}

// allGroups are the groups of the table, in its order.
var allGroups = []e2e.Group{e2e.GroupRead, e2e.GroupActions, e2e.GroupIssue, e2e.GroupPull, e2e.GroupReview}

// skipRest records the steps of g that have no row yet as not run for
// reason (Session.SkipRest).
func (d *Driver) skipRest(g e2e.Group, reason e2e.NotRunReason) {
	if reason == e2e.ReasonDependency {
		d.depFailed[g] = true
	}
	if err := d.s.SkipRest(g, reason); err != nil {
		d.say("the steps of the group %s that did not run could not be recorded: %s", g, fixedError(err))
	}
}

// readStage runs the reads of rows 2 to 5 (the groups read and actions,
// which every mode selects: Plan.Selected). Every entry
// is started only while the run goes on (goOn): a run that was cancelled
// starts no new call (F-4).
func (d *Driver) readStage(ctx context.Context) {
	if d.selected[e2e.GroupRead] && d.goOn(ctx) {
		both(func() {
			if d.goOn(ctx) {
				_, _ = d.b.ListPulls(ctx)
			}
			if d.goOn(ctx) {
				_, _ = d.b.SearchIssuesNoHit(ctx)
			}
		}, func() {
			if d.goOn(ctx) {
				_, _ = d.c.SearchPullsNoHit(ctx)
			}
		})
	}
	if d.selected[e2e.GroupActions] && d.goOn(ctx) {
		d.actions(ctx)
	}
}

// actions runs rows 3 to 5: it picks the workflow of e2e-ci.yml, a finished
// run of it, a job and an artifact of that run from the lists, and records
// the calls that cannot be made (a list that failed, or nothing to pick) as
// not run. A call that the run, cancelled or stopped, does not start gets
// its not-run row at the end (stopped). Rows 3 to 5 go through B and C as
// the table of §3.5 says: get_job_logs (row 5, both calls) through B.
func (d *Driver) actions(ctx context.Context) {
	runCalls := []e2e.ActionsCall{e2e.ActionsListWorkflowJobs, e2e.ActionsListArtifacts, e2e.ActionsGetRun, e2e.ActionsGetRunUsage,
		e2e.ActionsGetRunLogsURL, e2e.ActionsFailedJobLogs, e2e.ActionsGetJob, e2e.ActionsJobLogs, e2e.ActionsDownloadArtifact}
	// call sends one call when the run goes on; ok is false when it did not.
	call := func(s *e2e.Session, c e2e.ActionsCall, id int64) (a e2e.ActionsAnswer, ok bool) {
		if !d.goOn(ctx) {
			return e2e.ActionsAnswer{}, false
		}
		a, _ = s.Actions(ctx, c, id)
		return a, true
	}

	wf, ok := call(d.b, e2e.ActionsListWorkflows, 0)
	if !ok {
		return
	}
	if wf.Outcome != e2e.OutcomeOK {
		d.b.ActionsNotRun(e2e.ReasonDependency, append([]e2e.ActionsCall{e2e.ActionsGetWorkflow, e2e.ActionsListWorkflowRuns}, runCalls...)...)
		return
	}
	var workflow int64
	for _, w := range wf.Workflows {
		if w.E2ECI {
			workflow = w.ID
			break
		}
	}
	if workflow <= 0 {
		d.b.ActionsNotRun(e2e.ReasonPrecondition, append([]e2e.ActionsCall{e2e.ActionsGetWorkflow, e2e.ActionsListWorkflowRuns}, runCalls...)...)
		return
	}
	var runs e2e.ActionsAnswer
	var runsSent bool
	both(func() { runs, runsSent = call(d.b, e2e.ActionsListWorkflowRuns, workflow) },
		func() { _, _ = call(d.c, e2e.ActionsGetWorkflow, workflow) })
	if !runsSent {
		return
	}
	if runs.Outcome != e2e.OutcomeOK {
		d.b.ActionsNotRun(e2e.ReasonDependency, runCalls...)
		return
	}
	var run int64
	for _, r := range runs.Runs {
		if r.Completed {
			run = r.ID
			break
		}
	}
	if run <= 0 {
		// The memo would wait for a run of the pull request of row 11 and
		// try once more (§3.5); the harness does not (Known limits).
		d.b.ActionsNotRun(e2e.ReasonPrecondition, runCalls...)
		return
	}
	var jobs, artifacts e2e.ActionsAnswer
	var jobsSent, artifactsSent bool
	both(func() {
		jobs, jobsSent = call(d.b, e2e.ActionsListWorkflowJobs, run)
		_, _ = call(d.b, e2e.ActionsGetRun, run)
		_, _ = call(d.b, e2e.ActionsGetRunLogsURL, run)
		_, _ = call(d.b, e2e.ActionsFailedJobLogs, run)
	}, func() {
		artifacts, artifactsSent = call(d.c, e2e.ActionsListArtifacts, run)
		_, _ = call(d.c, e2e.ActionsGetRunUsage, run)
	})
	var jobCalls, artifactCall func()
	switch {
	case !jobsSent:
	case jobs.Outcome != e2e.OutcomeOK:
		d.b.ActionsNotRun(e2e.ReasonDependency, e2e.ActionsGetJob, e2e.ActionsJobLogs)
	case len(jobs.IDs) == 0:
		d.b.ActionsNotRun(e2e.ReasonPrecondition, e2e.ActionsGetJob, e2e.ActionsJobLogs)
	default:
		job := jobs.IDs[0]
		jobCalls = func() {
			_, _ = call(d.b, e2e.ActionsGetJob, job)
			_, _ = call(d.b, e2e.ActionsJobLogs, job)
		}
	}
	// download sends the download of the artifact id.
	download := func(id int64) func() {
		return func() { _, _ = call(d.c, e2e.ActionsDownloadArtifact, id) }
	}
	switch {
	case !artifactsSent:
	case artifacts.Outcome != e2e.OutcomeOK:
		d.c.ActionsNotRun(e2e.ReasonDependency, e2e.ActionsDownloadArtifact)
	case len(artifacts.IDs) == 0:
		// No artifact: the method is still called, with an id that is no
		// artifact of the repository, and its 404 is the expected answer
		// (§3.5 row 4).
		artifactCall = download(absentArtifactID)
	default:
		artifactCall = download(artifacts.IDs[0])
	}
	both(jobCalls, artifactCall)
}

// absentArtifactID is the artifact id of the download when the run has no
// artifact: artifact ids are global and the first ones were made long
// before the E2E repository, so it is no artifact of it, and the answer is
// taken to be a 404 (the expected rejection of the step). Another answer is
// an unexpected row, which does not keep the run from its writes
// (shapeFailed).
const absentArtifactID int64 = 1

// settle runs the settling of an earlier creation that the user named (and
// confirmed, for SettleCreationNone: run.sh asked). It reports whether it was
// settled.
func (d *Driver) settle(ctx context.Context, sp SettleSpec) bool {
	var err error
	if sp.Number > 0 {
		err = d.s.SettleCreation(ctx, sp.Marker, sp.Kind, sp.Number)
	} else {
		err = d.s.SettleCreationNone(sp.Marker, sp.Kind)
	}
	if err != nil {
		d.say("the settling of the %s of run %s was refused: %s", sp.Kind, runID(sp.Marker), fixedError(err))
		return false
	}
	d.say("the %s of run %s is settled; the sweep takes it on", sp.Kind, runID(sp.Marker))
	return true
}

// writeGroups runs the issue, PR and review groups that are selected.
func (d *Driver) writeGroups(ctx context.Context, selected map[e2e.Group]bool) {
	// A group that is not reached gets its not-run rows (stopped) at the end.
	if selected[e2e.GroupIssue] && d.goOn(ctx) {
		d.issueGroup(ctx)
	}
	if !selected[e2e.GroupPull] || !d.goOn(ctx) {
		return
	}
	v := d.pullGroup(ctx)
	if !selected[e2e.GroupReview] {
		return
	}
	switch {
	case v == nil:
		d.skipRest(e2e.GroupReview, e2e.ReasonDependency)
	case d.goOn(ctx):
		d.reviewGroup(ctx, v)
	}
}

// issueGroup runs rows 6 to 10 (row 23, the close, is the recovery's).
func (d *Driver) issueGroup(ctx context.Context) {
	v, err := d.s.CreateIssue(ctx)
	if v == nil {
		d.noteNotVerified(err)
		d.say("row 6 (create the issue): %s", fixedError(err))
		d.skipRest(e2e.GroupIssue, e2e.ReasonDependency)
		return
	}
	d.say("row 6: created %s", v.Item())
	for _, m := range []e2e.IssueRead{e2e.IssueGet, e2e.IssueGetComments, e2e.IssueGetSubIssues, e2e.IssueGetLabels, e2e.IssueGetParent} {
		if !d.goOn(ctx) {
			return
		}
		_, _ = d.s.ReadIssue(ctx, v, m)
	}
	for _, step := range []func(context.Context, *e2e.Verified) (e2e.Outcome, error){d.s.CommentIssue, d.s.UpdateIssueBody, d.searchIssue} {
		if !d.goOn(ctx) {
			return
		}
		_, _ = step(ctx, v)
	}
}

// searchIssue runs row 10 through relay C. While the search does not show the
// new issue yet, it is sent again within the bounds of package e2e; the first
// Ctrl-C ends the wait at once.
func (d *Driver) searchIssue(ctx context.Context, v *e2e.Verified) (e2e.Outcome, error) {
	return d.c.SearchIssueByMarker(ctx, v, func(ctx context.Context, t time.Duration) bool {
		d.say("row 10: the search does not show the new issue yet; it is sent again in %s", t)
		return d.pause(ctx, t)
	})
}

// pullGroup runs rows 11 to 15 (row 22, the close, is the recovery's), and
// returns the pull request for the review group (nil when it was not made).
func (d *Driver) pullGroup(ctx context.Context) *e2e.Verified {
	v, err := d.s.CreatePull(ctx)
	if v == nil {
		d.noteNotVerified(err)
		d.say("rows 11 and 12 (create and label the pull request): %s", fixedError(err))
		d.skipRest(e2e.GroupPull, e2e.ReasonDependency)
		return nil
	}
	d.say("row 11: created %s", v.Item())
	if !d.goOn(ctx) {
		return v
	}
	read := func(s *e2e.Session, ms ...e2e.PullRead) func() {
		return func() {
			for _, m := range ms {
				if ctx.Err() != nil || d.wait.noAnswer() {
					return
				}
				_, _ = s.ReadPull(ctx, v, m)
			}
		}
	}
	both(read(d.b, e2e.PullGet, e2e.PullGetDiff, e2e.PullGetStatus, e2e.PullGetFiles),
		read(d.c, e2e.PullGetCommits, e2e.PullGetReviews, e2e.PullGetComments, e2e.PullGetCheckRuns))
	for _, step := range []func() (e2e.Outcome, error){
		func() (e2e.Outcome, error) { return d.s.UpdatePullTitleBody(ctx, v) },
		func() (e2e.Outcome, error) { return d.s.SetPullDraft(ctx, v, true) },
		func() (e2e.Outcome, error) { return d.s.SetPullDraft(ctx, v, false) },
	} {
		if !d.goOn(ctx) {
			return v
		}
		_, _ = step()
	}
	return v
}

// reviewGroup runs rows 16 to 21 on the pull request v.
func (d *Driver) reviewGroup(ctx context.Context, v *e2e.Verified) {
	for _, step := range []func(context.Context, *e2e.Verified) (e2e.Outcome, error){
		d.s.CreateReview, d.s.AddReviewComment, d.s.SubmitReview, d.b.GetReviewComments,
		d.s.ReplyToReviewComment, d.s.CreatePendingReview, d.s.DeletePendingReview,
	} {
		if !d.goOn(ctx) {
			return
		}
		_, _ = step(ctx, v)
	}
}

// both runs f and g at once (either may be nil) and returns when both have.
// A panic of f or g does not end the process from its goroutine: it is
// taken there, and after both have returned, both panics with it on the
// goroutine of its caller (F-6), where the defers of the harness end the
// run (Ending). With two panics, the first one taken goes on.
func both(f, g func()) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first any
	for _, h := range []func(){f, g} {
		if h == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					mu.Lock()
					if first == nil {
						first = p
					}
					mu.Unlock()
				}
			}()
			h()
		}()
	}
	wg.Wait()
	if first != nil {
		panic(first)
	}
}

// notVerifiedText is the text of the error of package e2e of a creation that
// the get after it did not confirm (errNotVerified of session.go, which is
// not exported). Telling the error by its whole text is fragile, and a known
// limit of PR #91: if that text changes there, a creation that was not
// confirmed gets the general guidance of showUnrecovered instead of the one
// for it. Nothing else depends on it: the item is unrecovered either way.
const notVerifiedText = "the item is not one of this run that the session holds, confirmed in the E2E repository"

// noteNotVerified remembers a creation that the get did not confirm (F-2).
func (d *Driver) noteNotVerified(err error) {
	if err != nil && err.Error() == notVerifiedText {
		d.notVerified = true
	}
}

// e2eErrorTexts are the texts of the errors of package e2e that the
// harness may show. They are fixed texts of that package (errors.New, never
// wrapped); the harness compares the whole text, so that an error of
// another origin never shows its text.
var e2eErrorTexts = []string{
	"writes are closed: the gate did not pass, or the run has stopped",
	notVerifiedText,
	"an argument that the step does not allow",
	"a premise of the step was not ok; it was skipped",
	"the run has ended; the session takes no more calls",
	"the call got no answer",
	"the run stopped before the search showed the new issue",
	"the record of the run is not usable for a new session: one record has one session",
	"the creation was refused and the marker finds no item: nothing was created",
	"the result of the creation is not known: the marker did not find exactly one item",
	"the label of the new item is not there; the item was recovered at once",
	"the label of the new item is not there; its recovery could not be confirmed",
	"the run already created an item of this kind; it creates one of each",
	"the record of the run could not be written",
	"the run marker is not saved in the record; nothing is created",
	"the creation cannot be settled: no earlier run of the marker has a creation of the kind without its result, or the records name the item with another marker",
	"the item named does not show the marker of the creation: nothing was settled",
	"the settling could not be written to the record",
	"the executable is not found in the PATH that the relay would use",
	"the executable resolves to another file than the one approved in this run",
	"the executable is inside the working tree, or is a test double of this repository; the E2E does not run it",
	"the server definition for the E2E could not be built from the template",
	"the socket path of the hub would not fit; choose a shorter temporary folder",
	"a record of an earlier run cannot be read",
	"not a run marker",
}

// fixedError returns err for the terminal: an error of this package or of
// package e2e is a fixed text; anything else is shown as its type only.
func fixedError(err error) string {
	if err == nil {
		return "-"
	}
	var rf *e2e.RefFileError
	if errors.As(err, &rf) {
		// Its text is a fixed word of the step (reffile.go).
		return rf.Error()
	}
	if slices.Contains(e2eErrorTexts, err.Error()) {
		return err.Error()
	}
	for _, known := range []error{errTimeout, errFlag, errTemplate, errRunLock, errFinishedEarlier} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return fixedClientError(err)
}

// printRows writes the rows from index from on: their constants, classes,
// fixed words of the reason, statuses and durations.
func (d *Driver) printRows(from int) {
	rows := d.s.Rows()
	for _, r := range rows[min(from, len(rows)):] {
		fmt.Fprintf(d.term, "e2e: row %-3s %-34s %-31s %-9s %-19s %-12s status %s %dms\n",
			r.Step.Row(), r.Step.Tool(), r.Step.Method(), r.Purpose, r.Outcome, r.ReasonWord(), statusWord(r.Status), r.Duration.Milliseconds())
	}
}

// statusWord is the HTTP status of a row as it is written: three digits or
// "none".
func statusWord(n int) string {
	if n == e2e.StatusNone {
		return "none"
	}
	return fmt.Sprint(n)
}

// showToolList writes the result of row 1. The names that come from the
// server go through toTerminal.
func (d *Driver) showToolList(c e2e.ToolListCheck) {
	switch {
	case c.Passed:
		d.say("row 1 (tools/list): passed")
	case c.Unreadable:
		d.say("row 1 (tools/list): the answer could not be read (or it has a next page)")
	default:
		d.say("row 1 (tools/list): did not pass (missing tools %d, unexpected tools %d, missing methods %d, state_reason completed missing %t)",
			c.MissingTools, c.UnexpectedTools, c.MissingMethods, c.MissingStateReason)
	}
	for _, n := range c.MissingToolNames {
		d.say("  missing tool: %s", n)
	}
	for _, n := range c.MissingMethodNames {
		d.say("  missing method: %s", n)
	}
	for _, n := range c.UnexpectedToolNames {
		toTerminal(d.term, "unexpected tool", n)
	}
	d.say("uncalled methods %d, uncalled values of other enums %d", c.UncalledMethods, c.UncalledArgValues)
	for _, n := range c.UncalledMethodNames {
		toTerminal(d.term, "uncalled method", n)
	}
}

// showSweep writes the result of the sweep. A marker of a title comes from
// the server: it goes through toTerminal.
func (d *Driver) showSweep(r e2e.SweepResult) {
	for _, b := range r.Blocked {
		d.say("sweep: may not close %s (%s); nothing was closed after it", sweepItem(b.Item), b.Reason)
		if b.TitleMarker != "" {
			toTerminal(d.term, "title marker", b.TitleMarker)
		}
	}
	for _, it := range r.Recovered {
		d.say("sweep: recovered %s", it)
	}
	for _, it := range r.Unrecovered {
		d.say("sweep: the recovery of %s was not confirmed", it)
	}
	if len(r.Blocked) > 0 {
		d.say("the sweep stopped at the items above")
		d.say(nextStep)
	}
}

// sweepItem is an item of a block: "-" when there is none.
func sweepItem(it e2e.Item) string {
	if it.Number == 0 {
		return "-"
	}
	return it.String()
}

// showFailedAnswers shows, on the terminal only, the answers of the read-only
// stage whose rows did not pass (the class unexpected, or the rows of the
// probe), so that the user sees the form that the package did not read. They
// are never written to a record.
func (d *Driver) showFailedAnswers(rows []e2e.RowResult) {
	for _, e := range d.log.entries() {
		for _, r := range rows {
			if r.Outcome != e2e.OutcomeUnexpected && r.Step != e2e.StepProbeGet && r.Step != e2e.StepProbeMerge {
				continue
			}
			if e.tool != r.Step.Tool() || (e.method != "" && e.method != r.Step.Method()) {
				continue
			}
			label := "answer of " + r.Step.Tool()
			if e.method != "" {
				label += " " + e.method
			}
			toTerminal(d.term, label, e.text)
			break
		}
	}
}

// answerLog keeps the answers of the read-only stage, for showFailedAnswers.
type answerLog struct {
	mu   sync.Mutex
	on   bool
	list []loggedAnswer
}

type loggedAnswer struct {
	tool, method, text string
}

func (l *answerLog) start() { l.mu.Lock(); l.on = true; l.mu.Unlock() }

func (l *answerLog) stop() { l.mu.Lock(); l.on = false; l.list = nil; l.mu.Unlock() }

func (l *answerLog) add(tool string, args map[string]any, r e2e.Reply, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.on {
		return
	}
	m, _ := args["method"].(string)
	text := r.Text
	switch {
	case err != nil:
		text = "(no answer: " + fixedError(err) + ")"
	case r.RPCError != nil:
		text = fmt.Sprintf("(JSON-RPC error %d) %s", r.RPCError.Code, r.RPCError.Message)
	}
	l.list = append(l.list, loggedAnswer{tool: tool, method: m, text: text})
}

func (l *answerLog) entries() []loggedAnswer {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]loggedAnswer(nil), l.list...)
}

// lockedWriter writes one Write at a time: the lines of the run, of the
// reads of B and C, and of the notices of the waiter go to one terminal.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// waiter puts the deadline on every request, shows what a request waits for
// when it takes long, and remembers that one got no answer: by its deadline
// (timedOut), or for another reason (unanswered: the relay ended, its output
// could not be read, too many lines, a write that failed). Both are treated
// alike (noAnswer).
type waiter struct {
	term    io.Writer
	timeout time.Duration
	notice  time.Duration
	// withDeadline returns the context of one request, which ends with the
	// cause errDeadline when its deadline passes: context.WithTimeoutCause
	// with timeout (newWaiter). The tests end it at a point of their own, so
	// that they do not depend on the time a call takes.
	withDeadline func(context.Context) (context.Context, context.CancelFunc)
	timedOut     atomic.Bool
	unanswered   atomic.Bool

	// late are the writes that may have been sent and got no answer (F-5),
	// in their order.
	lateMu sync.Mutex
	late   []lateWrite
}

// noAnswer reports whether a request got no answer, for any reason.
func (w *waiter) noAnswer() bool { return w.timedOut.Load() || w.unanswered.Load() }

// lateWrite is a write that got no answer: its tool, what (the tool and its
// method, constants of the table) and the number of its item, 0 when it has
// none (a creation).
type lateWrite struct {
	tool, what string
	number     int64
}

// noteLate remembers a write that got no answer.
func (w *waiter) noteLate(l lateWrite) {
	w.lateMu.Lock()
	defer w.lateMu.Unlock()
	w.late = append(w.late, l)
}

// lateWrites returns the writes that got no answer.
func (w *waiter) lateWrites() []lateWrite {
	w.lateMu.Lock()
	defer w.lateMu.Unlock()
	return slices.Clone(w.late)
}

// newWaiter returns the waiter of a run: every request has the deadline
// timeout, and a request that takes longer than notice is shown.
func newWaiter(timeout, notice time.Duration) *waiter {
	return &waiter{timeout: timeout, notice: notice, withDeadline: func(ctx context.Context) (context.Context, context.CancelFunc) {
		return context.WithTimeoutCause(ctx, timeout, errDeadline)
	}}
}

// fresh returns a waiter with the terminal and the deadlines of w that has
// seen no request.
func (w *waiter) fresh() *waiter {
	return &waiter{term: w.term, timeout: w.timeout, notice: w.notice, withDeadline: w.withDeadline}
}

// errTimeout: a request got no answer within its deadline.
var errTimeout = errors.New("the request got no answer within its deadline")

// errDeadline is the cause of the end of the context of a request whose
// deadline has passed.
var errDeadline = errors.New("the deadline of the request has passed")

// do runs call with a context that has the deadline and not the cancel of
// ctx (the first Ctrl-C does not give up a call that went out: a write gets
// its answer, the number of a creation for the recovery). what names the
// request on the terminal: the tool and its method, constants of the table.
func (w *waiter) do(ctx context.Context, what string, call func(context.Context) error) error {
	return w.request(context.WithoutCancel(ctx), what, call)
}

// request is do with a context that keeps the cancel of ctx. An error of
// call means that the request got no answer, but for errRPC, the answer that
// is an error (ListTools).
func (w *waiter) request(ctx context.Context, what string, call func(context.Context) error) error {
	cctx, cancel := w.withDeadline(ctx)
	defer cancel()
	t := time.AfterFunc(w.notice, func() {
		fmt.Fprintf(w.term, "e2e: waiting for the answer to %s (it is given up after %s)\n", what, w.timeout)
	})
	defer t.Stop()
	err := call(cctx)
	switch {
	case err == nil || errors.Is(err, errRPC):
		return err
	case errors.Is(context.Cause(cctx), errDeadline):
		w.timedOut.Store(true)
		fmt.Fprintf(w.term, "e2e: no answer to %s within %s: taken as no answer\n", what, w.timeout)
		return errTimeout
	}
	w.unanswered.Store(true)
	fmt.Fprintf(w.term, "e2e: no answer to %s: %s\n", what, fixedError(err))
	return err
}

// listTools is tools/list of a with the deadline.
func (w *waiter) listTools(ctx context.Context, a Relay) ([]byte, error) {
	var raw []byte
	err := w.do(ctx, toolsListMethod, func(c context.Context) error {
		var err error
		raw, err = a.ListTools(c)
		return err
	})
	return raw, err
}

// echoCaller passes the calls to inner with the deadline of wait, and keeps
// their answers in log while it is on. It never calls into the session.
type echoCaller struct {
	inner e2e.Caller
	log   *answerLog
	wait  *waiter
}

func (e *echoCaller) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	what := name
	if m, ok := args["method"].(string); ok && m != "" {
		what += " " + m
	}
	var r e2e.Reply
	err := e.wait.do(ctx, what, func(c context.Context) error {
		var err error
		r, err = e.inner.CallTool(c, name, args)
		return err
	})
	if err != nil {
		r = e2e.Reply{}
	}
	var notSent *notSentError
	if err != nil && writeToolSet[name] && !errors.As(err, &notSent) {
		e.wait.noteLate(lateWrite{tool: name, what: what, number: itemNumber(args)})
	}
	e.log.add(name, args, r, err)
	return r, err
}

// writeToolSet are the tools of the steps of the table that write
// (StepID.IsWrite), and the merge of the probe: the relay must refuse it,
// but if it were sent on and applied, it would write.
var writeToolSet = func() map[string]bool {
	out := map[string]bool{e2e.StepProbeMerge.Tool(): true}
	for s := e2e.StepID(0); s.Tool() != "?"; s++ {
		if s.IsWrite() {
			out[s.Tool()] = true
		}
	}
	return out
}()

// The names of the arguments that hold the number of an item (steps.go of
// package e2e).
const (
	argIssueNumber = "issue_number"
	argPullNumber  = "pullNumber"
)

// itemNumber returns the number of the item of a call, 0 when it has none.
func itemNumber(args map[string]any) int64 {
	for _, k := range []string{argIssueNumber, argPullNumber} {
		switch n := args[k].(type) {
		case int:
			return int64(n)
		case int64:
			return n
		case float64:
			return int64(n)
		}
	}
	return 0
}

// maxShownBytes bounds what toTerminal shows of one text.
const maxShownBytes = 4 << 10

// toTerminal is the one place where the harness writes a text that came from
// the server (an answer, a tool name, a title marker): to the user's terminal
// only, never to a record, marked as such, with the control characters
// replaced and cut at maxShownBytes.
func toTerminal(w io.Writer, label, text string) {
	cut := false
	if len(text) > maxShownBytes {
		text, cut = text[:maxShownBytes], true
	}
	var b strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteRune('?')
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			b.WriteRune('?')
		default:
			b.WriteRune(r)
		}
	}
	if cut {
		b.WriteString(" [cut]")
	}
	fmt.Fprintf(w, "e2e: [terminal only, not recorded] %s:\n%s\n", label, b.String())
}
