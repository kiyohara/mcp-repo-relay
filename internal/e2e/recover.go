package e2e

import (
	"context"
	"errors"
	"sort"
)

// RecoveryFailure is the fixed reason why the recovery of an item was not
// confirmed (docs/dev/design/m4-github-e2e/ §3.9).
type RecoveryFailure int

const (
	// FailureNone means that the recovery was confirmed.
	FailureNone RecoveryFailure = iota
	// FailureUnverified means that a get did not show the item as one of
	// the run in the E2E repository (or could not be read). When it is the
	// first get, nothing was written to the item; when it is a later one
	// (the labels of a pull request, the re-read after the writes), the
	// review deletion, the label or the close may have been sent to it.
	FailureUnverified
	// FailureNoLabel means that the re-read of the labels did not show
	// Label.
	FailureNoLabel
	// FailureNotClosed means that the re-read of the item did not show it
	// closed.
	FailureNotClosed
	// FailurePendingReview means that the re-read of the reviews of the pull
	// request did not show, to the last page, that no pending review is
	// left.
	FailurePendingReview
	// FailureNotAttempted means that the run ended before it recovered the
	// item, or that its writes were closed (the gate failed, or the sweep
	// halted the run).
	FailureNotAttempted
)

var failureNames = map[RecoveryFailure]string{
	FailureNone:          "-",
	FailureUnverified:    "unverified",
	FailureNoLabel:       "no-label",
	FailureNotClosed:     "not-closed",
	FailurePendingReview: "pending-review",
	FailureNotAttempted:  "not-attempted",
}

// String returns the fixed word of the reason.
func (f RecoveryFailure) String() string {
	if s, ok := failureNames[f]; ok {
		return s
	}
	return "unknown"
}

// parseFailure is the inverse of String.
func parseFailure(s string) (RecoveryFailure, bool) {
	for f, name := range failureNames {
		if name == s {
			return f, true
		}
	}
	return 0, false
}

// getStep returns the get of the recovery for the kind k.
func getStep(k Kind) StepID {
	if k == KindPull {
		return StepRecoverPullGet
	}
	return StepRecoverIssueGet
}

// reviewPageSize and reviewMaxPages bound the reads of the reviews. The
// reviews are read to an empty page; a list longer than the bound is not
// read to its end, and the recovery is not confirmed.
const (
	reviewPageSize = 100
	reviewMaxPages = 10
)

// recoverItem recovers it, an item whose title starts with marker m, and
// records the result (§3.9):
//
//  1. read it again (get): unless the answer shows that very item of the E2E
//     repository with m at the start of its title, nothing is written
//     (FailureUnverified);
//  2. for a pull request, delete a pending review that is left (or whose
//     absence cannot be read to the last page);
//  3. put Label back when the labels do not show it (or cannot be read); a
//     failure here does not stop the close. The labels of a pull request are
//     read with its get: when that does not show the same item any more,
//     nothing more is written (FailureUnverified);
//  4. close it when it is open (row 22 for a pull request, 23 for an issue);
//  5. read again, separately, the labels, the state and (for a pull request)
//     every page of the reviews. The recovery is confirmed only when all
//     three show what they must: Label, closed, no pending review. A close
//     that went through on an item whose label could not be put back is not
//     a recovery.
//
// When the writes of the recovery are closed (the gate failed, the sweep
// halted the run, or the run ended), nothing is read or written, and the
// item stays unrecovered.
//
// The item is taken off the pending list; when its recovery is not
// confirmed, it goes to the unrecovered list. The last line of the record
// about it is the result.
func (s *Session) recoverItem(ctx context.Context, it Item, m Marker) RecoveryFailure {
	f := FailureNotAttempted
	if s.writesOpen(PurposeRecovery) {
		f = s.recoverSteps(ctx, it, m)
	}
	s.mu.Lock()
	delete(s.pending, it)
	if f == FailureNone {
		delete(s.unrecovered, it)
	} else {
		s.unrecovered[it] = true
	}
	s.mu.Unlock()
	if s.isFinished() {
		return f
	}
	if f == FailureNone {
		_ = s.journal.recovered(it)
	} else {
		_ = s.journal.unrecovered(it, f)
	}
	return f
}

func (s *Session) recoverSteps(ctx context.Context, it Item, m Marker) RecoveryFailure {
	view, confirmed := s.verify(ctx, getStep(it.Kind), PurposeRecovery, it, m, false)
	if !confirmed {
		return FailureUnverified
	}

	if it.Kind == KindPull {
		if n, err := s.pendingReviews(ctx, it); err != nil || n > 0 {
			s.write(ctx, StepRecoverDeletePending, it, nil)
		}
	}
	has, err := s.hasLabel(ctx, it, m)
	if errors.Is(err, errNotVerified) {
		return FailureUnverified
	}
	if err != nil || !has {
		s.write(ctx, StepRecoverLabel, it, map[string]any{argLabels: []string{Label}})
	}
	if !view.closed {
		if it.Kind == KindPull {
			s.write(ctx, StepPullClose, it, map[string]any{argState: stateClosed})
		} else {
			s.write(ctx, StepIssueClose, it, map[string]any{argState: stateClosed, argStateReason: stateReasonCompleted})
		}
	}

	// The three re-reads, each on its own. The get must show the same item
	// again (repository, refs, marker): when it does not, the item is not the
	// one checked, and the caller stops (FailureUnverified). Its labels must
	// have Label too: two reads that disagree confirm nothing.
	has, err = s.hasLabel(ctx, it, m)
	switch {
	case errors.Is(err, errNotVerified):
		return FailureUnverified
	case err != nil || !has:
		return FailureNoLabel
	}
	view, confirmed = s.verify(ctx, getStep(it.Kind), PurposeRecovery, it, m, false)
	switch {
	case !confirmed:
		return FailureUnverified
	case !view.labeled:
		return FailureNoLabel
	case !view.closed:
		return FailureNotClosed
	}
	if it.Kind == KindPull {
		if n, err := s.pendingReviews(ctx, it); err != nil || n != 0 {
			return FailurePendingReview
		}
	}
	return FailureNone
}

// write sends a write of the recovery on it. Its result is in the rows; the
// re-reads decide what the recovery did.
func (s *Session) write(ctx context.Context, step StepID, it Item, extra map[string]any) {
	a, err := args(step, &it, extra)
	if err != nil {
		return
	}
	_, _, _ = s.call(ctx, step, PurposeRecovery, a)
}

// hasLabel reads the labels of it, in a call of its own, and reports whether
// Label is one of them: issue_read get_labels for an issue, and
// pull_request_read get for a pull request. get_labels asks GraphQL for the
// issue of the number ([read] GetIssueLabels, pkg/github/issues.go), and a
// pull request is not one there.
//
// The get of a pull request shows what it is as well: the error is
// errNotVerified when it was answered and does not show it with the marker m
// (the caller then writes nothing more to it), and another error when the
// labels are not known (no answer, a tool error, a form that is not the one of
// get_labels).
func (s *Session) hasLabel(ctx context.Context, it Item, m Marker) (bool, error) {
	if it.Kind == KindPull {
		return s.hasPullLabel(ctx, it, m)
	}
	a, err := args(StepRecoverGetLabels, &it, nil)
	if err != nil {
		return false, err
	}
	r, o, err := s.call(ctx, StepRecoverGetLabels, PurposeRecovery, a)
	if err != nil || o != OutcomeOK {
		return false, errUnreadable
	}
	return readLabels(r.Text)
}

func (s *Session) hasPullLabel(ctx context.Context, it Item, m Marker) (bool, error) {
	a, err := args(StepRecoverPullGet, &it, nil)
	if err != nil {
		return false, err
	}
	var view itemView
	var other error
	_, o, err := s.callCheck(ctx, StepRecoverPullGet, PurposeRecovery, a, func(r Reply) error {
		view, other = identify(it, m, r)
		return other
	})
	switch {
	case other != nil:
		return false, errNotVerified
	case err != nil || o != OutcomeOK:
		return false, errUnreadable
	}
	return view.labeled, nil
}

// pendingReviews reads every page of the reviews of the pull request it
// (get_reviews), to the first empty page, and returns how many are pending.
// A page that cannot be read, a review state that the harness does not know,
// and a list longer than the bound are errors: "no pending review" is said
// only when every page was read.
func (s *Session) pendingReviews(ctx context.Context, it Item) (int, error) {
	pending := 0
	for page := 1; page <= reviewMaxPages; page++ {
		a, err := args(StepRecoverGetReviews, &it, map[string]any{argPerPage: reviewPageSize, argPage: page})
		if err != nil {
			return 0, err
		}
		r, o, err := s.call(ctx, StepRecoverGetReviews, PurposeRecovery, a)
		if err != nil || o != OutcomeOK {
			return 0, errUnreadable
		}
		n, p, err := readReviewPage(r.Text)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return pending, nil
		}
		pending += p
	}
	return 0, errUnreadable
}

// Recover recovers v at once (§3.5, §3.9): v must be an item that this
// session holds. After it, v is not held any more (whatever the result), and
// every entry refuses it.
func (s *Session) Recover(ctx context.Context, v *Verified) (RecoveryFailure, error) {
	it, err := s.held(v)
	if err != nil {
		return FailureNotAttempted, err
	}
	return s.recoverItem(ctx, it, v.marker), nil
}

// RecoverAll recovers every item that this run created (or the sweep took
// on) and whose recovery is not confirmed yet, issues first, in the order of
// their numbers. It returns the items whose recovery is still not confirmed.
// An item that SettleCreation named is not one of them until a sweep checks
// it and takes it on: RecoverAll does not touch it, and returns it.
func (s *Session) RecoverAll(ctx context.Context) []Item {
	if s.isFinished() {
		return s.Unrecovered()
	}
	s.mu.Lock()
	items := s.itemsLocked(s.unrecovered, s.pending)
	s.mu.Unlock()
	for _, it := range items {
		s.mu.Lock()
		want := s.markers[it]
		s.mu.Unlock()
		s.recoverItem(ctx, it, want)
	}
	s.mu.Lock()
	s.recoveryRan = true
	s.mu.Unlock()
	return s.Unrecovered()
}

// track puts it, whose title starts with m, on the pending list (and takes
// it off the items settled but not taken on).
func (s *Session) track(it Item, m Marker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[it] = true
	s.markers[it] = m
	delete(s.settledOpen, it)
}

// sortItems sorts items by kind (issues first) and number.
func sortItems(items []Item) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return items[i].Number < items[j].Number
	})
}
