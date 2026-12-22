package e2e

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// TestReadToolError: a status is read only from the whole text in the fixed
// form, on the E2E repository, with an empty list of field errors (A-7).
func TestReadToolError(t *testing.T) {
	const base = "failed to get issue: GET https://api.github.com/repos/" + fullName
	tests := []struct {
		name       string
		text       string
		ok         bool
		status     int
		notFound   bool
		permission bool
	}{
		{"404", base + "/issues/1: 404 Not Found []", true, 404, true, false},
		{"permission 403", base + "/issues/1: 403 " + permissionMessage + " []", true, 403, false, true},
		{"403 of another message", base + "/issues/1: 403 Forbidden []", true, 403, false, false},
		{"rate limit 403", base + "/issues/1: 403 API rate limit exceeded []", true, 403, false, false},
		{"secondary rate limit 403", base + "/issues/1: 403 You have exceeded a secondary rate limit []", true, 403, false, false},
		{"404 of another message", base + "/issues/1: 404 Gone []", true, 404, false, false},
		{"422", base + "/issues/1: 422 Unprocessable Entity []", true, 422, false, false},
		{"field errors", base + "/issues/1: 422 Validation Failed [{Resource:Issue Field:title Code:missing}]", false, 0, false, false},
		{"another repository", "failed to get issue: GET https://api.github.com/repos/someone/elsewhere/issues/1: 404 Not Found []", false, 0, false, false},
		{"quoted in more text", "upstream: " + base + "/issues/1: 404 Not Found []", false, 0, false, false},
		{"text after it", base + "/issues/1: 404 Not Found [] " + dummyToken, false, 0, false, false},
		{"status alone", "404 Not Found", false, 0, false, false},
		{"permission message alone", permissionMessage, false, 0, false, false},
		{"four digits", base + "/issues/1: 4040 Not Found []", false, 0, false, false},
		{"403 with a page", base + "/commits/0123abc/check-runs?page=1&per_page=30: 403 " + permissionMessage + " []", true, 403, false, true},
		{"404 with a page", base + "/pulls?page=2: 404 Not Found []", true, 404, false, false},
		{"text in the query", base + "/pulls?a=b c: 404 Not Found []", false, 0, false, false},
		{"message with a hyphen", "failed to list sub-issues: GET https://api.github.com/repos/" + fullName + "/issues/1/sub_issues: 403 " + permissionMessage + " []", true, 403, false, true},
		{"message with a capital", "Failed to get pull request: GET https://api.github.com/repos/" + fullName + "/pulls/1: 404 Not Found []", true, 404, true, false},
		{"message of another start", "could not get issue: GET https://api.github.com/repos/" + fullName + "/issues/1: 404 Not Found []", false, 0, false, false},
		{"empty", "", false, 0, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			te, ok := readToolError(tt.text)
			if ok != tt.ok || te.status != tt.status || te.notFound != tt.notFound || te.permission != tt.permission {
				t.Errorf("readToolError = %+v, %v; want status %d, notFound %v, permission %v, ok %v", te, ok, tt.status, tt.notFound, tt.permission, tt.ok)
			}
		})
	}
}

// TestClassify: the six classes (§3.8). A 403 is a permission 403 only in
// the fixed form with the message of a permission; the 403 of
// get_check_runs is one that no permission fixes; only the probe takes the
// refusal of merge_pull_request, and only the steps that expect a 404 take
// it as expected.
func TestClassify(t *testing.T) {
	perm := ghError("get issue", "/issues/1", 403, permissionMessage)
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
		{"permission 403", StepIssueGet, perm, nil, OutcomePermission403, 403},
		{"rate limit 403", StepIssueGet, ghError("get issue", "/issues/1", 403, "API rate limit exceeded"), nil, OutcomeUnexpected, 403},
		{"403 of another form", StepIssueGet, Reply{IsError: true, Text: "forbidden (403) " + permissionMessage}, nil, OutcomeUnexpected, StatusNone},
		{"permission text without the form", StepIssueGet, Reply{IsError: true, Text: permissionMessage}, nil, OutcomeUnexpected, StatusNone},
		{"checks 403", StepPullGetCheckRuns, perm, nil, OutcomeUnfixable403, 403},
		{"other status", StepIssueGet, ghError("get issue", "/issues/1", 422, "Unprocessable Entity"), nil, OutcomeUnexpected, 422},
		{"checks 403 with a page", StepPullGetCheckRuns, ghError("get check runs", "/commits/0123abc/check-runs?page=1&per_page=30", 403, permissionMessage), nil, OutcomeUnfixable403, 403},
		{"expected 404", StepProbeGet, notFound("/pulls/900007"), nil, OutcomeExpectedRejection, 404},
		{"missing artifact", StepActionsDownloadArtifact, Reply{IsError: true, Text: artifactNotFound}, nil, OutcomeExpectedRejection, 404},
		{"missing artifact in the form of the other errors", StepActionsDownloadArtifact, notFound("/actions/artifacts/1/zip"), nil, OutcomeUnexpected, 404},
		{"missing artifact with another status", StepActionsDownloadArtifact, Reply{IsError: true, Text: "failed to get artifact download URL: unexpected status code: 410 Gone"}, nil, OutcomeUnexpected, StatusNone},
		{"missing artifact with more text", StepActionsDownloadArtifact, Reply{IsError: true, Text: artifactNotFound + " " + dummyToken}, nil, OutcomeUnexpected, StatusNone},
		{"text of a missing artifact on another step", StepActionsGetRun, Reply{IsError: true, Text: artifactNotFound}, nil, OutcomeUnexpected, StatusNone},
		{"unexpected 404", StepIssueGet, notFound("/issues/1"), nil, OutcomeUnexpected, 404},
		{"rpc error", StepIssueGet, Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}}, nil, OutcomeUnexpected, StatusNone},
		{"probe refused", StepProbeMerge, Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}}, nil, OutcomeExpectedRejection, StatusNone},
		{"probe refused with an empty result", StepProbeMerge, Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}, HasResult: true}, nil, OutcomeUnexpected, StatusNone},
		{"probe refused for another tool", StepProbeMerge, Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: `unknown tool "x"`}}, nil, OutcomeUnexpected, StatusNone},
		{"probe other code", StepProbeMerge, Reply{RPCError: &RPCError{Code: -32601, Message: mergeRefusal}}, nil, OutcomeUnexpected, StatusNone},
		{"probe tool error", StepProbeMerge, ghError("merge", "/pulls/900007/merge", 405, "Method Not Allowed"), nil, OutcomeUnexpected, 405},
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
// second run; an unfixable 403 and other failures do not. The closes of
// rows 22 and 23 belong to their groups (B-6).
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
	closes := []RowResult{
		{Step: StepPullClose, Purpose: PurposeRecovery, Outcome: OutcomePermission403},
		{Step: StepIssueClose, Purpose: PurposeRecovery, Outcome: OutcomePermission403},
	}
	if got, want := Permission403Groups(closes), []Group{GroupIssue, GroupPull}; !slices.Equal(got, want) {
		t.Errorf("Permission403Groups(closes) = %v, want %v", got, want)
	}
	if got, want := Groups(GroupReview), []Group{GroupPull, GroupReview}; !slices.Equal(got, want) {
		t.Errorf("Groups(review) = %v, want %v (review needs pr)", got, want)
	}
}

// TestJudge: the verdict of the run is decided in one place (§3.8).
func TestJudge(t *testing.T) {
	ok := verdictInput{ToolListPassed: true, ProbePassed: true}
	with := func(in verdictInput, rows ...Outcome) verdictInput {
		for _, o := range rows {
			in.Rows = append(in.Rows, RowResult{Step: StepIssueGet, Outcome: o})
		}
		return in
	}
	tests := []struct {
		name string
		in   verdictInput
		want Verdict
	}{
		{"success", with(ok, OutcomeOK, OutcomeExpectedRejection), VerdictSuccess},
		{"unfixable 403 and skipped rows only", with(ok, OutcomeOK, OutcomeUnfixable403, OutcomeNotRun), VerdictSuccess},
		{"tools/list", verdictInput{ProbePassed: true}, VerdictStopped},
		{"probe", verdictInput{ToolListPassed: true}, VerdictStopped},
		{"stopped", verdictInput{ToolListPassed: true, ProbePassed: true, Stopped: true}, VerdictStopped},
		{"unrecovered wins", with(verdictInput{Unrecovered: 1}, OutcomeUnexpected), VerdictUnrecovered},
		{"unrecovered on a success", with(verdictInput{ToolListPassed: true, ProbePassed: true, Unrecovered: 1}, OutcomeOK), VerdictUnrecovered},
		{"unexpected", with(ok, OutcomeOK, OutcomeUnexpected), VerdictFailed},
		{"unexpected before 403", with(ok, OutcomePermission403, OutcomeUnexpected), VerdictFailed},
		{"permission 403", with(ok, OutcomeOK, OutcomePermission403), VerdictPermission403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := judge(tt.in)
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
	_, pv := h.createBoth()
	ctx := context.Background()
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "pull_request_review_write" && c.method() == "create" {
			return ghError("create review", "/pulls/"+itoa(pv.Item().Number)+"/reviews", 403, permissionMessage), nil, true
		}
		return Reply{}, nil, false
	}
	if o, err := h.s.CreateReview(ctx, pv); err != nil || o != OutcomePermission403 {
		t.Fatalf("CreateReview = %v, %v; want a permission 403", o, err)
	}
	before := len(h.fake.Calls())
	for name, f := range map[string]func(context.Context, *Verified) (Outcome, error){
		"AddReviewComment":     h.s.AddReviewComment,
		"SubmitReview":         h.s.SubmitReview,
		"GetReviewComments":    h.s.GetReviewComments,
		"ReplyToReviewComment": h.s.ReplyToReviewComment,
	} {
		if o, err := f(ctx, pv); o != OutcomeNotRun || !errors.Is(err, errNotReady) {
			t.Errorf("%s = %v, %v; want not run", name, o, err)
		}
	}
	if n := len(h.fake.Calls()) - before; n != 0 {
		t.Errorf("calls sent for skipped rows: %d", n)
	}
	if !h.ready(StepReviewPendingCreate) {
		t.Error("row 21 is not ready although the pull request is")
	}
	skipped := 0
	for _, r := range h.s.Rows() {
		if r.Outcome == OutcomeNotRun && r.Reason == ReasonDependency {
			skipped++
		}
	}
	if skipped != 4 {
		t.Errorf("rows not run for a dependency = %d, want 4", skipped)
	}
}

// TestTargetIsPinned: every call names the E2E repository from the
// constants, and an answer that holds another repository never makes a call
// name it (condition 3).
func TestTargetIsPinned(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	h.fake.noise = `"owner": "someone", "repo": "elsewhere", "full_name": "someone/elsewhere", repo:someone/elsewhere`
	h.fake.add(&fakeItem{kind: KindPull, number: 77, title: m.title("fork"), headRepo: "someone/elsewhere"})
	h.openGate()
	ctx := context.Background()
	h.s.Sweep(ctx, nil)

	h2 := newHarness(t)
	h2.fake.noise = h.fake.noise
	runAllRows(t, h2)

	for _, f := range []*fakeGitHub{h.fake, h2.fake} {
		for i, c := range f.Calls() {
			if c.args["owner"] != Owner || c.args["repo"] != Repo {
				t.Errorf("call %d %s: owner/repo = %v/%v", i, c.tool, c.args["owner"], c.args["repo"])
			}
		}
	}
}

// TestArgsRefusesOtherArguments: the arguments of a call are the
// repository, the number of the item, the method, and only the extras of the
// row; nothing can replace the first three.
func TestArgsRefusesOtherArguments(t *testing.T) {
	pr := Item{KindPull, 1}
	for _, extra := range []map[string]any{
		{"owner": "someone"},
		{"repo": "elsewhere"},
		{pullNumberArg: 2},
		{"method": "merge"},
		{argQuery: "repo:someone/elsewhere"},
		{argTitle: "x"},
	} {
		if _, err := args(StepPullGetDiff, &pr, extra); !errors.Is(err, errBadArgs) {
			t.Errorf("args with %v = %v, want errBadArgs", extra, err)
		}
	}
	if _, err := args(StepPullGetDiff, nil, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("args without the item = %v, want errBadArgs", err)
	}
	if _, err := args(StepIssueGetComments, &pr, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("args of an issue step on a pull request = %v, want errBadArgs", err)
	}
	if _, err := args(StepReadSearchIssues, &pr, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("args of a search with an item = %v, want errBadArgs", err)
	}
	if _, err := args(StepSweepListPulls, nil, map[string]any{argBase: BaseBranch}); !errors.Is(err, errBadArgs) {
		t.Errorf("args of the sweep's list with a base = %v, want errBadArgs", err)
	}
	if _, err := args(numSteps, nil, nil); !errors.Is(err, errBadArgs) {
		t.Errorf("args of a step outside the table = %v, want errBadArgs", err)
	}
}
