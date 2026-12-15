package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	res := h3.s.Sweep(context.Background(), nil)
	if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, n}}) {
		t.Fatalf("Sweep of run 3 = %+v, want the issue recovered", res)
	}
	if searchedSince(h3.fake, before) {
		t.Error("run 3 searched for the settled creation")
	}
	if it := h3.fake.item(KindIssue, n); !it.closed || !slices.Contains(it.labels, Label) {
		t.Error("the settled issue was not closed and labeled")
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
	runBefore := h2.readFile(runFileName)
	for _, tt := range []struct {
		name string
		do   func() error
		want error
	}{
		{"unknown marker", func() error { return h2.s.SettleCreation(ctx, other, KindIssue, 300) }, errSettleRefused},
		{"own marker", func() error { return h2.s.SettleCreationNone(own, KindIssue) }, errSettleRefused},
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
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}, Item{KindIssue, 6}))
	leftIssue(h.fake, 5, m)
	leftIssue(h.fake, 6, m)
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
