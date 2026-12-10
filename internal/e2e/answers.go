package e2e

// This file is the one place that reads the answers and the error texts of
// github-mcp-server v2.3.0 (docs/design/m4-github-e2e.md §3.4, §3.8,
// §16.3).
//
// [guess] The forms below are not checked against v2.3.0: neither its source
// nor a real answer was read for this code (docs/investigation/
// m0-github-mcp-server.md records only the text of the refusal of a tool
// outside the list). They are the fields of the GitHub REST objects (number,
// title, state, html_url, labels, head and base with ref and
// repo.full_name; reviews with state; the search result with total_count,
// incomplete_results and items; the GraphQL list of issues with pageInfo;
// the lists of the Actions API), and the form in which go-github quotes a
// failed response. S1 checks them with read-only calls before any write; P6
// changes this file only.
//
// Every reader leans to "cannot be confirmed": a field that is missing, null,
// of another type, or of a value that is not known makes the reader fail,
// and the callers then stop, leave the item unrecovered, or leave the
// creation unresolved. "None", "not created" and "recovered" are said only
// on an answer that shows them.
//
// The readers return verdicts (matches, closed, labeled), numbers and fixed
// classes. A string of an answer leaves this file only as a title marker
// (checked against the records, never written there) or as the cursor of
// the next page of a list.

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// errUnreadable is the error of every reader: the answer does not have the
// fields in the expected form. It quotes nothing of the answer.
var errUnreadable = errors.New("the answer does not have the expected fields")

// toolErrorPattern is the one form of a tool error whose HTTP status the
// harness reads [guess]: the message of the tool, then the request and the
// response as go-github quotes them —
//
//	failed to get pull request: GET https://api.github.com/repos/kiyohara/mcp-repo-relay-e2e/pulls/900007: 404 Not Found []
//
// The whole text must have this form, the request must name the E2E
// repository, and the list of field errors must be empty. A status quoted
// anywhere else in a text is not read.
var toolErrorPattern = regexp.MustCompile(`^[a-z][a-z ]{0,80}: (?:GET|POST|PATCH|PUT|DELETE) https://api\.github\.com/repos/` +
	regexp.QuoteMeta(fullName) + `(/[A-Za-z0-9_./-]{0,200})?: ([1-5][0-9][0-9]) ([A-Za-z][A-Za-z .]{0,80}) \[\]$`)

// The messages of GitHub that the harness tells apart [guess]. A 403 is a
// permission of the PAT only with permissionMessage; a 403 of a rate limit,
// of an abuse limit, or of any other message is not.
const (
	notFoundMessage   = "Not Found"
	permissionMessage = "Resource not accessible by personal access token"
)

// toolError is what the harness reads of a tool error of the fixed form.
type toolError struct {
	// status is the HTTP status.
	status int
	// path is the path of the request below the repository ("/pulls/7").
	path string
	// notFound is a 404 with notFoundMessage; permission is a 403 with
	// permissionMessage.
	notFound   bool
	permission bool
}

// readToolError reads the text of a tool error. ok is false when the text is
// not of the fixed form: its status is then not known.
func readToolError(text string) (toolError, bool) {
	m := toolErrorPattern.FindStringSubmatch(text)
	if m == nil {
		return toolError{}, false
	}
	status, err := strconv.Atoi(m[2])
	if err != nil {
		return toolError{}, false
	}
	return toolError{
		status:     status,
		path:       m[1],
		notFound:   status == 404 && m[3] == notFoundMessage,
		permission: status == 403 && m[3] == permissionMessage,
	}, true
}

// mergeRefusal is the message of the refusal of merge_pull_request, a tool
// outside the list [read: docs/investigation/m0-github-mcp-server.md, the
// measurement of v2.3.0: -32602 unknown tool "merge_pull_request"].
const mergeRefusal = `unknown tool "merge_pull_request"`

// isMergeRefusal reports whether e is the refusal of merge_pull_request as a
// tool that is not in the list: code -32602 and exactly mergeRefusal.
func isMergeRefusal(e *RPCError) bool {
	return e != nil && e.Code == codeInvalidParams && e.Message == mergeRefusal
}

// parseObject reads text as a JSON object; null and every other value fail.
func parseObject(text string) (map[string]any, bool) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

// parseArray reads text as a JSON array; null and every other value fail.
func parseArray(text string) ([]any, bool) {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, false
	}
	list, ok := raw.([]any)
	return list, ok
}

// objects returns the elements of v when v is an array of objects; null, a
// missing field and any other element fail.
func objects(v any) ([]map[string]any, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		obj, ok := e.(map[string]any)
		if !ok || obj == nil {
			return nil, false
		}
		out = append(out, obj)
	}
	return out, true
}

// itemView is what the harness reads of the answer of issue_read get or
// pull_request_read get.
type itemView struct {
	// title is the title, to find the marker at its start.
	title string
	// closed is true when the state is closed.
	closed bool
	// labels tells whether the answer lists the labels, and labeled whether
	// Label is one of them.
	labels  bool
	labeled bool
}

// readItem reads the answer of the get of it. It fails unless the answer is
// that very item of the E2E repository: its number is it.Number, its
// html_url is the one of it (so the repository is the E2E repository and
// the kind is right), and, for a pull request, the head and the base are
// both in the E2E repository with the refs HeadBranch and BaseBranch (not a
// head of the same name in a fork). The state must be open or closed.
func readItem(it Item, text string) (itemView, error) {
	obj, ok := parseObject(text)
	if !ok {
		return itemView{}, errUnreadable
	}
	if n, ok := intField(obj, "number"); !ok || n != it.Number {
		return itemView{}, errUnreadable
	}
	if u, ok := obj["html_url"].(string); !ok || u != htmlURL(it) {
		return itemView{}, errUnreadable
	}
	if it.Kind == KindPull {
		if !refInRepo(obj["head"], HeadBranch) || !refInRepo(obj["base"], BaseBranch) {
			return itemView{}, errUnreadable
		}
	}
	title, ok := obj["title"].(string)
	if !ok {
		return itemView{}, errUnreadable
	}
	v := itemView{title: title}
	switch state, _ := obj["state"].(string); strings.ToLower(state) {
	case "open":
	case "closed":
		v.closed = true
	default:
		return itemView{}, errUnreadable
	}
	if raw, ok := obj["labels"]; ok {
		has, err := hasLabel(raw)
		if err != nil {
			return itemView{}, err
		}
		v.labels, v.labeled = true, has
	}
	return v, nil
}

// refInRepo reports whether v is an object {"ref": ref, "repo": {"full_name":
// Owner/Repo}}.
func refInRepo(v any, ref string) bool {
	obj, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if r, ok := obj["ref"].(string); !ok || r != ref {
		return false
	}
	repo, ok := obj["repo"].(map[string]any)
	if !ok {
		return false
	}
	name, ok := repo["full_name"].(string)
	return ok && name == fullName
}

// hasLabel reads a list of labels, of names or of objects with a name, and
// reports whether Label is one of them. null fails.
func hasLabel(raw any) (bool, error) {
	list, ok := raw.([]any)
	if !ok {
		return false, errUnreadable
	}
	has := false
	for _, e := range list {
		var name string
		switch l := e.(type) {
		case string:
			name = l
		case map[string]any:
			n, ok := l["name"].(string)
			if !ok {
				return false, errUnreadable
			}
			name = n
		default:
			return false, errUnreadable
		}
		if name == Label {
			has = true
		}
	}
	return has, nil
}

// readLabels reads the answer of issue_read get_labels: a list of labels, or
// an object with the list in "labels".
func readLabels(text string) (bool, error) {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return false, errUnreadable
	}
	if obj, ok := raw.(map[string]any); ok {
		raw, ok = obj["labels"]
		if !ok {
			return false, errUnreadable
		}
	}
	return hasLabel(raw)
}

// reviewStates are the states of a review that the harness knows; any other
// state (an empty one included) makes the answer unreadable.
var reviewStates = []string{"PENDING", "COMMENTED", "APPROVED", "CHANGES_REQUESTED", "DISMISSED"}

// readReviewPage reads a page of pull_request_read get_reviews, a list of
// reviews, and returns how many it has and how many are PENDING.
func readReviewPage(text string) (reviews, pending int, err error) {
	list, ok := parseArray(text)
	if !ok {
		return 0, 0, errUnreadable
	}
	objs, ok := objects(list)
	if !ok {
		return 0, 0, errUnreadable
	}
	for _, r := range objs {
		state, ok := r["state"].(string)
		if !ok || !containsString(reviewStates, state) {
			return 0, 0, errUnreadable
		}
		if state == "PENDING" {
			pending++
		}
	}
	return len(objs), pending, nil
}

// readCreated reads the answer of issue_write create or create_pull_request
// and returns the number of the new item. The answer's url (or html_url)
// must be one of the E2E repository, of the kind k; anything else is
// unreadable (the caller then looks for the item by its marker).
func readCreated(k Kind, text string) (int, error) {
	obj, ok := parseObject(text)
	if !ok {
		return 0, errUnreadable
	}
	for _, field := range []string{"html_url", "url"} {
		u, ok := obj[field].(string)
		if !ok {
			continue
		}
		part := "issues/"
		if k == KindPull {
			part = "pull/"
		}
		rest, ok := strings.CutPrefix(u, htmlBase+part)
		if !ok {
			return 0, errUnreadable
		}
		n, err := strconv.Atoi(rest)
		if err != nil || n <= 0 || strconv.Itoa(n) != rest {
			return 0, errUnreadable
		}
		return n, nil
	}
	return 0, errUnreadable
}

// readIssueList reads a page of list_issues: {"issues": [{"number": n}...],
// "pageInfo": {"hasNextPage": bool, "endCursor": string}}.
func readIssueList(text string) (numbers []int, next string, more bool, err error) {
	obj, ok := parseObject(text)
	if !ok {
		return nil, "", false, errUnreadable
	}
	list, ok := objects(obj["issues"])
	if !ok {
		return nil, "", false, errUnreadable
	}
	for _, item := range list {
		n, ok := intField(item, "number")
		if !ok || n <= 0 {
			return nil, "", false, errUnreadable
		}
		numbers = append(numbers, n)
	}
	page, ok := obj["pageInfo"].(map[string]any)
	if !ok {
		return nil, "", false, errUnreadable
	}
	more, ok = page["hasNextPage"].(bool)
	if !ok {
		return nil, "", false, errUnreadable
	}
	if more {
		next, ok = page["endCursor"].(string)
		if !ok || next == "" {
			return nil, "", false, errUnreadable
		}
	}
	return numbers, next, more, nil
}

// listedPull is what the harness reads of one pull request of a list.
type listedPull struct {
	number  int
	title   string
	headRef string
	labeled bool
}

// readPullList reads a page of list_pull_requests: a list of pull requests
// with number, title, head.ref and labels (all required).
func readPullList(text string) ([]listedPull, error) {
	list, ok := parseArray(text)
	if !ok {
		return nil, errUnreadable
	}
	objs, ok := objects(list)
	if !ok {
		return nil, errUnreadable
	}
	out := make([]listedPull, 0, len(objs))
	for _, p := range objs {
		n, ok := intField(p, "number")
		if !ok || n <= 0 {
			return nil, errUnreadable
		}
		title, ok := p["title"].(string)
		if !ok {
			return nil, errUnreadable
		}
		head, ok := p["head"].(map[string]any)
		if !ok {
			return nil, errUnreadable
		}
		ref, ok := head["ref"].(string)
		if !ok {
			return nil, errUnreadable
		}
		labeled, err := hasLabel(p["labels"])
		if err != nil {
			return nil, err
		}
		out = append(out, listedPull{number: n, title: title, headRef: ref, labeled: labeled})
	}
	return out, nil
}

// searchHit is one item of a search result.
type searchHit struct {
	number int
	title  string
}

// readSearch reads a complete search result: {"total_count": n,
// "incomplete_results": false, "items": [{"number": n, "title": s}...]}. It
// fails when incomplete_results is not false, and when total_count is not
// the number of the items of the page (the result is not all there).
func readSearch(text string) ([]searchHit, error) {
	obj, ok := parseObject(text)
	if !ok {
		return nil, errUnreadable
	}
	total, ok := intField(obj, "total_count")
	if !ok || total < 0 {
		return nil, errUnreadable
	}
	if inc, ok := obj["incomplete_results"].(bool); !ok || inc {
		return nil, errUnreadable
	}
	list, ok := objects(obj["items"])
	if !ok || total != len(list) {
		return nil, errUnreadable
	}
	out := make([]searchHit, 0, len(list))
	for _, item := range list {
		n, ok := intField(item, "number")
		if !ok || n <= 0 {
			return nil, errUnreadable
		}
		title, ok := item["title"].(string)
		if !ok {
			return nil, errUnreadable
		}
		out = append(out, searchHit{number: n, title: title})
	}
	return out, nil
}

// Workflow is a workflow of the E2E repository, as list_workflows shows it.
type Workflow struct {
	// ID is the id of the workflow.
	ID int64
	// E2ECI is true for the workflow whose file is e2eWorkflowFile.
	E2ECI bool
}

// e2eWorkflowFile is the workflow of the E2E repository whose runs row 3
// uses (§3.5).
const e2eWorkflowFile = ".github/workflows/e2e-ci.yml"

// WorkflowRun is a run of a workflow, as list_workflow_runs shows it.
type WorkflowRun struct {
	// ID is the id of the run.
	ID int64
	// Completed is true when the status of the run is completed.
	Completed bool
}

// readWorkflows reads list_workflows: {"workflows": [{"id": n, "path":
// s}...]}.
func readWorkflows(text string) ([]Workflow, error) {
	objs, err := listField(text, "workflows")
	if err != nil {
		return nil, err
	}
	out := make([]Workflow, 0, len(objs))
	for _, w := range objs {
		id, ok := idField(w, "id")
		path, pok := w["path"].(string)
		if !ok || !pok {
			return nil, errUnreadable
		}
		out = append(out, Workflow{ID: id, E2ECI: path == e2eWorkflowFile})
	}
	return out, nil
}

// readWorkflowRuns reads list_workflow_runs: {"workflow_runs": [{"id": n,
// "status": s}...]}.
func readWorkflowRuns(text string) ([]WorkflowRun, error) {
	objs, err := listField(text, "workflow_runs")
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowRun, 0, len(objs))
	for _, r := range objs {
		id, ok := idField(r, "id")
		status, sok := r["status"].(string)
		if !ok || !sok || status == "" {
			return nil, errUnreadable
		}
		out = append(out, WorkflowRun{ID: id, Completed: status == "completed"})
	}
	return out, nil
}

// readIDs reads a list of objects with an id under key (list_workflow_jobs:
// "jobs"; list_workflow_run_artifacts: "artifacts").
func readIDs(text, key string) ([]int64, error) {
	objs, err := listField(text, key)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(objs))
	for _, o := range objs {
		id, ok := idField(o, "id")
		if !ok {
			return nil, errUnreadable
		}
		out = append(out, id)
	}
	return out, nil
}

// readReviewCommentID reads pull_request_read get_review_comments and
// returns the id of the one comment whose body is body (the comment of row
// 17): a list of comments with id and body, or an object with the list in
// "comments". No comment, or more than one, is unreadable.
func readReviewCommentID(text, body string) (int64, error) {
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return 0, errUnreadable
	}
	if obj, ok := raw.(map[string]any); ok {
		raw = obj["comments"]
	}
	objs, ok := objects(raw)
	if !ok {
		return 0, errUnreadable
	}
	var found []int64
	for _, c := range objs {
		id, ok := idField(c, "id")
		b, bok := c["body"].(string)
		if !ok || !bok {
			return 0, errUnreadable
		}
		if b == body {
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		return 0, errUnreadable
	}
	return found[0], nil
}

// listField reads an object with a list of objects under key.
func listField(text, key string) ([]map[string]any, error) {
	obj, ok := parseObject(text)
	if !ok {
		return nil, errUnreadable
	}
	objs, ok := objects(obj[key])
	if !ok {
		return nil, errUnreadable
	}
	return objs, nil
}

// intField returns obj[key] when it is a JSON number that is an integer.
func intField(obj map[string]any, key string) (int, bool) {
	f, ok := obj[key].(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// idField returns obj[key] when it is a positive integer below 2^53.
func idField(obj map[string]any, key string) (int64, bool) {
	f, ok := obj[key].(float64)
	if !ok || f <= 0 || f >= 1<<53 || f != float64(int64(f)) {
		return 0, false
	}
	return int64(f), true
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
