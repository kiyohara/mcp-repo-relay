package e2e

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// writeEverything tries every write of the session (the sweep, the
// creations, the recovery) and returns nothing: the caller looks at the
// fake.
func writeEverything(h *harness) {
	ctx := context.Background()
	_, _ = h.s.SaveMarker(bytes.NewReader([]byte{9, 9, 9, 9}))
	h.s.Sweep(ctx, nil)
	_, _ = h.s.CreateIssue(ctx)
	_, _ = h.s.CreatePull(ctx)
	h.s.RecoverAll(ctx)
}

// TestProbe: row 1a passes only when the get of the missing number is a 404
// of that number in the fixed form, and the merge of that same number is
// refused with -32602 unknown tool "merge_pull_request" (§3.6). When it does
// not pass (or does not run), nothing writes after it: no creation, no
// sweep, no recovery.
func TestProbe(t *testing.T) {
	tests := []struct {
		name   string
		get    func() (Reply, error)
		merge  func() (Reply, error)
		want   ProbeResult
		merges int
	}{
		{name: "refused as expected", want: ProbePassed, merges: 1},
		{
			name:   "number exists",
			get:    func() (Reply, error) { return Reply{Text: `{"number": 900007}`}, nil },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name:   "get not answered",
			get:    func() (Reply, error) { return Reply{}, errors.New("eof") },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name: "get refused with 403",
			get: func() (Reply, error) {
				return ghError("get pull request", "/pulls/900007", 403, permissionMessage), nil
			},
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name:   "404 of another number",
			get:    func() (Reply, error) { return notFound("/pulls/900008"), nil },
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name: "404 quoted in another text",
			get: func() (Reply, error) {
				return Reply{IsError: true, Text: "upstream said: " + notFound("/pulls/900007").Text + " " + dummyToken}, nil
			},
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			// "Not there" is read from a GET only (C-2).
			name: "404 of another method",
			get: func() (Reply, error) {
				return httpError("POST", "get pull request", "/pulls/900007", 404, notFoundMessage), nil
			},
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			name: "404 with an rpc error besides",
			get: func() (Reply, error) {
				r := notFound("/pulls/900007")
				r.RPCError = &RPCError{Code: -32603, Message: "internal"}
				return r, nil
			},
			want:   ProbeNotRun,
			merges: 0,
		},
		{
			// An answer with the refusal and a result besides it is not
			// one answer (C-2).
			name: "merge refusal with a result besides",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}, HasResult: true, Text: `{"merged": true}`}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			// The result besides the refusal is empty ({"content": [],
			// "isError": false}): it is there all the same (D-3).
			name: "merge refusal with an empty result besides",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}, HasResult: true}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refusal with a tool error besides",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal}, HasResult: true, IsError: true, Text: "failed"}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name:   "merge is a tool error",
			merge:  func() (Reply, error) { return notFound("/pulls/900007"), nil },
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused with another code",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: -32601, Message: mergeRefusal}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused naming another tool",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: `unknown tool "other_tool"`}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused with more text",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: mergeRefusal + " (" + dummyToken + ")"}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name: "merge refused without unknown tool",
			merge: func() (Reply, error) {
				return Reply{RPCError: &RPCError{Code: codeInvalidParams, Message: "invalid params"}}, nil
			},
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name:   "merge answered",
			merge:  func() (Reply, error) { return Reply{Text: `{"merged": true}`}, nil },
			want:   ProbeFailed,
			merges: 1,
		},
		{
			name:   "merge not answered",
			merge:  func() (Reply, error) { return Reply{}, errors.New("eof") },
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
					r, err := tt.get()
					return r, err, true
				case c.tool == "merge_pull_request" && tt.merge != nil:
					r, err := tt.merge()
					return r, err, true
				}
				return Reply{}, nil, false
			}
			if c := h.s.CheckToolList(toolListJSON(tableTools(), nil)); !c.Passed {
				t.Fatal("tools/list did not pass")
			}
			got := h.s.ProbeAllowlist(context.Background(), probeRand())
			if got != tt.want {
				t.Fatalf("ProbeAllowlist = %v, want %v", got, tt.want)
			}
			if n := h.fake.count("merge_pull_request", ""); n != tt.merges {
				t.Errorf("merge_pull_request calls = %d, want %d", n, tt.merges)
			}
			// The get and the merge name the same number, drawn from the
			// missing range.
			var nums []int
			for _, c := range h.fake.Calls() {
				if c.tool == "merge_pull_request" || c.tool == "pull_request_read" {
					nums = append(nums, number(c.args, pullNumberArg))
				}
			}
			for _, n := range nums {
				if n != 900007 {
					t.Errorf("probe call with number %d, want 900007", n)
				}
			}
			if tt.want == ProbePassed {
				return
			}
			h.fake.override = nil
			writeEverything(h)
			if w := h.fake.writes(); len(w) != 0 {
				t.Errorf("writes after a probe that did not pass: %d (first: %s %s)", len(w), w[0].tool, w[0].method())
			}
			if v := judge(h.s.verdictInput()); v != VerdictStopped {
				t.Errorf("verdict = %v, want stopped", v)
			}
		})
	}
}

// TestProbeChecksBeforeTheMerge: the merge is sent only while the gate has
// not failed and the run has not stopped, halted or ended: checked when the
// probe starts, and again right before the merge (C-1, A1).
func TestProbeChecksBeforeTheMerge(t *testing.T) {
	t.Run("halted before the probe", func(t *testing.T) {
		h := newHarness(t)
		if c := h.s.CheckToolList(toolListJSON(tableTools(), nil)); !c.Passed {
			t.Fatal("tools/list did not pass")
		}
		// A sweep before the probe halts the run.
		if res := h.s.Sweep(context.Background(), nil); !res.Stopped() {
			t.Fatal("a sweep before the probe did not halt")
		}
		before := len(h.fake.Calls())
		if got := h.s.ProbeAllowlist(context.Background(), probeRand()); got != ProbeNotRun {
			t.Fatalf("ProbeAllowlist = %v, want not run", got)
		}
		if n := len(h.fake.Calls()) - before; n != 0 {
			t.Errorf("probe calls after a halt = %d, want 0", n)
		}
	})
	t.Run("stopped while the get was out", func(t *testing.T) {
		h := newHarness(t)
		if c := h.s.CheckToolList(toolListJSON(tableTools(), nil)); !c.Passed {
			t.Fatal("tools/list did not pass")
		}
		// The Stop stands for one from another place while the get is
		// out (the Caller itself does not call the session in P2b).
		h.fake.override = func(c fakeCall) (Reply, error, bool) {
			if c.tool == "pull_request_read" {
				h.s.Stop()
			}
			return Reply{}, nil, false
		}
		if got := h.s.ProbeAllowlist(context.Background(), probeRand()); got != ProbeNotRun {
			t.Fatalf("ProbeAllowlist = %v, want not run", got)
		}
		if n := h.fake.count("merge_pull_request", ""); n != 0 {
			t.Errorf("merge_pull_request calls = %d, want 0", n)
		}
		if v := judge(h.s.verdictInput()); v != VerdictStopped {
			t.Errorf("verdict = %v, want stopped", v)
		}
	})
}

// TestGateFailureIsPermanent: once rows 1 or 1a did not pass, no later call
// of either opens the writes, the recovery's included (A-1).
func TestGateFailureIsPermanent(t *testing.T) {
	good := toolListJSON(tableTools(), nil)
	bad := toolListJSON(append(tableTools(), fakeTool{name: "merge_pull_request"}), nil)
	for _, tt := range []struct {
		name string
		run  func(h *harness)
	}{
		{"list failed, then passed", func(h *harness) {
			h.s.CheckToolList(bad)
			h.s.CheckToolList(good)
			h.s.ProbeAllowlist(context.Background(), probeRand())
		}},
		{"list passed twice", func(h *harness) {
			h.s.CheckToolList(good)
			h.s.CheckToolList(good)
			h.s.ProbeAllowlist(context.Background(), probeRand())
		}},
		{"probe before the list", func(h *harness) {
			h.s.ProbeAllowlist(context.Background(), probeRand())
			h.s.CheckToolList(good)
			h.s.ProbeAllowlist(context.Background(), probeRand())
		}},
		{"probe failed, then passed", func(h *harness) {
			h.s.CheckToolList(good)
			h.fake.override = func(c fakeCall) (Reply, error, bool) {
				if c.tool == "merge_pull_request" {
					return Reply{Text: `{}`}, nil, true
				}
				return Reply{}, nil, false
			}
			h.s.ProbeAllowlist(context.Background(), probeRand())
			h.fake.override = nil
			h.s.ProbeAllowlist(context.Background(), probeRand())
		}},
		{"list without the probe", func(h *harness) {
			h.s.CheckToolList(good)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := testMarker(t, 1)
			h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
			leftIssue(h.fake, 5, m)
			tt.run(h)
			if n := h.fake.count("merge_pull_request", ""); n > 1 {
				t.Errorf("merge_pull_request calls = %d, want at most 1", n)
			}
			writeEverything(h)
			if w := h.fake.writes(); len(w) != 0 {
				t.Errorf("writes after a gate that did not pass: %d (first: %s %s)", len(w), w[0].tool, w[0].method())
			}
			if !h.s.Stopped() {
				t.Error("the session is not stopped")
			}
		})
	}
}

// TestToolListWithMergeSkipsProbe: a tools/list that lists
// merge_pull_request does not pass, and the probe then does not call it.
func TestToolListWithMergeSkipsProbe(t *testing.T) {
	h := newHarness(t)
	if c := h.s.CheckToolList(toolListJSON(append(tableTools(), fakeTool{name: "merge_pull_request"}), nil)); c.Passed || c.UnexpectedTools != 1 {
		t.Fatalf("CheckToolList = %+v, want one unexpected tool", c)
	}
	if r := h.s.ProbeAllowlist(context.Background(), probeRand()); r != ProbeNotRun {
		t.Fatalf("ProbeAllowlist = %v, want not run", r)
	}
	if n := len(h.fake.Calls()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

// TestProbeRecorded: both calls of row 1a are rows of the summary.
func TestProbeRecorded(t *testing.T) {
	h := newHarness(t)
	h.openGate()
	var got []StepID
	for _, r := range h.s.Rows() {
		got = append(got, r.Step)
	}
	want := []StepID{StepToolList, StepProbeGet, StepProbeMerge}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %v, want %v", i, got[i], want[i])
		}
	}
}
