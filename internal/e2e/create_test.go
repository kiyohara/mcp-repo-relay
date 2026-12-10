package e2e

import (
	"bytes"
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
		if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, errMarkerNotSaved) {
			t.Errorf("CreateIssue = %v, want errMarkerNotSaved", err)
		}
		if n := len(h.fake.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
	t.Run("marker not saved", func(t *testing.T) {
		h := newHarness(t)
		h.openGate()
		h.j.sync = func(*os.File) error { return errors.New("disk full") }
		if _, err := h.s.SaveMarker(bytes.NewReader([]byte{1, 2, 3, 4})); err == nil {
			t.Fatal("SaveMarker succeeded with a failing sync")
		}
		if _, err := h.s.CreateIssue(context.Background()); err == nil {
			t.Error("CreateIssue succeeded after the marker failed")
		}
		if _, err := h.s.CreatePull(context.Background()); err == nil {
			t.Error("CreatePull succeeded after the marker failed")
		}
		if n := len(h.fake.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
	t.Run("announcement not saved", func(t *testing.T) {
		h := newHarness(t)
		h.start()
		h.j.sync = func(*os.File) error { return errors.New("disk full") }
		if _, err := h.s.CreateIssue(context.Background()); err == nil {
			t.Error("CreateIssue succeeded although the announcement failed")
		}
		if n := len(h.fake.writes()); n != 0 {
			t.Errorf("writes = %d, want 0", n)
		}
	})
}

// TestCreateIssue: the issue carries the marker at the start of its title
// and in its body, and Label; the record has the marker before the creation
// and the number after it. The texts are the constants of the package.
func TestCreateIssue(t *testing.T) {
	h := newHarness(t)
	m := h.start()
	v, err := h.s.CreateIssue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	it := h.fake.item(KindIssue, v.Item().Number)
	if it.title != m.String()+" "+issueTitle || it.body != issueBody+"\n\n"+m.String() || !slices.Equal(it.labels, []string{Label}) {
		t.Errorf("issue = %q / %q / %v, want the marker, the fixed texts and the label", it.title, it.body, it.labels)
	}
	run := h.readFile(runFileName)
	iMarker := strings.Index(run, "marker\t"+m.String()+"\n")
	iCreating := strings.Index(run, "creating\tissue\n")
	iCreated := strings.Index(run, "created\tissue\t"+itoa(v.Item().Number)+"\n")
	if iMarker < 0 || iCreating < iMarker || iCreated < iCreating {
		t.Errorf("run.txt: marker at %d, announcement at %d, number at %d; want them in that order", iMarker, iCreating, iCreated)
	}
}

// createOverride makes the creation of kind k answer with reply and err;
// when create is true, the fake creates the item first.
func createOverride(h *harness, k Kind, create bool, reply Reply, err error) {
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		isCreate := (k == KindIssue && c.tool == "issue_write" && c.method() == "create") || (k == KindPull && c.tool == "create_pull_request")
		if !isCreate {
			return Reply{}, nil, false
		}
		if create {
			_, _ = h.fake.answerLocked(c)
		}
		return reply, err, true
	}
}

// TestCreateNotAnswered: every creation that is not answered with a number
// is settled by a complete search by the marker (A-6): one item gives the
// number; no item after an error answer is "not created"; anything else
// stops the run, unresolved, without a "notcreated" line.
func TestCreateNotAnswered(t *testing.T) {
	refused := ghError("create issue", "/issues", 422, "Unprocessable Entity")
	for _, tt := range []struct {
		name    string
		create  bool
		reply   Reply
		callErr error
		dups    int  // other items with the same marker
		badHits bool // the search answers an incomplete result
		want    error
		number  bool // the run takes the number of the item that the search found
		notCrt  bool // the record says that nothing was created
	}{
		{name: "lost, one hit", create: true, callErr: errors.New("broken pipe"), number: true},
		{name: "lost, two hits", create: true, callErr: errors.New("broken pipe"), dups: 1, want: errCreateUnresolved},
		{name: "lost, no hit", callErr: errors.New("timeout"), want: errCreateUnresolved},
		{name: "error, no hit", reply: refused, want: errCreateFailed, notCrt: true},
		{name: "error, but created", create: true, reply: refused, number: true},
		{name: "error, incomplete search", reply: refused, badHits: true, want: errCreateUnresolved},
		{name: "unreadable ok answer, one hit", create: true, reply: Reply{Text: `{"id":"x"}`}, number: true},
		{name: "unreadable ok answer, no hit", reply: Reply{Text: `null`}, want: errCreateUnresolved},
		{name: "rpc error, no hit", reply: Reply{RPCError: &RPCError{Code: -32603, Message: "internal"}}, want: errCreateFailed, notCrt: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			m := h.start()
			for i := 0; i < tt.dups; i++ {
				h.fake.add(&fakeItem{kind: KindIssue, number: 50 + i, title: m.title("dup"), labels: []string{Label}})
			}
			createOverride(h, KindIssue, tt.create, tt.reply, tt.callErr)
			if tt.badHits {
				prev := h.fake.override
				h.fake.override = func(c fakeCall) (Reply, error, bool) {
					if c.tool == "search_issues" {
						return Reply{Text: `{"total_count":0,"incomplete_results":true,"items":[]}`}, nil, true
					}
					return prev(c)
				}
			}
			v, err := h.s.CreateIssue(context.Background())
			if n := h.fake.count("search_issues", ""); n != 1 {
				t.Errorf("marker searches = %d, want 1", n)
			}
			run := h.readFile(runFileName)
			if tt.number {
				if err != nil {
					t.Fatalf("CreateIssue = %v, want the number that the marker found", err)
				}
				if !strings.Contains(run, "created\tissue\t"+itoa(v.Item().Number)+"\n") {
					t.Error("run.txt lacks the number that the marker found")
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("CreateIssue = %v, want %v", err, tt.want)
			}
			if got := strings.Contains(run, "notcreated\tissue\n"); got != tt.notCrt {
				t.Errorf("run.txt has notcreated = %v, want %v", got, tt.notCrt)
			}
			if strings.Contains(run, "created\tissue\t") {
				t.Error("run.txt has a number for an unresolved creation")
			}
			if !strings.Contains(run, "creating\tissue\n") {
				t.Error("run.txt lost the announcement")
			}
			if errors.Is(tt.want, errCreateUnresolved) && !h.s.Stopped() {
				t.Error("the run did not stop")
			}
		})
	}
}

// TestCreateRefusedSkipsGroup: after a creation that was not made, the rows
// of the group are not run.
func TestCreateRefusedSkipsGroup(t *testing.T) {
	h := newHarness(t)
	h.start()
	createOverride(h, KindIssue, false, ghError("create issue", "/issues", 403, permissionMessage), nil)
	if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, errCreateFailed) {
		t.Fatalf("CreateIssue = %v, want errCreateFailed", err)
	}
	if h.ready(StepIssueGetComments) {
		t.Error("a row of the issue group is ready after the creation failed")
	}
}

// TestCreateIdentityFailureStops: when the get of the new item does not
// confirm it (another repository in its URL, another marker), the run stops,
// nothing is written to it, and it stays unrecovered (A-6).
func TestCreateIdentityFailureStops(t *testing.T) {
	for _, tt := range []struct {
		name  string
		spoil func(*fakeItem)
	}{
		{"wrong url", func(it *fakeItem) { it.htmlURL = "https://github.com/someone/else/issues/" + itoa(it.number) }},
		{"marker changed", func(it *fakeItem) { it.title = "[mcp-repo-relay-e2e run 20261201T000000Z-ffffffff] x" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool == "issue_write" && c.method() == "create" {
					r, err := h.fake.answerLocked(c)
					h.fake.mu.Lock()
					tt.spoil(h.fake.items[Item{Kind: KindIssue, Number: h.fake.next}])
					h.fake.mu.Unlock()
					return r, err, true
				}
				return Reply{}, nil, false
			}
			from := len(h.fake.Calls()) + 1
			if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, errNotVerified) {
				t.Fatalf("CreateIssue = %v, want errNotVerified", err)
			}
			if !h.s.Stopped() {
				t.Error("the run did not stop")
			}
			h.s.RecoverAll(context.Background())
			h.requireNoWritesSince(from)
			if got := h.s.Unrecovered(); len(got) != 1 {
				t.Errorf("Unrecovered = %v, want the new issue", got)
			}
		})
	}
}

// TestIssueWithoutLabelIsClosedAtOnce: when row 6 does not see the label,
// the issue is recovered at once (row 23) and the other rows of the issue
// group are skipped. The error tells whether the recovery was confirmed.
func TestIssueWithoutLabelIsClosedAtOnce(t *testing.T) {
	for _, tt := range []struct {
		name     string
		failLbl  bool
		want     error
		recovers bool
	}{
		{"recovered", false, errLabelRecovered, true},
		{"not recovered", true, errLabelUnrecovered, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				switch {
				case c.tool == "issue_write" && c.method() == "create":
					c.args[argLabels] = []string{}
					r, err := h.fake.answerLocked(c)
					return r, err, true
				case tt.failLbl && c.tool == "issue_write" && c.method() == "update" && c.args[argLabels] != nil:
					return ghError("update issue", "/issues/101", 403, permissionMessage), nil, true
				}
				return Reply{}, nil, false
			}
			if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, tt.want) {
				t.Fatalf("CreateIssue = %v, want %v", err, tt.want)
			}
			it := h.fake.item(KindIssue, 101)
			if !it.closed {
				t.Error("the issue is not closed")
			}
			if got := len(h.s.Unrecovered()) == 0; got != tt.recovers {
				t.Errorf("recovered = %v, want %v", got, tt.recovers)
			}
			for _, st := range []StepID{StepIssueGet, StepIssueAddComment, StepIssueUpdateBody} {
				if h.ready(st) {
					t.Errorf("%v %v is ready after the label failed", st.Tool(), st.Method())
				}
			}
		})
	}
}

// TestPullLabelFailureClosesAtOnce: when row 12 fails, the pull request is
// closed at once and the rows of the PR and review groups are skipped.
func TestPullLabelFailureClosesAtOnce(t *testing.T) {
	h := newHarness(t)
	h.start()
	failed := false
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "issue_write" && c.method() == "update" && !failed {
			failed = true
			return ghError("update issue", "/issues/101", 422, "Unprocessable Entity"), nil, true
		}
		return Reply{}, nil, false
	}
	v, err := h.s.CreatePull(context.Background())
	if !errors.Is(err, errLabelRecovered) || v != nil {
		t.Fatalf("CreatePull = %v, %v; want nil, errLabelRecovered", v, err)
	}
	if n := h.fake.count("update_pull_request", ""); n != 1 {
		t.Errorf("update_pull_request calls = %d, want 1 (the close)", n)
	}
	if p := h.fake.item(KindPull, 101); !p.closed {
		t.Error("the pull request is not closed")
	}
	for _, st := range []StepID{StepPullGet, StepPullUpdateTitleBody, StepReviewCreate, StepReviewPendingCreate} {
		if h.ready(st) {
			t.Errorf("%v %v is ready after row 12 failed", st.Tool(), st.Method())
		}
	}
	if got := h.s.Unrecovered(); len(got) != 0 {
		t.Errorf("Unrecovered = %v, want none (the pull request was recovered)", got)
	}
}

// TestCreateOnce: a run creates one item of each kind. A second creation is
// not sent, whether the first one went through, was refused, or was
// recovered; its marker search would find the first item (A-6).
func TestCreateOnce(t *testing.T) {
	for _, tt := range []struct {
		name  string
		first func(h *harness)
	}{
		{"after a creation", func(h *harness) {
			if _, err := h.s.CreateIssue(context.Background()); err != nil {
				h.t.Fatal(err)
			}
		}},
		{"after a recovered creation", func(h *harness) {
			v, err := h.s.CreateIssue(context.Background())
			if err != nil {
				h.t.Fatal(err)
			}
			if _, err := h.s.Recover(context.Background(), v); err != nil {
				h.t.Fatal(err)
			}
		}},
		{"after a refused creation", func(h *harness) {
			createOverride(h, KindIssue, false, ghError("create issue", "/issues", 422, "Unprocessable Entity"), nil)
			if _, err := h.s.CreateIssue(context.Background()); !errors.Is(err, errCreateFailed) {
				h.t.Fatalf("CreateIssue = %v, want errCreateFailed", err)
			}
			h.fake.override = nil
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.start()
			tt.first(h)
			before := len(h.fake.Calls())
			runBefore := h.readFile(runFileName)
			rowsBefore := h.s.Rows()
			v, err := h.s.CreateIssue(context.Background())
			if !errors.Is(err, errCreatedTwice) || v != nil {
				t.Fatalf("second CreateIssue = %v, %v; want nil, errCreatedTwice", v, err)
			}
			if n := len(h.fake.Calls()) - before; n != 0 {
				t.Errorf("calls of the second creation = %d, want 0", n)
			}
			if run := h.readFile(runFileName); run != runBefore {
				t.Error("the second creation changed run.txt")
			}
			if rows := h.s.Rows(); !slices.Equal(rows, rowsBefore) {
				t.Errorf("the second creation changed the rows: %d, were %d", len(rows), len(rowsBefore))
			}
			if _, err := h.s.CreatePull(context.Background()); err != nil {
				t.Errorf("CreatePull after an issue = %v, want a pull request", err)
			}
		})
	}
}

// TestCreatePull: head and base are the constants; the title has the marker.
func TestCreatePull(t *testing.T) {
	h := newHarness(t)
	m := h.start()
	v, err := h.s.CreatePull(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := h.fake.item(KindPull, v.Item().Number)
	if p.title != m.title(pullTitle) || p.headRef != HeadBranch || p.baseRef != BaseBranch || !slices.Contains(p.labels, Label) {
		t.Errorf("pull request = %q %s->%s %v, want the marker, the fixed branches and the label", p.title, p.headRef, p.baseRef, p.labels)
	}
}
