//go:build linux || darwin

package upstream

import (
	"context"
	"errors"
	"net/http"
	"syscall"
	"testing"
	"time"
)

// TestOwnerCanceledDuringFind: ctx ends while the listener is being looked
// for at ready. StartExec must not return the upstream: it stops the child,
// and the error wraps ctx.Err() (the contract of StartExec).
func TestOwnerCanceledDuringFind(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hooks := defaultExecHooks
	hooks.owner = cancelInFind(defaultOwnerHooks(), cancel)
	spec := h.childSpec(true)
	up, err := h.run(ctx, &spec, h.opts(), hooks)
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("StartExec returned the upstream although ctx ended during the owner check")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("StartExec = %v, want an error that wraps context.Canceled", err)
	}
	h.requireAnnouncedGone()
}

// TestOwnerCanceledFindFailed: ctx ends while the listener is being looked
// for at ready, and the check fails too. The cancellation comes first: the
// error wraps ctx.Err() (the contract of StartExec), and the child is
// stopped.
func TestOwnerCanceledFindFailed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hooks := defaultExecHooks
	hooks.owner = failInFind(defaultOwnerHooks(), cancel)
	spec := h.childSpec(true)
	up, err := h.run(ctx, &spec, h.opts(), hooks)
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("StartExec returned the upstream although ctx ended and the owner check failed")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("StartExec = %v, want an error that wraps context.Canceled", err)
	}
	h.requireAnnouncedGone()
}

// TestOwnerLatchDuringDial: another Dial latches while this one dials (here,
// a hook between the dial and the check after it stands in for it). This
// Dial's own checks pass, but it must not return the connection: after the
// latch, no connection reaches the upstream (README §10 D55).
func TestOwnerLatchDuringDial(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var u *execUpstream
	hooks := defaultExecHooks
	hooks.afterDial = func() { _ = u.latch(OwnerUnreadable, "before_dial") }
	// The SIGTERM of the latch does not reach the child, so that its
	// listener is still there for the check after the dial; the stop at the
	// end of the test goes on to SIGKILL.
	hooks.kill = func(pid int, sig syscall.Signal) error {
		if sig == syscall.SIGTERM {
			return nil
		}
		return syscall.Kill(pid, sig)
	}
	opts := h.opts()
	opts.StopGrace = 100 * time.Millisecond
	spec := h.childSpec(true)
	up, err := h.run(context.Background(), &spec, opts, hooks)
	if err != nil {
		t.Fatalf("startExec: %v", err)
	}
	h.stopAtCleanup(up)
	u = up.(*execUpstream)
	conn, err := u.Dial(context.Background())
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial returned a connection although the latch was set while it dialed")
	}
	if !errors.Is(err, ErrNotVerified) {
		t.Fatalf("Dial = %v, want an error that wraps ErrNotVerified", err)
	}
}

// TestOwnerLatchErr checks the contract of Err with the latch of a failed
// owner check (docs/design/m2-owner-check.md §5.1): the stop that the latch
// starts is not a call of Stop.
func TestOwnerLatchErr(t *testing.T) {
	t.Parallel()

	// start starts the child of the package (it serves /exit, and ignores
	// SIGTERM if asked to) and returns its *execUpstream.
	start := func(t *testing.T, h *harness, hooks execHooks, opts Options, flags ...string) (*execUpstream, proc) {
		t.Helper()
		spec := h.childSpec(true, flags...)
		up, err := h.run(context.Background(), &spec, opts, hooks)
		if err != nil {
			t.Fatalf("startExec: %v", err)
		}
		h.stopAtCleanup(up)
		return up.(*execUpstream), h.proc("child")
	}
	requireOwnerErr := func(t *testing.T, err error) {
		t.Helper()
		var ownerErr *OwnerError
		if !errors.As(err, &ownerErr) || !errors.Is(err, ErrNotVerified) {
			t.Fatalf("Err() = %v (%T), want an *OwnerError", err, err)
		}
	}

	t.Run("latch, then Stop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		u, child := start(t, h, defaultExecHooks, h.opts())
		err := u.latch(OwnerChanged, "before_dial")
		requireOwnerErr(t, err)
		if _, dialErr := u.Dial(context.Background()); !errors.Is(dialErr, ErrNotVerified) {
			t.Fatalf("Dial after the latch = %v, want one that wraps ErrNotVerified", dialErr)
		}
		waitDone(t, u)
		requireGone(t, "the child", child.witness)
		requireOwnerErr(t, u.Err())
		if _, err := stopNow(t, u); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		requireOwnerErr(t, u.Err())
		h.requireOwnerLog("before_dial")
	})

	t.Run("Stop, then latch", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		u, child := start(t, h, defaultExecHooks, h.opts(), "-ignore-term")
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan error, 1)
		go func() { stopped <- u.Stop(ctx) }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			u.mu.Lock()
			first := u.stopFirst
			u.mu.Unlock()
			if first {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("Stop did not mark itself")
			}
			time.Sleep(time.Millisecond)
		}
		_ = u.latch(OwnerChanged, "before_dial")
		cancel() // the child ignores SIGTERM: go to the forced stop
		if err := <-stopped; err != nil {
			t.Fatalf("Stop: %v", err)
		}
		requireGone(t, "the child", child.witness)
		if err := u.Err(); err != nil {
			t.Fatalf("Err() = %v, want nil (Stop came before the latch)", err)
		}
	})

	t.Run("latch, then the child exits on its own", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		u, child := start(t, h, defaultExecHooks, h.opts(), "-ignore-term")
		_ = u.latch(OwnerChanged, "after_dial")
		// The latch sent SIGTERM, which the child ignores; it now exits with
		// code 0 by itself.
		if status, _ := h.get(u.URL().String() + "/exit?code=0"); status != http.StatusOK {
			t.Fatalf("/exit: status %d", status)
		}
		waitDone(t, u)
		requireGone(t, "the child", child.witness)
		requireOwnerErr(t, u.Err())
		if _, err := stopNow(t, u); err != nil {
			t.Fatalf("Stop: %v", err)
		}
	})

	t.Run("Done, then latch", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		u, _ := start(t, h, defaultExecHooks, h.opts())
		if status, _ := h.get(u.URL().String() + "/exit?code=3"); status != http.StatusOK {
			t.Fatalf("/exit: status %d", status)
		}
		waitDone(t, u)
		_ = u.latch(OwnerChanged, "before_dial")
		requireExitError(t, u.Err(), 3, "")
		if _, err := stopNow(t, u); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		requireExitError(t, u.Err(), 3, "")
	})

	t.Run("the latch and a later Stop share the result", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		hooks := defaultExecHooks
		hooks.kill = func(pid int, sig syscall.Signal) error {
			if pid < 0 && sig == syscall.SIGKILL {
				return nil // a forced stop that never happens
			}
			return syscall.Kill(pid, sig)
		}
		hooks.killWait = 300 * time.Millisecond
		opts := h.opts()
		opts.StopGrace = 100 * time.Millisecond
		u, child := start(t, h, hooks, opts, "-ignore-term")
		_ = u.latch(OwnerReusePort, "after_dial")
		err := u.Stop(context.Background())
		if !errors.Is(err, ErrLeftBehind) {
			t.Fatalf("Stop after the latch = %v, want the ErrLeftBehind of the stop that the latch started", err)
		}
		if again := u.Stop(context.Background()); again == nil || again.Error() != err.Error() {
			t.Fatalf("second Stop = %v, want %v", again, err)
		}
		requireNotDone(t, u)
		if err := syscall.Kill(-child.pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		requireGone(t, "the child", child.witness)
		waitDone(t, u)
		requireOwnerErr(t, u.Err())
	})
}
