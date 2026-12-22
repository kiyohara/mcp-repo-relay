package e2e

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The answers of these tests are written by hand from the source of
// github-mcp-server v2.3.0 and go-github v92 (answers.go names the
// functions), with fields that no reader reads, and not made by the fake: a
// wrong form that the fake and a reader share would pass without them.

// answerCase is one answer of a reader: want is the reason of its failure,
// and "" when it must be read.
type answerCase struct {
	name string
	text string
	want string
}

// checkAnswers runs read on every case; read returns whether the value that
// it read is the expected one.
func checkAnswers(t *testing.T, cases []answerCase, read func(name, text string) (bool, error)) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := read(tt.name, tt.text)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("not read: %v", err)
			case tt.want == "" && !ok:
				t.Error("read as another value")
			case tt.want != "" && err == nil:
				t.Errorf("read, want the failure %s", tt.want)
			case tt.want != "":
				if got := failureOf(err).String(); got != tt.want {
					t.Errorf("failure %s, want %s", got, tt.want)
				}
			}
		})
	}
}

func TestReadJobs(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"one job", `{"jobs":{"total_count":1,"jobs":[{"id":31,"run_id":21,"status":"completed","conclusion":"success","name":"echo"}]}}`, ""},
		{"none", `{"jobs":{"total_count":0,"jobs":[]}}`, ""},
		{"the flat form", `{"jobs":[{"id":31}]}`, "key-type:jobs:array"},
		{"the flat form of the API", `{"total_count":1,"jobs":[{"id":31}]}`, "key-type:jobs:array"},
		{"no inner list", `{"jobs":{"total_count":0}}`, "key-missing:jobs"},
		{"inner null", `{"jobs":{"total_count":0,"jobs":null}}`, "key-type:jobs:null"},
		{"a count without jobs", `{"jobs":{"total_count":1,"jobs":[]}}`, "count-mismatch"},
		{"a job without a count", `{"jobs":{"total_count":0,"jobs":[{"id":31}]}}`, "count-mismatch"},
		{"no count", `{"jobs":{"jobs":[]}}`, "key-missing:total_count"},
		{"id as text", `{"jobs":{"total_count":1,"jobs":[{"id":"31"}]}}`, "key-type:id:string"},
		{"not an object in the list", `{"jobs":{"total_count":1,"jobs":[31]}}`, "item-unreadable"},
	}, func(name, text string) (bool, error) {
		ids, err := readJobs(text)
		return slices.Equal(ids, map[string][]int64{"one job": {31}}[name]), err
	})
}

func TestReadArtifacts(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"none", `{"total_count":0}`, ""},
		{"one", `{"total_count":1,"artifacts":[{"id":41,"name":"logs","size_in_bytes":3}]}`, ""},
		{"an empty list", `{"artifacts":[]}`, "key-value:artifacts"},
		{"null", `{"total_count":0,"artifacts":null}`, "key-type:artifacts:null"},
		{"dropped with a count", `{"total_count":2}`, "count-mismatch"},
		{"dropped with a count of text", `{"total_count":"0"}`, "count-mismatch"},
		{"dropped with the count null", `{"total_count":null}`, "count-mismatch"},
		{"dropped without a count", `{}`, "key-missing:artifacts"},
	}, func(name, text string) (bool, error) {
		ids, err := readArtifacts(text)
		return slices.Equal(ids, map[string][]int64{"one": {41}}[name]), err
	})
}

func TestReadWorkflows(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"one", `{"total_count":1,"workflows":[{"id":11,"node_id":"W_x","name":"e2e-ci","path":".github/workflows/e2e-ci.yml","state":"active"}]}`, ""},
		{"none", `{"total_count":0}`, ""},
		{"an empty list", `{"total_count":0,"workflows":[]}`, "key-value:workflows"},
		{"a list only", `[{"id":11}]`, "not-object"},
		{"no path", `{"total_count":1,"workflows":[{"id":11}]}`, "key-missing:path"},
	}, func(name, text string) (bool, error) {
		w, err := readWorkflows(text)
		return slices.Equal(w, map[string][]Workflow{"one": {{ID: 11, E2ECI: true}}}[name]), err
	})
	checkAnswers(t, []answerCase{
		{"one", `{"total_count":2,"workflow_runs":[{"id":21,"name":"e2e-ci","status":"completed","conclusion":"success"}]}`, ""},
		{"none", `{"total_count":0,"workflow_runs":[]}`, ""},
		{"dropped", `{"total_count":0}`, "key-missing:workflow_runs"},
		{"a count without runs", `{"total_count":2,"workflow_runs":[]}`, "count-mismatch"},
	}, func(name, text string) (bool, error) {
		r, err := readWorkflowRuns(text)
		return slices.Equal(r, map[string][]WorkflowRun{"one": {{ID: 21, Completed: true}}}[name]), err
	})
}

// TestReadSearch: the two searches drop, or keep, an empty list.
func TestReadSearch(t *testing.T) {
	one := `{"total_count":1,"incomplete_results":false,"items":[{"id":9,"number":7,"title":"x","state":"open","labels":[{"name":"e2e"}]}]}`
	for k, cases := range map[Kind][]answerCase{
		KindPull: {
			{"one", one, ""},
			{"none", `{"total_count":0,"incomplete_results":false}`, ""},
			{"an empty list", `{"total_count":0,"incomplete_results":false,"items":[]}`, "key-value:items"},
			{"null", `{"total_count":0,"incomplete_results":false,"items":null}`, "key-type:items:null"},
			{"dropped with a count", `{"total_count":3,"incomplete_results":false}`, "count-mismatch"},
			{"incomplete", `{"total_count":0,"incomplete_results":true}`, "key-value:incomplete_results"},
			{"no incomplete_results", `{"total_count":0}`, "key-missing:incomplete_results"},
		},
		KindIssue: {
			{"one", one, ""},
			{"none", `{"total_count":0,"incomplete_results":false,"items":[]}`, ""},
			{"dropped", `{"total_count":0,"incomplete_results":false}`, "key-missing:items"},
			{"a part", `{"total_count":2,"incomplete_results":false,"items":[{"number":7,"title":"x"}]}`, "count-mismatch"},
			{"text", `no issue`, "not-json"},
		},
	} {
		checkAnswers(t, cases, func(name, text string) (bool, error) {
			hits, err := readSearch(k, text)
			return slices.Equal(hits, map[string][]searchHit{"one": {{number: 7, title: "x"}}}[name]), err
		})
	}
}

// TestReadItemForms: the get of an issue and of a pull request, with the
// labels as names, dropped when there is none.
func TestReadItemForms(t *testing.T) {
	issue := Item{Kind: KindIssue, Number: 7}
	head := `{"number":7,"title":"x","body":"b","state":"open","html_url":"` + htmlURL(issue) + `","user":{"login":"u"}`
	checkAnswers(t, []answerCase{
		{"labeled", head + `,"labels":["bug","e2e"]}`, ""},
		{"no labels", head + `}`, ""},
		{"label objects", head + `,"labels":[{"name":"e2e"}]}`, "item-unreadable"},
		{"labels null", head + `,"labels":null}`, "key-type:labels:null"},
		{"an empty list of labels", head + `,"labels":[]}`, "key-value:labels"},
		{"state of GraphQL", strings.Replace(head, `"open"`, `"OPEN"`, 1) + `}`, "key-value:state"},
		{"another number", strings.Replace(head, `"number":7`, `"number":8`, 1) + `}`, "key-value:number"},
	}, func(name, text string) (bool, error) {
		v, err := readItem(issue, text)
		return v == itemView{title: "x", labeled: name == "labeled"}, err
	})

	pull := Item{Kind: KindPull, Number: 8}
	form := func(headRef, headRepo string) string {
		return `{"number":8,"title":"x","state":"closed","draft":false,"merged":false,"html_url":"` + htmlURL(pull) + `","labels":["e2e"],` +
			`"head":{"ref":"` + headRef + `","sha":"0123abc","repo":{"full_name":"` + headRepo + `"}},"base":{"ref":"` + BaseBranch + `","sha":"0123abd","repo":{"full_name":"` + fullName + `"}}}`
	}
	checkAnswers(t, []answerCase{
		{"pull request", form(HeadBranch, fullName), ""},
		{"a fork", form(HeadBranch, "someone/elsewhere"), "key-value:full_name"},
		{"another head", form("other", fullName), "key-value:ref"},
	}, func(_, text string) (bool, error) {
		v, err := readItem(pull, text)
		return v == itemView{title: "x", closed: true, labeled: true}, err
	})
}

func TestReadPullListForms(t *testing.T) {
	pr := func(labels string) string {
		return `[{"number":8,"title":"x","state":"open","head":{"ref":"h","sha":"0123abc"}` + labels + `}]`
	}
	checkAnswers(t, []answerCase{
		{"none", `[]`, ""},
		{"labeled", pr(`,"labels":["e2e"]`), ""},
		{"no labels", pr(``), ""},
		{"label objects", pr(`,"labels":[{"name":"e2e"}]`), "item-unreadable"},
		{"an empty list of labels", pr(`,"labels":[]`), "key-value:labels"},
		{"an object", `{"pull_requests":[]}`, "not-array"},
	}, func(name, text string) (bool, error) {
		l, err := readPullList(text)
		want := []listedPull{{number: 8, title: "x", headRef: "h", labeled: name == "labeled"}}
		if name == "none" {
			want = nil
		}
		return slices.Equal(l, want), err
	})
}

// TestReadCreatedForms: the number is read from the url only; the id is
// another number.
func TestReadCreatedForms(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"issue", `{"id":"3000000001","url":"` + htmlBase + `issues/7"}`, ""},
		{"html_url", `{"id":"3000000001","html_url":"` + htmlBase + `issues/7"}`, "key-missing:url"},
		{"a pull request", `{"id":"3000000001","url":"` + htmlBase + `pull/7"}`, "key-value:url"},
		{"another repository", `{"id":"1","url":"https://github.com/someone/elsewhere/issues/7"}`, "key-value:url"},
		{"an anchor", `{"id":"1","url":"` + htmlBase + `issues/7#x"}`, "key-value:url"},
		{"text", `issue created`, "not-json"},
	}, func(_, text string) (bool, error) {
		n, err := readCreated(KindIssue, text)
		return n == 7, err
	})
	checkAnswers(t, []answerCase{
		{"pull request", `{"id":"3000000001","url":"` + htmlBase + `pull/8"}`, ""},
		{"html_url", `{"id":"3000000001","html_url":"` + htmlBase + `pull/8"}`, "key-missing:url"},
		{"an issue", `{"id":"3000000001","url":"` + htmlBase + `issues/8"}`, "key-value:url"},
		{"the path of the API", `{"id":"3000000001","url":"` + htmlBase + `pulls/8"}`, "key-value:url"},
		{"another repository", `{"id":"1","url":"https://github.com/someone/elsewhere/pull/8"}`, "key-value:url"},
		{"a tab of the page", `{"id":"1","url":"` + htmlBase + `pull/8/files"}`, "key-value:url"},
		{"a leading zero", `{"id":"1","url":"` + htmlBase + `pull/08"}`, "key-value:url"},
	}, func(_, text string) (bool, error) {
		n, err := readCreated(KindPull, text)
		return n == 8, err
	})
}

func TestReadIssueListForms(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"none", `{"issues":[],"totalCount":0,"pageInfo":{"hasNextPage":false,"hasPreviousPage":false,"startCursor":"","endCursor":""}}`, ""},
		{"a list only", `[]`, "not-object"},
		{"no cursor", `{"issues":[],"totalCount":1,"pageInfo":{"hasNextPage":true,"endCursor":""}}`, "key-value:endCursor"},
		{"no count", `{"issues":[],"pageInfo":{"hasNextPage":false}}`, "key-missing:totalCount"},
	}, func(_, text string) (bool, error) {
		p, err := readIssueList(text)
		return len(p.numbers) == 0 && p.total == 0 && p.next == "" && !p.more, err
	})
}

func TestReadReviewPageForms(t *testing.T) {
	checkAnswers(t, []answerCase{
		{"two", `[{"id":1,"state":"COMMENTED","body":"b","html_url":"u"},{"id":2,"state":"PENDING","html_url":"u"}]`, ""},
		{"null", `null`, "not-array"},
		{"no state", `[{"id":1}]`, "key-missing:state"},
		{"an unknown state", `[{"state":"DRAFT"}]`, "key-value:state"},
	}, func(_, text string) (bool, error) {
		n, pending, err := readReviewPage(text)
		return n == 2 && pending == 1, err
	})
}

// TestReadReviewCommentID: the comment is below its thread, and its number is
// only in the anchor of its URL.
func TestReadReviewCommentID(t *testing.T) {
	it := Item{Kind: KindPull, Number: 8}
	const body = "the comment"
	// answer is an answer with one thread of comments, whose counts and page
	// info are given.
	answer := func(inThread, threads int, more bool, comments ...string) string {
		return `{"review_threads":[{"id":"PRRT_x","is_resolved":false,"is_outdated":false,"is_collapsed":false,"comments":[` + strings.Join(comments, ",") + `],"total_count":` + itoa(inThread) +
			`}],"totalCount":` + itoa(threads) + `,"pageInfo":{"hasNextPage":` + strconv.FormatBool(more) + `,"hasPreviousPage":false}}`
	}
	thread := func(comments ...string) string { return answer(len(comments), 1, false, comments...) }
	comment := func(b, url string) string {
		return `{"body":"` + b + `","path":"fixture.txt","line":1,"author":"u","html_url":"` + url + `"}`
	}
	good := comment(body, htmlURL(it)+"#discussion_r5001")
	checkAnswers(t, []answerCase{
		{"one", thread(good), ""},
		{"among others", thread(comment("other", "u"), good, `{"path":"fixture.txt","html_url":"u"}`), ""},
		{"none", `{"review_threads":[],"totalCount":0,"pageInfo":{"hasNextPage":false}}`, "no-match"},
		{"two", thread(good, good), "no-match"},
		{"more pages", answer(1, 2, true, good), "key-value:hasNextPage"},
		{"more threads", answer(1, 2, false, good), "count-mismatch"},
		{"more comments in the thread", answer(101, 1, false, good), "count-mismatch"},
		{"no page info", `{"review_threads":[],"totalCount":0}`, "key-missing:pageInfo"},
		{"a list of comments", `[{"id":5001,"body":"` + body + `"}]`, "not-object"},
		{"comments at the top", `{"comments":[{"id":5001,"body":"` + body + `"}],"totalCount":1,"pageInfo":{"hasNextPage":false}}`, "key-missing:review_threads"},
		{"another pull request", thread(comment(body, htmlBase+"pull/9#discussion_r5001")), "key-value:html_url"},
		{"another anchor", thread(comment(body, htmlURL(it)+"/files#r5001")), "key-value:html_url"},
		{"no number", thread(comment(body, htmlURL(it)+"#discussion_r")), "key-value:html_url"},
		{"a number and more", thread(comment(body, htmlURL(it)+"#discussion_r5001x")), "key-value:html_url"},
	}, func(_, text string) (bool, error) {
		id, err := readReviewCommentID(it, text, body)
		return id == 5001, err
	})
}

// TestAnswerFailureWords: every kind has a word of its own, and what is not a
// constant of the package is never written.
func TestAnswerFailureWords(t *testing.T) {
	seen := map[string]bool{}
	for k := failNoAnswer; k <= failUnreadable; k++ {
		w := AnswerFailure{kind: k}.String()
		if w == "unknown" || w == "-" || seen[w] {
			t.Errorf("kind %d has the word %q", k, w)
		}
		seen[w] = true
	}
	for _, f := range []AnswerFailure{
		{kind: failKeyMissing, field: dummyToken},
		{kind: failKeyValue, field: refLike},
		{kind: failKeyType, field: dummyToken, jsonType: refLike},
		{kind: failNotJSON, field: dummyToken, jsonType: refLike},
		{kind: failUnreadable + 1, field: dummyToken},
	} {
		for _, s := range []string{f.String(), f.Error()} {
			if strings.Contains(s, dummyToken) || strings.Contains(s, refLike) {
				t.Errorf("kind %d writes a string that is not a constant", f.kind)
			}
		}
	}
	if got := (AnswerFailure{}).String(); got != "-" {
		t.Errorf("the zero value = %q, want -", got)
	}
}

// TestUnexpectedRowsHaveReasons: the rows of the read-only stage tell in
// fixed words why an answer was not taken, and nothing of the answer.
func TestUnexpectedRowsHaveReasons(t *testing.T) {
	h := newHarness(t)
	h.start()
	ctx := context.Background()
	answers := map[string]string{
		"list_pull_requests":   `{"` + dummyToken + `":1}`,
		"search_pull_requests": `{"total_count":1,"incomplete_results":false,"items":[{"number":7,"title":"` + dummyToken + `"}]}`,
		"search_issues":        `{"total_count":0,"incomplete_results":false,"items":"` + dummyToken + `"}`,
	}
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		a, ok := answers[c.tool]
		return text(a), nil, ok
	}
	for _, f := range []func(context.Context) (Outcome, error){h.s.ListPulls, h.s.SearchPullsNoHit, h.s.SearchIssuesNoHit} {
		if o, err := f(ctx); o != OutcomeUnexpected || err != nil {
			t.Errorf("outcome %v, %v; want unexpected", o, err)
		}
	}
	for st, want := range map[StepID]string{
		StepReadListPulls:    "not-array",
		StepReadSearchPulls:  "no-match",
		StepReadSearchIssues: "key-type:items:string",
	} {
		rows := rowsOf(h.s.Rows(), st)
		if len(rows) != 1 || rows[0].Failure.String() != want {
			t.Errorf("rows of %s = %+v, want one with %s", st.Tool(), rows, want)
			continue
		}
		if line := summaryLine(rows[0]); !strings.HasSuffix(line, "\t"+want+"\n") || strings.Contains(line, dummyToken) {
			t.Errorf("the line of %s does not end with %s", st.Tool(), want)
		}
	}
}

// TestSearchIssueByMarkerNeedsBoth: row 10 passes on the number of the issue
// with the marker of the run at the start of its title, and not on one of them
// alone.
func TestSearchIssueByMarkerNeedsBoth(t *testing.T) {
	h := newHarness(t)
	m := h.start()
	v, err := h.s.CreateIssue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := v.Item().Number
	for _, tt := range []struct {
		name   string
		number int
		title  string
		want   Outcome
	}{
		{"both", n, m.title(issueTitle), OutcomeOK},
		{"another number", n + 1, m.title(issueTitle), OutcomeUnexpected},
		{"another marker", n, testMarker(t, 1).title(issueTitle), OutcomeUnexpected},
		{"the marker not at the start", n, "x " + m.title(issueTitle), OutcomeUnexpected},
	} {
		h.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool != "search_issues" {
				return Reply{}, nil, false
			}
			return h.fake.ok(map[string]any{"total_count": 1, "incomplete_results": false, "items": []map[string]any{{"number": tt.number, "title": tt.title}}}), nil, true
		}
		if o, err := h.s.SearchIssueByMarker(context.Background(), v, h.clock.pause); o != tt.want || err != nil {
			t.Errorf("%s: %v, %v; want %v", tt.name, o, err, tt.want)
		}
	}
}

// TestNoHitWithOlderIssues: the read-only stage passes with an issue of an
// earlier run, and does not with one, even without a label, that has the
// marker of this run already: nothing of the run may be there before it
// creates anything.
func TestNoHitWithOlderIssues(t *testing.T) {
	h := newHarness(t)
	m := h.start()
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: testMarker(t, 1).title(issueTitle), closed: true, labels: []string{Label}})
	if o, err := h.s.SearchIssuesNoHit(context.Background()); o != OutcomeOK || err != nil {
		t.Errorf("with an issue of an earlier run: %v, %v; want ok", o, err)
	}
	h.fake.add(&fakeItem{kind: KindIssue, number: 6, title: m.title("made before")})
	if o, err := h.s.SearchIssuesNoHit(context.Background()); o != OutcomeUnexpected || err != nil {
		t.Errorf("with an issue that has the marker of this run: %v, %v; want unexpected", o, err)
	}
}

// TestSearchIssuesNoHitIsSemantic: search_issues may show issues of earlier
// runs for the phrase of this run; only a title with the phrase is a hit.
func TestSearchIssuesNoHitIsSemantic(t *testing.T) {
	h := newHarness(t)
	m := h.start()
	title := testMarker(t, 1).title(issueTitle)
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool != "search_issues" && c.tool != "search_pull_requests" {
			return Reply{}, nil, false
		}
		return h.fake.ok(map[string]any{"total_count": 1, "incomplete_results": false, "items": []map[string]any{{"number": 7, "title": title}}}), nil, true
	}
	ctx := context.Background()
	if o, err := h.s.SearchIssuesNoHit(ctx); o != OutcomeOK || err != nil {
		t.Errorf("an issue of another run: %v, %v; want ok", o, err)
	}
	if o, err := h.s.SearchPullsNoHit(ctx); o != OutcomeUnexpected || err != nil {
		t.Errorf("a pull request of another run: %v, %v; want unexpected", o, err)
	}
	title = m.title(noHitSuffix)
	if o, err := h.s.SearchIssuesNoHit(ctx); o != OutcomeUnexpected || err != nil {
		t.Errorf("an issue with the phrase: %v, %v; want unexpected", o, err)
	}
}
