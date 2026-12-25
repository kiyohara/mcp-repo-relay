package e2e

import (
	"context"
	"strings"
)

// BlockReason is the fixed reason why the sweep may not close a candidate
// (docs/dev/design/m4-github-e2e/ §3.9).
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
	// BlockRunNotEnded means that the marker's run has no end line as its
	// last line (it may still run) and the user did not name it.
	BlockRunNotEnded
	// BlockMarkerMismatch means that the records give the item another
	// marker than its title, or two different markers.
	BlockMarkerMismatch
	// BlockMarkerSearch means that a creation of a run has no number in its
	// record, and its marker does not find exactly one item.
	BlockMarkerSearch
	// BlockGateClosed means that the sweep was asked for before the gate
	// passed (or after it failed): it reads nothing and closes nothing.
	BlockGateClosed
	// BlockRecordWrite means that the record could not take the line that
	// names an item before it is touched; nothing more is touched.
	BlockRecordWrite
	// BlockRecordsUnreadable means that the records of the worktree could
	// not be read (a line this package does not write, a file that is not a
	// regular file): the sweep cannot tell what is whose.
	BlockRecordsUnreadable
	// BlockMarkerReused means that two runs of the records have the same
	// marker: the sweep cannot tell which run an item is of.
	BlockMarkerReused
	// BlockRecoveryUnverified means that the recovery of a candidate that
	// passed found, on its own reads, an item that is not the one checked
	// (another marker, another repository, an answer that cannot be read):
	// the sweep touches nothing more.
	BlockRecoveryUnverified
	// BlockKindMismatch means that one number is named both as an issue and
	// as a pull request (by the records, or by the lists): issues and pull
	// requests share the numbers, so one of the two is wrong.
	BlockKindMismatch
	// BlockNumberMismatch means that one marker and kind are given two
	// numbers (by the records, or by a candidate whose title shows a marker
	// and kind that the records, or another candidate, give another number):
	// a run creates one item of a kind.
	BlockNumberMismatch
)

var blockNames = map[BlockReason]string{
	BlockListUnreadable: "list-unreadable",
	BlockUnverified:     "unverified",
	BlockNoMarker:       "no-marker",
	BlockUnknownMarker:  "unknown-marker",
	BlockRunNotEnded:    "run-not-ended",
	BlockMarkerMismatch: "marker-mismatch",
	BlockMarkerSearch:   "marker-search",
	BlockGateClosed:     "gate-closed",
	BlockRecordWrite:    "record-write",

	BlockRecordsUnreadable:  "records-unreadable",
	BlockMarkerReused:       "marker-reused",
	BlockRecoveryUnverified: "recovery-unverified",
	BlockKindMismatch:       "kind-mismatch",
	BlockNumberMismatch:     "number-mismatch",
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
	// is one, nothing more was written after it: with BlockRecordWrite and
	// BlockRecoveryUnverified, the items before it were taken on (and the one
	// of BlockRecoveryUnverified was written to); with any other reason,
	// nothing was written at all.
	Blocked []SweepBlock
	// Recovered and Unrecovered are the candidates that the sweep recovered,
	// and those whose recovery it could not confirm.
	Recovered   []Item
	Unrecovered []Item
}

// Stopped reports whether the sweep stopped (the run is halted).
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
	// want is the marker that the records give the item (zero for an item
	// that only a list found).
	want Marker
	// recorded is true for an item of the records: it is checked and
	// recovered even when it is closed (a close without the label is put
	// right). An item that only a list found and that the get shows closed
	// is left alone.
	recorded bool
	// settles is set for an item that the marker of a run with an unsettled
	// creation found: the sweep writes a settled line for it (in place of
	// the swept line) before it touches it.
	settles bool
}

// Sweep runs row 0, the sweep of what earlier runs left (§3.9). It reads the
// records of the worktree itself, at its start (the root of the journal of
// the session; the folder of this run is one of them):
//
//  1. It gathers the candidates: the items that the records name whose
//     latest state is not recovered; the items that a record's marker finds
//     when the record has a creation without its number and no settled line;
//     the open issues with Label; and the open pull requests, of any base,
//     whose head ref is HeadBranch, whose title starts with the marker
//     prefix, or that have Label. Every list is read to its end. Records
//     that cannot be read, two runs with one marker, and two different
//     markers for one item in the records stop the sweep. A candidate that
//     the records name keeps their marker, recovered or not: it must have
//     that marker again.
//  2. It reads every candidate again (get) and checks it: the E2E
//     repository (for a pull request, head and base in it, refs HeadBranch
//     and BaseBranch), a marker at the start of the title that is exactly a
//     marker of a record, a run that has ended (or that the user named in
//     named), and for an item of the records, their marker. Whether a
//     candidate of a list is still open is read from this get, not from the
//     list.
//  3. When one candidate fails, it closes nothing: it returns every failure
//     and halts the run (no write at all after it).
//  4. Only when every candidate passed does it start the first write: for
//     each one, it writes the item and its marker to the record (a settled
//     line for an item that a marker of an unsettled creation found, a swept
//     line for the others), then recovers it (§3.9: pending review, label,
//     close, three re-reads). When a recovery finds that the item is not the
//     one it checked (BlockRecoveryUnverified), the sweep touches nothing
//     more and halts the run.
//
// It runs after rows 1 and 1a; before that, or after the gate failed, it
// reads nothing and halts the run.
func (s *Session) Sweep(ctx context.Context, named []Marker) SweepResult {
	var res SweepResult
	stop := func(b SweepBlock) SweepResult {
		res.Blocked = append(res.Blocked, b)
		s.halt()
		return res
	}
	if !s.writesOpen(PurposeRecovery) {
		return stop(SweepBlock{Reason: BlockGateClosed})
	}
	recs, err := loadRecords(s.journal.recordsRoot())
	if err != nil {
		return stop(SweepBlock{Reason: BlockRecordsUnreadable})
	}

	var recorded, ended []Marker
	for _, r := range recs.runs {
		if hasMarker(recorded, r.marker) {
			res.Blocked = append(res.Blocked, SweepBlock{Reason: BlockMarkerReused, TitleMarker: r.marker.String()})
			continue
		}
		recorded = append(recorded, r.marker)
	}
	for _, r := range recs.runs {
		if r.ended && !hasMarker(ended, r.marker) {
			ended = append(ended, r.marker)
		}
	}
	own, saved := s.journal.savedMarker()
	for _, m := range named {
		// The run of this session is never over: its own marker is not
		// taken as ended, even when it is named.
		if hasMarker(recorded, m) && (!saved || !sameMarker(own, m)) {
			ended = append(ended, m)
		}
	}
	if len(res.Blocked) > 0 {
		s.halt()
		return res
	}

	cands := map[Item]candidate{}
	add := func(c candidate) {
		// An item that the records name has their marker, whatever found
		// it, and even when the records say it was recovered.
		if ri, ok := recs.items[c.item]; ok {
			if !c.want.IsZero() && !sameMarker(c.want, ri.marker) {
				res.Blocked = append(res.Blocked, SweepBlock{Item: c.item, Reason: BlockMarkerMismatch})
				return
			}
			c.want = ri.marker
		}
		old, ok := cands[c.item]
		switch {
		case !ok:
			cands[c.item] = c
		case !c.want.IsZero() && !old.want.IsZero() && !sameMarker(c.want, old.want):
			res.Blocked = append(res.Blocked, SweepBlock{Item: c.item, Reason: BlockMarkerMismatch})
		case !c.want.IsZero():
			c.recorded = c.recorded || old.recorded
			c.settles = c.settles || old.settles
			cands[c.item] = c
		}
	}

	// 1. The candidates of the records.
	items := make([]Item, 0, len(recs.items))
	for it := range recs.items {
		items = append(items, it)
	}
	sortItems(items)
	for _, it := range items {
		ri := recs.items[it]
		switch {
		case ri.conflict != 0:
			res.Blocked = append(res.Blocked, SweepBlock{Item: it, Reason: ri.conflict})
		case !ri.recovered:
			add(candidate{item: it, want: ri.marker, recorded: true})
		}
	}
	for _, r := range recs.runs {
		for _, k := range []Kind{KindIssue, KindPull} {
			if !r.unsettled(k) {
				continue
			}
			it, hits, err := s.findByMarker(ctx, k, r.marker)
			if err != nil || hits != 1 {
				res.Blocked = append(res.Blocked, SweepBlock{Item: Item{Kind: k}, Reason: BlockMarkerSearch, TitleMarker: r.marker.String()})
				continue
			}
			if ri, ok := recs.items[it]; ok && ri.recovered && sameMarker(ri.marker, r.marker) {
				continue
			}
			add(candidate{item: it, want: r.marker, recorded: true, settles: true})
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
		if p.headRef == HeadBranch || strings.HasPrefix(p.title, markerPrefix) || p.labeled {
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
	var touch []Item
	for _, it := range order {
		// One number is one item: issues and pull requests share the
		// numbers, so a number named as both kinds is not closed.
		if _, both := cands[Item{Kind: otherKind(it.Kind), Number: it.Number}]; both || recs.kindConflict(it) {
			res.Blocked = append(res.Blocked, SweepBlock{Item: it, Reason: BlockKindMismatch})
			continue
		}
		m, skip, block := s.checkCandidate(ctx, cands[it], recorded, ended)
		switch {
		case block != nil:
			res.Blocked = append(res.Blocked, *block)
		case !skip:
			closable[it] = m
			touch = append(touch, it)
		}
	}
	res.Blocked = append(res.Blocked, oneNumberEach(recs, touch, closable)...)

	// 3. One failure: nothing is closed.
	if len(res.Blocked) > 0 {
		s.halt()
		return res
	}

	// 4. Every candidate passed: write each to the record, then recover it.
	for _, it := range touch {
		m := closable[it]
		var werr error
		if cands[it].settles {
			werr = s.journal.settled(it.Kind, m, &it)
		} else {
			werr = s.journal.swept(it, m)
		}
		if werr != nil {
			return stop(SweepBlock{Item: it, Reason: BlockRecordWrite})
		}
		s.track(it, m)
		f := s.recoverItem(ctx, it, m)
		switch f {
		case FailureNone:
			res.Recovered = append(res.Recovered, it)
		case FailureUnverified:
			// The item changed under the sweep (its marker, its
			// repository) or cannot be read: what was checked in step 2
			// no longer holds for it, and maybe not for the others.
			res.Unrecovered = append(res.Unrecovered, it)
			return stop(SweepBlock{Item: it, Reason: BlockRecoveryUnverified})
		default:
			res.Unrecovered = append(res.Unrecovered, it)
		}
	}
	return res
}

// checkCandidate reads c again and returns the marker of its title when the
// sweep may close it, skip when it is a candidate of a list that is closed
// now (left alone), or the reason why it may not be closed.
func (s *Session) checkCandidate(ctx context.Context, c candidate, recorded, ended []Marker) (Marker, bool, *SweepBlock) {
	step := StepSweepIssueGet
	if c.item.Kind == KindPull {
		step = StepSweepPullGet
	}
	block := func(r BlockReason, m Marker) *SweepBlock {
		return &SweepBlock{Item: c.item, Reason: r, TitleMarker: m.String()}
	}
	a, err := args(step, &c.item, nil)
	if err != nil {
		return Marker{}, false, block(BlockUnverified, Marker{})
	}
	r, o, err := s.call(ctx, step, PurposeRecovery, a)
	if err != nil || o != OutcomeOK {
		return Marker{}, false, block(BlockUnverified, Marker{})
	}
	v, err := readItem(c.item, r.Text)
	if err != nil {
		return Marker{}, false, block(BlockUnverified, Marker{})
	}
	m, ok := titleMarker(v.title)
	if v.closed && !c.recorded {
		// A closed item that only a list showed is left, but one that the
		// records name (recovered) must still show their marker: if it does
		// not, the records and the server disagree, and nothing is closed.
		if !c.want.IsZero() && (!ok || !sameMarker(m, c.want)) {
			return Marker{}, false, block(BlockMarkerMismatch, c.want)
		}
		return Marker{}, true, nil
	}
	if !ok {
		return Marker{}, false, block(BlockNoMarker, Marker{})
	}
	saved, known := findMarker(recorded, m)
	switch {
	case !known:
		return Marker{}, false, block(BlockUnknownMarker, m)
	case !hasMarker(ended, saved):
		return Marker{}, false, block(BlockRunNotEnded, saved)
	case !c.want.IsZero() && !sameMarker(saved, c.want):
		return Marker{}, false, block(BlockMarkerMismatch, saved)
	}
	// The marker that goes on is the one of the records that the title
	// matched, not the text of the answer.
	return saved, false, nil
}

// oneNumberEach checks that the candidates that passed give each marker and
// kind one number: the one of the records (created, settled or swept), when
// they give one, and otherwise the same for every candidate. A run creates
// one item of a kind, so a second number for its marker is not its item,
// even when the title shows the marker; every candidate in such a clash is
// blocked, and the sweep closes nothing.
func oneNumberEach(recs *recordSet, touch []Item, closable map[Item]Marker) []SweepBlock {
	var out []SweepBlock
	blocked := map[Item]bool{}
	block := func(it Item, m Marker) {
		if !blocked[it] {
			blocked[it] = true
			out = append(out, SweepBlock{Item: it, Reason: BlockNumberMismatch, TitleMarker: m.String()})
		}
	}
	first := map[markerKind]Item{}
	for _, it := range touch {
		m := closable[it]
		if n, ok := recs.numberOf(m, it.Kind); ok && n != it.Number {
			block(it, m)
			continue
		}
		key := markerKind{marker: m.String(), kind: it.Kind}
		if o, ok := first[key]; ok {
			block(o, m)
			block(it, m)
			continue
		}
		first[key] = it
	}
	return out
}

// hasMarker reports whether list has m (sameMarker: the whole text).
func hasMarker(list []Marker, m Marker) bool {
	_, ok := findMarker(list, m)
	return ok
}

// findMarker returns the element of list that is the same marker as m.
func findMarker(list []Marker, m Marker) (Marker, bool) {
	for _, x := range list {
		if sameMarker(x, m) {
			return x, true
		}
	}
	return Marker{}, false
}

// listOpenIssues reads every page of the open issues with Label. A page
// that repeats a number or a cursor, a list longer than the bound, or one
// whose issues are not as many as its last page counts, is not read to its
// end.
func (s *Session) listOpenIssues(ctx context.Context) ([]int, bool) {
	var all []int
	seen := map[int]bool{}
	cursors := map[string]bool{}
	cursor := ""
	for page := 0; page < sweepMaxPages; page++ {
		extra := map[string]any{argState: issueStateOpen, argLabels: []string{Label}, argPerPage: sweepPageSize}
		if cursor != "" {
			extra[argAfter] = cursor
		}
		a, err := args(StepSweepListIssues, nil, extra)
		if err != nil {
			return nil, false
		}
		r, o, err := s.call(ctx, StepSweepListIssues, PurposeRecovery, a)
		if err != nil || o != OutcomeOK {
			return nil, false
		}
		p, err := readIssueList(r.Text)
		if err != nil {
			return nil, false
		}
		for _, n := range p.numbers {
			if seen[n] {
				return nil, false
			}
			seen[n] = true
		}
		all = append(all, p.numbers...)
		if !p.more {
			return all, p.total == len(all)
		}
		if cursors[p.next] {
			return nil, false
		}
		cursors[p.next] = true
		cursor = p.next
	}
	return nil, false
}

// listOpenPulls reads every page of the open pull requests, of any base. The
// list ends at an empty page; a page that repeats a number, or a list longer
// than the bound, is not read to its end.
func (s *Session) listOpenPulls(ctx context.Context) ([]listedPull, bool) {
	var all []listedPull
	seen := map[int]bool{}
	for page := 1; page <= sweepMaxPages; page++ {
		a, err := args(StepSweepListPulls, nil, map[string]any{argState: pullStateOpen, argPerPage: sweepPageSize, argPage: page})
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
		if len(pulls) == 0 {
			return all, true
		}
		for _, p := range pulls {
			if seen[p.number] {
				return nil, false
			}
			seen[p.number] = true
		}
		all = append(all, pulls...)
	}
	return nil, false
}
