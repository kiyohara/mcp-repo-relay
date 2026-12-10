package e2e

import (
	"context"
	"strings"
)

// BlockReason is the fixed reason why the sweep may not close a candidate
// (docs/design/m4-github-e2e.md §3.9).
type BlockReason int

const (
	// BlockListUnreadable means that a list of the candidates could not be
	// read to its end. The sweep cannot know that it saw them all.
	BlockListUnreadable BlockReason = iota + 1
	// BlockUnverified means that the get did not show the item in the E2E
	// repository (for a pull request: head and base in the E2E repository,
	// head HeadBranch, base BaseBranch), or could not be read.
	BlockUnverified
	// BlockNoMarker means that the title does not start with a run marker
	// (another user's item, or one made by hand).
	BlockNoMarker
	// BlockUnknownMarker means that the marker is not one saved in the
	// records of this worktree (another worktree, another Mac).
	BlockUnknownMarker
	// BlockRunNotEnded means that the marker's run has no end line (it may
	// still run) and the user did not name it.
	BlockRunNotEnded
	// BlockMarkerMismatch means that the record has this number with another
	// marker.
	BlockMarkerMismatch
	// BlockMarkerSearch means that a creation of a run has no number in its
	// record, and its marker does not find exactly one item.
	BlockMarkerSearch
)

var blockNames = map[BlockReason]string{
	BlockListUnreadable: "list-unreadable",
	BlockUnverified:     "unverified",
	BlockNoMarker:       "no-marker",
	BlockUnknownMarker:  "unknown-marker",
	BlockRunNotEnded:    "run-not-ended",
	BlockMarkerMismatch: "marker-mismatch",
	BlockMarkerSearch:   "marker-search",
}

// String returns the fixed word of the reason.
func (b BlockReason) String() string {
	if s, ok := blockNames[b]; ok {
		return s
	}
	return "unknown"
}

// SweepBlock is a candidate that the sweep may not close.
type SweepBlock struct {
	// Item is the candidate. Its Number is 0 for a marker that found no
	// single item, and for a list that could not be read.
	Item   Item
	Reason BlockReason
	// TitleMarker is the run marker at the start of the title, when there is
	// one. It comes from the server: the harness shows it on the user's
	// terminal only, and never writes it to a record.
	TitleMarker string
}

// SweepResult is the result of a sweep.
type SweepResult struct {
	// Blocked are the candidates that the sweep may not close. When there
	// is one, nothing was written.
	Blocked []SweepBlock
	// Recovered and Unrecovered are the candidates that the sweep recovered,
	// and those whose recovery it could not confirm.
	Recovered   []Item
	Unrecovered []Item
}

// Stopped reports whether the sweep stopped without writing.
func (r SweepResult) Stopped() bool { return len(r.Blocked) > 0 }

// sweepPageSize and sweepMaxPages bound the lists of the sweep. A list
// longer than that is not read to its end, and the sweep stops.
const (
	sweepPageSize = 100
	sweepMaxPages = 20
)

// candidate is an item that the sweep looks at.
type candidate struct {
	item Item
	// want is the marker that the record has for the item (zero for an item
	// that only a list found).
	want Marker
}

// Sweep runs row 0, the sweep of what earlier runs left (§3.9):
//
//  1. It gathers the candidates: the items that the records have without a
//     confirmed recovery, the items that a record's marker finds when the
//     record has a creation without its number, the open issues with
//     Label, and the open pull requests to BaseBranch whose head ref is
//     HeadBranch or whose title starts with the marker prefix. Every list is
//     read to its end.
//  2. It reads every candidate again (get) and checks it: the E2E
//     repository (for a pull request, head and base in it, refs HeadBranch
//     and BaseBranch), a marker at the start of the title that is exactly a
//     marker of a record, a run that has ended (or that the user named in
//     named), and for an item of a record, that record's marker.
//  3. When one candidate fails, it closes nothing: it returns every failure
//     and halts the run (no write at all after it).
//  4. Only when every candidate passed does it start the first write: it
//     recovers each one (§3.9: pending review, label, close, three
//     re-reads).
//
// It runs after rows 1 and 1a; before that the writes are closed and it
// does nothing but report a halt.
func (s *Session) Sweep(ctx context.Context, recs *Records, named []Marker) SweepResult {
	var res SweepResult
	if !s.writesOpen(PurposeRecovery) {
		res.Blocked = append(res.Blocked, SweepBlock{Reason: BlockListUnreadable})
		s.halt()
		return res
	}

	var recorded, ended []Marker
	for _, r := range recs.runs {
		recorded = append(recorded, r.marker)
		if r.ended {
			ended = append(ended, r.marker)
		}
	}
	for _, m := range named {
		if hasMarker(recorded, m) {
			ended = append(ended, m)
		}
	}

	cands := map[Item]candidate{}
	add := func(c candidate) {
		if old, ok := cands[c.item]; ok && !old.want.IsZero() {
			return
		}
		cands[c.item] = c
	}

	// 1. The candidates of the records.
	for _, r := range recs.runs {
		for _, it := range r.created {
			if !recs.recovered[it] {
				add(candidate{item: it, want: r.marker})
			}
		}
		for _, k := range []Kind{KindIssue, KindPull} {
			if r.announced[k] <= r.settled[k] {
				continue
			}
			it, err := s.findByMarker(ctx, k, r.marker)
			if err != nil {
				res.Blocked = append(res.Blocked, SweepBlock{Item: Item{Kind: k}, Reason: BlockMarkerSearch, TitleMarker: r.marker.String()})
				continue
			}
			if !recs.recovered[it] {
				add(candidate{item: it, want: r.marker})
			}
		}
	}

	// 1. The candidates of the lists.
	issues, ok := s.listOpenIssues(ctx)
	if !ok {
		res.Blocked = append(res.Blocked, SweepBlock{Item: Item{Kind: KindIssue}, Reason: BlockListUnreadable})
	}
	for _, n := range issues {
		add(candidate{item: Item{Kind: KindIssue, Number: n}})
	}
	pulls, ok := s.listOpenPulls(ctx)
	if !ok {
		res.Blocked = append(res.Blocked, SweepBlock{Item: Item{Kind: KindPull}, Reason: BlockListUnreadable})
	}
	for _, p := range pulls {
		if p.headRef == HeadBranch || strings.HasPrefix(p.title, markerPrefix) {
			add(candidate{item: Item{Kind: KindPull, Number: p.number}})
		}
	}

	// 2. Every candidate, read again and checked, before any write.
	order := make([]Item, 0, len(cands))
	for it := range cands {
		order = append(order, it)
	}
	sortItems(order)
	closable := map[Item]Marker{}
	for _, it := range order {
		m, block := s.checkCandidate(ctx, cands[it], recorded, ended)
		if block != nil {
			res.Blocked = append(res.Blocked, *block)
			continue
		}
		closable[it] = m
	}

	// 3. One failure: nothing is closed.
	if len(res.Blocked) > 0 {
		s.halt()
		return res
	}

	// 4. Every candidate passed: recover them.
	for _, it := range order {
		m := closable[it]
		s.track(it, m)
		_ = s.journal.swept(it)
		if f := s.recoverItem(ctx, it, m); f == FailureNone {
			res.Recovered = append(res.Recovered, it)
		} else {
			res.Unrecovered = append(res.Unrecovered, it)
		}
	}
	return res
}

// checkCandidate reads c again and returns the marker of its title when the
// sweep may close it, or the reason why not.
func (s *Session) checkCandidate(ctx context.Context, c candidate, recorded, ended []Marker) (Marker, *SweepBlock) {
	step := StepSweepIssueGet
	if c.item.Kind == KindPull {
		step = StepSweepPullGet
	}
	block := func(r BlockReason, m Marker) *SweepBlock {
		return &SweepBlock{Item: c.item, Reason: r, TitleMarker: m.String()}
	}
	a, err := args(step, &c.item, nil)
	if err != nil {
		return Marker{}, block(BlockUnverified, Marker{})
	}
	r, o, err := s.call(ctx, step, PurposeRecovery, a)
	if err != nil || o != OutcomeOK {
		return Marker{}, block(BlockUnverified, Marker{})
	}
	v, err := readItem(c.item, r.Text)
	if err != nil {
		return Marker{}, block(BlockUnverified, Marker{})
	}
	m, ok := titleMarker(v.title)
	switch {
	case !ok:
		return Marker{}, block(BlockNoMarker, Marker{})
	case !hasMarker(recorded, m):
		return Marker{}, block(BlockUnknownMarker, m)
	case !hasMarker(ended, m):
		return Marker{}, block(BlockRunNotEnded, m)
	case !c.want.IsZero() && !sameMarker(m, c.want):
		return Marker{}, block(BlockMarkerMismatch, m)
	}
	return m, nil
}

// hasMarker reports whether list has m (sameMarker: the whole text).
func hasMarker(list []Marker, m Marker) bool {
	for _, x := range list {
		if sameMarker(x, m) {
			return true
		}
	}
	return false
}

// listOpenIssues reads every page of the open issues with Label.
func (s *Session) listOpenIssues(ctx context.Context) ([]int, bool) {
	var all []int
	cursor := ""
	for page := 0; page < sweepMaxPages; page++ {
		extra := map[string]any{"state": "OPEN", "labels": []string{Label}, "perPage": sweepPageSize}
		if cursor != "" {
			extra["after"] = cursor
		}
		a, err := args(StepSweepListIssues, nil, extra)
		if err != nil {
			return nil, false
		}
		r, o, err := s.call(ctx, StepSweepListIssues, PurposeRecovery, a)
		if err != nil || o != OutcomeOK {
			return nil, false
		}
		numbers, next, more, err := readIssueList(r.Text)
		if err != nil {
			return nil, false
		}
		all = append(all, numbers...)
		if !more {
			return all, true
		}
		cursor = next
	}
	return nil, false
}

// listOpenPulls reads every page of the open pull requests to BaseBranch.
func (s *Session) listOpenPulls(ctx context.Context) ([]listedPull, bool) {
	var all []listedPull
	for page := 1; page <= sweepMaxPages; page++ {
		a, err := args(StepSweepListPulls, nil, map[string]any{"state": "open", "base": BaseBranch, "perPage": sweepPageSize, "page": page})
		if err != nil {
			return nil, false
		}
		r, o, err := s.call(ctx, StepSweepListPulls, PurposeRecovery, a)
		if err != nil || o != OutcomeOK {
			return nil, false
		}
		pulls, err := readPullList(r.Text)
		if err != nil {
			return nil, false
		}
		all = append(all, pulls...)
		if len(pulls) < sweepPageSize {
			return all, true
		}
	}
	return nil, false
}
