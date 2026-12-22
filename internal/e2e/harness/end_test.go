package harness

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// TestBothPanics: a panic of a worker of both does not end the process from
// its goroutine; both returns it on the goroutine of its caller, once the
// other worker has returned (F-6). The other worker is held until every
// goroutine of the bubble waits: a both that panics before it returned has
// done so by then, whatever the scheduling. A both that never returns is a
// deadlock of the bubble, which fails the test at once.
func TestBothPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var returned atomic.Bool
		got := make(chan any, 1)
		go func() {
			defer func() {
				p := recover()
				returned.Store(true)
				got <- p
			}()
			both(func() { panic("worker") }, func() { <-release })
		}()
		synctest.Wait()
		if returned.Load() {
			t.Error("both returned before the other worker")
		}
		close(release)
		if p := <-got; p != "worker" {
			t.Errorf("both panicked with %v, want the panic of the worker", p)
		}
	})
}

// endHooks are EndHooks of the tests: the cleanup returns checks, and counts
// its calls; onCleanup, when set, is called in it.
type endHooks struct {
	checks    CleanupChecks
	cleanups  int
	reports   int
	onCleanup func()
}

func (h *endHooks) hooks() EndHooks {
	return EndHooks{
		HubLogBytes: func() int64 { return 10 },
		Cleanup: func() CleanupChecks {
			h.cleanups++
			if h.onCleanup != nil {
				h.onCleanup()
			}
			return h.checks
		},
		Report: func(CleanupChecks) { h.reports++ },
	}
}

// TestEndingInterruptedDuringCleanup: a Ctrl-C that comes during the cleanup
// of a run that passed makes it an interrupted run, in the record and in the
// exit (S1 of the second review).
func TestEndingInterruptedDuringCleanup(t *testing.T) {
	r := newDriveRun(t, Plan{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &endHooks{checks: cleanChecks, onCleanup: cancel}
	e := r.d.NewEnding(h.hooks(), e2e.Versions{})
	res := r.d.Run(ctx, context.Background())
	if res.Interrupted {
		t.Fatal("the run was interrupted before its cleanup")
	}
	if f := e.End(ctx, res, 1, 1).Failed(); !slices.Equal(f, []string{"interrupted"}) {
		t.Errorf("Failed = %v, want interrupted", f)
	}
	if !strings.Contains(r.record(), "\nend\tinterrupted\t") {
		t.Errorf("record:\n%s", r.record())
	}
}

// cleanChecks are the checks of a confirmed cleanup that removed the folder.
var cleanChecks = CleanupChecks{RelaysEnded: true, StopOK: true, LockReleased: true, HubsGone: true, NoContainer: true, Removed: true}

// TestEndingDeferredOnPanic: a panic in the middle of a run (here, of the
// worker of relay B in the read-only stage, and of relay A after the issue
// was created) ends the record once, from the defer: an interrupted end
// line, the extras asked for as not run, the cleanup tried, the items not
// recovered shown; and the panic goes on (F-6).
func TestEndingDeferredOnPanic(t *testing.T) {
	for name, at := range map[string]func(c fakeCall) bool{
		"worker of B":        func(c fakeCall) bool { return c.tool == "list_pull_requests" },
		"after the creation": func(c fakeCall) bool { return c.tool == "add_issue_comment" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newDriveRun(t, Plan{WaitIdle: true})
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if at(c) {
					panic("in the middle of the run")
				}
				return e2e.Reply{}, nil, false
			}
			h := &endHooks{checks: cleanChecks}
			e := r.d.NewEnding(h.hooks(), e2e.Versions{})
			var deferred bool
			var x RunExit
			got := func() (p any) {
				defer func() { p = recover() }()
				defer func() { x, deferred = e.Deferred() }()
				r.d.Run(context.Background(), context.Background())
				return nil
			}()
			if got != "in the middle of the run" || !deferred {
				t.Fatalf("panic %v, deferred %t; want the panic to go on after the end of the run", got, deferred)
			}
			rec := r.record()
			if !strings.Contains(rec, "\nend\tinterrupted\t") || !strings.Contains(rec, "\nextra\twait-idle\tnot-run\n") {
				t.Errorf("record:\n%s", rec)
			}
			if h.cleanups != 1 || h.reports != 1 {
				t.Errorf("cleanups %d, reports %d; want 1", h.cleanups, h.reports)
			}
			if _, again := e.Deferred(); again || !e.Ended() {
				t.Error("a second Deferred ended the run again")
			}
			// The words of the FAIL lines, which the harness writes from it.
			if f := x.Failed(); !slices.Contains(f, "interrupted") || !slices.Contains(f, "aborted") {
				t.Errorf("Failed = %v, want an interrupted and aborted run", f)
			}
			if name == "after the creation" {
				if !strings.Contains(r.term.String(), "NOT RECOVERED") || !strings.Contains(rec, "\nunrecovered\tissue\t") {
					t.Errorf("the issue that the run made is not shown as not recovered:\n%s\n%s", r.term, rec)
				}
				if w := r.fake.count("issue_write", "update"); w != 0 {
					t.Errorf("%d updates after the panic; the abort writes nothing to GitHub", w)
				}
			}
		})
	}
}

// TestEndingAbortIsNoSuccess: the record of a run that the harness left
// before its normal end is not one of a success, even when every row so far
// passed and nothing is left open.
func TestEndingAbortIsNoSuccess(t *testing.T) {
	for name, tt := range map[string]struct {
		plan Plan
		// panics, when set, is the call that panics in Run.
		panics string
	}{
		"in the sweep, before any creation": {Plan{}, "list_issues"},
		"after every call":                  {Plan{}, ""},
		"after the reads of --shapes-only":  {Plan{ShapesOnly: true}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newDriveRun(t, tt.plan)
			r.fake.override = func(c fakeCall) (e2e.Reply, error, bool) {
				if tt.panics != "" && c.tool == tt.panics {
					panic("in the middle of the run")
				}
				return e2e.Reply{}, nil, false
			}
			h := &endHooks{checks: cleanChecks}
			e := r.d.NewEnding(h.hooks(), e2e.Versions{})
			var x RunExit
			func() {
				defer func() { _ = recover() }()
				defer func() { x, _ = e.Deferred() }()
				r.d.Run(context.Background(), context.Background())
			}()
			if n := len(r.d.Unrecovered()); n != 0 || openItems(r.fake) != 0 {
				t.Fatalf("%d items unrecovered; want a run that left nothing", n)
			}
			if x.Verdict != e2e.VerdictStopped {
				t.Errorf("verdict = %s, want stopped", x.Verdict)
			}
			if rec := r.record(); !strings.Contains(rec, "\nverdict\tstopped\n") || !strings.Contains(rec, "\nend\tinterrupted\t") {
				t.Errorf("record:\n%s", rec)
			}
		})
	}
}

// TestEndingNormalOnce: the normal end runs the cleanup and Finish once, and
// the defer after it does nothing.
func TestEndingNormalOnce(t *testing.T) {
	r := newDriveRun(t, Plan{})
	h := &endHooks{checks: cleanChecks}
	e := r.d.NewEnding(h.hooks(), e2e.Versions{})
	res := r.d.Run(context.Background(), context.Background())
	x := e.End(context.Background(), res, 1, 1)
	if _, ended := e.Deferred(); ended {
		t.Error("Deferred ended a run that had ended")
	}
	if h.cleanups != 1 {
		t.Errorf("cleanups = %d", h.cleanups)
	}
	if f := x.Failed(); len(f) != 0 {
		t.Errorf("Failed = %v for a run that passed\n%s", f, r.term)
	}
	if !strings.Contains(r.record(), "\nend\tnormal\t") {
		t.Errorf("record:\n%s", r.record())
	}
}

// TestRunExitFailed: the exit fails for anything but a run that succeeded,
// was cleaned up, saw one hub and was neither interrupted nor without an
// answer (G-2, G-7, F-5).
func TestRunExitFailed(t *testing.T) {
	good := RunExit{Verdict: e2e.VerdictSuccess, Checks: cleanChecks, Hubs: 1}
	if f := good.Failed(); len(f) != 0 {
		t.Fatalf("Failed = %v for a good run", f)
	}
	kept := good
	kept.Keep, kept.Checks.Removed = true, false
	if f := kept.Failed(); len(f) != 0 {
		t.Errorf("Failed = %v for a run kept with --keep", f)
	}
	for _, tt := range []struct {
		mod  func(*RunExit)
		want string
	}{
		{func(x *RunExit) { x.Verdict = e2e.VerdictStopped }, "verdict-stopped"},
		{func(x *RunExit) { x.FinishErr = errFinishedEarlier }, "record-not-whole"},
		{func(x *RunExit) { x.Checks.NoContainer = false }, "cleanup-not-confirmed"},
		{func(x *RunExit) { x.Checks.Removed = false }, "temporary-folder-not-removed"},
		{func(x *RunExit) { x.Hubs = 2 }, "hubs-not-one"},
		{func(x *RunExit) { x.Hubs = -1 }, "hubs-not-one"},
		{func(x *RunExit) { x.Interrupted = true }, "interrupted"},
		{func(x *RunExit) { x.NoAnswer = true }, "request-without-answer"},
		{func(x *RunExit) { x.Aborted = true }, "aborted"},
	} {
		x := good
		tt.mod(&x)
		if f := x.Failed(); !slices.Contains(f, tt.want) {
			t.Errorf("Failed = %v, want %s", f, tt.want)
		}
	}
}

// TestPrompter: a question returns its line; the first Ctrl-C (the end of
// ctx) ends a question that waits, and no question is asked after it (G-7).
func TestPrompter(t *testing.T) {
	inR, inW := io.Pipe()
	t.Cleanup(func() { _ = inW.Close() })
	term := &syncBuffer{}
	p := NewPrompter(term, inR)
	go func() { _, _ = io.WriteString(inW, "2\n") }()
	if line, ok := p.Ask(context.Background(), "how many? "); !ok || ParseCount(line) != 2 {
		t.Fatalf("Ask = %q, %t", line, ok)
	}
	ctx, cancel := context.WithCancel(context.Background())
	term.want, term.signal = "press Enter", make(chan struct{})
	shown := term.signal
	go func() {
		<-shown
		cancel()
	}()
	if _, ok := p.Ask(ctx, "press Enter: "); ok {
		t.Fatal("Ask returned an answer after the cancel")
	}
	if _, ok := p.Ask(context.Background(), "again: "); ok {
		t.Error("a question was asked after one was given up")
	}
	if strings.Contains(term.String(), "again") {
		t.Error("the question after the one given up was shown")
	}
	cancelled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, ok := NewPrompter(term, strings.NewReader("1\n")).Ask(cancelled, "x"); ok {
		t.Error("Ask of a cancelled run waited for an answer")
	}
}
