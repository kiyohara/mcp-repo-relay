package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// This file holds the fake GitHub of the tests: a Caller that answers the
// tools of the table from a small in-memory repository, records every call
// in order, and lets a test change any answer. It sends nothing anywhere.
//
// The forms of its answers are those of the source of v2.3.0, where the
// harness reads them (answers.go names the sources; answers_test.go checks the
// readers on whole answers of that form): the empty lists that the server
// drops are dropped, and the answers that are a fixed text are one. The
// answers that no reader reads are placeholders. It honors the paging
// (page and perPage, after), the base and the labels of the lists, and the
// updates of a title, a body, a draft, a state and the labels.

// dummyToken is a token-shaped word that the tests put into answers and
// errors, to see that it never reaches a record or a returned error
// (CLAUDE.md: a dummy token starts with github_pat_dummy).
const dummyToken = "github_pat_dummy_e2e_record_probe"

// refLike is a reference-shaped string that the tests put into answers and
// errors for the same reason.
const refLike = "op://Secret Vault/Hidden Item/credential"

// writeTools are the tools that change something on GitHub. The tests keep
// this list on their own, apart from the table of steps.go, so that a wrong
// flag in the table does not hide a write.
var writeTools = []string{
	"issue_write",
	"create_pull_request",
	"update_pull_request",
	"pull_request_review_write",
	"add_issue_comment",
	"add_comment_to_pending_review",
	"add_reply_to_pull_request_comment",
	"merge_pull_request",
}

// fakeComment is a review comment.
type fakeComment struct {
	id   int64
	body string
}

// fakeItem is an issue or a pull request of the fake repository.
type fakeItem struct {
	kind   Kind
	number int
	title  string
	body   string
	closed bool
	draft  bool
	labels []string
	// reviews are the states of the reviews that are not pending; pending
	// is the number of pending reviews (listed after them).
	reviews  []string
	pending  int
	comments []fakeComment

	// For a pull request: the head and the base (defaults: the E2E
	// repository, HeadBranch and BaseBranch).
	headRepo, headRef, baseRepo, baseRef string
	// htmlURL replaces the html_url of the answers ("" for the right one);
	// noHTML drops it.
	htmlURL string
	noHTML  bool
}

// fakeCall is one call that the fake received.
type fakeCall struct {
	tool string
	args map[string]any
}

func (c fakeCall) method() string { m, _ := c.args["method"].(string); return m }

// fakeGitHub is the fake.
type fakeGitHub struct {
	mu        sync.Mutex
	items     map[Item]*fakeItem
	next      int
	commentID int64
	calls     []fakeCall

	// override, when set, may answer a call instead of the fake: it returns
	// handled=true to use its answer. It runs without f.mu held.
	override func(c fakeCall) (r Reply, err error, handled bool)
	// noise is added to every answer that is an object (a field of its
	// own), and to the bodies.
	noise string
	// searchLag is the number of searches of issues that do not show the
	// issues with the phrase of the query, as a search index that is behind.
	searchLag int
}

func newFake() *fakeGitHub {
	return &fakeGitHub{items: map[Item]*fakeItem{}, next: 100, commentID: 5000}
}

// add puts an item into the fake repository and returns it.
func (f *fakeGitHub) add(it *fakeItem) *fakeItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it.kind == KindPull {
		if it.headRepo == "" {
			it.headRepo = fullName
		}
		if it.headRef == "" {
			it.headRef = HeadBranch
		}
		if it.baseRepo == "" {
			it.baseRepo = fullName
		}
		if it.baseRef == "" {
			it.baseRef = BaseBranch
		}
	}
	f.items[Item{Kind: it.kind, Number: it.number}] = it
	return it
}

// item returns the item of the fake repository.
func (f *fakeGitHub) item(k Kind, n int) *fakeItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items[Item{Kind: k, Number: n}]
}

// Calls returns a copy of the calls so far.
func (f *fakeGitHub) Calls() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// writes returns the calls to a tool of writeTools other than
// merge_pull_request.
func (f *fakeGitHub) writes() []fakeCall {
	var out []fakeCall
	for _, c := range f.Calls() {
		if slices.Contains(writeTools, c.tool) && c.tool != "merge_pull_request" {
			out = append(out, c)
		}
	}
	return out
}

// count returns the number of calls of tool (and method, when not "").
func (f *fakeGitHub) count(tool, method string) int {
	n := 0
	for _, c := range f.Calls() {
		if c.tool == tool && (method == "" || c.method() == method) {
			n++
		}
	}
	return n
}

// CallTool answers one call.
func (f *fakeGitHub) CallTool(_ context.Context, name string, args map[string]any) (Reply, error) {
	c := fakeCall{tool: name, args: cloneArgs(args)}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	override := f.override
	f.mu.Unlock()
	if override != nil {
		if r, err, ok := override(c); ok {
			return r, err
		}
	}
	return f.answerLocked(c)
}

// answerLocked answers c as the fake would, taking f.mu.
func (f *fakeGitHub) answerLocked(c fakeCall) (Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.answer(c)
}

// cloneArgs copies the arguments (the session may not change them after).
func cloneArgs(a map[string]any) map[string]any {
	out := make(map[string]any, len(a))
	for k, v := range a {
		out[k] = v
	}
	return out
}

// ghError returns a tool error of the fixed form of answers.go: the message
// of the tool, the request, the status and the message of GitHub. The HTTP
// method of the request follows the verb, as the requests of GitHub do: POST
// for create, add and submit, PATCH for update, DELETE for delete, PUT for
// merge, GET for the others.
func ghError(verb, path string, status int, message string) Reply {
	method := "GET"
	switch strings.SplitN(verb, " ", 2)[0] {
	case "create", "add", "submit":
		method = "POST"
	case "update":
		method = "PATCH"
	case "delete":
		method = "DELETE"
	case "merge":
		method = "PUT"
	}
	return httpError(method, verb, path, status, message)
}

// httpError is ghError with the HTTP method given.
func httpError(method, verb, path string, status int, message string) Reply {
	return Reply{HasResult: true, IsError: true, Text: "failed to " + verb + ": " + method + " https://api.github.com/repos/" + fullName + path + ": " + strconv.Itoa(status) + " " + message + " []"}
}

// unknownCall is the answer of the fake to a tool or a method that the table
// does not call: an error, so that a call that the fake does not model never
// passes as a success.
var unknownCall = Reply{IsError: true, Text: "the fake does not know this call"}

// knownCall reports whether c is a tool of the table, with a method of the
// table when the tool takes one.
func knownCall(c fakeCall) bool {
	if c.tool == "merge_pull_request" {
		return true
	}
	if !slices.Contains(allowedTools, c.tool) {
		return false
	}
	methods := calledMethods()[c.tool]
	m, has := c.args["method"]
	if !has {
		return len(methods) == 0
	}
	s, ok := m.(string)
	return ok && slices.Contains(methods, s)
}

// notFound is the 404 of path.
func notFound(path string) Reply { return ghError("get resource", path, 404, notFoundMessage) }

// noIssue is the error of get_labels on a number that is not an issue, a pull
// request included: GraphQL finds no issue, and the error names no request.
var noIssue = Reply{HasResult: true, IsError: true, Text: "Failed to get issue labels: Could not resolve to an Issue"}

// text is an answer that is a fixed text, not JSON.
func text(s string) Reply { return Reply{HasResult: true, Text: s} }

// noHits is the answer of the search of the kind k that finds nothing: only
// search_issues has an empty list.
func noHits(k Kind, incomplete bool) Reply {
	items := ""
	if k == KindIssue {
		items = `,"items":[]`
	}
	return text(`{"total_count":0,"incomplete_results":` + strconv.FormatBool(incomplete) + items + `}`)
}

// minimal is the answer of a creation or an update: the id of the object and
// the html_url of it.
func (f *fakeGitHub) minimal(url string) Reply {
	return f.ok(map[string]any{"id": "3000000001", "url": url})
}

func (f *fakeGitHub) ok(v any) Reply {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return Reply{HasResult: true, Text: string(b)}
}

// number reads a number argument.
func number(a map[string]any, key string) int {
	switch n := a[key].(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// page returns the elements of list on the page of the arguments (page from
// 1, perPage; defaults 1 and 30).
func page[T any](a map[string]any, list []T) []T {
	p, per := number(a, argPage), number(a, argPerPage)
	if p <= 0 {
		p = 1
	}
	if per <= 0 {
		per = 30
	}
	start := (p - 1) * per
	if start >= len(list) {
		return []T{}
	}
	return list[start:min(start+per, len(list))]
}

func (f *fakeGitHub) answer(c fakeCall) (Reply, error) {
	if c.args["owner"] != Owner || c.args["repo"] != Repo {
		return Reply{IsError: true, Text: "the fake has no other repository"}, nil
	}
	if !knownCall(c) {
		return unknownCall, nil
	}
	switch c.tool {
	case "merge_pull_request":
		return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}}, nil
	case "list_issues":
		// The state and the labels of the arguments filter the list, as
		// on GitHub: without them, every issue is listed.
		var all []map[string]any
		openOnly := c.args[argState] == issueStateOpen
		want := strs(c.args[argLabels])
		for _, it := range f.sorted(KindIssue) {
			if openOnly && it.closed {
				continue
			}
			if !containsAll(it.labels, want) {
				continue
			}
			all = append(all, map[string]any{"number": it.number, "title": it.title})
		}
		start := 0
		if after, ok := c.args[argAfter].(string); ok {
			n, err := strconv.Atoi(strings.TrimPrefix(after, "c"))
			if err != nil {
				return Reply{IsError: true, Text: "bad cursor"}, nil
			}
			start = n
		}
		per := number(c.args, argPerPage)
		if per <= 0 {
			per = 30
		}
		end := min(start+per, len(all))
		list := []map[string]any{}
		if start < len(all) {
			list = all[start:end]
		}
		more := end < len(all)
		cursor := ""
		if more {
			cursor = "c" + strconv.Itoa(end)
		}
		return f.ok(map[string]any{"issues": list, "totalCount": len(all), "pageInfo": map[string]any{"hasNextPage": more, "hasPreviousPage": start > 0, "startCursor": "", "endCursor": cursor}, "noise": f.noise}), nil
	case "list_pull_requests":
		var all []map[string]any
		base, hasBase := c.args[argBase].(string)
		openOnly := c.args[argState] == pullStateOpen
		for _, it := range f.sorted(KindPull) {
			if (!openOnly || !it.closed) && (!hasBase || it.baseRef == base) {
				all = append(all, f.pullJSON(it))
			}
		}
		return f.ok(page(c.args, all)), nil
	case "search_issues", "search_pull_requests":
		k := KindIssue
		if c.tool == "search_pull_requests" {
			k = KindPull
		}
		// Like GitHub, the fake finds this repository's items only with
		// its repo: qualifier, and the kind of the is: qualifier, so a
		// query without them finds none of them. total_count counts every
		// hit; items are the page of the arguments.
		q, _ := c.args[argQuery].(string)
		phrase := quoted.FindStringSubmatch(q)
		is := " is:issue "
		if k == KindPull {
			is = " is:pr "
		}
		qualified := strings.HasPrefix(q, "repo:"+fullName+" ") && strings.Contains(q, is) && strings.Contains(q, " in:title ")
		// The search of issues is a semantic one: after the hits of the
		// phrase it shows the other issues too.
		all, others := []map[string]any{}, []map[string]any{}
		behind := false
		for _, it := range f.sorted(k) {
			hit := map[string]any{"number": it.number, "title": it.title}
			switch {
			case !qualified || len(phrase) != 2:
			case strings.Contains(it.title, phrase[1]):
				if k == KindIssue && f.searchLag > 0 {
					behind = true
					continue
				}
				all = append(all, hit)
			case k == KindIssue:
				others = append(others, hit)
			}
		}
		if behind {
			f.searchLag--
		}
		all = append(all, others...)
		res := map[string]any{"total_count": len(all), "incomplete_results": false, "items": page(c.args, all), "noise": f.noise}
		if k == KindPull && len(page(c.args, all)) == 0 {
			delete(res, "items")
		}
		return f.ok(res), nil
	case "issue_read":
		n := number(c.args, issueNumberArg)
		it := f.anyKind(n)
		if it == nil {
			return notFound("/issues/" + strconv.Itoa(n)), nil
		}
		switch c.method() {
		case "get":
			return f.ok(f.itemJSON(it)), nil
		case "get_labels":
			if it.kind == KindPull {
				return noIssue, nil
			}
			return f.ok(map[string]any{"labels": labelList(it.labels), "totalCount": len(it.labels)}), nil
		}
		return f.ok(map[string]any{"noise": f.noise}), nil
	case "pull_request_read":
		n := number(c.args, pullNumberArg)
		it := f.items[Item{Kind: KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n)), nil
		}
		switch c.method() {
		case "get":
			return f.ok(f.itemJSON(it)), nil
		case "get_reviews":
			var reviews []map[string]any
			for _, s := range it.reviews {
				reviews = append(reviews, map[string]any{"state": s, "body": f.noise})
			}
			for i := 0; i < it.pending; i++ {
				reviews = append(reviews, map[string]any{"state": "PENDING"})
			}
			return f.ok(page(c.args, reviews)), nil
		case "get_review_comments":
			// Each comment is in a thread of its own; its number is only in
			// the anchor of its URL.
			threads := []map[string]any{}
			for _, cm := range it.comments {
				threads = append(threads, map[string]any{"id": "PRRT_" + itoa(int(cm.id)), "is_resolved": false, "is_outdated": false, "is_collapsed": false, "total_count": 1,
					"comments": []map[string]any{{"body": cm.body, "path": fixtureFile, "line": fixtureLine, "html_url": htmlURL(Item{Kind: KindPull, Number: it.number}) + "#discussion_r" + itoa(int(cm.id))}}})
			}
			return f.ok(map[string]any{"review_threads": threads, "totalCount": len(threads), "pageInfo": map[string]any{"hasNextPage": false}}), nil
		}
		return f.ok(map[string]any{"noise": f.noise}), nil
	case "issue_write":
		switch c.method() {
		case "create":
			it := f.addLocked(&fakeItem{kind: KindIssue, title: str(c.args[argTitle]), body: str(c.args[argBody]), labels: strs(c.args[argLabels])})
			return f.minimal(htmlURL(Item{Kind: KindIssue, Number: it.number})), nil
		case "update":
			n := number(c.args, issueNumberArg)
			it := f.anyKind(n)
			if it == nil {
				return notFound("/issues/" + strconv.Itoa(n)), nil
			}
			if l, ok := c.args[argLabels]; ok {
				it.labels = strs(l)
			}
			if t, ok := c.args[argTitle]; ok {
				it.title = str(t)
			}
			if b, ok := c.args[argBody]; ok {
				it.body = str(b)
			}
			if c.args[argState] == stateClosed {
				it.closed = true
			}
			return f.minimal(htmlURL(Item{Kind: it.kind, Number: it.number})), nil
		}
		return unknownCall, nil
	case "create_pull_request":
		it := f.addLocked(&fakeItem{kind: KindPull, title: str(c.args[argTitle]), body: str(c.args[argBody]),
			headRepo: fullName, headRef: str(c.args[argHead]), baseRepo: fullName, baseRef: str(c.args[argBase])})
		return f.minimal(htmlURL(Item{Kind: KindPull, Number: it.number})), nil
	case "update_pull_request":
		n := number(c.args, pullNumberArg)
		it := f.items[Item{Kind: KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n)), nil
		}
		if t, ok := c.args[argTitle]; ok {
			it.title = str(t)
		}
		if b, ok := c.args[argBody]; ok {
			it.body = str(b)
		}
		if d, ok := c.args[argDraft].(bool); ok {
			it.draft = d
		}
		if c.args[argState] == stateClosed {
			it.closed = true
		}
		return f.minimal(htmlURL(Item{Kind: KindPull, Number: it.number})), nil
	case "pull_request_review_write":
		n := number(c.args, pullNumberArg)
		it := f.items[Item{Kind: KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n)), nil
		}
		switch c.method() {
		case "create":
			it.pending++
		case "submit_pending":
			if it.pending == 0 {
				return ghError("submit review", "/pulls/"+strconv.Itoa(n)+"/reviews", 422, "Unprocessable Entity"), nil
			}
			it.pending--
			it.reviews = append(it.reviews, "COMMENTED")
		case "delete_pending":
			it.pending = 0
		}
		return text(reviewTexts[c.method()] + f.noise), nil
	case "add_issue_comment":
		n := number(c.args, issueNumberArg)
		if f.anyKind(n) == nil {
			return notFound("/issues/" + strconv.Itoa(n) + "/comments"), nil
		}
		return f.ok(map[string]any{"id": 1, "body": str(c.args[argBody]), "noise": f.noise}), nil
	case "add_comment_to_pending_review":
		n := number(c.args, pullNumberArg)
		it := f.items[Item{Kind: KindPull, Number: n}]
		if it == nil || it.pending == 0 {
			return notFound("/pulls/" + strconv.Itoa(n) + "/comments"), nil
		}
		f.commentID++
		it.comments = append(it.comments, fakeComment{id: f.commentID, body: str(c.args[argBody])})
		return text("pull request review comment successfully added to pending review" + f.noise), nil
	case "add_reply_to_pull_request_comment":
		n := number(c.args, pullNumberArg)
		it := f.items[Item{Kind: KindPull, Number: n}]
		id, _ := c.args[argCommentID].(int64)
		if it == nil || !slices.ContainsFunc(it.comments, func(cm fakeComment) bool { return cm.id == id }) {
			return notFound("/pulls/" + strconv.Itoa(n) + "/comments"), nil
		}
		return f.minimal(htmlURL(Item{Kind: KindPull, Number: n}) + "#discussion_r" + itoa(int(id)+1)), nil
	case "actions_list":
		switch c.method() {
		case "list_workflows":
			return f.ok(map[string]any{"total_count": 2, "workflows": []map[string]any{{"id": 11, "path": e2eWorkflowFile}, {"id": 12, "path": ".github/workflows/other.yml"}}}), nil
		case "list_workflow_runs":
			return f.ok(map[string]any{"total_count": 2, "workflow_runs": []map[string]any{{"id": 21, "status": "completed"}, {"id": 22, "status": "in_progress"}}}), nil
		case "list_workflow_jobs":
			return f.ok(map[string]any{"jobs": map[string]any{"total_count": 1, "jobs": []map[string]any{{"id": 31}}}}), nil
		case "list_workflow_run_artifacts":
			return f.ok(map[string]any{"total_count": 0}), nil
		}
	case "actions_get":
		if c.method() == "download_workflow_run_artifact" {
			return Reply{HasResult: true, IsError: true, Text: artifactNotFound}, nil
		}
		return f.ok(map[string]any{"id": 1, "noise": f.noise}), nil
	case "get_job_logs":
		return f.ok(map[string]any{"logs": f.noise}), nil
	}
	return unknownCall, nil
}

var quoted = regexp.MustCompile(`"([^"]*)"`)

// reviewTexts are the answers of pull_request_review_write, by method (create
// without an event: a pending review).
var reviewTexts = map[string]string{
	"create":         "pending pull request created",
	"submit_pending": "pending pull request review successfully submitted",
	"delete_pending": "pending pull request review successfully deleted",
}

// containsAll reports whether have has every element of want.
func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// addLocked adds a new item with the next number (f.mu is held).
func (f *fakeGitHub) addLocked(it *fakeItem) *fakeItem {
	f.next++
	it.number = f.next
	f.items[Item{Kind: it.kind, Number: it.number}] = it
	return it
}

// anyKind returns the issue or the pull request of number n (a pull request
// is an issue for issue_read and issue_write, as on GitHub).
func (f *fakeGitHub) anyKind(n int) *fakeItem {
	if it := f.items[Item{Kind: KindIssue, Number: n}]; it != nil {
		return it
	}
	return f.items[Item{Kind: KindPull, Number: n}]
}

// sorted returns the items of kind k by number.
func (f *fakeGitHub) sorted(k Kind) []*fakeItem {
	var out []*fakeItem
	for _, it := range f.items {
		if it.kind == k {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b *fakeItem) int { return a.number - b.number })
	return out
}

func (f *fakeGitHub) itemJSON(it *fakeItem) map[string]any {
	state := "open"
	if it.closed {
		state = "closed"
	}
	m := map[string]any{
		"number": it.number,
		"title":  it.title,
		"body":   it.body + " " + f.noise,
		"state":  state,
	}
	if len(it.labels) > 0 {
		m["labels"] = it.labels
	}
	if !it.noHTML {
		u := it.htmlURL
		if u == "" {
			u = htmlURL(Item{Kind: it.kind, Number: it.number})
		}
		m["html_url"] = u
	}
	if it.kind == KindPull {
		m["head"] = map[string]any{"ref": it.headRef, "repo": map[string]any{"full_name": it.headRepo}}
		m["base"] = map[string]any{"ref": it.baseRef, "repo": map[string]any{"full_name": it.baseRepo}}
		m["draft"] = it.draft
	}
	return m
}

func (f *fakeGitHub) pullJSON(it *fakeItem) map[string]any {
	m := map[string]any{
		"number": it.number,
		"title":  it.title,
		"head":   map[string]any{"ref": it.headRef, "repo": map[string]any{"full_name": it.headRepo}},
		"base":   map[string]any{"ref": it.baseRef, "repo": map[string]any{"full_name": it.baseRepo}},
	}
	if len(it.labels) > 0 {
		m["labels"] = it.labels
	}
	return m
}

// labelList is the list of get_labels; the other answers have the names only.
func labelList(labels []string) []map[string]any {
	out := []map[string]any{}
	for _, l := range labels {
		out = append(out, map[string]any{"name": l})
	}
	return out
}

func str(v any) string { s, _ := v.(string); return s }

func strs(v any) []string {
	switch l := v.(type) {
	case []string:
		return slices.Clone(l)
	case []any:
		var out []string
		for _, e := range l {
			out = append(out, str(e))
		}
		return out
	}
	return nil
}

// fakeClock is a clock that moves 1ms on every reading.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Millisecond)
	return c.t
}

// advance moves the clock by d.
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// pause is a pause of row 10 that only moves the clock.
func (c *fakeClock) pause(ctx context.Context, d time.Duration) bool {
	c.advance(d)
	return ctx.Err() == nil
}

// The errors of the tools that name no status, as v2.3.0 writes them [read:
// pkg/errors]. validationReply is a 422 of GitHub with the fields refused;
// graphQLReply is an error of GraphQL.
func validationReply(message, head string, fields ...string) Reply {
	return Reply{HasResult: true, IsError: true, Text: message + ": " + strings.Join(append([]string{head}, fields...), "\n")}
}

func graphQLReply(message, text string) Reply {
	return Reply{HasResult: true, IsError: true, Text: message + ": " + text}
}

// testMarker returns a marker made from seed.
func testMarker(t *testing.T, seed byte) Marker {
	t.Helper()
	m, err := newMarker(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), bytes.NewReader([]byte{seed, seed, seed, seed}))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// harness is a session on a fake, with its record folder.
type harness struct {
	t     *testing.T
	fake  *fakeGitHub
	s     *Session
	j     *Journal
	root  string
	clock *fakeClock
}

// newHarness returns a session on a new fake. Its records root is below
// t.TempDir(); recs are the lines of earlier runs to write there first (one
// folder each, in order).
func newHarness(t *testing.T, recs ...[]string) *harness {
	t.Helper()
	root := filepath.Join(t.TempDir(), "e2e-records")
	for i, lines := range recs {
		writeRecord(t, root, fmt.Sprintf("20261201T0000%02dZ", i), lines...)
	}
	clock := newClock()
	j, err := CreateJournal(root, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	fake := newFake()
	s, err := NewSession(fake, j, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, fake: fake, s: s, j: j, root: root, clock: clock}
}

// next returns a harness of the next run: a new journal and session on the
// same records root and the same fake GitHub.
func (h *harness) next() *harness {
	h.t.Helper()
	h.clock.advance(time.Minute)
	j, err := CreateJournal(h.root, h.clock.now)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = j.Close() })
	s, err := NewSession(h.fake, j, h.clock.now)
	if err != nil {
		h.t.Fatal(err)
	}
	return &harness{t: h.t, fake: h.fake, s: s, j: j, root: h.root, clock: h.clock}
}

// writeRecord writes <root>/<name>/run.txt with lines.
func writeRecord(t *testing.T, root, name string, lines ...string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := "format\t" + formatVersion + "\n"
	for _, l := range lines {
		data += l + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, runFileName), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeTool is a tool of a tools/list of the tests.
type fakeTool struct {
	name    string
	methods []string
	enums   map[string][]string
}

// tableTools returns the tools that the table needs, with the methods that
// it calls and the state_reason values of issue_write.
func tableTools() []fakeTool {
	var out []fakeTool
	called := calledMethods()
	for _, name := range allowedTools {
		ft := fakeTool{name: name, methods: slices.Clone(called[name]), enums: map[string][]string{}}
		if name == "issue_write" {
			ft.enums[argStateReason] = []string{stateReasonCompleted, "not_planned"}
		}
		out = append(out, ft)
	}
	return out
}

// toolListJSON returns the result of tools/list of tools; extra fields are
// added at the top.
func toolListJSON(tools []fakeTool, extra map[string]any) []byte {
	list := []map[string]any{}
	for _, t := range tools {
		props := map[string]any{"owner": map[string]any{"type": "string"}}
		if len(t.methods) > 0 {
			props["method"] = map[string]any{"type": "string", "enum": t.methods}
		}
		for arg, values := range t.enums {
			props[arg] = map[string]any{"type": "string", "enum": values}
		}
		list = append(list, map[string]any{"name": t.name, "inputSchema": map[string]any{"type": "object", "properties": props}})
	}
	res := map[string]any{"tools": list}
	for k, v := range extra {
		res[k] = v
	}
	b, err := json.Marshal(res)
	if err != nil {
		panic(err)
	}
	return b
}

// probeRand is the random input of the probe of the tests: the number
// 900007.
func probeRand() *bytes.Reader { return bytes.NewReader([]byte{0, 0, 0, 7}) }

// openGate passes rows 1 and 1a.
func (h *harness) openGate() {
	h.t.Helper()
	if c := h.s.CheckToolList(toolListJSON(tableTools(), nil)); !c.Passed {
		h.t.Fatalf("CheckToolList = %+v, want passed", c)
	}
	if r := h.s.ProbeAllowlist(context.Background(), probeRand()); r != ProbePassed {
		h.t.Fatalf("ProbeAllowlist = %v, want passed", r)
	}
}

// start passes the gate and saves the marker of the run.
func (h *harness) start() Marker {
	h.t.Helper()
	h.openGate()
	m, err := h.s.SaveMarker(bytes.NewReader([]byte{1, 2, 3, 4}))
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

// readFile returns the content of name in the record folder of this run.
func (h *harness) readFile(name string) string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.j.Dir(), name))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(b)
}

// requireNoWritesSince fails the test if the fake saw a write at or after
// the call from (an index into the calls).
func (h *harness) requireNoWritesSince(from int) {
	h.t.Helper()
	for i, c := range h.fake.Calls() {
		if i >= from && slices.Contains(writeTools, c.tool) {
			h.t.Fatalf("call %d is a write (%s %s), want none", i, c.tool, c.method())
		}
	}
}

// ready reports whether the premises of st are ok in the session.
func (h *harness) ready(st StepID) bool { return h.s.tracker.ready(st) }
