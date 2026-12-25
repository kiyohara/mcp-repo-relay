package e2e

import (
	"context"
	"errors"
)

// The settling of a creation whose result an earlier run did not learn
// (docs/dev/design/m4-github-e2e/ §3.5). That run stopped with the creation
// announced in its record and no number (errCreateUnresolved). Until it is
// settled, the sweep of every later run searches for its marker and stops
// when the search does not find exactly one item. It is settled, by a
// "settled" line in the record of the run that settles it:
//
//	settled<TAB><kind><TAB><marker><TAB><number or "none">
//
// in one of three ways:
//
//   - the sweep finds exactly one item by the marker and takes it on: it
//     writes the line with the number before it touches the item;
//   - SettleCreation: the user names the item (its kind and number); its get
//     must show the marker of the run, and the line names it. The sweep then
//     recovers it as an item of the records;
//   - SettleCreationNone: the user confirmed that nothing was made. The
//     confirmation is the caller's: this package only records it.
//
// A settled creation is not searched for again.

var (
	// errSettleRefused: the creation named is not one that may be settled:
	// the marker is not of exactly one earlier run, that run has no
	// creation of the kind without its result, the kind or the number is
	// not valid, or the records name the item with another marker or as
	// the other kind, or give the creation another number.
	errSettleRefused = errors.New("the creation cannot be settled: no earlier run of the marker has a creation of the kind without its result, or the records name the item with another marker")
	// errSettleUnverified: the get of the item named did not show the E2E
	// repository and the marker of the run in its title.
	errSettleUnverified = errors.New("the item named does not show the marker of the creation: nothing was settled")
	// errSettleRecord: the settled line could not be written.
	errSettleRecord = errors.New("the settling could not be written to the record")
)

// SettleCreation settles the creation of kind k of the earlier run whose
// marker is m with the item k number n: after a get of the item that shows
// the E2E repository (for a pull request, the head and base of §3.9) and m at
// the start of its title, it writes the settled line. It touches nothing on
// GitHub; the next Sweep recovers the item as an item of the records. It
// runs after rows 1 and 1a, before Sweep, while the run is not halted.
func (s *Session) SettleCreation(ctx context.Context, m Marker, k Kind, n int) error {
	it := Item{Kind: k, Number: n}
	if n <= 0 {
		return errSettleRefused
	}
	want, err := s.settleable(m, k, &it)
	if err != nil {
		return err
	}
	if _, confirmed := s.verify(ctx, getStep(k), PurposeRecovery, it, want, false); !confirmed {
		return errSettleUnverified
	}
	if s.journal.settled(k, want, &it) != nil {
		return errSettleRecord
	}
	// Until a sweep of this run checks the item and takes it on, the run
	// does not pass (Finish), and RecoverAll does not touch it.
	s.mu.Lock()
	s.settledOpen[it] = true
	s.mu.Unlock()
	return nil
}

// SettleCreationNone settles the creation of kind k of the earlier run whose
// marker is m as "nothing was made". The caller calls it only when the user
// confirmed that; it sends no call. It runs after rows 1 and 1a, before
// Sweep, while the run is not halted.
func (s *Session) SettleCreationNone(m Marker, k Kind) error {
	want, err := s.settleable(m, k, nil)
	if err != nil {
		return err
	}
	if s.journal.settled(k, want, nil) != nil {
		return errSettleRecord
	}
	return nil
}

// settleable reads the records and returns the marker of the run that may be
// settled (the value of the records, not the one passed): exactly one run of
// the records has m; it is not this run, and its folder comes before the one
// of this run (the records read a settled line only for the runs before it,
// so a later run is refused rather than settled in name only); it has a
// creation of kind k without its result; and the records do not name the
// item it with another marker, as the other kind, or in a disagreement,
// nor give m and k another number (one item of a kind per run).
func (s *Session) settleable(m Marker, k Kind, it *Item) (Marker, error) {
	if !s.writesOpen(PurposeRecovery) {
		return Marker{}, errWritesClosed
	}
	if k != KindIssue && k != KindPull {
		return Marker{}, errSettleRefused
	}
	if own, ok := s.journal.savedMarker(); ok && sameMarker(own, m) {
		return Marker{}, errSettleRefused
	}
	recs, err := loadRecords(s.journal.recordsRoot())
	if err != nil {
		return Marker{}, errRecords
	}
	r, count := recs.runOf(m)
	if count != 1 || !r.unsettled(k) || r.folder >= s.journal.folder() {
		return Marker{}, errSettleRefused
	}
	if it != nil {
		if ri, ok := recs.items[*it]; ok && (ri.conflict != 0 || !sameMarker(ri.marker, r.marker)) {
			return Marker{}, errSettleRefused
		}
		if recs.kindConflict(*it) {
			return Marker{}, errSettleRefused
		}
		if n, ok := recs.numberOf(r.marker, k); ok && n != it.Number {
			return Marker{}, errSettleRefused
		}
	}
	return r.marker, nil
}
