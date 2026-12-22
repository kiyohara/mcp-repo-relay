package harness

import (
	"context"
	"errors"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file holds the order and the guards of the extra stage
// (docs/design/m4-github-e2e.md §3.7), without the processes: whether it may
// run at all (ExtrasAllowed), and what keeps each of its checks from running
// after the first Ctrl-C or after a request without an answer. The file with
// the e2e tag gives the steps that read the hub, run docker or ask the user
// (ExtraHooks).

// ExtraHooks are the steps of the extra stage that the file with the e2e tag
// makes. Each writes its own details to the terminal.
type ExtraHooks struct {
	// PauseForPort shows the upstream container and waits for the user.
	PauseForPort func(context.Context) e2e.ExtraResult
	// Idle waits without a request; false when ctx ended first.
	Idle func(context.Context) bool
	// Kill chooses the upstream container and kills it: passed when it was
	// killed, not-run when nothing was killed, failed when the kill did not
	// end as it should.
	Kill func(context.Context) e2e.ExtraResult
	// HubEnded reports whether the hub before Kill has ended. It does not
	// wait.
	HubEnded func() bool
	// NewHub returns the zero value when another hub of the key than the one
	// before Kill runs, and otherwise ExtraSameHub or ExtraNotOneHub.
	NewHub func(context.Context) e2e.ExtraFailure
}

// The wait of --kill-upstream for the end of the hub (D26): hubEndTries looks,
// hubEndPause apart, some 10 s in all. With the real Docker it took far less
// than a second (S2, #33).
const (
	hubEndTries = 200
	hubEndPause = 50 * time.Millisecond
)

// pause waits for t; false when ctx ended first.
func pause(ctx context.Context, t time.Duration) bool {
	timer := time.NewTimer(t)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// ExtrasAllowed reports whether the extra stage (§3.7) may run after Run
// returned res (F-8): the gate passed, the run was not cancelled and did not
// stop, no request went without an answer, and every item is recovered. The
// extra stage breaks the hub on purpose (--kill-upstream): it runs only
// after a run that is known to have left nothing open.
func (d *Driver) ExtrasAllowed(ctx context.Context, res Result) bool {
	return res.complete && ctx.Err() == nil && !res.Interrupted &&
		res.ToolList.Passed && res.Probe == e2e.ProbePassed &&
		!d.wait.noAnswer() &&
		len(res.Unrecovered) == 0 && len(d.s.Unrecovered()) == 0 &&
		!d.s.Stopped()
}

// ExtrasNotRun records the checks of the extra stage that the flags asked
// for as not run (the stage was not reached, or ExtrasAllowed was false).
// A check that is recorded already is left as it is.
func (d *Driver) ExtrasNotRun() {
	asked := d.plan.Extras()
	if len(asked) > 0 {
		d.say("the extra stage does not run: the run did not pass, stopped, was interrupted, got no answer to a request, or left an item unrecovered")
	}
	for _, e := range asked {
		_ = d.s.RecordExtra(e, e2e.ExtraNotRun, e2e.ExtraFailure{})
	}
}

// RunExtras runs the checks of the extra stage that the flags ask for, in
// the order of §3.7, after Run returned res, and records the result of each.
// When ExtrasAllowed is false, none runs. After the first Ctrl-C, or once a
// request of the stage got no answer, the checks that are left are recorded
// as not run: the hub is not killed when the relay did not answer.
//
// The results of the stage are not part of the verdict nor of the exit code
// (§3.8): its requests have a waiter of their own, and a missing answer of
// one is the result of its check only.
func (d *Driver) RunExtras(ctx context.Context, res Result, h ExtraHooks) {
	asked := d.plan.Extras()
	if len(asked) == 0 {
		return
	}
	if err := d.Stage(e2e.StageExtras); err != nil {
		d.say("the record could not take the stage extras")
	}
	if !d.ExtrasAllowed(ctx, res) {
		d.ExtrasNotRun()
		return
	}
	w := d.wait.fresh()
	for _, e := range asked {
		r, f := e2e.ExtraNotRun, e2e.ExtraFailure{}
		switch {
		case ctx.Err() != nil:
			d.say("--%s: not run: the run was interrupted", e)
		case w.noAnswer():
			d.say("--%s: not run: a request of the extra stage before it got no answer", e)
		case e == e2e.ExtraPauseForPort:
			r = h.PauseForPort(ctx)
		case e == e2e.ExtraWaitIdle:
			r, f = d.waitIdle(ctx, w, h)
		case e == e2e.ExtraKillUpstream:
			r, f = d.killUpstream(ctx, h)
		}
		if err := d.s.RecordExtra(e, r, f); err != nil {
			d.say("the record could not take the result of the extra %s: %s", e, fixedError(err))
		}
	}
}

// waitIdle is #52 (§3.7): no request for a time (Idle), then tools/list
// through relay A, which passes when it is answered within the deadline of a
// request. Unlike a request of Run, it is given up at the first Ctrl-C: it
// reads only.
func (d *Driver) waitIdle(ctx context.Context, w *waiter, h ExtraHooks) (e2e.ExtraResult, e2e.ExtraFailure) {
	d.say("--wait-idle: no request for 100 s (#52)")
	if !h.Idle(ctx) {
		return e2e.ExtraNotRun, e2e.ExtraFailure{}
	}
	start := time.Now()
	err := w.request(ctx, toolsListMethod, func(c context.Context) error {
		_, err := d.a.ListTools(c)
		return err
	})
	d.say("--wait-idle: tools/list after the wait: %s (%d ms)", answerWord(err), time.Since(start).Milliseconds())
	return listResult(ctx, err)
}

// killUpstream is #50 (§3.7): the upstream container is killed (Kill), the
// hub ends because its upstream did (README §10, D26), then relay A sends
// tools/list, and the relay starts the hub again (D64; one more approval, so
// the request has no deadline). It passes when tools/list is answered and a
// new hub of the key runs (NewHub).
//
// tools/list goes out only once the hub before the kill has ended: a request
// that reaches that hub before it has seen the end of its upstream is
// answered with an error (D66), which is not what this check looks at. A hub
// that does not end is a failure, and nothing is sent.
func (d *Driver) killUpstream(ctx context.Context, h ExtraHooks) (e2e.ExtraResult, e2e.ExtraFailure) {
	switch r := h.Kill(ctx); r {
	case e2e.ExtraPassed:
	case e2e.ExtraFailed:
		return r, e2e.ExtraKillFailed
	default:
		return r, e2e.ExtraFailure{}
	}
	killed := time.Now()
	ended := h.HubEnded()
	for n := 1; !ended && n < hubEndTries && d.pause(ctx, hubEndPause); n++ {
		ended = h.HubEnded()
	}
	if ctx.Err() != nil {
		d.say("--kill-upstream: interrupted after the kill: tools/list was not sent")
		return e2e.ExtraNotRun, e2e.ExtraFailure{}
	}
	if !ended {
		d.say("--kill-upstream: the hub did not end within %s of the kill of its upstream: tools/list was not sent", hubEndTries*hubEndPause)
		return e2e.ExtraFailed, e2e.ExtraHubNotEnded
	}
	d.say("--kill-upstream: the hub ended (%d ms after the kill)", time.Since(killed).Milliseconds())
	d.say("--kill-upstream: approve the 1Password prompt now (the relay starts the hub again; no deadline, Ctrl-C gives it up)")
	start := time.Now()
	_, err := d.a.ListTools(ctx)
	d.say("--kill-upstream: tools/list after the kill: %s (%d ms)", answerWord(err), time.Since(start).Milliseconds())
	r, f := listResult(ctx, err)
	if r == e2e.ExtraNotRun {
		return r, f
	}
	// The answer has come: a Ctrl-C now does not turn it into a failure. When
	// tools/list failed and the hub is not a new one either, the record has
	// the failure of tools/list; the terminal has both.
	if hub := h.NewHub(context.WithoutCancel(ctx)); r == e2e.ExtraPassed && hub != (e2e.ExtraFailure{}) {
		return e2e.ExtraFailed, hub
	}
	return r, f
}

// listResult is the result of a check whose tools/list ended with err, and
// its failure: a request that the first Ctrl-C gave up is not a check that
// failed.
func listResult(ctx context.Context, err error) (e2e.ExtraResult, e2e.ExtraFailure) {
	switch {
	case err == nil:
		return e2e.ExtraPassed, e2e.ExtraFailure{}
	case ctx.Err() != nil:
		return e2e.ExtraNotRun, e2e.ExtraFailure{}
	case errors.Is(err, errRPC):
		return e2e.ExtraFailed, answeredError(err)
	}
	return e2e.ExtraFailed, e2e.ExtraNoAnswer
}

// answeredError is the failure of a request whose answer err was an error:
// the kind of an error that the relay made itself, or "other".
func answeredError(err error) e2e.ExtraFailure {
	var a *rpcAnswer
	if errors.As(err, &a) {
		return a.failure
	}
	return e2e.ExtraAnsweredError("", "")
}

// answerWord is the fixed word of the result of a request of the extra
// stage.
func answerWord(err error) string {
	switch {
	case err == nil:
		return "answered"
	case errors.Is(err, errRPC):
		return "answered with an error (" + answeredError(err).String() + ")"
	}
	return "no answer (" + fixedError(err) + ")"
}
