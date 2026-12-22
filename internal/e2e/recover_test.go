package e2e

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// createBoth passes the gate, saves a marker and creates an issue and a pull
// request.
func (h *harness) createBoth() (*Verified, *Verified) {
	h.t.Helper()
	h.start()
	iv, err := h.s.CreateIssue(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	pv, err := h.s.CreatePull(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return iv, pv
}

// TestRecoverAll: what the run created is closed, labeled, without a pending
// review, and the run can succeed.
func TestRecoverAll(t *testing.T) {
	h := newHarness(t)
	iv, pv := h.createBoth()
	h.fake.item(KindPull, pv.Item().Number).pending = 2

	if left := h.s.RecoverAll(context.Background()); len(left) != 0 {
		t.Fatalf("RecoverAll left %v", left)
	}
	for _, it := range []*fakeItem{h.fake.item(KindIssue, iv.Item().Number), h.fake.item(KindPull, pv.Item().Number)} {
		if !it.closed || it.pending != 0 {
			t.Errorf("%v #%d: closed=%v pending=%d", it.kind, it.number, it.closed, it.pending)
		}
	}
	if v := judge(h.s.verdictInput()); v != VerdictSuccess {
		t.Errorf("verdict = %v, want success", v)
	}
	run := h.readFile(runFileName)
	for _, it := range []Item{iv.Item(), pv.Item()} {
		if !strings.Contains(run, "recovered\t"+it.Kind.String()+"\t"+itoa(it.Number)+"\n") {
			t.Errorf("run.txt has no recovery of %v", it)
		}
	}
	// A recovered item is not held any more: every entry refuses it.
	before := len(h.fake.Calls())
	if _, err := h.s.CommentIssue(context.Background(), iv); !errors.Is(err, errNotVerified) {
		t.Errorf("CommentIssue on a recovered issue = %v, want errNotVerified", err)
	}
	if _, err := h.s.Recover(context.Background(), pv); !errors.Is(err, errNotVerified) {
		t.Errorf("Recover on a recovered pull request = %v, want errNotVerified", err)
	}
	if n := len(h.fake.Calls()) - before; n != 0 {
		t.Errorf("calls after the refusals = %d, want 0", n)
	}
}

// TestRecoveryNeedsThreeConfirmations: the recovery is confirmed only when
// the label, the closed state and the absence of a pending review (to the
// last page) are each read back. When one of them is not, the item is
// unrecovered, run.txt says so, and the run does not succeed (§3.9).
func TestRecoveryNeedsThreeConfirmations(t *testing.T) {
	// reviews answers text on the first page of the reviews and an empty
	// list after it, so that the list ends: what fails is the page itself,
	// not a list that never ends.
	reviews := func(text string) func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
		return func(_ *harness, _ int) func(c fakeCall) (Reply, error, bool) {
			return func(c fakeCall) (Reply, error, bool) {
				if c.tool == "pull_request_read" && c.method() == "get_reviews" {
					if number(c.args, argPage) > 1 {
						return Reply{Text: `[]`}, nil, true
					}
					return Reply{Text: text}, nil, true
				}
				return Reply{}, nil, false
			}
		}
	}
	// pullLabels changes the answer of the get of the pull request from the
	// from-th one of the recovery on: change returns the new JSON value.
	pullLabels := func(from int, change func(m map[string]any) any) func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
		return func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
			gets := 0
			return func(c fakeCall) (Reply, error, bool) {
				if c.tool == "pull_request_read" && c.method() == "get" {
					if gets++; gets >= from {
						return h.fake.ok(change(h.fake.itemJSON(h.fake.item(KindPull, pull)))), nil, true
					}
				}
				return Reply{}, nil, false
			}
		}
	}
	tests := []struct {
		name     string
		override func(h *harness, pull int) func(c fakeCall) (Reply, error, bool)
		failure  RecoveryFailure
	}{
		{
			// The close goes through, but the label cannot be put back.
			name: "label cannot be put back",
			override: func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				h.fake.item(KindPull, pull).labels = nil
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "issue_write" && c.method() == "update" && c.args[argLabels] != nil {
						return ghError("update issue", "/issues/"+itoa(pull), 403, permissionMessage), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailureNoLabel,
		},
		{
			// The labels of a pull request are read with its get: a get that
			// shows no labels is no label, and one that does not show the
			// pull request is not a statement about its labels.
			name:     "no labels read back",
			override: pullLabels(3, func(m map[string]any) any { delete(m, "labels"); return m }),
			failure:  FailureNoLabel,
		},
		{
			// The tool error says nothing about the pull request: the label is
			// not known, and the rest of the recovery was done.
			name: "labels cannot be read back",
			override: func(_ *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				gets := 0
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "pull_request_read" && c.method() == "get" {
						if gets++; gets >= 3 {
							return ghError("get pull request", "/pulls/"+itoa(pull), 502, "Bad Gateway"), nil, true
						}
					}
					return Reply{}, nil, false
				}
			},
			failure: FailureNoLabel,
		},
		{
			name: "close refused",
			override: func(_ *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "update_pull_request" {
						return ghError("update pull request", "/pulls/"+itoa(pull), 500, "Internal Server Error"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailureNotClosed,
		},
		{
			name: "pending review left",
			override: func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				h.fake.item(KindPull, pull).pending = 1
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "pull_request_review_write" && c.method() == "delete_pending" {
						return ghError("delete review", "/pulls/"+itoa(pull)+"/reviews", 403, permissionMessage), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailurePendingReview,
		},
		{
			name: "pending review on a later page",
			override: func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				p := h.fake.item(KindPull, pull)
				for i := 0; i < reviewPageSize; i++ {
					p.reviews = append(p.reviews, "COMMENTED")
				}
				p.pending = 1
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "pull_request_review_write" && c.method() == "delete_pending" {
						return ghError("delete review", "/pulls/"+itoa(pull)+"/reviews", 422, "Unprocessable Entity"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailurePendingReview,
		},
		{
			name: "reviews cannot be read back",
			override: func(_ *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "pull_request_read" && c.method() == "get_reviews" {
						return ghError("list reviews", "/pulls/"+itoa(pull)+"/reviews", 502, "Bad Gateway"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailurePendingReview,
		},
		{
			// The last get (the fourth: the check, the labels, the labels
			// again, the state) has no labels, while the one before it had
			// Label: the two reads disagree (C-4).
			name:     "the last get has no labels",
			override: pullLabels(4, func(m map[string]any) any { delete(m, "labels"); return m }),
			failure:  FailureNoLabel,
		},
		{name: "reviews null", override: reviews(`null`), failure: FailurePendingReview},
		{name: "review of an empty state", override: reviews(`[{"state":""}]`), failure: FailurePendingReview},
		{name: "review of an unknown state", override: reviews(`[{"state":"DRAFT"}]`), failure: FailurePendingReview},
		{name: "review without a state", override: reviews(`[{"id":1}]`), failure: FailurePendingReview},
		{
			name: "get shows another marker",
			override: func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				h.fake.item(KindPull, pull).title = testMarker(h.t, 9).title("changed")
				return nil
			},
			failure: FailureUnverified,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			_, pv := h.createBoth()
			pull := pv.Item().Number
			before := len(h.fake.Calls())
			h.fake.override = tt.override(h, pull)

			f, err := h.s.Recover(context.Background(), pv)
			if err != nil || f != tt.failure {
				t.Fatalf("Recover = %v, %v; want %v", f, err, tt.failure)
			}
			if tt.failure == FailureUnverified {
				h.requireNoWritesSince(before)
			}
			got := h.s.Unrecovered()
			if len(got) != 2 || got[1] != pv.Item() {
				t.Errorf("Unrecovered = %v, want the issue (not recovered yet) and %v", got, pv.Item())
			}
			if !strings.Contains(h.readFile(runFileName), "unrecovered\tpr\t"+itoa(pull)+"\t"+tt.failure.String()+"\n") {
				t.Error("run.txt does not record the unrecovered pull request")
			}
			h.s.RecoverAll(context.Background())
			if v := judge(h.s.verdictInput()); v != VerdictUnrecovered || v.ExitCode() == 0 {
				t.Errorf("verdict = %v (exit %d), want unrecovered", v, v.ExitCode())
			}
		})
	}
}

// TestIssueLabelsReadBack: the labels of an issue are read with get_labels,
// and an answer that is not the form of v2.3.0 (an object with the list)
// confirms nothing. A pull request is never asked about there: the server
// finds no issue of its number.
func TestIssueLabelsReadBack(t *testing.T) {
	for _, tt := range []struct {
		answer string
		want   RecoveryFailure
	}{
		{`{"labels":[{"id":"L1","name":"e2e","color":"ededed","description":""}],"totalCount":1}`, FailureNone},
		{`{"labels":[],"totalCount":0}`, FailureNoLabel},
		{`[{"name":"e2e"}]`, FailureNoLabel},
		{`{"labels":["e2e"],"totalCount":1}`, FailureNoLabel},
		{`{"labels":null,"totalCount":0}`, FailureNoLabel},
		{`{"labels":[{"name":"e2e"}],"totalCount":2}`, FailureNoLabel},
		{`{"labels":[{"name":"e2e"}]}`, FailureNoLabel},
		{`null`, FailureNoLabel},
		{"not json " + dummyToken, FailureNoLabel},
	} {
		h := newHarness(t)
		iv, pv := h.createBoth()
		h.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "issue_read" && c.method() == "get_labels" {
				if number(c.args, issueNumberArg) == pv.Item().Number {
					t.Error("get_labels called on a pull request")
				}
				return text(tt.answer), nil, true
			}
			return Reply{}, nil, false
		}
		if f, err := h.s.Recover(context.Background(), iv); err != nil || f != tt.want {
			t.Errorf("Recover with labels %q = %v, %v; want %v", tt.answer, f, err, tt.want)
		}
		if f, err := h.s.Recover(context.Background(), pv); err != nil || f != FailureNone {
			t.Errorf("Recover of the pull request = %v, %v; want confirmed", f, err)
		}
	}
}

// TestPullLabelGetIdentity: the get that reads the labels of a pull request
// must show the same pull request again. When it does not (another marker,
// another repository, an answer that cannot be read), nothing more is written
// and the recovery is unverified; when there is no answer to it, or a tool
// error, the labels are only not known, and the close goes on.
func TestPullLabelGetIdentity(t *testing.T) {
	other := testMarker(t, 9)
	for _, tt := range []struct {
		name   string
		get    int // the get of the recovery that is changed
		change func(m map[string]any) any
		reply  *Reply // instead of change
		err    error  // instead of change
		want   RecoveryFailure
		closed bool
	}{
		{name: "another marker", get: 2, change: func(m map[string]any) any { m["title"] = other.title("x"); return m }, want: FailureUnverified},
		{name: "another repository", get: 2, change: func(m map[string]any) any {
			m["html_url"] = "https://github.com/someone/elsewhere/pull/102"
			return m
		}, want: FailureUnverified},
		{name: "a head in a fork", get: 2, change: func(m map[string]any) any {
			m["head"] = map[string]any{"ref": HeadBranch, "repo": map[string]any{"full_name": "someone/elsewhere"}}
			return m
		}, want: FailureUnverified},
		{name: "unreadable", get: 2, change: func(map[string]any) any { return "not an object " + dummyToken }, want: FailureUnverified},
		{name: "another marker after the writes", get: 3, change: func(m map[string]any) any { m["title"] = other.title("x"); return m }, want: FailureUnverified, closed: true},
		{name: "a tool error", get: 2, reply: &Reply{HasResult: true, IsError: true, Text: "failed"}, want: FailureNone, closed: true},
		{name: "no answer", get: 2, err: errors.New("timeout"), want: FailureNone, closed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			_, pv := h.createBoth()
			pull := pv.Item().Number
			before, gets := len(h.fake.Calls()), 0
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool != "pull_request_read" || c.method() != "get" {
					return Reply{}, nil, false
				}
				if gets++; gets != tt.get {
					return Reply{}, nil, false
				}
				switch {
				case tt.err != nil:
					return Reply{}, tt.err, true
				case tt.reply != nil:
					return *tt.reply, nil, true
				}
				return h.fake.ok(tt.change(h.fake.itemJSON(h.fake.item(KindPull, pull)))), nil, true
			}
			if f, err := h.s.Recover(context.Background(), pv); err != nil || f != tt.want {
				t.Fatalf("Recover = %v, %v; want %v", f, err, tt.want)
			}
			if got := h.fake.item(KindPull, pull).closed; got != tt.closed {
				t.Errorf("closed = %v, want %v", got, tt.closed)
			}
			if !tt.closed {
				h.requireNoWritesSince(before)
			}
		})
	}
}

// TestNullReviewsDeletePending: reviews that cannot be read (null) are not
// "no pending review": the pending review is deleted anyway (A-4).
func TestNullReviewsDeletePending(t *testing.T) {
	h := newHarness(t)
	_, pv := h.createBoth()
	first := true
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		if c.tool == "pull_request_read" && c.method() == "get_reviews" && first {
			first = false
			return Reply{Text: "null"}, nil, true
		}
		return Reply{}, nil, false
	}
	h.fake.item(KindPull, pv.Item().Number).pending = 1
	if f, err := h.s.Recover(context.Background(), pv); err != nil || f != FailureNone {
		t.Fatalf("Recover = %v, %v; want confirmed", f, err)
	}
	if n := h.fake.count("pull_request_review_write", "delete_pending"); n != 1 {
		t.Errorf("delete_pending calls = %d, want 1", n)
	}
}

// TestFinishRecordsNotAttempted: an item that the run never tried to
// recover is unrecovered in run.txt, and the run is not a success.
func TestFinishRecordsNotAttempted(t *testing.T) {
	h := newHarness(t)
	iv, _ := h.createBoth()
	v, err := h.s.Finish(Versions{}, Counts{}, CleanupNotConfirmed, EndInterrupted)
	if err != nil {
		t.Fatal(err)
	}
	if v != VerdictUnrecovered {
		t.Errorf("verdict = %v, want unrecovered", v)
	}
	run := h.readFile(runFileName)
	if !strings.Contains(run, "unrecovered\tissue\t"+itoa(iv.Item().Number)+"\tnot-attempted\n") {
		t.Error("run.txt lacks the issue as not attempted")
	}
	if !strings.HasSuffix(run, "\n") || !strings.HasPrefix(run[strings.LastIndex(strings.TrimSuffix(run, "\n"), "\n")+1:], "end\tinterrupted\t") {
		t.Error("run.txt does not end with the end line")
	}
}
