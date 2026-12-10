package e2e

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// endedRun returns the record lines of an earlier run with marker m that
// ended, and that created the items (none of them recovered).
func endedRun(m Marker, created ...Item) []string {
	lines := []string{"marker\t" + m.String()}
	for _, it := range created {
		lines = append(lines, "creating\t"+it.Kind.String(), "created\t"+it.Kind.String()+"\t"+itoa(it.Number))
	}
	return append(lines, "end\tnormal\t2026-12-01T09:10:00Z")
}

// openRun is endedRun without the end line (a run that was killed, or still
// runs).
func openRun(m Marker, created ...Item) []string {
	lines := endedRun(m, created...)
	return lines[:len(lines)-1]
}

func itoa(n int) string { return strconv.Itoa(n) }

// leftIssue and leftPull add, to the fake, an open item of an earlier run
// with marker m.
func leftIssue(f *fakeGitHub, n int, m Marker) *fakeItem {
	return f.add(&fakeItem{kind: KindIssue, number: n, title: m.Title("left issue"), labels: []string{Label}})
}

func leftPull(f *fakeGitHub, n int, m Marker) *fakeItem {
	return f.add(&fakeItem{kind: KindPull, number: n, title: m.Title("left pr"), labels: []string{Label}, pending: 1})
}

// TestSweepClosesOnlyRecordedEndedMarkers: what an ended run of the records
// left open is recovered: the pending review deleted, closed, and confirmed
// by the three re-reads.
func TestSweepClosesOnlyRecordedEndedMarkers(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}, Item{KindPull, 6}))
	leftIssue(h.fake, 5, m)
	leftPull(h.fake, 6, m)
	h.openGate()

	res := h.s.Sweep(context.Background(), h.records(), nil)
	if res.Stopped() {
		t.Fatalf("Sweep stopped: %+v", res.Blocked)
	}
	if want := []Item{{KindIssue, 5}, {KindPull, 6}}; !slices.Equal(res.Recovered, want) {
		t.Errorf("Recovered = %v, want %v", res.Recovered, want)
	}
	for _, it := range []*fakeItem{h.fake.item(KindIssue, 5), h.fake.item(KindPull, 6)} {
		if !it.closed || !slices.Contains(it.labels, Label) || it.pending != 0 {
			t.Errorf("%v #%d: closed=%v labels=%v pending=%d, want closed, labeled, no pending", it.kind, it.number, it.closed, it.labels, it.pending)
		}
	}
	if got := h.s.Unrecovered(); len(got) != 0 {
		t.Errorf("Unrecovered = %v, want none", got)
	}
}

// TestSweepStopsWithoutClosing: one candidate that the sweep may not close
// is enough for it to close nothing (§3.9), whatever the others are. Every
// case also has a candidate that alone would be closed.
func TestSweepStopsWithoutClosing(t *testing.T) {
	ours := testMarker(t, 1)
	other := testMarker(t, 2)
	tests := []struct {
		name   string
		recs   [][]string
		setup  func(f *fakeGitHub)
		reason BlockReason
	}{
		{
			name:   "marker not in the records",
			setup:  func(f *fakeGitHub) { leftIssue(f, 7, other) },
			reason: BlockUnknownMarker,
		},
		{
			name: "marker that only shares the prefix",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindIssue, number: 7, title: markerPrefix + "something] x", labels: []string{Label}})
			},
			reason: BlockNoMarker,
		},
		{
			name: "marker with a longer random part",
			setup: func(f *fakeGitHub) {
				long := strings.TrimSuffix(ours.String(), "]") + "0]"
				f.add(&fakeItem{kind: KindIssue, number: 7, title: long + " x", labels: []string{Label}})
			},
			reason: BlockNoMarker,
		},
		{
			name:   "run without an end line",
			recs:   [][]string{openRun(other, Item{KindIssue, 7})},
			setup:  func(f *fakeGitHub) { leftIssue(f, 7, other) },
			reason: BlockRunNotEnded,
		},
		{
			name: "e2e issue without a marker",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindIssue, number: 7, title: "made by hand", labels: []string{Label}})
			},
			reason: BlockNoMarker,
		},
		{
			name: "pr of the same head and base without a marker",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: "someone's pr"})
			},
			reason: BlockNoMarker,
		},
		{
			name: "pr from a fork with a head of the same name",
			setup: func(f *fakeGitHub) {
				p := leftPull(f, 7, ours)
				p.headRepo = "someone/" + Repo
			},
			reason: BlockUnverified,
		},
		{
			name: "pr of a record with another base",
			recs: [][]string{endedRun(other, Item{KindPull, 7})},
			setup: func(f *fakeGitHub) {
				p := leftPull(f, 7, other)
				p.baseRef = "release"
			},
			reason: BlockUnverified,
		},
		{
			name: "answer without the field of the repository",
			setup: func(f *fakeGitHub) {
				leftIssue(f, 7, ours).noHTML = true
			},
			reason: BlockUnverified,
		},
		{
			name: "item of another repository in the answer",
			setup: func(f *fakeGitHub) {
				leftIssue(f, 7, ours).htmlURL = "https://github.com/someone/elsewhere/issues/7"
			},
			reason: BlockUnverified,
		},
		{
			name:   "record of a number with another marker",
			recs:   [][]string{endedRun(other, Item{KindIssue, 7})},
			setup:  func(f *fakeGitHub) { leftIssue(f, 7, ours) },
			reason: BlockMarkerMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recs := append([][]string{endedRun(ours, Item{KindIssue, 5})}, tt.recs...)
			h := newHarness(t, recs...)
			leftIssue(h.fake, 5, ours) // closable on its own
			tt.setup(h.fake)
			h.openGate()
			before := len(h.fake.Calls())

			res := h.s.Sweep(context.Background(), h.records(), nil)

			if !res.Stopped() {
				t.Fatalf("Sweep did not stop; recovered %v", res.Recovered)
			}
			found := false
			for _, b := range res.Blocked {
				if b.Item.Number == 7 && b.Reason == tt.reason {
					found = true
				}
			}
			if !found {
				t.Errorf("Blocked = %+v, want #7 with %v", res.Blocked, tt.reason)
			}
			h.requireNoWritesSince(before)
			if h.fake.item(KindIssue, 5).closed {
				t.Error("the closable issue #5 was closed although another candidate stopped the sweep")
			}
			// Halted: no write of any purpose after it.
			if _, err := h.s.CreateIssue(context.Background(), "x", "y"); err == nil {
				t.Error("CreateIssue after a stopped sweep succeeded")
			}
			h.s.RecoverAll(context.Background())
			h.requireNoWritesSince(before)
			if v := Judge(h.s.VerdictInput()); v != VerdictStopped {
				t.Errorf("verdict = %v, want stopped", v)
			}
		})
	}
}

// TestSweepReadsEveryCandidateBeforeTheFirstClose: the first write comes
// after the last get of a candidate.
func TestSweepReadsEveryCandidateBeforeTheFirstClose(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}, Item{KindIssue, 8}, Item{KindPull, 6}))
	leftIssue(h.fake, 5, m)
	leftIssue(h.fake, 8, m)
	leftPull(h.fake, 6, m)
	h.openGate()
	before := len(h.fake.Calls())

	res := h.s.Sweep(context.Background(), h.records(), nil)
	if res.Stopped() {
		t.Fatalf("Sweep stopped: %+v", res.Blocked)
	}
	calls := h.fake.Calls()[before:]
	firstWrite := slices.IndexFunc(calls, func(c fakeCall) bool { return slices.Contains(writeTools, c.tool) })
	if firstWrite < 0 {
		t.Fatal("no write at all")
	}
	read := map[Item]bool{}
	for _, c := range calls[:firstWrite] {
		switch {
		case c.tool == "issue_read" && c.method() == "get":
			read[Item{KindIssue, number(c.args, issueNumberArg)}] = true
		case c.tool == "pull_request_read" && c.method() == "get":
			read[Item{KindPull, number(c.args, pullNumberArg)}] = true
		}
	}
	for _, it := range []Item{{KindIssue, 5}, {KindIssue, 8}, {KindPull, 6}} {
		if !read[it] {
			t.Errorf("%v was not read before the first write (call %d)", it, firstWrite)
		}
	}
}

// TestSweepNamedRun: a run without an end line is closed only when the user
// names its marker (--sweep-only), and a named marker that no record has
// changes nothing.
func TestSweepNamedRun(t *testing.T) {
	m := testMarker(t, 3)
	stranger := testMarker(t, 4)
	h := newHarness(t, openRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	h.openGate()

	res := h.s.Sweep(context.Background(), h.records(), []Marker{stranger, m})
	if res.Stopped() {
		t.Fatalf("Sweep stopped: %+v", res.Blocked)
	}
	if !h.fake.item(KindIssue, 5).closed {
		t.Error("the issue of the named run was not closed")
	}
}

// TestSweepRepairsClosedWithoutLabel: an item of the records that is closed
// but has no label is labeled and confirmed (§3.9).
func TestSweepRepairsClosedWithoutLabel(t *testing.T) {
	m := testMarker(t, 1)
	run := endedRun(m, Item{KindIssue, 5})
	run = append(run[:len(run)-1], "unrecovered\tissue\t5\tno-label", run[len(run)-1])
	h := newHarness(t, run)
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m.Title("x"), closed: true})
	h.openGate()

	res := h.s.Sweep(context.Background(), h.records(), nil)
	if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, 5}}) {
		t.Fatalf("Sweep = %+v, want #5 recovered", res)
	}
	it := h.fake.item(KindIssue, 5)
	if !slices.Contains(it.labels, Label) || !it.closed {
		t.Errorf("issue #5: labels=%v closed=%v, want labeled and closed", it.labels, it.closed)
	}
	if n := h.fake.count("issue_write", "update"); n != 1 {
		t.Errorf("issue_write update calls = %d, want 1 (the label; no second close)", n)
	}
	if !strings.Contains(h.readFile(runFileName), "recovered\tissue\t5\n") {
		t.Error("run.txt does not record the recovery of issue #5")
	}
}

// TestSweepSkipsRecoveredItems: an item whose recovery a record confirmed is
// not a candidate of the records any more.
func TestSweepSkipsRecoveredItems(t *testing.T) {
	m := testMarker(t, 1)
	run := endedRun(m, Item{KindIssue, 5})
	run = append(run[:len(run)-1], "recovered\tissue\t5", run[len(run)-1])
	h := newHarness(t, run)
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m.Title("x"), closed: true, labels: []string{Label}})
	h.openGate()
	before := len(h.fake.Calls())

	res := h.s.Sweep(context.Background(), h.records(), nil)
	if res.Stopped() || len(res.Recovered) != 0 {
		t.Fatalf("Sweep = %+v, want nothing to do", res)
	}
	h.requireNoWritesSince(before)
}

// TestSweepFindsAnnouncedCreationByMarker: a creation that the record
// announced without its number is found by the marker (exactly one), and
// stops the sweep otherwise.
func TestSweepFindsAnnouncedCreationByMarker(t *testing.T) {
	m := testMarker(t, 1)
	lost := []string{"marker\t" + m.String(), "creating\tissue", "end\tinterrupted\t2026-12-01T09:10:00Z"}

	t.Run("one", func(t *testing.T) {
		h := newHarness(t, lost)
		h.fake.add(&fakeItem{kind: KindIssue, number: 9, title: m.Title("x")}) // no label: not in the list
		h.openGate()
		res := h.s.Sweep(context.Background(), h.records(), nil)
		if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, 9}}) {
			t.Fatalf("Sweep = %+v, want #9 recovered", res)
		}
	})
	for _, n := range []int{0, 2} {
		t.Run(itoa(n), func(t *testing.T) {
			h := newHarness(t, lost)
			for i := 0; i < n; i++ {
				h.fake.add(&fakeItem{kind: KindIssue, number: 9 + i, title: m.Title("x")})
			}
			h.openGate()
			before := len(h.fake.Calls())
			res := h.s.Sweep(context.Background(), h.records(), nil)
			if !res.Stopped() || res.Blocked[0].Reason != BlockMarkerSearch {
				t.Fatalf("Sweep = %+v, want a stop for the marker search", res)
			}
			h.requireNoWritesSince(before)
		})
	}
}

// TestSweepListUnreadable: a list that cannot be read stops the sweep.
func TestSweepListUnreadable(t *testing.T) {
	h := newHarness(t)
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "list_pull_requests" {
			return Reply{Text: `{"unexpected": true}`}, nil, true
		}
		return Reply{}, nil, false
	}
	h.openGate()
	res := h.s.Sweep(context.Background(), h.records(), nil)
	if !res.Stopped() || res.Blocked[0].Reason != BlockListUnreadable {
		t.Fatalf("Sweep = %+v, want a stop for the list", res)
	}
}
