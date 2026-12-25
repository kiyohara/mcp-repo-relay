package harness

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file holds the end of a run (docs/dev/design/m4-github-e2e/ §3.4 item
// 8, §3.9), without the processes: the one end of the record of a run,
// whichever way the harness leaves (Ending), what makes the test binary fail
// (RunExit), and the questions to the user (Prompter). The file with the e2e
// tag gives the steps that run commands (EndHooks) and wires them; every
// decision is here, where the tests reach it.

// EndHooks are the steps of the end that start or stop processes, or read the
// state of the hub: the file with the e2e tag gives them. Each has its own
// deadlines, and returns when they pass.
type EndHooks struct {
	// HubLogBytes is the size of hub.log (-1 when it cannot be read).
	HubLogBytes func() int64
	// Cleanup ends the relays, stops the hub and makes the checks of §3.9.
	// It removes the temporary folders only when every check passed (and
	// --keep is not given).
	Cleanup func() CleanupChecks
	// Report writes the result of the cleanup and what is left.
	Report func(CleanupChecks)
}

// Ending ends the record of a run exactly once. The harness makes it right
// after the session, and defers Deferred at once (F-6): End is the normal
// end, Abort the end of a run whose relays did not start, and Deferred ends
// every other way out (a panic, an early return, t.Fatal) as an interrupted
// run. It is used from the goroutine of the test only.
type Ending struct {
	d     *Driver
	hooks EndHooks
	v     e2e.Versions
	ended bool
	exit  RunExit
}

// NewEnding returns the Ending of the run of d. v are the versions that the
// harness read before the session.
func (d *Driver) NewEnding(h EndHooks, v e2e.Versions) *Ending {
	return &Ending{d: d, hooks: h, v: v}
}

// Ended reports whether the run has ended (End, Abort or Deferred).
func (e *Ending) Ended() bool { return e.ended }

// End is the normal end, after Run, the check of the hub and the extra
// stage: the cleanup, then Finish. approvals is the answer of the user (-1
// unknown), hubs the number of hubs the run saw (-1 unknown), and ctx the
// context of the run, which the first Ctrl-C ends: it is looked at after the
// cleanup, right before Finish, so that a Ctrl-C at any time before (during
// the cleanup too) makes the run an interrupted one. A second end returns
// the first one's exit.
func (e *Ending) End(ctx context.Context, res Result, approvals, hubs int) RunExit {
	if e.ended {
		return e.exit
	}
	e.ended = true
	logBytes := e.hooks.HubLogBytes()
	if err := e.d.Stage(e2e.StageCleanup); err != nil {
		e.d.say("the record could not take the stage cleanup")
	}
	checks := e.hooks.Cleanup()
	e.hooks.Report(checks)
	interrupted := ctx.Err() != nil || res.Interrupted
	end := e2e.EndNormal
	if interrupted {
		end = e2e.EndInterrupted
	}
	keep := e.d.plan.Keep
	verdict, ferr := e.d.Finish(res, e.v, e2e.Counts{Approvals: approvals, Hubs: hubs, HubLogBytes: logBytes}, checks.Class(keep), end)
	e.exit = RunExit{Verdict: verdict, FinishErr: ferr, Checks: checks, Keep: keep, Hubs: hubs, Interrupted: interrupted, NoAnswer: e.d.wait.noAnswer()}
	e.say()
	return e.exit
}

// Abort ends a run that cannot reach its normal end: the relays did not
// start, or the harness leaves early (Deferred). Nothing is called on
// GitHub: the items of the run whose recovery is not confirmed are shown,
// the extras that the flags asked for are recorded as not run, the cleanup
// is tried, and the record ends as interrupted, with the counts that are not
// known as unknown. The session is stopped first, so that the verdict of the
// record is never a success, even when every call so far passed. A second
// end returns the first one's exit.
func (e *Ending) Abort() RunExit {
	if e.ended {
		return e.exit
	}
	e.ended = true
	e.d.s.Stop()
	if unrecovered := e.d.Unrecovered(); len(unrecovered) > 0 {
		e.d.say("the run ended before its recovery")
		e.d.showUnrecovered(unrecovered)
	}
	e.d.showLateWrites()
	e.d.ExtrasNotRun()
	logBytes := e.hooks.HubLogBytes()
	if err := e.d.Stage(e2e.StageCleanup); err != nil {
		e.d.say("the record could not take the stage cleanup")
	}
	checks := e.hooks.Cleanup()
	e.hooks.Report(checks)
	keep := e.d.plan.Keep
	var verdict e2e.Verdict
	var ferr error
	if e.d.finished {
		verdict, ferr = e2e.VerdictFailed, errFinishedEarlier
	} else {
		verdict, ferr = e.d.Finish(Result{}, e.v, e2e.Counts{Approvals: -1, Hubs: -1, HubLogBytes: logBytes}, checks.Class(keep), e2e.EndInterrupted)
	}
	e.exit = RunExit{Verdict: verdict, FinishErr: ferr, Checks: checks, Keep: keep, Hubs: -1, Interrupted: true, Aborted: true, NoAnswer: e.d.wait.noAnswer()}
	e.say()
	return e.exit
}

// Deferred is what the harness defers right after it made the session: when
// the run has not ended, it aborts it (Abort) and returns its exit and true,
// for the harness to say what failed as on the other ways out. It does not
// take a panic: the panic goes on once the run has ended.
func (e *Ending) Deferred() (RunExit, bool) {
	if e.ended {
		return RunExit{}, false
	}
	e.d.say("the harness leaves before the end of the run: it ends the run as interrupted")
	return e.Abort(), true
}

// say writes the verdict and the record of the run.
func (e *Ending) say() {
	e.d.say("verdict: %s (record: %s)", e.exit.Verdict, e.d.RecordDir())
	if e.exit.FinishErr != nil {
		e.d.say("the record of the run was not written whole: %s", fixedError(e.exit.FinishErr))
	}
}

// errFinishedEarlier: Finish was called before the end of the run (the
// record has its end; an abort after it writes nothing).
var errFinishedEarlier = errors.New("the record of the run was ended before")

// RunExit is what the end of a run decides the exit of the test binary
// from.
type RunExit struct {
	Verdict   e2e.Verdict
	FinishErr error
	Checks    CleanupChecks
	// Keep is --keep.
	Keep bool
	// Hubs is the number of hubs the run saw before its extra stage (-1
	// unknown).
	Hubs        int
	Interrupted bool
	// NoAnswer is set when a request of the run (not of the extra stage) got
	// no answer, by its deadline or for another reason.
	NoAnswer bool
	// Aborted is set by Abort.
	Aborted bool
}

// Failed returns the fixed words of what fails the run, in order; none only
// when the verdict is success, the record was written whole, the cleanup was
// confirmed and the temporary folders were removed (or kept with --keep),
// the run saw one hub, and it was not interrupted, aborted or without an
// answer to a request (G-2, G-7, F-5).
func (x RunExit) Failed() []string {
	var out []string
	add := func(bad bool, word string) {
		if bad {
			out = append(out, word)
		}
	}
	add(x.Verdict.ExitCode() != 0, "verdict-"+x.Verdict.String())
	add(x.FinishErr != nil, "record-not-whole")
	add(!x.Checks.Confirmed(), "cleanup-not-confirmed")
	add(x.Checks.Confirmed() && !x.Keep && !x.Checks.Removed, "temporary-folder-not-removed")
	add(x.Hubs != 1, "hubs-not-one")
	add(x.Interrupted, "interrupted")
	add(x.NoAnswer, "request-without-answer")
	add(x.Aborted, "aborted")
	return out
}

// Prompter asks the user on the terminal, and reads the answer from in. A
// question waits for one line, or for the end of ctx (the first Ctrl-C),
// whichever comes first (G-7). Once a question was given up (ctx ended, or
// in ended), the read that it started is left, and no question is asked
// again: every later question returns at once, without an answer.
type Prompter struct {
	term io.Writer
	in   *bufio.Reader
	mu   sync.Mutex
	gone bool
}

// NewPrompter returns a Prompter that writes to term and reads in.
func NewPrompter(term io.Writer, in io.Reader) *Prompter {
	return &Prompter{term: term, in: bufio.NewReader(in)}
}

// Ask writes prompt and returns the line of the answer; ok is false when no
// answer came (ctx ended first, in ended, or an earlier question was given
// up).
func (p *Prompter) Ask(ctx context.Context, prompt string) (line string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone || ctx.Err() != nil {
		return "", false
	}
	fmt.Fprint(p.term, prompt)
	type answer struct {
		line string
		err  error
	}
	ch := make(chan answer, 1)
	go func() {
		l, err := p.in.ReadString('\n')
		ch <- answer{l, err}
	}()
	select {
	case a := <-ch:
		if a.err != nil {
			p.gone = true
			fmt.Fprintln(p.term)
			return "", false
		}
		return a.line, true
	case <-ctx.Done():
		p.gone = true
		fmt.Fprintln(p.term)
		return "", false
	}
}
