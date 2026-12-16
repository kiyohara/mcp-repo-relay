package e2e

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// This file holds the order of the calls of a run (docs/design/m4-github-e2e.md
// §3.4 items 5 and 6, §3.5, and the read-only stage of the note of §11.1):
// what the files with the e2e tag run once the relays are up. It sends every
// call through the entries of [Session] and nothing else; the only requests
// that it sends itself are tools/list (row 1) through [Relay]. It starts
// nothing.
//
// The order:
//
//  1. row 1 (tools/list) and row 1a (the allowlist probe), through relay A;
//  2. the marker is saved, and the read-only stage runs: the reads of rows 2
//     to 5 of the groups of the run, from relays B and C at once. When one of
//     them is an unexpected failure (an answer whose form the package does
//     not read is one), nothing is written: the run stops, and the answers of
//     the stage that did not pass are shown on the terminal only;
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
// contract of doc.go).

// Relay is a connection to one relay: its tool calls, and tools/list.
type Relay interface {
	Caller
	ListTools(ctx context.Context) ([]byte, error)
}

// Result is what Run saw, for the end of the run.
type Result struct {
	// ToolList and Probe are the results of rows 1 and 1a.
	ToolList ToolListCheck
	Probe    ProbeResult
	// ShapesPassed is true when the read-only stage ran and none of its rows
	// was an unexpected failure.
	ShapesPassed bool
	// Interrupted is true when the context of the run ended before the calls
	// did (the first Ctrl-C).
	Interrupted bool
	// Unrecovered are the items whose recovery was not confirmed.
	Unrecovered []Item
}

// Driver runs the calls of one run.
type Driver struct {
	s, b, c *Session
	a       Relay
	plan    Plan
	term    io.Writer
	log     *answerLog
	rnd     io.Reader
	// selected are the groups of the run (set by Run).
	selected map[Group]bool
	// recovered is set once the recovery has run.
	recovered bool
	// depFailed are the groups whose premise (a creation) failed.
	depFailed map[Group]bool

	// Recovery, when set, is called before the recovery: when it returns a
	// Caller, the recovery goes through it (a new relay, when relay A has
	// ended). The harness sets it.
	Recovery func() Caller
}

// NewDriver makes the session of the run on the journal j: its calls go
// through relay a, and the reads of B and C through b and c. term is the
// user's terminal: the progress, and the only place where a text of the
// server is shown (toTerminal). The clock is time.Now and the random source
// crypto/rand.Reader (the contract of doc.go).
func NewDriver(j *Journal, a Relay, b, c Caller, plan Plan, term io.Writer) (*Driver, error) {
	return newDriver(j, a, b, c, plan, term, time.Now, rand.Reader)
}

// newDriver is NewDriver with the clock and the random source of the tests.
func newDriver(j *Journal, a Relay, b, c Caller, plan Plan, term io.Writer, now func() time.Time, rnd io.Reader) (*Driver, error) {
	log := &answerLog{}
	s, err := NewSession(&echoCaller{inner: a, log: log}, j, now)
	if err != nil {
		return nil, err
	}
	return &Driver{
		s:    s,
		b:    s.Via(&echoCaller{inner: b, log: log}),
		c:    s.Via(&echoCaller{inner: c, log: log}),
		a:    a,
		plan: plan,
		term: term,
		log:  log,
		rnd:  rnd,
	}, nil
}

// Stage writes the start of stage st to the record.
func (d *Driver) Stage(st Stage) error { return d.s.Stage(st) }

// RecordDir returns the record folder of the run.
func (d *Driver) RecordDir() string { return d.s.RecordDir() }

// Rows returns the results of the calls so far.
func (d *Driver) Rows() []RowResult { return d.s.Rows() }

// Finish ends the record (Session.Finish), with the counts of the tool list
// of row 1 added to c. It is called once, after Run has returned and after
// every other request to the relays has returned.
func (d *Driver) Finish(res Result, v Versions, c Counts, cleanup Cleanup, end End) (Verdict, error) {
	c.UncalledMethods = res.ToolList.UncalledMethods
	c.UncalledArgValues = res.ToolList.UncalledArgValues
	if res.ToolList.Unreadable || d.selected == nil {
		// The tool list could not be read, or Run did not run (the relays
		// did not start): unknown.
		c.UncalledMethods, c.UncalledArgValues = -1, -1
	}
	return d.s.Finish(v, c, cleanup, end)
}

// say writes a line of the harness to the terminal: fixed words, constants
// and numbers only.
func (d *Driver) say(format string, args ...any) {
	fmt.Fprintf(d.term, "e2e: "+format+"\n", args...)
}

// stage records the start of st; a record that cannot take it stops the run.
func (d *Driver) stage(st Stage) {
	if err := d.s.Stage(st); err != nil {
		d.say("the record of the run could not take the stage %s; the run stops", st)
		d.s.Stop()
	}
}

// goOn reports whether the calls of the table may go on.
func (d *Driver) goOn(ctx context.Context) bool { return ctx.Err() == nil && !d.s.Stopped() }

// Run runs the calls of the run with ctx, and the recovery with rctx (which
// the first Ctrl-C does not end). It returns when every call has returned.
func (d *Driver) Run(ctx, rctx context.Context) Result {
	var res Result
	selected := map[Group]bool{}
	for _, g := range d.plan.Selected() {
		selected[g] = true
	}
	d.selected = selected
	d.depFailed = map[Group]bool{}
	for _, g := range allGroups {
		if !selected[g] {
			d.skipMissing(g, ReasonNotSelected)
		}
	}

	d.log.start()
	from := len(d.s.Rows())
	d.stage(StageToolList)
	raw, err := d.a.ListTools(ctx)
	if err != nil {
		raw = nil
	}
	res.ToolList = d.s.CheckToolList(raw)
	d.showToolList(res.ToolList)
	d.stage(StageProbe)
	res.Probe = d.s.ProbeAllowlist(ctx, d.rnd)
	d.say("row 1a (allowlist probe): %s", res.Probe)
	if !res.ToolList.Passed || res.Probe != ProbePassed {
		d.say("rows 1 and 1a did not pass: nothing is written")
		d.showFailedAnswers(d.s.Rows()[from:])
		d.printRows(from)
		return d.end(ctx, rctx, res)
	}

	if !d.plan.SweepOnly {
		if _, err := d.s.SaveMarker(d.rnd); err != nil {
			d.say("the run marker could not be saved: nothing is written")
			return d.end(ctx, rctx, res)
		}
		d.stage(StageCalls)
		shapes := len(d.s.Rows())
		d.readStage(ctx, selected)
		rows := d.s.Rows()[shapes:]
		res.ShapesPassed = ctx.Err() == nil && !hasOutcome(rows, OutcomeUnexpected)
		d.printRows(shapes)
		if !res.ShapesPassed {
			d.say("the read-only stage did not pass: nothing is written")
			d.showFailedAnswers(rows)
			d.s.Stop()
			return d.end(ctx, rctx, res)
		}
	}
	d.log.stop()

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
	d.stage(StageSweep)
	sw := d.s.Sweep(ctx, d.plan.Named)
	d.showSweep(sw)
	if sw.Stopped() || d.plan.SweepOnly {
		return d.end(ctx, rctx, res)
	}

	d.stage(StageCalls)
	calls := len(d.s.Rows())
	d.writeGroups(ctx, selected)
	d.printRows(calls)
	return d.end(ctx, rctx, res)
}

// end runs the recovery and fills the rest of res.
func (d *Driver) end(ctx, rctx context.Context, res Result) Result {
	res.Interrupted = ctx.Err() != nil
	if res.Interrupted {
		d.s.Stop()
	}
	d.stage(StageRecovery)
	rec := d.s
	if d.Recovery != nil {
		if c := d.Recovery(); c != nil {
			rec = d.s.Via(c)
		}
	}
	from := len(d.s.Rows())
	res.Unrecovered = rec.RecoverAll(rctx)
	d.recovered = true
	// The steps that have no row now did not run: those of the groups that
	// were not selected (the closes of rows 22 and 23 included, when the
	// sweep closed nothing), and the rest of the selected groups, which the
	// run did not reach.
	for _, g := range allGroups {
		switch {
		case d.selected[g] && d.depFailed[g]:
			d.skipMissing(g, ReasonDependency)
		case d.selected[g]:
			d.skipMissing(g, ReasonStopped)
		default:
			d.skipMissing(g, ReasonNotSelected)
		}
	}
	d.printRows(from)
	if len(res.Unrecovered) > 0 {
		d.say("NOT RECOVERED: the recovery of these items was not confirmed:")
		for _, it := range res.Unrecovered {
			d.say("  %s of %s", it, fullName)
		}
		d.say("close them by hand on GitHub (label %s, then close; never merge), or run scripts/manual/e2e/run.sh --sweep-only", Label)
	}
	return res
}

// allGroups are the groups of the table, in its order.
var allGroups = []Group{GroupRead, GroupActions, GroupIssue, GroupPull, GroupReview}

// skipMissing records the steps of the group g that have no row yet as not
// run for reason (and keeps them from running later). It is not
// Session.SkipGroup, which adds a row for every step of the group, those that
// ran included: it reaches into the tracker of the session (the same calls
// as SkipGroup, for the steps without a row). Before the recovery, the closes
// of rows 22 and 23 are left alone: the recovery and the sweep make them.
func (d *Driver) skipMissing(g Group, reason NotRunReason) {
	if reason == ReasonDependency {
		d.depFailed[g] = true
	}
	has := map[StepID]bool{}
	for _, r := range d.s.Rows() {
		has[r.Step] = true
	}
	for _, st := range groupSteps(g) {
		if !d.recovered && (st == StepIssueClose || st == StepPullClose) {
			continue
		}
		if !has[st] {
			d.s.tracker.block(st, reason)
			d.s.tracker.skip(st, reason)
		}
	}
}

// readStage runs the reads of rows 2 to 5 of the selected groups.
func (d *Driver) readStage(ctx context.Context, selected map[Group]bool) {
	if selected[GroupRead] && d.goOn(ctx) {
		both(func() {
			_, _ = d.b.ListPulls(ctx)
			_, _ = d.b.SearchIssuesNoHit(ctx)
		}, func() {
			_, _ = d.c.SearchPullsNoHit(ctx)
		})
	}
	if selected[GroupActions] && d.goOn(ctx) {
		d.actions(ctx)
	}
}

// actions runs rows 3 to 5: it picks the workflow of e2e-ci.yml, a finished
// run of it, a job and an artifact of that run from the lists, and records
// the calls that cannot be made (a list that failed, or nothing to pick) as
// not run.
func (d *Driver) actions(ctx context.Context) {
	runCalls := []ActionsCall{ActionsListWorkflowJobs, ActionsListArtifacts, ActionsGetRun, ActionsGetRunUsage,
		ActionsGetRunLogsURL, ActionsFailedJobLogs, ActionsGetJob, ActionsJobLogs, ActionsDownloadArtifact}

	wf, _ := d.b.Actions(ctx, ActionsListWorkflows, 0)
	if wf.Outcome != OutcomeOK {
		d.b.ActionsNotRun(ReasonDependency, append([]ActionsCall{ActionsGetWorkflow, ActionsListWorkflowRuns}, runCalls...)...)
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
		d.b.ActionsNotRun(ReasonPrecondition, append([]ActionsCall{ActionsGetWorkflow, ActionsListWorkflowRuns}, runCalls...)...)
		return
	}
	var runs ActionsAnswer
	both(func() { runs, _ = d.b.Actions(ctx, ActionsListWorkflowRuns, workflow) },
		func() { _, _ = d.c.Actions(ctx, ActionsGetWorkflow, workflow) })
	if runs.Outcome != OutcomeOK {
		d.b.ActionsNotRun(ReasonDependency, runCalls...)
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
		// try once more (§3.5); the harness does not wait on the clock.
		d.b.ActionsNotRun(ReasonPrecondition, runCalls...)
		return
	}
	var jobs, artifacts ActionsAnswer
	both(func() {
		jobs, _ = d.b.Actions(ctx, ActionsListWorkflowJobs, run)
		_, _ = d.b.Actions(ctx, ActionsGetRun, run)
		_, _ = d.b.Actions(ctx, ActionsGetRunLogsURL, run)
	}, func() {
		artifacts, _ = d.c.Actions(ctx, ActionsListArtifacts, run)
		_, _ = d.c.Actions(ctx, ActionsGetRunUsage, run)
		_, _ = d.c.Actions(ctx, ActionsFailedJobLogs, run)
	})
	var jobCalls, artifactCall func()
	switch {
	case jobs.Outcome != OutcomeOK:
		d.b.ActionsNotRun(ReasonDependency, ActionsGetJob, ActionsJobLogs)
	case len(jobs.IDs) == 0:
		d.b.ActionsNotRun(ReasonPrecondition, ActionsGetJob, ActionsJobLogs)
	default:
		job := jobs.IDs[0]
		jobCalls = func() {
			_, _ = d.b.Actions(ctx, ActionsGetJob, job)
			_, _ = d.b.Actions(ctx, ActionsJobLogs, job)
		}
	}
	switch {
	case artifacts.Outcome != OutcomeOK:
		d.c.ActionsNotRun(ReasonDependency, ActionsDownloadArtifact)
	case len(artifacts.IDs) == 0:
		// No artifact: the method is still called, with an id that is no
		// artifact of the repository, and its 404 is the expected answer
		// (§3.5 row 4).
		artifactCall = func() { _, _ = d.c.Actions(ctx, ActionsDownloadArtifact, absentArtifactID) }
	default:
		artifact := artifacts.IDs[0]
		artifactCall = func() { _, _ = d.c.Actions(ctx, ActionsDownloadArtifact, artifact) }
	}
	both(jobCalls, artifactCall)
}

// absentArtifactID is the artifact id of the download when the run has no
// artifact: artifact ids are global and the first ones were made long
// before the E2E repository, so it is no artifact of it, and the answer is
// a 404 (the expected rejection of the step).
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
func (d *Driver) writeGroups(ctx context.Context, selected map[Group]bool) {
	// A group that is not reached gets its not-run rows (stopped) at the end.
	if selected[GroupIssue] && d.goOn(ctx) {
		d.issueGroup(ctx)
	}
	if !selected[GroupPull] || !d.goOn(ctx) {
		return
	}
	v := d.pullGroup(ctx)
	if !selected[GroupReview] {
		return
	}
	switch {
	case v == nil:
		d.skipMissing(GroupReview, ReasonDependency)
	case d.goOn(ctx):
		d.reviewGroup(ctx, v)
	}
}

// issueGroup runs rows 6 to 10 (row 23, the close, is the recovery's).
func (d *Driver) issueGroup(ctx context.Context) {
	v, err := d.s.CreateIssue(ctx)
	if v == nil {
		d.say("row 6 (create the issue): %v", fixedError(err))
		d.skipMissing(GroupIssue, ReasonDependency)
		return
	}
	d.say("row 6: created %s", v.Item())
	for _, m := range []IssueRead{IssueGet, IssueGetComments, IssueGetSubIssues, IssueGetLabels, IssueGetParent} {
		if !d.goOn(ctx) {
			return
		}
		_, _ = d.s.ReadIssue(ctx, v, m)
	}
	for _, step := range []func(context.Context, *Verified) (Outcome, error){d.s.CommentIssue, d.s.UpdateIssueBody, d.c.SearchIssueByMarker} {
		if !d.goOn(ctx) {
			return
		}
		_, _ = step(ctx, v)
	}
}

// pullGroup runs rows 11 to 15 (row 22, the close, is the recovery's), and
// returns the pull request for the review group (nil when it was not made).
func (d *Driver) pullGroup(ctx context.Context) *Verified {
	v, err := d.s.CreatePull(ctx)
	if v == nil {
		d.say("rows 11 and 12 (create and label the pull request): %v", fixedError(err))
		d.skipMissing(GroupPull, ReasonDependency)
		return nil
	}
	d.say("row 11: created %s", v.Item())
	if !d.goOn(ctx) {
		return v
	}
	read := func(s *Session, ms ...PullRead) func() {
		return func() {
			for _, m := range ms {
				if ctx.Err() != nil {
					return
				}
				_, _ = s.ReadPull(ctx, v, m)
			}
		}
	}
	both(read(d.b, PullGet, PullGetDiff, PullGetStatus, PullGetFiles),
		read(d.c, PullGetCommits, PullGetReviews, PullGetComments, PullGetCheckRuns))
	for _, step := range []func() (Outcome, error){
		func() (Outcome, error) { return d.s.UpdatePullTitleBody(ctx, v) },
		func() (Outcome, error) { return d.s.SetPullDraft(ctx, v, true) },
		func() (Outcome, error) { return d.s.SetPullDraft(ctx, v, false) },
	} {
		if !d.goOn(ctx) {
			return v
		}
		_, _ = step()
	}
	return v
}

// reviewGroup runs rows 16 to 21 on the pull request v.
func (d *Driver) reviewGroup(ctx context.Context, v *Verified) {
	for _, step := range []func(context.Context, *Verified) (Outcome, error){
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
func both(f, g func()) {
	var wg sync.WaitGroup
	for _, h := range []func(){f, g} {
		if h == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			h()
		}()
	}
	wg.Wait()
}

// hasOutcome reports whether a row of rows has the outcome o.
func hasOutcome(rows []RowResult, o Outcome) bool {
	for _, r := range rows {
		if r.Outcome == o {
			return true
		}
	}
	return false
}

// fixedError returns err for the terminal: the errors of this package are
// fixed texts; anything else is shown as its type only.
func fixedError(err error) string {
	if err == nil {
		return "-"
	}
	for _, known := range fixedErrors {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return fixedClientError(err)
}

// fixedErrors are the errors of this package whose texts are fixed.
var fixedErrors = []error{
	errWritesClosed, errNotVerified, errBadArgs, errNotReady, errFinished, errNoAnswer, errJournalInUse,
	errCreateFailed, errCreateUnresolved, errLabelRecovered, errLabelUnrecovered, errCreatedTwice,
	errMarkerNotSaved, errJournal, errSettleRefused, errSettleUnverified, errSettleRecord,
}

// printRows writes the rows from index from on: their constants, classes,
// statuses and durations.
func (d *Driver) printRows(from int) {
	rows := d.s.Rows()
	for _, r := range rows[min(from, len(rows)):] {
		fmt.Fprintf(d.term, "e2e: row %-3s %-34s %-31s %-9s %-19s %-12s status %s %dms\n",
			r.Step.Row(), r.Step.Tool(), r.Step.Method(), r.Purpose, r.Outcome, r.Reason, statusWord(r.Status), r.Duration.Milliseconds())
	}
}

// statusWord is the HTTP status of a row as it is written: three digits or
// "none".
func statusWord(n int) string {
	if n == StatusNone {
		return "none"
	}
	return fmt.Sprint(n)
}

// showToolList writes the result of row 1. The names that come from the
// server go through toTerminal.
func (d *Driver) showToolList(c ToolListCheck) {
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
func (d *Driver) showSweep(r SweepResult) {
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
		d.say("the sweep stopped: look at the items above on GitHub; see the steps of docs/manual-test.md (--sweep-run, --settle, --settle-none)")
	}
}

// sweepItem is an item of a block: "-" when there is none.
func sweepItem(it Item) string {
	if it.Number == 0 {
		return "-"
	}
	return it.String()
}

// showFailedAnswers shows, on the terminal only, the answers of the read-only
// stage whose rows did not pass (the class unexpected, or the rows of the
// probe), so that the user sees the form that the package did not read. They
// are never written to a record.
func (d *Driver) showFailedAnswers(rows []RowResult) {
	for _, e := range d.log.entries() {
		for _, r := range rows {
			if r.Outcome != OutcomeUnexpected && r.Step != StepProbeGet && r.Step != StepProbeMerge {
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

func (l *answerLog) add(tool string, args map[string]any, r Reply, err error) {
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

// echoCaller passes the calls to inner, and keeps their answers in log while
// it is on. It never calls into the session.
//
// A call that went out is not given up when the context of the run ends (the
// first Ctrl-C): inner gets a context without its cancel, so that a write
// that went out gets its answer (the number of a creation, for the
// recovery). The run stops between the calls (goOn); the second Ctrl-C ends
// the harness at once.
type echoCaller struct {
	inner Caller
	log   *answerLog
}

func (e *echoCaller) CallTool(ctx context.Context, name string, args map[string]any) (Reply, error) {
	r, err := e.inner.CallTool(context.WithoutCancel(ctx), name, args)
	e.log.add(name, args, r, err)
	return r, err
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
