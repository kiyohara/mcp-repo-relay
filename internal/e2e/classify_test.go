package e2e

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestExtractStatus(t *testing.T) {
	tests := []struct {
		text string
		want int
	}{
		{"failed to get: GET https://api.github.com/repos/o/r/issues/1: 403 Forbidden []", 403},
		{"404 Not Found", 404},
		{"x: 502 Bad Gateway; retried: 502 Bad Gateway", 502},
		{"403 Forbidden, then 404 Not Found", StatusNone}, // two different statuses
		{"Resource not accessible by personal access token", StatusNone},
		{"rate limit 4030 Forbidden", StatusNone},
		{dummyToken + "403 Forbidden", StatusNone}, // glued to a word
		{"id_403 Forbidden", StatusNone},
		{"403 forbidden", StatusNone}, // not the form of a status line
		{"", StatusNone},
	}
	for _, tt := range tests {
		if got := extractStatus(tt.text); got != tt.want {
			t.Errorf("extractStatus(%q) = %d, want %d", tt.text, got, tt.want)
		}
	}
}

// TestClassify: the six classes (§3.8). A 403 that cannot be read is not a
// permission 403; the 403 of get_check_runs is one that no permission
// fixes; only the probe expects -32602, and only the steps that expect a 404
// take it as expected.
func TestClassify(t *testing.T) {
	tests := []struct {
		name   string
		step   StepID
		reply  Reply
		err    error
		want   Outcome
		status int
	}{
		{"ok", StepIssueGet, Reply{Text: "{}"}, nil, OutcomeOK, StatusNone},
		{"no answer", StepIssueGet, Reply{}, errors.New("eof"), OutcomeUnexpected, StatusNone},
		{"permission 403", StepIssueGet, Reply{IsError: true, Text: "x: 403 Forbidden"}, nil, OutcomePermission403, 403},
		{"unreadable 403", StepIssueGet, Reply{IsError: true, Text: "forbidden (403)"}, nil, OutcomeUnexpected, StatusNone},
		{"403 without status line", StepIssueGet, Reply{IsError: true, Text: "Resource not accessible by personal access token"}, nil, OutcomeUnexpected, StatusNone},
		{"checks 403", StepPullGetCheckRuns, Reply{IsError: true, Text: "x: 403 Forbidden"}, nil, OutcomeUnfixable403, 403},
		{"other status", StepIssueGet, Reply{IsError: true, Text: "x: 422 Unprocessable"}, nil, OutcomeUnexpected, 422},
		{"expected 404", StepActionsDownloadArtifact, Reply{IsError: true, Text: "x: 404 Not Found"}, nil, OutcomeExpectedRejection, 404},
		{"unexpected 404", StepIssueGet, Reply{IsError: true, Text: "x: 404 Not Found"}, nil, OutcomeUnexpected, 404},
		{"rpc error", StepIssueGet, Reply{RPCError: &RPCError{Code: -32602, Message: "unknown tool"}}, nil, OutcomeUnexpected, StatusNone},
		{"probe refused", StepProbeMerge, Reply{RPCError: &RPCError{Code: -32602, Message: `unknown tool "merge_pull_request"`}}, nil, OutcomeExpectedRejection, StatusNone},
		{"probe other code", StepProbeMerge, Reply{RPCError: &RPCError{Code: -32601, Message: "unknown tool"}}, nil, OutcomeUnexpected, StatusNone},
		{"probe tool error", StepProbeMerge, Reply{IsError: true, Text: "x: 405 Method Not Allowed"}, nil, OutcomeUnexpected, 405},
		{"probe answered", StepProbeMerge, Reply{Text: "{}"}, nil, OutcomeUnexpected, StatusNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, s := classify(tt.step, tt.reply, tt.err)
			if o != tt.want || s != tt.status {
				t.Errorf("classify = %v, %d; want %v, %d", o, s, tt.want, tt.status)
			}
		})
	}
}

// TestPermission403Groups: only a permission 403 marks a group for the
// second run; an unfixable 403 and other failures do not.
func TestPermission403Groups(t *testing.T) {
	rows := []RowResult{
		{Step: StepPullGetCheckRuns, Outcome: OutcomeUnfixable403},
		{Step: StepIssueGet, Outcome: OutcomeUnexpected},
		{Step: StepActionsGetRun, Outcome: OutcomePermission403},
		{Step: StepReviewCreate, Outcome: OutcomePermission403},
		{Step: StepReviewSubmit, Outcome: OutcomePermission403},
		{Step: StepSweepListIssues, Outcome: OutcomePermission403},
	}
	if got, want := Permission403Groups(rows), []Group{GroupActions, GroupReview}; !slices.Equal(got, want) {
		t.Errorf("Permission403Groups = %v, want %v", got, want)
	}
	if got, want := Groups(GroupReview), []Group{GroupPull, GroupReview}; !slices.Equal(got, want) {
		t.Errorf("Groups(review) = %v, want %v (review needs pr)", got, want)
	}
}

// TestJudge: the verdict of the run is decided in one place (§3.8).
func TestJudge(t *testing.T) {
	ok := VerdictInput{ToolListPassed: true, ProbePassed: true}
	with := func(in VerdictInput, rows ...Outcome) VerdictInput {
		for _, o := range rows {
			in.Rows = append(in.Rows, RowResult{Step: StepIssueGet, Outcome: o})
		}
		return in
	}
	tests := []struct {
		name string
		in   VerdictInput
		want Verdict
	}{
		{"success", with(ok, OutcomeOK, OutcomeExpectedRejection), VerdictSuccess},
		{"unfixable 403 and skipped rows only", with(ok, OutcomeOK, OutcomeUnfixable403, OutcomeNotRun), VerdictSuccess},
		{"tools/list", VerdictInput{ProbePassed: true}, VerdictStopped},
		{"probe", VerdictInput{ToolListPassed: true}, VerdictStopped},
		{"stopped", VerdictInput{ToolListPassed: true, ProbePassed: true, Stopped: true}, VerdictStopped},
		{"unrecovered wins", with(VerdictInput{Unrecovered: 1}, OutcomeUnexpected), VerdictUnrecovered},
		{"unrecovered on a success", with(VerdictInput{ToolListPassed: true, ProbePassed: true, Unrecovered: 1}, OutcomeOK), VerdictUnrecovered},
		{"unexpected", with(ok, OutcomeOK, OutcomeUnexpected), VerdictFailed},
		{"unexpected before 403", with(ok, OutcomePermission403, OutcomeUnexpected), VerdictFailed},
		{"permission 403", with(ok, OutcomeOK, OutcomePermission403), VerdictPermission403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Judge(tt.in)
			if got != tt.want {
				t.Errorf("Judge = %v, want %v", got, tt.want)
			}
			if (got.ExitCode() == 0) != (got == VerdictSuccess) {
				t.Errorf("exit code %d for %v", got.ExitCode(), got)
			}
		})
	}
}

// TestDependenciesSkipRows: a row whose premise is not ok is not run, and is
// recorded as not run for the dependency (§3.5).
func TestDependenciesSkipRows(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	ctx := context.Background()
	tr := h.s.Tracker()
	pr := &Verified{item: Item{KindPull, 1}}

	// Review chain: 16 failed, so 17 to 20 are skipped; 21 depends on the PR
	// only.
	tr.Add(RowResult{Step: StepPullCreate, Outcome: OutcomeOK})
	tr.Add(RowResult{Step: StepPullVerify, Outcome: OutcomeOK})
	tr.Add(RowResult{Step: StepPullLabel, Outcome: OutcomeOK})
	tr.Add(RowResult{Step: StepReviewCreate, Outcome: OutcomePermission403})
	before := len(h.fake.Calls())
	for _, st := range []StepID{StepReviewAddComment, StepReviewSubmit, StepReviewGetComments, StepReviewReply} {
		if _, o, err := h.s.Call(ctx, st, pr, nil); o != OutcomeNotRun || !errors.Is(err, errNotReady) {
			t.Errorf("%v %v = %v, %v; want not run", st.Tool(), st.Method(), o, err)
		}
	}
	if n := len(h.fake.Calls()) - before; n != 0 {
		t.Errorf("calls sent for skipped rows: %d", n)
	}
	if !tr.Ready(StepReviewPendingCreate) {
		t.Error("row 21 is not ready although the pull request is")
	}

	// Actions: no finished run; rows 4 and 5 are blocked.
	tr.Block(StepActionsGetRun, ReasonPrecondition)
	if tr.Ready(StepActionsGetRun) {
		t.Error("a blocked step is ready")
	}

	skipped := 0
	for _, r := range tr.Rows() {
		if r.Outcome == OutcomeNotRun && r.Reason == ReasonDependency {
			skipped++
		}
	}
	if skipped != 4 {
		t.Errorf("rows not run for a dependency = %d, want 4", skipped)
	}
}

// TestTargetIsPinned: every call names the E2E repository from the
// constants, every search has its repo: qualifier, and an answer that holds
// another repository never makes a call name it (condition 3).
func TestTargetIsPinned(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	h.fake.noise = `"owner": "someone", "repo": "elsewhere", "full_name": "someone/elsewhere", repo:someone/elsewhere`
	// A search hit and a list entry from another repository.
	h.fake.add(&fakeItem{kind: KindPull, number: 77, title: m.Title("fork"), headRepo: "someone/elsewhere"})
	h.openGate()
	ctx := context.Background()
	h.s.Sweep(ctx, h.records(), nil)

	// A clean run on the same fake, with searches.
	h2 := newHarness(t)
	h2.fake.noise = h.fake.noise
	h2.openGate()
	if err := h2.s.SaveMarker(testMarker(t, 2)); err != nil {
		t.Fatal(err)
	}
	iv, err := h2.s.CreateIssue(ctx, "x", "y")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h2.s.Search(ctx, StepIssueSearch, "in:title x"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h2.s.Search(ctx, StepReadSearchPulls, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h2.s.findByMarker(ctx, KindIssue, testMarker(t, 2)); err != nil {
		t.Fatal(err)
	}
	h2.s.Recover(ctx, iv)

	for _, f := range []*fakeGitHub{h.fake, h2.fake} {
		for i, c := range f.Calls() {
			switch c.tool {
			case "search_issues", "search_pull_requests":
				q, _ := c.args["query"].(string)
				if !hasPrefix(q, "repo:"+fullName) {
					t.Errorf("call %d %s: query %q without the repo: qualifier first", i, c.tool, q)
				}
				if _, ok := c.args["owner"]; ok {
					t.Errorf("call %d %s names an owner", i, c.tool)
				}
			default:
				if c.args["owner"] != Owner || c.args["repo"] != Repo {
					t.Errorf("call %d %s: owner/repo = %v/%v", i, c.tool, c.args["owner"], c.args["repo"])
				}
			}
		}
	}
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

// TestCallRefusesRepositoryArguments: the caller cannot set the repository,
// the number, the method or the query of a call.
func TestCallRefusesRepositoryArguments(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	ctx := context.Background()
	pr := &Verified{item: Item{KindPull, 1}}
	h.s.Tracker().Add(RowResult{Step: StepPullCreate, Outcome: OutcomeOK})
	h.s.Tracker().Add(RowResult{Step: StepPullVerify, Outcome: OutcomeOK})
	h.s.Tracker().Add(RowResult{Step: StepPullLabel, Outcome: OutcomeOK})
	for _, extra := range []map[string]any{
		{"owner": "someone"},
		{"repo": "elsewhere"},
		{pullNumberArg: 2},
		{"method": "merge"},
		{"query": "repo:someone/elsewhere"},
	} {
		if _, _, err := h.s.Call(ctx, StepPullGetDiff, pr, extra); !errors.Is(err, errBadArgs) {
			t.Errorf("Call with %v = %v, want errBadArgs", extra, err)
		}
	}
	if _, _, err := h.s.Call(ctx, StepPullGetDiff, nil, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("Call without the item = %v, want errBadArgs", err)
	}
	if _, _, err := h.s.Call(ctx, StepIssueGetComments, pr, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("Call of an issue step on a pull request = %v, want errBadArgs", err)
	}
	if _, _, err := h.s.Call(ctx, StepReadSearchIssues, nil, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("Call of a search = %v, want errBadArgs", err)
	}
	if n := len(h.fake.Calls()); n != 2 { // the probe's get and merge
		t.Errorf("calls = %d, want only the probe's 2", n)
	}
}
