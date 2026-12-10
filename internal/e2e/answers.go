package e2e

// This file is the one place that reads the fields of the answers of
// github-mcp-server v2.3.0 (docs/design/m4-github-e2e.md §3.4, §16.3).
//
// [guess] The fields below are not checked against v2.3.0: neither its source
// nor a real answer was read for this code. They are the fields of the
// GitHub REST objects (number, title, state, html_url, labels, head and base
// with ref and repo.full_name; a list of reviews with state; the search
// result with total_count and items; the GraphQL list of issues with
// pageInfo), and S1 checks them on the first run. Every reader leans to
// "cannot be confirmed": a field that is missing, of another type, or of
// another value makes the reader fail, and the callers then stop without
// writing (§3.9). When S1 shows another form, P6 changes this file only.
//
// The readers return verdicts (matches, closed, labeled) and numbers. A
// string of an answer leaves this file only as a title marker (checked
// against the records, never written there) or as the cursor of the next
// page of a list.

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// errUnreadable is the error of every reader: the answer does not have the
// fields in the expected form. It quotes nothing of the answer.
var errUnreadable = errors.New("the answer does not have the expected fields")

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
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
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
	var v itemView
	v.title = title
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
// reports whether Label is one of them.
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

// readPendingReviews reads the answer of pull_request_read get_reviews, a
// list of reviews, and returns how many have the state PENDING.
func readPendingReviews(text string) (int, error) {
	var list []map[string]any
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return 0, errUnreadable
	}
	n := 0
	for _, r := range list {
		state, ok := r["state"].(string)
		if !ok {
			return 0, errUnreadable
		}
		if strings.EqualFold(state, "PENDING") {
			n++
		}
	}
	return n, nil
}

// readCreated reads the answer of issue_write create or create_pull_request
// and returns the number of the new item. The answer's url (or html_url)
// must be one of the E2E repository, of the kind k; anything else is
// unreadable (the caller then looks for the item by its marker).
func readCreated(k Kind, text string) (int, error) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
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
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return nil, "", false, errUnreadable
	}
	list, ok := obj["issues"].([]any)
	if !ok {
		return nil, "", false, errUnreadable
	}
	for _, e := range list {
		item, ok := e.(map[string]any)
		if !ok {
			return nil, "", false, errUnreadable
		}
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
}

// readPullList reads a page of list_pull_requests: a list of pull requests
// with number, title and head.ref.
func readPullList(text string) ([]listedPull, error) {
	var list []map[string]any
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, errUnreadable
	}
	out := make([]listedPull, 0, len(list))
	for _, p := range list {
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
		out = append(out, listedPull{number: n, title: title, headRef: ref})
	}
	return out, nil
}

// searchHit is one item of a search result.
type searchHit struct {
	number int
	title  string
}

// readSearch reads a search result: {"total_count": n, "items": [{"number":
// n, "title": s}...]}. It fails when total_count is more than the items of
// the page (the result is not complete).
func readSearch(text string) ([]searchHit, error) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return nil, errUnreadable
	}
	total, ok := intField(obj, "total_count")
	if !ok || total < 0 {
		return nil, errUnreadable
	}
	list, ok := obj["items"].([]any)
	if !ok || total > len(list) {
		return nil, errUnreadable
	}
	out := make([]searchHit, 0, len(list))
	for _, e := range list {
		item, ok := e.(map[string]any)
		if !ok {
			return nil, errUnreadable
		}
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

// intField returns obj[key] when it is a JSON number that is an integer.
func intField(obj map[string]any, key string) (int, bool) {
	f, ok := obj[key].(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}
