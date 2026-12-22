package e2e

import (
	"context"
	"errors"
	"io"
)

var (
	// errCreateFailed: the creation was refused in the fixed form of a
	// refusal that shows that nothing was made, and a complete search by
	// the marker found no item: nothing was created (the record says so).
	errCreateFailed = errors.New("the creation was refused and the marker finds no item: nothing was created")
	// errCreateUnresolved: the creation was not answered with a number, and
	// the marker did not settle it (no item after an answer that does not
	// show that nothing was made, two items, or a search that could not be
	// read). The run stops; the creation stays announced in the record, and
	// a later run settles it: its sweep finds the item by the marker, or the
	// user names the creation (SettleCreation, SettleCreationNone).
	errCreateUnresolved = errors.New("the result of the creation is not known: the marker did not find exactly one item")
	// errLabelRecovered: the label of a new item was not there (row 6) or
	// could not be put (row 12); the item was recovered at once, and its
	// recovery was confirmed.
	errLabelRecovered = errors.New("the label of the new item is not there; the item was recovered at once")
	// errLabelUnrecovered: as errLabelRecovered, but the recovery of the
	// item could not be confirmed (the run is not a success).
	errLabelUnrecovered = errors.New("the label of the new item is not there; its recovery could not be confirmed")
	// errCreatedTwice: the record of the run already announced a creation
	// of this kind. A run (one journal, one session) creates one issue and
	// one pull request (§3.5; the second run of a group is another run, with
	// a new hub, §3.8): with a second one, "exactly one item with the
	// marker" would not tell which creation it was.
	errCreatedTwice = errors.New("the run already created an item of this kind; it creates one of each")
)

// SaveMarker makes the marker of the run from the clock of the session and
// rnd, and saves it in the record (§3.5). The harness calls it once, before
// row 2 (whose searches use it) and before row 6. When it fails, nothing is
// created, and the run stops.
func (s *Session) SaveMarker(rnd io.Reader) (Marker, error) {
	if s.isFinished() {
		return Marker{}, errFinished
	}
	m, err := newMarker(s.now(), rnd)
	if err == nil {
		err = s.journal.saveMarker(m)
	}
	if err != nil {
		s.Stop()
		return Marker{}, errMarkerNotSaved
	}
	return m, nil
}

// CreateIssue runs row 6: it creates the issue with the marker at the start
// of its title and in its body and with Label, and reads it again. The
// creation is sent only when the marker is saved and the creation is
// announced in the record. A creation that is not answered with a number is
// settled by the marker (create). When the get does not confirm the issue
// (its repository, its number, its marker), the run stops and nothing is
// written to it. When the label is not there, the issue is recovered at
// once and the other rows of the issue group are skipped; the error tells
// whether the recovery was confirmed.
func (s *Session) CreateIssue(ctx context.Context) (*Verified, error) {
	it, m, err := s.create(ctx, StepIssueCreate, KindIssue, func(m Marker) map[string]any {
		return map[string]any{argTitle: m.title(issueTitle), argBody: m.body(issueBody), argLabels: []string{Label}}
	})
	if err != nil {
		return nil, err
	}
	view, confirmed := s.verify(ctx, StepIssueConfirmLabel, PurposeTest, it, m, true)
	if !confirmed {
		s.Stop()
		return nil, errNotVerified
	}
	v := &Verified{owner: s.shared, item: it, marker: m}
	if !view.labeled {
		return nil, labelError(s.recoverItem(ctx, it, m))
	}
	return v, nil
}

// CreatePull runs rows 11 and 12: it creates the pull request from
// HeadBranch to BaseBranch with the marker, reads it again (head and base in
// the E2E repository, the marker), and labels it with issue_write. When the
// get does not confirm it, the run stops and nothing is written to it. When
// the label cannot be put, the pull request is recovered at once, and the
// other rows of the PR and review groups are skipped (§3.5).
func (s *Session) CreatePull(ctx context.Context) (*Verified, error) {
	it, m, err := s.create(ctx, StepPullCreate, KindPull, func(m Marker) map[string]any {
		return map[string]any{argTitle: m.title(pullTitle), argBody: m.body(pullBody), argHead: HeadBranch, argBase: BaseBranch}
	})
	if err != nil {
		return nil, err
	}
	if _, confirmed := s.verify(ctx, StepPullVerify, PurposeTest, it, m, false); !confirmed {
		s.Stop()
		return nil, errNotVerified
	}
	v := &Verified{owner: s.shared, item: it, marker: m}
	a, err := args(StepPullLabel, &it, map[string]any{argLabels: []string{Label}})
	if err != nil {
		return nil, err
	}
	if !s.tracker.ready(StepPullLabel) {
		s.tracker.skip(StepPullLabel, ReasonDependency)
		return nil, labelError(s.recoverItem(ctx, it, m))
	}
	if _, o, err := s.call(ctx, StepPullLabel, PurposeTest, a); err != nil || o != OutcomeOK {
		return nil, labelError(s.recoverItem(ctx, it, m))
	}
	return v, nil
}

// labelError returns the error of a creation whose label failed, after the
// recovery f.
func labelError(f RecoveryFailure) error {
	if f == FailureNone {
		return errLabelRecovered
	}
	return errLabelUnrecovered
}

// create sends the creation of step: the marker must be saved and the
// creation announced first; build makes the arguments with the marker. It
// returns the new item, recorded and pending, and the marker.
//
// An answer with a number of the E2E repository gives the item. Every other
// answer is an unexpected row (or a 403), which stays one whatever the search
// finds, and is settled by a complete search by the marker (§3.5):
//
//   - exactly one item: it is the new item. A timeout or an error may come
//     after GitHub created it; [read] CreateIssue (pkg/github/issues.go)
//     itself answers "issue created but requested labels were not fully
//     applied" as a tool error, and create_pull_request has such an error
//     only for reviewers, which the harness never asks for;
//   - no item, after a refusal of the fixed form that shows that nothing was
//     made (isClearRefusal: the permission 403 of the POST of the
//     creation): nothing was created, and the record says so;
//   - anything else (no item after another error, no answer or an
//     unreadable answer, two items, a search that cannot be read): the run
//     stops, and the creation stays announced in the record until a later
//     run settles it. The search index may lag behind a creation, so no
//     item is not taken as "nothing was made" on its own.
func (s *Session) create(ctx context.Context, step StepID, k Kind, build func(Marker) map[string]any) (Item, Marker, error) {
	if s.isFinished() {
		return Item{}, Marker{}, errFinished
	}
	if !s.tracker.ready(step) {
		s.tracker.skip(step, ReasonDependency)
		return Item{}, Marker{}, errNotReady
	}
	if !s.writesOpen(PurposeTest) {
		s.tracker.skip(step, ReasonStopped)
		return Item{}, Marker{}, errWritesClosed
	}
	m, ok := s.journal.savedMarker()
	if !ok {
		s.Stop()
		s.tracker.skip(step, ReasonStopped)
		return Item{}, Marker{}, errMarkerNotSaved
	}
	if err := s.journal.announce(k); errors.Is(err, errCreatedTwice) {
		// The row already has the result of the first creation: a misuse
		// of the entry adds no row.
		return Item{}, Marker{}, errCreatedTwice
	} else if err != nil {
		s.Stop()
		s.tracker.skip(step, ReasonStopped)
		return Item{}, Marker{}, errMarkerNotSaved
	}
	a, err := args(step, nil, build(m))
	if err != nil {
		return Item{}, Marker{}, err
	}
	n := 0
	r, o, err := s.callCheck(ctx, step, PurposeTest, a, func(r Reply) (err error) {
		n, err = readCreated(k, r.Text)
		return err
	})

	var it Item
	answered := err == nil
	switch {
	case answered && o == OutcomeOK:
		it = Item{Kind: k, Number: n}
	default:
		found, hits, ferr := s.findByMarker(ctx, k, m)
		te, readable := readToolError(r.Text)
		refused := answered && r.RPCError == nil && r.IsError && readable && isClearRefusal(k, te)
		switch {
		case ferr == nil && hits == 1:
			it = found
		case ferr == nil && hits == 0 && refused:
			if err := s.journal.notCreated(k); err != nil {
				s.Stop()
			}
			return Item{}, Marker{}, errCreateFailed
		default:
			s.Stop()
			return Item{}, Marker{}, errCreateUnresolved
		}
	}

	s.track(it, m)
	if err := s.journal.created(it); err != nil {
		// The number is known here and the item is pending; the run
		// recovers it, and the sweep of a later run finds it by the
		// marker.
		s.Stop()
		return Item{}, Marker{}, err
	}
	return it, m, nil
}

// findByMarker looks for the items of kind k whose title starts with the
// marker m: a complete search with the repo: qualifier of the E2E
// repository, open and closed items. It returns the number of hits whose
// title has exactly m at its start, and the item when there is one.
func (s *Session) findByMarker(ctx context.Context, k Kind, m Marker) (Item, int, error) {
	step := StepSweepSearchIssues
	if k == KindPull {
		step = StepSweepSearchPulls
	}
	a, err := args(step, nil, map[string]any{argQuery: markerQuery(k, m), argPerPage: searchPageSize})
	if err != nil {
		return Item{}, 0, err
	}
	r, o, err := s.call(ctx, step, PurposeRecovery, a)
	if err != nil || o != OutcomeOK {
		return Item{}, 0, errUnreadable
	}
	hits, err := readSearch(k, r.Text)
	if err != nil {
		return Item{}, 0, err
	}
	var found []Item
	for _, h := range hits {
		if hm, ok := titleMarker(h.title); ok && sameMarker(hm, m) {
			found = append(found, Item{Kind: k, Number: h.number})
		}
	}
	if len(found) == 1 {
		return found[0], 1, nil
	}
	return Item{}, len(found), nil
}
