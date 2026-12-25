package e2e

// This file is the one place that reads the answers and the error texts of
// github-mcp-server v2.3.0 (docs/dev/design/m4-github-e2e/ §3.4, §3.8,
// §16.3).
//
// [read] The forms below are those of the source of v2.3.0 (its handlers in
// pkg/github, and the types of google/go-github v92 that they marshal) for a
// client of the protocol version that the harness sends (2025-06-18: a tool
// answers with its own JSON as text). Each reader names its source. A form
// that no source shows is not taken, not even next to the one that it does
// show. What the source cannot tell (what GitHub itself answers) is marked
// [not in the source].
//
// Every reader leans to "cannot be confirmed": a field that is missing, null,
// of another type, or of a value that is not known makes the reader fail,
// and the callers then stop, leave the item unrecovered, or leave the
// creation unresolved. A missing field is read as "none" only where the
// source drops the field of an empty value (omitempty). "None", "not
// created" and "recovered" are said only on an answer that shows them.
//
// The readers return verdicts (matches, closed, labeled), numbers and fixed
// classes; their errors are AnswerFailure, fixed words. A string of an answer
// leaves this file only as a title, whose marker the callers compare with the
// markers of the records (what they keep and write is the marker of the
// record that it matched, never the text of the answer), or as the cursor of
// the next page of a list.
//
// Every JSON answer is read by decodeJSON, which refuses what a reader could
// take two ways: an object with the same key twice, two keys that differ only
// in case, or a key that differs only in case from a name that a reader
// reads.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// strictNames are the names of the fields that the readers read. An object
// with a key that is one of them in another case is refused: the reader
// would not see it, and a decoder that ignores case would. They are also the
// only names that an AnswerFailure writes.
var strictNames = []string{
	"state", "labels", "name", "number", "html_url", "url", "title", "head",
	"base", "ref", "repo", "full_name", "pageInfo", "hasNextPage",
	"endCursor", "total_count", "incomplete_results", "items", "issues",
	"tools", "nextCursor", "inputSchema", "properties", "enum", "id", "body",
	"comments", "workflows", "workflow_runs", "path", "status", "jobs",
	"artifacts", "review_threads", "totalCount",
}

// decodeJSON reads text as one JSON value: objects as map[string]any, arrays
// as []any, numbers as json.Number (their text, read by integer). It fails on
// anything that is not one whole JSON value, on an object with two keys that
// are equal when case is ignored, and on a key that is one of strictNames in
// another case.
func decodeJSON(text []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return v, true
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch d {
	case '{':
		obj := map[string]any{}
		folded := map[string]bool{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, ok := kt.(string)
			if !ok {
				return nil, errUnreadable
			}
			low := strings.ToLower(k)
			if folded[low] {
				return nil, errUnreadable
			}
			folded[low] = true
			for _, name := range strictNames {
				if k != name && strings.EqualFold(k, name) {
					return nil, errUnreadable
				}
			}
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			obj[k] = v
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return obj, nil
	case '[':
		list := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return list, nil
	}
	return nil, errUnreadable
}

// errUnreadable is the error of an answer that does not have the fields in
// the expected form, without a reason (see AnswerFailure for one with a
// reason). It quotes nothing of the answer.
var errUnreadable = errors.New("the answer does not have the expected fields")

// toolErrorPattern is the one form of a tool error whose HTTP status the
// harness reads: the message of the tool, then the request and the response
// as go-github quotes them —
//
//	failed to get pull request: GET https://api.github.com/repos/kiyohara/mcp-repo-relay-e2e/pulls/900007: 404 Not Found []
//
// [read] pkg/errors NewGitHubAPIErrorResponse ("<message>: <error>") and
// go-github ErrorResponse.Error ("<method> <URL>: <status> <message>
// <errors>"). The URL keeps its query, so the errors of a call with a page
// (get_check_runs, the lists) have one: "...check-runs?page=1&per_page=30:
// 403 ...". The messages start with "failed to" or "Failed to", and one has a
// hyphen ("failed to list sub-issues").
//
// The whole text must have this form, the request must name the E2E
// repository, and the list of field errors must be empty. A status quoted
// anywhere else in a text is not read. The HTTP method is kept: "there is
// no such item" is read only from a GET.
var toolErrorPattern = regexp.MustCompile(`^[Ff]ailed to [a-z][a-z -]{0,80}: (GET|POST|PATCH|PUT|DELETE) https://api\.github\.com/repos/` +
	regexp.QuoteMeta(fullName) + `(/[A-Za-z0-9_./-]{0,200})?(\?[A-Za-z0-9_=&%.+-]{0,200})?: ([1-5][0-9][0-9]) ([A-Za-z][A-Za-z .]{0,80}) \[\]$`)

// The messages of GitHub that the harness tells apart [not in the source;
// the run of 2026-12-22 showed notFoundMessage]. A 403 is a permission of the
// PAT only with permissionMessage; a 403 of a rate limit, of an abuse limit,
// or of any other message is not.
const (
	notFoundMessage   = "Not Found"
	permissionMessage = "Resource not accessible by personal access token"
)

// artifactNotFound is the whole text of the tool error of
// download_workflow_run_artifact on an artifact that is not there. [read]
// downloadWorkflowArtifact (pkg/github/actions.go) and go-github
// DownloadArtifact, which reads a redirect itself: any other status is
// "unexpected status code: <status>", without the request. That GitHub
// answers 404 is [not in the source]; another status is another text, and an
// unexpected failure.
const artifactNotFound = "failed to get artifact download URL: unexpected status code: 404 Not Found"

// toolError is what the harness reads of a tool error of the fixed form.
type toolError struct {
	// method is the HTTP method of the request.
	method string
	// status is the HTTP status.
	status int
	// path is the path of the request below the repository ("/pulls/7"),
	// and query is true when the request had a query.
	path  string
	query bool
	// notFound is a 404 with notFoundMessage on a GET without a query (the
	// get of one item); permission is a 403 with permissionMessage.
	notFound   bool
	permission bool
}

// readToolError reads the text of a tool error. ok is false when the text is
// not of the fixed form: its status is then not known. The errors of the
// tools that go through GraphQL (list_issues, the labels, the reviews and
// their comments, the draft, the state of an issue) name no request [read:
// NewGitHubGraphQLErrorResponse], and neither do those of the searches name
// the repository: they are never read as a 403 of a permission or as "not
// there", and their rows are unexpected failures (but for the one of
// messageConvertToDraft, see classify).
func readToolError(text string) (toolError, bool) {
	m := toolErrorPattern.FindStringSubmatch(text)
	if m == nil {
		return toolError{}, false
	}
	status, err := strconv.Atoi(m[4])
	if err != nil {
		return toolError{}, false
	}
	return toolError{
		method:     m[1],
		status:     status,
		path:       m[2],
		query:      m[3] != "",
		notFound:   m[1] == "GET" && m[3] == "" && status == 404 && m[5] == notFoundMessage,
		permission: status == 403 && m[5] == permissionMessage,
	}, true
}

// The readers below only choose the fixed words of a failure (failure.go), and
// the status of readFieldErrors its http_status. None of them makes a
// creation "not created" (isClearRefusal takes the fixed form only).

// fieldErrorsPattern is toolErrorPattern with a list of field errors that is
// not empty. [read] go-github ErrorResponse.Error writes the list with %+v:
// "[{Resource:... Field:... Code:... Message:...}]". v2.3.0 rewrites a 422
// (isValidationError), so this is the form of the other statuses only.
var fieldErrorsPattern = regexp.MustCompile(`(?s)` + strings.TrimSuffix(toolErrorPattern.String(), `\[\]$`) + `\[\{.*\}\]$`)

// readFieldErrors returns the status of a tool error of the form of
// fieldErrorsPattern. Nothing of the list is read.
func readFieldErrors(text string) (int, bool) {
	m := fieldErrorsPattern.FindStringSubmatch(text)
	if m == nil {
		return StatusNone, false
	}
	status, err := strconv.Atoi(m[4])
	return status, err == nil
}

// The text that v2.3.0 makes of a 422 of GitHub: the message of the tool, then
// the message of GitHub and one line for each field error. [read] pkg/errors
// formatGitHubValidationError, for a 422 only: "<message>" in the first line,
// "<resource>.<field> (<code>): <message>" in the others, each part left out
// when GitHub does not send it, or the fixed text when it sends none. The
// request and the status are dropped. That GitHub's message is "Validation
// Failed" is [not in the source].
var (
	validationHead   = regexp.MustCompile(`^[Ff]ailed to [a-z][a-z -]{0,80}: (GitHub API validation failed$|Validation Failed(\n|$))`)
	validationDetail = regexp.MustCompile(`(?s)^[Ff]ailed to [a-z][a-z -]{0,80}: .*\n[A-Za-z_]+(\.[A-Za-z_]+)? \([a-z_]+\)(: [^\n]*)?(\n|$)`)
)

// isValidationError reports whether text is the tool error of a 422 that
// v2.3.0 rewrote.
func isValidationError(text string) bool {
	return validationHead.MatchString(text) || validationDetail.MatchString(text)
}

// messageConvertToDraft is the message of update_pull_request when the
// mutation that makes a pull request a draft fails.
const messageConvertToDraft = "Failed to convert pull request to draft"

// graphQLMessages are the messages of the tools of the table for an error of
// GraphQL. [read] The calls of NewGitHubGraphQLErrorResponse in
// pkg/github/issues.go and pullrequests.go. The mutations of
// pull_request_review_write (create, delete_pending) and of
// add_comment_to_pending_review return the text of GraphQL without a message:
// such an error stays a tool-error.
var graphQLMessages = map[string][]string{
	"issue_read":          {"failed to get issue parent", "Failed to get issue labels"},
	"issue_write":         {"Failed to find issues", "Failed to reopen issue", "Failed to close issue"},
	"list_issues":         {"failed to list issues"},
	"search_issues":       {"failed to search issues: failed to fetch issue field values"},
	"pull_request_read":   {"failed to get pull request review threads"},
	"update_pull_request": {"Failed to find pull request", messageConvertToDraft, "Failed to mark pull request ready for review"},
	"pull_request_review_write": {"failed to get pull request", "failed to get current user",
		"failed to get pending pull request reviews", "failed to submit pull request review"},
	"add_comment_to_pending_review": {"failed to get current user", "failed to get pending pull request reviews"},
}

// graphQLRefusal is the whole text of the tool error with message when
// GraphQL refuses the request for a missing permission. [read]
// NewGitHubGraphQLErrorResponse writes "<message>: <error>", and the error of
// shurcooL/graphql is the message of the first error of the answer, without
// its type. That GitHub's message is permissionMessage is [not in the
// source].
func graphQLRefusal(message string) string { return message + ": " + permissionMessage }

// isGraphQLRefusal reports whether text is a graphQLRefusal of tool.
func isGraphQLRefusal(tool, text string) bool {
	return slices.ContainsFunc(graphQLMessages[tool], func(m string) bool { return text == graphQLRefusal(m) })
}

// isClearRefusal reports whether te refuses the creation of kind k in a way
// that shows that nothing was made: the POST of the creation itself (to
// /issues or /pulls of the E2E repository) answered with the 403 of a missing
// permission of the PAT. Every other error (another status, a 5xx or a
// timeout that may come after GitHub created the item, a text of another
// form) leaves the creation unresolved (§3.5).
func isClearRefusal(k Kind, te toolError) bool {
	path := "/issues"
	if k == KindPull {
		path = "/pulls"
	}
	return te.method == "POST" && te.path == path && !te.query && te.permission
}

// mergeRefusal is the message of the refusal of merge_pull_request, a tool
// outside the list [read: docs/dev/investigation/m0-github-mcp-server.md, the
// measurement of v2.3.0: -32602 unknown tool "merge_pull_request"].
const mergeRefusal = `unknown tool "merge_pull_request"`

// isMergeRefusal reports whether r is the refusal of merge_pull_request as a
// tool that is not in the list: a JSON-RPC error of code -32602 and exactly
// mergeRefusal, and no result member besides it, not even an empty one
// (HasResult; an answer with both is not one answer, and is not read as a
// refusal).
func isMergeRefusal(r Reply) bool {
	e := r.RPCError
	return e != nil && !r.HasResult && !r.IsError && r.Text == "" && e.Code == codeInvalidParams && e.Message == mergeRefusal
}

// parseObject reads text as a JSON object; null and every other value fail.
func parseObject(text string) (map[string]any, error) {
	v, ok := decodeJSON([]byte(text))
	if !ok {
		return nil, AnswerFailure{kind: failNotJSON}
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, AnswerFailure{kind: failNotObject}
	}
	return obj, nil
}

// parseArray reads text as a JSON array of objects; null and every other
// value fail.
func parseArray(text string) ([]map[string]any, error) {
	v, ok := decodeJSON([]byte(text))
	if !ok {
		return nil, AnswerFailure{kind: failNotJSON}
	}
	list, ok := v.([]any)
	if !ok {
		return nil, AnswerFailure{kind: failNotArray}
	}
	return objects(list)
}

// objects returns the elements of list, which must all be objects.
func objects(list []any) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		obj, ok := e.(map[string]any)
		if !ok {
			return nil, AnswerFailure{kind: failItem}
		}
		out = append(out, obj)
	}
	return out, nil
}

// fieldOf returns obj[key], which must be there and of the JSON type T.
func fieldOf[T any](obj map[string]any, key string) (T, error) {
	var zero T
	v, has := obj[key]
	if !has {
		return zero, missing(key)
	}
	t, ok := v.(T)
	if !ok {
		return zero, badType(key, v)
	}
	return t, nil
}

func stringField(obj map[string]any, key string) (string, error) { return fieldOf[string](obj, key) }

func objectField(obj map[string]any, key string) (map[string]any, error) {
	return fieldOf[map[string]any](obj, key)
}

// listField returns obj[key], a list of objects.
func listField(obj map[string]any, key string) ([]map[string]any, error) {
	list, err := fieldOf[[]any](obj, key)
	if err != nil {
		return nil, err
	}
	return objects(list)
}

// omittedList returns obj[key], a list of objects that the source drops when
// it is empty (omitempty). A missing list is an empty one only when
// total_count is there and 0; null is not, and neither is an empty list, which
// the source never writes.
func omittedList(obj map[string]any, key string) ([]map[string]any, error) {
	if _, has := obj[key]; has {
		list, err := listField(obj, key)
		if err == nil && len(list) == 0 {
			return nil, badValue(key)
		}
		return list, err
	}
	total, has := obj["total_count"]
	if !has {
		return nil, missing(key)
	}
	if n, ok := integer(total); !ok || n != 0 {
		return nil, AnswerFailure{kind: failCount}
	}
	return nil, nil
}

// countedList returns obj[key], a page of a list that is always there, next
// to total_count, the number of the items of all pages. An empty page with a
// count, and a count below the page, are refused: "none" must not be read from
// an answer that says that there are some.
func countedList(obj map[string]any, key string) ([]map[string]any, error) {
	list, err := listField(obj, key)
	if err != nil {
		return nil, err
	}
	total, err := intField(obj, "total_count")
	if err != nil {
		return nil, err
	}
	if total < len(list) || (total > 0 && len(list) == 0) {
		return nil, AnswerFailure{kind: failCount}
	}
	return list, nil
}

// wholeList returns obj[key], a list that must be all there: as long as the
// count obj[count].
func wholeList(obj map[string]any, key, count string) ([]map[string]any, error) {
	list, err := listField(obj, key)
	if err != nil {
		return nil, err
	}
	total, err := intField(obj, count)
	if err != nil {
		return nil, err
	}
	if total != len(list) {
		return nil, AnswerFailure{kind: failCount}
	}
	return list, nil
}

// itemView is what the harness reads of the answer of issue_read get or
// pull_request_read get.
type itemView struct {
	// title is the title, to find the marker at its start.
	title string
	// closed is true when the state is closed.
	closed bool
	// labeled is true when Label is one of the labels.
	labeled bool
}

// readItem reads the answer of the get of it. It fails unless the answer is
// that very item of the E2E repository: its number is it.Number, its
// html_url is the one of it (so the repository is the E2E repository and
// the kind is right), and, for a pull request, the head and the base are
// both in the E2E repository with the refs HeadBranch and BaseBranch (not a
// head of the same name in a fork). The state must be open or closed.
//
// [read] pkg/github/minimal_types.go MinimalIssue and MinimalPullRequest.
func readItem(it Item, text string) (itemView, error) {
	obj, err := parseObject(text)
	if err != nil {
		return itemView{}, err
	}
	n, err := intField(obj, "number")
	if err != nil {
		return itemView{}, err
	}
	if n != it.Number {
		return itemView{}, badValue("number")
	}
	u, err := stringField(obj, "html_url")
	if err != nil {
		return itemView{}, err
	}
	if u != htmlURL(it) {
		return itemView{}, badValue("html_url")
	}
	if it.Kind == KindPull {
		if err := refInRepo(obj, "head", HeadBranch); err != nil {
			return itemView{}, err
		}
		if err := refInRepo(obj, "base", BaseBranch); err != nil {
			return itemView{}, err
		}
	}
	var v itemView
	if v.title, err = stringField(obj, "title"); err != nil {
		return itemView{}, err
	}
	state, err := stringField(obj, "state")
	if err != nil {
		return itemView{}, err
	}
	switch state {
	case "open":
	case "closed":
		v.closed = true
	default:
		return itemView{}, badValue("state")
	}
	if v.labeled, err = hasLabelName(obj); err != nil {
		return itemView{}, err
	}
	return v, nil
}

// refInRepo checks that obj[side] is an object {"ref": ref, "repo":
// {"full_name": Owner/Repo}}.
func refInRepo(obj map[string]any, side, ref string) error {
	branch, err := objectField(obj, side)
	if err != nil {
		return err
	}
	r, err := stringField(branch, "ref")
	if err != nil {
		return err
	}
	if r != ref {
		return badValue("ref")
	}
	repo, err := objectField(branch, "repo")
	if err != nil {
		return err
	}
	name, err := stringField(repo, "full_name")
	if err != nil {
		return err
	}
	if name != fullName {
		return badValue("full_name")
	}
	return nil
}

// hasLabelName reports whether Label is one of the labels of obj, an issue or
// a pull request. [read] MinimalIssue and MinimalPullRequest: "labels" is a
// list of names, dropped when there is none (omitempty), so a missing field
// is no label; null, an empty list (never written) and a list of anything
// else fail.
func hasLabelName(obj map[string]any) (bool, error) {
	if _, has := obj["labels"]; !has {
		return false, nil
	}
	list, err := fieldOf[[]any](obj, "labels")
	if err != nil {
		return false, err
	}
	if len(list) == 0 {
		return false, badValue("labels")
	}
	found := false
	for _, e := range list {
		name, ok := e.(string)
		if !ok {
			return false, AnswerFailure{kind: failItem}
		}
		found = found || name == Label
	}
	return found, nil
}

// readLabels reads the answer of issue_read get_labels and reports whether
// Label is one of the labels: {"labels": [{"name": s}...], "totalCount": n}.
// [read] GetIssueLabels (pkg/github/issues.go): always an object with the
// list, [] when there is none, of the first 100 labels; totalCount counts all
// of them, so another count is a list that is not all there.
func readLabels(text string) (bool, error) {
	obj, err := parseObject(text)
	if err != nil {
		return false, err
	}
	list, err := wholeList(obj, "labels", "totalCount")
	if err != nil {
		return false, err
	}
	found := false
	for _, l := range list {
		name, err := stringField(l, "name")
		if err != nil {
			return false, err
		}
		found = found || name == Label
	}
	return found, nil
}

// reviewStates are the states of a review that the harness knows; any other
// state (an empty one included) makes the answer unreadable.
var reviewStates = []string{"PENDING", "COMMENTED", "APPROVED", "CHANGES_REQUESTED", "DISMISSED"}

// readReviewPage reads a page of pull_request_read get_reviews, a list of
// reviews ([read] MinimalPullRequestReview; [] when there is none), and
// returns how many it has and how many are PENDING.
func readReviewPage(text string) (reviews, pending int, err error) {
	list, err := parseArray(text)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range list {
		state, err := stringField(r, "state")
		if err != nil {
			return 0, 0, err
		}
		if !containsString(reviewStates, state) {
			return 0, 0, badValue("state")
		}
		if state == "PENDING" {
			pending++
		}
	}
	return len(list), pending, nil
}

// readCreated reads the answer of issue_write create or create_pull_request
// and returns the number of the new item. [read] MinimalResponse: {"id": s,
// "url": s}, where url is the html_url of the item (the id is not its
// number). The url must be one of the E2E repository, of the kind k; anything
// else is unreadable (the caller then looks for the item by its marker).
func readCreated(k Kind, text string) (int, error) {
	obj, err := parseObject(text)
	if err != nil {
		return 0, err
	}
	u, err := stringField(obj, "url")
	if err != nil {
		return 0, err
	}
	part := "issues/"
	if k == KindPull {
		part = "pull/"
	}
	rest, ok := strings.CutPrefix(u, htmlBase+part)
	if !ok {
		return 0, badValue("url")
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 || strconv.Itoa(n) != rest {
		return 0, badValue("url")
	}
	return n, nil
}

// issuePage is a page of list_issues.
type issuePage struct {
	numbers []int
	// total is the number of the issues of all pages.
	total int
	// more is true when there is a next page, whose cursor is next.
	more bool
	next string
}

// readIssueList reads a page of list_issues: {"issues": [{"number": n}...],
// "totalCount": n, "pageInfo": {"hasNextPage": bool, "endCursor": string}}.
// [read] MinimalIssuesResponse: issues is [] when there is none, and
// totalCount is the one of the GraphQL connection with the state and the
// labels of the call (ListIssuesQueryTypeWithLabels, pkg/github/issues.go).
func readIssueList(text string) (issuePage, error) {
	obj, err := parseObject(text)
	if err != nil {
		return issuePage{}, err
	}
	list, err := listField(obj, "issues")
	if err != nil {
		return issuePage{}, err
	}
	var p issuePage
	for _, item := range list {
		n, err := numberField(item)
		if err != nil {
			return issuePage{}, err
		}
		p.numbers = append(p.numbers, n)
	}
	if p.total, err = intField(obj, "totalCount"); err != nil {
		return issuePage{}, err
	}
	info, err := objectField(obj, "pageInfo")
	if err != nil {
		return issuePage{}, err
	}
	if p.more, err = fieldOf[bool](info, "hasNextPage"); err != nil {
		return issuePage{}, err
	}
	if p.more {
		if p.next, err = stringField(info, "endCursor"); err != nil {
			return issuePage{}, err
		}
		if p.next == "" {
			return issuePage{}, badValue("endCursor")
		}
	}
	return p, nil
}

// listedPull is what the harness reads of one pull request of a list.
type listedPull struct {
	number  int
	title   string
	headRef string
	labeled bool
}

// readPullList reads a page of list_pull_requests: a list of pull requests
// with number, title, head.ref and labels (hasLabelName). [read]
// ListPullRequests (pkg/github/pullrequests.go): a list of
// MinimalPullRequest, [] when there is none.
func readPullList(text string) ([]listedPull, error) {
	list, err := parseArray(text)
	if err != nil {
		return nil, err
	}
	out := make([]listedPull, 0, len(list))
	for _, p := range list {
		var l listedPull
		if l.number, err = numberField(p); err != nil {
			return nil, err
		}
		if l.title, err = stringField(p, "title"); err != nil {
			return nil, err
		}
		head, err := objectField(p, "head")
		if err != nil {
			return nil, err
		}
		if l.headRef, err = stringField(head, "ref"); err != nil {
			return nil, err
		}
		if l.labeled, err = hasLabelName(p); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// searchHit is one item of a search result.
type searchHit struct {
	number int
	title  string
}

// readSearch reads a complete search result of the kind k: {"total_count": n,
// "incomplete_results": false, "items": [{"number": n, "title": s}...]}. It
// fails when incomplete_results is not false, and when total_count is not
// the number of the items of the page (the result is not all there).
//
// [read] The two tools marshal different types. search_issues always has
// items, [] when nothing is found (SearchIssuesResponse, pkg/github/
// issues.go). search_pull_requests marshals go-github's IssuesSearchResult,
// which drops an empty items (searchHandler, pkg/github/search_utils.go).
func readSearch(k Kind, text string) ([]searchHit, error) {
	obj, err := parseObject(text)
	if err != nil {
		return nil, err
	}
	total, err := intField(obj, "total_count")
	if err != nil {
		return nil, err
	}
	inc, err := fieldOf[bool](obj, "incomplete_results")
	if err != nil {
		return nil, err
	}
	if inc {
		return nil, badValue("incomplete_results")
	}
	read := listField
	if k == KindPull {
		read = omittedList
	}
	list, err := read(obj, "items")
	if err != nil {
		return nil, err
	}
	if total != len(list) {
		return nil, AnswerFailure{kind: failCount}
	}
	out := make([]searchHit, 0, len(list))
	for _, item := range list {
		n, err := numberField(item)
		if err != nil {
			return nil, err
		}
		title, err := stringField(item, "title")
		if err != nil {
			return nil, err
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

// readWorkflows reads list_workflows: {"total_count": n, "workflows": [{"id":
// n, "path": s}...]}. [read] listWorkflows (pkg/github/actions.go) marshals
// go-github's Workflows, which drops an empty list.
func readWorkflows(text string) ([]Workflow, error) {
	obj, err := parseObject(text)
	if err != nil {
		return nil, err
	}
	list, err := omittedList(obj, "workflows")
	if err != nil {
		return nil, err
	}
	out := make([]Workflow, 0, len(list))
	for _, w := range list {
		id, err := idField(w, "id")
		if err != nil {
			return nil, err
		}
		path, err := stringField(w, "path")
		if err != nil {
			return nil, err
		}
		out = append(out, Workflow{ID: id, E2ECI: path == e2eWorkflowFile})
	}
	return out, nil
}

// readWorkflowRuns reads list_workflow_runs: {"total_count": n,
// "workflow_runs": [{"id": n, "status": s}...]}. [read] listWorkflowRuns
// (pkg/github/actions.go): the list and the count of GitHub are always there.
func readWorkflowRuns(text string) ([]WorkflowRun, error) {
	obj, err := parseObject(text)
	if err != nil {
		return nil, err
	}
	list, err := countedList(obj, "workflow_runs")
	if err != nil {
		return nil, err
	}
	out := make([]WorkflowRun, 0, len(list))
	for _, r := range list {
		id, err := idField(r, "id")
		if err != nil {
			return nil, err
		}
		status, err := stringField(r, "status")
		if err != nil {
			return nil, err
		}
		if status == "" {
			return nil, badValue("status")
		}
		out = append(out, WorkflowRun{ID: id, Completed: status == "completed"})
	}
	return out, nil
}

// readJobs reads the ids of list_workflow_jobs: {"jobs": {"total_count": n,
// "jobs": [{"id": n}...]}}. [read] listWorkflowJobs (pkg/github/actions.go)
// puts the list, with its count, under a second "jobs"; both are always
// there.
func readJobs(text string) ([]int64, error) {
	obj, err := parseObject(text)
	if err != nil {
		return nil, err
	}
	jobs, err := objectField(obj, "jobs")
	if err != nil {
		return nil, err
	}
	list, err := countedList(jobs, "jobs")
	if err != nil {
		return nil, err
	}
	return ids(list)
}

// readArtifacts reads the ids of list_workflow_run_artifacts:
// {"total_count": n, "artifacts": [{"id": n}...]}. [read]
// listWorkflowArtifacts (pkg/github/actions.go) marshals go-github's
// ArtifactList, which drops an empty list: a run without artifacts is
// {"total_count": 0}.
func readArtifacts(text string) ([]int64, error) {
	obj, err := parseObject(text)
	if err != nil {
		return nil, err
	}
	list, err := omittedList(obj, "artifacts")
	if err != nil {
		return nil, err
	}
	return ids(list)
}

// ids returns the ids of the objects of list.
func ids(list []map[string]any) ([]int64, error) {
	out := make([]int64, 0, len(list))
	for _, o := range list {
		id, err := idField(o, "id")
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// readReviewCommentID reads pull_request_read get_review_comments of it and
// returns the id of the one comment whose body is body (the comment of row
// 17): {"review_threads": [{"comments": [{"body": s, "html_url": s}...],
// "total_count": n}...], "totalCount": n, "pageInfo": {"hasNextPage": bool}}.
// No comment, or more than one, is unreadable, and so is an answer that does
// not have every comment: "the one" is said only of all of them.
//
// [read] getPullRequestReviewComments (pkg/github/pullrequests.go): the call
// without a cursor reads the first page of the threads, whose number is
// totalCount, and the first 100 comments of each, whose number is its
// total_count; that a thread has more comments shows only there.
//
// [read] MinimalReviewThreadsResponse (pkg/github/minimal_types.go): the
// comments are below their threads and have no numeric id. The schema of
// add_reply_to_pull_request_comment tells to take it from the anchor of the
// URL, "#discussion_r<number>"; that the html_url is exactly the one of the
// pull request and that anchor is [not in the source], and another URL is
// unreadable.
func readReviewCommentID(it Item, text, body string) (int64, error) {
	obj, err := parseObject(text)
	if err != nil {
		return 0, err
	}
	info, err := objectField(obj, "pageInfo")
	if err != nil {
		return 0, err
	}
	more, err := fieldOf[bool](info, "hasNextPage")
	if err != nil {
		return 0, err
	}
	if more {
		return 0, badValue("hasNextPage")
	}
	threads, err := wholeList(obj, "review_threads", "totalCount")
	if err != nil {
		return 0, err
	}
	var found []int64
	for _, th := range threads {
		comments, err := wholeList(th, "comments", "total_count")
		if err != nil {
			return 0, err
		}
		for _, c := range comments {
			// An empty body is dropped (omitempty): not the comment.
			if _, has := c["body"]; !has {
				continue
			}
			b, err := stringField(c, "body")
			if err != nil {
				return 0, err
			}
			if b != body {
				continue
			}
			u, err := stringField(c, "html_url")
			if err != nil {
				return 0, err
			}
			anchor, ok := strings.CutPrefix(u, htmlURL(it)+"#discussion_r")
			id, isInt := integer(json.Number(anchor))
			if !ok || !isInt || id <= 0 {
				return 0, badValue("html_url")
			}
			found = append(found, id)
		}
	}
	if len(found) != 1 {
		return 0, AnswerFailure{kind: failNoMatch}
	}
	return found[0], nil
}

// integerPattern is a JSON number written as an integer: no fraction, no
// exponent, no leading zero.
var integerPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,17})$`)

// integer reads v, a number of decodeJSON, when it is written as an integer
// that fits in an int64. 1.0, 1e3 and 1e-999 are not integers here.
func integer(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok || !integerPattern.MatchString(string(n)) {
		return 0, false
	}
	i, err := strconv.ParseInt(string(n), 10, 64)
	return i, err == nil
}

// intField returns obj[key] when it is a JSON number written as an integer.
func intField(obj map[string]any, key string) (int, error) {
	n, err := fieldOf[json.Number](obj, key)
	if err != nil {
		return 0, err
	}
	i, ok := integer(n)
	if !ok {
		return 0, badValue(key)
	}
	return int(i), nil
}

// numberField returns the number of obj, an issue or a pull request.
func numberField(obj map[string]any) (int, error) {
	n, err := intField(obj, "number")
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, badValue("number")
	}
	return n, nil
}

// idField returns obj[key] when it is a positive JSON integer.
func idField(obj map[string]any, key string) (int64, error) {
	n, err := fieldOf[json.Number](obj, key)
	if err != nil {
		return 0, err
	}
	i, ok := integer(n)
	if !ok || i <= 0 {
		return 0, badValue(key)
	}
	return i, nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
