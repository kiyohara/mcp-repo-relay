package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// toolsList is the name under which the monitor sees tools/list.
const toolsList = "tools/list"

// monitor watches the calls of the three fake relays of a run: a write goes
// only through relay A, never while another write or a read of B or C is
// out; tools/list goes through relay A while nothing else is out; and no
// call comes after Run has returned.
type monitor struct {
	mu         sync.Mutex
	writing    int
	reading    int
	listing    int
	overlapBC  bool
	closed     bool
	violations []string
}

func (m *monitor) violation(v string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.violations = append(m.violations, v)
}

func (m *monitor) enter(relay, tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	write := slices.Contains(writeTools, tool)
	switch {
	case m.closed:
		m.violations = append(m.violations, fmt.Sprintf("%s %s after Run returned", relay, tool))
	case tool == toolsList && (relay != "A" || m.writing > 0 || m.reading > 0):
		m.violations = append(m.violations, fmt.Sprintf("tools/list of %s while another call is out", relay))
	case m.listing > 0:
		m.violations = append(m.violations, fmt.Sprintf("%s %s while tools/list is out", relay, tool))
	case write && relay != "A":
		m.violations = append(m.violations, fmt.Sprintf("write %s through relay %s", tool, relay))
	case write && m.writing > 0:
		m.violations = append(m.violations, fmt.Sprintf("write %s while another write is out", tool))
	case write && m.reading > 0:
		m.violations = append(m.violations, fmt.Sprintf("write %s while a read of B or C is out", tool))
	case !write && relay != "A" && m.writing > 0:
		m.violations = append(m.violations, fmt.Sprintf("read %s of %s while a write is out", tool, relay))
	}
	switch {
	case tool == toolsList:
		m.listing++
	case write:
		m.writing++
	case relay != "A":
		m.reading++
		if m.reading > 1 {
			m.overlapBC = true
		}
	}
}

func (m *monitor) leave(relay, tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case tool == toolsList:
		m.listing--
	case slices.Contains(writeTools, tool):
		m.writing--
	case relay != "A":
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
	// meet, when set, holds the first call of this relay until the first
	// call of the other relay of the pair has come: the reads of B and C
	// are out together, whatever the time they take.
	meet *meeting
	// onList, when set, is called when tools/list is answered; list, when set,
	// answers it instead.
	onList func()
	list   func(context.Context) error
	// ended, when set, makes every call fail as on a relay that has ended,
	// and is a violation of the monitor.
	ended atomic.Bool
}

// meeting is where the first calls of relays B and C wait for each other.
type meeting struct {
	once  map[string]*sync.Once
	there map[string]chan struct{}
}

func newMeeting() *meeting {
	return &meeting{
		once:  map[string]*sync.Once{"B": {}, "C": {}},
		there: map[string]chan struct{}{"B": make(chan struct{}), "C": make(chan struct{})},
	}
}

// arrive is the first call of relay name: it waits for the other one. It
// returns false when the other one does not come: reads of B and C that go
// out one after the other fail the test instead of holding it.
func (m *meeting) arrive(name string) bool {
	other := map[string]string{"B": "C", "C": "B"}[name]
	if other == "" {
		return true
	}
	met := true
	m.once[name].Do(func() {
		close(m.there[name])
		guard := time.NewTimer(testGuard)
		defer guard.Stop()
		select {
		case <-m.there[other]:
		case <-guard.C:
			met = false
		}
	})
	return met
}

func (r *fakeRelay) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	if ctx.Err() != nil {
		r.m.violation(fmt.Sprintf("%s %s with a context that has ended", r.name, name))
	}
	if r.ended.Load() {
		r.m.violation(fmt.Sprintf("%s %s after relay %s ended", r.name, name, r.name))
		return e2e.Reply{}, errRelayClosed
	}
	r.m.enter(r.name, name)
	defer r.m.leave(r.name, name)
	if r.meet != nil && !r.meet.arrive(r.name) {
		r.m.violation(fmt.Sprintf("the first call of relay %s waited alone for the one of the other relay", r.name))
	}
	return r.f.CallTool(ctx, name, args)
}

func (r *fakeRelay) ListTools(ctx context.Context) ([]byte, error) {
	r.m.enter(r.name, toolsList)
	defer r.m.leave(r.name, toolsList)
	if r.list != nil {
		return r.tools, r.list(ctx)
	}
	if r.onList != nil {
		r.onList()
	}
	return r.tools, nil
}

// driveRun is a Driver on the fake, with its record root and terminal.
type driveRun struct {
	t     *testing.T
	fake  *fakeGitHub
	m     *monitor
	d     *Driver
	root  string
	clock *fakeClock
	term  *syncBuffer
}

// syncBuffer is a terminal of the tests; signal, when set, is closed at the
// first line that holds want.
type syncBuffer struct {
	mu     sync.Mutex
	b      bytes.Buffer
	want   string
	signal chan struct{}
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signal != nil && bytes.Contains(p, []byte(s.want)) {
		close(s.signal)
		s.signal = nil
	}
	return s.b.Write(p)
}

func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// expireKey is the key of the context value that ends the deadline of a
// request of the tests.
type expireKey struct{}

// testWaiter returns a waiter whose deadlines end only when the relay that
// got the request calls expire: no request of the tests depends on the time
// it takes. A request that takes longer than notice is shown.
func testWaiter(notice time.Duration) *waiter {
	w := newWaiter(time.Hour, notice)
	w.withDeadline = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancelCause(ctx)
		ctx = context.WithValue(ctx, expireKey{}, func() { cancel(errDeadline) })
		return ctx, func() { cancel(context.Canceled) }
	}
	return w
}

// expire ends the deadline of the request of ctx (a context of testWaiter).
func expire(ctx context.Context) { ctx.Value(expireKey{}).(func())() }

// runOpts are the options of a run of the tests. The zero value is a run
// whose calls all get their answer, without notices.
type runOpts struct {
	// notice is the notice time of the waiter (0: an hour).
	notice time.Duration
	// term is the terminal (nil: a new one).
	term *syncBuffer
	// hang, when set, gives no answer to the calls of relay that match: their
	// deadline ends (after seen is closed, when it is set).
	hang func(relay, tool string, args map[string]any) bool
	seen <-chan struct{}
	// meet makes the first calls of B and C wait for each other.
	meet bool
	// onRecordClock, when set, is called at every reading of the clock of the
	// record: the write of a stage reads it for its line.
	onRecordClock func()
}

func newDriveRun(t *testing.T, plan Plan, recs ...[]string) *driveRun {
	t.Helper()
	root := filepath.Join(t.TempDir(), "e2e-records")
	for i, lines := range recs {
		writeRecord(t, root, fmt.Sprintf("20261201T0000%02dZ", i), lines...)
	}
	return newDriveRunOn(t, plan, root, newFake(), newClock(), runOpts{})
}

// newDriveRunOn is newDriveRun on the records root, the fake and the clock of
// earlier runs, with the options o.
func newDriveRunOn(t *testing.T, plan Plan, root string, fake *fakeGitHub, clock *fakeClock, o runOpts) *driveRun {
	t.Helper()
	clock.advance(time.Minute)
	recordClock := clock.now
	if o.onRecordClock != nil {
		recordClock = func() time.Time { o.onRecordClock(); return clock.now() }
	}
	j, err := e2e.CreateJournal(root, recordClock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	if o.notice == 0 {
		o.notice = time.Hour
	}
	if o.term == nil {
		o.term = &syncBuffer{}
	}
	m := &monitor{}
	tools := toolListJSON(tableTools())
	var meet *meeting
	if o.meet {
		meet = newMeeting()
	}
	relay := func(n string) Relay {
		r := &fakeRelay{name: n, f: fake, m: m, tools: tools, meet: meet}
		if o.hang == nil {
			return r
		}
		return &hangingRelay{fakeRelay: r, match: o.hang, seen: o.seen}
	}
	rnd := io.MultiReader(probeRand(), bytes.NewReader([]byte{1, 2, 3, 4}))
	d, err := newDriver(j, relay("A"), relay("B"), relay("C"), plan, o.term, clock.now, rnd, testWaiter(o.notice))
	if err != nil {
		t.Fatal(err)
	}
	// No test waits for a pause: it only moves the clock.
	d.pause = func(ctx context.Context, t time.Duration) bool { clock.advance(t); return ctx.Err() == nil }
	return &driveRun{t: t, fake: fake, m: m, d: d, root: root, clock: clock, term: o.term}
}

// hangingRelay is a relay that gives no answer to the calls that match: the
// deadline of the call ends (once seen is closed, when it is set), and the
// call returns the error of its context.
type hangingRelay struct {
	*fakeRelay
	match func(relay, tool string, args map[string]any) bool
	seen  <-chan struct{}
}

func (h *hangingRelay) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	if !h.match(h.name, name, args) {
		return h.fakeRelay.CallTool(ctx, name, args)
	}
	h.f.mu.Lock()
	h.f.calls = append(h.f.calls, fakeCall{tool: name, args: cloneArgs(args)})
	h.f.mu.Unlock()
	if h.seen != nil {
		<-h.seen
	}
	expire(ctx)
	<-ctx.Done()
	return e2e.Reply{}, ctx.Err()
}

// run runs the calls and finishes the record, and checks the monitor.
func (r *driveRun) run(ctx context.Context) (Result, e2e.Verdict) {
	r.t.Helper()
	res := r.d.Run(ctx, context.Background())
	r.m.close()
	end := e2e.EndNormal
	if res.Interrupted {
		end = e2e.EndInterrupted
	}
	v, err := r.d.Finish(res, e2e.Versions{}, e2e.Counts{Approvals: 1, Hubs: 1, HubLogBytes: 10}, e2e.CleanupDone, end)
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

// marker returns the marker that the run saved.
func (r *driveRun) marker() e2e.Marker {
	r.t.Helper()
	for _, l := range strings.Split(r.record(), "\n") {
		if s, ok := strings.CutPrefix(l, "marker\t"); ok {
			m, err := e2e.ParseMarker(s)
			if err != nil {
				r.t.Fatal(err)
			}
			return m
		}
	}
	r.t.Fatal("the run saved no marker")
	return e2e.Marker{}
}

// rows returns the rows of the step.
func (r *driveRun) rows(st e2e.StepID) []e2e.RowResult {
	var out []e2e.RowResult
	for _, row := range r.d.Rows() {
		if row.Step == st {
			out = append(out, row)
		}
	}
	return out
}

// groupSteps returns the steps of the table of the group g.
func groupSteps(g e2e.Group) []e2e.StepID {
	var out []e2e.StepID
	for st := e2e.StepID(0); st.Tool() != "?"; st++ {
		if st.Group() == g {
			out = append(out, st)
		}
	}
	return out
}

// openItems returns the number of the items of the fake that are open.
func openItems(f *fakeGitHub) int {
	n := 0
	for _, it := range f.all() {
		if !it.closed {
			n++
		}
	}
	return n
}

func TestDriveFullRun(t *testing.T) {
	r := newDriveRunOn(t, Plan{}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{meet: true})
	res, v := r.run(context.Background())
	if v != e2e.VerdictSuccess || v.ExitCode() != 0 {
		var bad []string
		for _, row := range r.d.Rows() {
			if row.Outcome == e2e.OutcomeUnexpected {
				bad = append(bad, fmt.Sprintf("%s %s", row.Step.Tool(), row.Step.Method()))
			}
		}
		t.Fatalf("verdict = %s, want success; unexpected rows: %v\n%s", v, bad, r.term)
	}
	if !res.ShapesPassed || len(res.Unrecovered) != 0 || res.TimedOut {
		t.Errorf("Result = %+v", res)
	}
	if !r.m.overlapBC {
		t.Error("the reads of B and C never went out together")
	}
	if n := openItems(r.fake); n != 0 || len(r.fake.all()) != 2 {
		t.Errorf("items %d, open after the run %d", len(r.fake.all()), n)
	}
	for _, st := range []e2e.StepID{e2e.StepIssueAddComment, e2e.StepIssueSearch, e2e.StepPullUpdateTitleBody, e2e.StepReviewGetComments, e2e.StepReviewPendingDelete, e2e.StepActionsGetJob, e2e.StepIssueClose, e2e.StepPullClose} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeOK {
			t.Errorf("rows of %s %s = %+v, want ok", st.Tool(), st.Method(), rows)
		}
	}
	// The run of the fake has no artifact: the download is called with an id
	// that is no artifact, and its 404 is the expected rejection. Every step
	// ran, and has a row.
	if rows := r.rows(e2e.StepActionsDownloadArtifact); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeExpectedRejection || rows[0].Status != 404 {
		t.Errorf("rows of the download = %+v, want the expected 404", rows)
	}
	for _, c := range r.fake.Calls() {
		if c.method() == "download_workflow_run_artifact" && c.args[argResourceID] != "1" {
			t.Errorf("download with resource_id %v, want 1", c.args[argResourceID])
		}
	}
	for _, row := range r.d.Rows() {
		if row.Outcome == e2e.OutcomeNotRun {
			t.Errorf("row %s %s %s: not run (%s)", row.Step.Row(), row.Step.Tool(), row.Step.Method(), row.Reason)
		}
	}
	n := 0
	for _, g := range allGroups {
		for _, st := range groupSteps(g) {
			n++
			if len(r.rows(st)) == 0 {
				t.Errorf("no row for %s %s %s", st.Row(), st.Tool(), st.Method())
			}
		}
	}
	if n < 40 {
		t.Errorf("the groups have %d steps, want the steps of the table", n)
	}
}

// TestDriveSweepsEarlierRuns: what an ended earlier run left open is closed
// by the sweep with --sweep-only, with --only read, and in a full run, before
// anything is created.
func TestDriveSweepsEarlierRuns(t *testing.T) {
	for name, plan := range map[string]Plan{"sweep only": {SweepOnly: true}, "only read": {Only: []e2e.Group{e2e.GroupRead}}, "full": {}} {
		t.Run(name, func(t *testing.T) {
			m := testMarker(t, 1)
			r := newDriveRun(t, plan, endedRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5}, e2e.Item{Kind: e2e.KindPull, Number: 6}))
			leftIssue(r.fake, 5, m)
			leftPull(r.fake, 6, m)
			res, v := r.run(context.Background())
			for _, it := range []*fakeItem{r.fake.item(e2e.KindIssue, 5), r.fake.item(e2e.KindPull, 6)} {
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
	r := newDriveRun(t, Plan{}, openRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5}))
	leftIssue(r.fake, 5, m)
	_, v := r.run(context.Background())
	if v != e2e.VerdictStopped {
		t.Errorf("verdict = %s, want stopped", v)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after the sweep stopped: %v", w)
	}
	checkGuidance(t, r.term.String())

	named := newDriveRun(t, Plan{SweepOnly: true, Named: []e2e.Marker{m}}, openRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5}))
	leftIssue(named.fake, 5, m)
	if _, v := named.run(context.Background()); v.ExitCode() != 0 || !named.fake.item(e2e.KindIssue, 5).closed {
		t.Errorf("--sweep-run: verdict %s, closed %t", v, named.fake.item(e2e.KindIssue, 5).closed)
	}
}

// noHitSuffix ends the query of the searches of row 2, which must find
// nothing (rows.go of package e2e).
const noHitSuffix = "no-such-item"

// unusableSearch answers the searches by a marker (the creation and the
// sweep) with a text that is not a search. The searches of the read-only
// stage (row 2) keep their answers: the stage passes, and the run reaches
// the settling and the sweep.
var unusableSearch = func(c fakeCall) (e2e.Reply, error, bool) {
	if q, _ := c.args[argQuery].(string); (c.tool == "search_issues" || c.tool == "search_pull_requests") && !strings.Contains(q, noHitSuffix) {
		return e2e.Reply{HasResult: true, Text: "not a search answer"}, nil, true
	}
	return e2e.Reply{}, nil, false
}

// unresolvedFirstRun runs a first run (--only issue) whose creation of the
// issue is not resolved: its answer is lost, and the searches after it cannot
// be read. When made is true, the issue was made all the same. It returns the
// first run, its marker and the number of the issue (0 when none was made).
func unresolvedFirstRun(t *testing.T, made bool) (*driveRun, e2e.Marker, int) {
	t.Helper()
	r := newDriveRun(t, Plan{Only: []e2e.Group{e2e.GroupIssue}})
	created := false
	var mu sync.Mutex
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		mu.Lock()
		defer mu.Unlock()
		if c.tool == "issue_write" && c.method() == "create" {
			created = true
			if made {
				r.fake.mu.Lock()
				r.fake.answer(c)
				r.fake.mu.Unlock()
			}
			return e2e.Reply{}, errors.New("eof"), true
		}
		if created {
			return unusableSearch(c)
		}
		return e2e.Reply{}, nil, false
	}
	_, _ = r.run(context.Background())
	r.fake.override = nil
	n := 0
	m := r.marker()
	for _, it := range r.fake.sorted(e2e.KindIssue) {
		if strings.HasPrefix(it.title, m.String()) {
			n = it.number
		}
	}
	return r, m, n
}

// TestDriveSettle: an unresolved creation of an earlier run stops the sweep
// until the user settles it: with its number (--settle) the sweep closes it,
// and with "none was made" (--settle-none) the sweep goes on.
func TestDriveSettle(t *testing.T) {
	t.Run("number", func(t *testing.T) {
		first, m, n := unresolvedFirstRun(t, true)
		if n == 0 {
			t.Fatal("the fake did not make the issue")
		}
		first.fake.override = unusableSearch
		r := newDriveRunOn(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: m, Kind: e2e.KindIssue, Number: n}}, first.root, first.fake, first.clock, runOpts{})
		_, v := r.run(context.Background())
		if v.ExitCode() != 0 || !r.fake.item(e2e.KindIssue, n).closed {
			t.Errorf("verdict %s, closed %t\n%s", v, r.fake.item(e2e.KindIssue, n).closed, r.term)
		}
	})
	t.Run("none", func(t *testing.T) {
		first, m, n := unresolvedFirstRun(t, false)
		if n != 0 {
			t.Fatal("the fake made the issue")
		}
		first.fake.override = unusableSearch
		r := newDriveRunOn(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: m, Kind: e2e.KindIssue}}, first.root, first.fake, first.clock, runOpts{})
		if _, v := r.run(context.Background()); v.ExitCode() != 0 {
			t.Errorf("verdict %s\n%s", v, r.term)
		}
	})
	t.Run("refused", func(t *testing.T) {
		r := newDriveRun(t, Plan{SweepOnly: true, Settle: &SettleSpec{Marker: testMarker(t, 9), Kind: e2e.KindPull}})
		if _, v := r.run(context.Background()); v != e2e.VerdictStopped {
			t.Errorf("verdict %s, want stopped for a settling that is refused", v)
		}
		if r.fake.count("list_issues", "") != 0 {
			t.Error("the sweep ran after a refused settling")
		}
	})
	t.Run("without settling", func(t *testing.T) {
		// The search finds nothing: the sweep cannot tell whether the
		// creation made an item, and stops.
		first, _, _ := unresolvedFirstRun(t, false)
		before := first.fake.count("issue_write", "create")
		r := newDriveRunOn(t, Plan{}, first.root, first.fake, first.clock, runOpts{})
		res, v := r.run(context.Background())
		if !res.ShapesPassed || v != e2e.VerdictStopped {
			t.Errorf("shapes passed %t, verdict %s; want the sweep to stop the run", res.ShapesPassed, v)
		}
		if r.fake.count("list_issues", "") == 0 {
			t.Error("the sweep did not run")
		}
		if n := r.fake.count("create_pull_request", "") + r.fake.count("issue_write", "create"); n != before {
			t.Errorf("%d creations, want only the %d of the first run", n, before)
		}
	})
}

func TestDriveShapeMismatchWritesNothing(t *testing.T) {
	const answer = "an answer of a form the package does not read"
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "actions_list" && c.method() == "list_workflows" {
			return e2e.Reply{HasResult: true, Text: answer}, nil, true
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if r.fake.count("list_issues", "") != 0 {
		t.Error("the sweep ran after a shape mismatch")
	}
	if res.ShapesPassed || v != e2e.VerdictStopped || v.ExitCode() == 0 {
		t.Fatalf("Result = %+v, verdict %s; want the shapes not passed and the run stopped", res, v)
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after a shape mismatch: %v", w)
	}
	out := r.term.String()
	if !strings.Contains(out, "[terminal only, not recorded]") || !strings.Contains(out, answer) {
		t.Errorf("the terminal does not show the answer of the stage:\n%s", out)
	}
	if strings.Contains(r.record(), answer) {
		t.Error("the record holds the text of an answer")
	}
	if rows := r.rows(e2e.StepActionsListWorkflows); len(rows) != 1 || rows[0].Failure.String() != "not-json" {
		t.Errorf("rows of list_workflows = %+v, want one that is not JSON", rows)
	}
	for _, st := range []e2e.StepID{e2e.StepIssueCreate, e2e.StepPullCreate, e2e.StepReviewCreate} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeNotRun {
			t.Errorf("rows of %s = %+v, want not run", st.Tool(), rows)
		}
	}
}

// TestDriveListShapeWritesNothing: an answer of list_pull_requests (row 2)
// that is not a list of the form that the sweep reads stops the run in the
// read-only stage, before the sweep and any write.
func TestDriveListShapeWritesNothing(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "list_pull_requests" {
			return e2e.Reply{HasResult: true, Text: "not a list"}, nil, true
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if res.ShapesPassed || v != e2e.VerdictStopped {
		t.Fatalf("Result = %+v, verdict = %s; want the read-only stage to stop the run", res, v)
	}
	if r.fake.count("list_issues", "") != 0 {
		t.Error("the sweep ran after an unreadable list")
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after an unreadable list: %v", w)
	}
}

// TestDriveArtifactNotAGate: an answer of the artifact download that is not
// the expected 404 is an unexpected row, but the run goes on to its writes.
func TestDriveArtifactNotAGate(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "actions_get" && c.method() == "download_workflow_run_artifact" {
			return ghError("get artifact", "/actions/artifacts/1", 500, "Server Error"), nil, true
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if !res.ShapesPassed {
		t.Fatalf("Result = %+v: the download kept the run from its writes", res)
	}
	if rows := r.rows(e2e.StepActionsDownloadArtifact); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeUnexpected {
		t.Errorf("rows of the download = %+v, want unexpected", rows)
	}
	if r.fake.count("issue_write", "create") != 1 || r.fake.count("create_pull_request", "") != 1 {
		t.Error("the writes did not run")
	}
	if v == e2e.VerdictSuccess {
		t.Error("verdict = success with an unexpected row")
	}
	if openItems(r.fake) != 0 {
		t.Error("an item is still open")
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
	if rows := r.rows(e2e.StepIssueCreate); len(rows) != 1 || rows[0].Reason != e2e.ReasonNotSelected {
		t.Errorf("rows of the issue creation = %+v, want not selected", rows)
	}
	for _, st := range []e2e.StepID{e2e.StepIssueClose, e2e.StepPullClose} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != e2e.ReasonNotSelected {
			t.Errorf("rows of %s %s = %+v, want one not selected", st.Tool(), st.Method(), rows)
		}
	}
}

// TestDriveSweepOnly: --sweep-only runs rows 1 and 1a and the read-only
// stage (rows 2 to 5, whose searches need the marker) before the sweep, and
// no group that writes (F-1).
func TestDriveSweepOnly(t *testing.T) {
	r := newDriveRun(t, Plan{SweepOnly: true})
	res, v := r.run(context.Background())
	if r.fake.count("list_issues", "") == 0 {
		t.Error("the sweep did not run")
	}
	if !res.ShapesPassed || v.ExitCode() != 0 {
		t.Errorf("Result = %+v, verdict %s\n%s", res, v, r.term)
	}
	for _, st := range []e2e.StepID{e2e.StepReadListPulls, e2e.StepReadSearchIssues, e2e.StepActionsListWorkflows} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeOK {
			t.Errorf("rows of %s %s = %+v, want ok", st.Tool(), st.Method(), rows)
		}
	}
	for _, st := range []e2e.StepID{e2e.StepIssueCreate, e2e.StepPullCreate, e2e.StepReviewCreate} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != e2e.ReasonNotSelected {
			t.Errorf("rows of %s %s = %+v, want not selected", st.Tool(), st.Method(), rows)
		}
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes with --sweep-only and nothing to sweep: %v", w)
	}
	if !strings.Contains(r.record(), "\nmarker\t") {
		t.Error("--sweep-only did not save the marker of its searches")
	}
}

// TestDriveWriteModesPassTheShapes: every mode that writes (a full run,
// --only, --sweep-only, --sweep-run, --settle, --settle-none) runs the
// read-only stage first, and when a form does not match, nothing is
// written: no settling, no sweep, no close of what an earlier run left
// (F-1).
func TestDriveWriteModesPassTheShapes(t *testing.T) {
	ended, open, settle := testMarker(t, 1), testMarker(t, 2), testMarker(t, 3)
	plans := map[string]Plan{
		"full":        {},
		"only issue":  {Only: []e2e.Group{e2e.GroupIssue}},
		"sweep only":  {SweepOnly: true},
		"sweep run":   {SweepOnly: true, Named: []e2e.Marker{open}},
		"settle":      {SweepOnly: true, Settle: &SettleSpec{Marker: settle, Kind: e2e.KindIssue, Number: 7}},
		"settle none": {SweepOnly: true, Settle: &SettleSpec{Marker: settle, Kind: e2e.KindPull}},
	}
	for name, plan := range plans {
		t.Run(name, func(t *testing.T) {
			r := newDriveRun(t, plan,
				endedRun(ended, e2e.Item{Kind: e2e.KindIssue, Number: 5}),
				openRun(open, e2e.Item{Kind: e2e.KindIssue, Number: 6}),
				[]string{"marker\t" + settle.String(), "creating\tissue", "creating\tpr", endLine})
			leftIssue(r.fake, 5, ended)
			leftIssue(r.fake, 6, open)
			leftIssue(r.fake, 7, settle)
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if c.tool == "search_pull_requests" {
					return e2e.Reply{HasResult: true, Text: "not a search answer"}, nil, true
				}
				return e2e.Reply{}, nil, false
			}
			res, v := r.run(context.Background())
			if res.ShapesPassed || v.ExitCode() == 0 {
				t.Errorf("Result = %+v, verdict %s; want the read-only stage to stop the run", res, v)
			}
			if r.fake.count("list_issues", "") != 0 || r.fake.count("issue_read", "get") != 0 {
				t.Error("the sweep or the settling read an item after a form that did not match")
			}
			if w := r.fake.writes(); len(w) != 0 {
				t.Fatalf("writes after a form that did not match: %v", w)
			}
			if rec := r.record(); strings.Contains(rec, "\nsettled\t") {
				t.Errorf("the settling was written after a form that did not match:\n%s", rec)
			}
			for _, n := range []int{5, 6, 7} {
				if r.fake.item(e2e.KindIssue, n).closed {
					t.Errorf("#%d was closed", n)
				}
			}
		})
	}
}

func TestDriveGateFails(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.d.a.(*fakeRelay).tools = toolListJSON(tableTools()[1:])
	res, v := r.run(context.Background())
	if res.ToolList.Passed || v != e2e.VerdictStopped {
		t.Fatalf("Result = %+v, verdict %s", res, v)
	}
	for _, c := range r.fake.Calls() {
		t.Errorf("call %s %s after a failed tools/list", c.tool, c.method())
	}
}

// TestDriveOnlyIssue: --only issue runs the read-only stage (rows 2 to 5)
// before its writes, and no other group.
func TestDriveOnlyIssue(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []e2e.Group{e2e.GroupIssue}})
	res, v := r.run(context.Background())
	if v.ExitCode() != 0 || !res.ShapesPassed {
		t.Fatalf("verdict = %s, Result = %+v\n%s", v, res, r.term)
	}
	if r.fake.count("create_pull_request", "") != 0 {
		t.Error("a group that was not selected ran")
	}
	if r.fake.count("issue_write", "create") != 1 {
		t.Error("the issue group did not run")
	}
	// The read-only stage ran, before the creation: by the rows of the
	// steps of the groups read and actions (the sweep's lists have rows of
	// their own steps), every one of them ok.
	firstCreate, lastRead, reads := -1, -1, 0
	for i, row := range r.d.Rows() {
		if row.Step == e2e.StepIssueCreate && firstCreate < 0 {
			firstCreate = i
		}
		if g := row.Step.Group(); g == e2e.GroupRead || g == e2e.GroupActions {
			lastRead = i
			reads++
			if row.Outcome != e2e.OutcomeOK && row.Outcome != e2e.OutcomeExpectedRejection {
				t.Errorf("row %s %s %s = %s", row.Step.Row(), row.Step.Tool(), row.Step.Method(), row.Outcome)
			}
		}
	}
	want := len(groupSteps(e2e.GroupRead)) + len(groupSteps(e2e.GroupActions))
	if lastRead < 0 || firstCreate < lastRead || reads != want {
		t.Errorf("last row of the read-only stage at %d, first creation at %d, %d rows of the stage (want %d)", lastRead, firstCreate, reads, want)
	}
	if rows := r.rows(e2e.StepPullCreate); len(rows) != 1 || rows[0].Reason != e2e.ReasonNotSelected {
		t.Errorf("rows of the pull request = %+v, want not selected", rows)
	}
}

// TestDriveOnlyIssueShapeMismatch: with --only issue, a read of the read-only
// stage whose form is not read stops the run before the creation.
func TestDriveOnlyIssueShapeMismatch(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []e2e.Group{e2e.GroupIssue}})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "actions_list" && c.method() == "list_workflow_runs" {
			return e2e.Reply{HasResult: true, Text: "[]"}, nil, true
		}
		return e2e.Reply{}, nil, false
	}
	res, _ := r.run(context.Background())
	if res.ShapesPassed || len(r.fake.writes()) != 0 {
		t.Fatalf("Result = %+v, writes %v", res, r.fake.writes())
	}
}

func TestDrivePullFailsSkipsReview(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "create_pull_request" {
			return ghError("create pull request", "/pulls", 422, "Validation Failed"), nil, true
		}
		return e2e.Reply{}, nil, false
	}
	_, v := r.run(context.Background())
	if v == e2e.VerdictSuccess {
		t.Fatal("verdict = success with a failed creation")
	}
	if r.fake.count("pull_request_review_write", "") != 0 {
		t.Error("the review group ran without its pull request")
	}
	if rows := r.rows(e2e.StepReviewCreate); len(rows) != 1 || rows[0].Reason != e2e.ReasonDependency {
		t.Errorf("rows of the review = %+v, want not run (dependency)", rows)
	}
}

func TestDriveInterruptedRecovers(t *testing.T) {
	r := newDriveRun(t, Plan{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The interrupt comes while the creation of the issue is out: it gets
	// its answer, and the issue is recovered.
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "create" {
			cancel()
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(ctx)
	if !res.Interrupted || v == e2e.VerdictSuccess {
		t.Fatalf("Result = %+v, verdict %s", res, v)
	}
	if r.fake.count("create_pull_request", "") != 0 {
		t.Error("the run went on after the interrupt")
	}
	if n := openItems(r.fake); n != 0 || len(res.Unrecovered) != 0 || len(r.fake.all()) != 1 {
		t.Errorf("items %d, open after the recovery %d, unrecovered %v", len(r.fake.all()), n, res.Unrecovered)
	}
	if !strings.Contains(r.record(), "interrupted") {
		t.Error("the record does not say the run was interrupted")
	}
}

// TestDriveTimeoutInReadStage: a read of the read-only stage that gets no
// answer by its deadline is a call without an answer: the stage does not
// pass, nothing is written, and the terminal says what got no answer.
func TestDriveTimeoutInReadStage(t *testing.T) {
	r := newDriveRunOn(t, Plan{}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{
		hang: func(relay, tool string, _ map[string]any) bool { return relay == "B" && tool == "list_pull_requests" },
	})
	res, v := r.run(context.Background())
	if !res.TimedOut || res.ShapesPassed || v == e2e.VerdictSuccess {
		t.Fatalf("Result = %+v, verdict %s\n%s", res, v, r.term)
	}
	if rows := r.rows(e2e.StepReadListPulls); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeUnexpected {
		t.Errorf("rows of list_pull_requests = %+v, want unexpected", rows)
	}
	if r.fake.count("list_issues", "") != 0 {
		t.Error("the sweep ran after a call without an answer")
	}
	if w := r.fake.writes(); len(w) != 0 {
		t.Fatalf("writes after a call without an answer: %v", w)
	}
	if !strings.Contains(r.term.String(), "e2e: no answer to list_pull_requests within 1h0m0s: taken as no answer\n") {
		t.Errorf("terminal:\n%s", r.term)
	}
}

// TestDriveTimeoutStopsTheRun: a creation that gets no answer by its
// deadline is not resolved (no created line), and stops the run: no other
// group runs, and only the recovery goes on.
func TestDriveTimeoutStopsTheRun(t *testing.T) {
	r := newDriveRunOn(t, Plan{}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{
		hang: func(relay, tool string, args map[string]any) bool {
			return relay == "A" && tool == "issue_write" && args["method"] == "create"
		},
	})
	res, v := r.run(context.Background())
	if !res.TimedOut || !res.ShapesPassed || v == e2e.VerdictSuccess {
		t.Fatalf("Result = %+v, verdict %s\n%s", res, v, r.term)
	}
	if r.fake.count("issue_write", "create") != 1 || r.fake.count("create_pull_request", "") != 0 {
		t.Error("the run went on after a call without an answer")
	}
	if rows := r.rows(e2e.StepPullCreate); len(rows) != 1 || rows[0].Reason != e2e.ReasonStopped {
		t.Errorf("rows of the pull request = %+v, want not run (stopped)", rows)
	}
	rec := r.record()
	if !strings.Contains(rec, "\ncreating\tissue\n") || strings.Contains(rec, "\ncreated\t") {
		t.Errorf("the creation is not left unresolved in the record:\n%s", rec)
	}
	if !strings.Contains(r.term.String(), "e2e: no answer to issue_write create within 1h0m0s: taken as no answer\n") {
		t.Errorf("terminal:\n%s", r.term)
	}
}

// TestDriveTimeoutOfAWriteStopsTheRun: a call other than a creation that
// gets no answer by its deadline is unexpected, and stops the run: the rest
// of its group and the other groups do not run, and the recovery closes what
// the run created.
func TestDriveTimeoutOfAWriteStopsTheRun(t *testing.T) {
	r := newDriveRunOn(t, Plan{}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{
		hang: func(relay, tool string, _ map[string]any) bool { return relay == "A" && tool == "add_issue_comment" },
	})
	res, v := r.run(context.Background())
	if !res.TimedOut || !res.ShapesPassed || v == e2e.VerdictSuccess {
		t.Fatalf("Result = %+v, verdict %s\n%s", res, v, r.term)
	}
	if rows := r.rows(e2e.StepIssueAddComment); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeUnexpected {
		t.Errorf("rows of the comment = %+v, want unexpected", rows)
	}
	for _, st := range []e2e.StepID{e2e.StepIssueUpdateBody, e2e.StepPullCreate} {
		if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != e2e.ReasonStopped {
			t.Errorf("rows of %s %s = %+v, want not run (stopped)", st.Tool(), st.Method(), rows)
		}
	}
	if r.fake.count("issue_write", "update") == 0 || r.fake.count("create_pull_request", "") != 0 {
		t.Error("the run went on after a call without an answer, or the recovery did not close the issue")
	}
	if n := openItems(r.fake); n != 0 || len(res.Unrecovered) != 0 {
		t.Errorf("open after the recovery %d, unrecovered %v", n, res.Unrecovered)
	}
	out := r.term.String()
	if !strings.Contains(out, "e2e: no answer to add_issue_comment within 1h0m0s: taken as no answer\n") ||
		!strings.Contains(out, "e2e: a request got no answer within 1h0m0s: the run stops (the recovery goes on)\n") {
		t.Errorf("terminal:\n%s", out)
	}
}

// TestDriveWaitNotice: a call that takes longer than the notice time shows
// what it waits for. The call ends only once the line is shown.
func TestDriveWaitNotice(t *testing.T) {
	seen := make(chan struct{})
	term := &syncBuffer{want: "e2e: waiting for the answer to search_pull_requests (it is given up after 1h0m0s)\n", signal: seen}
	r := newDriveRunOn(t, Plan{ShapesOnly: true}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{
		notice: time.Nanosecond,
		term:   term,
		hang:   func(relay, tool string, _ map[string]any) bool { return relay == "C" && tool == "search_pull_requests" },
		seen:   seen,
	})
	res, _ := r.run(context.Background())
	if !res.TimedOut || res.ShapesPassed {
		t.Fatalf("Result = %+v", res)
	}
}

// TestWaiterDeadline: the waiter of a run (newWaiter) gives up a call that
// never answers when its deadline passes, whatever that deadline is (a short
// one here), and the call does not end with the cancel of the context of the
// run (the first Ctrl-C).
func TestWaiterDeadline(t *testing.T) {
	w := newWaiter(time.Millisecond, time.Hour)
	w.term = io.Discard
	// The call answers only when its context ends. The 10 s are only the
	// guard of a waiter without a deadline, which the test then fails.
	never := func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("the deadline did not end the call")
		}
	}
	if err := w.do(context.Background(), "issue_read get", never); !errors.Is(err, errTimeout) || !w.timedOut.Load() {
		t.Errorf("do = %v, timed out %t; want errTimeout", err, w.timedOut.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w = newWaiter(time.Hour, time.Hour)
	w.term = io.Discard
	if err := w.do(ctx, "issue_read get", func(c context.Context) error { return c.Err() }); err != nil || w.timedOut.Load() {
		t.Errorf("do with the context of the run cancelled = %v, timed out %t", err, w.timedOut.Load())
	}
}

// TestWaiterKeepsOtherErrors: an error of a call whose deadline has not
// ended is its own error, and marks the run as one with a request without an
// answer, not as timed out; an answer that is an error marks nothing.
func TestWaiterKeepsOtherErrors(t *testing.T) {
	w := testWaiter(time.Hour)
	w.term = io.Discard
	if err := w.do(context.Background(), "tools/list", func(context.Context) error { return errRPC }); !errors.Is(err, errRPC) || w.noAnswer() {
		t.Errorf("do with an answer that is an error = %v, no answer %t", err, w.noAnswer())
	}
	other := errors.New("eof")
	if err := w.do(context.Background(), "issue_read get", func(context.Context) error { return other }); !errors.Is(err, other) || w.timedOut.Load() || !w.unanswered.Load() {
		t.Errorf("do = %v, timed out %t, unanswered %t", err, w.timedOut.Load(), w.unanswered.Load())
	}
	if err := w.do(context.Background(), "issue_read get", func(ctx context.Context) error { expire(ctx); return ctx.Err() }); !errors.Is(err, errTimeout) || !w.timedOut.Load() {
		t.Errorf("do = %v, timed out %t", err, w.timedOut.Load())
	}
}

// TestDriveRecoveryCaller: when the harness gives a caller for the
// recovery (a new relay, relay A having ended), every call of the recovery
// goes through it: relay A has ended, and a call through it is a violation
// of the monitor and gets no answer.
func TestDriveRecoveryCaller(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []e2e.Group{e2e.GroupIssue}})
	a := r.d.a.(*fakeRelay)
	rec := &countingCaller{inner: &fakeRelay{name: "A", f: r.fake, m: r.m}}
	used := false
	r.d.Recovery = func() e2e.Caller {
		used = true
		a.ended.Store(true)
		return rec
	}
	res, _ := r.run(context.Background())
	if !used {
		t.Fatal("the recovery did not ask for its caller")
	}
	if n := openItems(r.fake); n != 0 || len(res.Unrecovered) != 0 {
		t.Errorf("%d items are still open, unrecovered %v", n, res.Unrecovered)
	}
	if rec.calls.Load() == 0 {
		t.Error("no call went through the caller of the recovery")
	}
	if rows := r.rows(e2e.StepIssueClose); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeOK {
		t.Errorf("rows of the close = %+v", rows)
	}
}

// countingCaller counts the calls that go through it.
type countingCaller struct {
	inner e2e.Caller
	calls atomic.Int64
}

func (c *countingCaller) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	c.calls.Add(1)
	return c.inner.CallTool(ctx, name, args)
}

// TestDriveFinishWithoutRun: when the relays do not start, the harness ends
// the record without Run: an interrupted end line, no marker, the counts of
// the tool list unknown, and a verdict that is not success.
func TestDriveFinishWithoutRun(t *testing.T) {
	r := newDriveRun(t, Plan{})
	v, err := r.d.Finish(Result{}, e2e.Versions{}, e2e.Counts{Approvals: -1, Hubs: 0, HubLogBytes: -1}, e2e.CleanupDone, e2e.EndInterrupted)
	if err != nil || v == e2e.VerdictSuccess {
		t.Fatalf("Finish = %s, %v", v, err)
	}
	rec := r.record()
	if !strings.Contains(rec, "\nend\tinterrupted\t") || strings.Contains(rec, "\nmarker\t") {
		t.Errorf("record:\n%s", rec)
	}
	if !strings.Contains(rec, "\ncount\tuncalled-methods\tunknown\n") {
		t.Errorf("the counts of the tool list are not unknown:\n%s", rec)
	}
	if len(r.fake.Calls()) != 0 {
		t.Error("a call went out")
	}
}

// TestDriveRecordExtra: the results of the extra stage go to the record
// before Finish, and are refused after it.
func TestDriveRecordExtra(t *testing.T) {
	r := newDriveRun(t, Plan{WaitIdle: true, KillUpstream: true})
	res := r.d.Run(context.Background(), context.Background())
	r.m.close()
	if err := r.d.RecordExtra(e2e.ExtraWaitIdle, e2e.ExtraFailed, e2e.ExtraNoAnswer); err != nil {
		t.Fatal(err)
	}
	if err := r.d.RecordExtra(e2e.ExtraKillUpstream, e2e.ExtraNotRun, e2e.ExtraFailure{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.d.Finish(res, e2e.Versions{}, e2e.Counts{}, e2e.CleanupDone, e2e.EndNormal); err != nil {
		t.Fatal(err)
	}
	rec := r.record()
	if !strings.Contains(rec, "\nextra\twait-idle\tfailed\tno-answer\n") || !strings.Contains(rec, "\nextra\tkill-upstream\tnot-run\n") {
		t.Errorf("record:\n%s", rec)
	}
	if err := r.d.RecordExtra(e2e.ExtraPauseForPort, e2e.ExtraPassed, e2e.ExtraFailure{}); err == nil {
		t.Error("RecordExtra after Finish was taken")
	}
}

// TestDriveCancelStartsNoNewEntry: after the first Ctrl-C (the end of ctx),
// the run starts no new entry of package e2e (F-4): not the probe after
// tools/list, not the next read of the read-only stage, not the next write of
// a group. The call that was out gets its answer, and the run goes on to its
// recovery.
func TestDriveCancelStartsNoNewEntry(t *testing.T) {
	t.Run("at tools/list", func(t *testing.T) {
		r := newDriveRun(t, Plan{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r.d.a.(*fakeRelay).onList = cancel
		res, v := r.run(ctx)
		if calls := r.fake.Calls(); len(calls) != 0 {
			t.Errorf("calls after the cancel at tools/list: %v", calls)
		}
		if !res.Interrupted || res.Probe == e2e.ProbePassed || v == e2e.VerdictSuccess {
			t.Errorf("Result = %+v, verdict %s", res, v)
		}
	})
	for _, tt := range []struct {
		name  string
		at    func(c fakeCall) bool
		never func(c fakeCall) bool
	}{
		{"in the read-only stage",
			func(c fakeCall) bool { return c.tool == "list_pull_requests" },
			func(c fakeCall) bool {
				return c.tool == "search_issues" || strings.HasPrefix(c.tool, "actions_") || slices.Contains(writeTools, c.tool)
			}},
		{"in the issue group",
			func(c fakeCall) bool { return c.tool == "add_issue_comment" },
			func(c fakeCall) bool {
				_, body := c.args[argBody]
				return (c.tool == "issue_write" && c.method() == "update" && body) || c.tool == "create_pull_request"
			}},
		{"in the reads of the pull request",
			func(c fakeCall) bool { return c.tool == "pull_request_read" && c.method() == "get_diff" },
			func(c fakeCall) bool {
				_, title := c.args[argTitle]
				return (c.tool == "update_pull_request" && title) || (c.tool == "pull_request_review_write" && c.method() == "create")
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newDriveRun(t, Plan{})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if tt.at(c) {
					cancel()
				}
				return e2e.Reply{}, nil, false
			}
			res, v := r.run(ctx)
			calls := r.fake.Calls()
			at := slices.IndexFunc(calls, tt.at)
			if at < 0 {
				t.Fatal("the call of the cancel was not made")
			}
			for _, c := range calls[at+1:] {
				if tt.never(c) {
					t.Errorf("%s %s after the cancel", c.tool, c.method())
				}
			}
			if !res.Interrupted || v == e2e.VerdictSuccess || openItems(r.fake) != 0 || len(res.Unrecovered) != 0 {
				t.Errorf("Result = %+v, verdict %s, open %d", res, v, openItems(r.fake))
			}
		})
	}
}

// TestDriveCancelAtTheSweepStage: a Ctrl-C that comes while the start of the
// sweep is written to the record does not start the sweep: nothing is read
// for it and nothing is closed (M1 of the second review).
func TestDriveCancelAtTheSweepStage(t *testing.T) {
	for name, plan := range map[string]Plan{"sweep only": {SweepOnly: true}, "full": {}} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			root := filepath.Join(t.TempDir(), "e2e-records")
			m := testMarker(t, 1)
			writeRecord(t, root, "20261201T000000Z", endedRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5})...)
			fake := newFake()
			leftIssue(fake, 5, m)
			var r *driveRun
			at := ""
			r = newDriveRunOn(t, plan, root, fake, newClock(), runOpts{onRecordClock: func() {
				// The first line with a time after the notes of the read-only
				// stage is the one of the stage that starts the sweep.
				if r != nil && at == "" && strings.Contains(r.record(), "\nnote\tpaging-not-checked\n") {
					at = r.record()
					cancel()
				}
			}})
			res, v := r.run(ctx)
			rest, ok := strings.CutPrefix(r.record(), at)
			if at == "" || !ok || !strings.HasPrefix(rest, "stage\tsweep\t") {
				t.Fatalf("the cancel did not come at the stage of the sweep; after it, the record has:\n%s", rest)
			}
			if !res.Interrupted || !res.ShapesPassed || v == e2e.VerdictSuccess {
				t.Errorf("Result = %+v, verdict %s", res, v)
			}
			if r.fake.count("list_issues", "") != 0 {
				t.Error("the sweep started after the cancel")
			}
			if w := r.fake.writes(); len(w) != 0 || fake.item(e2e.KindIssue, 5).closed {
				t.Errorf("writes after the cancel: %v", w)
			}
		})
	}
}

// TestDriveSweepUnrecoveredStopsTheRun: when the sweep closes an item of an
// earlier run and the close fails (an answer, not a missing one), the run
// creates nothing: it says so, tries the recovery again, and ends as one that
// stopped, whether the second try worked or not.
func TestDriveSweepUnrecoveredStopsTheRun(t *testing.T) {
	for _, tt := range []struct {
		name string
		// fails is how many closes of the item fail.
		fails int
		open  bool
	}{{"the recovery fails too", 100, true}, {"the recovery works", 1, false}} {
		t.Run(tt.name, func(t *testing.T) {
			m := testMarker(t, 1)
			r := newDriveRun(t, Plan{WaitIdle: true}, endedRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5}))
			leftIssue(r.fake, 5, m)
			closes := 0
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if c.tool == "issue_write" && c.args[argState] == stateClosed && itemNumber(c.args) == 5 {
					if closes++; closes <= tt.fails {
						return ghError("update issue", "/issues/5", 500, "Server Error"), nil, true
					}
				}
				return e2e.Reply{}, nil, false
			}
			res, v := r.run(context.Background())
			term := r.term.String()
			if closes == 0 || !strings.Contains(term, "sweep: the recovery of issue #5 was not confirmed\n") {
				t.Fatalf("the sweep did not fail to close the item (%d closes):\n%s", closes, term)
			}
			if n := r.fake.count("issue_write", "create") + r.fake.count("create_pull_request", ""); n != 0 {
				t.Errorf("%d creations after a sweep that left an item", n)
			}
			if !strings.Contains(term, "e2e: the sweep could not confirm the recovery of an item: the run stops before it creates anything (the recovery goes on)\n") {
				t.Errorf("the stop is not shown:\n%s", term)
			}
			for _, st := range []e2e.StepID{e2e.StepIssueCreate, e2e.StepPullCreate} {
				if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != e2e.ReasonStopped {
					t.Errorf("rows of %s = %+v, want not run (stopped)", st.Tool(), rows)
				}
			}
			if open := !r.fake.item(e2e.KindIssue, 5).closed; open != tt.open || (len(res.Unrecovered) != 0) != tt.open {
				t.Errorf("open after the recovery %t, unrecovered %v; want open %t", open, res.Unrecovered, tt.open)
			}
			if tt.open {
				checkGuidance(t, term)
			}
			if v.ExitCode() == 0 || r.d.ExtrasAllowed(context.Background(), res) {
				t.Errorf("verdict %s, extras allowed %t; want a run that failed or stopped", v, r.d.ExtrasAllowed(context.Background(), res))
			}
		})
	}
}

// TestDriveUnansweredStopsTheRun: a request whose answer is lost before its
// deadline (the relay ended, a line that cannot be read) is treated as one
// that timed out: no new write of the table, the recovery goes on, and the
// exit fails (M4 of the second review).
func TestDriveUnansweredStopsTheRun(t *testing.T) {
	for _, lost := range []error{errRelayClosed, errEnvelope, errFlooded, errRelayWrite} {
		t.Run(lost.Error(), func(t *testing.T) {
			r := newDriveRun(t, Plan{KillUpstream: true})
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if c.tool == "add_issue_comment" {
					return e2e.Reply{}, lost, true
				}
				return e2e.Reply{}, nil, false
			}
			h := &endHooks{checks: cleanChecks}
			e := r.d.NewEnding(h.hooks(), e2e.Versions{})
			res := r.d.Run(context.Background(), context.Background())
			if res.TimedOut || !res.Unanswered || !res.ShapesPassed {
				t.Errorf("Result = %+v, want a request without an answer that is no timeout", res)
			}
			for _, st := range []e2e.StepID{e2e.StepIssueUpdateBody, e2e.StepPullCreate} {
				if rows := r.rows(st); len(rows) != 1 || rows[0].Reason != e2e.ReasonStopped {
					t.Errorf("rows of %s %s = %+v, want not run (stopped)", st.Tool(), st.Method(), rows)
				}
			}
			if n := openItems(r.fake); n != 0 || len(res.Unrecovered) != 0 || len(r.fake.all()) != 1 {
				t.Errorf("open after the recovery %d, unrecovered %v; want the issue recovered", n, res.Unrecovered)
			}
			x := &extraCalls{}
			r.d.RunExtras(context.Background(), res, x.hooks())
			if len(x.calls) != 0 {
				t.Errorf("extras after a request without an answer: %v", x.calls)
			}
			if f := e.End(context.Background(), res, 1, 1).Failed(); !slices.Contains(f, "request-without-answer") {
				t.Errorf("Failed = %v, want request-without-answer", f)
			}
			term := r.term.String()
			for _, want := range []string{
				"e2e: no answer to add_issue_comment: " + lost.Error() + "\n",
				"e2e: a request got no answer: the run stops (the recovery goes on)\n",
				"e2e:   add_issue_comment on #",
			} {
				if !strings.Contains(term, want) {
					t.Errorf("the terminal has no %q:\n%s", want, term)
				}
			}
			if rec := r.record(); strings.Count(rec, "\nnote\twrite-may-apply-late\n") != 1 {
				t.Errorf("record:\n%s", rec)
			}
		})
	}
}

// checkGuidance checks what the terminal of a run says about something left
// on GitHub: it points to the runbook, and tells neither to change an item by
// hand nor which run comes next.
func checkGuidance(t *testing.T, term string) {
	t.Helper()
	if !strings.Contains(term, "\ne2e: change nothing on GitHub by hand yet, and start no other run: follow docs/dev/manual-test/ §8.6 (never merge)\n") {
		t.Errorf("the terminal does not point to the runbook:\n%s", term)
	}
	for _, bad := range []string{"close it", "close them", "close each", "then close", "run.sh", "--sweep-only", "--sweep-run", "--settle"} {
		if strings.Contains(term, bad) {
			t.Errorf("the terminal says %q:\n%s", bad, term)
		}
	}
}

// TestDriveLateCreationGuidance: a creation without an answer that the
// search by the marker does not find may still be made later, and a pull
// request then has no label: the terminal names the repository, the kind and
// the marker of the title to look for (M3 of the second review).
func TestDriveLateCreationGuidance(t *testing.T) {
	for _, tt := range []struct {
		name, tool string
		want       []string
	}{
		{"issue", "issue_write", []string{"look in " + e2e.Owner + "/" + e2e.Repo + " for an issue, also one without the label " + e2e.Label}},
		{"pull request", "create_pull_request", []string{
			"look in " + e2e.Owner + "/" + e2e.Repo + " for a pull request from " + e2e.HeadBranch + " to " + e2e.BaseBranch + ", also one without the label " + e2e.Label,
		}},
	} {
		for _, lost := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, lost before the deadline %t", tt.name, lost), func(t *testing.T) {
				creation := func(tool string, args map[string]any) bool {
					return tool == tt.tool && itemNumber(args) == 0
				}
				o := runOpts{}
				if !lost {
					o.hang = func(relay, tool string, args map[string]any) bool { return relay == "A" && creation(tool, args) }
				}
				r := newDriveRunOn(t, Plan{}, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), o)
				if lost {
					r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
						return e2e.Reply{}, errRelayClosed, creation(c.tool, c.args)
					}
				}
				if _, v := r.run(context.Background()); v == e2e.VerdictSuccess {
					t.Error("verdict = success after a creation without an answer")
				}
				term := r.term.String()
				for _, want := range append(tt.want, "whose title starts with "+r.marker().String()+"\n") {
					if !strings.Contains(term, want) {
						t.Errorf("the terminal has no %q:\n%s", want, term)
					}
				}
				checkGuidance(t, term)
			})
		}
	}
}

// extraCalls are ExtraHooks of the tests: they keep the order of their calls.
// The functions, when set, are called in them.
type extraCalls struct {
	calls           []string
	onPause, onKill func()
	// kill is the result of Kill (0: passed); endsAt is the look of HubEnded
	// that sees the end of the hub (0: the first one, -1: none), and looks
	// their number; hub is the answer of NewHub.
	kill          e2e.ExtraResult
	endsAt, looks int
	hub           e2e.ExtraFailure
}

func (x *extraCalls) hooks() ExtraHooks {
	call := func(name string, f func()) {
		x.calls = append(x.calls, name)
		if f != nil {
			f()
		}
	}
	return ExtraHooks{
		PauseForPort: func(context.Context) e2e.ExtraResult { call("pause", x.onPause); return e2e.ExtraPassed },
		Idle:         func(ctx context.Context) bool { call("idle", nil); return ctx.Err() == nil },
		Kill: func(context.Context) e2e.ExtraResult {
			call("kill", x.onKill)
			if x.kill != 0 {
				return x.kill
			}
			return e2e.ExtraPassed
		},
		HubEnded: func() bool {
			x.looks++
			if x.endsAt >= 0 && x.looks >= x.endsAt {
				call("hub ended", nil)
				return true
			}
			return false
		},
		NewHub: func(context.Context) e2e.ExtraFailure { call("new hub", nil); return x.hub },
	}
}

// TestDriveKillUpstream: tools/list goes out only once the hub before the
// kill has ended, and each way to fail has its words in the record and the
// same words, or a line of its own, on the terminal.
func TestDriveKillUpstream(t *testing.T) {
	relayErr := func(reason, code string) error { return &rpcAnswer{e2e.ExtraAnsweredError(reason, code)} }
	sent := []string{"kill", "hub ended", "list", "new hub"}
	for _, tt := range []struct {
		name  string
		x     extraCalls
		list  error
		calls []string
		looks int
		// line is the end of the extra line; term is in the terminal.
		line, term string
	}{
		{"ended at once", extraCalls{}, nil, sent, 1, "passed", "the hub ended ("},
		{"ended later", extraCalls{endsAt: 7}, nil, sent, 7, "passed", "the hub ended ("},
		{"ended at the last look", extraCalls{endsAt: hubEndTries}, nil, sent, hubEndTries, "passed", "the hub ended ("},
		{"not ended", extraCalls{endsAt: -1}, nil, []string{"kill"}, hubEndTries, "failed\thub-not-ended", "did not end within 10s of the kill"},
		{"kill failed", extraCalls{kill: e2e.ExtraFailed}, nil, []string{"kill"}, 0, "failed\tkill-failed", ""},
		{"nothing killed", extraCalls{kill: e2e.ExtraNotRun}, nil, []string{"kill"}, 0, "not-run", ""},
		{"error of the relay", extraCalls{hub: e2e.ExtraSameHub}, relayErr("hub_error", "upstream_unreachable"), sent, 1,
			"failed\tanswered-error:hub_error:upstream_unreachable", "answered with an error (answered-error:hub_error:upstream_unreachable)"},
		{"another error", extraCalls{}, relayErr(dummyWord, dummyWord), sent, 1, "failed\tanswered-error:other", "(answered-error:other)"},
		{"error without its kind", extraCalls{}, errRPC, sent, 1, "failed\tanswered-error:other", "(answered-error:other)"},
		{"no answer", extraCalls{}, errRelayClosed, sent, 1, "failed\tno-answer", "no answer (the relay closed its output)"},
		{"the same hub", extraCalls{hub: e2e.ExtraSameHub}, nil, sent, 1, "failed\tsame-hub", ""},
		{"not one hub", extraCalls{hub: e2e.ExtraNotOneHub}, nil, sent, 1, "failed\tnot-one-hub", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newDriveRun(t, Plan{KillUpstream: true})
			res := r.d.Run(context.Background(), context.Background())
			x := tt.x
			r.d.a.(*fakeRelay).list = func(context.Context) error { x.calls = append(x.calls, "list"); return tt.list }
			r.d.RunExtras(context.Background(), res, x.hooks())
			if !slices.Equal(x.calls, tt.calls) || x.looks != tt.looks {
				t.Errorf("calls = %v with %d looks, want %v with %d", x.calls, x.looks, tt.calls, tt.looks)
			}
			if want := "\nextra\tkill-upstream\t" + tt.line + "\n"; !strings.Contains(r.record(), want) {
				t.Errorf("record has no %q:\n%s", want, r.record())
			}
			if term := r.term.String(); !strings.Contains(term, tt.term) || strings.Contains(term, dummyWord) || strings.Contains(r.record(), dummyWord) {
				t.Errorf("the terminal has no %q, or an unknown word is shown:\n%s", tt.term, term)
			}
		})
	}

	t.Run("interrupted while it waits", func(t *testing.T) {
		r := newDriveRun(t, Plan{KillUpstream: true})
		res := r.d.Run(context.Background(), context.Background())
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r.d.pause = func(context.Context, time.Duration) bool { cancel(); return false }
		x := &extraCalls{endsAt: -1}
		r.d.RunExtras(ctx, res, x.hooks())
		if !slices.Equal(x.calls, []string{"kill"}) || x.looks != 1 || !strings.Contains(r.record(), "\nextra\tkill-upstream\tnot-run\n") {
			t.Errorf("calls = %v with %d looks, record:\n%s", x.calls, x.looks, r.record())
		}
	})
}

// dummyWord is a word that no record and no terminal may show.
const dummyWord = "github_pat_dummy_word"

// TestDriveSearchLag: a search that is behind does not fail the run; one that
// never shows the issue does; a Ctrl-C while the run waits ends the wait and
// goes to the recovery.
func TestDriveSearchLag(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.searchLag = 3
	if _, v := r.run(context.Background()); v != e2e.VerdictSuccess {
		t.Errorf("verdict = %s, want success\n%s", v, r.term)
	}
	if rows := r.rows(e2e.StepIssueSearch); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeOK || rows[0].Repeats != 3 {
		t.Errorf("rows = %+v, want one ok with 3 repeats", rows)
	}
	if n := strings.Count(r.term.String(), "row 10: the search does not show the new issue yet"); n != 3 {
		t.Errorf("the terminal says %d times that the run waits, want 3", n)
	}

	r = newDriveRun(t, Plan{})
	r.fake.searchLag = 1000
	if _, v := r.run(context.Background()); v != e2e.VerdictFailed {
		t.Errorf("verdict = %s, want failed", v)
	}
	if rows := r.rows(e2e.StepIssueSearch); len(rows) != 1 || rows[0].ReasonWord() != "no-match" {
		t.Errorf("rows = %+v, want one no-match", rows)
	}
	if !strings.Contains(r.term.String(), "no-match") || len(r.rows(e2e.StepPullCreate)) != 1 {
		t.Error("the terminal has no reason, or the run did not go on")
	}

	r = newDriveRun(t, Plan{})
	r.fake.searchLag = 1000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.d.pause = func(ctx context.Context, _ time.Duration) bool { cancel(); return ctx.Err() == nil }
	res, v := r.run(ctx)
	if !res.Interrupted || v != e2e.VerdictStopped || openItems(r.fake) != 0 || r.fake.count("create_pull_request", "") != 0 {
		t.Errorf("Result = %+v, verdict %s, open items %d", res, v, openItems(r.fake))
	}
	if rows := r.rows(e2e.StepIssueSearch); len(rows) != 1 || rows[0].Outcome != e2e.OutcomeNotRun || rows[0].Repeats != 1 {
		t.Errorf("rows = %+v, want one not run", rows)
	}
}

// TestDriveDraftRefused: the refusal of GraphQL to make the pull request a
// draft does not fail the run, and its second half is still sent.
func TestDriveDraftRefused(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		return e2e.Reply{HasResult: true, IsError: true, Text: "Failed to convert pull request to draft: Resource not accessible by personal access token"}, nil,
			c.tool == "update_pull_request" && c.args[argDraft] == true
	}
	_, v := r.run(context.Background())
	rows := r.rows(e2e.StepPullDraft)
	if v != e2e.VerdictSuccess || len(rows) != 2 || rows[0].Outcome != e2e.OutcomeUnfixable403 || rows[1].Outcome != e2e.OutcomeOK {
		t.Errorf("verdict = %s, rows %+v; want success, unfixable-403 and ok", v, rows)
	}
	if !strings.Contains(r.term.String(), "tool-error:graphql-permission") || !strings.Contains(r.record(), "\ncount\tunfixable-403\t1\n") {
		t.Errorf("the terminal or the record does not show the refusal:\n%s", r.term)
	}
}

// TestPause: the real pause ends at its time, and at once with its context.
func TestPause(t *testing.T) {
	if !pause(context.Background(), time.Millisecond) {
		t.Error("pause = false without a cancel")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if pause(ctx, time.Hour) {
		t.Error("pause = true after a cancel")
	}
}

// TestDriveRunExtras: the extra stage as the harness runs it: its order, and
// what keeps its checks from running. The upstream is killed only after a
// run that passed, while the run was not cancelled, and after an answer of
// the relay to the idle check (F-8; S2 of the second review).
func TestDriveRunExtras(t *testing.T) {
	const passed, noAnswer, answeredError, notRun = "passed", "failed\tno-answer", "failed\tanswered-error:other", "not-run"
	for _, tt := range []struct {
		name string
		// override is the one of the fake during Run.
		override func(c fakeCall) (e2e.Reply, error, bool)
		// list answers the n-th tools/list of the extra stage (from 1).
		list func(ctx context.Context, n int, cancel func()) error
		// cancelAt is the hook in which the Ctrl-C comes.
		cancelAt string
		calls    []string
		// results are those of pause-for-port, wait-idle and kill-upstream.
		results [3]string
	}{
		{name: "all", calls: []string{"pause", "idle", "list", "kill", "hub ended", "list", "new hub"}, results: [3]string{passed, passed, passed}},
		{name: "after a run that left an item", override: func(c fakeCall) (e2e.Reply, error, bool) {
			if c.tool == "issue_write" && c.method() == "update" && c.args[argState] == stateClosed {
				return ghError("update issue", "/issues/100", 500, "Server Error"), nil, true
			}
			return e2e.Reply{}, nil, false
		}, results: [3]string{notRun, notRun, notRun}},
		{name: "idle past its deadline", list: func(ctx context.Context, n int, _ func()) error {
			if n != 1 {
				return nil
			}
			expire(ctx)
			return errCanceled
		}, calls: []string{"pause", "idle", "list"}, results: [3]string{passed, noAnswer, notRun}},
		{name: "idle without an answer", list: func(context.Context, int, func()) error { return errRelayClosed },
			calls: []string{"pause", "idle", "list"}, results: [3]string{passed, noAnswer, notRun}},
		{name: "idle answered with an error", list: func(_ context.Context, n int, _ func()) error {
			if n == 1 {
				return errRPC
			}
			return nil
		}, calls: []string{"pause", "idle", "list", "kill", "hub ended", "list", "new hub"}, results: [3]string{passed, answeredError, passed}},
		{name: "idle interrupted", list: func(ctx context.Context, _ int, cancel func()) error {
			cancel()
			if ctx.Err() == nil {
				return nil
			}
			return errCanceled
		}, calls: []string{"pause", "idle", "list"}, results: [3]string{passed, notRun, notRun}},
		{name: "interrupted in the pause", cancelAt: "pause", calls: []string{"pause"}, results: [3]string{passed, notRun, notRun}},
		{name: "interrupted in the kill", cancelAt: "kill", calls: []string{"pause", "idle", "list", "kill", "hub ended"}, results: [3]string{passed, passed, notRun}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newDriveRun(t, Plan{PauseForPort: true, WaitIdle: true, KillUpstream: true})
			r.fake.override = tt.override
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			res := r.d.Run(ctx, context.Background())
			x := &extraCalls{}
			switch tt.cancelAt {
			case "pause":
				x.onPause = cancel
			case "kill":
				x.onKill = cancel
			}
			lists := 0
			r.d.a.(*fakeRelay).list = func(ctx context.Context) error {
				x.calls = append(x.calls, "list")
				lists++
				if tt.list == nil {
					return nil
				}
				return tt.list(ctx, lists, cancel)
			}
			r.d.RunExtras(ctx, res, x.hooks())
			if !slices.Equal(x.calls, tt.calls) {
				t.Errorf("calls of the extra stage = %v, want %v\n%s", x.calls, tt.calls, r.term)
			}
			rec := r.record()
			for i, name := range []string{"pause-for-port", "wait-idle", "kill-upstream"} {
				if want := "\nextra\t" + name + "\t" + tt.results[i] + "\n"; !strings.Contains(rec, want) {
					t.Errorf("record has no %q:\n%s", want, rec)
				}
			}
			// The results of the stage do not count for the exit (§3.8).
			if r.d.wait.noAnswer() {
				t.Error("a request of the extra stage counts as one of the run")
			}
		})
	}
}

// TestDriveExtrasNotAllowedWithoutAnswer: a request of the last step without
// an answer is the only thing that keeps the extra stage from running: the
// run did not stop, and left nothing open.
func TestDriveExtrasNotAllowedWithoutAnswer(t *testing.T) {
	last := func(tool string, args map[string]any) bool {
		q, _ := args[argQuery].(string)
		return tool == "search_issues" && !strings.Contains(q, noHitSuffix)
	}
	for _, lost := range []bool{false, true} {
		t.Run(fmt.Sprintf("lost before the deadline %t", lost), func(t *testing.T) {
			o := runOpts{}
			if !lost {
				o.hang = func(relay, tool string, args map[string]any) bool { return relay == "C" && last(tool, args) }
			}
			plan := Plan{Only: []e2e.Group{e2e.GroupIssue}, KillUpstream: true}
			r := newDriveRunOn(t, plan, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), o)
			if lost {
				r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
					return e2e.Reply{}, errRelayClosed, last(c.tool, c.args)
				}
			}
			res := r.d.Run(context.Background(), context.Background())
			if r.d.s.Stopped() || res.Interrupted || len(res.Unrecovered) != 0 || res.TimedOut == lost || res.Unanswered != lost {
				t.Fatalf("Result = %+v, stopped %t; want only a request without an answer\n%s", res, r.d.s.Stopped(), r.term)
			}
			if r.d.ExtrasAllowed(context.Background(), res) {
				t.Error("extras allowed after a request without an answer")
			}
		})
	}
}

// TestDriveArtifactWithoutAnswerStops: the artifact download is not an
// exception when it gets no answer (G-5): the read-only stage does not pass,
// and nothing is written.
func TestDriveArtifactWithoutAnswerStops(t *testing.T) {
	r := newDriveRun(t, Plan{})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "actions_get" && c.method() == "download_workflow_run_artifact" {
			return e2e.Reply{}, errors.New("eof"), true
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if res.ShapesPassed || v.ExitCode() == 0 {
		t.Fatalf("Result = %+v, verdict %s; want the stage to stop the run", res, v)
	}
	if w := r.fake.writes(); len(w) != 0 || r.fake.count("list_issues", "") != 0 {
		t.Fatalf("writes or a sweep after a download without an answer: %v", w)
	}
}

// TestDriveExtrasAllowed: the extra stage runs only after a run whose gate
// passed, that was not cancelled, did not stop, got an answer to every
// request, and left nothing unrecovered (F-8).
func TestDriveExtrasAllowed(t *testing.T) {
	plan := Plan{WaitIdle: true, KillUpstream: true}
	r := newDriveRun(t, plan)
	if res := r.d.Run(context.Background(), context.Background()); !r.d.ExtrasAllowed(context.Background(), res) {
		t.Fatalf("a run that passed: extras not allowed (%+v)\n%s", res, r.term)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	r = newDriveRun(t, plan)
	if res := r.d.Run(context.Background(), context.Background()); r.d.ExtrasAllowed(cancelled, res) {
		t.Error("extras allowed after a cancel that came after Run")
	}
	if r.d.ExtrasAllowed(context.Background(), Result{}) {
		t.Error("extras allowed without a result of Run")
	}

	for name, o := range map[string]func(c fakeCall) (e2e.Reply, error, bool){
		"tools/list": nil,
		"unrecovered": func(c fakeCall) (e2e.Reply, error, bool) {
			if c.tool == "issue_write" && c.method() == "update" && c.args[argState] == stateClosed {
				return ghError("update issue", "/issues/100", 500, "Server Error"), nil, true
			}
			return e2e.Reply{}, nil, false
		},
		"shapes": func(c fakeCall) (e2e.Reply, error, bool) {
			if c.tool == "search_issues" {
				return e2e.Reply{HasResult: true, Text: "not a search"}, nil, true
			}
			return e2e.Reply{}, nil, false
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDriveRun(t, plan)
			if o == nil {
				r.d.a.(*fakeRelay).tools = toolListJSON(tableTools()[1:])
			}
			r.fake.override = o
			res := r.d.Run(context.Background(), context.Background())
			if r.d.ExtrasAllowed(context.Background(), res) {
				t.Errorf("extras allowed after %s (%+v)", name, res)
			}
		})
	}
	t.Run("interrupted", func(t *testing.T) {
		r := newDriveRun(t, plan)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
			if c.tool == "add_issue_comment" {
				cancel()
			}
			return e2e.Reply{}, nil, false
		}
		if res := r.d.Run(ctx, context.Background()); r.d.ExtrasAllowed(context.Background(), res) {
			t.Error("extras allowed after an interrupted run")
		}
	})
	t.Run("timed out", func(t *testing.T) {
		r := newDriveRunOn(t, plan, filepath.Join(t.TempDir(), "e2e-records"), newFake(), newClock(), runOpts{
			hang: func(relay, tool string, _ map[string]any) bool { return relay == "A" && tool == "add_issue_comment" },
		})
		if res := r.d.Run(context.Background(), context.Background()); r.d.ExtrasAllowed(context.Background(), res) {
			t.Error("extras allowed after a request without an answer")
		}
	})
	t.Run("not run are recorded", func(t *testing.T) {
		r := newDriveRun(t, plan)
		res := r.d.Run(context.Background(), context.Background())
		r.d.ExtrasNotRun()
		if _, err := r.d.Finish(res, e2e.Versions{}, e2e.Counts{}, e2e.CleanupDone, e2e.EndNormal); err != nil {
			t.Fatal(err)
		}
		rec := r.record()
		if !strings.Contains(rec, "\nextra\twait-idle\tnot-run\n") || !strings.Contains(rec, "\nextra\tkill-upstream\tnot-run\n") {
			t.Errorf("record:\n%s", rec)
		}
	})
}

// TestDriveLateWrites: a write that gets no answer within its deadline, on
// every path that writes (a write of the table, a creation, a close of the
// recovery, a close of the sweep, the merge of the probe), never ends in a
// run that succeeds; the write is shown with the number of its item when it
// has one, and the record gets the note write-may-apply-late (F-5).
func TestDriveLateWrites(t *testing.T) {
	m := testMarker(t, 1)
	for _, tt := range []struct {
		name   string
		plan   Plan
		recs   [][]string
		left   bool
		hang   func(tool string, args map[string]any) bool
		number bool
	}{
		{name: "write of the table", plan: Plan{},
			hang:   func(tool string, _ map[string]any) bool { return tool == "add_issue_comment" },
			number: true},
		{name: "creation", plan: Plan{},
			hang: func(tool string, args map[string]any) bool {
				return tool == "issue_write" && args["method"] == "create"
			}},
		{name: "close of the recovery", plan: Plan{Only: []e2e.Group{e2e.GroupIssue}},
			hang: func(tool string, args map[string]any) bool {
				return tool == "issue_write" && args[argState] == stateClosed
			},
			number: true},
		{name: "close of the sweep", plan: Plan{SweepOnly: true}, recs: [][]string{endedRun(m, e2e.Item{Kind: e2e.KindIssue, Number: 5})}, left: true,
			hang:   func(tool string, args map[string]any) bool { return tool == "issue_write" && itemNumber(args) == 5 },
			number: true},
		{name: "merge of the probe", plan: Plan{},
			hang:   func(tool string, _ map[string]any) bool { return tool == "merge_pull_request" },
			number: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "e2e-records")
			for i, lines := range tt.recs {
				writeRecord(t, root, fmt.Sprintf("20261201T0000%02dZ", i), lines...)
			}
			fake := newFake()
			if tt.left {
				leftIssue(fake, 5, m)
			}
			r := newDriveRunOn(t, tt.plan, root, fake, newClock(), runOpts{
				hang: func(relay, tool string, args map[string]any) bool { return relay == "A" && tt.hang(tool, args) },
			})
			h := &endHooks{checks: cleanChecks}
			e := r.d.NewEnding(h.hooks(), e2e.Versions{})
			res := r.d.Run(context.Background(), context.Background())
			x := e.End(context.Background(), res, 1, 1)
			if !slices.Contains(x.Failed(), "request-without-answer") {
				t.Errorf("Failed = %v, want request-without-answer", x.Failed())
			}
			term := r.term.String()
			if !strings.Contains(term, "GitHub may still apply it later") {
				t.Errorf("the write without an answer is not shown:\n%s", term)
			}
			checkGuidance(t, term)
			if tt.number && !strings.Contains(term, " on #") {
				t.Errorf("the number of the item of the write is not shown:\n%s", term)
			}
			if rec := r.record(); strings.Count(rec, "\nnote\twrite-may-apply-late\n") != 1 {
				t.Errorf("record:\n%s", rec)
			}
		})
	}
}

// TestDriveCreationNotVerified: when the get after the creation does not
// confirm the issue, the run stops, writes nothing more to it, and tells the
// user that it may still be open, without its label (F-2). The notes of what
// the read-only stage did not check are in the record.
func TestDriveCreationNotVerified(t *testing.T) {
	r := newDriveRun(t, Plan{Only: []e2e.Group{e2e.GroupIssue}})
	r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
		if c.tool == "issue_read" && c.method() == "get" {
			return ghError("get issue", "/issues/100", 500, "Server Error"), nil, true
		}
		return e2e.Reply{}, nil, false
	}
	res, v := r.run(context.Background())
	if v.ExitCode() == 0 || len(res.Unrecovered) != 1 {
		t.Fatalf("verdict %s, Result %+v\n%s", v, res, r.term)
	}
	if n := r.fake.count("add_issue_comment", ""); n != 0 {
		t.Errorf("%d comments on an issue that was not confirmed", n)
	}
	term := r.term.String()
	if !strings.Contains(term, "could not confirm it by reading it again: it may still be open, and it may not have the label "+e2e.Label+"\n") {
		t.Errorf("the item that was not confirmed is not explained:\n%s", term)
	}
	checkGuidance(t, term)
	rec := r.record()
	for _, n := range []string{"identity-not-checked", "paging-not-checked"} {
		if !strings.Contains(rec, "\nnote\t"+n+"\n") {
			t.Errorf("record has no note %s:\n%s", n, rec)
		}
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
	known := errors.New("the result of the creation is not known: the marker did not find exactly one item")
	if got := fixedError(known); got != known.Error() {
		t.Errorf("fixedError(known) = %q", got)
	}
	if got := fixedError(&e2e.RefFileError{Step: "open"}); got != "the reference file is not usable: open" {
		t.Errorf("fixedError(RefFileError) = %q", got)
	}
	if got := fixedError(errTimeout); got != errTimeout.Error() {
		t.Errorf("fixedError(errTimeout) = %q", got)
	}
	for _, err := range []error{
		fmt.Errorf("upstream said %s", "secret"),
		errors.New("secret"),
		fmt.Errorf("wrapped: %w", known),
	} {
		if got := fixedError(err); strings.Contains(got, "secret") || strings.Contains(got, "wrapped") {
			t.Errorf("fixedError(other) = %q", got)
		}
	}
}
