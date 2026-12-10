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
	"strings"
	"sync"
	"testing"
	"time"
)

// This file holds the fake GitHub of the tests: a Caller that answers the
// tools of the table from a small in-memory repository, records every call
// in order, and lets a test change any answer. It sends nothing anywhere.
//
// The forms of its answers are the forms that answers.go reads, which are
// themselves a guess about v2.3.0 (answers.go): these tests check the rules
// of the harness, not the form of the real server.

// dummyToken is a token-shaped word that the tests put into answers and
// errors, to see that it never reaches a record (CLAUDE.md: a dummy token
// starts with github_pat_dummy).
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

// fakeItem is an issue or a pull request of the fake repository.
type fakeItem struct {
	kind    Kind
	number  int
	title   string
	body    string
	closed  bool
	labels  []string
	pending int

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
	mu    sync.Mutex
	items map[Item]*fakeItem
	next  int
	calls []fakeCall

	// override, when set, may answer a call instead of the fake: it returns
	// handled=true to use its answer.
	override func(c fakeCall) (r Reply, err error, handled bool)
	// noise is added to every answer and every error text (a field of the
	// answers, a sentence of the errors).
	noise string
}

func newFake() *fakeGitHub {
	return &fakeGitHub{items: map[Item]*fakeItem{}, next: 100}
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

// toolError returns a tool error whose text shows status, with the noise.
func (f *fakeGitHub) toolError(status string) Reply {
	return Reply{IsError: true, Text: "failed: GET https://api.github.com/repos/x/y: " + status + " " + f.noise}
}

func (f *fakeGitHub) ok(v any) Reply {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return Reply{Text: string(b)}
}

// number reads a number argument.
func number(a map[string]any, key string) int {
	switch n := a[key].(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return 0
}

func (f *fakeGitHub) answer(c fakeCall) (Reply, error) {
	if c.args["owner"] != Owner || c.args["repo"] != Repo {
		if c.tool != "search_issues" && c.tool != "search_pull_requests" {
			return f.toolError("404 Not Found"), nil
		}
	}
	switch c.tool {
	case "merge_pull_request":
		return Reply{RPCError: &RPCError{Code: -32602, Message: `unknown tool "merge_pull_request" ` + f.noise}}, nil
	case "list_issues":
		list := []map[string]any{}
		for _, it := range f.sorted(KindIssue) {
			if !it.closed && slices.Contains(it.labels, Label) {
				list = append(list, map[string]any{"number": it.number, "title": it.title})
			}
		}
		return f.ok(map[string]any{"issues": list, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""}, "noise": f.noise}), nil
	case "list_pull_requests":
		list := []map[string]any{}
		for _, it := range f.sorted(KindPull) {
			if !it.closed && it.baseRef == BaseBranch {
				list = append(list, f.pullJSON(it))
			}
		}
		return f.ok(list), nil
	case "search_issues", "search_pull_requests":
		k := KindIssue
		if c.tool == "search_pull_requests" {
			k = KindPull
		}
		q, _ := c.args["query"].(string)
		phrase := quoted.FindStringSubmatch(q)
		items := []map[string]any{}
		for _, it := range f.sorted(k) {
			if len(phrase) == 2 && strings.Contains(it.title, phrase[1]) {
				items = append(items, map[string]any{"number": it.number, "title": it.title})
			}
		}
		return f.ok(map[string]any{"total_count": len(items), "items": items}), nil
	case "issue_read":
		it := f.anyKind(number(c.args, issueNumberArg))
		if it == nil {
			return f.toolError("404 Not Found"), nil
		}
		switch c.method() {
		case "get":
			return f.ok(f.itemJSON(it)), nil
		case "get_labels":
			return f.ok(labelList(it.labels)), nil
		}
		return f.ok(map[string]any{"noise": f.noise}), nil
	case "pull_request_read":
		it := f.items[Item{Kind: KindPull, Number: number(c.args, pullNumberArg)}]
		if it == nil {
			return f.toolError("404 Not Found"), nil
		}
		switch c.method() {
		case "get":
			return f.ok(f.itemJSON(it)), nil
		case "get_reviews":
			reviews := []map[string]any{{"state": "COMMENTED", "body": f.noise}}
			for i := 0; i < it.pending; i++ {
				reviews = append(reviews, map[string]any{"state": "PENDING"})
			}
			return f.ok(reviews), nil
		}
		return f.ok(map[string]any{"noise": f.noise}), nil
	case "issue_write":
		switch c.method() {
		case "create":
			it := f.addLocked(&fakeItem{kind: KindIssue, title: str(c.args["title"]), body: str(c.args["body"]), labels: strs(c.args["labels"])})
			return f.ok(map[string]any{"id": "x", "url": htmlURL(Item{Kind: KindIssue, Number: it.number})}), nil
		case "update":
			it := f.anyKind(number(c.args, issueNumberArg))
			if it == nil {
				return f.toolError("404 Not Found"), nil
			}
			if l, ok := c.args["labels"]; ok {
				it.labels = strs(l)
			}
			if c.args["state"] == "closed" {
				it.closed = true
			}
			return f.ok(map[string]any{"id": "x", "url": htmlURL(Item{Kind: it.kind, Number: it.number})}), nil
		}
	case "create_pull_request":
		it := f.addLocked(&fakeItem{kind: KindPull, title: str(c.args["title"]), body: str(c.args["body"]),
			headRepo: fullName, headRef: str(c.args["head"]), baseRepo: fullName, baseRef: str(c.args["base"])})
		return f.ok(map[string]any{"id": "x", "url": htmlURL(Item{Kind: KindPull, Number: it.number})}), nil
	case "update_pull_request":
		it := f.items[Item{Kind: KindPull, Number: number(c.args, pullNumberArg)}]
		if it == nil {
			return f.toolError("404 Not Found"), nil
		}
		if c.args["state"] == "closed" {
			it.closed = true
		}
		return f.ok(map[string]any{"url": htmlURL(Item{Kind: KindPull, Number: it.number})}), nil
	case "pull_request_review_write":
		it := f.items[Item{Kind: KindPull, Number: number(c.args, pullNumberArg)}]
		if it == nil {
			return f.toolError("404 Not Found"), nil
		}
		switch c.method() {
		case "create":
			it.pending++
		case "delete_pending":
			it.pending = 0
		}
		return f.ok(map[string]any{"noise": f.noise}), nil
	}
	return f.ok(map[string]any{"noise": f.noise}), nil
}

var quoted = regexp.MustCompile(`"([^"]*)"`)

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
		"labels": labelList(it.labels),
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
	}
	return m
}

func (f *fakeGitHub) pullJSON(it *fakeItem) map[string]any {
	return map[string]any{
		"number": it.number,
		"title":  it.title,
		"head":   map[string]any{"ref": it.headRef, "repo": map[string]any{"full_name": it.headRepo}},
		"base":   map[string]any{"ref": it.baseRef, "repo": map[string]any{"full_name": it.baseRepo}},
	}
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

// testMarker returns a marker made from seed.
func testMarker(t *testing.T, seed byte) Marker {
	t.Helper()
	m, err := NewMarker(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), bytes.NewReader([]byte{seed, seed, seed, seed}))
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
// folder each).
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
	return &harness{t: t, fake: fake, s: NewSession(fake, j, clock.now), j: j, root: root, clock: clock}
}

// writeRecord writes <root>/<name>/run.txt with lines.
func writeRecord(t *testing.T, root, name string, lines ...string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := "format\t1\n"
	for _, l := range lines {
		data += l + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, runFileName), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// records loads the records of the earlier runs (before this run's own).
func (h *harness) records() *Records {
	h.t.Helper()
	rs, err := LoadRecords(h.root)
	if err != nil {
		h.t.Fatal(err)
	}
	return rs
}

// tableTools returns a tools/list that has exactly what the table needs.
func tableTools() []ToolSchema {
	var out []ToolSchema
	for _, name := range AllowedTools {
		ts := ToolSchema{Name: name}
		for st := StepID(0); st < numSteps; st++ {
			if info := st.info(); info.tool == name && info.methodArg && !slices.Contains(ts.Methods, info.method) {
				ts.Methods = append(ts.Methods, info.method)
			}
		}
		if name == "issue_write" {
			ts.StateReasons = []string{"completed", "not_planned"}
		}
		out = append(out, ts)
	}
	return out
}

// openGate passes rows 1 and 1a.
func (h *harness) openGate() {
	h.t.Helper()
	if c := h.s.CheckToolList(tableTools()); !c.Passed {
		h.t.Fatalf("CheckToolList = %+v, want passed", c)
	}
	if r := h.s.ProbeAllowlist(context.Background(), bytes.NewReader([]byte{0, 0, 0, 7})); r != ProbePassed {
		h.t.Fatalf("ProbeAllowlist = %v, want passed", r)
	}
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

// requireNoWrites fails the test if the fake saw a write after the first
// from calls (an index into the calls).
func (h *harness) requireNoWritesSince(from int) {
	h.t.Helper()
	for i, c := range h.fake.Calls() {
		if i >= from && slices.Contains(writeTools, c.tool) {
			h.t.Fatalf("call %d is a write (%s %s), want none", i, c.tool, c.method())
		}
	}
}
