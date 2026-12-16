package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// monitor watches the calls of the three fake relays of a run: a write goes
// only through relay A and never while a read of B or C is out, and no call
// comes after Run has returned.
type monitor struct {
	mu         sync.Mutex
	writing    int
	reading    int
	overlapBC  bool
	closed     bool
	violations []string
}

func (m *monitor) enter(relay, tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	write := slices.Contains(writeTools, tool)
	switch {
	case m.closed:
		m.violations = append(m.violations, fmt.Sprintf("%s %s after Run returned", relay, tool))
	case write && relay != "A":
		m.violations = append(m.violations, fmt.Sprintf("write %s through relay %s", tool, relay))
	case write && m.reading > 0:
		m.violations = append(m.violations, fmt.Sprintf("write %s while a read of B or C is out", tool))
	case !write && relay != "A" && m.writing > 0:
		m.violations = append(m.violations, fmt.Sprintf("read %s of %s while a write is out", tool, relay))
	}
	if write {
		m.writing++
	} else if relay != "A" {
		m.reading++
		if m.reading > 1 {
			m.overlapBC = true
		}
	}
}

func (m *monitor) leave(relay, tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Contains(writeTools, tool) {
		m.writing--
	} else if relay != "A" {
		m.reading--
	}
}

func (m *monitor) close() { m.mu.Lock(); m.closed = true; m.mu.Unlock() }

// fakeRelay is a relay on the fake GitHub.
type fakeRelay struct {
	name  string
	f     *fakeGitHub
	m     *monitor
	tools []byte
	// slow makes the reads of B and C take a while, so that they overlap.
	slow time.Duration
}

func (r *fakeRelay) CallTool(ctx context.Context, name string, args map[string]any) (Reply, error) {
	if ctx.Err() != nil {
		r.m.mu.Lock()
		r.m.violations = append(r.m.violations, fmt.Sprintf("%s %s with a context that has ended", r.name, name))
		r.m.mu.Unlock()
	}
	r.m.enter(r.name, name)
	defer r.m.leave(r.name, name)
	if r.slow > 0 && r.name != "A" {
		time.Sleep(r.slow)
	}
	return r.f.CallTool(ctx, name, args)
}

func (r *fakeRelay) ListTools(context.Context) ([]byte, error) { return r.tools, nil }

// driveRun is a Driver on the fake, with its record root and terminal.
type driveRun struct {
	t    *testing.T
	fake *fakeGitHub
	m    *monitor
	d    *Driver
	root string
	term *bytes.Buffer
}

func newDriveRun(t *testing.T, plan Plan, recs ...[]string) *driveRun {
	t.Helper()
	root := filepath.Join(t.TempDir(), "e2e-records")
	for i, lines := range recs {
		writeRecord(t, root, fmt.Sprintf("20261201T0000%02dZ", i), lines...)
	}
	return newDriveRunOn(t, plan, root, newFake(), newClock())
}

// newDriveRunOn is newDriveRun on the records root and the fake of earlier
// runs (a harness of sweep_test.go or settle_test.go).
func newDriveRunOn(t *testing.T, plan Plan, root string, fake *fakeGitHub, clock *fakeClock) *driveRun {
	t.Helper()
	clock.advance(time.Minute)
	j, err := CreateJournal(root, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	m := &monitor{}
	tools := toolListJSON(tableTools(), nil)
	relay := func(n string) *fakeRelay {
		return &fakeRelay{name: n, f: fake, m: m, tools: tools, slow: time.Millisecond}
	}
	term := &bytes.Buffer{}
	rnd := io.MultiReader(probeRand(), bytes.NewReader([]byte{1, 2, 3, 4}))
	d, err := newDriver(j, relay("A"), relay("B"), relay("C"), plan, term, clock.now, rnd)
	if err != nil {
		t.Fatal(err)
	}
	return &driveRun{t: t, fake: fake, m: m, d: d, root: root, term: term}
}

// run runs the calls and finishes the record, and checks the monitor.
func (r *driveRun) run(ctx context.Context) (Result, Verdict) {
	r.t.Helper()
	res := r.d.Run(ctx, context.Background())
	r.m.close()
	end := EndNormal
	if res.Interrupted {
		end = EndInterrupted
	}
	v, err := r.d.Finish(res, Versions{}, Counts{Approvals: 1, Hubs: 1, HubLogBytes: 10}, CleanupDone, end)
	if err != nil {
		r.t.Fatalf("Finish = %v", err)
	}
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	for _, v := range r.m.violations {
		r.t.Errorf("monitor: %s", v)
	}
	return res, v
}

// record returns run.txt of the run.
func (r *driveRun) record() string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.d.RecordDir(), runFileName))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

// rows returns the rows of the step.
func (r *driveRun) rows(st StepID) []RowResult {
	var out []RowResult
	for _, row := range r.d.Rows() {
		if row.Step == st {
			out = append(out, row)
		}
	}
	return out
}

func TestDriveFullRun(t *testing.T) {
	r := newDriveRun(t, Plan{})
	res, v := r.run(context.Background())
	if v != VerdictSuccess || v.ExitCode() != 0 {
		var bad []string
		for _, row := range r.d.Rows() {
			if row.Outcome == OutcomeUnexpected {
				bad = append(bad, fmt.Sprintf("%s %s", row.Step.Tool(), row.Step.Method()))
			}
		}
		t.Fatalf("verdict = %s, want success; unexpected rows: %v\n%s", v, bad, r.term)
	}
	if !res.ShapesPassed || len(res.Unrecovered) != 0 {
		t.Errorf("Result = %+v", res)
	}
	if !r.m.overlapBC {
		t.Error("the reads of B and C never went out together")
	}
	for _, it := range r.fake.items {
		if !it.closed {
			t.Errorf("%v is still open after the run", it.number)
		}
	}
	for _, st := range []StepID{StepIssueAddComment, StepIssueSearch, StepPullUpdateTitleBody, StepReviewGetComments, StepReviewPendingDelete, StepActionsGetJob, StepIssueClose, StepPullClose} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Outcome != OutcomeOK {
			t.Errorf("rows of %s %s = %+v, want ok", st.Tool(), st.Method(), rows)
		}
	}
	// The run of the fake has no artifact: the download is called with an id
	// that is no artifact, and its 404 is the expected rejection. Every step
	// ran, and has a row.
	if rows := r.rows(StepActionsDownloadArtifact); len(rows) != 1 || rows[0].Outcome != OutcomeExpectedRejection || rows[0].Status != 404 {
		t.Errorf("rows of the download = %+v, want the expected 404", rows)
	}
	for _, c := range r.fake.Calls() {
		if c.method() == "download_workflow_run_artifact" && c.args[argResourceID] != "1" {
			t.Errorf("download with resource_id %v, want 1", c.args[argResourceID])
		}
	}
	for _, row := range r.d.Rows() {
		if row.Outcome == OutcomeNotRun {
			t.Errorf("row %s %s %s: not run (%s)", row.Step.Row(), row.Step.Tool(), row.Step.Method(), row.Reason)
		}
	}
	for _, g := range allGroups {
		for _, st := range groupSteps(g) {
			if len(r.rows(st)) == 0 {
				t.Errorf("no row for %s %s %s", st.Row(), st.Tool(), st.Method())
			}
		}
	}
}

// TestDriveSweepsEarlierRuns: what an ended earlier run left open is closed
// by the sweep with --sweep-only, with --only read, and in a full run, before
// anything is created.
func TestDriveSweepsEarlierRuns(t *testing.T) {
	for name, plan := range map[string]Plan{"sweep only": {SweepOnly: true}, "only read": {Only: []Group{GroupRead}}, "full": {}} {
		t.Run(name, func(t *testing.T) {
			m := testMarker(t, 1)
			r := newDriveRun(t, plan, endedRun(m, Item{KindIssue, 5}, Item{KindPull, 6}))
			leftIssue(r.fake, 5, m)
			leftPull(r.fake, 6, m)
			res, v := r.run(context.Background())
			for _, it := range []*fakeItem{r.fake.item(KindIssue, 5), r.fake.item(KindPull, 6)} {
				if !it.closed {
					t.Errorf("%v #%d of the earlier run is still open", it.kind, it.number)
				}
			}
			if v.ExitCode() != 0 || len(res.Unrecovered) != 0 {
				t.Errorf("verdict %s, unrecovered %v\n%s", v, res.Unrecovered, r.term)
			}
			// The sweep closed before the first creation.
			firstCreate, lastSweepClose := -1, -1
			for i, c := range r.fake.Calls() {
				if (c.tool == "issue_write" && c.method() == "create") || c.tool == "create_pull_request" {
					if firstCreate < 0 {
						firstCreate = i
					}
				}
				if n := number(c.args, issueNumberArg); c.args[argState] == stateClosed && (n == 5 || n == 6) {
					lastSweepClose = i
				}
				if n := number(c.args, pullNumberArg); c.args[argState] == stateClosed && n == 6 {
					lastSweepClose = i
				}
			}
			if lastSweepClose < 0 || (firstCreate >= 0 && firstCreate < lastSweepClose) {
				t.Errorf("first creation at %d, last close of the sweep at %d", firstCreate, lastSweepClose)
			}
		})
	}
}

// TestDriveSweepStopsBeforeWrites: an earlier run without an end line stops
// the sweep, and the run writes nothing; naming it (--sweep-run) lets the
// sweep close what it left.
func TestDriveSweepStopsBeforeWrites(t *testing.T) {
	m := testMarker(t, 2)
	r := newDriveRun(t, Plan{}, openRun(m, Item{KindIssue, 5}))
	leftIssue(r.fake, 5, m)
	_, v := r.run(context.Background())
	if v != VerdictStopped {
		t.Errorf("verdict = %s, want stopped", v)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after the sweep stopped: %v", w)
	}

	named := newDriveRun(t, Plan{SweepOnly: true, Named: []Marker{m}}, openRun(m, Item{KindIssue, 5}))
	leftIssue(named.fake, 5, m)
	if _, v := named.run(context.Background()); v.ExitCode() != 0 || !named.fake.item(KindIssue, 5).closed {
		t.Errorf("--sweep-run: verdict %s, closed %t", v, named.fake.item(KindIssue, 5).closed)
	}
}

// TestDriveSettle: an unresolved creation of an earlier run stops the sweep
// until the user settles it: with its number (--settle) the sweep closes it,
// and with "none was made" (--settle-none) the sweep goes on.
func TestDriveSettle(t *testing.T) {
	t.Run("number", func(t *testing.T) {
		h := newHarness(t)
		m, n := unresolvedRun(t, h, true)
		if n == 0 {
			t.Fatal("the fake did not make the issue")
		}
		h.fake.override = unusableSearch
		r := newDriveRunOn(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: m, Kind: KindIssue, Number: n}}, h.root, h.fake, h.clock)
		_, v := r.run(context.Background())
		if v.ExitCode() != 0 || !r.fake.item(KindIssue, n).closed {
			t.Errorf("verdict %s, closed %t\n%s", v, r.fake.item(KindIssue, n).closed, r.term)
		}
	})
	t.Run("none", func(t *testing.T) {
		h := newHarness(t)
		m, n := unresolvedRun(t, h, false)
		if n != 0 {
			t.Fatal("the fake made the issue")
		}
		h.fake.override = unusableSearch
		r := newDriveRunOn(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: m, Kind: KindIssue}}, h.root, h.fake, h.clock)
		if _, v := r.run(context.Background()); v.ExitCode() != 0 {
			t.Errorf("verdict %s\n%s", v, r.term)
		}
	})
	t.Run("refused", func(t *testing.T) {
		h := newHarness(t)
		r := newDriveRunOn(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: testMarker(t, 9), Kind: KindPull}}, h.root, h.fake, h.clock)
		if _, v := r.run(context.Background()); v != VerdictStopped {
			t.Errorf("verdict %s, want stopped for a settling that is refused", v)
		}
		if r.fake.count("list_issues", "") != 0 {
			t.Error("the sweep ran after a refused settling")
		}
	})
	t.Run("without settling", func(t *testing.T) {
		// The search finds nothing: the sweep cannot tell whether the
		// creation made an item, and stops.
		h := newHarness(t)
		unresolvedRun(t, h, false)
		r := newDriveRunOn(t, Plan{}, h.root, h.fake, h.clock)
		res, v := r.run(context.Background())
		if !res.ShapesPassed || v != VerdictStopped {
			t.Errorf("shapes passed %t, verdict %s; want the sweep to stop the run", res.ShapesPassed, v)
		}
		if r.fake.count("list_issues", "") == 0 {
			t.Error("the sweep did not run")
		}
		if n := r.fake.count("create_pull_request", "") + r.fake.count("issue_write", "create"); n != 1 {
			// The one creation of the first run.
			t.Errorf("%d creations, want only the one of the first run", n)
		}
	})
}

func TestDriveShapeMismatchWritesNothing(t *testing.T) {
	const answer = "an answer of a form the package does not read"
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "actions_list" && c.method() == "list_workflows" {
			return Reply{HasResult: true, Text: answer}, nil, true
		}
		return Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if r.fake.count("list_issues", "") != 0 {
		t.Error("the sweep ran after a shape mismatch")
	}
	if res.ShapesPassed || v != VerdictStopped || v.ExitCode() == 0 {
		t.Fatalf("Result = %+v, verdict %s; want the shapes not passed and the run stopped", res, v)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after a shape mismatch: %v", w)
	}
	if n := r.fake.count("issue_write", "") + r.fake.count("create_pull_request", ""); n != 0 {
		t.Fatalf("%d creations after a shape mismatch", n)
	}
	out := r.term.String()
	if !strings.Contains(out, "[terminal only, not recorded]") || !strings.Contains(out, answer) {
		t.Errorf("the terminal does not show the answer of the stage:\n%s", out)
	}
	if strings.Contains(r.record(), answer) {
		t.Error("the record holds the text of an answer")
	}
	for _, st := range []StepID{StepIssueCreate, StepPullCreate, StepReviewCreate} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Outcome != OutcomeNotRun {
			t.Errorf("rows of %s = %+v, want not run", st.Tool(), rows)
		}
	}
}

// TestDriveListShapeStopsAtSweep: row 2 does not read the list of pull
// requests (ListPulls checks no form), but the sweep does, before any write.
func TestDriveListShapeStopsAtSweep(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "list_pull_requests" {
			return Reply{HasResult: true, Text: "not a list"}, nil, true
		}
		return Reply{}, nil, false
	}
	_, v := r.run(context.Background())
	if v != VerdictStopped {
		t.Fatalf("verdict = %s, want stopped", v)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after an unreadable list: %v", w)
	}
}

func TestDriveShapesOnly(t *testing.T) {
	r := newDriveRun(t, Plan{ShapesOnly: true})
	res, v := r.run(context.Background())
	if !res.ShapesPassed {
		t.Fatalf("Result = %+v\n%s", res, r.term)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes with --shapes-only: %v", w)
	}
	if r.fake.count("list_issues", "") != 0 {
		t.Error("the sweep ran with --shapes-only")
	}
	if v.ExitCode() != 0 {
		t.Errorf("verdict = %s, want success for passed shapes", v)
	}
	if rows := r.rows(StepIssueCreate); len(rows) != 1 || rows[0].Reason != ReasonNotSelected {
		t.Errorf("rows of the issue creation = %+v, want not selected", rows)
	}
}

func TestDriveSweepOnly(t *testing.T) {
	r := newDriveRun(t, Plan{SweepOnly: true})
	_, _ = r.run(context.Background())
	if r.fake.count("list_issues", "") == 0 {
		t.Error("the sweep did not run")
	}
	for _, st := range []StepID{StepReadListPulls, StepActionsListWorkflows, StepIssueCreate} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != ReasonNotSelected {
			t.Errorf("rows of %s %s = %+v, want not selected", st.Tool(), st.Method(), rows)
		}
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes with --sweep-only and nothing to sweep: %v", w)
	}
	if strings.Contains(r.record(), "\n"+lineMarker+"\t") {
		t.Error("--sweep-only saved a marker")
	}
}

func TestDriveGateFails(t *testing.T) {
	r := newDriveRun(t, Plan{})
	tools := tableTools()
	short := toolListJSON(tools[1:], nil)
	r.d.a.(*fakeRelay).tools = short
	res, v := r.run(context.Background())
	if res.ToolList.Passed || v != VerdictStopped {
		t.Fatalf("Result = %+v, verdict %s", res, v)
	}
	for _, c := range r.fake.Calls() {
		t.Errorf("call %s %s after a failed tools/list", c.tool, c.method())
	}
}

func TestDriveOnlyIssue(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []Group{GroupIssue}})
	_, v := r.run(context.Background())
	if v.ExitCode() != 0 {
		t.Fatalf("verdict = %s\n%s", v, r.term)
	}
	if r.fake.count("create_pull_request", "") != 0 || r.fake.count("actions_list", "") != 0 {
		t.Error("a group that was not selected ran")
	}
	if r.fake.count("issue_write", "create") != 1 {
		t.Error("the issue group did not run")
	}
}

func TestDrivePullFailsSkipsReview(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "create_pull_request" {
			return ghError("create pull request", "/pulls", 422, "Validation Failed"), nil, true
		}
		return Reply{}, nil, false
	}
	_, v := r.run(context.Background())
	if v == VerdictSuccess {
		t.Fatal("verdict = success with a failed creation")
	}
	if r.fake.count("pull_request_review_write", "") != 0 {
		t.Error("the review group ran without its pull request")
	}
	if rows := r.rows(StepReviewCreate); len(rows) != 1 || rows[0].Reason != ReasonDependency {
		t.Errorf("rows of the review = %+v, want not run (dependency)", rows)
	}
}

func TestDriveInterruptedRecovers(t *testing.T) {
	r := newDriveRun(t, Plan{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The interrupt comes while the creation of the issue is out: it gets
	// its answer, and the issue is recovered.
	r.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "create" {
			cancel()
		}
		return Reply{}, nil, false
	}
	res, v := r.run(ctx)
	if !res.Interrupted || v == VerdictSuccess {
		t.Fatalf("Result = %+v, verdict %s", res, v)
	}
	if r.fake.count("create_pull_request", "") != 0 {
		t.Error("the run went on after the interrupt")
	}
	open := 0
	for _, it := range r.fake.items {
		if !it.closed {
			open++
		}
	}
	if open != 0 || len(res.Unrecovered) != 0 || len(r.fake.items) != 1 {
		t.Errorf("items %d, open after the recovery %d, unrecovered %v", len(r.fake.items), open, res.Unrecovered)
	}
	if !strings.Contains(r.record(), "interrupted") {
		t.Error("the record does not say the run was interrupted")
	}
}

func TestDriveRecoveryCaller(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []Group{GroupIssue}})
	rec := &fakeRelay{name: "A", f: r.fake, m: r.m}
	used := false
	r.d.Recovery = func() Caller { used = true; return rec }
	_, _ = r.run(context.Background())
	if !used {
		t.Fatal("the recovery did not ask for its caller")
	}
	for _, it := range r.fake.items {
		if !it.closed {
			t.Errorf("%v is still open", it.number)
		}
	}
}

// TestDriveFinishWithoutRun: when the relays do not start, the harness ends
// the record without Run: an interrupted end line, no marker, the counts of
// the tool list unknown, and a verdict that is not success.
func TestDriveFinishWithoutRun(t *testing.T) {
	r := newDriveRun(t, Plan{})
	v, err := r.d.Finish(Result{}, Versions{}, Counts{Approvals: -1, Hubs: 0, HubLogBytes: -1}, CleanupDone, EndInterrupted)
	if err != nil || v == VerdictSuccess {
		t.Fatalf("Finish = %s, %v", v, err)
	}
	rec := r.record()
	if !strings.Contains(rec, "\n"+lineEnd+"\tinterrupted\t") || strings.Contains(rec, "\n"+lineMarker+"\t") {
		t.Errorf("record:\n%s", rec)
	}
	if len(r.fake.Calls()) != 0 {
		t.Error("a call went out")
	}
}

func TestToTerminal(t *testing.T) {
	var b bytes.Buffer
	toTerminal(&b, "answer", "a\x1b[31mb c\nd\xff"+strings.Repeat("z", maxShownBytes))
	out := b.String()
	if strings.ContainsAny(out, "\x1b ") || !utf8.ValidString(out) {
		t.Errorf("control bytes reach the terminal: %q", out[:40])
	}
	if !strings.HasPrefix(out, "e2e: [terminal only, not recorded] answer:\n") || !strings.HasSuffix(out, "[cut]\n") {
		t.Errorf("toTerminal = %q...", out[:60])
	}
}

func TestFixedError(t *testing.T) {
	if got := fixedError(errCreateUnresolved); got != errCreateUnresolved.Error() {
		t.Errorf("fixedError(known) = %q", got)
	}
	if got := fixedError(fmt.Errorf("upstream said %s", "secret")); strings.Contains(got, "secret") {
		t.Errorf("fixedError(other) = %q", got)
	}
}
