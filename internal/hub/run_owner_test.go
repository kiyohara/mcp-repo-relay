package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// Tests of Run with the owner check of the upstream's port
// (docs/dev/design/m2-owner-check/ §8.3, the rows of the hub): the self-test in
// prepare, and a check that fails while the hub serves, through the Server's
// Transport. The upstream is started by the real StartExec, as a child in a
// session of its own; the checks at ready and on each dial are the real ones.

// msgOwnerFailed is the error record of the upstream package when the check
// failed (§5.4).
const msgOwnerFailed = "the listener on the upstream's port could not be verified; stopping the upstream"

// ownerConfig is an exec upstream (hub-test-child) that closes its listener
// and every connection once gate exists, and lives on: R3 of §8.3. The
// injected header carries a dummy token, which must not reach anybody.
func ownerConfig(gate string) string {
	return `
[upstream]
kind = "exec"
command = @EXE@
args = ["hub-test-child", "-port", "${port}", "-close-after", ` + strconv.Quote(gate) + `]
path = "/mcp"
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[inject.headers]
"Authorization" = "Bearer ` + rawHeader + `"

[inject.env]
` + raceExitEnv
}

// TestRunSelfTest runs the exec flow with the real self-test in prepare:
// the self-test passes on this system, and the request goes through the check
// at ready and on the dial. Not parallel: the self-test must run while the
// process starts no other process (see newRunEnv).
func TestRunSelfTest(t *testing.T) {
	h := newRunEnv(t, flowConfig)
	h.hooks.checkOwnerSupport = upstream.CheckOwnerSupport
	h.op.SetSecret(tokenRef, runToken)
	r := h.startReady()

	session := mcpSession(t, h.opts.SocketPath)
	if echo := callEcho(t, session); !echo.Authorization.MatchesExpected {
		t.Error("the upstream did not get the injected Authorization")
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
	h.requireNoLeak(nil, runToken, clientToken)
	if _, ok := h.record(msgOwnerFailed); ok {
		t.Errorf("the log has %q", msgOwnerFailed)
	}
}

// TestRunSelfTestFails: when the self-test fails, Run ends in
// PhasePrecondition before anything is run: op is not called (no approval
// for a hub that cannot start), no upstream is started, no socket is made.
// With a docker upstream, prepare does not run the self-test.
func TestRunSelfTestFails(t *testing.T) {
	t.Parallel()
	t.Run("exec", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, flowConfig)
		h.op.SetSecret(tokenRef, runToken)
		failed := errors.New("the owner check of the upstream's port does not work on this system (test); an exec upstream cannot be used here")
		h.hooks.checkOwnerSupport = func() error { return failed }
		var started atomic.Bool
		h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
			started.Store(true)
			return nil, errors.New("the upstream must not be started")
		}

		err := h.runOnce(context.Background())
		requirePhase(t, err, PhasePrecondition)
		if !errors.Is(err, failed) {
			t.Errorf("Run returned %v, want the failure of the self-test", err)
		}
		if calls := h.opCalls(); len(calls) != 0 {
			t.Errorf("op was called %d times, want 0", len(calls))
		}
		if started.Load() {
			t.Error("the upstream was started")
		}
		requireNoSocket(t, h.opts.SocketPath)
		h.requireNoLeak(err, runToken)
	})
	t.Run("docker", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, dockerConfig)
		var calls atomic.Int64
		h.hooks.checkOwnerSupport = func() error { calls.Add(1); return errors.New("must not be called") }
		o := h.options()
		// The result does not matter here (docker may be missing in PATH).
		_, _ = prepare(o, o.Env, h.hooks)
		if n := calls.Load(); n != 0 {
			t.Errorf("the self-test ran %d times for a docker upstream, want 0", n)
		}
	})
}

// waitOutput waits until the upstream wrote a line that contains text, or
// fails the test when Run returns first or the time is up.
func (h *runEnv) waitOutput(r *runningHub, text string) {
	h.t.Helper()
	seen := func() bool {
		for _, rec := range h.attemptRecords() {
			if line, ok := rec["line"].(string); ok && rec["msg"] == msgUpstreamOutput && strings.Contains(line, text) {
				return true
			}
		}
		return false
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	limit := time.After(testTimeout)
	for !seen() {
		select {
		case err := <-r.done:
			r.done <- err // for r.wait
			h.t.Fatalf("Run returned %s before the upstream wrote %q", runResult(err), text)
		case <-tick.C:
		case <-limit:
			h.abandon(r, "the upstream did not write "+strconv.Quote(text)+" in time")
		}
	}
}

// postHub sends one MCP request to the hub and returns the status and the
// X-Relay-Error code, after checking that the body agrees with the code.
func postHub(t *testing.T, sock string) (int, string) {
	t.Helper()
	client := unixClient(t, sock, nil)
	resp, err := client.Post("http://hub.test/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	code := resp.Header.Get(RelayErrorHeader)
	if code != "" {
		var e errorBody
		if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != code {
			t.Errorf("the body of the hub's error has code %q (error %v), the header %q", e.Error.Code, err, code)
		}
	}
	return resp.StatusCode, code
}

// requireStoppedNotVerified checks the end of a Run whose upstream was
// stopped by a failed check while the hub served: PhaseRuntime with the
// *upstream.OwnerError (Run does not return nil: §5.1), the fixed error
// record of the upstream package with when, and the fixed ERROR record of
// Run without attributes, which the relay reads (§6.3, 4).
func (h *runEnv) requireStoppedNotVerified(err error, when string) {
	h.t.Helper()
	requirePhase(h.t, err, PhaseRuntime)
	var ownerErr *upstream.OwnerError
	if !errors.Is(err, upstream.ErrNotVerified) || !errors.As(err, &ownerErr) {
		h.t.Fatalf("Run returned %s, want the failed owner check", runResult(err))
	}
	h.t.Logf("the check failed with reason %s", ownerErr.Reason)
	failed, ok := h.record(msgOwnerFailed)
	if !ok || failed["level"] != "ERROR" || failed["when"] != when || failed["reason"] != string(ownerErr.Reason) {
		h.t.Errorf("the record of the failed check is %v, want level ERROR, when %s, reason %s", failed, when, ownerErr.Reason)
	}
	stopped, ok := h.record(msgStoppedNotVerified)
	if !ok || stopped["level"] != "ERROR" {
		h.t.Errorf("the log has no ERROR record %q: %v", msgStoppedNotVerified, stopped)
	}
	keys := make([]string, 0, len(stopped))
	for k := range stopped {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"level", "msg", "time"}) {
		h.t.Errorf("the record %q has the keys %q, want time, level and msg only", msgStoppedNotVerified, keys)
	}
	if _, ok := h.record("the upstream exited while the hub was running"); ok {
		h.t.Error("the log says that the upstream exited, not that it was stopped")
	}
	// The text form, as the relay reads it from hub.log.
	want := `level=ERROR msg="` + msgStoppedNotVerified + `"` + "\n"
	if !strings.Contains(h.text.String(), want) {
		h.t.Errorf("the text log has no line ending in %q", want)
	}
}

// TestRunNotVerified: R3 through Run. Once the hub serves, the child closes
// its listener and lives on. The next request dials, the check before the
// dial refuses: 502 upstream_not_verified, the upstream stops its child, and
// Run ends in PhaseRuntime (exit code 3 in the CLI). Nothing is left, the
// socket is gone, and no log or error has the dummy token.
func TestRunNotVerified(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "close")
	h := newRunEnv(t, ownerConfig(gate))
	h.withoutOp()
	r := h.startReady()
	pid := h.upstreamPID()

	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.waitOutput(r, "hub-test-child: closed")
	if status, code := postHub(t, h.opts.SocketPath); status != http.StatusBadGateway || code != CodeUpstreamNotVerified {
		t.Errorf("POST /mcp: status %d, X-Relay-Error %q; want 502 and %q", status, code, CodeUpstreamNotVerified)
	}

	err := r.wait(t)
	h.requireStoppedNotVerified(err, "before_dial")
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	h.requireNoLeak(err, rawHeader)
}

// stuckLatch is a real upstream (for a child to stop) that plays a latch
// whose stop cannot confirm the end: Dial fails the check, Done never closes
// (the child does not go, even after SIGKILL), and Stop, which the latch's
// stop shares, returns an error that wraps upstream.ErrLeftBehind. The real
// Stop still stops the real child.
type stuckLatch struct {
	upstream.Upstream
	open chan struct{} // never closed
}

func (u stuckLatch) Done() <-chan struct{} { return u.open }

func (u stuckLatch) Err() error { return nil }

func (u stuckLatch) Dial(context.Context) (net.Conn, error) {
	port, _ := strconv.Atoi(u.URL().Port())
	return nil, &upstream.OwnerError{Reason: upstream.OwnerChanged, Port: port}
}

func (u stuckLatch) Stop(ctx context.Context) error {
	if err := u.Upstream.Stop(ctx); err != nil {
		return err
	}
	return fmt.Errorf("upstream process (pid 0): the process did not exit after SIGKILL: %w", upstream.ErrLeftBehind)
}

// TestRunNotVerifiedLeftBehind: the check fails while the hub serves, and the
// stop that the latch started cannot confirm that the child is gone, so Done
// never closes. Run must not wait for Done: once the Server has seen the
// failed check, Run collects the result of that stop and ends in
// PhaseCleanup (exit code 4 in the CLI), with the socket removed and the
// fixed line of the stop for the relay.
func TestRunNotVerifiedLeftBehind(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, ownerConfig(filepath.Join(t.TempDir(), "close")))
	h.withoutOp()
	h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		up, err := upstream.StartExec(ctx, s, o)
		if err != nil {
			return nil, err
		}
		return stuckLatch{Upstream: up, open: make(chan struct{})}, nil
	}
	r := h.startReady()
	pid := h.upstreamPID()

	if status, code := postHub(t, h.opts.SocketPath); status != http.StatusBadGateway || code != CodeUpstreamNotVerified {
		t.Errorf("POST /mcp: status %d, X-Relay-Error %q; want 502 and %q", status, code, CodeUpstreamNotVerified)
	}
	err := r.wait(t)
	requirePhase(t, err, PhaseCleanup)
	if !errors.Is(err, upstream.ErrLeftBehind) || !errors.Is(err, upstream.ErrNotVerified) {
		t.Errorf("Run returned %s, want an error that wraps ErrLeftBehind and ErrNotVerified", runResult(err))
	}
	if left, ok := h.record(msgLeftBehind); !ok || left["level"] != "ERROR" {
		t.Errorf("the log has no ERROR record %q: %v", msgLeftBehind, left)
	}
	if stopped, ok := h.record(msgStoppedNotVerified); !ok || stopped["level"] != "ERROR" {
		t.Errorf("the log has no ERROR record %q: %v", msgStoppedNotVerified, stopped)
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	h.requireNoLeak(err, rawHeader)
}

// cancelInStop is a real upstream (for a child to stop) that plays a latch
// whose stop is still running when the hub is asked to stop: Dial fails the
// check, Stop cancels Run's context before it stops the child (a signal that
// arrives while Run waits for the stop the latch started), and Err, once the
// child is gone, is the failed check, as the latch decides it.
type cancelInStop struct {
	upstream.Upstream
	cancel func()
}

func (u cancelInStop) ownerErr() error {
	port, _ := strconv.Atoi(u.URL().Port())
	return &upstream.OwnerError{Reason: upstream.OwnerChanged, Port: port}
}

func (u cancelInStop) Dial(context.Context) (net.Conn, error) { return nil, u.ownerErr() }

func (u cancelInStop) Err() error {
	if isDone(u.Done()) {
		return u.ownerErr()
	}
	return nil
}

func (u cancelInStop) Stop(ctx context.Context) error {
	u.cancel()
	return u.Upstream.Stop(ctx)
}

// TestRunNotVerifiedThenCanceled: Run wakes up on the failed check, and a
// stop by the caller (a signal) arrives while it waits for the stop that the
// latch started. The end was decided when Run woke up: PhaseRuntime (exit
// code 3) with the fixed line for the relay, not the nil of a stop by the
// caller. (A cancellation that Run sees first still ends with nil: §5.1.)
func TestRunNotVerifiedThenCanceled(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, ownerConfig(filepath.Join(t.TempDir(), "close")))
	h.withoutOp()
	h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		up, err := upstream.StartExec(ctx, s, o)
		if err != nil {
			return nil, err
		}
		return cancelInStop{Upstream: up, cancel: func() { h.cancelRun() }}, nil
	}
	r := h.startReady()
	pid := h.upstreamPID()

	if status, code := postHub(t, h.opts.SocketPath); status != http.StatusBadGateway || code != CodeUpstreamNotVerified {
		t.Errorf("POST /mcp: status %d, X-Relay-Error %q; want 502 and %q", status, code, CodeUpstreamNotVerified)
	}
	err := r.wait(t)
	requirePhase(t, err, PhaseRuntime)
	if !errors.Is(err, upstream.ErrNotVerified) {
		t.Errorf("Run returned %s, want the failed owner check", runResult(err))
	}
	if stopped, ok := h.record(msgStoppedNotVerified); !ok || stopped["level"] != "ERROR" {
		t.Errorf("the log has no ERROR record %q: %v", msgStoppedNotVerified, stopped)
	}
	if n := strings.Count(h.text.String(), msgStoppedNotVerified); n != 1 {
		t.Errorf("the text log has %q %d times, want once", msgStoppedNotVerified, n)
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
}

// dialFirst is a real upstream whose Dial runs before() once, before the
// real Dial.
type dialFirst struct {
	upstream.Upstream
	once   *sync.Once
	before func()
}

func (u dialFirst) Dial(ctx context.Context) (net.Conn, error) {
	u.once.Do(u.before)
	return u.Upstream.Dial(ctx)
}

// TestRunNotVerifiedGapA: gap A through the Server's Transport (§8.3, "hub
// の流れ（G' か隙 A を transport ごと）"). Inside the first Dial, before the
// real one, the child closes its listener and another listener (of this test
// process, outside the child's group) takes the port. The check before the
// dial refuses: the other listener accepts no connection and gets no token,
// the client gets 502 upstream_not_verified, and Run ends in PhaseRuntime.
//
// The check after the dial (④) cannot be put between the dial and the check
// from here (the hooks of upstream are not reachable from this package); the
// upstream package tests it (TestOwnerGapA and the G' with hooks).
func TestRunNotVerifiedGapA(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "close")
	h := newRunEnv(t, ownerConfig(gate))
	h.withoutOp()

	var (
		accepts atomic.Int64 // connections the other listener accepted
		tokens  atomic.Int64 // requests to it that carried a dummy token
	)
	h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
		up, err := upstream.StartExec(ctx, s, o)
		if err != nil {
			return nil, err
		}
		port := s.Port
		before := func() {
			// In a goroutine of the Transport: t.Error, not t.Fatal.
			if err := os.WriteFile(gate, nil, 0o600); err != nil {
				t.Error(err)
				return
			}
			// The child closes its listener once it sees the gate; take the
			// port as soon as it is free.
			var l net.Listener
			deadline := time.Now().Add(testTimeout)
			for {
				l, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
				if err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Errorf("the port of the upstream did not become free: %v", err)
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			other := &http.Server{
				Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					if strings.Contains(r.Header.Get("Authorization"), dummyTokenPrefix) {
						tokens.Add(1)
					}
				}),
				ConnState: func(_ net.Conn, state http.ConnState) {
					if state == http.StateNew {
						accepts.Add(1)
					}
				},
				ErrorLog: log.New(io.Discard, "", 0),
			}
			go func() { _ = other.Serve(l) }()
			t.Cleanup(func() { _ = other.Close() })
		}
		return dialFirst{Upstream: up, once: &sync.Once{}, before: before}, nil
	}
	r := h.startReady()
	pid := h.upstreamPID()

	if status, code := postHub(t, h.opts.SocketPath); status != http.StatusBadGateway || code != CodeUpstreamNotVerified {
		t.Errorf("POST /mcp: status %d, X-Relay-Error %q; want 502 and %q", status, code, CodeUpstreamNotVerified)
	}
	err := r.wait(t)
	h.requireStoppedNotVerified(err, "before_dial")
	if n := accepts.Load(); n != 0 {
		t.Errorf("the other listener accepted %d connections, want 0", n)
	}
	if n := tokens.Load(); n != 0 {
		t.Errorf("the other listener got the token %d times, want 0", n)
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	h.requireNoLeak(err, rawHeader)
}
