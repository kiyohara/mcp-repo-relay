package e2e

import (
	"os"
	"slices"
	"testing"
)

// readToolList reads testdata/tools-list.json, a tools/list in the form the
// harness reads (made up for the test; not a recording of v2.3.0).
func readToolList(t *testing.T) []ToolSchema {
	t.Helper()
	raw, err := os.ReadFile("testdata/tools-list.json")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := ParseToolList(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// TestCheckToolList: row 1 against the table, in both directions (§3.5,
// §3.6).
func TestCheckToolList(t *testing.T) {
	c := checkToolList(readToolList(t))
	if !c.Passed {
		t.Fatalf("checkToolList(fixture) = %+v, want passed", c)
	}
	// The fixture has one method that the table does not call.
	if c.UncalledMethods != 1 || !slices.Equal(c.UncalledMethodNames, []string{"pull_request_review_write.resolve_thread"}) {
		t.Errorf("uncalled = %d %q, want the one of the fixture", c.UncalledMethods, c.UncalledMethodNames)
	}

	edit := func(f func([]ToolSchema) []ToolSchema) ToolListCheck {
		return checkToolList(f(readToolList(t)))
	}
	if c := edit(func(ts []ToolSchema) []ToolSchema { return append(ts, ToolSchema{Name: "merge_pull_request"}) }); c.Passed || c.UnexpectedTools != 1 {
		t.Errorf("with merge_pull_request: %+v, want a failure", c)
	}
	if c := edit(func(ts []ToolSchema) []ToolSchema { return ts[1:] }); c.Passed || c.MissingTools != 1 {
		t.Errorf("with 15 tools: %+v, want a failure", c)
	}
	if c := edit(func(ts []ToolSchema) []ToolSchema { return append(ts, ts[0]) }); c.Passed {
		t.Errorf("with a tool twice: %+v, want a failure", c)
	}
	if c := edit(func(ts []ToolSchema) []ToolSchema {
		for i := range ts {
			if ts[i].Name == "pull_request_review_write" {
				ts[i].Methods = []string{"create", "submit_pending"}
			}
		}
		return ts
	}); c.Passed || !slices.Equal(c.MissingMethodNames, []string{"pull_request_review_write.delete_pending"}) {
		t.Errorf("without delete_pending: %+v, want a failure that names it", c)
	}
	if c := edit(func(ts []ToolSchema) []ToolSchema {
		for i := range ts {
			if ts[i].Name == "issue_write" {
				ts[i].StateReasons = nil
			}
		}
		return ts
	}); c.Passed || !c.MissingStateReason {
		t.Errorf("without state_reason completed: %+v, want a failure", c)
	}
}

func TestParseToolListRefusesOtherForms(t *testing.T) {
	for _, raw := range []string{"", "[]", `{"tools": {}}`, "not json"} {
		if _, err := ParseToolList([]byte(raw)); err == nil {
			t.Errorf("ParseToolList(%q) succeeded", raw)
		}
	}
}
