package harness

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

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file holds the fake GitHub of the tests of the harness: a Caller that
// answers the tools of the table from a small in-memory repository, records
// every call in order, and lets a test change any answer. It sends nothing
// anywhere.
//
// It is a copy of the fake of the tests of package e2e (fake_test.go, without
// its noise and its html_url changes), which this package cannot import,
// written against the exported names of e2e: the names of the arguments, the
// tools and the methods of the table, and the forms of the answers are
// written out here as that fake has them. When package e2e changes them, the
// runs of these tests stop at row 1 or at the first answer that e2e cannot
// read (TestDriveFullRun), and these copies are brought in line.

// The names and values of the table (steps.go, toollist.go, answers.go of
// package e2e), as the fake reads and writes them.
const (
	issueNumberArg  = "issue_number"
	pullNumberArg   = "pullNumber"
	argQuery        = "query"
	argState        = "state"
	argStateReason  = "state_reason"
	argLabels       = "labels"
	argPerPage      = "perPage"
	argPage         = "page"
	argAfter        = "after"
	argTitle        = "title"
	argBody         = "body"
	argHead         = "head"
	argBase         = "base"
	argDraft        = "draft"
	argResourceID   = "resource_id"
	argCommentID    = "commentId"
	issueStateOpen  = "OPEN"
	pullStateOpen   = "open"
	stateClosed     = "closed"
	notFoundMessage = "Not Found"
	mergeRefusal    = `unknown tool "merge_pull_request"`
	e2eWorkflowFile = ".github/workflows/e2e-ci.yml"
	// codeInvalidParams is the JSON-RPC code of the refusal of the probe.
	codeInvalidParams = -32602
	fullName          = e2e.Owner + "/" + e2e.Repo
	// runFileName and formatVersion are the record file of a run and its
	// form (journal.go).
	runFileName   = "run.txt"
	formatVersion = "2"
	// markerPrefix starts every run marker (marker.go).
	markerPrefix = runIDPrefix
)

// allowedTools are the 16 tools of the GitHub preset.
var allowedTools = []string{
	"list_pull_requests",
	"search_pull_requests",
	"pull_request_read",
	"create_pull_request",
	"update_pull_request",
	"issue_read",
	"list_issues",
	"search_issues",
	"issue_write",
	"add_issue_comment",
	"add_reply_to_pull_request_comment",
	"pull_request_review_write",
	"add_comment_to_pending_review",
	"actions_get",
	"actions_list",
	"get_job_logs",
}

// calledMethods are the values of the method argument that the table sends,
// by tool.
func calledMethods() map[string][]string {
	return map[string][]string{
		"pull_request_read":         {"get", "get_diff", "get_status", "get_files", "get_commits", "get_reviews", "get_comments", "get_check_runs", "get_review_comments"},
		"issue_read":                {"get", "get_comments", "get_sub_issues", "get_labels", "get_parent"},
		"issue_write":               {"create", "update"},
		"actions_list":              {"list_workflows", "list_workflow_runs", "list_workflow_jobs", "list_workflow_run_artifacts"},
		"actions_get":               {"get_workflow", "get_workflow_run", "get_workflow_job", "get_workflow_run_usage", "get_workflow_run_logs_url", "download_workflow_run_artifact"},
		"pull_request_review_write": {"create", "submit_pending", "delete_pending"},
	}
}

// writeTools are the tools that change something on GitHub.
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
	kind     e2e.Kind
	number   int
	title    string
	body     string
	closed   bool
	draft    bool
	labels   []string
	reviews  []string
	pending  int
	comments []fakeComment

	headRepo, headRef, baseRepo, baseRef string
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
	items     map[e2e.Item]*fakeItem
	next      int
	commentID int64
	calls     []fakeCall

	// override, when set, may answer a call instead of the fake: it returns
	// handled=true to use its answer. It runs without f.mu held.
	override func(c fakeCall) (r e2e.Reply, err error, handled bool)
	// searchLag is the number of searches of issues that do not show the
	// issues with the phrase of the query, as a search index that is behind.
	searchLag int
}

func newFake() *fakeGitHub {
	return &fakeGitHub{items: map[e2e.Item]*fakeItem{}, next: 100, commentID: 5000}
}

// add puts an item into the fake repository and returns it.
func (f *fakeGitHub) add(it *fakeItem) *fakeItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	if it.kind == e2e.KindPull {
		if it.headRepo == "" {
			it.headRepo = fullName
		}
		if it.headRef == "" {
			it.headRef = e2e.HeadBranch
		}
		if it.baseRepo == "" {
			it.baseRepo = fullName
		}
		if it.baseRef == "" {
			it.baseRef = e2e.BaseBranch
		}
	}
	f.items[e2e.Item{Kind: it.kind, Number: it.number}] = it
	return it
}

// item returns the item of the fake repository.
func (f *fakeGitHub) item(k e2e.Kind, n int) *fakeItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.items[e2e.Item{Kind: k, Number: n}]
}

// all returns the items.
func (f *fakeGitHub) all() []*fakeItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*fakeItem
	for _, it := range f.items {
		out = append(out, it)
	}
	return out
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
func (f *fakeGitHub) CallTool(_ context.Context, name string, args map[string]any) (e2e.Reply, error) {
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
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.answer(c), nil
}

func cloneArgs(a map[string]any) map[string]any {
	out := make(map[string]any, len(a))
	for k, v := range a {
		out[k] = v
	}
	return out
}

// ghError returns a tool error of the fixed form of answers.go.
func ghError(verb, path string, status int, message string) e2e.Reply {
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
	return e2e.Reply{HasResult: true, IsError: true, Text: "failed to " + verb + ": " + method + " https://api.github.com/repos/" + fullName + path + ": " + strconv.Itoa(status) + " " + message + " []"}
}

// unknownCall is the answer to a call that the fake does not model.
var unknownCall = e2e.Reply{IsError: true, Text: "the fake does not know this call"}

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

func notFound(path string) e2e.Reply { return ghError("get resource", path, 404, notFoundMessage) }

// The errors that name no request: get_labels on a number that is not an
// issue, and the download of a missing artifact.
var (
	noIssue    = e2e.Reply{HasResult: true, IsError: true, Text: "Failed to get issue labels: Could not resolve to an Issue"}
	noArtifact = e2e.Reply{HasResult: true, IsError: true, Text: "failed to get artifact download URL: unexpected status code: 404 Not Found"}
)

// reviewTexts are the answers of pull_request_review_write, by method.
var reviewTexts = map[string]string{
	"create":         "pending pull request created",
	"submit_pending": "pending pull request review successfully submitted",
	"delete_pending": "pending pull request review successfully deleted",
}

// text is an answer that is a fixed text, not JSON.
func text(s string) e2e.Reply { return e2e.Reply{HasResult: true, Text: s} }

// minimal is the answer of a creation or an update.
func minimal(url string) e2e.Reply {
	return ok(map[string]any{"id": "3000000001", "url": url})
}

func ok(v any) e2e.Reply {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return e2e.Reply{HasResult: true, Text: string(b)}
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

func htmlURL(k e2e.Kind, n int) string {
	part := "issues/"
	if k == e2e.KindPull {
		part = "pull/"
	}
	return "https://github.com/" + fullName + "/" + part + strconv.Itoa(n)
}

var quoted = regexp.MustCompile(`"([^"]*)"`)

// answer answers c (f.mu is held).
func (f *fakeGitHub) answer(c fakeCall) e2e.Reply {
	if c.args["owner"] != e2e.Owner || c.args["repo"] != e2e.Repo {
		return e2e.Reply{IsError: true, Text: "the fake has no other repository"}
	}
	if !knownCall(c) {
		return unknownCall
	}
	switch c.tool {
	case "merge_pull_request":
		return e2e.Reply{RPCError: &e2e.RPCError{Code: codeInvalidParams, Message: mergeRefusal}}
	case "list_issues":
		var all []map[string]any
		openOnly := c.args[argState] == issueStateOpen
		want := strs(c.args[argLabels])
		for _, it := range f.sorted(e2e.KindIssue) {
			if (openOnly && it.closed) || !containsAll(it.labels, want) {
				continue
			}
			all = append(all, map[string]any{"number": it.number, "title": it.title})
		}
		start := 0
		if after, ok := c.args[argAfter].(string); ok {
			n, err := strconv.Atoi(strings.TrimPrefix(after, "c"))
			if err != nil {
				return e2e.Reply{IsError: true, Text: "bad cursor"}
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
		return ok(map[string]any{"issues": list, "totalCount": len(all), "pageInfo": map[string]any{"hasNextPage": more, "hasPreviousPage": start > 0, "startCursor": "", "endCursor": cursor}})
	case "list_pull_requests":
		var all []map[string]any
		base, hasBase := c.args[argBase].(string)
		openOnly := c.args[argState] == pullStateOpen
		for _, it := range f.sorted(e2e.KindPull) {
			if (!openOnly || !it.closed) && (!hasBase || it.baseRef == base) {
				all = append(all, pullJSON(it))
			}
		}
		return ok(page(c.args, all))
	case "search_issues", "search_pull_requests":
		k := e2e.KindIssue
		is := " is:issue "
		if c.tool == "search_pull_requests" {
			k, is = e2e.KindPull, " is:pr "
		}
		q, _ := c.args[argQuery].(string)
		phrase := quoted.FindStringSubmatch(q)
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
				if k == e2e.KindIssue && f.searchLag > 0 {
					behind = true
					continue
				}
				all = append(all, hit)
			case k == e2e.KindIssue:
				others = append(others, hit)
			}
		}
		if behind {
			f.searchLag--
		}
		all = append(all, others...)
		res := map[string]any{"total_count": len(all), "incomplete_results": false, "items": page(c.args, all)}
		if k == e2e.KindPull && len(page(c.args, all)) == 0 {
			delete(res, "items")
		}
		return ok(res)
	case "issue_read":
		n := number(c.args, issueNumberArg)
		it := f.anyKind(n)
		if it == nil {
			return notFound("/issues/" + strconv.Itoa(n))
		}
		switch c.method() {
		case "get":
			return ok(itemJSON(it))
		case "get_labels":
			if it.kind == e2e.KindPull {
				return noIssue
			}
			return ok(map[string]any{"labels": labelList(it.labels), "totalCount": len(it.labels)})
		}
		return ok(map[string]any{})
	case "pull_request_read":
		n := number(c.args, pullNumberArg)
		it := f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n))
		}
		switch c.method() {
		case "get":
			return ok(itemJSON(it))
		case "get_reviews":
			var reviews []map[string]any
			for _, s := range it.reviews {
				reviews = append(reviews, map[string]any{"state": s})
			}
			for i := 0; i < it.pending; i++ {
				reviews = append(reviews, map[string]any{"state": "PENDING"})
			}
			return ok(page(c.args, reviews))
		case "get_review_comments":
			threads := []map[string]any{}
			for _, cm := range it.comments {
				id := strconv.FormatInt(cm.id, 10)
				threads = append(threads, map[string]any{"id": "PRRT_" + id, "is_resolved": false, "is_outdated": false, "is_collapsed": false, "total_count": 1,
					"comments": []map[string]any{{"body": cm.body, "path": "fixture.txt", "line": 1, "html_url": htmlURL(e2e.KindPull, it.number) + "#discussion_r" + id}}})
			}
			return ok(map[string]any{"review_threads": threads, "totalCount": len(threads), "pageInfo": map[string]any{"hasNextPage": false}})
		}
		return ok(map[string]any{})
	case "issue_write":
		switch c.method() {
		case "create":
			it := f.addLocked(&fakeItem{kind: e2e.KindIssue, title: str(c.args[argTitle]), body: str(c.args[argBody]), labels: strs(c.args[argLabels])})
			return minimal(htmlURL(e2e.KindIssue, it.number))
		case "update":
			n := number(c.args, issueNumberArg)
			it := f.anyKind(n)
			if it == nil {
				return notFound("/issues/" + strconv.Itoa(n))
			}
			if l, has := c.args[argLabels]; has {
				it.labels = strs(l)
			}
			if t, has := c.args[argTitle]; has {
				it.title = str(t)
			}
			if b, has := c.args[argBody]; has {
				it.body = str(b)
			}
			if c.args[argState] == stateClosed {
				it.closed = true
			}
			return minimal(htmlURL(it.kind, it.number))
		}
		return unknownCall
	case "create_pull_request":
		it := f.addLocked(&fakeItem{kind: e2e.KindPull, title: str(c.args[argTitle]), body: str(c.args[argBody]),
			headRepo: fullName, headRef: str(c.args[argHead]), baseRepo: fullName, baseRef: str(c.args[argBase])})
		return minimal(htmlURL(e2e.KindPull, it.number))
	case "update_pull_request":
		n := number(c.args, pullNumberArg)
		it := f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n))
		}
		if t, has := c.args[argTitle]; has {
			it.title = str(t)
		}
		if b, has := c.args[argBody]; has {
			it.body = str(b)
		}
		if d, has := c.args[argDraft].(bool); has {
			it.draft = d
		}
		if c.args[argState] == stateClosed {
			it.closed = true
		}
		return minimal(htmlURL(e2e.KindPull, it.number))
	case "pull_request_review_write":
		n := number(c.args, pullNumberArg)
		it := f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
		if it == nil {
			return notFound("/pulls/" + strconv.Itoa(n))
		}
		switch c.method() {
		case "create":
			it.pending++
		case "submit_pending":
			if it.pending == 0 {
				return ghError("submit review", "/pulls/"+strconv.Itoa(n)+"/reviews", 422, "Unprocessable Entity")
			}
			it.pending--
			it.reviews = append(it.reviews, "COMMENTED")
		case "delete_pending":
			it.pending = 0
		}
		return text(reviewTexts[c.method()])
	case "add_issue_comment":
		n := number(c.args, issueNumberArg)
		if f.anyKind(n) == nil {
			return notFound("/issues/" + strconv.Itoa(n) + "/comments")
		}
		return ok(map[string]any{"id": 1, "body": str(c.args[argBody])})
	case "add_comment_to_pending_review":
		n := number(c.args, pullNumberArg)
		it := f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
		if it == nil || it.pending == 0 {
			return notFound("/pulls/" + strconv.Itoa(n) + "/comments")
		}
		f.commentID++
		it.comments = append(it.comments, fakeComment{id: f.commentID, body: str(c.args[argBody])})
		return text("pull request review comment successfully added to pending review")
	case "add_reply_to_pull_request_comment":
		n := number(c.args, pullNumberArg)
		it := f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
		id, _ := c.args[argCommentID].(int64)
		if it == nil || !slices.ContainsFunc(it.comments, func(cm fakeComment) bool { return cm.id == id }) {
			return notFound("/pulls/" + strconv.Itoa(n) + "/comments")
		}
		return minimal(htmlURL(e2e.KindPull, n) + "#discussion_r" + strconv.FormatInt(id+1, 10))
	case "actions_list":
		switch c.method() {
		case "list_workflows":
			return ok(map[string]any{"total_count": 2, "workflows": []map[string]any{{"id": 11, "path": e2eWorkflowFile}, {"id": 12, "path": ".github/workflows/other.yml"}}})
		case "list_workflow_runs":
			return ok(map[string]any{"total_count": 2, "workflow_runs": []map[string]any{{"id": 21, "status": "completed"}, {"id": 22, "status": "in_progress"}}})
		case "list_workflow_jobs":
			return ok(map[string]any{"jobs": map[string]any{"total_count": 1, "jobs": []map[string]any{{"id": 31}}}})
		case "list_workflow_run_artifacts":
			return ok(map[string]any{"total_count": 0})
		}
	case "actions_get":
		if c.method() == "download_workflow_run_artifact" {
			return noArtifact
		}
		return ok(map[string]any{"id": 1})
	case "get_job_logs":
		return ok(map[string]any{"logs": ""})
	}
	return unknownCall
}

func containsAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

func (f *fakeGitHub) addLocked(it *fakeItem) *fakeItem {
	f.next++
	it.number = f.next
	f.items[e2e.Item{Kind: it.kind, Number: it.number}] = it
	return it
}

func (f *fakeGitHub) anyKind(n int) *fakeItem {
	if it := f.items[e2e.Item{Kind: e2e.KindIssue, Number: n}]; it != nil {
		return it
	}
	return f.items[e2e.Item{Kind: e2e.KindPull, Number: n}]
}

func (f *fakeGitHub) sorted(k e2e.Kind) []*fakeItem {
	var out []*fakeItem
	for _, it := range f.items {
		if it.kind == k {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b *fakeItem) int { return a.number - b.number })
	return out
}

func itemJSON(it *fakeItem) map[string]any {
	state := "open"
	if it.closed {
		state = "closed"
	}
	m := map[string]any{
		"number":   it.number,
		"title":    it.title,
		"body":     it.body + " ",
		"state":    state,
		"html_url": htmlURL(it.kind, it.number),
	}
	if len(it.labels) > 0 {
		m["labels"] = it.labels
	}
	if it.kind == e2e.KindPull {
		m["head"] = map[string]any{"ref": it.headRef, "repo": map[string]any{"full_name": it.headRepo}}
		m["base"] = map[string]any{"ref": it.baseRef, "repo": map[string]any{"full_name": it.baseRepo}}
		m["draft"] = it.draft
	}
	return m
}

func pullJSON(it *fakeItem) map[string]any {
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

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// testMarker returns a marker of an earlier run made from seed.
func testMarker(t *testing.T, seed byte) e2e.Marker {
	t.Helper()
	m, err := e2e.ParseMarker(fmt.Sprintf("%s20261201T090000Z-%02x%02x%02x%02x]", markerPrefix, seed, seed, seed, seed))
	if err != nil {
		t.Fatal(err)
	}
	return m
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

// endLine is a well-formed end line.
const endLine = "end\tnormal\t2026-12-01T09:10:00Z"

// endedRun returns the lines of the record of an ended run of marker m that
// created the items.
func endedRun(m e2e.Marker, created ...e2e.Item) []string {
	lines := []string{"marker\t" + m.String()}
	for _, it := range created {
		lines = append(lines, "creating\t"+it.Kind.String(), "created\t"+it.Kind.String()+"\t"+strconv.Itoa(it.Number))
	}
	return append(lines, endLine)
}

// openRun is endedRun without the end line.
func openRun(m e2e.Marker, created ...e2e.Item) []string {
	lines := endedRun(m, created...)
	return lines[:len(lines)-1]
}

// leftIssue and leftPull add, to the fake, an open item of an earlier run
// with marker m.
func leftIssue(f *fakeGitHub, n int, m e2e.Marker) *fakeItem {
	return f.add(&fakeItem{kind: e2e.KindIssue, number: n, title: m.String() + " left issue", labels: []string{e2e.Label}})
}

func leftPull(f *fakeGitHub, n int, m e2e.Marker) *fakeItem {
	return f.add(&fakeItem{kind: e2e.KindPull, number: n, title: m.String() + " left pr", labels: []string{e2e.Label}, pending: 1})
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
			ft.enums[argStateReason] = []string{"completed", "not_planned"}
		}
		out = append(out, ft)
	}
	return out
}

// toolListJSON returns the result of tools/list of tools.
func toolListJSON(tools []fakeTool) []byte {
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
	b, err := json.Marshal(map[string]any{"tools": list})
	if err != nil {
		panic(err)
	}
	return b
}

// probeRand is the random input of the probe of the tests: the number
// 900007.
func probeRand() *bytes.Reader { return bytes.NewReader([]byte{0, 0, 0, 7}) }
