package e2e

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file holds the entries of the rows of the table that are not the
// creation (create.go), the sweep (sweep.go) or the recovery (recover.go):
// rows 2 to 5, 7 to 10 and 13 to 21 of docs/dev/design/m4-github-e2e/ §3.5.
// Each entry sends the calls of its row only, with the arguments that the
// row allows; the texts that go to GitHub are the constants below and the
// run marker, built here. Each returns the class of the call; its error is
// nil when the call was sent and answered (whatever the class), errNoAnswer
// when the call was sent and no answer came back (the row is an unexpected
// failure), and one of the other fixed errors of session.go when it was not
// sent.

// The texts that the E2E writes. They hold nothing but these words and the
// run marker.
const (
	issueTitle        = "E2E issue"
	issueBody         = "Created by the E2E of mcp-repo-relay."
	issueComment      = "A comment of the E2E."
	issueBodyUpdated  = "Updated by the E2E of mcp-repo-relay."
	pullTitle         = "E2E pull request"
	pullBody          = "Created by the E2E of mcp-repo-relay."
	pullTitleUpdated  = "E2E pull request (updated)"
	pullBodyUpdated   = "Updated by the E2E of mcp-repo-relay."
	reviewCommentText = "A review comment of the E2E."
	reviewSubmitText  = "A review of the E2E."
	reviewReplyText   = "A reply of the E2E."
	// fixtureFile and fixtureLine are the line of the e2e-fixture branch
	// that row 17 comments on (§3.5).
	fixtureFile = "fixture.txt"
	fixtureLine = 1
	// noHitSuffix makes the searches of row 2 find nothing: no title has
	// the marker of this run followed by it.
	noHitSuffix = "no-such-item"
)

// runMarker returns the saved marker of the run.
func (s *Session) runMarker() (Marker, error) {
	m, ok := s.journal.savedMarker()
	if !ok {
		return Marker{}, errMarkerNotSaved
	}
	return m, nil
}

// searchCheck returns a check that the answer is a complete search result of
// the kind k whose hits satisfy want.
func searchCheck(k Kind, want func([]searchHit) bool) func(Reply) error {
	return func(r Reply) error {
		hits, err := readSearch(k, r.Text)
		if err != nil {
			return err
		}
		return match(want(hits))
	}
}

// --- Row 2 ---

// ListPulls runs list_pull_requests of row 2 (open pull requests). An answer
// that is not a list of pull requests of the form that the sweep reads
// (readPullList) is an unexpected failure, so that the read-only stage finds
// it before any write.
func (s *Session) ListPulls(ctx context.Context) (Outcome, error) {
	_, o, err := s.test(ctx, StepReadListPulls, nil, map[string]any{argState: pullStateOpen}, func(r Reply) error {
		_, err := readPullList(r.Text)
		return err
	})
	return o, err
}

// SearchPullsNoHit runs search_pull_requests of row 2: a search with the
// repo: qualifier and the run marker followed by noHitSuffix, which must
// find nothing. The marker must be saved.
func (s *Session) SearchPullsNoHit(ctx context.Context) (Outcome, error) {
	return s.searchNoHit(ctx, StepReadSearchPulls, KindPull)
}

// SearchIssuesNoHit is SearchPullsNoHit for search_issues, whose answer may
// have issues, but none whose title has the phrase or starts with the marker
// of this run: nothing of the run may be there before it creates anything.
// [read] v2.3.0 sends search_issues as a semantic search
// (pkg/github/issues.go), which takes the quotes off the phrase and ranks by
// meaning: once the repository has an issue of an earlier run, the search may
// show it, and "no issue at all" would then stop every later run, its sweep
// included.
func (s *Session) SearchIssuesNoHit(ctx context.Context) (Outcome, error) {
	return s.searchNoHit(ctx, StepReadSearchIssues, KindIssue)
}

func (s *Session) searchNoHit(ctx context.Context, step StepID, k Kind) (Outcome, error) {
	m, err := s.runMarker()
	if err != nil {
		return OutcomeNotRun, err
	}
	phrase := m.String() + " " + noHitSuffix
	q := searchQuery(k, quotedPhrase(phrase))
	_, o, err := s.test(ctx, step, nil, map[string]any{argQuery: q, argPerPage: searchPageSize},
		searchCheck(k, func(h []searchHit) bool {
			if k == KindPull {
				return len(h) == 0
			}
			return !slices.ContainsFunc(h, func(x searchHit) bool {
				return strings.Contains(x.title, phrase) || strings.HasPrefix(x.title, m.String())
			})
		}))
	return o, err
}

// --- Rows 3 to 5 ---

// ActionsCall is one call of rows 3 to 5.
type ActionsCall int

// The calls of rows 3 to 5. The id that each takes is in its comment; 0 for
// none.
const (
	// ActionsListWorkflows: no id.
	ActionsListWorkflows ActionsCall = iota + 1
	// ActionsListWorkflowRuns: the id of a workflow.
	ActionsListWorkflowRuns
	// ActionsListWorkflowJobs: the id of a run.
	ActionsListWorkflowJobs
	// ActionsListArtifacts: the id of a run.
	ActionsListArtifacts
	// ActionsGetWorkflow: the id of a workflow.
	ActionsGetWorkflow
	// ActionsGetRun: the id of a run.
	ActionsGetRun
	// ActionsGetJob: the id of a job.
	ActionsGetJob
	// ActionsGetRunUsage: the id of a run.
	ActionsGetRunUsage
	// ActionsGetRunLogsURL: the id of a run.
	ActionsGetRunLogsURL
	// ActionsDownloadArtifact: the id of an artifact.
	ActionsDownloadArtifact
	// ActionsJobLogs: the id of a job.
	ActionsJobLogs
	// ActionsFailedJobLogs: the id of a run.
	ActionsFailedJobLogs
)

// actionsSteps are the steps of the calls, and whether they take an id.
var actionsSteps = map[ActionsCall]struct {
	step  StepID
	hasID bool
}{
	ActionsListWorkflows:    {StepActionsListWorkflows, false},
	ActionsListWorkflowRuns: {StepActionsListRuns, true},
	ActionsListWorkflowJobs: {StepActionsListJobs, true},
	ActionsListArtifacts:    {StepActionsListArtifacts, true},
	ActionsGetWorkflow:      {StepActionsGetWorkflow, true},
	ActionsGetRun:           {StepActionsGetRun, true},
	ActionsGetJob:           {StepActionsGetJob, true},
	ActionsGetRunUsage:      {StepActionsGetRunUsage, true},
	ActionsGetRunLogsURL:    {StepActionsGetRunLogsURL, true},
	ActionsDownloadArtifact: {StepActionsDownloadArtifact, true},
	ActionsJobLogs:          {StepJobLogsByJob, true},
	ActionsFailedJobLogs:    {StepJobLogsFailedOnly, true},
}

// actionsPageSize is the page of the lists of row 3: the first page is
// enough to pick a finished run (§3.5).
const actionsPageSize = 30

// ActionsAnswer is what a call of rows 3 to 5 gives back: its class, and for
// a list, what answers.go read of it (numbers and flags only).
type ActionsAnswer struct {
	Outcome   Outcome
	Workflows []Workflow
	Runs      []WorkflowRun
	// IDs are the ids of the jobs (ActionsListWorkflowJobs) or of the
	// artifacts (ActionsListArtifacts).
	IDs []int64
}

// Actions runs one call of rows 3 to 5 with id. Which run, job or artifact
// to use is the caller's choice, from the answers of the lists; a list whose
// answer cannot be read is an unexpected failure.
func (s *Session) Actions(ctx context.Context, c ActionsCall, id int64) (ActionsAnswer, error) {
	spec, ok := actionsSteps[c]
	if !ok || spec.hasID != (id > 0) || id < 0 {
		return ActionsAnswer{Outcome: OutcomeNotRun}, errBadArgs
	}
	var res ActionsAnswer
	extra := map[string]any{}
	var check func(Reply) error
	switch c {
	case ActionsListWorkflows:
		extra[argPerPage] = actionsPageSize
		check = func(r Reply) (err error) { res.Workflows, err = readWorkflows(r.Text); return err }
	case ActionsListWorkflowRuns:
		extra[argResourceID], extra[argPerPage] = strconv.FormatInt(id, 10), actionsPageSize
		check = func(r Reply) (err error) { res.Runs, err = readWorkflowRuns(r.Text); return err }
	case ActionsListWorkflowJobs:
		extra[argResourceID], extra[argPerPage] = strconv.FormatInt(id, 10), actionsPageSize
		check = func(r Reply) (err error) { res.IDs, err = readJobs(r.Text); return err }
	case ActionsListArtifacts:
		extra[argResourceID], extra[argPerPage] = strconv.FormatInt(id, 10), actionsPageSize
		check = func(r Reply) (err error) { res.IDs, err = readArtifacts(r.Text); return err }
	case ActionsJobLogs:
		extra[argJobID] = id
	case ActionsFailedJobLogs:
		extra[argRunID], extra[argFailedOnly] = id, true
	default:
		extra[argResourceID] = strconv.FormatInt(id, 10)
	}
	_, o, err := s.test(ctx, spec.step, nil, extra, check)
	res.Outcome = o
	if o != OutcomeOK {
		res.Workflows, res.Runs, res.IDs = nil, nil, nil
	}
	return res, err
}

// ActionsNotRun records that the calls cs are not run for reason (no
// finished run to use, or no artifact), and keeps them from running later.
func (s *Session) ActionsNotRun(reason NotRunReason, cs ...ActionsCall) {
	for _, c := range cs {
		if spec, ok := actionsSteps[c]; ok {
			s.tracker.block(spec.step, reason)
			s.tracker.skip(spec.step, reason)
		}
	}
}

// --- Rows 7 to 10 ---

// IssueRead is one method of row 7.
type IssueRead int

// The methods of row 7.
const (
	IssueGet IssueRead = iota + 1
	IssueGetComments
	IssueGetSubIssues
	IssueGetLabels
	IssueGetParent
)

var issueReadSteps = map[IssueRead]StepID{
	IssueGet:          StepIssueGet,
	IssueGetComments:  StepIssueGetComments,
	IssueGetSubIssues: StepIssueGetSubIssues,
	IssueGetLabels:    StepIssueGetLabels,
	IssueGetParent:    StepIssueGetParent,
}

// ReadIssue runs one method of row 7 on the issue v.
func (s *Session) ReadIssue(ctx context.Context, v *Verified, m IssueRead) (Outcome, error) {
	step, ok := issueReadSteps[m]
	if !ok {
		return OutcomeNotRun, errBadArgs
	}
	_, o, err := s.test(ctx, step, v, nil, nil)
	return o, err
}

// CommentIssue runs row 8: a comment of a fixed text on the issue v.
func (s *Session) CommentIssue(ctx context.Context, v *Verified) (Outcome, error) {
	_, o, err := s.test(ctx, StepIssueAddComment, v, map[string]any{argBody: issueComment}, nil)
	return o, err
}

// UpdateIssueBody runs row 9: the body of the issue v becomes a fixed text
// with the marker. The title is not changed.
func (s *Session) UpdateIssueBody(ctx context.Context, v *Verified) (Outcome, error) {
	if v == nil {
		return OutcomeNotRun, errNotVerified
	}
	_, o, err := s.test(ctx, StepIssueUpdateBody, v, map[string]any{argBody: v.marker.body(issueBodyUpdated)}, nil)
	return o, err
}

// The bounds of row 10. GitHub may show a new issue in its search only after a
// while, so the search is sent again until it does: at most searchTries
// times, searchPause apart, and none later than searchLimit after the first
// one. The pause also keeps the searches of one run few within a minute.
const (
	searchTries = 8
	searchPause = 10 * time.Second
	searchLimit = 80 * time.Second
)

// SearchIssueByMarker runs row 10: a search with the repo: qualifier and the
// marker of the issue v, which must find v: its number, with the marker at
// the start of the title.
//
// An answer that was read and does not show v (failNoMatch) is not a failure
// yet: the search is sent again within the bounds above. Anything else ends
// the row at once, an answer of another form included. pause waits for the
// time given and returns false when the run is to end first (the first
// Ctrl-C); a run that stopped is not searched again either.
//
// The row has one result, the one of the last search. Its Repeats are the
// searches before it, which count as calls, and its Duration is the time from
// the first request to the last answer, the pauses included. When the run
// ended before the search showed v, the row is not run (stopped), and the
// error is errSearchStopped.
func (s *Session) SearchIssueByMarker(ctx context.Context, v *Verified, pause func(context.Context, time.Duration) bool) (Outcome, error) {
	if pause == nil {
		return OutcomeNotRun, errBadArgs
	}
	if s.isFinished() {
		return OutcomeNotRun, errFinished
	}
	it, err := s.held(v)
	if err != nil {
		return OutcomeNotRun, err
	}
	q := searchQuery(KindIssue, quotedPhrase(v.marker.String()))
	a, err := args(StepIssueSearch, nil, map[string]any{argQuery: q, argPerPage: searchPageSize})
	if err != nil {
		return OutcomeNotRun, err
	}
	if !s.tracker.ready(StepIssueSearch) {
		s.tracker.skip(StepIssueSearch, ReasonDependency)
		return OutcomeNotRun, errNotReady
	}
	check := searchCheck(KindIssue, func(h []searchHit) bool {
		return slices.ContainsFunc(h, func(x searchHit) bool {
			m, ok := titleMarker(x.title)
			return x.number == it.Number && ok && sameMarker(m, v.marker)
		})
	})
	start := s.now()
	for sent := 1; ; sent++ {
		_, row, err := s.send(ctx, StepIssueSearch, PurposeTest, a, check)
		row.Repeats = sent - 1
		row.Duration = s.now().Sub(start)
		notYet := err == nil && row.Outcome == OutcomeUnexpected && row.Failure.kind == failNoMatch
		if !notYet || sent == searchTries || row.Duration+searchPause > searchLimit {
			s.tracker.add(row)
			return row.Outcome, err
		}
		over := func() bool { return ctx.Err() != nil || s.Stopped() }
		if over() || !pause(ctx, searchPause) || over() {
			s.tracker.add(RowResult{Step: StepIssueSearch, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: ReasonStopped,
				Status: StatusNone, Repeats: sent, Duration: s.now().Sub(start)})
			return OutcomeNotRun, errSearchStopped
		}
	}
}

// --- Rows 13 to 15 ---

// PullRead is one method of row 13.
type PullRead int

// The methods of row 13.
const (
	PullGet PullRead = iota + 1
	PullGetDiff
	PullGetStatus
	PullGetFiles
	PullGetCommits
	PullGetReviews
	PullGetComments
	PullGetCheckRuns
)

var pullReadSteps = map[PullRead]StepID{
	PullGet:          StepPullGet,
	PullGetDiff:      StepPullGetDiff,
	PullGetStatus:    StepPullGetStatus,
	PullGetFiles:     StepPullGetFiles,
	PullGetCommits:   StepPullGetCommits,
	PullGetReviews:   StepPullGetReviews,
	PullGetComments:  StepPullGetComments,
	PullGetCheckRuns: StepPullGetCheckRuns,
}

// ReadPull runs one method of row 13 on the pull request v.
func (s *Session) ReadPull(ctx context.Context, v *Verified, m PullRead) (Outcome, error) {
	step, ok := pullReadSteps[m]
	if !ok {
		return OutcomeNotRun, errBadArgs
	}
	_, o, err := s.test(ctx, step, v, nil, nil)
	return o, err
}

// UpdatePullTitleBody runs row 14: the title of the pull request v becomes
// the marker and a fixed text, and its body a fixed text with the marker
// (§3.5: the marker stays at the start of the title).
func (s *Session) UpdatePullTitleBody(ctx context.Context, v *Verified) (Outcome, error) {
	if v == nil {
		return OutcomeNotRun, errNotVerified
	}
	_, o, err := s.test(ctx, StepPullUpdateTitleBody, v, map[string]any{
		argTitle: v.marker.title(pullTitleUpdated),
		argBody:  v.marker.body(pullBodyUpdated),
	}, nil)
	return o, err
}

// SetPullDraft runs one half of row 15: the pull request v becomes a draft
// (draft true) or ready again (false). When GraphQL refuses to make it a draft
// for a missing permission, the class is OutcomeUnfixable403 (classify): the
// other half is run all the same.
func (s *Session) SetPullDraft(ctx context.Context, v *Verified, draft bool) (Outcome, error) {
	_, o, err := s.test(ctx, StepPullDraft, v, map[string]any{argDraft: draft}, nil)
	return o, err
}

// --- Rows 16 to 21 ---

// CreateReview runs row 16: a pending review on the pull request v.
func (s *Session) CreateReview(ctx context.Context, v *Verified) (Outcome, error) {
	_, o, err := s.test(ctx, StepReviewCreate, v, nil, nil)
	return o, err
}

// reviewComment returns the text of the comment of row 17 on an item of
// marker m: the marker makes it one of this run.
func reviewComment(m Marker) string { return m.String() + " " + reviewCommentText }

// AddReviewComment runs row 17: a comment of a fixed text on line 1 of
// fixture.txt, in the pending review.
func (s *Session) AddReviewComment(ctx context.Context, v *Verified) (Outcome, error) {
	if v == nil {
		return OutcomeNotRun, errNotVerified
	}
	_, o, err := s.test(ctx, StepReviewAddComment, v, map[string]any{
		argPath:        fixtureFile,
		argLine:        fixtureLine,
		argSide:        reviewSideRight,
		argSubjectType: reviewSubjectLine,
		argBody:        reviewComment(v.marker),
	}, nil)
	return o, err
}

// SubmitReview runs row 18: the pending review is submitted as a comment.
func (s *Session) SubmitReview(ctx context.Context, v *Verified) (Outcome, error) {
	_, o, err := s.test(ctx, StepReviewSubmit, v, map[string]any{argEvent: reviewEventComment, argBody: reviewSubmitText}, nil)
	return o, err
}

// GetReviewComments runs row 19: it reads the review comments of v and
// keeps the id of the comment of row 17 for row 20. An answer without
// exactly that one comment is an unexpected failure.
func (s *Session) GetReviewComments(ctx context.Context, v *Verified) (Outcome, error) {
	if v == nil {
		return OutcomeNotRun, errNotVerified
	}
	var id int64
	_, o, err := s.test(ctx, StepReviewGetComments, v, nil, func(r Reply) (err error) {
		id, err = readReviewCommentID(v.item, r.Text, reviewComment(v.marker))
		return err
	})
	if o == OutcomeOK {
		s.mu.Lock()
		s.reviewComment[v.item] = id
		s.mu.Unlock()
	}
	return o, err
}

// ReplyToReviewComment runs row 20: a reply of a fixed text to the comment
// that row 19 read.
func (s *Session) ReplyToReviewComment(ctx context.Context, v *Verified) (Outcome, error) {
	if v == nil {
		return OutcomeNotRun, errNotVerified
	}
	s.mu.Lock()
	id, ok := s.reviewComment[v.item]
	s.mu.Unlock()
	if !ok {
		s.tracker.skip(StepReviewReply, ReasonDependency)
		return OutcomeNotRun, errNotReady
	}
	_, o, err := s.test(ctx, StepReviewReply, v, map[string]any{argCommentID: id, argBody: reviewReplyText}, nil)
	return o, err
}

// CreatePendingReview runs the first half of row 21: a pending review.
func (s *Session) CreatePendingReview(ctx context.Context, v *Verified) (Outcome, error) {
	_, o, err := s.test(ctx, StepReviewPendingCreate, v, nil, nil)
	return o, err
}

// DeletePendingReview runs the second half of row 21: the pending review is
// deleted.
func (s *Session) DeletePendingReview(ctx context.Context, v *Verified) (Outcome, error) {
	_, o, err := s.test(ctx, StepReviewPendingDelete, v, nil, nil)
	return o, err
}
