package e2e

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// rowsOf returns the rows of st.
func rowsOf(rows []RowResult, st StepID) []RowResult {
	var out []RowResult
	for _, r := range rows {
		if r.Step == st {
			out = append(out, r)
		}
	}
	return out
}

// TestSkipRest: the steps of the group without a row get one not-run row
// each, and are blocked; the steps that ran keep their rows only; the closes
// of rows 22 and 23 wait for RecoverAll.
func TestSkipRest(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.start()
	if o, err := h.s.ListPulls(ctx); o != OutcomeOK || err != nil {
		t.Fatalf("ListPulls = %v, %v", o, err)
	}
	if err := h.s.SkipRest(GroupRead, ReasonStopped); err != nil {
		t.Fatal(err)
	}
	rows := h.s.Rows()
	if got := rowsOf(rows, StepReadListPulls); len(got) != 1 || got[0].Outcome != OutcomeOK {
		t.Errorf("rows of list_pull_requests = %+v, want the one that ran", got)
	}
	for _, st := range []StepID{StepReadSearchIssues, StepReadSearchPulls} {
		if got := rowsOf(rows, st); len(got) != 1 || got[0].Outcome != OutcomeNotRun || got[0].Reason != ReasonStopped {
			t.Errorf("rows of %s = %+v, want one not run (stopped)", st.Tool(), got)
		}
		if h.ready(st) {
			t.Errorf("%s is still ready", st.Tool())
		}
	}
	// A second call adds nothing.
	n := len(h.s.Rows())
	if err := h.s.SkipRest(GroupRead, ReasonDependency); err != nil || len(h.s.Rows()) != n {
		t.Errorf("second SkipRest: %v, rows %d -> %d", err, n, len(h.s.Rows()))
	}

	// The close of row 23 waits for the recovery.
	if err := h.s.SkipRest(GroupIssue, ReasonNotSelected); err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(h.s.Rows(), StepIssueClose); len(got) != 0 {
		t.Errorf("rows of the close before the recovery = %+v, want none", got)
	}
	if len(rowsOf(h.s.Rows(), StepIssueCreate)) != 1 {
		t.Error("the creation of row 6 has no not-run row")
	}
	h.s.RecoverAll(ctx)
	if err := h.s.SkipRest(GroupIssue, ReasonNotSelected); err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(h.s.Rows(), StepIssueClose); len(got) != 1 || got[0].Reason != ReasonNotSelected {
		t.Errorf("rows of the close after the recovery = %+v, want one not run (not selected)", got)
	}
	if len(rowsOf(h.s.Rows(), StepIssueCreate)) != 1 {
		t.Error("the creation of row 6 got a second row")
	}
	if len(h.fake.writes()) != 0 {
		t.Error("SkipRest sent a write")
	}
}

// TestSkipRestRefuses: a reason outside the fixed set, a group that is none,
// and a call after Finish record nothing.
func TestSkipRestRefuses(t *testing.T) {
	h := newHarness(t)
	h.start()
	before := len(h.s.Rows())
	for _, tt := range []struct {
		g      Group
		reason NotRunReason
	}{
		{GroupRead, ReasonNone},
		{GroupRead, NotRunReason(99)},
		{GroupRead, NotRunReason(-1)},
		{Group(0), ReasonStopped},
		{Group(99), ReasonStopped},
	} {
		if err := h.s.SkipRest(tt.g, tt.reason); !errors.Is(err, errBadArgs) {
			t.Errorf("SkipRest(%d, %d) = %v, want errBadArgs", tt.g, tt.reason, err)
		}
	}
	if n := len(h.s.Rows()); n != before {
		t.Errorf("rows = %d, want the %d of the gate", n, before)
	}
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
		t.Fatal(err)
	}
	if err := h.s.SkipRest(GroupRead, ReasonStopped); !errors.Is(err, errFinished) {
		t.Errorf("SkipRest after Finish = %v, want errFinished", err)
	}
}

// TestRecordExtra: each check of the extra stage is written once, with fixed
// words; anything else is refused and writes nothing; the record of the run
// still reads.
func TestRecordExtra(t *testing.T) {
	h := newHarness(t)
	h.start()
	if err := h.s.RecordExtra(ExtraWaitIdle, ExtraPassed, ExtraFailure{}); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RecordExtra(ExtraKillUpstream, ExtraNotRun, ExtraFailure{}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		e Extra
		r ExtraResult
	}{
		{ExtraWaitIdle, ExtraFailed}, // recorded already
		{Extra(0), ExtraPassed},
		{Extra(4), ExtraPassed},
		{ExtraPauseForPort, ExtraResult(0)},
		{ExtraPauseForPort, ExtraResult(4)},
	} {
		var f ExtraFailure
		if tt.r == ExtraFailed {
			f = ExtraNoAnswer
		}
		if err := h.s.RecordExtra(tt.e, tt.r, f); !errors.Is(err, errBadArgs) {
			t.Errorf("RecordExtra(%d, %d) = %v, want errBadArgs", tt.e, tt.r, err)
		}
	}
	run := h.readFile(runFileName)
	if !strings.Contains(run, "\nextra\twait-idle\tpassed\n") || !strings.Contains(run, "\nextra\tkill-upstream\tnot-run\n") {
		t.Errorf("run.txt:\n%s", run)
	}
	if strings.Count(run, "\nextra\t") != 2 {
		t.Errorf("run.txt has %d extra lines, want 2:\n%s", strings.Count(run, "\nextra\t"), run)
	}
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RecordExtra(ExtraPauseForPort, ExtraPassed, ExtraFailure{}); !errors.Is(err, errFinished) {
		t.Errorf("RecordExtra after Finish = %v, want errFinished", err)
	}
	// The next run reads the record with its extra lines (the sweep reads
	// every record).
	n := h.next()
	n.start()
	if sw := n.s.Sweep(context.Background(), nil); sw.Stopped() {
		t.Errorf("the sweep of the next run stopped: %+v", sw)
	}
	if len(n.fake.writes()) != 0 {
		t.Error("a write went out")
	}
}

// TestRecordNote: each note is written once, with its fixed word; anything
// else is refused and writes nothing; the next run reads the record with its
// note lines (F-2, F-5).
func TestRecordNote(t *testing.T) {
	h := newHarness(t)
	h.start()
	for _, n := range []Note{NoteIdentityNotChecked, NotePagingNotChecked, NoteWriteMayApplyLate} {
		if err := h.s.RecordNote(n); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []Note{NoteWriteMayApplyLate, Note(0), Note(4)} {
		if err := h.s.RecordNote(n); !errors.Is(err, errBadArgs) {
			t.Errorf("RecordNote(%d) = %v, want errBadArgs", n, err)
		}
	}
	run := h.readFile(runFileName)
	for _, w := range []string{"identity-not-checked", "paging-not-checked", "write-may-apply-late"} {
		if strings.Count(run, "\nnote\t"+w+"\n") != 1 {
			t.Errorf("run.txt has not one note %s:\n%s", w, run)
		}
	}
	if strings.Count(run, "\nnote\t") != 3 {
		t.Errorf("run.txt has %d note lines, want 3", strings.Count(run, "\nnote\t"))
	}
	checkRunFields(t, run)
	if _, err := h.s.Finish(Versions{}, Counts{}, CleanupDone, EndNormal); err != nil {
		t.Fatal(err)
	}
	if err := h.s.RecordNote(NoteIdentityNotChecked); !errors.Is(err, errFinished) {
		t.Errorf("RecordNote after Finish = %v, want errFinished", err)
	}
	n := h.next()
	n.start()
	if sw := n.s.Sweep(context.Background(), nil); sw.Stopped() {
		t.Errorf("the sweep of the next run stopped: %+v", sw)
	}
	if len(n.fake.writes()) != 0 {
		t.Error("a write went out")
	}
}

// TestListPullsShape: an answer of list_pull_requests that is not a list of
// the form that the sweep reads is an unexpected failure.
func TestListPullsShape(t *testing.T) {
	for _, text := range []string{`{"pulls":[]}`, `[{"number":"x"}]`, `not json`} {
		h := newHarness(t)
		h.start()
		h.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "list_pull_requests" {
				return Reply{HasResult: true, Text: text}, nil, true
			}
			return Reply{}, nil, false
		}
		if o, err := h.s.ListPulls(context.Background()); o != OutcomeUnexpected || err != nil {
			t.Errorf("ListPulls on %q = %v, %v; want unexpected", text, o, err)
		}
	}
	h := newHarness(t)
	h.start()
	if o, err := h.s.ListPulls(context.Background()); o != OutcomeOK || err != nil {
		t.Errorf("ListPulls on the fake = %v, %v; want ok", o, err)
	}
}
