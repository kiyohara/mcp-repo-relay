package e2e

import (
	"context"
	"errors"
	"os"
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
	return append(lines, endLine)
}

// endLine is a well-formed end line.
const endLine = "end\tnormal\t2026-12-01T09:10:00Z"

// openRun is endedRun without the end line (a run that was killed, or still
// runs).
func openRun(m Marker, created ...Item) []string {
	lines := endedRun(m, created...)
	return lines[:len(lines)-1]
}

// beforeEnd inserts lines before the end line of run.
func beforeEnd(run []string, lines ...string) []string {
	out := slices.Clone(run[:len(run)-1])
	out = append(out, lines...)
	return append(out, run[len(run)-1])
}

func itoa(n int) string { return strconv.Itoa(n) }

// leftIssue and leftPull add, to the fake, an open item of an earlier run
// with marker m.
func leftIssue(f *fakeGitHub, n int, m Marker) *fakeItem {
	return f.add(&fakeItem{kind: KindIssue, number: n, title: m.title("left issue"), labels: []string{Label}})
}

func leftPull(f *fakeGitHub, n int, m Marker) *fakeItem {
	return f.add(&fakeItem{kind: KindPull, number: n, title: m.title("left pr"), labels: []string{Label}, pending: 1})
}

// TestSweepClosesOnlyRecordedEndedMarkers: what an ended run of the records
// left open is recovered: the pending review deleted, closed, and confirmed
// by the three re-reads; the record names each item with its marker before
// it is touched.
func TestSweepClosesOnlyRecordedEndedMarkers(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}, Item{KindPull, 6}))
	leftIssue(h.fake, 5, m)
	leftPull(h.fake, 6, m)
	h.openGate()

	res := h.s.Sweep(context.Background(), nil)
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
	run := h.readFile(runFileName)
	for _, it := range []Item{{KindIssue, 5}, {KindPull, 6}} {
		swept := strings.Index(run, "swept\t"+it.Kind.String()+"\t"+itoa(it.Number)+"\t"+m.String()+"\n")
		rec := strings.Index(run, "recovered\t"+it.Kind.String()+"\t"+itoa(it.Number)+"\n")
		if swept < 0 || rec < swept {
			t.Errorf("run.txt: swept line of %v at %d, recovered at %d; want the swept line first", it, swept, rec)
		}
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
			name:   "run with lines after its end line",
			recs:   [][]string{append(endedRun(other, Item{KindIssue, 7}), "stage\tcalls\t2026-12-01T09:11:00Z")},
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
			name: "pr of the fixture head without a marker",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: "someone's pr"})
			},
			reason: BlockNoMarker,
		},
		{
			name: "pr of the fixture head to another base",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: "someone's pr", baseRef: "release"})
			},
			reason: BlockUnverified,
		},
		{
			name: "labeled pr of another head and base",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: ours.title("x"), labels: []string{Label}, headRef: "feature", baseRef: "develop"})
			},
			reason: BlockUnverified,
		},
		{
			// Found by its label only: no marker prefix, another head
			// (A3).
			name: "labeled pr without a marker, another head",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: "someone's pr", labels: []string{Label}, headRef: "feature"})
			},
			reason: BlockUnverified,
		},
		{
			name: "pr with a marker prefix, another head, no label",
			setup: func(f *fakeGitHub) {
				f.add(&fakeItem{kind: KindPull, number: 7, title: ours.title("x"), headRef: "feature", baseRef: "develop"})
			},
			reason: BlockUnverified,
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
		{
			name: "two records with two markers for one number",
			recs: [][]string{
				endedRun(other, Item{KindIssue, 7}),
				// A third marker: ours already has #5 (one number each).
				{"swept\tissue\t7\t" + testMarker(t, 3).String(), "unrecovered\tissue\t7\tnot-closed", endLine},
			},
			setup:  func(f *fakeGitHub) { leftIssue(f, 7, other) },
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

			res := h.s.Sweep(context.Background(), nil)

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
			if _, err := h.s.CreateIssue(context.Background()); err == nil {
				t.Error("CreateIssue after a stopped sweep succeeded")
			}
			h.s.RecoverAll(context.Background())
			h.requireNoWritesSince(before)
			if v := judge(h.s.verdictInput()); v != VerdictStopped {
				t.Errorf("verdict = %v, want stopped", v)
			}
		})
	}
}

// TestSweepReadsEveryCandidateBeforeTheFirstClose: the first write comes
// after the last get of a candidate.
func TestSweepReadsEveryCandidateBeforeTheFirstClose(t *testing.T) {
	m := testMarker(t, 1)
	m2 := testMarker(t, 2)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}, Item{KindPull, 6}), endedRun(m2, Item{KindIssue, 8}))
	leftIssue(h.fake, 5, m)
	leftIssue(h.fake, 8, m2)
	leftPull(h.fake, 6, m)
	h.openGate()
	before := len(h.fake.Calls())

	res := h.s.Sweep(context.Background(), nil)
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

// TestSweepListsEveryPage: a candidate that stops the sweep on a later page
// of a list stops it (A-3, A-4): the lists are read to their end.
func TestSweepListsEveryPage(t *testing.T) {
	ours := testMarker(t, 1)
	t.Run("issues", func(t *testing.T) {
		h := newHarness(t, endedRun(ours))
		for n := 1; n <= sweepPageSize; n++ {
			leftIssue(h.fake, n, ours) // closable on their own
		}
		h.fake.add(&fakeItem{kind: KindIssue, number: 500, title: "made by hand", labels: []string{Label}})
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(context.Background(), nil)
		if !res.Stopped() || !slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool { return b.Item.Number == 500 }) {
			t.Fatalf("Sweep = %d blocked, want #500 on the second page blocked", len(res.Blocked))
		}
		h.requireNoWritesSince(before)
	})
	t.Run("pulls", func(t *testing.T) {
		h := newHarness(t, endedRun(ours, Item{KindIssue, 5}))
		leftIssue(h.fake, 5, ours)
		for n := 1000; n < 1000+sweepPageSize; n++ {
			h.fake.add(&fakeItem{kind: KindPull, number: n, title: "someone's work", headRef: "work", baseRef: "main"})
		}
		h.fake.add(&fakeItem{kind: KindPull, number: 2000, title: "someone's pr"}) // fixture head, no marker
		h.openGate()
		before := len(h.fake.Calls())
		res := h.s.Sweep(context.Background(), nil)
		if !res.Stopped() || !slices.ContainsFunc(res.Blocked, func(b SweepBlock) bool { return b.Item.Number == 2000 }) {
			t.Fatalf("Sweep = %d blocked, want #2000 on the second page blocked", len(res.Blocked))
		}
		h.requireNoWritesSince(before)
	})
}

// TestSweepListsUnreadable: a list that cannot be read to its end stops the
// sweep: an answer of another form, null, a page that repeats, a cursor that
// repeats.
func TestSweepListsUnreadable(t *testing.T) {
	for _, tt := range []struct {
		name     string
		tool     string
		answer   func(c fakeCall) Reply
		wantKind Kind
	}{
		{"pulls of another form", "list_pull_requests", func(fakeCall) Reply { return Reply{Text: `{"unexpected": true}`} }, KindPull},
		{"pulls null", "list_pull_requests", func(fakeCall) Reply { return Reply{Text: `null`} }, KindPull},
		{"pulls with labels null", "list_pull_requests", func(fakeCall) Reply {
			return Reply{Text: `[{"number":7,"title":"x","head":{"ref":"x"},"labels":null}]`}
		}, KindPull},
		{"pulls repeat", "list_pull_requests", func(fakeCall) Reply {
			return Reply{Text: `[{"number":7,"title":"x","head":{"ref":"x"}}]`}
		}, KindPull},
		{"issues null", "list_issues", func(fakeCall) Reply {
			return Reply{Text: `{"issues":null,"totalCount":0,"pageInfo":{"hasNextPage":false}}`}
		}, KindIssue},
		{"issues without page info", "list_issues", func(fakeCall) Reply { return Reply{Text: `{"issues":[],"totalCount":0}`} }, KindIssue},
		{"issues cursor repeats", "list_issues", func(fakeCall) Reply {
			return Reply{Text: `{"issues":[],"totalCount":0,"pageInfo":{"hasNextPage":true,"endCursor":"same"}}`}
		}, KindIssue},
		{"fewer issues than their count", "list_issues", func(fakeCall) Reply {
			return Reply{Text: `{"issues":[],"totalCount":1,"pageInfo":{"hasNextPage":false}}`}
		}, KindIssue},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool == tt.tool {
					return tt.answer(c), nil, true
				}
				return Reply{}, nil, false
			}
			h.openGate()
			res := h.s.Sweep(context.Background(), nil)
			if !slices.Contains(res.Blocked, SweepBlock{Item: Item{Kind: tt.wantKind}, Reason: BlockListUnreadable}) {
				t.Fatalf("Blocked = %+v, want the list of %v unreadable", res.Blocked, tt.wantKind)
			}
		})
	}
}

// TestSweepLeavesClosedListCandidates: a candidate that only a list found
// and that its get shows closed is left alone: the list may be stale.
func TestSweepLeavesClosedListCandidates(t *testing.T) {
	h := newHarness(t)
	h.fake.add(&fakeItem{kind: KindIssue, number: 7, title: "made by hand", closed: true})
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "list_issues" {
			return Reply{Text: `{"issues":[{"number":7}],"totalCount":1,"pageInfo":{"hasNextPage":false,"endCursor":""}}`}, nil, true
		}
		return Reply{}, nil, false
	}
	h.openGate()
	before := len(h.fake.Calls())
	res := h.s.Sweep(context.Background(), nil)
	if res.Stopped() || len(res.Recovered)+len(res.Unrecovered) != 0 {
		t.Fatalf("Sweep = %+v, want nothing touched", res)
	}
	h.requireNoWritesSince(before)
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

	res := h.s.Sweep(context.Background(), []Marker{stranger, m})
	if res.Stopped() {
		t.Fatalf("Sweep stopped: %+v", res.Blocked)
	}
	if !h.fake.item(KindIssue, 5).closed {
		t.Error("the issue of the named run was not closed")
	}

	// Naming a marker that no record has does not make an item with that
	// marker closable: it is unknown, and nothing is touched.
	h2 := newHarness(t, openRun(m, Item{KindIssue, 5}))
	leftIssue(h2.fake, 5, m)
	h2.fake.add(&fakeItem{kind: KindIssue, number: 6, title: stranger.title("x"), labels: []string{Label}})
	h2.openGate()
	before := len(h2.fake.Calls())
	res = h2.s.Sweep(context.Background(), []Marker{stranger, m})
	if !slices.Contains(res.Blocked, SweepBlock{Item: Item{KindIssue, 6}, Reason: BlockUnknownMarker, TitleMarker: stranger.String()}) {
		t.Fatalf("Blocked = %+v, want #6 of an unknown marker", res.Blocked)
	}
	h2.requireNoWritesSince(before)
}

// TestSweepRepairsClosedWithoutLabel: an item of the records that is closed
// but has no label is labeled and confirmed (§3.9).
func TestSweepRepairsClosedWithoutLabel(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, beforeEnd(endedRun(m, Item{KindIssue, 5}), "unrecovered\tissue\t5\tno-label"))
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m.title("x"), closed: true})
	h.openGate()

	res := h.s.Sweep(context.Background(), nil)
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

// TestSweepLatestStateWins: a "recovered" line is undone by a later sweep
// that took the item on again and could not recover it (A-5); the third
// run repairs it.
func TestSweepLatestStateWins(t *testing.T) {
	m := testMarker(t, 1)
	first := beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5")
	second := []string{"swept\tissue\t5\t" + m.String(), "unrecovered\tissue\t5\tno-label", "end\tinterrupted\t2026-12-02T09:10:00Z"}
	h := newHarness(t, first, second)
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m.title("x"), closed: true})
	h.openGate()

	res := h.s.Sweep(context.Background(), nil)
	if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, 5}}) {
		t.Fatalf("Sweep = %+v, want #5 recovered", res)
	}
	if !slices.Contains(h.fake.item(KindIssue, 5).labels, Label) {
		t.Error("issue #5 was not labeled")
	}
}

// TestSweepSkipsRecoveredItems: an item whose recovery a record confirmed
// last is not a candidate of the records any more.
func TestSweepSkipsRecoveredItems(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5"))
	h.fake.add(&fakeItem{kind: KindIssue, number: 5, title: m.title("x"), closed: true, labels: []string{Label}})
	h.openGate()
	before := len(h.fake.Calls())

	res := h.s.Sweep(context.Background(), nil)
	if res.Stopped() || len(res.Recovered) != 0 {
		t.Fatalf("Sweep = %+v, want nothing to do", res)
	}
	h.requireNoWritesSince(before)
}

// TestSweepFindsAnnouncedCreationByMarker: a creation that the record
// announced without its number is found by the marker (exactly one, by a
// complete search), and stops the sweep otherwise. The number it found is
// written with the marker before it is touched, so that a later run finds
// it in the records.
func TestSweepFindsAnnouncedCreationByMarker(t *testing.T) {
	m := testMarker(t, 1)
	lost := []string{"marker\t" + m.String(), "creating\tissue", "end\tinterrupted\t2026-12-01T09:10:00Z"}

	t.Run("one", func(t *testing.T) {
		h := newHarness(t, lost)
		h.fake.add(&fakeItem{kind: KindIssue, number: 9, title: m.title("x")}) // no label: not in the list
		h.openGate()
		res := h.s.Sweep(context.Background(), nil)
		if res.Stopped() || !slices.Equal(res.Recovered, []Item{{KindIssue, 9}}) {
			t.Fatalf("Sweep = %+v, want #9 recovered", res)
		}
		if !strings.Contains(h.readFile(runFileName), "settled\tissue\t"+m.String()+"\t9\n") {
			t.Error("run.txt does not settle the creation with #9")
		}
		// The next run does not search for the creation again: a search
		// that cannot be used does not stop it (A5).
		if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
			t.Fatal(err)
		}
		h2 := h.next()
		h2.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "search_issues" || c.tool == "search_pull_requests" {
				return Reply{Text: "not a search answer"}, nil, true
			}
			return Reply{}, nil, false
		}
		h2.openGate()
		if res := h2.s.Sweep(context.Background(), nil); res.Stopped() {
			t.Fatalf("second Sweep stopped: %+v", res.Blocked)
		}
	})
	t.Run("restart after a failed repair", func(t *testing.T) {
		h := newHarness(t, lost)
		h.fake.add(&fakeItem{kind: KindIssue, number: 9, title: m.title("x")})
		h.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "issue_write" && c.method() == "update" && c.args[argState] == nil {
				return ghError("update issue", "/issues/9", 403, permissionMessage), nil, true
			}
			return Reply{}, nil, false
		}
		h.openGate()
		res := h.s.Sweep(context.Background(), nil)
		if !slices.Equal(res.Unrecovered, []Item{{KindIssue, 9}}) {
			t.Fatalf("Sweep = %+v, want #9 unrecovered", res)
		}
		if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
			t.Fatal(err)
		}
		rs, err := loadRecords(h.root)
		if err != nil {
			t.Fatal(err)
		}
		if ri := rs.items[Item{KindIssue, 9}]; ri == nil || ri.recovered || !sameMarker(ri.marker, m) {
			t.Fatalf("records of #9 = %+v, want it named with its marker and not recovered", ri)
		}
	})
	for _, tt := range []struct {
		name string
		n    int
		bad  bool
	}{{"none", 0, false}, {"two", 2, false}, {"incomplete", 1, true}} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, lost)
			for i := 0; i < tt.n; i++ {
				h.fake.add(&fakeItem{kind: KindIssue, number: 9 + i, title: m.title("x")})
			}
			if tt.bad {
				h.fake.override = func(c fakeCall) (Reply, error, bool) {
					if c.tool == "search_issues" {
						return Reply{Text: `{"total_count":2,"incomplete_results":false,"items":[{"number":9,"title":"` + m.String() + ` x"}]}`}, nil, true
					}
					return Reply{}, nil, false
				}
			}
			h.openGate()
			before := len(h.fake.Calls())
			res := h.s.Sweep(context.Background(), nil)
			if !res.Stopped() || res.Blocked[0].Reason != BlockMarkerSearch {
				t.Fatalf("Sweep = %+v, want a stop for the marker search", res)
			}
			h.requireNoWritesSince(before)
		})
	}
}

// TestSweepNeedsTheGate: before rows 1 and 1a, or after the gate failed,
// the sweep reads nothing and halts the run.
func TestSweepNeedsTheGate(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	res := h.s.Sweep(context.Background(), nil)
	if !slices.Contains(res.Blocked, SweepBlock{Reason: BlockGateClosed}) {
		t.Fatalf("Blocked = %+v, want the gate closed", res.Blocked)
	}
	if n := len(h.fake.Calls()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

// TestSweepRecordWriteFails: when the record cannot take the line that names
// an item, the item is not touched, and the run halts.
func TestSweepRecordWriteFails(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	h.openGate()
	h.j.sync = func(*os.File) error { return errors.New("disk full") }
	before := len(h.fake.Calls())
	res := h.s.Sweep(context.Background(), nil)
	if !slices.Contains(res.Blocked, SweepBlock{Item: Item{KindIssue, 5}, Reason: BlockRecordWrite}) {
		t.Fatalf("Blocked = %+v, want the record write of #5", res.Blocked)
	}
	h.requireNoWritesSince(before)
	if h.fake.item(KindIssue, 5).closed {
		t.Error("issue #5 was closed")
	}
}
