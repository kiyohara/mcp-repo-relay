package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// unusableSearch is an override of the fake: every search answers a text
// that is not a search.
var unusableSearch = func(c fakeCall) (Reply, error, bool) {
	if c.tool == "search_issues" || c.tool == "search_pull_requests" {
		return Reply{Text: "not a search answer"}, nil, true
	}
	return Reply{}, nil, false
}

// searchedSince reports whether the fake saw a search at or after the call
// from.
func searchedSince(f *fakeGitHub, from int) bool {
	for _, c := range f.Calls()[from:] {
		if c.tool == "search_issues" || c.tool == "search_pull_requests" {
			return true
		}
	}
	return false
}

// unresolvedRun runs a first run whose creation of an issue is not resolved:
// the answer is lost, and the search finds nothing. When made is true, the
// issue was made all the same. It returns the marker of the run and the
// number of the issue (0 when none was made).
func unresolvedRun(t *testing.T, h *harness, made bool) (Marker, int) {
	t.Helper()
	m := h.start()
	unresolvedCreation(t, h, made)
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupNotConfirmed, EndNormal); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range h.fake.sorted(KindIssue) {
		if strings.HasPrefix(it.title, m.String()) {
			n = it.number
		}
	}
	return m, n
}

// unresolvedCreation makes the creation of an issue of the started run of h
// unresolved: the answer is lost, and the search finds nothing (made: the
// issue was made all the same).
func unresolvedCreation(t *testing.T, h *harness, made bool) {
	t.Helper()
	createOverride(h, KindIssue, made, Reply{}, errors.New("eof"))
	prev := h.fake.override
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "search_issues" {
			return Reply{Text: `{"total_count":0,"incomplete_results":false,"items":[]}`}, nil, true
		}
		return prev(c)
	}
	if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, errCreateUnresolved) {
		t.Fatalf("CreateIssue = %v, want errCreateUnresolved", err)
	}
	h.fake.override = nil
}

// TestSettleCreationThreeRuns: run 1 does not learn the result of its
// creation; the sweep of run 2 cannot settle it and stops; in run 3 the user
// names the item, and the sweep recovers it without searching again (C-7,
// A5).
func TestSettleCreationThreeRuns(t *testing.T) {
	h := newHarness(t)
	m, n := unresolvedRun(t, h, true)
	if n == 0 {
		t.Fatal("the fake did not make the issue")
	}

	h2 := h.next()
	h2.fake.override = unusableSearch
	h2.openGate()
	if res := h2.s.Sweep(context.Background(), nil); !res.Stopped() || res.Blocked[0].Reason != BlockMarkerSearch {
		t.Fatalf("Sweep of run 2 = %+v, want a stop for the marker search", res)
	}
	if _, err := h2.s.Finish(Versions{}, Counts{}, CleanupNotConfirmed, EndNormal); err != nil {
		t.Fatal(err)
	}

	h3 := h2.next()
	h3.openGate()
	before := len(h3.fake.Calls())
	if err := h3.s.SettleCreation(context.Background(), m, KindIssue, n); err != nil {
		t.Fatalf("SettleCreation = %v", err)
	}
	if !strings.Contains(h3.readFile(runFileName), "settled\tissue\t"+m.String()+"\t"+itoa(n)+"\n") {
		t.Error("run.txt does not settle the creation with the item")
	}
	if err := h3.s.SettleCreation(context.Background(), m, KindIssue, n); !errors.Is(err, errSettleRefused) {
		t.Errorf("second SettleCreation = %v, want errSettleRefused", err)
	}
	if got := h3.s.Unrecovered(); !slices.Equal(got, []Item{{KindIssue, n}}) {
		t.Errorf("Unrecovered after the settling = %v, want the issue (S1)", got)
	}
	res := h3.s.Sweep(context.Background(), nil)
	if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, n}}) {
		t.Fatalf("Sweep of run 3 = %+v, want the issue recovered", res)
	}
	if got := h3.s.Unrecovered(); len(got) != 0 {
		t.Errorf("Unrecovered after the sweep = %v, want none", got)
	}
	if searchedSince(h3.fake, before) {
		t.Error("run 3 searched for the settled creation")
	}
	if it := h3.fake.item(KindIssue, n); !it.closed || !slices.Contains(it.labels, Label) {
		t.Error("the settled issue was not closed and labeled")
	}
}

// TestSettledItemNeedsTheSweep: an item settled by number is not recovered
// until a sweep checks it and takes it on: RecoverAll does not touch it, and a
// Finish before the sweep is not a success (S1).
func TestSettledItemNeedsTheSweep(t *testing.T) {
	h := newHarness(t)
	m, n := unresolvedRun(t, h, true)
	h2 := h.next()
	h2.openGate()
	ctx := context.Background()
	if err := h2.s.SettleCreation(ctx, m, KindIssue, n); err != nil {
		t.Fatalf("SettleCreation = %v", err)
	}
	before := len(h2.fake.Calls())
	if got := h2.s.RecoverAll(ctx); !slices.Equal(got, []Item{{KindIssue, n}}) {
		t.Errorf("RecoverAll = %v, want the settled issue still not recovered", got)
	}
	if n := len(h2.fake.Calls()) - before; n != 0 {
		t.Errorf("RecoverAll sent %d calls, want none", n)
	}
	v, err := h2.s.Finish(Versions{}, Counts{}, CleanupNotConfirmed, EndNormal)
	if err != nil {
		t.Fatal(err)
	}
	if v != VerdictUnrecovered {
		t.Errorf("Finish = %v, want %v", v, VerdictUnrecovered)
	}
	if h2.fake.item(KindIssue, n).closed {
		t.Error("the settled issue was closed without a sweep")
	}
}

// TestSettleOnlyAnEarlierRun: a journal opened before the run that it would
// settle is refused: the records read a settled line only for the runs
// before it (S4).
func TestSettleOnlyAnEarlierRun(t *testing.T) {
	h := newHarness(t)
	early := h.next()
	late := early.next()
	m, n := unresolvedRun(t, late, true)
	// Another minute: the marker of early is not the one of late.
	h.clock.advance(time.Minute)
	if own := early.start(); sameMarker(own, m) {
		t.Fatal("early and late have one marker")
	}
	runBefore := early.readFile(runFileName)
	if err := early.s.SettleCreation(context.Background(), m, KindIssue, n); !errors.Is(err, errSettleRefused) {
		t.Errorf("SettleCreation of a later run = %v, want errSettleRefused", err)
	}
	if err := early.s.SettleCreationNone(m, KindIssue); !errors.Is(err, errSettleRefused) {
		t.Errorf("SettleCreationNone of a later run = %v, want errSettleRefused", err)
	}
	if early.readFile(runFileName) != runBefore {
		t.Error("a refused settling wrote to run.txt")
	}
}

// TestSettleCreationNone: a creation that the user confirmed made nothing is
// settled without a call; the next sweep does not search for it.
func TestSettleCreationNone(t *testing.T) {
	h := newHarness(t)
	m, n := unresolvedRun(t, h, false)
	if n != 0 {
		t.Fatal("the fake made an issue")
	}
	h2 := h.next()
	h2.fake.override = unusableSearch
	h2.openGate()
	before := len(h2.fake.Calls())
	if err := h2.s.SettleCreationNone(m, KindIssue); err != nil {
		t.Fatalf("SettleCreationNone = %v", err)
	}
	if len(h2.fake.Calls()) != before {
		t.Error("SettleCreationNone sent a call")
	}
	if !strings.Contains(h2.readFile(runFileName), "settled\tissue\t"+m.String()+"\tnone\n") {
		t.Error("run.txt does not settle the creation as none")
	}
	if res := h2.s.Sweep(context.Background(), nil); res.Stopped() {
		t.Fatalf("Sweep = %+v, want no stop", res.Blocked)
	}
	if searchedSince(h2.fake, before) {
		t.Error("the sweep searched for the settled creation")
	}
}

// TestSettleCreationRefuses: only a creation of exactly one earlier run that
// has no result may be settled, only after rows 1 and 1a, and only with an
// item that shows the marker and that the records do not give to another
// marker. A refusal writes nothing.
func TestSettleCreationRefuses(t *testing.T) {
	h := newHarness(t)
	m, n := unresolvedRun(t, h, true)
	other := testMarker(t, 9)
	h.fake.add(&fakeItem{kind: KindIssue, number: 300, title: other.title("x")})
	h.fake.add(&fakeItem{kind: KindIssue, number: 301, title: m.title("x")})

	h2 := h.next()
	ctx := context.Background()
	if err := h2.s.SettleCreation(ctx, m, KindIssue, n); !errors.Is(err, errWritesClosed) {
		t.Errorf("SettleCreation before the gate = %v, want errWritesClosed", err)
	}
	own := h2.start()
	// The run of h2 has its own creation without a result: the records of
	// its folder show an unsettled creation of its marker.
	unresolvedCreation(t, h2, true)
	var ownIssue int
	for _, it := range h2.fake.sorted(KindIssue) {
		if strings.HasPrefix(it.title, own.String()) {
			ownIssue = it.number
		}
	}
	if ownIssue == 0 {
		t.Fatal("the fake did not make the issue of the run")
	}
	runBefore := h2.readFile(runFileName)
	for _, tt := range []struct {
		name string
		do   func() error
		want error
	}{
		{"unknown marker", func() error { return h2.s.SettleCreation(ctx, other, KindIssue, 300) }, errSettleRefused},
		{"own marker", func() error { return h2.s.SettleCreationNone(own, KindIssue) }, errSettleRefused},
		{"own marker and its item", func() error { return h2.s.SettleCreation(ctx, own, KindIssue, ownIssue) }, errSettleRefused},
		{"kind without an unsettled creation", func() error { return h2.s.SettleCreationNone(m, KindPull) }, errSettleRefused},
		{"bad number", func() error { return h2.s.SettleCreation(ctx, m, KindIssue, 0) }, errSettleRefused},
		{"bad kind", func() error { return h2.s.SettleCreationNone(m, Kind(0)) }, errSettleRefused},
		{"item of another marker", func() error { return h2.s.SettleCreation(ctx, m, KindIssue, 300) }, errSettleUnverified},
		{"missing item", func() error { return h2.s.SettleCreation(ctx, m, KindIssue, 999) }, errSettleUnverified},
	} {
		if err := tt.do(); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	if h2.readFile(runFileName) != runBefore {
		t.Error("a refused settling wrote to run.txt")
	}

	// An item that the records give to another run is refused.
	writeRecord(t, h2.root, "20261201T000059Z", endedRun(other, Item{KindIssue, 301})...)
	if err := h2.s.SettleCreation(ctx, m, KindIssue, 301); !errors.Is(err, errSettleRefused) {
		t.Errorf("an item of another record = %v, want errSettleRefused", err)
	}
	// A number that the records name as the other kind is refused, even
	// when the get of the issue shows the marker (D-2).
	h2.fake.add(&fakeItem{kind: KindIssue, number: 302, title: m.title("x")})
	writeRecord(t, h2.root, "20261201T000057Z", endedRun(testMarker(t, 8), Item{KindPull, 302})...)
	if err := h2.s.SettleCreation(ctx, m, KindIssue, 302); !errors.Is(err, errSettleRefused) {
		t.Errorf("a number of the other kind = %v, want errSettleRefused", err)
	}
	// A creation that the records already give a number (a sweep took an
	// item of the marker on) is not settled with another one (D-1).
	h2.fake.add(&fakeItem{kind: KindIssue, number: 304, title: m.title("x")})
	writeRecord(t, h2.root, "20261201T000056Z", "marker\t"+testMarker(t, 7).String(), "swept\tissue\t303\t"+m.String(), endLine)
	if err := h2.s.SettleCreation(ctx, m, KindIssue, 304); !errors.Is(err, errSettleRefused) {
		t.Errorf("a second number of the creation = %v, want errSettleRefused", err)
	}
	if h2.readFile(runFileName) != runBefore {
		t.Error("a refused settling wrote to run.txt")
	}
	// Two runs with the marker: which one is not known.
	writeRecord(t, h2.root, "20261201T000058Z", endedRun(m)...)
	if err := h2.s.SettleCreation(ctx, m, KindIssue, n); !errors.Is(err, errSettleRefused) {
		t.Errorf("a marker of two runs = %v, want errSettleRefused", err)
	}
}

// TestSweepStopsWhenARecoveryFindsAnotherItem: when the re-read of a
// recovery shows that the item is not the one checked (its marker changed),
// the sweep touches nothing more (C-3).
func TestSweepStopsWhenARecoveryFindsAnotherItem(t *testing.T) {
	// Two earlier runs, one issue each (a run creates one item of a kind).
	m := testMarker(t, 1)
	m2 := testMarker(t, 2)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}), endedRun(m2, Item{KindIssue, 6}))
	leftIssue(h.fake, 5, m)
	leftIssue(h.fake, 6, m2)
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && number(c.args, issueNumberArg) == 5 && c.args[argState] == stateClosed {
			h.fake.item(KindIssue, 5).title = testMarker(h.t, 9).title("changed")
		}
		return Reply{}, nil, false
	}
	h.openGate()
	res := h.s.Sweep(context.Background(), nil)
	if !slices.Contains(res.Blocked, SweepBlock{Item: Item{KindIssue, 5}, Reason: BlockRecoveryUnverified}) {
		t.Fatalf("Blocked = %+v, want #5 unverified in its recovery", res.Blocked)
	}
	for _, c := range h.fake.writes() {
		if number(c.args, issueNumberArg) == 6 {
			t.Errorf("a write on #6 after the stop: %s %s", c.tool, c.method())
		}
	}
	if h.fake.item(KindIssue, 6).closed {
		t.Error("#6 was closed after the stop")
	}
	if r := h.s.writesOpen(PurposeRecovery); r {
		t.Error("the run is not halted")
	}
}

// TestSweepRecoveredItemKeepsItsMarker: an item that the records name, even
// as recovered, must show their marker when it is a candidate again (C-3).
func TestSweepRecoveredItemKeepsItsMarker(t *testing.T) {
	m := testMarker(t, 1)
	m2 := testMarker(t, 2)
	h := newHarness(t, beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5"), endedRun(m2))
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m2.title("x"), labels: []string{Label}})
	h.openGate()
	before := len(h.fake.Calls())
	res := h.s.Sweep(context.Background(), nil)
	if !slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool {
		return b.Item == Item{KindIssue, 5} && b.Reason == BlockMarkerMismatch
	}) {
		t.Fatalf("Blocked = %+v, want #5 of another marker", res.Blocked)
	}
	h.requireNoWritesSince(before)
}

// TestSweepOneNumberPerMarkerAndKind: a run creates one item of a kind, so
// the records' number (created or settled) is the one item of its marker
// and kind, and two candidates of one marker and kind are not closed (D-1).
func TestSweepOneNumberPerMarkerAndKind(t *testing.T) {
	ctx := context.Background()
	blocked := func(res SweepResult, n int, r BlockReason) bool {
		return slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool {
			return b.Item == Item{KindIssue, n} && b.Reason == r
		})
	}

	// The search finds two items of the marker; the user settles #n; the
	// next sweep also finds the other one, with the label and the marker in
	// its title. It closes neither (D-1).
	t.Run("settled, then another", func(t *testing.T) {
		h := newHarness(t)
		m, n := unresolvedRun(t, h, true)
		extra := leftIssue(h.fake, 300, m).number
		h2 := h.next()
		h2.openGate()
		if res := h2.s.Sweep(ctx, nil); !res.Stopped() || res.Blocked[0].Reason != BlockMarkerSearch {
			t.Fatalf("Sweep of run 2 = %+v, want a stop for the marker search", res)
		}
		if _, err := h2.s.Finish(Versions{}, Counts{}, CleanupNotConfirmed, EndNormal); err != nil {
			t.Fatal(err)
		}
		h3 := h2.next()
		h3.openGate()
		if err := h3.s.SettleCreation(ctx, m, KindIssue, n); err != nil {
			t.Fatalf("SettleCreation = %v", err)
		}
		before := len(h3.fake.Calls())
		res := h3.s.Sweep(ctx, nil)
		if !blocked(res, extra, BlockNumberMismatch) {
			t.Fatalf("Blocked = %+v, want #%d of a second number", res.Blocked, extra)
		}
		h3.requireNoWritesSince(before)
	})

	// The search lags: it finds only #n, while the list shows the other
	// one. Neither is taken on, and no settled line is written (D-1).
	t.Run("lagging search", func(t *testing.T) {
		h := newHarness(t)
		m, n := unresolvedRun(t, h, true)
		extra := leftIssue(h.fake, 300, m).number
		h2 := h.next()
		h2.openGate()
		h2.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "search_issues" {
				return Reply{Text: `{"total_count":1,"incomplete_results":false,"items":[{"number":` + itoa(n) + `,"title":"` + m.String() + ` x"}]}`}, nil, true
			}
			return Reply{}, nil, false
		}
		before := len(h2.fake.Calls())
		res := h2.s.Sweep(ctx, nil)
		if !blocked(res, n, BlockNumberMismatch) || !blocked(res, extra, BlockNumberMismatch) {
			t.Fatalf("Blocked = %+v, want #%d and #%d of one marker", res.Blocked, n, extra)
		}
		h2.requireNoWritesSince(before)
		if strings.Contains(h2.readFile(runFileName), "settled\t") {
			t.Error("run.txt settles the creation")
		}
	})

	// The number of the created line is the one item of the marker: another
	// item with the marker is not closed, and neither is the first (D-1).
	t.Run("created", func(t *testing.T) {
		m := testMarker(t, 1)
		h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
		leftIssue(h.fake, 5, m)
		leftIssue(h.fake, 6, m)
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(ctx, nil)
		if !blocked(res, 6, BlockNumberMismatch) {
			t.Fatalf("Blocked = %+v, want #6 of a second number", res.Blocked)
		}
		h.requireNoWritesSince(before)
	})
}

// TestSweepOneKindPerNumber: issues and pull requests share the numbers. A
// number that the records name as a pull request is not closed as an issue,
// and records that name one number as both kinds stop the sweep (D-2).
func TestSweepOneKindPerNumber(t *testing.T) {
	ctx := context.Background()
	t.Run("recovered pull request, listed as an issue", func(t *testing.T) {
		mA := testMarker(t, 1)
		mB := testMarker(t, 2)
		h := newHarness(t, beforeEnd(endedRun(mA, Item{KindPull, 5}), "recovered\tpr\t5"), endedRun(mB))
		leftIssue(h.fake, 5, mB)
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(ctx, nil)
		if !slices.Contains(res.Blocked, SweepBlock{Item: Item{KindIssue, 5}, Reason: BlockKindMismatch}) {
			t.Fatalf("Blocked = %+v, want issue #5 named as a pull request", res.Blocked)
		}
		h.requireNoWritesSince(before)
		if h.fake.item(KindIssue, 5).closed {
			t.Error("issue #5 was closed")
		}
	})
	t.Run("records of both kinds", func(t *testing.T) {
		mA := testMarker(t, 1)
		mB := testMarker(t, 2)
		h := newHarness(t, endedRun(mA, Item{KindIssue, 5}), endedRun(mB, Item{KindPull, 5}))
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(ctx, nil)
		for _, it := range []Item{{KindIssue, 5}, {KindPull, 5}} {
			if !slices.Contains(res.Blocked, SweepBlock{Item: it, Reason: BlockKindMismatch}) {
				t.Errorf("Blocked = %+v, want %v of two kinds", res.Blocked, it)
			}
		}
		h.requireNoWritesSince(before)
	})
}

// TestSweepNamedOwnMarker: the marker of the run itself is not taken as
// ended, even when it is named: the sweep does not take on its own
// creation (S2).
func TestSweepNamedOwnMarker(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	own := h.start()
	v, err := h.s.CreateIssue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := len(h.fake.Calls())
	res := h.s.Sweep(ctx, []Marker{own})
	if !slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool {
		return b.Item == v.Item() && b.Reason == BlockRunNotEnded
	}) {
		t.Fatalf("Blocked = %+v, want the own issue of a run not ended", res.Blocked)
	}
	h.requireNoWritesSince(before)
	if h.fake.item(KindIssue, v.Item().Number).closed {
		t.Error("the own issue was closed by the sweep")
	}
}

// TestSweepClosedItemOfTheRecords: an item that the records name (here,
// recovered) and that a stale list still shows open is checked against the
// marker of the records even when its get shows it closed: another marker
// stops the sweep before any write (S3).
func TestSweepClosedItemOfTheRecords(t *testing.T) {
	m := testMarker(t, 1)
	m2 := testMarker(t, 2)
	h := newHarness(t, beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5"), endedRun(m2, Item{KindIssue, 6}))
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m2.title("x"), closed: true, labels: []string{Label}})
	leftIssue(h.fake, 6, m2)
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "list_issues" {
			return Reply{Text: `{"issues":[{"number":5},{"number":6}],"totalCount":2,"pageInfo":{"hasNextPage":false,"endCursor":""}}`}, nil, true
		}
		return Reply{}, nil, false
	}
	h.openGate()
	before := len(h.fake.Calls())
	res := h.s.Sweep(context.Background(), nil)
	if !slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool {
		return b.Item == Item{KindIssue, 5} && b.Reason == BlockMarkerMismatch
	}) {
		t.Fatalf("Blocked = %+v, want #5 of another marker", res.Blocked)
	}
	h.requireNoWritesSince(before)
	if h.fake.item(KindIssue, 6).closed {
		t.Error("#6 was closed")
	}
}

// TestSweepReadsTheRecordsItself: the sweep reads the records of the root of
// its journal: two runs of one marker, or records that cannot be read, stop
// it before any call; the folder of the run itself is one of them (C-6).
func TestSweepReadsTheRecordsItself(t *testing.T) {
	m := testMarker(t, 1)
	t.Run("marker of two runs", func(t *testing.T) {
		h := newHarness(t, endedRun(m, Item{KindIssue, 5}), endedRun(m))
		leftIssue(h.fake, 5, m)
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(context.Background(), nil)
		if !slices.Contains(res.Blocked, SweepBlock{Reason: BlockMarkerReused, TitleMarker: m.String()}) {
			t.Fatalf("Blocked = %+v, want the marker reused", res.Blocked)
		}
		if n := len(h.fake.Calls()) - before; n != 0 {
			t.Errorf("calls = %d, want 0", n)
		}
	})
	t.Run("records that cannot be read", func(t *testing.T) {
		h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
		if err := os.WriteFile(filepath.Join(h.root, "20261201T000000Z", runFileName), []byte("format\t2\nnote\tx\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(context.Background(), nil)
		if !slices.Contains(res.Blocked, SweepBlock{Reason: BlockRecordsUnreadable}) {
			t.Fatalf("Blocked = %+v, want the records unreadable", res.Blocked)
		}
		if n := len(h.fake.Calls()) - before; n != 0 {
			t.Errorf("calls = %d, want 0", n)
		}
	})
	t.Run("own folder", func(t *testing.T) {
		h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
		leftIssue(h.fake, 5, m)
		h.start()
		res := h.s.Sweep(context.Background(), nil)
		if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, 5}}) {
			t.Fatalf("Sweep = %+v, want #5 recovered", res)
		}
	})
	// The folder of the run is read too: an item with the marker of the run
	// is of a run that is recorded and not ended, not of an unknown marker.
	t.Run("own folder is read", func(t *testing.T) {
		h := newHarness(t)
		own := h.start()
		leftIssue(h.fake, 7, own)
		res := h.s.Sweep(context.Background(), nil)
		if !slices.Contains(res.Blocked, SweepBlock{Item: Item{KindIssue, 7}, Reason: BlockRunNotEnded, TitleMarker: own.String()}) {
			t.Fatalf("Blocked = %+v, want #7 of the run not ended", res.Blocked)
		}
	})
}

// TestFinishChecksItsArgumentsFirst: with a cleanup or an end that is not a
// constant, Finish writes nothing and the run goes on; a later Finish ends
// it (should-fix).
func TestFinishChecksItsArgumentsFirst(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	before := h.readFile(runFileName)
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, End(0)); !errors.Is(err, errBadArgs) {
		t.Fatalf("Finish(End(0)) = %v, want errBadArgs", err)
	}
	if _, err := h.s.Finish(Versions{}, Counts{}, Cleanup(0), EndNormal); !errors.Is(err, errBadArgs) {
		t.Fatalf("Finish(Cleanup(0)) = %v, want errBadArgs", err)
	}
	if h.readFile(runFileName) != before {
		t.Error("a refused Finish wrote to run.txt")
	}
	if _, err := os.Stat(filepath.Join(h.j.Dir(), summaryFileName)); !os.IsNotExist(err) {
		t.Error("a refused Finish wrote summary.tsv")
	}
	v, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal)
	if err != nil || v != VerdictSuccess {
		t.Fatalf("Finish = %v, %v; want success", v, err)
	}
	if !strings.Contains(h.readFile(runFileName), "verdict\tsuccess\n") {
		t.Error("run.txt lacks the verdict")
	}
}
