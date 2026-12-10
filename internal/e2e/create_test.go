package e2e

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestCreateNeedsSavedMarker: a creation is not sent unless the marker is
// saved and the creation announced in the record (§3.5).
func TestCreateNeedsSavedMarker(t *testing.T) {
	t.Run("no marker", func(t *testing.T) {
		h := newHarness(t)
		h.openGate()
		if _, err := h.s.CreateIssue(context.Background(), "x", "y"); !errors.Is(err, errMarkerNotSaved) {
			t.Errorf("CreateIssue = %v, want errMarkerNotSaved", err)
		}
		if n := h.fake.count("issue_write", "create"); n != 0 {
			t.Errorf("issue_write create calls = %d, want 0", n)
		}
	})
	t.Run("marker not saved", func(t *testing.T) {
		h := newHarness(t)
		h.openGate()
		h.j.sync = func(*os.File) error { return errors.New("disk full") }
		if err := h.s.SaveMarker(testMarker(t, 1)); err == nil {
			t.Fatal("SaveMarker succeeded with a failing sync")
		}
		if _, err := h.s.CreateIssue(context.Background(), "x", "y"); err == nil {
			t.Error("CreateIssue succeeded after the marker failed")
		}
		if _, err := h.s.CreatePull(context.Background(), "x", "y"); err == nil {
			t.Error("CreatePull succeeded after the marker failed")
		}
		if n := len(h.fake.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
	t.Run("announcement not saved", func(t *testing.T) {
		h := newHarness(t)
		h.openGate()
		if err := h.s.SaveMarker(testMarker(t, 1)); err != nil {
			t.Fatal(err)
		}
		h.j.sync = func(*os.File) error { return errors.New("disk full") }
		if _, err := h.s.CreateIssue(context.Background(), "x", "y"); err == nil {
			t.Error("CreateIssue succeeded although the announcement failed")
		}
		if n := len(h.fake.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
}

// TestCreateIssue: the issue carries the marker at the start of its title
// and in its body, and Label; the record has the marker before the creation
// and the number after it.
func TestCreateIssue(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	m := testMarker(t, 1)
	if err := h.s.SaveMarker(m); err != nil {
		t.Fatal(err)
	}
	v, err := h.s.CreateIssue(context.Background(), "title", "body")
	if err != nil {
		t.Fatal(err)
	}
	it := h.fake.item(KindIssue, v.Item().Number)
	if !strings.HasPrefix(it.title, m.String()+" ") || !strings.Contains(it.body, m.String()) || !slices.Contains(it.labels, Label) {
		t.Errorf("issue = %+v, want the marker in the title and the body, and the label", it)
	}
	run := h.readFile(runFileName)
	iMarker := strings.Index(run, "marker\t"+m.String()+"\n")
	iCreating := strings.Index(run, "creating\tissue\n")
	iCreated := strings.Index(run, "created\tissue\t"+itoa(v.Item().Number)+"\n")
	if iMarker < 0 || iCreating < iMarker || iCreated < iCreating {
		t.Errorf("run.txt = %q, want the marker, then the announcement, then the number", run)
	}
}

// TestCreateAnswerLost: when the answer to a creation is lost, the marker
// finds the number when it finds exactly one item; otherwise the run stops
// and the record keeps the marker and the announcement (§3.5).
func TestCreateAnswerLost(t *testing.T) {
	for _, tt := range []struct {
		name  string
		extra int // items with the same marker that the fake adds besides the created one
		ok    bool
	}{
		{"one", 0, true},
		{"two", 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.openGate()
			m := testMarker(t, 1)
			if err := h.s.SaveMarker(m); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < tt.extra; i++ {
				h.fake.add(&fakeItem{kind: KindIssue, number: 50 + i, title: m.Title("dup"), labels: []string{Label}})
			}
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool == "issue_write" && c.method() == "create" {
					h.fake.mu.Lock()
					_, _ = h.fake.answer(c) // created, but the answer is lost
					h.fake.mu.Unlock()
					return Reply{}, errors.New("broken pipe"), true
				}
				return Reply{}, nil, false
			}
			v, err := h.s.CreateIssue(context.Background(), "x", "y")
			run := h.readFile(runFileName)
			if tt.ok {
				if err != nil {
					t.Fatalf("CreateIssue = %v, want the number found by the marker", err)
				}
				if !strings.Contains(run, "created\tissue\t"+itoa(v.Item().Number)+"\n") {
					t.Errorf("run.txt = %q, want the number found by the marker", run)
				}
				return
			}
			if !errors.Is(err, errCreateLost) {
				t.Fatalf("CreateIssue = %v, want errCreateLost", err)
			}
			if !strings.Contains(run, "marker\t"+m.String()) || !strings.Contains(run, "creating\tissue") || strings.Contains(run, "created\t") {
				t.Errorf("run.txt = %q, want the marker and the announcement, and no number", run)
			}
			if !h.s.Stopped() {
				t.Error("the run did not stop")
			}
		})
	}
}

// TestCreateAnswerLostNothingFound: no item with the marker: the run stops.
func TestCreateAnswerLostNothingFound(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	if err := h.s.SaveMarker(testMarker(t, 1)); err != nil {
		t.Fatal(err)
	}
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "create_pull_request" {
			return Reply{}, errors.New("timeout"), true
		}
		return Reply{}, nil, false
	}
	if _, err := h.s.CreatePull(context.Background(), "x", "y"); !errors.Is(err, errCreateLost) {
		t.Fatalf("CreatePull = %v, want errCreateLost", err)
	}
}

// TestCreateRefused: an answer that is an error means nothing was created;
// the record says so, and the rows of the group are skipped.
func TestCreateRefused(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	if err := h.s.SaveMarker(testMarker(t, 1)); err != nil {
		t.Fatal(err)
	}
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "create" {
			return h.fake.toolError("403 Forbidden"), nil, true
		}
		return Reply{}, nil, false
	}
	if _, err := h.s.CreateIssue(context.Background(), "x", "y"); !errors.Is(err, errCreateFailed) {
		t.Fatalf("CreateIssue = %v, want errCreateFailed", err)
	}
	if !strings.Contains(h.readFile(runFileName), "notcreated\tissue\n") {
		t.Error("run.txt does not say that nothing was created")
	}
	if _, o, err := h.s.Call(context.Background(), StepIssueGetComments, &Verified{item: Item{KindIssue, 1}}, nil); o != OutcomeNotRun || !errors.Is(err, errNotReady) {
		t.Errorf("a row of the issue group = %v, %v; want not run for the dependency", o, err)
	}
}

// TestIssueWithoutLabelIsClosedAtOnce: when row 6 does not see the label,
// the issue is closed at once (row 23) and the other rows of the issue group
// are skipped.
func TestIssueWithoutLabelIsClosedAtOnce(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	if err := h.s.SaveMarker(testMarker(t, 1)); err != nil {
		t.Fatal(err)
	}
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "create" {
			c.args["labels"] = []string{}
			h.fake.mu.Lock()
			defer h.fake.mu.Unlock()
			r, err := h.fake.answer(c)
			return r, err, true
		}
		return Reply{}, nil, false
	}
	if _, err := h.s.CreateIssue(context.Background(), "x", "y"); !errors.Is(err, errLabel) {
		t.Fatalf("CreateIssue = %v, want errLabel", err)
	}
	it := h.fake.item(KindIssue, 101)
	if !it.closed || !slices.Contains(it.labels, Label) {
		t.Errorf("issue: closed=%v labels=%v, want closed and labeled", it.closed, it.labels)
	}
	for _, st := range []StepID{StepIssueGet, StepIssueAddComment, StepIssueUpdateBody} {
		if h.s.Tracker().Ready(st) {
			t.Errorf("%v %v is ready after the label failed", st.Tool(), st.Method())
		}
	}
}

// TestPullLabelFailureClosesAtOnce: when row 12 fails, the pull request is
// closed at once and the rows of the PR and review groups are skipped.
func TestPullLabelFailureClosesAtOnce(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	if err := h.s.SaveMarker(testMarker(t, 1)); err != nil {
		t.Fatal(err)
	}
	failed := false
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "update" && !failed {
			failed = true
			return h.fake.toolError("422 Unprocessable"), nil, true
		}
		return Reply{}, nil, false
	}
	if _, err := h.s.CreatePull(context.Background(), "x", "y"); !errors.Is(err, errLabel) {
		t.Fatalf("CreatePull = %v, want errLabel", err)
	}
	if n := h.fake.count("update_pull_request", ""); n != 1 {
		t.Errorf("update_pull_request calls = %d, want 1 (the close)", n)
	}
	if p := h.fake.item(KindPull, 101); !p.closed {
		t.Error("the pull request is not closed")
	}
	for _, st := range []StepID{StepPullGet, StepPullUpdateTitleBody, StepReviewCreate, StepReviewPendingCreate} {
		if h.s.Tracker().Ready(st) {
			t.Errorf("%v %v is ready after row 12 failed", st.Tool(), st.Method())
		}
	}
	if got := h.s.Unrecovered(); len(got) != 0 {
		t.Errorf("Unrecovered = %v, want none (the pull request was recovered)", got)
	}
}
