package e2e

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// runAllRows runs every row of the table on h, in order, and fails the test
// on a row that is not ok (or expected). It returns the two items.
func runAllRows(t *testing.T, h *harness) (*Verified, *Verified) {
	t.Helper()
	ctx := context.Background()
	h.start()
	must := func(name string, o Outcome, err error) {
		t.Helper()
		if err != nil || (o != OutcomeOK && o != OutcomeExpectedRejection) {
			t.Fatalf("%s = %v, %v", name, o, err)
		}
	}
	o, err := h.s.ListPulls(ctx)
	must("ListPulls", o, err)
	o, err = h.s.SearchPullsNoHit(ctx)
	must("SearchPullsNoHit", o, err)
	o, err = h.s.SearchIssuesNoHit(ctx)
	must("SearchIssuesNoHit", o, err)

	wf, err := h.s.Actions(ctx, ActionsListWorkflows, 0)
	must("list workflows", wf.Outcome, err)
	i := slices.IndexFunc(wf.Workflows, func(w Workflow) bool { return w.E2ECI })
	if i < 0 {
		t.Fatal("no e2e-ci workflow")
	}
	runs, err := h.s.Actions(ctx, ActionsListWorkflowRuns, wf.Workflows[i].ID)
	must("list runs", runs.Outcome, err)
	j := slices.IndexFunc(runs.Runs, func(r WorkflowRun) bool { return r.Completed })
	run := runs.Runs[j].ID
	jobs, err := h.s.Actions(ctx, ActionsListWorkflowJobs, run)
	must("list jobs", jobs.Outcome, err)
	arts, err := h.s.Actions(ctx, ActionsListArtifacts, run)
	must("list artifacts", arts.Outcome, err)
	for _, c := range []struct {
		call ActionsCall
		id   int64
	}{
		{ActionsGetWorkflow, wf.Workflows[i].ID},
		{ActionsGetRun, run},
		{ActionsGetJob, jobs.IDs[0]},
		{ActionsGetRunUsage, run},
		{ActionsGetRunLogsURL, run},
		{ActionsDownloadArtifact, 999},
		{ActionsJobLogs, jobs.IDs[0]},
		{ActionsFailedJobLogs, run},
	} {
		a, err := h.s.Actions(ctx, c.call, c.id)
		must("actions", a.Outcome, err)
	}

	iv, err := h.s.CreateIssue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []IssueRead{IssueGet, IssueGetComments, IssueGetSubIssues, IssueGetLabels, IssueGetParent} {
		o, err := h.s.ReadIssue(ctx, iv, m)
		must("ReadIssue", o, err)
	}
	o, err = h.s.CommentIssue(ctx, iv)
	must("CommentIssue", o, err)
	o, err = h.s.UpdateIssueBody(ctx, iv)
	must("UpdateIssueBody", o, err)
	o, err = h.s.SearchIssueByMarker(ctx, iv, h.clock.pause)
	must("SearchIssueByMarker", o, err)

	pv, err := h.s.CreatePull(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []PullRead{PullGet, PullGetDiff, PullGetStatus, PullGetFiles, PullGetCommits, PullGetReviews, PullGetComments, PullGetCheckRuns} {
		o, err := h.s.ReadPull(ctx, pv, m)
		must("ReadPull", o, err)
	}
	o, err = h.s.UpdatePullTitleBody(ctx, pv)
	must("UpdatePullTitleBody", o, err)
	o, err = h.s.SetPullDraft(ctx, pv, true)
	must("SetPullDraft true", o, err)
	o, err = h.s.SetPullDraft(ctx, pv, false)
	must("SetPullDraft false", o, err)
	for name, f := range []func(context.Context, *Verified) (Outcome, error){
		h.s.CreateReview, h.s.AddReviewComment, h.s.SubmitReview, h.s.GetReviewComments,
		h.s.ReplyToReviewComment, h.s.CreatePendingReview, h.s.DeletePendingReview,
	} {
		o, err := f(ctx, pv)
		must("review "+itoa(name), o, err)
	}
	if left := h.s.RecoverAll(ctx); len(left) != 0 {
		t.Fatalf("RecoverAll left %v", left)
	}
	return iv, pv
}

// TestAllRows: every row runs on the fake, and the run is a success.
// merge_pull_request is called once, by the probe.
func TestAllRows(t *testing.T) {
	h := newHarness(t)
	runAllRows(t, h)
	if n := h.fake.count("merge_pull_request", ""); n != 1 {
		t.Errorf("merge_pull_request calls = %d, want 1", n)
	}
	v, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal)
	if err != nil || v != VerdictSuccess {
		t.Errorf("Finish = %v, %v; want success", v, err)
	}
}

// TestFixedTexts: what the rows write is the constants of the package and
// the marker; row 14 keeps the marker at the start of the title, and row 9
// does not change the title (A-2).
func TestFixedTexts(t *testing.T) {
	h := newHarness(t)
	iv, pv := runAllRows(t, h)
	m, _ := h.j.savedMarker()
	issue := h.fake.item(KindIssue, iv.Item().Number)
	if issue.title != m.title(issueTitle) || issue.body != m.body(issueBodyUpdated) {
		t.Errorf("issue = %q / %q, want the marker title and the updated body", issue.title, issue.body)
	}
	pull := h.fake.item(KindPull, pv.Item().Number)
	if pull.title != m.title(pullTitleUpdated) || pull.body != m.body(pullBodyUpdated) || pull.draft {
		t.Errorf("pull request = %q / %q / draft %v, want the marker title, the updated body, not a draft", pull.title, pull.body, pull.draft)
	}
	for _, c := range h.fake.Calls() {
		for k, v := range c.args {
			s, ok := v.(string)
			if !ok || k == argQuery || k == "owner" || k == "repo" || k == "method" {
				continue
			}
			known := []string{
				m.title(issueTitle), m.body(issueBody), issueComment, m.body(issueBodyUpdated),
				m.title(pullTitle), m.body(pullBody), m.title(pullTitleUpdated), m.body(pullBodyUpdated),
				reviewComment(m), reviewSubmitText, reviewReplyText, fixtureFile, HeadBranch, BaseBranch,
				reviewEventComment, reviewSideRight, reviewSubjectLine, issueStateOpen, pullStateOpen,
				stateClosed, stateReasonCompleted, "11", "21", "31", "999",
			}
			if !slices.Contains(known, s) {
				t.Errorf("%s sent %s = %q, which is not a text of the package", c.tool, k, s)
			}
		}
	}
	if n := h.fake.count("add_reply_to_pull_request_comment", ""); n != 1 {
		t.Errorf("replies = %d, want 1", n)
	}
}

// TestSearchQueries: every search is the whole query of searchQuery, on the
// E2E repository, of a kind, with one quoted phrase (B-2).
func TestSearchQueries(t *testing.T) {
	h := newHarness(t)
	runAllRows(t, h)
	m, _ := h.j.savedMarker()
	want := map[string]bool{
		"repo:" + fullName + ` is:pr in:title "` + m.String() + ` no-such-item"`:    true,
		"repo:" + fullName + ` is:issue in:title "` + m.String() + ` no-such-item"`: true,
		"repo:" + fullName + ` is:issue in:title "` + m.String() + `"`:              true,
	}
	n := 0
	for _, c := range h.fake.Calls() {
		if c.tool != "search_issues" && c.tool != "search_pull_requests" {
			continue
		}
		n++
		q, _ := c.args[argQuery].(string)
		if !want[q] {
			t.Errorf("%s query %q is not one of the queries of the package", c.tool, q)
		}
		if (c.tool == "search_pull_requests") != strings.Contains(q, " is:pr ") {
			t.Errorf("%s query %q of the other kind", c.tool, q)
		}
	}
	if n != 3 {
		t.Errorf("searches = %d, want 3", n)
	}
	if got := markerQuery(KindPull, m); got != "repo:"+fullName+` is:pr in:title "`+m.String()+`"` {
		t.Errorf("markerQuery = %q", got)
	}
}

// TestVerifiedIsBound: an item that this session does not hold is refused,
// and nothing is sent: nil, the zero value, one of another session, one
// whose recovery ran (A-2).
func TestVerifiedIsBound(t *testing.T) {
	h := newHarness(t)
	iv, recovered := h.createBoth()
	other := newHarness(t)
	other.start()
	ctx := context.Background()

	if _, err := h.s.Recover(ctx, recovered); err != nil {
		t.Fatal(err)
	}
	forged := &Verified{owner: h.s.shared, item: Item{KindIssue, 1}, marker: iv.marker}
	for name, v := range map[string]*Verified{
		"nil":       nil,
		"zero":      {},
		"recovered": recovered,
		"forged":    forged,
	} {
		before := len(h.fake.Calls())
		if _, err := h.s.CommentIssue(ctx, v); !errors.Is(err, errNotVerified) {
			t.Errorf("CommentIssue(%s) = %v, want errNotVerified", name, err)
		}
		if _, err := h.s.UpdateIssueBody(ctx, v); !errors.Is(err, errNotVerified) {
			t.Errorf("UpdateIssueBody(%s) = %v, want errNotVerified", name, err)
		}
		if n := len(h.fake.Calls()) - before; n != 0 {
			t.Errorf("%s: calls = %d, want 0", name, n)
		}
	}
	before := len(other.fake.Calls())
	if _, err := other.s.CommentIssue(ctx, iv); !errors.Is(err, errNotVerified) {
		t.Errorf("CommentIssue in another session = %v, want errNotVerified", err)
	}
	if _, err := other.s.Recover(ctx, iv); !errors.Is(err, errNotVerified) {
		t.Errorf("Recover in another session = %v, want errNotVerified", err)
	}
	if n := len(other.fake.Calls()) - before; n != 0 {
		t.Errorf("another session: calls = %d, want 0", n)
	}
	// A pull request entry on an issue is refused too.
	if _, err := h.s.SetPullDraft(ctx, iv, true); !errors.Is(err, errBadArgs) {
		t.Errorf("SetPullDraft on an issue = %v, want errBadArgs", err)
	}
}

// TestReturnedErrorsAreFixed: what the entries return is a fixed error of
// the package, whatever the Caller's error or the answer holds (B-4).
func TestReturnedErrorsAreFixed(t *testing.T) {
	h := newHarness(t)
	iv, pv := h.createBoth()
	h.fake.override = func(fakeCall) (Reply, error, bool) {
		return Reply{Text: dummyToken}, errors.New("dial " + refLike + " " + dummyToken), true
	}
	ctx := context.Background()
	var errs []error
	keep := func(_ Outcome, err error) { errs = append(errs, err) }
	keep(h.s.ListPulls(ctx))
	keep(h.s.SearchPullsNoHit(ctx))
	keep(h.s.CommentIssue(ctx, iv))
	keep(h.s.ReadPull(ctx, pv, PullGetDiff))
	keep(h.s.UpdatePullTitleBody(ctx, pv))
	a, err := h.s.Actions(ctx, ActionsListWorkflows, 0)
	keep(a.Outcome, err)
	_, err = h.s.CreateIssue(ctx)
	errs = append(errs, err)
	_, err = h.s.Recover(ctx, pv)
	errs = append(errs, err)
	for i, err := range errs {
		if err == nil {
			continue
		}
		if s := err.Error(); strings.Contains(s, dummyToken) || strings.Contains(s, "op://") {
			t.Errorf("error %d quotes the Caller or the answer", i)
		}
	}
	if !errors.Is(errs[0], errNoAnswer) {
		t.Errorf("ListPulls = %v, want errNoAnswer", errs[0])
	}
}

// TestFinishEndsTheSession: after Finish, the session takes no call and the
// record takes no line; the end line is the last line (B-3).
func TestFinishEndsTheSession(t *testing.T) {
	h := newHarness(t)
	iv, _ := h.createBoth()
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before := len(h.fake.Calls())
	if _, err := h.s.CommentIssue(ctx, iv); !errors.Is(err, errFinished) && !errors.Is(err, errNotVerified) {
		t.Errorf("CommentIssue after Finish = %v", err)
	}
	if _, err := h.s.CreateIssue(ctx); err == nil {
		t.Error("CreateIssue after Finish succeeded")
	}
	h.s.RecoverAll(ctx)
	if r := h.s.Sweep(ctx, nil); !r.Stopped() {
		t.Error("Sweep after Finish was not refused")
	}
	if err := h.s.Stage(StageCalls); !errors.Is(err, errFinished) {
		t.Errorf("Stage after Finish = %v, want errFinished", err)
	}
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); !errors.Is(err, errFinished) {
		t.Errorf("a second Finish = %v, want errFinished", err)
	}
	if n := len(h.fake.Calls()) - before; n != 0 {
		t.Errorf("calls after Finish = %d, want 0", n)
	}
	lines := strings.Split(strings.TrimSuffix(h.readFile(runFileName), "\n"), "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "end\tnormal\t") {
		t.Errorf("last line = %q, want the end line", lines[len(lines)-1])
	}
}

// TestFinishFailsWithoutItsRecord: a run whose record could not be written
// to its end is not a success (B-3).
func TestFinishFailsWithoutItsRecord(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	h.j.sync = func(*os.File) error { return errors.New("disk full") }
	v, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal)
	if err == nil || v == VerdictSuccess {
		t.Errorf("Finish = %v, %v; want an error and no success", v, err)
	}
	if strings.Contains(h.readFile(runFileName), "verdict\tsuccess") {
		t.Error("run.txt says success")
	}
}

// TestExportedAPI pins what the package exports on a Session and a Journal:
// no exported method takes a step, a map, a Reply or a string, so P2b cannot
// send a call of its own choosing, name a repository, or write a text (A-2).
// A new entry must be added here on purpose.
func TestExportedAPI(t *testing.T) {
	want := map[string][]string{
		"Session": {
			"Actions", "ActionsNotRun", "AddReviewComment", "CheckToolList", "CommentIssue", "CreateIssue",
			"CreatePendingReview", "CreatePull", "CreateReview", "DeletePendingReview", "Finish",
			"GetReviewComments", "ListPulls", "ProbeAllowlist", "ReadIssue", "ReadPull", "RecordDir", "RecordExtra", "RecordNote", "Recover",
			"RecoverAll", "ReplyToReviewComment", "Rows", "SaveMarker", "SearchIssueByMarker",
			"SearchIssuesNoHit", "SearchPullsNoHit", "SetPullDraft", "SettleCreation", "SettleCreationNone",
			"SkipGroup", "SkipRest", "Stage", "Stop", "Stopped",
			"SubmitReview", "Sweep", "Unrecovered", "UpdateIssueBody", "UpdatePullTitleBody", "Via",
		},
		"Journal": {"Close", "Dir"},
	}
	forbidden := []reflect.Type{reflect.TypeOf(StepID(0)), reflect.TypeOf(Reply{}), reflect.TypeOf(""), reflect.TypeOf(Marker{})}
	// The settling entries take the marker of an earlier run, as the user
	// named it: it is only compared with the records, and what is written
	// and searched is the marker of the records (settleable).
	takesMarker := []string{"SettleCreation", "SettleCreationNone"}
	for name, typ := range map[string]reflect.Type{"Session": reflect.TypeOf(&Session{}), "Journal": reflect.TypeOf(&Journal{})} {
		var got []string
		for i := 0; i < typ.NumMethod(); i++ {
			m := typ.Method(i)
			got = append(got, m.Name)
			for k := 1; k < m.Type.NumIn(); k++ {
				in := m.Type.In(k)
				if in == reflect.TypeOf(Marker{}) && slices.Contains(takesMarker, m.Name) {
					continue
				}
				if in.Kind() == reflect.Map || slices.Contains(forbidden, in) {
					t.Errorf("%s.%s takes a %v", name, m.Name, in)
				}
			}
		}
		if !slices.Equal(got, want[name]) {
			t.Errorf("exported methods of %s = %v, want %v", name, got, want[name])
		}
	}
	// Sweep takes the markers that the user named; they are only compared
	// with the records, never sent.
	if _, ok := reflect.TypeOf(&Session{}).MethodByName("Call"); ok {
		t.Error("Session exports Call")
	}
}
