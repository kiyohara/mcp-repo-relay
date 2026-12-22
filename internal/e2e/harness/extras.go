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
	// NewHub reports whether another hub of the key than the one before Kill
	// runs.
	NewHub func(context.Context) bool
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
		_ = d.s.RecordExtra(e, e2e.ExtraNotRun)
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
		r := e2e.ExtraNotRun
		switch {
		case ctx.Err() != nil:
			d.say("--%s: not run: the run was interrupted", e)
		case w.noAnswer():
			d.say("--%s: not run: a request of the extra stage before it got no answer", e)
		case e == e2e.ExtraPauseForPort:
			r = h.PauseForPort(ctx)
		case e == e2e.ExtraWaitIdle:
			r = d.waitIdle(ctx, w, h)
		case e == e2e.ExtraKillUpstream:
			r = d.killUpstream(ctx, h)
		}
		if err := d.s.RecordExtra(e, r); err != nil {
			d.say("the record could not take the result of the extra %s: %s", e, fixedError(err))
		}
	}
}

// waitIdle is #52 (§3.7): no request for a time (Idle), then tools/list
// through relay A, which passes when it is answered within the deadline of a
// request. Unlike a request of Run, it is given up at the first Ctrl-C: it
// reads only.
func (d *Driver) waitIdle(ctx context.Context, w *waiter, h ExtraHooks) e2e.ExtraResult {
	d.say("--wait-idle: no request for 100 s (#52)")
	if !h.Idle(ctx) {
		return e2e.ExtraNotRun
	}
	start := time.Now()
	err := w.request(ctx, toolsListMethod, func(c context.Context) error {
		_, err := d.a.ListTools(c)
		return err
	})
	d.say("--wait-idle: tools/list after the wait: %s (%d ms)", answerWord(err), time.Since(start).Milliseconds())
	return listResult(ctx, err)
}

// killUpstream is #50 (§3.7): the upstream container is killed (Kill), then
// relay A sends tools/list, and the relay starts the hub again (one more
// approval, so the request has no deadline). It passes when tools/list is
// answered and a new hub of the key runs (NewHub).
func (d *Driver) killUpstream(ctx context.Context, h ExtraHooks) e2e.ExtraResult {
	if r := h.Kill(ctx); r != e2e.ExtraPassed {
		return r
	}
	if ctx.Err() != nil {
		d.say("--kill-upstream: interrupted after the kill: tools/list was not sent")
		return e2e.ExtraNotRun
	}
	d.say("--kill-upstream: approve the 1Password prompt now (the relay starts the hub again; no deadline, Ctrl-C gives it up)")
	start := time.Now()
	_, err := d.a.ListTools(ctx)
	d.say("--kill-upstream: tools/list after the kill: %s (%d ms)", answerWord(err), time.Since(start).Milliseconds())
	r := listResult(ctx, err)
	if r == e2e.ExtraNotRun {
		return r
	}
	// The answer has come: a Ctrl-C now does not turn it into a failure.
	if !h.NewHub(context.WithoutCancel(ctx)) {
		return e2e.ExtraFailed
	}
	return r
}

// listResult is the result of a check whose tools/list ended with err: a
// request that the first Ctrl-C gave up is not a check that failed.
func listResult(ctx context.Context, err error) e2e.ExtraResult {
	switch {
	case err == nil:
		return e2e.ExtraPassed
	case ctx.Err() != nil:
		return e2e.ExtraNotRun
	}
	return e2e.ExtraFailed
}

// answerWord is the fixed word of the result of a request of the extra
// stage.
func answerWord(err error) string {
	switch {
	case err == nil:
		return "answered"
	case errors.Is(err, errRPC):
		return "answered with an error"
	}
	return "no answer (" + fixedError(err) + ")"
}
