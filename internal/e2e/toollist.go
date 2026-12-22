package e2e

import (
	"slices"
	"sort"
)

// allowedTools are the 16 tools of the GitHub preset, in the order of
// X-MCP-Tools (README §5.2). tools/list must show exactly these
// (docs/design/m4-github-e2e.md §3.6).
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

// The values of enum arguments that the table sends [read: the schemas of
// v2.3.0, as the names of the arguments in steps.go].
const (
	stateReasonCompleted = "completed"
	reviewEventComment   = "COMMENT"
	reviewSideRight      = "RIGHT"
	reviewSubjectLine    = "LINE"
	issueStateOpen       = "OPEN"
	pullStateOpen        = "open"
	stateClosed          = "closed"
)

// sentValues are the values of the enum arguments (other than method) that
// the table sends, by tool and argument. tools/list must list
// state_reason completed (row 23); the other values of every enum are only
// counted (§3.5).
var sentValues = map[string]map[string][]string{
	"list_issues":                   {argState: {issueStateOpen}},
	"list_pull_requests":            {argState: {pullStateOpen}},
	"update_pull_request":           {argState: {stateClosed}},
	"issue_write":                   {argState: {stateClosed}, argStateReason: {stateReasonCompleted}},
	"pull_request_review_write":     {argEvent: {reviewEventComment}},
	"add_comment_to_pending_review": {argSide: {reviewSideRight}, argSubjectType: {reviewSubjectLine}},
}

// toolSchema is what the harness reads of one tool of tools/list: its name,
// the values of the enum of its method argument, and the values of the
// enums of its other arguments.
type toolSchema struct {
	name    string
	methods []string
	enums   map[string][]string
}

// parseToolList reads the result of tools/list: {"tools": [{"name": ...,
// "inputSchema": {"properties": {"method": {"enum": [...]}, ...}}}]}, with
// decodeJSON (no key twice, no key in another case). A result with a
// nextCursor, of any value (null and "" too), is refused: the list may not be
// all there, and row 1 cannot pass on a part of it. A property without an
// enum gives no values; an enum with a value that is not a string, and a
// field of another type, are refused.
func parseToolList(raw []byte) ([]toolSchema, error) {
	v, ok := decodeJSON(raw)
	if !ok {
		return nil, errUnreadable
	}
	res, ok := v.(map[string]any)
	if !ok {
		return nil, errUnreadable
	}
	if _, has := res["nextCursor"]; has {
		return nil, errUnreadable
	}
	tools, err := listField(res, "tools")
	if err != nil {
		return nil, err
	}
	out := make([]toolSchema, 0, len(tools))
	for _, t := range tools {
		name, ok := t["name"].(string)
		if !ok {
			return nil, errUnreadable
		}
		ts := toolSchema{name: name, enums: map[string][]string{}}
		props, err := schemaProperties(t)
		if err != nil {
			return nil, err
		}
		for prop, p := range props {
			values, err := enumStrings(p)
			if err != nil {
				return nil, err
			}
			if prop == "method" {
				ts.methods = values
			} else if len(values) > 0 {
				ts.enums[prop] = values
			}
		}
		out = append(out, ts)
	}
	return out, nil
}

// schemaProperties returns the properties of the input schema of the tool
// t: none when there is no schema or no properties; an error when either is
// not an object, or when a property is not an object.
func schemaProperties(t map[string]any) (map[string]map[string]any, error) {
	raw, has := t["inputSchema"]
	if !has {
		return nil, nil
	}
	schema, ok := raw.(map[string]any)
	if !ok {
		return nil, errUnreadable
	}
	raw, has = schema["properties"]
	if !has {
		return nil, nil
	}
	props, ok := raw.(map[string]any)
	if !ok {
		return nil, errUnreadable
	}
	out := make(map[string]map[string]any, len(props))
	for name, p := range props {
		obj, ok := p.(map[string]any)
		if !ok {
			return nil, errUnreadable
		}
		out[name] = obj
	}
	return out, nil
}

// enumStrings returns the values of the enum of the property p, in order:
// none without an enum, and an error when the enum is not a list of strings.
func enumStrings(p map[string]any) ([]string, error) {
	raw, has := p["enum"]
	if !has {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errUnreadable
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok {
			return nil, errUnreadable
		}
		out = append(out, s)
	}
	return out, nil
}

// ToolListCheck is the result of row 1.
type ToolListCheck struct {
	// Passed is true when the list was read whole, the names are exactly the
	// 16 tools, every method that the table calls is in the schema, and
	// issue_write lists the state_reason of row 23.
	Passed bool
	// Unreadable is true when the result could not be read (or had a next
	// page).
	Unreadable bool

	// The counts, for run.txt. Only counts and the names of this package
	// go to the record (§3.10).
	MissingTools       int
	UnexpectedTools    int
	MissingMethods     int
	UncalledMethods    int
	UncalledArgValues  int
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

// CheckToolList reads raw, the result of tools/list, and checks it against
// the table (row 1 of §3.5). It records the result and, when it passed,
// opens the first of the two locks of the writes. It sends nothing. It runs
// once per session: a second call, and a check that does not pass, fail the
// gate for the rest of the session.
func (s *Session) CheckToolList(raw []byte) ToolListCheck {
	s.mu.Lock()
	first := !s.toolListRan && !s.finished
	s.toolListRan = true
	s.mu.Unlock()

	var c ToolListCheck
	fail := AnswerFailure{kind: failNoMatch}
	if tools, err := parseToolList(raw); err != nil {
		c.Unreadable = true
		fail = failureOf(err)
	} else {
		c = checkToolList(tools)
	}
	if !first {
		c.Passed = false
	}
	o := OutcomeOK
	if c.Passed {
		fail = AnswerFailure{}
	} else {
		o = OutcomeUnexpected
		s.failGate()
	}
	s.tracker.add(RowResult{Step: StepToolList, Purpose: PurposeTest, Outcome: o, Failure: fail, Status: StatusNone})
	if c.Passed {
		s.mu.Lock()
		s.toolListPassed = !s.gateFailed
		s.mu.Unlock()
	}
	return c
}

// calledMethods returns the methods that the table calls, by tool.
func calledMethods() map[string][]string {
	called := map[string][]string{}
	for st := StepID(0); st < numSteps; st++ {
		info := st.info()
		if info.methodArg && slices.Contains(allowedTools, info.tool) && !slices.Contains(called[info.tool], info.method) {
			called[info.tool] = append(called[info.tool], info.method)
		}
	}
	return called
}

// checkToolList is the pure part of CheckToolList.
func checkToolList(tools []toolSchema) ToolListCheck {
	var c ToolListCheck
	byName := map[string]toolSchema{}
	for _, t := range tools {
		if !slices.Contains(allowedTools, t.name) {
			c.UnexpectedToolNames = append(c.UnexpectedToolNames, t.name)
			continue
		}
		if _, dup := byName[t.name]; dup {
			c.UnexpectedToolNames = append(c.UnexpectedToolNames, t.name)
			continue
		}
		byName[t.name] = t
	}
	for _, name := range allowedTools {
		if _, ok := byName[name]; !ok {
			c.MissingToolNames = append(c.MissingToolNames, name)
		}
	}

	called := calledMethods()
	tnames := make([]string, 0, len(called))
	for name := range called {
		tnames = append(tnames, name)
	}
	sort.Strings(tnames)
	for _, name := range tnames {
		t, ok := byName[name]
		for _, m := range called[name] {
			if !ok || !slices.Contains(t.methods, m) {
				c.MissingMethodNames = append(c.MissingMethodNames, name+"."+m)
			}
		}
	}
	for _, name := range allowedTools {
		t, ok := byName[name]
		if !ok {
			continue
		}
		for _, m := range t.methods {
			if !slices.Contains(called[name], m) {
				c.UncalledMethodNames = append(c.UncalledMethodNames, name+"."+m)
			}
		}
		for arg, values := range t.enums {
			for _, v := range values {
				if !slices.Contains(sentValues[name][arg], v) {
					c.UncalledArgValues++
				}
			}
		}
	}
	if t, ok := byName["issue_write"]; !ok || !slices.Contains(t.enums[argStateReason], stateReasonCompleted) {
		c.MissingStateReason = true
	}

	c.MissingTools = len(c.MissingToolNames)
	c.UnexpectedTools = len(c.UnexpectedToolNames)
	c.MissingMethods = len(c.MissingMethodNames)
	c.UncalledMethods = len(c.UncalledMethodNames)
	c.Passed = c.MissingTools == 0 && c.UnexpectedTools == 0 && c.MissingMethods == 0 && !c.MissingStateReason
	return c
}
