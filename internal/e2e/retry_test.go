package e2e

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// countLine returns the value of the count line name of run.txt.
func (h *harness) countLine(name string) string {
	h.t.Helper()
	for _, l := range strings.Split(h.readFile(runFileName), "\n") {
		if v, ok := strings.CutPrefix(l, "count\t"+name+"\t"); ok {
			return v
		}
	}
	h.t.Fatalf("run.txt has no count %s", name)
	return ""
}

// TestSearchIssueWaitsForTheIndex: row 10 is sent again while the search does
// not show the new issue, within its bounds; it has one row, whose requests
// all count as calls and whose duration has the pauses.
func TestSearchIssueWaitsForTheIndex(t *testing.T) {
	for _, tt := range []struct {
		name string
		lag  int
		// slow is the time that each search takes.
		slow    time.Duration
		want    Outcome
		reason  string
		sent    int
		atLeast time.Duration
	}{
		{"at once", 0, 0, OutcomeOK, "-", 1, 0},
		{"the third time", 2, 0, OutcomeOK, "-", 3, 2 * searchPause},
		{"the last time", searchTries - 1, 0, OutcomeOK, "-", searchTries, (searchTries - 1) * searchPause},
		{"never", 1000, 0, OutcomeUnexpected, "no-match", searchTries, (searchTries - 1) * searchPause},
		{"never, slow answers", 1000, 25 * time.Second, OutcomeUnexpected, "no-match", 3, 95 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			v, err := h.s.CreateIssue(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			h.fake.searchLag = tt.lag
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool == "search_issues" {
					h.clock.advance(tt.slow)
				}
				return Reply{}, nil, false
			}
			before := len(h.fake.Calls())
			if o, err := h.s.SearchIssueByMarker(context.Background(), v, h.clock.pause); o != tt.want || err != nil {
				t.Errorf("SearchIssueByMarker = %v, %v; want %v", o, err, tt.want)
			}
			if n := len(h.fake.Calls()) - before; n != tt.sent {
				t.Errorf("searches = %d, want %d", n, tt.sent)
			}
			rows := rowsOf(h.s.Rows(), StepIssueSearch)
			if len(rows) != 1 || rows[0].Repeats != tt.sent-1 || rows[0].ReasonWord() != tt.reason {
				t.Fatalf("rows = %+v, want one with %d repeats and the reason %s", rows, tt.sent-1, tt.reason)
			}
			if d := rows[0].Duration; d < tt.atLeast || d > tt.atLeast+time.Second {
				t.Errorf("duration = %s, want %s and a little", d, tt.atLeast)
			}
			h.fake.override = nil
			h.s.RecoverAll(context.Background())
			calls := len(h.fake.Calls())
			if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
				t.Fatal(err)
			}
			if got := h.countLine("calls"); got != itoa(calls) {
				t.Errorf("count calls = %s, want the %d calls that went out", got, calls)
			}
		})
	}
}

// TestSearchIssueEndsEarly: an answer of another form, an error, or no answer
// is not searched again; a Ctrl-C or a stop of the run ends the wait, and the
// row is then not run, with no failure.
func TestSearchIssueEndsEarly(t *testing.T) {
	answer := func(r Reply, err error) func(fakeCall) (Reply, error, bool) {
		return func(c fakeCall) (Reply, error, bool) { return r, err, c.tool == "search_issues" }
	}
	for _, tt := range []struct {
		name     string
		override func(fakeCall) (Reply, error, bool)
		reason   string
		err      error
	}{
		{"not JSON", answer(text("no"), nil), "not-json", nil},
		{"incomplete results", answer(noHits(KindIssue, true), nil), "key-value:incomplete_results", nil},
		{"tool error", answer(Reply{IsError: true, Text: "x"}, nil), "tool-error", nil},
		{"no answer", answer(Reply{}, errors.New("eof")), "no-answer", errNoAnswer},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			v, err := h.s.CreateIssue(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			h.fake.override = tt.override
			o, err := h.s.SearchIssueByMarker(context.Background(), v, func(context.Context, time.Duration) bool {
				t.Error("the row waited")
				return false
			})
			rows := rowsOf(h.s.Rows(), StepIssueSearch)
			if o != OutcomeUnexpected || !errors.Is(err, tt.err) || len(rows) != 1 || rows[0].ReasonWord() != tt.reason {
				t.Errorf("= %v, %v, rows %+v; want unexpected (%s)", o, err, rows, tt.reason)
			}
		})
	}

	for _, stop := range []string{"cancel", "stop", "pause"} {
		t.Run("interrupted by "+stop, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			v, err := h.s.CreateIssue(ctx)
			if err != nil {
				t.Fatal(err)
			}
			h.fake.searchLag = 1000
			before := h.fake.count("search_issues", "")
			pauses := 0
			o, err := h.s.SearchIssueByMarker(ctx, v, func(context.Context, time.Duration) bool {
				if pauses++; pauses < 2 {
					return true
				}
				switch stop {
				case "cancel":
					cancel()
				case "stop":
					h.s.Stop()
				}
				return stop != "pause"
			})
			if o != OutcomeNotRun || !errors.Is(err, errSearchStopped) || h.fake.count("search_issues", "")-before != 2 {
				t.Errorf("= %v, %v after %d searches; want not run after 2", o, err, h.fake.count("search_issues", "")-before)
			}
			rows := rowsOf(h.s.Rows(), StepIssueSearch)
			if len(rows) != 1 || rows[0].Outcome != OutcomeNotRun || rows[0].Reason != ReasonStopped || rows[0].Repeats != 2 {
				t.Errorf("rows = %+v, want one not run (stopped) with its 2 searches", rows)
			}
		})
	}

	h := newHarness(t)
	h.start()
	if o, err := h.s.SearchIssueByMarker(context.Background(), nil, nil); o != OutcomeNotRun || !errors.Is(err, errBadArgs) {
		t.Errorf("without a pause: %v, %v; want errBadArgs", o, err)
	}
}

// TestToolErrorWords: the words of a tool error of each known form, and that
// a text next to one of them stays a tool-error. No status is read from a
// form that shows none, and none of them is a permission 403.
func TestToolErrorWords(t *testing.T) {
	const (
		create = "failed to create pull request"
		req    = create + ": POST https://api.github.com/repos/" + fullName + "/pulls: "
	)
	refused := func(m string) Reply { return graphQLReply(m, permissionMessage) }
	for _, tt := range []struct {
		name    string
		step    StepID
		reply   Reply
		outcome Outcome
		status  int
		word    string
	}{
		{"422", StepPullCreate, validationReply(create, "Validation Failed", "PullRequest.head (invalid)"), OutcomeUnexpected, StatusNone, "tool-error:validation"},
		{"422 with a message only", StepPullCreate, validationReply(create, "Validation Failed", dummyToken), OutcomeUnexpected, StatusNone, "tool-error:validation"},
		{"422 with another message", StepPullCreate, validationReply(create, refLike, "PullRequest.base (custom): "+dummyToken), OutcomeUnexpected, StatusNone, "tool-error:validation"},
		{"422 with nothing", StepPullCreate, validationReply(create, "GitHub API validation failed"), OutcomeUnexpected, StatusNone, "tool-error:validation"},
		{"a longer first line", StepPullCreate, validationReply(create, "Validation Failed for "+dummyToken), OutcomeUnexpected, StatusNone, "tool-error"},
		{"field errors", StepPullCreate, Reply{IsError: true, Text: req + "409 Conflict [{Resource:PullRequest Field:head Code:x Message:" + dummyToken + "\n}]"}, OutcomeUnexpected, 409, "tool-error:field-errors"},
		{"field errors of another repository", StepPullCreate, Reply{IsError: true, Text: strings.Replace(req, fullName, "someone/elsewhere", 1) + "409 Conflict [{Resource:x}]"}, OutcomeUnexpected, StatusNone, "tool-error"},
		{"403 with field errors", StepPullCreate, Reply{IsError: true, Text: req + "403 " + permissionMessage + " [{Resource:x}]"}, OutcomeUnexpected, 403, "tool-error:field-errors"},
		{"status form", StepPullCreate, Reply{IsError: true, Text: req + "500 Server Error []"}, OutcomeUnexpected, 500, "tool-error"},
		{"GraphQL refuses the labels", StepIssueGetLabels, refused("Failed to get issue labels"), OutcomeUnexpected, StatusNone, "tool-error:graphql-permission"},
		{"GraphQL refuses the submit", StepReviewSubmit, refused("failed to submit pull request review"), OutcomeUnexpected, StatusNone, "tool-error:graphql-permission"},
		{"the message of another tool", StepIssueGetLabels, refused(messageConvertToDraft), OutcomeUnexpected, StatusNone, "tool-error"},
		{"GraphQL without a message", StepReviewCreate, Reply{IsError: true, Text: permissionMessage}, OutcomeUnexpected, StatusNone, "tool-error"},
		{"draft", StepPullDraft, refused(messageConvertToDraft), OutcomeUnfixable403, StatusNone, "tool-error:graphql-permission"},
		{"draft, more text", StepPullDraft, graphQLReply(messageConvertToDraft, permissionMessage+" "+dummyToken), OutcomeUnexpected, StatusNone, "tool-error"},
		{"draft, another error", StepPullDraft, graphQLReply(messageConvertToDraft, dummyToken), OutcomeUnexpected, StatusNone, "tool-error"},
		{"ready for review", StepPullDraft, refused("Failed to mark pull request ready for review"), OutcomeUnexpected, StatusNone, "tool-error:graphql-permission"},
		{"the read before the draft", StepPullDraft, refused("Failed to find pull request"), OutcomeUnexpected, StatusNone, "tool-error:graphql-permission"},
		{"the same text on the title", StepPullUpdateTitleBody, refused(messageConvertToDraft), OutcomeUnexpected, StatusNone, "tool-error:graphql-permission"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, status := classify(tt.step, tt.reply, nil)
			f := replyFailure(tt.step, tt.reply, nil)
			if o != tt.outcome || status != tt.status || f.String() != tt.word {
				t.Errorf("= %v, %d, %s; want %v, %d, %s", o, status, f, tt.outcome, tt.status, tt.word)
			}
		})
	}
	// None of the forms is a clear refusal of a creation.
	for _, r := range []Reply{validationReply(create, "Validation Failed"), {Text: req + "403 " + permissionMessage + " [{Resource:x}]"}, refused("failed to create issue")} {
		if _, ok := readToolError(r.Text); ok {
			t.Error("a form with words of its own is read as the fixed form")
		}
	}
}

// TestDraftRefused: a refusal of GraphQL to make the pull request a draft is
// no failure and does not keep the second half from running; it counts as
// unfixable. The same refusal of another row is a failure.
func TestDraftRefused(t *testing.T) {
	h := newHarness(t)
	_, pv := h.createBoth()
	ctx := context.Background()
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "update_pull_request" && c.args[argDraft] == true {
			return graphQLReply(messageConvertToDraft, permissionMessage), nil, true
		}
		return Reply{}, nil, false
	}
	if o, err := h.s.SetPullDraft(ctx, pv, true); o != OutcomeUnfixable403 || err != nil {
		t.Errorf("draft = %v, %v; want unfixable-403", o, err)
	}
	if o, err := h.s.SetPullDraft(ctx, pv, false); o != OutcomeOK || err != nil {
		t.Errorf("ready = %v, %v; want ok", o, err)
	}
	h.s.RecoverAll(ctx)
	v, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal)
	if v != VerdictSuccess || err != nil {
		t.Errorf("Finish = %v, %v; want success", v, err)
	}
	if got := h.countLine("unfixable-403"); got != "1" {
		t.Errorf("count unfixable-403 = %s, want 1", got)
	}
	summary := h.readFile(summaryFileName)
	checkSummaryFields(t, summary)
	if !strings.Contains(summary, "15\tupdate_pull_request\tdraft\ttest\tunfixable-403\tnone\t") || !strings.Contains(summary, "\ttool-error:graphql-permission\n") {
		t.Errorf("summary.tsv has no row of the refusal")
	}
}

// TestCreateRefusedWithValidation: the 422 of a creation has its word, and
// does not make it "not created": without an item of the marker, the creation
// stays unresolved.
func TestCreateRefusedWithValidation(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		return validationReply("failed to create pull request", "Validation Failed", dummyToken), nil, c.tool == "create_pull_request"
	}
	if v, err := h.s.CreatePull(context.Background()); v != nil || err == nil {
		t.Fatalf("CreatePull = %v, %v; want an error", v, err)
	}
	rows := rowsOf(h.s.Rows(), StepPullCreate)
	if len(rows) != 1 || rows[0].ReasonWord() != "tool-error:validation" {
		t.Errorf("rows = %+v, want tool-error:validation", rows)
	}
	if run := h.readFile(runFileName); !strings.Contains(run, "\ncreating\tpr\n") || strings.Contains(run, lineNotCreated) || strings.Contains(run, dummyToken) {
		t.Errorf("the record does not leave the creation unresolved:\n%s", run)
	}
}

// TestExtraFailureWords: the words of a failed check are read back as they
// are written, only on a failed check, and no other string is written.
func TestExtraFailureWords(t *testing.T) {
	all := []ExtraFailure{ExtraKillFailed, ExtraHubNotEnded, ExtraNoAnswer, ExtraSameHub, ExtraNotOneHub, ExtraAnsweredError("", "")}
	for _, r := range relayReasons {
		all = append(all, ExtraAnsweredError(r, ""))
		for _, c := range hubCodes {
			all = append(all, ExtraAnsweredError(r, c))
		}
	}
	seen := map[string]bool{}
	for _, f := range all {
		w := f.String()
		if got, ok := parseExtraFailure(w); !ok || got != f || seen[w] {
			t.Errorf("%s: read back as %v, %v (seen before %v)", w, got, ok, seen[w])
		}
		seen[w] = true
		if !parseExtraLine([]string{lineExtra, "kill-upstream", "failed", w}, map[Extra]bool{}) {
			t.Errorf("%s: the line is refused", w)
		}
		for _, r := range []string{"passed", "not-run"} {
			if parseExtraLine([]string{lineExtra, "kill-upstream", r, w}, map[Extra]bool{}) {
				t.Errorf("%s: taken on a check that is %s", w, r)
			}
		}
	}
	if got := ExtraAnsweredError(dummyToken, refLike).String(); got != "answered-error:other" {
		t.Errorf("an unknown reason = %q", got)
	}
	if got := ExtraAnsweredError("hub_error", dummyToken).String(); got != "answered-error:hub_error" {
		t.Errorf("an unknown code = %q", got)
	}
	for _, s := range []string{"", "-", "unknown", "answered-error", "answered-error:", "answered-error:x", "answered-error:hub_error:", "answered-error:hub_error:x",
		"answered-error:other:not_found", "no-answer:", "no-answer:hub_error", dummyToken} {
		if _, ok := parseExtraFailure(s); ok {
			t.Errorf("%q is taken as a failure", s)
		}
	}
	h := newHarness(t)
	h.start()
	for _, tt := range []struct {
		r ExtraResult
		f ExtraFailure
	}{{ExtraFailed, ExtraFailure{}}, {ExtraPassed, ExtraNoAnswer}, {ExtraNotRun, ExtraNoAnswer}} {
		if err := h.s.RecordExtra(ExtraWaitIdle, tt.r, tt.f); !errors.Is(err, errBadArgs) {
			t.Errorf("RecordExtra(%s, %s) = %v, want errBadArgs", tt.r, tt.f, err)
		}
	}
	if err := h.s.RecordExtra(ExtraWaitIdle, ExtraFailed, ExtraAnsweredError("hub_error", "shutting_down")); err != nil {
		t.Fatal(err)
	}
	if run := h.readFile(runFileName); !strings.HasSuffix(run, "\nextra\twait-idle\tfailed\tanswered-error:hub_error:shutting_down\n") {
		t.Errorf("run.txt:\n%s", run)
	}
}
