package e2e

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// readToolList reads testdata/tools-list.json, a tools/list in the form the
// harness reads (made up for the test; not a recording of v2.3.0).
func readToolList(t *testing.T) []toolSchema {
	t.Helper()
	raw, err := os.ReadFile("testdata/tools-list.json")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := parseToolList(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// TestCheckToolList: row 1 against the table, in both directions (§3.5,
// §3.6), and the counts of what the table does not use (B-1).
func TestCheckToolList(t *testing.T) {
	c := checkToolList(readToolList(t))
	if !c.Passed {
		t.Fatalf("checkToolList(fixture) = %+v, want passed", c)
	}
	// The fixture has one method that the table does not call, and four
	// values of other enums that it does not send (update_pull_request
	// state open, list_issues state CLOSED, issue_write state_reason
	// not_planned and duplicate).
	if c.UncalledMethods != 1 || !slices.Equal(c.UncalledMethodNames, []string{"pull_request_review_write.resolve_thread"}) {
		t.Errorf("uncalled = %d %q, want the one of the fixture", c.UncalledMethods, c.UncalledMethodNames)
	}
	if c.UncalledArgValues != 4 {
		t.Errorf("uncalled argument values = %d, want 4", c.UncalledArgValues)
	}

	edit := func(f func([]toolSchema) []toolSchema) ToolListCheck {
		return checkToolList(f(readToolList(t)))
	}
	if c := edit(func(ts []toolSchema) []toolSchema { return append(ts, toolSchema{name: "merge_pull_request"}) }); c.Passed || c.UnexpectedTools != 1 {
		t.Errorf("with merge_pull_request: %+v, want a failure", c)
	}
	if c := edit(func(ts []toolSchema) []toolSchema { return ts[1:] }); c.Passed || c.MissingTools != 1 {
		t.Errorf("with 15 tools: %+v, want a failure", c)
	}
	if c := edit(func(ts []toolSchema) []toolSchema { return append(ts, ts[0]) }); c.Passed {
		t.Errorf("with a tool twice: %+v, want a failure", c)
	}
	if c := edit(func(ts []toolSchema) []toolSchema {
		for i := range ts {
			if ts[i].name == "pull_request_review_write" {
				ts[i].methods = []string{"create", "submit_pending"}
			}
		}
		return ts
	}); c.Passed || !slices.Equal(c.MissingMethodNames, []string{"pull_request_review_write.delete_pending"}) {
		t.Errorf("without delete_pending: %+v, want a failure that names it", c)
	}
	if c := edit(func(ts []toolSchema) []toolSchema {
		for i := range ts {
			if ts[i].name == "issue_write" {
				delete(ts[i].enums, argStateReason)
			}
		}
		return ts
	}); c.Passed || !c.MissingStateReason {
		t.Errorf("without state_reason completed: %+v, want a failure", c)
	}
}

// TestParseToolListRefusesOtherForms: a result that is not the whole list
// in the form of tools/list is refused; a next page is a part only (B-1). A
// nextCursor of any value, a key twice, a key in another case and an enum
// value that is not a string are refused too: a reader could take them two
// ways.
func TestParseToolListRefusesOtherForms(t *testing.T) {
	for _, raw := range []string{"", "[]", "null", `{"tools": {}}`, `{"tools": null}`, `{}`, "not json", `{"tools": [{"inputSchema": {}}]}`,
		`{"tools": [], "nextCursor": "page-2"}`, `{"tools": [], "nextCursor": 2}`,
		`{"tools": [], "nextCursor": ""}`, `{"tools": [], "nextCursor": null}`, `{"tools": [], "NextCursor": "page-2"}`,
		`{"tools": [], "tools": []}`, `{"Tools": []}`, `{"tools": []} {}`,
		`{"tools": [{"name": "a", "name": "b"}]}`,
		`{"tools": [{"name": "issue_write", "inputSchema": {"properties": {"method": {"enum": ["create", 1]}}}}]}`,
		`{"tools": [{"name": "issue_write", "inputSchema": {"properties": {"method": {"enum": "create"}}}}]}`,
		`{"tools": [{"name": "issue_write", "inputSchema": {"properties": {"method": {"Enum": ["create"]}}}}]}`,
		`{"tools": [{"name": "issue_write", "inputSchema": {"properties": {"method": {"enum": ["create"], "enum": []}}}}]}`,
		`{"tools": [{"name": "issue_write", "inputSchema": {"properties": {"method": "create"}}}]}`,
	} {
		if _, err := parseToolList([]byte(raw)); err == nil {
			t.Errorf("parseToolList(%q) succeeded", raw)
		}
	}
	for _, raw := range []string{`{"tools": []}`, `{"tools": [{"name": "a", "inputSchema": {"type": "object"}}]}`} {
		if _, err := parseToolList([]byte(raw)); err != nil {
			t.Errorf("parseToolList(%q) = %v", raw, err)
		}
	}
}

// TestDecodeJSONRefusesAmbiguity: the reader of every answer refuses what
// could be read two ways (C should-fix).
func TestDecodeJSONRefusesAmbiguity(t *testing.T) {
	for _, raw := range []string{
		`{"state": "open", "state": "closed"}`,
		`{"state": "open", "State": "closed"}`,
		`{"State": "closed"}`,
		`{"labels": [], "LABELS": [{"name": "e2e"}]}`,
		`{"pageInfo": {"hasNextPage": false, "HasNextPage": true}}`,
		`{"head": {"ref": "a", "Ref": "b"}}`,
		`{"number": 1} {"number": 2}`,
		`{"number": 1`,
	} {
		if _, ok := decodeJSON([]byte(raw)); ok {
			t.Errorf("decodeJSON(%q) succeeded", raw)
		}
	}
	for _, raw := range []string{`{"state": "open", "other": 1, "Other2": 2}`, `[{"name": "e2e"}]`, `"text"`} {
		if _, ok := decodeJSON([]byte(raw)); !ok {
			t.Errorf("decodeJSON(%q) failed", raw)
		}
	}
}

// TestCheckToolListWithNextPage: a tools/list with a next page does not
// pass, and fails the gate.
func TestCheckToolListWithNextPage(t *testing.T) {
	h := newHarness(t)
	c := h.s.CheckToolList(toolListJSON(tableTools(), map[string]any{"nextCursor": "page-2"}))
	if c.Passed || !c.Unreadable {
		t.Errorf("CheckToolList = %+v, want unreadable", c)
	}
	if !h.s.Stopped() {
		t.Error("the session is not stopped")
	}
}

// TestFixtureIsValidJSON keeps the fixture in the form of tools/list.
func TestFixtureIsValidJSON(t *testing.T) {
	raw, err := os.ReadFile("testdata/tools-list.json")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(raw) {
		t.Error("testdata/tools-list.json is not valid JSON")
	}
}
