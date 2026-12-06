//go:build linux || darwin

package upstream

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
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

// TestOwnerStopDuringDial: Stop is called while a Dial is between the dial
// and the check after it, and the child closes its listener as it stops (or
// exits). The hub does that when it stops while http.Transport is still
// finishing a dial that it started for a request that then took a kept-alive
// connection (seen once in the CI of main, 2026-12-06: TestHubFlow of
// internal/cli). The listener is gone because the hub asked for it: Dial
// returns no connection and an error that does not wrap ErrNotVerified, logs
// no failed check, and does not latch. Without Stop, the same gap stays a
// failed check: the child closing its listener and staying alive (R3), or
// exiting on its own.
func TestOwnerStopDuringDial(t *testing.T) {
	t.Parallel()
	const failedCheck = "could not be verified"
	for _, tc := range []struct {
		name string
		stop bool // the hook calls Stop before the child closes its listener
		exit bool // the child also exits, and the hook waits for Done
	}{
		{"Stop, the child closes its listener", true, false},
		{"Stop, the child exits", true, true},
		{"no Stop, the child closes its listener", false, false},
		{"no Stop, the child exits on its own", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			var flags []string
			if tc.exit {
				flags = append(flags, "-exit-after-close")
			}
			spec := h.ownerSpec(flags...)
			var u *execUpstream
			stopped := make(chan error, 1)
			var once sync.Once
			var hookErr error
			// With Stop, the stop is held at its SIGTERM until release is
			// closed: after the Dials, or when the test ends early. Nothing
			// kills the child while the hook has it close its listener and
			// while the Dials check. The SIGTERM itself never reaches the
			// child (the hook decides when the listener goes away); after
			// release, StopGrace has passed and the stop goes on to SIGKILL,
			// or ends because the child has exited.
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseStop := func() { releaseOnce.Do(func() { close(release) }) }
			defer releaseStop()
			hooks := defaultExecHooks
			hooks.kill = func(pid int, sig syscall.Signal) error {
				if sig == syscall.SIGTERM {
					if tc.stop {
						<-release
					}
					return nil
				}
				return syscall.Kill(pid, sig)
			}
			hooks.afterDial = func() {
				once.Do(func() { hookErr = stopDuringDial(u, tc.stop, tc.exit, stopped) })
			}
			opts := h.opts()
			opts.StopGrace = 100 * time.Millisecond
			up, err := h.run(context.Background(), &spec, opts, hooks)
			if err != nil {
				t.Fatalf("startExec: %v", err)
			}
			h.stopAtCleanup(up)
			u = up.(*execUpstream)
			child := h.proc("child")

			conn, err := u.Dial(context.Background())
			if hookErr != nil {
				t.Fatalf("the hook could not set the scene: %v", hookErr)
			}
			if err == nil {
				_ = conn.Close()
				t.Fatal("Dial returned a connection although the listener was gone after the dial")
			}

			if !tc.stop {
				if !errors.Is(err, ErrNotVerified) {
					t.Fatalf("Dial = %v, want an error that wraps ErrNotVerified", err)
				}
				h.requireOwnerLog("after_dial")
				waitDone(t, u)
				if tc.exit {
					requireExitError(t, u.Err(), 0, "")
				} else if !errors.Is(u.Err(), ErrNotVerified) {
					t.Fatalf("Err() = %v, want one that wraps ErrNotVerified", u.Err())
				}
				if _, err := stopNow(t, u); err != nil {
					t.Fatalf("Stop: %v", err)
				}
				requireGone(t, "the child", child.witness)
				return
			}

			if errors.Is(err, ErrNotVerified) {
				t.Fatalf("Dial = %v, want an error that does not wrap ErrNotVerified (the hub stopped the upstream)", err)
			}
			// A second Dial meets no listener either, and is refused the
			// same way: nothing latched.
			if conn, err := u.Dial(context.Background()); err == nil {
				_ = conn.Close()
				t.Fatal("a second Dial returned a connection")
			} else if errors.Is(err, ErrNotVerified) {
				t.Fatalf("second Dial = %v, want an error that does not wrap ErrNotVerified", err)
			}
			u.mu.Lock()
			latched := u.latched
			u.mu.Unlock()
			if latched != nil {
				t.Fatalf("the failed check latched (%v) while the upstream was being stopped", latched)
			}
			if !tc.exit {
				// The scene was the one of the CI run: the listener closed,
				// the child still alive.
				requireAlive(t, "the child", child.witness)
			}
			releaseStop()
			if err := <-stopped; err != nil {
				t.Fatalf("Stop: %v", err)
			}
			requireGone(t, "the child", child.witness)
			if err := u.Err(); err != nil {
				t.Fatalf("Err() = %v, want nil (Stop was called)", err)
			}
			if logs := h.logs.String(); strings.Contains(logs, failedCheck) {
				t.Fatalf("a failed owner check was logged while the upstream was being stopped:\n%s", logs)
			}
		})
	}
}

// stopDuringDial sets the scene of TestOwnerStopDuringDial from the hook
// between the dial and the check after it: with stop, it starts Stop in the
// background and waits until Stop has marked itself (stopFirst); then it has
// the child close its listener and, with exit, waits until the child has
// exited (the child exits by itself after /close).
func stopDuringDial(u *execUpstream, stop, exit bool, stopped chan<- error) error {
	if stop {
		go func() { stopped <- u.Stop(context.Background()) }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			u.mu.Lock()
			marked := u.stopFirst
			u.mu.Unlock()
			if marked {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("Stop did not mark itself")
			}
			time.Sleep(time.Millisecond)
		}
	}
	if err := postTo(u.URL().String() + "/close"); err != nil {
		return err
	}
	if exit {
		select {
		case <-u.Done():
		case <-time.After(10 * time.Second):
			return errors.New("the child did not exit after /close")
		}
	}
	return nil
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
