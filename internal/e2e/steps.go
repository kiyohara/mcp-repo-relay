package e2e

// Group is a dependency group of the calls (docs/dev/design/m4-github-e2e/
// §3.5, §3.8): the unit that a second run repeats. A group makes its own
// premises (the review group makes the pull request of the PR group again).
type Group int

const (
	// GroupNone is the group of the calls that belong to no group: the
	// sweep, tools/list, the allowlist probe and the reads of the recovery.
	GroupNone Group = iota
	// GroupRead is row 2.
	GroupRead
	// GroupActions is rows 3 to 5.
	GroupActions
	// GroupIssue is rows 6 to 10 and 23.
	GroupIssue
	// GroupPull is rows 11 to 15 and 22.
	GroupPull
	// GroupReview is rows 16 to 21. It depends on GroupPull.
	GroupReview
)

// groupNames are the fixed names of the groups, as `run.sh --only` takes
// them and the records write them.
var groupNames = map[Group]string{
	GroupNone:    "-",
	GroupRead:    "read",
	GroupActions: "actions",
	GroupIssue:   "issue",
	GroupPull:    "pr",
	GroupReview:  "review",
}

// String returns the fixed name of the group.
func (g Group) String() string {
	if s, ok := groupNames[g]; ok {
		return s
	}
	return "unknown"
}

// ParseGroup returns the group named s ("read", "actions", "issue", "pr" or
// "review").
func ParseGroup(s string) (Group, bool) {
	for g, name := range groupNames {
		if g != GroupNone && name == s {
			return g, true
		}
	}
	return GroupNone, false
}

// Groups returns the groups that a run of only these groups must run, in the
// order of the table: each group with the groups it depends on (review needs
// pr). The result has each group once.
func Groups(only ...Group) []Group {
	want := map[Group]bool{}
	for _, g := range only {
		want[g] = true
		if g == GroupReview {
			want[GroupPull] = true
		}
	}
	var out []Group
	for _, g := range []Group{GroupRead, GroupActions, GroupIssue, GroupPull, GroupReview} {
		if want[g] {
			out = append(out, g)
		}
	}
	return out
}

// StepID names one call of the table of §3.5: a row, a tool and a method.
// The records name a call by its StepID only, so the names of tools and
// methods in a record are the constants of this table, never a string of an
// answer (§3.10). A step is sent only by the entry of this package that owns
// it; no exported function takes a StepID to send.
type StepID int

// The steps, in the order of the table.
const (
	// Row 0: the sweep (§3.9).
	StepSweepListIssues StepID = iota
	StepSweepListPulls
	StepSweepIssueGet
	StepSweepPullGet
	StepSweepSearchIssues
	StepSweepSearchPulls

	// Row 1: tools/list (not a tool call; the check is CheckToolList).
	StepToolList

	// Row 1a: the allowlist probe (§3.6).
	StepProbeGet
	StepProbeMerge

	// Row 2: the read group.
	StepReadListPulls
	StepReadSearchPulls
	StepReadSearchIssues

	// Row 3: actions_list.
	StepActionsListWorkflows
	StepActionsListRuns
	StepActionsListJobs
	StepActionsListArtifacts

	// Row 4: actions_get.
	StepActionsGetWorkflow
	StepActionsGetRun
	StepActionsGetJob
	StepActionsGetRunUsage
	StepActionsGetRunLogsURL
	StepActionsDownloadArtifact

	// Row 5: get_job_logs.
	StepJobLogsByJob
	StepJobLogsFailedOnly

	// Row 6: create the issue and confirm its label.
	StepIssueCreate
	StepIssueConfirmLabel

	// Row 7: issue_read.
	StepIssueGet
	StepIssueGetComments
	StepIssueGetSubIssues
	StepIssueGetLabels
	StepIssueGetParent

	// Rows 8 to 10.
	StepIssueAddComment
	StepIssueUpdateBody
	StepIssueSearch

	// Rows 11 and 12: create the pull request, read it again (§3.4: a
	// number from an answer is read before a write), and label it.
	StepPullCreate
	StepPullVerify
	StepPullLabel

	// Row 13: pull_request_read.
	StepPullGet
	StepPullGetDiff
	StepPullGetStatus
	StepPullGetFiles
	StepPullGetCommits
	StepPullGetReviews
	StepPullGetComments
	StepPullGetCheckRuns

	// Rows 14 and 15.
	StepPullUpdateTitleBody
	StepPullDraft

	// Rows 16 to 21: the review group.
	StepReviewCreate
	StepReviewAddComment
	StepReviewSubmit
	StepReviewGetComments
	StepReviewReply
	StepReviewPendingCreate
	StepReviewPendingDelete

	// Rows 22 and 23: close (the test of the calls, and the recovery).
	StepPullClose
	StepIssueClose

	// Row R: the other calls of a recovery (§3.9).
	StepRecoverDeletePending
	StepRecoverLabel
	StepRecoverGetLabels
	StepRecoverIssueGet
	StepRecoverPullGet
	StepRecoverGetReviews

	numSteps
)

// stepInfo is a row of the table.
type stepInfo struct {
	// row is the row of the table of §3.5 ("R" for the recovery).
	row string
	// tool is the name of the tool.
	tool string
	// method is the value of the method argument when methodArg is true, and
	// otherwise a label of the harness that tells the calls of one tool apart
	// in the records ("" when the tool is called one way).
	method    string
	methodArg bool
	// numberArg is the name of the argument that takes the number of the
	// item, or "" when the call takes none. target is the kind of item (0:
	// either; the labels of a pull request go through issue_write).
	numberArg string
	target    Kind
	// extras are the only other arguments that the call may have. Every
	// other name is refused when the arguments are built.
	extras []string
	// write is true for a call that changes something on GitHub.
	write bool
	// group is the dependency group, and deps the steps that must be ok
	// before this one runs (§3.5).
	group Group
	deps  []StepID
	// expect404 is true when a tool error with HTTP 404 is the expected
	// answer, and expectNoArtifact when it is the tool error of a missing
	// artifact (artifactNotFound); expectUnknownTool is true for the probe of
	// §3.6; unfixable403 is true when a 403 cannot be fixed by a permission
	// (§3.8).
	expect404         bool
	expectNoArtifact  bool
	expectUnknownTool bool
	unfixable403      bool
	// unfixableGraphQL is the message of the tool (answers.go) whose refusal
	// by GraphQL for a missing permission no permission is known to fix, or
	// "".
	unfixableGraphQL string
}

// The names of the arguments. [read] They are those of the schemas of v2.3.0
// (pkg/github/actions.go, issues.go, pullrequests.go, search_utils.go).
const (
	issueNumberArg = "issue_number"
	pullNumberArg  = "pullNumber"

	argQuery       = "query"
	argState       = "state"
	argStateReason = "state_reason"
	argLabels      = "labels"
	argPerPage     = "perPage"
	argPage        = "page"
	argAfter       = "after"
	argTitle       = "title"
	argBody        = "body"
	argHead        = "head"
	argBase        = "base"
	argDraft       = "draft"
	argEvent       = "event"
	argResourceID  = "resource_id"
	argJobID       = "job_id"
	argRunID       = "run_id"
	argFailedOnly  = "failed_only"
	argPath        = "path"
	argLine        = "line"
	argSide        = "side"
	argSubjectType = "subjectType"
	argCommentID   = "commentId"
)

// steps is the table. Its strings are constants of the harness.
var steps = [numSteps]stepInfo{
	StepSweepListIssues:   {row: "0", tool: "list_issues", extras: []string{argState, argLabels, argPerPage, argAfter}},
	StepSweepListPulls:    {row: "0", tool: "list_pull_requests", extras: []string{argState, argPerPage, argPage}},
	StepSweepIssueGet:     {row: "0", tool: "issue_read", method: "get", methodArg: true, numberArg: issueNumberArg, target: KindIssue},
	StepSweepPullGet:      {row: "0", tool: "pull_request_read", method: "get", methodArg: true, numberArg: pullNumberArg, target: KindPull},
	StepSweepSearchIssues: {row: "0", tool: "search_issues", extras: []string{argQuery, argPerPage}},
	StepSweepSearchPulls:  {row: "0", tool: "search_pull_requests", extras: []string{argQuery, argPerPage}},

	StepToolList: {row: "1", tool: "tools/list"},

	StepProbeGet:   {row: "1a", tool: "pull_request_read", method: "get", methodArg: true, numberArg: pullNumberArg, target: KindPull, expect404: true},
	StepProbeMerge: {row: "1a", tool: "merge_pull_request", numberArg: pullNumberArg, target: KindPull, expectUnknownTool: true},

	StepReadListPulls:    {row: "2", tool: "list_pull_requests", extras: []string{argState, argPerPage}, group: GroupRead},
	StepReadSearchPulls:  {row: "2", tool: "search_pull_requests", extras: []string{argQuery, argPerPage}, group: GroupRead},
	StepReadSearchIssues: {row: "2", tool: "search_issues", extras: []string{argQuery, argPerPage}, group: GroupRead},

	StepActionsListWorkflows: {row: "3", tool: "actions_list", method: "list_workflows", methodArg: true, extras: []string{argPerPage}, group: GroupActions},
	StepActionsListRuns:      {row: "3", tool: "actions_list", method: "list_workflow_runs", methodArg: true, extras: []string{argResourceID, argPerPage}, group: GroupActions, deps: []StepID{StepActionsListWorkflows}},
	StepActionsListJobs:      {row: "3", tool: "actions_list", method: "list_workflow_jobs", methodArg: true, extras: []string{argResourceID, argPerPage}, group: GroupActions, deps: []StepID{StepActionsListRuns}},
	StepActionsListArtifacts: {row: "3", tool: "actions_list", method: "list_workflow_run_artifacts", methodArg: true, extras: []string{argResourceID, argPerPage}, group: GroupActions, deps: []StepID{StepActionsListRuns}},

	StepActionsGetWorkflow:      {row: "4", tool: "actions_get", method: "get_workflow", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListWorkflows}},
	StepActionsGetRun:           {row: "4", tool: "actions_get", method: "get_workflow_run", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListRuns}},
	StepActionsGetJob:           {row: "4", tool: "actions_get", method: "get_workflow_job", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListJobs}},
	StepActionsGetRunUsage:      {row: "4", tool: "actions_get", method: "get_workflow_run_usage", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListRuns}},
	StepActionsGetRunLogsURL:    {row: "4", tool: "actions_get", method: "get_workflow_run_logs_url", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListRuns}},
	StepActionsDownloadArtifact: {row: "4", tool: "actions_get", method: "download_workflow_run_artifact", methodArg: true, extras: []string{argResourceID}, group: GroupActions, deps: []StepID{StepActionsListArtifacts}, expectNoArtifact: true},

	StepJobLogsByJob:      {row: "5", tool: "get_job_logs", method: "job_id", extras: []string{argJobID}, group: GroupActions, deps: []StepID{StepActionsListJobs}},
	StepJobLogsFailedOnly: {row: "5", tool: "get_job_logs", method: "run_id_failed_only", extras: []string{argRunID, argFailedOnly}, group: GroupActions, deps: []StepID{StepActionsListRuns}},

	StepIssueCreate:       {row: "6", tool: "issue_write", method: "create", methodArg: true, extras: []string{argTitle, argBody, argLabels}, write: true, group: GroupIssue},
	StepIssueConfirmLabel: {row: "6", tool: "issue_read", method: "get", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: []StepID{StepIssueCreate}},

	StepIssueGet:          {row: "7", tool: "issue_read", method: "get", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: issueDeps},
	StepIssueGetComments:  {row: "7", tool: "issue_read", method: "get_comments", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: issueDeps},
	StepIssueGetSubIssues: {row: "7", tool: "issue_read", method: "get_sub_issues", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: issueDeps},
	StepIssueGetLabels:    {row: "7", tool: "issue_read", method: "get_labels", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: issueDeps},
	StepIssueGetParent:    {row: "7", tool: "issue_read", method: "get_parent", methodArg: true, numberArg: issueNumberArg, target: KindIssue, group: GroupIssue, deps: issueDeps},
	StepIssueAddComment:   {row: "8", tool: "add_issue_comment", numberArg: issueNumberArg, target: KindIssue, extras: []string{argBody}, write: true, group: GroupIssue, deps: issueDeps},
	StepIssueUpdateBody:   {row: "9", tool: "issue_write", method: "update", methodArg: true, numberArg: issueNumberArg, target: KindIssue, extras: []string{argBody}, write: true, group: GroupIssue, deps: issueDeps},
	StepIssueSearch:       {row: "10", tool: "search_issues", extras: []string{argQuery, argPerPage}, group: GroupIssue, deps: issueDeps},

	StepPullCreate: {row: "11", tool: "create_pull_request", extras: []string{argTitle, argBody, argHead, argBase}, write: true, group: GroupPull},
	StepPullVerify: {row: "11", tool: "pull_request_read", method: "get", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: []StepID{StepPullCreate}},
	StepPullLabel:  {row: "12", tool: "issue_write", method: "update", methodArg: true, numberArg: issueNumberArg, target: KindPull, extras: []string{argLabels}, write: true, group: GroupPull, deps: []StepID{StepPullCreate, StepPullVerify}},

	StepPullGet:          {row: "13", tool: "pull_request_read", method: "get", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetDiff:      {row: "13", tool: "pull_request_read", method: "get_diff", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetStatus:    {row: "13", tool: "pull_request_read", method: "get_status", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetFiles:     {row: "13", tool: "pull_request_read", method: "get_files", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetCommits:   {row: "13", tool: "pull_request_read", method: "get_commits", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetReviews:   {row: "13", tool: "pull_request_read", method: "get_reviews", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetComments:  {row: "13", tool: "pull_request_read", method: "get_comments", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps},
	StepPullGetCheckRuns: {row: "13", tool: "pull_request_read", method: "get_check_runs", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupPull, deps: pullDeps, unfixable403: true},

	StepPullUpdateTitleBody: {row: "14", tool: "update_pull_request", method: "title_body", numberArg: pullNumberArg, target: KindPull, extras: []string{argTitle, argBody}, write: true, group: GroupPull, deps: pullDeps},
	StepPullDraft:           {row: "15", tool: "update_pull_request", method: "draft", numberArg: pullNumberArg, target: KindPull, extras: []string{argDraft}, write: true, group: GroupPull, deps: pullDeps, unfixableGraphQL: messageConvertToDraft},

	StepReviewCreate:        {row: "16", tool: "pull_request_review_write", method: "create", methodArg: true, numberArg: pullNumberArg, target: KindPull, write: true, group: GroupReview, deps: pullDeps},
	StepReviewAddComment:    {row: "17", tool: "add_comment_to_pending_review", numberArg: pullNumberArg, target: KindPull, extras: []string{argPath, argLine, argSide, argSubjectType, argBody}, write: true, group: GroupReview, deps: []StepID{StepReviewCreate}},
	StepReviewSubmit:        {row: "18", tool: "pull_request_review_write", method: "submit_pending", methodArg: true, numberArg: pullNumberArg, target: KindPull, extras: []string{argEvent, argBody}, write: true, group: GroupReview, deps: []StepID{StepReviewAddComment}},
	StepReviewGetComments:   {row: "19", tool: "pull_request_read", method: "get_review_comments", methodArg: true, numberArg: pullNumberArg, target: KindPull, group: GroupReview, deps: []StepID{StepReviewSubmit}},
	StepReviewReply:         {row: "20", tool: "add_reply_to_pull_request_comment", numberArg: pullNumberArg, target: KindPull, extras: []string{argCommentID, argBody}, write: true, group: GroupReview, deps: []StepID{StepReviewGetComments}},
	StepReviewPendingCreate: {row: "21", tool: "pull_request_review_write", method: "create", methodArg: true, numberArg: pullNumberArg, target: KindPull, write: true, group: GroupReview, deps: pullDeps},
	StepReviewPendingDelete: {row: "21", tool: "pull_request_review_write", method: "delete_pending", methodArg: true, numberArg: pullNumberArg, target: KindPull, write: true, group: GroupReview, deps: []StepID{StepReviewPendingCreate}},

	StepPullClose:  {row: "22", tool: "update_pull_request", method: "state", numberArg: pullNumberArg, target: KindPull, extras: []string{argState}, write: true, group: GroupPull},
	StepIssueClose: {row: "23", tool: "issue_write", method: "update", methodArg: true, numberArg: issueNumberArg, target: KindIssue, extras: []string{argState, argStateReason}, write: true, group: GroupIssue},

	StepRecoverDeletePending: {row: "R", tool: "pull_request_review_write", method: "delete_pending", methodArg: true, numberArg: pullNumberArg, target: KindPull, write: true},
	StepRecoverLabel:         {row: "R", tool: "issue_write", method: "update", methodArg: true, numberArg: issueNumberArg, extras: []string{argLabels}, write: true},
	StepRecoverGetLabels:     {row: "R", tool: "issue_read", method: "get_labels", methodArg: true, numberArg: issueNumberArg, target: KindIssue},
	StepRecoverIssueGet:      {row: "R", tool: "issue_read", method: "get", methodArg: true, numberArg: issueNumberArg, target: KindIssue},
	StepRecoverPullGet:       {row: "R", tool: "pull_request_read", method: "get", methodArg: true, numberArg: pullNumberArg, target: KindPull},
	StepRecoverGetReviews:    {row: "R", tool: "pull_request_read", method: "get_reviews", methodArg: true, numberArg: pullNumberArg, target: KindPull, extras: []string{argPerPage, argPage}},
}

// The premises of the rows of a group: the issue rows need the issue,
// created and confirmed with its label (row 6), and the pull request rows
// need the pull request, created and labeled (rows 11 and 12).
var (
	issueDeps = []StepID{StepIssueCreate, StepIssueConfirmLabel}
	pullDeps  = []StepID{StepPullCreate, StepPullLabel}
)

// valid reports whether s is a step of the table.
func (s StepID) valid() bool { return s >= 0 && s < numSteps }

// info returns the row of s. s must be valid.
func (s StepID) info() *stepInfo { return &steps[s] }

// Row returns the row of the table of §3.5 ("R" for a call of the
// recovery).
func (s StepID) Row() string {
	if !s.valid() {
		return "?"
	}
	return s.info().row
}

// Tool returns the name of the tool, a constant of the table.
func (s StepID) Tool() string {
	if !s.valid() {
		return "?"
	}
	return s.info().tool
}

// Method returns the method (or the label of the harness) of the step, a
// constant of the table; "-" when there is none.
func (s StepID) Method() string {
	if !s.valid() || s.info().method == "" {
		return "-"
	}
	return s.info().method
}

// Group returns the dependency group of the step.
func (s StepID) Group() Group {
	if !s.valid() {
		return GroupNone
	}
	return s.info().group
}

// IsWrite reports whether the step changes something on GitHub.
func (s StepID) IsWrite() bool { return s.valid() && s.info().write }

// groupSteps returns the steps of g, in the order of the table.
func groupSteps(g Group) []StepID {
	var out []StepID
	for s := StepID(0); s < numSteps; s++ {
		if g != GroupNone && steps[s].group == g {
			out = append(out, s)
		}
	}
	return out
}
