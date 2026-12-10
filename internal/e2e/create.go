package e2e

import (
	"context"
	"errors"
)

var (
	// errCreateFailed: the server answered the creation with an error; it
	// created nothing (the record says so).
	errCreateFailed = errors.New("the creation was answered with an error")
	// errCreateLost: the answer to the creation was lost and the marker did
	// not find exactly one item. The run stops; the marker stays in the
	// record, and the sweep of a later run looks for it again (§3.5).
	errCreateLost = errors.New("the answer to the creation was lost and the marker does not find exactly one item")
	// errLabel: the label of a new item was not there (row 6) or could not
	// be put (row 12); the item was recovered at once.
	errLabel = errors.New("the label of the new item is not there; the item was closed at once")
)

// SaveMarker saves the marker of the run in the record (§3.5). The harness
// calls it once, before row 6. When it fails, nothing is created, and the
// run stops.
func (s *Session) SaveMarker(m Marker) error {
	if err := s.journal.SaveMarker(m); err != nil {
		s.Stop()
		return err
	}
	return nil
}

// CreateIssue runs row 6: it creates the issue with the marker at the start
// of its title and in its body and with Label, and reads it again to see the
// label. The creation is sent only when the marker is saved and the
// creation is announced in the record. When the answer is lost, the marker
// finds the number (exactly one item, or the run stops). The number is
// recorded right after. When the label is not there, the issue is recovered
// (closed) at once and the other rows of the issue group are skipped.
func (s *Session) CreateIssue(ctx context.Context, title, body string) (Verified, error) {
	m, it, err := s.create(ctx, StepIssueCreate, KindIssue, map[string]any{
		"title":  "",
		"body":   body,
		"labels": []string{Label},
	}, title)
	if err != nil {
		return Verified{}, err
	}
	v, _, err := s.verify(ctx, StepIssueConfirmLabel, PurposeTest, it, m, true)
	if err != nil {
		s.Recover(ctx, Verified{item: it, marker: m})
		return Verified{}, errLabel
	}
	return v, nil
}

// CreatePull runs rows 11 and 12: it creates the pull request from
// HeadBranch to BaseBranch with the marker, reads it again (head and base in
// the E2E repository, the marker), and labels it with issue_write. When the
// label cannot be put, the pull request is recovered (closed) at once, and
// the other rows of the PR and review groups are skipped (§3.5).
func (s *Session) CreatePull(ctx context.Context, title, body string) (Verified, error) {
	m, it, err := s.create(ctx, StepPullCreate, KindPull, map[string]any{
		"title": "",
		"body":  body,
		"head":  HeadBranch,
		"base":  BaseBranch,
	}, title)
	if err != nil {
		return Verified{}, err
	}
	v, _, err := s.verify(ctx, StepPullVerify, PurposeTest, it, m, false)
	if err != nil {
		s.Recover(ctx, Verified{item: it, marker: m})
		return Verified{}, errNotVerified
	}
	a, err := args(StepPullLabel, &it, map[string]any{"labels": []string{Label}})
	if err != nil {
		return Verified{}, err
	}
	if _, o, err := s.call(ctx, StepPullLabel, PurposeTest, a); err != nil || o != OutcomeOK {
		s.Recover(ctx, v)
		return Verified{}, errLabel
	}
	return v, nil
}

// create sends the creation of step: the marker must be saved and the
// creation announced first. extra are the arguments; its title is replaced
// by the marker and title, and its body gets the marker.
func (s *Session) create(ctx context.Context, step StepID, k Kind, extra map[string]any, title string) (Marker, Item, error) {
	if !s.tracker.Ready(step) {
		s.tracker.Skip(step, ReasonDependency)
		return Marker{}, Item{}, errNotReady
	}
	if !s.writesOpen(PurposeTest) {
		s.tracker.Skip(step, ReasonStopped)
		return Marker{}, Item{}, errWritesClosed
	}
	m, ok := s.journal.Marker()
	if !ok {
		s.Stop()
		s.tracker.Skip(step, ReasonStopped)
		return Marker{}, Item{}, errMarkerNotSaved
	}
	if err := s.journal.announce(k); err != nil {
		s.Stop()
		s.tracker.Skip(step, ReasonStopped)
		return Marker{}, Item{}, err
	}
	extra["title"] = m.Title(title)
	if body, ok := extra["body"].(string); ok {
		extra["body"] = m.Body(body)
	}
	a, err := args(step, nil, extra)
	if err != nil {
		return Marker{}, Item{}, err
	}
	r, o, err := s.call(ctx, step, PurposeTest, a)

	var it Item
	switch {
	case err == nil && o == OutcomeOK:
		if n, rerr := readCreated(k, r.Text); rerr == nil {
			it = Item{Kind: k, Number: n}
			break
		}
		fallthrough
	case err != nil:
		// No usable answer: the item may or may not exist. Look for it by
		// the marker.
		found, ferr := s.findByMarker(ctx, k, m)
		if ferr != nil {
			s.Stop()
			return Marker{}, Item{}, errCreateLost
		}
		it = found
	default:
		// The server answered with an error: it created nothing.
		_ = s.journal.notCreated(k)
		return Marker{}, Item{}, errCreateFailed
	}

	s.track(it, m)
	if err := s.journal.created(it); err != nil {
		// The number is known here and the item is pending; the run
		// recovers it, and the sweep of a later run finds it by the
		// marker.
		s.Stop()
		return Marker{}, Item{}, err
	}
	return m, it, nil
}

// findByMarker looks for the item of kind k whose title starts with the
// marker m: a search with the repo: qualifier of the E2E repository, open
// and closed items. It returns the item when exactly one hit has exactly m at
// the start of its title.
func (s *Session) findByMarker(ctx context.Context, k Kind, m Marker) (Item, error) {
	step := StepSweepSearchIssues
	if k == KindPull {
		step = StepSweepSearchPulls
	}
	r, o, err := s.call(ctx, step, PurposeRecovery, searchArgs(markerSearchTerms(k, m)))
	if err != nil || o != OutcomeOK {
		return Item{}, errUnreadable
	}
	hits, err := readSearch(r.Text)
	if err != nil {
		return Item{}, err
	}
	var found []Item
	for _, h := range hits {
		if hm, ok := titleMarker(h.title); ok && sameMarker(hm, m) {
			found = append(found, Item{Kind: k, Number: h.number})
		}
	}
	if len(found) != 1 {
		return Item{}, errUnreadable
	}
	return found[0], nil
}
