package e2e

import (
	"encoding/json"
	"slices"
	"sort"
)

// AllowedTools are the 16 tools of the GitHub preset, in the order of
// X-MCP-Tools (README §5.2). tools/list must show exactly these
// (docs/design/m4-github-e2e.md §3.6).
var AllowedTools = []string{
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

// stateReasonCompleted is the value of state_reason with which row 23 closes
// the issue; tools/list must list it [guess: §3.5].
const stateReasonCompleted = "completed"

// ToolSchema is what the harness reads of one tool of tools/list: its name,
// the values of the enum of its method argument, and the values of the enum
// of its state_reason argument.
type ToolSchema struct {
	Name         string
	Methods      []string
	StateReasons []string
}

// ParseToolList reads the result of tools/list: {"tools": [{"name": ...,
// "inputSchema": {"properties": {"method": {"enum": [...]}, ...}}}]}. A
// property without an enum gives no values.
func ParseToolList(raw []byte) ([]ToolSchema, error) {
	var res struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]struct {
					Enum []any `json:"enum"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, errUnreadable
	}
	out := make([]ToolSchema, 0, len(res.Tools))
	for _, t := range res.Tools {
		ts := ToolSchema{Name: t.Name}
		ts.Methods = enumStrings(t.InputSchema.Properties["method"].Enum)
		ts.StateReasons = enumStrings(t.InputSchema.Properties["state_reason"].Enum)
		out = append(out, ts)
	}
	return out, nil
}

// enumStrings returns the strings of an enum, in order.
func enumStrings(enum []any) []string {
	var out []string
	for _, v := range enum {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ToolListCheck is the result of row 1.
type ToolListCheck struct {
	// Passed is true when the names are exactly AllowedTools, every method
	// that the table calls is in the schema, and issue_write lists the
	// state_reason of row 23.
	Passed bool

	// The counts, for run.txt. Only counts and the names of this package
	// go to the record (§3.10).
	MissingTools       int
	UnexpectedTools    int
	MissingMethods     int
	UncalledMethods    int
	MissingStateReason bool

	// MissingToolNames and MissingMethodNames are names of the table (the
	// constants of this package). UnexpectedToolNames and
	// UncalledMethodNames come from the server: the harness may show them on
	// the user's terminal, and never writes them to a record.
	MissingToolNames    []string
	MissingMethodNames  []string
	UnexpectedToolNames []string
	UncalledMethodNames []string
}

// CheckToolList checks tools against the table (row 1 of §3.5), records the
// result and, when it passed, opens the first of the two locks of the
// writes. It sends nothing.
func (s *Session) CheckToolList(tools []ToolSchema) ToolListCheck {
	c := checkToolList(tools)
	o := OutcomeOK
	if !c.Passed {
		o = OutcomeUnexpected
		s.Stop()
	}
	s.tracker.Add(RowResult{Step: StepToolList, Purpose: PurposeTest, Outcome: o, Status: StatusNone})
	s.mu.Lock()
	s.toolListPassed = c.Passed
	s.mu.Unlock()
	return c
}

// checkToolList is the pure part of CheckToolList.
func checkToolList(tools []ToolSchema) ToolListCheck {
	var c ToolListCheck
	byName := map[string]ToolSchema{}
	for _, t := range tools {
		if !slices.Contains(AllowedTools, t.Name) {
			c.UnexpectedToolNames = append(c.UnexpectedToolNames, t.Name)
			continue
		}
		if _, dup := byName[t.Name]; dup {
			c.UnexpectedToolNames = append(c.UnexpectedToolNames, t.Name)
			continue
		}
		byName[t.Name] = t
	}
	for _, name := range AllowedTools {
		if _, ok := byName[name]; !ok {
			c.MissingToolNames = append(c.MissingToolNames, name)
		}
	}

	// The methods that the table calls, by tool.
	called := map[string][]string{}
	for st := StepID(0); st < numSteps; st++ {
		info := st.info()
		if info.methodArg && slices.Contains(AllowedTools, info.tool) && !slices.Contains(called[info.tool], info.method) {
			called[info.tool] = append(called[info.tool], info.method)
		}
	}
	tnames := make([]string, 0, len(called))
	for name := range called {
		tnames = append(tnames, name)
	}
	sort.Strings(tnames)
	for _, name := range tnames {
		t, ok := byName[name]
		for _, m := range called[name] {
			if !ok || !slices.Contains(t.Methods, m) {
				c.MissingMethodNames = append(c.MissingMethodNames, name+"."+m)
			}
		}
	}
	for _, name := range AllowedTools {
		t, ok := byName[name]
		if !ok {
			continue
		}
		for _, m := range t.Methods {
			if !slices.Contains(called[name], m) {
				c.UncalledMethodNames = append(c.UncalledMethodNames, name+"."+m)
			}
		}
	}
	if t, ok := byName["issue_write"]; !ok || !slices.Contains(t.StateReasons, stateReasonCompleted) {
		c.MissingStateReason = true
	}

	c.MissingTools = len(c.MissingToolNames)
	c.UnexpectedTools = len(c.UnexpectedToolNames)
	c.MissingMethods = len(c.MissingMethodNames)
	c.UncalledMethods = len(c.UncalledMethodNames)
	c.Passed = c.MissingTools == 0 && c.UnexpectedTools == 0 && c.MissingMethods == 0 && !c.MissingStateReason
	return c
}
