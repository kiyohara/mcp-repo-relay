package e2e

import (
	"context"
	"strings"
	"testing"
)

// createBoth saves a marker and creates an issue and a pull request.
func (h *harness) createBoth() (Verified, Verified) {
	h.t.Helper()
	if err := h.s.SaveMarker(testMarker(h.t, 1)); err != nil {
		h.t.Fatal(err)
	}
	iv, err := h.s.CreateIssue(context.Background(), "issue", "body")
	if err != nil {
		h.t.Fatal(err)
	}
	pv, err := h.s.CreatePull(context.Background(), "pr", "body")
	if err != nil {
		h.t.Fatal(err)
	}
	return iv, pv
}

// TestRecoverAll: what the run created is closed, labeled, without a pending
// review, and the run can succeed.
func TestRecoverAll(t *testing.T) {
	h := newHarness(t)
	h.openGate()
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
	if v := Judge(h.s.VerdictInput()); v != VerdictSuccess {
		t.Errorf("verdict = %v, want success", v)
	}
	run := h.readFile(runFileName)
	for _, it := range []Item{iv.Item(), pv.Item()} {
		if !strings.Contains(run, "recovered\t"+it.Kind.String()+"\t"+itoa(it.Number)+"\n") {
			t.Errorf("run.txt has no recovery of %v", it)
		}
	}
}

// TestRecoveryNeedsThreeConfirmations: the recovery is confirmed only when
// the label, the closed state and the absence of a pending review are each
// read back. When one of them is not, the item is unrecovered, run.txt says
// so, and the run does not succeed (§3.9).
func TestRecoveryNeedsThreeConfirmations(t *testing.T) {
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
					if c.tool == "issue_write" && c.method() == "update" && c.args["labels"] != nil {
						return h.fake.toolError("403 Forbidden"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailureNoLabel,
		},
		{
			name: "labels cannot be read back",
			override: func(_ *harness, _ int) func(c fakeCall) (Reply, error, bool) {
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "issue_read" && c.method() == "get_labels" {
						return Reply{Text: "not json " + dummyToken}, nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailureNoLabel,
		},
		{
			name: "close refused",
			override: func(h *harness, _ int) func(c fakeCall) (Reply, error, bool) {
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "update_pull_request" {
						return h.fake.toolError("500 Internal"), nil, true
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
						return h.fake.toolError("403 Forbidden"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailurePendingReview,
		},
		{
			name: "reviews cannot be read back",
			override: func(h *harness, _ int) func(c fakeCall) (Reply, error, bool) {
				return func(c fakeCall) (Reply, error, bool) {
					if c.tool == "pull_request_read" && c.method() == "get_reviews" {
						return h.fake.toolError("502 Bad Gateway"), nil, true
					}
					return Reply{}, nil, false
				}
			},
			failure: FailurePendingReview,
		},
		{
			name: "get shows another marker",
			override: func(h *harness, pull int) func(c fakeCall) (Reply, error, bool) {
				h.fake.item(KindPull, pull).title = testMarker(h.t, 9).Title("changed")
				return nil
			},
			failure: FailureUnverified,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.openGate()
			_, pv := h.createBoth()
			pull := pv.Item().Number
			before := len(h.fake.Calls())
			h.fake.override = tt.override(h, pull)

			f := h.s.Recover(context.Background(), pv)
			if f != tt.failure {
				t.Fatalf("Recover = %v, want %v", f, tt.failure)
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
			if v := Judge(h.s.VerdictInput()); v != VerdictUnrecovered || v.ExitCode() == 0 {
				t.Errorf("verdict = %v (exit %d), want unrecovered", v, v.ExitCode())
			}
		})
	}
}

// TestFinishRecordsNotAttempted: an item that the run never tried to
// recover is unrecovered in run.txt, and the run is not a success.
func TestFinishRecordsNotAttempted(t *testing.T) {
	h := newHarness(t)
	h.openGate()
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
		t.Errorf("run.txt = %q, want the issue as not attempted", run)
	}
	if !strings.Contains(run, "end\tinterrupted\t") {
		t.Errorf("run.txt = %q, want the end line", run)
	}
}
