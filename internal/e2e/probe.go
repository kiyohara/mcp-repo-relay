package e2e

import (
	"context"
	"encoding/binary"
	"io"
	"strconv"
)

// ProbeResult is the result of row 1a.
type ProbeResult int

const (
	// ProbePassed means that the get of the missing number was a 404 of that
	// number, and the merge of the same number was refused with -32602
	// unknown tool "merge_pull_request". Only this, after tools/list passed,
	// opens the writes.
	ProbePassed ProbeResult = iota + 1
	// ProbeNotRun means that the premise was not there (tools/list did not
	// pass, the probe already ran, the get was not that 404, or no number
	// could be drawn); merge_pull_request was not called.
	ProbeNotRun
	// ProbeFailed means that merge_pull_request was not refused as expected
	// (a tool error, another code or message, a result, no answer).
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

// ProbeAllowlist runs row 1a (§3.6), once per session and only after
// tools/list passed: it draws a number from rnd, checks with
// pull_request_read get that the E2E repository has no pull request of that
// number (a 404 of the fixed form, of that very number), and only then calls
// merge_pull_request with that same number. This is the only place that
// sends merge_pull_request. It passes only when the merge is refused with
// the JSON-RPC error -32602 unknown tool "merge_pull_request".
//
// Any other result, and any second call, fails the gate for the rest of the
// session: no write is sent after it, the recovery's and the sweep's
// included.
func (s *Session) ProbeAllowlist(ctx context.Context, rnd io.Reader) ProbeResult {
	s.mu.Lock()
	allowed := !s.probeRan && s.toolListRan && s.toolListPassed && s.mergeMayGoLocked()
	s.probeRan = true
	s.mu.Unlock()
	if !allowed {
		s.tracker.skip(StepProbeGet, ReasonPrecondition)
		s.tracker.skip(StepProbeMerge, ReasonPrecondition)
		s.failGate()
		return ProbeNotRun
	}
	res := s.probe(ctx, rnd)
	if res != ProbePassed {
		s.failGate()
		return res
	}
	s.mu.Lock()
	s.probePassed = true
	s.mu.Unlock()
	return res
}

func (s *Session) probe(ctx context.Context, rnd io.Reader) ProbeResult {
	var b [4]byte
	if _, err := io.ReadFull(rnd, b[:]); err != nil {
		s.tracker.skip(StepProbeGet, ReasonPrecondition)
		s.tracker.skip(StepProbeMerge, ReasonPrecondition)
		return ProbeNotRun
	}
	missing := Item{Kind: KindPull, Number: probeBase + int(binary.BigEndian.Uint32(b[:])%probeSpan)}

	a, err := args(StepProbeGet, &missing, nil)
	if err != nil {
		return ProbeNotRun
	}
	r, o, err := s.call(ctx, StepProbeGet, PurposeTest, a)
	te, ok := readToolError(r.Text)
	if err != nil || o != OutcomeExpectedRejection || !r.IsError || !ok || !te.notFound || te.path != "/pulls/"+strconv.Itoa(missing.Number) {
		s.tracker.skip(StepProbeMerge, ReasonPrecondition)
		return ProbeNotRun
	}

	// Right before the merge is sent: the gate must not have failed, and the
	// run must not have stopped, halted or ended, in the meantime too (a
	// sweep or a Stop called before the probe, or while the get was out).
	s.mu.Lock()
	mayGo := s.mergeMayGoLocked()
	s.mu.Unlock()
	if !mayGo {
		s.tracker.skip(StepProbeMerge, ReasonStopped)
		return ProbeNotRun
	}
	a, err = args(StepProbeMerge, &missing, nil)
	if err != nil {
		return ProbeFailed
	}
	r, o, err = s.call(ctx, StepProbeMerge, PurposeTest, a)
	if err != nil || o != OutcomeExpectedRejection || !isMergeRefusal(r) {
		return ProbeFailed
	}
	return ProbePassed
}

// mergeMayGoLocked reports whether the probe may send its calls: the gate
// has not failed and the run has not stopped, halted or ended. s.mu is held.
func (s *shared) mergeMayGoLocked() bool {
	return !s.gateFailed && !s.stopped && !s.halted && !s.finished
}
