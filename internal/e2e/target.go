package e2e

import (
	"fmt"
	"strconv"
)

// The one repository that the E2E touches (README §14.4, CLAUDE.md, and
// docs/design/m4-github-e2e.md §3.4). Every argument that names a repository,
// in a write, a read, a search, a retry or a sweep, is built from these
// constants and from nothing else: not from an argument, an environment
// variable, the reference file or an answer of a tool. A PAT that is wider
// than it should be does not widen what the E2E touches.
const (
	// Owner is the owner of the E2E repository.
	Owner = "kiyohara"
	// Repo is the name of the E2E repository.
	Repo = "mcp-repo-relay-e2e"
	// HeadBranch is the head of every pull request that the E2E creates.
	HeadBranch = "e2e-fixture"
	// BaseBranch is the base of every pull request that the E2E creates.
	BaseBranch = "main"
	// Label is the label on every issue and pull request that the E2E
	// creates.
	Label = "e2e"
)

// fullName is Owner/Repo, the form of the repo: qualifier and of the
// full_name fields.
const fullName = Owner + "/" + Repo

// htmlBase is the start of the html_url of an issue or a pull request of the
// E2E repository.
const htmlBase = "https://github.com/" + fullName + "/"

// Kind tells an issue from a pull request.
type Kind int

const (
	// KindIssue is an issue.
	KindIssue Kind = iota + 1
	// KindPull is a pull request.
	KindPull
)

// String returns the fixed word of the kind, as the records write it.
func (k Kind) String() string {
	switch k {
	case KindIssue:
		return "issue"
	case KindPull:
		return "pr"
	}
	return "unknown"
}

// parseKind is the inverse of String for the two kinds.
func parseKind(s string) (Kind, bool) {
	switch s {
	case "issue":
		return KindIssue, true
	case "pr":
		return KindPull, true
	}
	return 0, false
}

// Item is an issue or a pull request of the E2E repository, by its number.
// The number alone is not a proof that the item is one the E2E may write:
// see [Session.Verify].
type Item struct {
	Kind   Kind
	Number int
}

// String returns "issue #N" or "pr #N".
func (it Item) String() string { return it.Kind.String() + " #" + strconv.Itoa(it.Number) }

// repoArgs returns the arguments that name the E2E repository, built from
// the constants only.
func repoArgs() map[string]any {
	return map[string]any{"owner": Owner, "repo": Repo}
}

// SearchQuery returns the query of search_issues and search_pull_requests:
// the repo: qualifier of the E2E repository, always, then the terms
// (docs/design/m4-github-e2e.md §3.5). An unqualified search would pull the
// content of other repositories into the harness when the PAT is too wide.
func SearchQuery(terms string) string {
	if terms == "" {
		return "repo:" + fullName
	}
	return "repo:" + fullName + " " + terms
}

// markerSearchTerms returns the terms that find the items whose title holds
// the marker m: the kind, and m as a quoted phrase in the title. Open and
// closed items are both found (no is:open).
func markerSearchTerms(k Kind, m Marker) string {
	is := "is:issue"
	if k == KindPull {
		is = "is:pr"
	}
	return fmt.Sprintf("%s in:title %q", is, m.String())
}

// htmlURL returns the html_url that an issue or a pull request of the E2E
// repository has: https://github.com/<owner>/<repo>/issues/<n> or
// .../pull/<n>.
func htmlURL(it Item) string {
	part := "issues/"
	if it.Kind == KindPull {
		part = "pull/"
	}
	return htmlBase + part + strconv.Itoa(it.Number)
}
