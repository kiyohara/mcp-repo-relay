package e2e

import (
	"context"
	"encoding/binary"
	"io"
)

// ProbeResult is the result of row 1a.
type ProbeResult int

const (
	// ProbePassed means that the get of the missing number was a 404, and
	// the merge was refused with -32602 "unknown tool". Only this opens the
	// writes.
	ProbePassed ProbeResult = iota + 1
	// ProbeNotRun means that the premise was not there (the get was not a
	// 404, or no number could be drawn); merge_pull_request was not called.
	ProbeNotRun
	// ProbeFailed means that merge_pull_request was not refused as expected
	// (a tool error, another code, a result, no answer).
	ProbeFailed
)

// String returns the fixed word of the result.
func (p ProbeResult) String() string {
	switch p {
	case ProbePassed:
		return "passed"
	case ProbeNotRun:
		return "not-run"
	case ProbeFailed:
		return "failed"
	}
	return "unknown"
}

// probeBase and probeSpan give the range of the numbers that the probe
// draws: 900000 to 999999, a pull request that the E2E repository does not
// have (§3.6). The get checks it before the merge is called.
const (
	probeBase = 900000
	probeSpan = 100000
)

// ProbeAllowlist runs row 1a (§3.6): it draws a number from rnd, checks with
// pull_request_read get that the E2E repository has no pull request of that
// number (a 404), and only then calls merge_pull_request with it. It passes
// only when the merge is refused with the JSON-RPC error -32602 "unknown
// tool". Any other result stops the run: the writes stay closed, so nothing
// after it writes (the sweep's closes included).
func (s *Session) ProbeAllowlist(ctx context.Context, rnd io.Reader) ProbeResult {
	res := s.probe(ctx, rnd)
	s.mu.Lock()
	s.probePassed = res == ProbePassed
	s.mu.Unlock()
	if res != ProbePassed {
		s.Stop()
	}
	return res
}

func (s *Session) probe(ctx context.Context, rnd io.Reader) ProbeResult {
	var b [4]byte
	if _, err := io.ReadFull(rnd, b[:]); err != nil {
		s.tracker.Skip(StepProbeGet, ReasonPrecondition)
		s.tracker.Skip(StepProbeMerge, ReasonPrecondition)
		return ProbeNotRun
	}
	number := probeBase + int(binary.BigEndian.Uint32(b[:])%probeSpan)
	extra := map[string]any{pullNumberArg: number}

	a, err := args(StepProbeGet, nil, extra)
	if err != nil {
		return ProbeNotRun
	}
	r, o, err := s.call(ctx, StepProbeGet, PurposeTest, a)
	if err != nil || o != OutcomeExpectedRejection || !r.IsError || extractStatus(r.Text) != 404 {
		s.tracker.Skip(StepProbeMerge, ReasonPrecondition)
		return ProbeNotRun
	}

	a, err = args(StepProbeMerge, nil, extra)
	if err != nil {
		return ProbeFailed
	}
	r, o, err = s.call(ctx, StepProbeMerge, PurposeTest, a)
	if err != nil || o != OutcomeExpectedRejection || r.RPCError == nil || !isUnknownToolError(r.RPCError) {
		return ProbeFailed
	}
	return ProbePassed
}
