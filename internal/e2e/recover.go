package e2e

import (
	"context"
	"sort"
)

// RecoveryFailure is the fixed reason why the recovery of an item was not
// confirmed (docs/design/m4-github-e2e.md §3.9).
type RecoveryFailure int

const (
	// FailureNone means that the recovery was confirmed.
	FailureNone RecoveryFailure = iota
	// FailureUnverified means that the get did not show the item as one of
	// the run in the E2E repository (or could not be read). Nothing was
	// written to it.
	FailureUnverified
	// FailureNoLabel means that the re-read of the labels did not show
	// Label.
	FailureNoLabel
	// FailureNotClosed means that the re-read of the item did not show it
	// closed.
	FailureNotClosed
	// FailurePendingReview means that the re-read of the reviews of the pull
	// request did not show that no pending review is left.
	FailurePendingReview
	// FailureNotAttempted means that the run ended before it recovered the
	// item.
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

// recoverItem recovers it, an item whose title starts with marker m, and
// records the result (§3.9):
//
//  1. read it again (get): unless the answer shows that very item of the E2E
//     repository with m at the start of its title, nothing is written
//     (FailureUnverified);
//  2. for a pull request, delete a pending review that is left (or whose
//     absence cannot be read);
//  3. put Label back when the labels do not show it (or cannot be read); a
//     failure here does not stop the close;
//  4. close it when it is open (row 22 for a pull request, 23 for an issue);
//  5. read again, separately, the labels, the state and (for a pull request)
//     the reviews. The recovery is confirmed only when all three show what
//     they must: Label, closed, no pending review. A close that went through
//     on an item whose label could not be put back is not a recovery.
//
// The items of this run are taken off the pending list; an item whose
// recovery is not confirmed goes to the unrecovered list.
func (s *Session) recoverItem(ctx context.Context, it Item, m Marker) RecoveryFailure {
	f := s.recoverSteps(ctx, it, m)
	s.mu.Lock()
	delete(s.pending, it)
	if f == FailureNone {
		delete(s.unrecovered, it)
	} else {
		s.unrecovered[it] = true
	}
	s.mu.Unlock()
	if f == FailureNone {
		_ = s.journal.recovered(it)
	} else {
		_ = s.journal.unrecovered(it, f)
	}
	return f
}

func (s *Session) recoverSteps(ctx context.Context, it Item, m Marker) RecoveryFailure {
	_, view, err := s.verify(ctx, getStep(it.Kind), PurposeRecovery, it, m, false)
	if err != nil {
		return FailureUnverified
	}

	if it.Kind == KindPull {
		if n, err := s.pendingReviews(ctx, it); err != nil || n > 0 {
			s.write(ctx, StepRecoverDeletePending, it, nil)
		}
	}
	if has, err := s.hasLabel(ctx, it); err != nil || !has {
		s.write(ctx, StepRecoverLabel, it, map[string]any{"labels": []string{Label}})
	}
	if !view.closed {
		if it.Kind == KindPull {
			s.write(ctx, StepPullClose, it, map[string]any{"state": "closed"})
		} else {
			s.write(ctx, StepIssueClose, it, map[string]any{"state": "closed", "state_reason": stateReasonCompleted})
		}
	}

	// The three re-reads, each on its own.
	if has, err := s.hasLabel(ctx, it); err != nil || !has {
		return FailureNoLabel
	}
	if _, view, err := s.verify(ctx, getStep(it.Kind), PurposeRecovery, it, m, false); err != nil || !view.closed {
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

// hasLabel reads the labels of it (get_labels) and reports whether Label is
// one of them.
func (s *Session) hasLabel(ctx context.Context, it Item) (bool, error) {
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

// pendingReviews reads the reviews of the pull request it (get_reviews) and
// returns how many are pending.
func (s *Session) pendingReviews(ctx context.Context, it Item) (int, error) {
	a, err := args(StepRecoverGetReviews, &it, nil)
	if err != nil {
		return 0, err
	}
	r, o, err := s.call(ctx, StepRecoverGetReviews, PurposeRecovery, a)
	if err != nil || o != OutcomeOK {
		return 0, errUnreadable
	}
	return readPendingReviews(r.Text)
}

// Recover recovers v, an item that this run created, at once: the label of
// row 6 was not there, or row 12 failed (§3.5), or the run ends.
func (s *Session) Recover(ctx context.Context, v Verified) RecoveryFailure {
	return s.recoverItem(ctx, v.item, v.marker)
}

// RecoverAll recovers every item that this run created (or the sweep took
// on) and whose recovery is not confirmed yet, issues first, in the order of
// their numbers. It returns the items whose recovery is still not confirmed.
func (s *Session) RecoverAll(ctx context.Context) []Item {
	for _, it := range s.Unrecovered() {
		s.mu.Lock()
		want := s.markers[it]
		s.mu.Unlock()
		s.recoverItem(ctx, it, want)
	}
	return s.Unrecovered()
}

// track puts it, whose title starts with m, on the pending list.
func (s *Session) track(it Item, m Marker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending[it] = true
	s.markers[it] = m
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
