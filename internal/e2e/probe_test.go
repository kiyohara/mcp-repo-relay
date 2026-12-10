package e2e

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// TestProbe: row 1a passes only when the get of the missing number is a 404
// and the merge is refused with -32602 "unknown tool" (§3.6). When it does
// not pass (or does not run), nothing writes after it: no creation, no
// sweep, no recovery.
func TestProbe(t *testing.T) {
	notFound := func(h *harness) Reply { return h.fake.toolError("404 Not Found") }
	tests := []struct {
		name   string
		get    func(h *harness) (Reply, error)
		merge  func(h *harness) (Reply, error)
		want   ProbeResult
		merges int
	}{
		{
			name:   "refused as expected",
			want:   ProbePassed,
			merges: 1,
		},
		{
			name:   "number exists",
			get:    func(_ *harness) (Reply, error) { return Reply{Text: `{"number": 900007}`}, nil },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name:   "get not answered",
			get:    func(_ *harness) (Reply, error) { return Reply{}, errors.New("eof") },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name:   "get refused with 403",
			get:    func(h *harness) (Reply, error) { return h.fake.toolError("403 Forbidden"), nil },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name:   "merge is a tool error",
			get:    func(h *harness) (Reply, error) { return notFound(h), nil },
			merge:  func(h *harness) (Reply, error) { return h.fake.toolError("404 Not Found"), nil },
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused with another code",
			merge: func(_ *harness) (Reply, error) {
				return Reply{RPCError: &RPCError{Code: -32601, Message: "unknown tool"}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused without unknown tool",
			merge: func(_ *harness) (Reply, error) {
				return Reply{RPCError: &RPCError{Code: -32602, Message: "invalid params"}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name:   "merge answered",
			merge:  func(_ *harness) (Reply, error) { return Reply{Text: `{"merged": true}`}, nil },
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name:   "merge not answered",
			merge:  func(_ *harness) (Reply, error) { return Reply{}, errors.New("eof") },
			want:   ProbeFailed,
			merges: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, endedRun(testMarker(t, 1), Item{KindIssue, 5}))
			leftIssue(h.fake, 5, testMarker(t, 1))
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				switch {
				case c.tool == "pull_request_read" && tt.get != nil:
					r, err := tt.get(h)
					return r, err, true
				case c.tool == "merge_pull_request" && tt.merge != nil:
					r, err := tt.merge(h)
					return r, err, true
				}
				return Reply{}, nil, false
			}
			if c := h.s.CheckToolList(tableTools()); !c.Passed {
				t.Fatal("tools/list did not pass")
			}
			got := h.s.ProbeAllowlist(context.Background(), bytes.NewReader([]byte{0, 0, 0, 7}))
			if got != tt.want {
				t.Fatalf("ProbeAllowlist = %v, want %v", got, tt.want)
			}
			if n := h.fake.count("merge_pull_request", ""); n != tt.merges {
				t.Errorf("merge_pull_request calls = %d, want %d", n, tt.merges)
			}
			for _, c := range h.fake.Calls() {
				if c.tool == "merge_pull_request" || c.tool == "pull_request_read" {
					if n := number(c.args, pullNumberArg); n < probeBase || n >= probeBase+probeSpan {
						t.Errorf("%s with number %d, want one of the missing range", c.tool, n)
					}
				}
			}
			if tt.want == ProbePassed {
				return
			}
			h.fake.override = nil
			ctx := context.Background()
			_ = h.s.SaveMarker(testMarker(t, 2))
			h.s.Sweep(ctx, h.records(), nil)
			_, _ = h.s.CreateIssue(ctx, "x", "y")
			_, _ = h.s.CreatePull(ctx, "x", "y")
			h.s.RecoverAll(ctx)
			if w := h.fake.writes(); len(w) != 0 {
				t.Errorf("writes after a probe that did not pass: %d (first: %s %s)", len(w), w[0].tool, w[0].method())
			}
			if v := Judge(h.s.VerdictInput()); v != VerdictStopped {
				t.Errorf("verdict = %v, want stopped", v)
			}
		})
	}
}

// TestToolListGate: a tools/list that does not pass keeps the writes closed
// even when the probe passes.
func TestToolListGate(t *testing.T) {
	h := newHarness(t)
	tools := append(tableTools(), ToolSchema{Name: "merge_pull_request"})
	if c := h.s.CheckToolList(tools); c.Passed {
		t.Fatal("tools/list with merge_pull_request passed")
	}
	if r := h.s.ProbeAllowlist(context.Background(), bytes.NewReader([]byte{0, 0, 0, 7})); r != ProbePassed {
		t.Fatalf("probe = %v", r)
	}
	_ = h.s.SaveMarker(testMarker(t, 2))
	_, _ = h.s.CreateIssue(context.Background(), "x", "y")
	if w := h.fake.writes(); len(w) != 0 {
		t.Errorf("writes = %d, want 0", len(w))
	}
}
