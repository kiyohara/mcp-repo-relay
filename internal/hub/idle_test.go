package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// Tests of the idle watch (docs/dev/design/m3-lifecycle/ §4, §11.2, §11.3).
// None of them waits for time to pass: the clock is a testClock, the ticks
// are sent by the test, and the order of a request and a claim is fixed by
// gates (an upstream that holds the request, an unbuffered tick). Real time
// only bounds how long a test waits before it fails.

// idleTestTimeout is the idle_timeout of these tests. Its size does not
// matter: the test clock moves by it.
const idleTestTimeout = time.Minute

// testClock is a clock that moves only when the test moves it. It never
// blocks (the Server reads it under its lock). hook, when set, runs once, in
// the next read, outside the lock: a test uses it to make something happen
// right before a tick of the watch claims the idle end.
type testClock struct {
	mu   sync.Mutex
	wall time.Time
	mono time.Duration
	hook func()
}

// clockStart is the wall-clock time where every testClock starts. Its
// monotonic reading is stripped, as the Server's are.
var clockStart = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

func newTestClock() *testClock {
	return &testClock{wall: clockStart, mono: 10 * time.Hour}
}

func (c *testClock) now() (time.Time, time.Duration) {
	c.mu.Lock()
	wall, mono, hook := c.wall, c.mono, c.hook
	c.hook = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return wall, mono
}

// move moves the wall clock by wall and the monotonic clock by mono, each on
// its own; a negative wall sets the wall clock back.
func (c *testClock) move(wall, mono time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(wall)
	c.mono += mono
}

// setAt sets the clock to clockStart moved by wall and by mono (the start of
// a newTestClock).
func (c *testClock) setAt(wall, mono time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = clockStart.Add(wall)
	c.mono = 10*time.Hour + mono
}

// stamp is the clock's reading as a stamp.
func (c *testClock) stamp() stamp { return stampOf(c.now) }

// onNextRead sets the hook of the next read.
func (c *testClock) onNextRead(hook func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hook = hook
}

// idleServer is a Server that does not serve, with clock as its clock, for
// the tests of claimIdle alone.
func idleServer(clock *testClock) *Server {
	s := NewServer(ServerOptions{Upstream: &url.URL{Scheme: "http", Host: "127.0.0.1:1"}, UpstreamPath: "/mcp"})
	s.clock = clock.now
	return s
}

// at returns a stamp of clockStart moved by wall and mono (the start of a
// testClock being "ready").
func at(wall, mono time.Duration) stamp {
	c := newTestClock()
	c.move(wall, mono)
	return c.stamp()
}

// TestIdleClocks: Y3 = (c). The hub is idle when idle_timeout has passed by
// the monotonic clock or by the wall clock, each on its own; a wall clock
// set back does not keep the monotonic one from ending it, and a monotonic
// clock that stood still (sleep) does not keep the wall clock from it.
func TestIdleClocks(t *testing.T) {
	t.Parallel()
	ready := at(0, 0)
	const d = idleTestTimeout
	for _, tc := range []struct {
		name       string
		wall, mono time.Duration // of now, from ready
		idle       bool
	}{
		{"none", 0, 0, false},
		{"both short", d - 1, d - 1, false},
		{"both", d, d, true},
		// The Mac slept: the wall clock moved, the monotonic one did not.
		{"wall only", d, 0, true},
		{"wall only short", d - 1, 0, false},
		// The wall clock was set back an hour: the monotonic clock still ends it.
		{"mono only, wall back", -time.Hour, d, true},
		{"mono short, wall back", -time.Hour, d - 1, false},
		// The wall clock jumped forward: the hub stops early (the safe side).
		{"wall forward", 2 * time.Hour, time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := newTestClock()
			s := idleServer(clock)
			clock.setAt(tc.wall, tc.mono)
			if got := s.claimIdle(ready, d); got != tc.idle {
				t.Errorf("claimIdle = %v, want %v", got, tc.idle)
			}
		})
	}
}

// TestIdleBase: the base is the later of ready and the latest request, by
// the monotonic clock, as a pair. A request whose wall clock was set back
// (an hour before ready, by the wall clock, but after it by the monotonic
// one) is the base: its wall-clock time is what the wall-clock difference
// starts from.
func TestIdleBase(t *testing.T) {
	t.Parallel()
	const d = idleTestTimeout
	ready := at(0, 0)
	touch := func(s *Server) {
		s.mu.Lock()
		s.touchLocked()
		s.mu.Unlock()
	}

	t.Run("by mono", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		s := idleServer(clock)
		clock.move(-time.Hour, time.Second)
		touch(s)
		// From the request: the wall clock has moved by d, the monotonic
		// one by nothing. From ready, the wall clock is still an hour less
		// than d behind and the monotonic one a second: a base chosen by the
		// wall clock would not be idle.
		clock.setAt(-time.Hour+d, time.Second)
		if !s.claimIdle(ready, d) {
			t.Error("claimIdle = false d after the request by the wall clock, want true: the base is not the request")
		}
	})
	t.Run("by mono short", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		s := idleServer(clock)
		clock.move(-time.Hour, time.Second)
		touch(s)
		clock.setAt(-time.Hour+d-1, time.Second+d-1)
		if s.claimIdle(ready, d) {
			t.Error("claimIdle = true before d after the request, want false")
		}
	})
	// M2: on the same monotonic reading, the event seen later wins: the end
	// of a request over its arrival, and a request over ready. Here only the
	// wall clock moved (5s) between ready, the arrival and the end.
	t.Run("same mono", func(t *testing.T) {
		t.Parallel()
		clock := newTestClock()
		s := idleServer(clock)
		touch(s) // the arrival, on ready's readings
		clock.setAt(5*time.Second, 0)
		touch(s) // the end
		if last, _ := s.Activity(); !last.Equal(clockStart.Add(5 * time.Second)) {
			t.Errorf("Activity() = %v, want the end (the later event on the same monotonic reading)", last)
		}
		// d − 1 after the end by both clocks; d + 4s after ready by the wall
		// clock: idle only if the base were ready.
		clock.setAt(5*time.Second+d-1, d-1)
		if s.claimIdle(ready, d) {
			t.Error("claimIdle = true before d after the request, want false: the base is not the request")
		}
	})
}

// TestIdleBeforeReady: a real /mcp request before ready (by both clocks) is
// counted (Activity and health have it), and ready is the base.
func TestIdleBeforeReady(t *testing.T) {
	t.Parallel()
	const d = idleTestTimeout
	clock := newTestClock()
	clock.setAt(-10*time.Second, -10*time.Second)
	h := startHubWith(t, startUpstream(t, nil).URL, nil, func(s *Server) { s.clock = clock.now })
	if r := h.post(t, callEchoBody); r.Status != http.StatusOK {
		t.Fatalf("status %d, want 200", r.Status)
	}
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	if last, _ := h.Server.Activity(); !last.Equal(clockStart.Add(-10 * time.Second)) {
		t.Errorf("Activity() = %v, want the request before ready counted", last)
	}
	if _, health := h.health(t); health.Activity == nil || health.Activity.LastRequest != "2026-12-08T08:59:50Z" {
		t.Errorf("health has the activity %+v, want the request before ready", health.Activity)
	}
	clock.setAt(0, 0)
	ready := clock.stamp()
	clock.setAt(d-1, d-1)
	if h.Server.claimIdle(ready, d) {
		t.Error("claimIdle = true before d after ready, want false: the base is ready")
	}
	clock.setAt(d, d)
	if !h.Server.claimIdle(ready, d) {
		t.Error("claimIdle = false d after ready, want true")
	}
}

// TestIdleWallRound: with the real clock, the wall-clock times have no
// monotonic reading (Round(0)): with one, Sub would compare the monotonic
// readings, and the wall-clock condition would not be one.
func TestIdleWallRound(t *testing.T) {
	t.Parallel()
	if s := stampOf(systemClock); strings.Contains(s.wall.String(), " m=") {
		t.Errorf("the wall-clock time of a stamp has a monotonic reading: %v", s.wall)
	}
	h := startHub(t, startUpstream(t, nil).URL, nil)
	h.post(t, callEchoBody)
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	if last, _ := h.Server.Activity(); last.IsZero() || strings.Contains(last.String(), " m=") {
		t.Errorf("Activity() = %v, want a wall-clock time without a monotonic reading", last)
	}
}

// TestIdleClaimRefused: claimIdle does not claim a Server that is stopping
// or that has seen a failed owner check, and claims once. unclaimIdle takes
// back a claim, and only a claim: after Drain the Server stays stopping.
func TestIdleClaimRefused(t *testing.T) {
	t.Parallel()
	ready := at(0, 0)
	lateServer := func() *Server {
		clock := newTestClock()
		clock.setAt(idleTestTimeout, idleTestTimeout)
		return idleServer(clock)
	}
	stopping := func(s *Server) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.draining
	}
	t.Run("drain", func(t *testing.T) {
		t.Parallel()
		s := lateServer()
		s.Drain(context.Background())
		if s.claimIdle(ready, idleTestTimeout) {
			t.Error("claimIdle = true after Drain")
		}
		s.unclaimIdle()
		if !stopping(s) {
			t.Error("unclaimIdle took back the stopping state of Drain")
		}
	})
	t.Run("failed check", func(t *testing.T) {
		t.Parallel()
		s := lateServer()
		s.notVerified()
		if s.claimIdle(ready, idleTestTimeout) {
			t.Error("claimIdle = true after a failed owner check")
		}
	})
	t.Run("twice", func(t *testing.T) {
		t.Parallel()
		s := lateServer()
		if !s.claimIdle(ready, idleTestTimeout) {
			t.Fatal("claimIdle = false")
		}
		if s.claimIdle(ready, idleTestTimeout) {
			t.Error("claimIdle = true a second time")
		}
	})
	t.Run("unclaim", func(t *testing.T) {
		t.Parallel()
		s := lateServer()
		if !s.claimIdle(ready, idleTestTimeout) || !stopping(s) {
			t.Fatal("claimIdle did not claim")
		}
		s.unclaimIdle()
		if stopping(s) {
			t.Error("the Server is stopping after unclaimIdle")
		}
	})
	t.Run("claim then drain", func(t *testing.T) {
		t.Parallel()
		s := lateServer()
		if !s.claimIdle(ready, idleTestTimeout) {
			t.Fatal("claimIdle = false")
		}
		s.Drain(context.Background())
		s.unclaimIdle()
		if !stopping(s) {
			t.Error("unclaimIdle took back the stopping state of a Drain after the claim")
		}
	})
}

// heldUpstream answers /mcp with 200 once release is closed, and says on
// arrived that a request has come.
func heldUpstream(t *testing.T) (up *testUpstream, arrived chan struct{}, release chan struct{}) {
	arrived, release = make(chan struct{}, 8), make(chan struct{})
	up = startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	return up, arrived, release
}

// waitGate waits for a value on ch, or fails the test.
func waitGate(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(testTimeout):
		t.Fatalf("%s did not happen in time", what)
	}
}

// TestIdleInterleave: a request just before the claim and one just after it
// (§11.2), at the Server, where claimIdle is called directly; the order is
// fixed by the upstream, which holds the first request until the test
// releases it. The first one is in flight when the clock has passed
// idle_timeout: no claim. It ends later than it arrived, and its end is the
// base (A1). A request after the claim, on the kept-alive connection of an
// earlier one, gets 503 shutting_down, does not count, and reaches nobody.
func TestIdleInterleave(t *testing.T) {
	t.Parallel()
	const d = idleTestTimeout
	clock := newTestClock()
	up, arrived, release := heldUpstream(t)
	h := startHubWith(t, up.URL, nil, func(s *Server) { s.clock = clock.now })
	ready := clock.stamp()

	held := h.dial(t)
	if _, err := io.WriteString(held, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	waitGate(t, "the request at the upstream", arrived)

	// In flight: no claim, however late.
	clock.move(2*d, 2*d)
	if h.Server.claimIdle(ready, d) {
		t.Fatal("claimIdle = true while a request is in flight")
	}
	if _, inFlight := h.Server.Activity(); inFlight != 1 {
		t.Fatalf("Activity() has %d in flight, want 1", inFlight)
	}
	end := clock.stamp()
	close(release)
	if r := readReply(t, bufio.NewReader(held), "POST"); r.Status != http.StatusOK {
		t.Fatalf("the held request: status %d, want 200", r.Status)
	}
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	if last, _ := h.Server.Activity(); !last.Equal(end.wall) {
		t.Errorf("Activity() = %v, want the end of the request %v (not its arrival)", last, end.wall)
	}

	// Its end is the base.
	clock.move(d-1, d-1)
	if h.Server.claimIdle(ready, d) {
		t.Fatal("claimIdle = true before d after the end of the request")
	}
	// A request on a connection that is kept, before the claim.
	kept := h.dial(t)
	keptReader := bufio.NewReader(kept)
	if _, err := io.WriteString(kept, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	waitGate(t, "the second request at the upstream", arrived)
	if r := readReply(t, keptReader, "POST"); r.Status != http.StatusOK || r.Close {
		t.Fatalf("the request before the claim: status %d, close %v; want 200 and a kept connection", r.Status, r.Close)
	}
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	counted, _ := h.Server.Activity()
	reached := len(up.requests())

	clock.move(d, d)
	if !h.Server.claimIdle(ready, d) {
		t.Fatal("claimIdle = false d after the latest request")
	}
	// After the claim, on the kept connection.
	if _, err := io.WriteString(kept, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	if r := readReply(t, keptReader, "POST"); r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeShuttingDown {
		t.Errorf("the request after the claim: status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeShuttingDown)
	}
	if last, inFlight := h.Server.Activity(); !last.Equal(counted) || inFlight != 0 {
		t.Errorf("Activity() = %v, %d after the refused request, want %v and 0", last, inFlight, counted)
	}
	if n := len(up.requests()); n != reached {
		t.Errorf("%d requests reached the upstream after the claim, want 0", n-reached)
	}
	if status, health := h.health(t); status != http.StatusServiceUnavailable || health.Status != HealthStopping {
		t.Errorf("health after the claim: %d %q, want 503 stopping", status, health.Status)
	}
}

// TestHealthActivity: health has the activity, in every answer: empty
// last_request without a request, the wall-clock time of the latest request
// in RFC 3339 and UTC, and the requests in flight.
func TestHealthActivity(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	clock.wall = time.Date(2026, 1, 2, 3, 4, 5, 500_000_000, time.FixedZone("UTC+9", 9*3600))
	up, arrived, release := heldUpstream(t)
	h := startHubWith(t, up.URL, nil, func(s *Server) { s.clock = clock.now })

	body := func() string {
		t.Helper()
		return h.raw(t, rawRequest("GET", HealthPath, "")).Body
	}
	if got, want := body(), `"activity":{"last_request":"","in_flight":0}`; !strings.Contains(got, want) {
		t.Errorf("health without a request is %s, want it to have %s", got, want)
	}

	conn := h.dial(t)
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	waitGate(t, "the request at the upstream", arrived)
	if got, want := body(), `"activity":{"last_request":"2026-01-01T18:04:05Z","in_flight":1}`; !strings.Contains(got, want) {
		t.Errorf("health with a request in flight is %s, want it to have %s", got, want)
	}
	clock.move(time.Hour, time.Hour)
	close(release)
	if r := readReply(t, bufio.NewReader(conn), "POST"); r.Status != http.StatusOK {
		t.Fatalf("status %d, want 200", r.Status)
	}
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	var health Health
	if err := json.Unmarshal([]byte(body()), &health); err != nil {
		t.Fatal(err)
	}
	if want := (HealthActivity{LastRequest: "2026-01-01T19:04:05Z"}); health.Activity == nil || *health.Activity != want {
		t.Errorf("health after the request has the activity %+v, want %+v", health.Activity, want)
	}
	h.Server.Drain(context.Background())
	if _, health := h.health(t); health.Status != HealthStopping || health.Activity == nil {
		t.Errorf("health while stopping: %q, activity %+v; want stopping with the activity", health.Status, health.Activity)
	}
}

// TestIdleInterval: A3.
func TestIdleInterval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ timeout, want time.Duration }{
		{30 * time.Minute, 30 * time.Second},
		{2 * time.Minute, 30 * time.Second},
		{time.Minute, 15 * time.Second},
		{100 * time.Millisecond, 25 * time.Millisecond},
		{40 * time.Millisecond, 10 * time.Millisecond},
		{time.Millisecond, 10 * time.Millisecond},
	} {
		if got := idleInterval(tc.timeout); got != tc.want {
			t.Errorf("idleInterval(%v) = %v, want %v", tc.timeout, got, tc.want)
		}
	}
}

// ---- Run ----

// idleConfig is an exec upstream that the tests replace with a fakeUpstream
// (the command is only looked up; an exec upstream has to use ${port}), with
// an idle_timeout of a minute.
const idleConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["${port}"]
path = "/mcp"

[lifecycle]
idle_timeout = "1m"
`

// fakeUpstream is an upstream.Upstream in this process: an HTTP server that
// answers /mcp, with a Done, an Err and a Stop that the test controls. Stop
// runs beforeStop (once, when set) first: what happens to the upstream
// "before the stop" happens there, after Run has decided its end.
type fakeUpstream struct {
	url *url.URL

	mu         sync.Mutex
	done       chan struct{}
	err        error
	stops      int
	stopResult error
	beforeStop func(u *fakeUpstream)
}

func newFakeUpstream(t *testing.T) *fakeUpstream {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	return &fakeUpstream{url: up.URL, done: make(chan struct{})}
}

func (u *fakeUpstream) URL() *url.URL { return u.url }

func (u *fakeUpstream) Done() <-chan struct{} { return u.done }

func (u *fakeUpstream) Err() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !isDone(u.done) {
		return nil
	}
	return u.err
}

func (u *fakeUpstream) Dial(ctx context.Context) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", u.url.Host)
}

// exit ends the upstream with err as its Err (nil for an end after Stop).
func (u *fakeUpstream) exit(err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !isDone(u.done) {
		u.err = err
		close(u.done)
	}
}

func (u *fakeUpstream) Stop(context.Context) error {
	u.mu.Lock()
	u.stops++
	before := u.beforeStop
	u.beforeStop = nil
	result := u.stopResult
	u.mu.Unlock()
	if before != nil {
		before(u)
	}
	u.exit(nil)
	return result
}

func (u *fakeUpstream) stopCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stops
}

// idleRun is a Run with a fakeUpstream, a testClock and a tick of its own.
type idleRun struct {
	*runEnv
	up    *fakeUpstream
	clock *testClock
	tick  chan time.Time
	run   *runningHub
}

// startIdleRun starts Run with idleConfig until it is ready. modify may
// change the fake upstream and the hooks before Run starts.
func startIdleRun(t *testing.T, modify func(r *idleRun)) *idleRun {
	t.Helper()
	h := newRunEnv(t, idleConfig)
	h.withoutOp()
	r := &idleRun{runEnv: h, up: newFakeUpstream(t), clock: newTestClock(), tick: make(chan time.Time)}
	if modify != nil {
		modify(r)
	}
	h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
		return r.up, nil
	}
	h.opts.Clock = r.clock.now
	h.opts.IdleTick = r.tick
	r.run = h.startReady()
	return r
}

// sendTick sends one tick. The tick is unbuffered: the send returns once the
// watch has taken it, which is after it has fully handled the tick before.
// It fails the test when Run returns first (the watch has ended).
func (r *idleRun) sendTick() {
	r.t.Helper()
	select {
	case r.tick <- time.Time{}:
	case err := <-r.run.done:
		r.run.done <- err // for wait
		r.t.Fatalf("Run returned %s before a tick", runResult(err))
	case <-time.After(testTimeout):
		r.abandon(r.run, "the idle watch did not take a tick in time")
	}
}

// requireNotIdle sends a tick and checks that it does not end the hub at the
// clock as it is now: the test waits until claimIdle has read the clock for
// that tick (so a later move of the clock cannot reach it; claimIdle reads
// it only when nothing is in flight and the Server is not stopping, as here),
// and then the hub answers health with 200 (a claim would have set the
// stopping state before the lock that the health answer also takes).
func (r *idleRun) requireNotIdle(when string) {
	r.t.Helper()
	read := make(chan struct{})
	r.clock.onNextRead(func() { close(read) })
	r.sendTick()
	select {
	case <-read:
	case <-time.After(testTimeout):
		r.abandon(r.run, "the idle watch did not read the clock in time")
	}
	var health Health
	if status := getJSON(r.t, unixClient(r.t, r.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK || health.Status != HealthOK {
		r.t.Fatalf("%s: health %d %q, want 200 ok", when, status, health.Status)
	}
}

// tickIdle sends the tick that ends the hub and returns what Run returned.
func (r *idleRun) tickIdle() error {
	r.t.Helper()
	r.sendTick()
	return r.run.wait(r.t)
}

// wantIdleMsg is the fixed line of §4.6 as the contract writes it, not the
// constant of the code.
const wantIdleMsg = "stopping the hub because it was idle"

// requireIdleLine checks the fixed line of §4.6: level INFO, the attribute
// idle_timeout only, once; in the text form with the duration as Go prints
// it.
func (r *idleRun) requireIdleLine() {
	r.t.Helper()
	rec, ok := r.record(wantIdleMsg)
	if !ok || rec["level"] != "INFO" {
		r.t.Fatalf("the log has no INFO record %q: %v", wantIdleMsg, rec)
	}
	keys := make([]string, 0, len(rec))
	for k := range rec {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"idle_timeout", "level", "msg", "time"}) {
		r.t.Errorf("the record %q has the keys %q, want time, level, msg and idle_timeout", wantIdleMsg, keys)
	}
	if want := `level=INFO msg="` + wantIdleMsg + `" idle_timeout=1m0s` + "\n"; !strings.Contains(r.text.String(), want) {
		r.t.Errorf("the text log has no line ending in %q", want)
	}
	if n := strings.Count(r.text.String(), wantIdleMsg); n != 1 {
		r.t.Errorf("the text log has %q %d times, want once", wantIdleMsg, n)
	}
}

// requireNoIdleLine checks that the hub did not end as idle.
func (r *idleRun) requireNoIdleLine() {
	r.t.Helper()
	if _, ok := r.record(wantIdleMsg); ok {
		r.t.Errorf("the log has %q", wantIdleMsg)
	}
}

// TestRunIdle: the whole idle end through Run (§4, §11.2). A hub without a
// request does not end at the first tick (the base is ready). A request
// counts, and from its end the hub ends after idle_timeout, not before. The
// order of §4.5: the socket is gone and the fixed line is in the log before
// the upstream is stopped. Run returns nil (Y1: exit code 0), the upstream
// was stopped once, and health had the activity.
func TestRunIdle(t *testing.T) {
	t.Parallel()
	const d = idleTestTimeout
	var atStop struct {
		socket  error // of Lstat
		logged  bool
		checked bool
	}
	r := startIdleRun(t, func(r *idleRun) {
		r.up.beforeStop = func(*fakeUpstream) {
			_, atStop.socket = os.Lstat(r.opts.SocketPath)
			_, atStop.logged = r.record(wantIdleMsg)
			atStop.checked = true
		}
	})

	var health Health
	if status := getJSON(t, unixClient(t, r.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK {
		t.Fatalf("health: status %d", status)
	}
	if want := (HealthActivity{}); health.Activity == nil || *health.Activity != want {
		t.Errorf("health before a request has the activity %+v, want %+v", health.Activity, want)
	}

	// No request: the first tick does not end the hub, nor one just before d.
	r.requireNotIdle("the first tick")
	r.clock.move(d-1, d-1)
	r.requireNotIdle("just before d after ready")

	// A request: from now on, it is the base.
	if status, code := postHub(t, r.opts.SocketPath); status != http.StatusOK || code != "" {
		t.Fatalf("POST /mcp: status %d, X-Relay-Error %q; want 200", status, code)
	}
	eventually(t, "the hub's handler to return", func() bool {
		var health Health
		getJSON(t, unixClient(t, r.opts.SocketPath, nil), HealthPath, &health)
		return health.Activity != nil && health.Activity.InFlight == 0
	})
	r.clock.move(d-1, d-1)
	r.requireNotIdle("just before d after the request")

	r.clock.move(1, 1)
	if err := r.tickIdle(); err != nil {
		t.Fatalf("Run returned %s after the idle end, want nil", runResult(err))
	}
	r.requireIdleLine()
	if !atStop.checked {
		t.Fatal("the upstream was not stopped")
	}
	if !errors.Is(atStop.socket, fs.ErrNotExist) {
		t.Errorf("the socket was there when the upstream was stopped (Lstat: %v), want the listener closed first", atStop.socket)
	}
	if !atStop.logged {
		t.Errorf("the log had no %q when the upstream was stopped", wantIdleMsg)
	}
	if n := r.up.stopCount(); n != 1 {
		t.Errorf("Stop was called %d times, want once", n)
	}
	if _, ok := r.record("stopping the hub"); ok {
		t.Error("the log has the line of a stop by the caller")
	}
	requireNoSocket(t, r.opts.SocketPath)
}

// TestRunIdleClocks: Y3 = (c) through Run: the wall clock alone (a sleep),
// and the monotonic clock alone with the wall clock set back, each end the
// hub; neither short of d does.
func TestRunIdleClocks(t *testing.T) {
	t.Parallel()
	const d = idleTestTimeout
	for _, tc := range []struct {
		name string
		// short leaves both clocks short of d; last then ends the hub by
		// one clock alone.
		shortWall, shortMono, lastWall, lastMono time.Duration
	}{
		// A sleep: the monotonic clock stands still.
		{"wall", d - 1, 0, 1, 0},
		// The wall clock set back an hour.
		{"mono", -time.Hour, d - 1, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := startIdleRun(t, nil)
			r.clock.move(tc.shortWall, tc.shortMono)
			r.requireNotIdle("short of d by both clocks")
			r.clock.move(tc.lastWall, tc.lastMono)
			if err := r.tickIdle(); err != nil {
				t.Fatalf("Run returned %s, want nil", runResult(err))
			}
			r.requireIdleLine()
		})
	}
}

// TestRunIdleLatched: §11.3, "確認の失敗と idle". After the claim, before
// the stop, the exec upstream latches a failed owner check (Err keeps it):
// the failed check wins (§4.4, 2), with its fixed line once, PhaseRuntime
// (exit code 3). If the stop cannot confirm the end as well, PhaseCleanup
// (exit code 4) wins over both.
func TestRunIdleLatched(t *testing.T) {
	t.Parallel()
	latch := func(u *fakeUpstream) {
		u.exit(&upstream.OwnerError{Reason: upstream.OwnerChanged, Port: 1})
	}
	t.Run("latched", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, func(r *idleRun) { r.up.beforeStop = latch })
		r.clock.move(idleTestTimeout, idleTestTimeout)
		err := r.tickIdle()
		requirePhase(t, err, PhaseRuntime)
		if !errors.Is(err, upstream.ErrNotVerified) {
			t.Errorf("Run returned %s, want the failed owner check", runResult(err))
		}
		r.requireIdleLine()
		if n := strings.Count(r.text.String(), `level=ERROR msg="`+msgStoppedNotVerified+`"`+"\n"); n != 1 {
			t.Errorf("the text log has the fixed line of the failed check %d times, want once", n)
		}
	})
	t.Run("left", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, func(r *idleRun) {
			r.up.beforeStop = latch
			r.up.stopResult = errTestLeft
		})
		r.clock.move(idleTestTimeout, idleTestTimeout)
		err := r.tickIdle()
		requirePhase(t, err, PhaseCleanup)
		if !errors.Is(err, upstream.ErrLeftBehind) || !errors.Is(err, upstream.ErrNotVerified) {
			t.Errorf("Run returned %s, want an error that wraps ErrLeftBehind and ErrNotVerified", runResult(err))
		}
		if left, ok := r.record(msgLeftBehind); !ok || left["level"] != "ERROR" {
			t.Errorf("the log has no ERROR record %q: %v", msgLeftBehind, left)
		}
	})
	t.Run("not confirmed", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, func(r *idleRun) { r.up.stopResult = errTestLeft })
		r.clock.move(idleTestTimeout, idleTestTimeout)
		err := r.tickIdle()
		requirePhase(t, err, PhaseCleanup)
		if !errors.Is(err, upstream.ErrLeftBehind) || errors.Is(err, upstream.ErrNotVerified) {
			t.Errorf("Run returned %s, want an error that wraps ErrLeftBehind only", runResult(err))
		}
		r.requireIdleLine()
	})
	t.Run("exited", func(t *testing.T) {
		// After the claim the upstream exits on its own (not a failed
		// check): still the idle end (§4.4, 3).
		t.Parallel()
		r := startIdleRun(t, func(r *idleRun) {
			r.up.beforeStop = func(u *fakeUpstream) { u.exit(&upstream.ExitError{Code: 3}) }
		})
		r.clock.move(idleTestTimeout, idleTestTimeout)
		if err := r.tickIdle(); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		r.requireIdleLine()
	})
}

// TestRunIdlePriority: §4.4, 1 (§15.1). Something else happens right before
// the tick that claims the idle end, so that when Run wakes up both are
// there, whichever select picks: the end is that of the other one, and there
// is no idle line.
func TestRunIdlePriority(t *testing.T) {
	t.Parallel()
	t.Run("cancel", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, nil)
		r.clock.move(idleTestTimeout, idleTestTimeout)
		r.clock.onNextRead(func() { r.cancelRun() })
		if err := r.tickIdle(); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		if _, ok := r.record("stopping the hub"); !ok {
			t.Error("the log has no line of a stop by the caller")
		}
		r.requireNoIdleLine()
	})
	t.Run("exit", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, nil)
		r.clock.move(idleTestTimeout, idleTestTimeout)
		r.clock.onNextRead(func() { r.up.exit(&upstream.ExitError{Code: 3}) })
		err := r.tickIdle()
		requirePhase(t, err, PhaseRuntime)
		var exitErr *upstream.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Errorf("Run returned %s, want the exit of the upstream", runResult(err))
		}
		r.requireNoIdleLine()
	})
	t.Run("latch", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, nil)
		r.clock.move(idleTestTimeout, idleTestTimeout)
		r.clock.onNextRead(func() { r.up.exit(&upstream.OwnerError{Reason: upstream.OwnerChanged, Port: 1}) })
		err := r.tickIdle()
		requirePhase(t, err, PhaseRuntime)
		if !errors.Is(err, upstream.ErrNotVerified) {
			t.Errorf("Run returned %s, want the failed owner check", runResult(err))
		}
		if n := strings.Count(r.text.String(), msgStoppedNotVerified); n != 1 {
			t.Errorf("the text log has %q %d times, want once", msgStoppedNotVerified, n)
		}
		r.requireNoIdleLine()
	})
}

// TestDecideEnd: §4.4, 1, on what Run saw when it woke up, given directly:
// woken on the idle claim, every other signal that is also seen wins.
func TestDecideEnd(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		w    wake
		want endKind
	}{
		{"idle", wake{onIdle: true}, endIdle},
		{"idle and canceled", wake{onIdle: true, canceled: true}, endCanceled},
		{"idle and check seen", wake{onIdle: true, checkSeen: true}, endCheckFailed},
		{"idle and upstream gone", wake{onIdle: true, upstreamGone: true}, endUpstreamGone},
		{"idle, check seen and gone", wake{onIdle: true, checkSeen: true, upstreamGone: true}, endCheckFailed},
		{"idle and everything", wake{onIdle: true, canceled: true, checkSeen: true, upstreamGone: true}, endCanceled},
		{"on check and canceled", wake{onCheck: true, canceled: true}, endCheckFailed},
		{"canceled and check seen", wake{canceled: true, checkSeen: true}, endCanceled},
		{"gone", wake{upstreamGone: true}, endUpstreamGone},
		{"serve", wake{}, endServe},
	} {
		if got := decideEnd(tc.w); got != tc.want {
			t.Errorf("%s: decideEnd = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestRunIdleWakeThenCancel: a cancellation that comes after Run has woken
// up (here, right after it took what it saw, while it would join the watch)
// does not change the end: an exit of the upstream stays exit code 3, and
// the idle end stays the idle end.
func TestRunIdleWakeThenCancel(t *testing.T) {
	t.Parallel()
	cancelAfterWake := func(r *idleRun) { r.hooks.afterWake = func() { r.cancelRun() } }
	t.Run("exit", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, cancelAfterWake)
		r.up.exit(&upstream.ExitError{Code: 3})
		err := r.run.wait(t)
		requirePhase(t, err, PhaseRuntime)
		var exitErr *upstream.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != 3 {
			t.Errorf("Run returned %s, want the exit of the upstream", runResult(err))
		}
	})
	t.Run("idle", func(t *testing.T) {
		t.Parallel()
		r := startIdleRun(t, cancelAfterWake)
		r.clock.move(idleTestTimeout, idleTestTimeout)
		if err := r.tickIdle(); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		r.requireIdleLine()
		if _, ok := r.record("stopping the hub"); ok {
			t.Error("the log has the line of a stop by the caller")
		}
	})
}

// TestRunIdleLostClaim: the upstream exits right when the watch claims the
// idle end, and the exit wins. While the upstream is being stopped (the fake
// Stop is held by a gate), a request gets what it got before M3: 503
// upstream_exited, not shutting_down (which the relay would not answer by
// starting a hub again), and health says upstream_exited.
func TestRunIdleLostClaim(t *testing.T) {
	t.Parallel()
	inStop, gate := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	r := startIdleRun(t, func(r *idleRun) {
		r.up.beforeStop = func(u *fakeUpstream) {
			// Only the stop after the exit is held: a stop on a failed
			// start (before ready, before the cleanup below is registered)
			// goes through.
			if !isDone(u.Done()) {
				return
			}
			close(inStop)
			<-gate
		}
	})
	// Also when a check below fails the test: Run is not left in Stop.
	t.Cleanup(release)
	r.clock.move(idleTestTimeout, idleTestTimeout)
	// Read under the Server's lock, after the checks of the claim: the
	// claim goes through, and the upstream has exited when Run wakes up.
	r.clock.onNextRead(func() { r.up.exit(&upstream.ExitError{Code: 3}) })
	r.sendTick()
	select {
	case <-inStop:
	case <-time.After(testTimeout):
		release()
		r.abandon(r.run, "Run did not stop the upstream in time")
	}
	status, code := postHub(t, r.opts.SocketPath)
	var health Health
	healthStatus := getJSON(t, unixClient(t, r.opts.SocketPath, nil), HealthPath, &health)
	release()
	if status != http.StatusServiceUnavailable || code != CodeUpstreamExited {
		t.Errorf("POST /mcp while the upstream is stopped: status %d, X-Relay-Error %q; want 503 and %q", status, code, CodeUpstreamExited)
	}
	if healthStatus != http.StatusServiceUnavailable || health.Status != HealthUpstreamExited {
		t.Errorf("health while the upstream is stopped: %d %q, want 503 %q", healthStatus, health.Status, HealthUpstreamExited)
	}
	err := r.run.wait(t)
	requirePhase(t, err, PhaseRuntime)
	r.requireNoIdleLine()
}

// TestStopIdleServerMark: §4.4, 2 with only the Server's mark of a failed
// check (the upstream's Err is that of a normal stop): the failed check
// wins, PhaseRuntime with its fixed line once. The mark is set inside the
// stop, right after the upstream's Stop returned, so that it is seen only
// late; stopIdle is called directly to fix that order (through Run, a
// transport's dial that began earlier could set it at any moment).
func TestStopIdleServerMark(t *testing.T) {
	t.Parallel()
	logs, text := &logBuffer{}, &logBuffer{}
	log := runLogger(logs, text)
	up := newFakeUpstream(t)
	srv := NewServer(ServerOptions{Upstream: up.URL(), UpstreamPath: "/mcp", UpstreamDone: up.Done(), Logger: log})
	l, err := ListenUnix(testSocketPath(t))
	if err != nil {
		t.Fatal(err)
	}
	err = stopIdle(log, srv, l, up, nil, idleTestTimeout, func() error {
		err := up.Stop(context.Background())
		srv.notVerified()
		return err
	})
	requirePhase(t, err, PhaseRuntime)
	if !errors.Is(err, upstream.ErrNotVerified) {
		t.Errorf("stopIdle returned %s, want the failed owner check", runResult(err))
	}
	if up.Err() != nil {
		t.Errorf("the fake upstream's Err is %v, want nil (a normal stop)", up.Err())
	}
	if n := strings.Count(text.String(), `level=ERROR msg="`+msgStoppedNotVerified+`"`+"\n"); n != 1 {
		t.Errorf("the text log has the fixed line of the failed check %d times, want once", n)
	}
}

// TestRunIdleExec: the idle end with a real exec upstream (hub-test-child):
// it is gone when Run returns nil, and so is the socket.
func TestRunIdleExec(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig+"\n[lifecycle]\nidle_timeout = \"1m\"\n")
	h.withoutOp()
	clock, tick := newTestClock(), make(chan time.Time)
	h.opts.Clock, h.opts.IdleTick = clock.now, tick
	run := h.startReady()
	pid := h.upstreamPID()

	clock.move(idleTestTimeout, idleTestTimeout)
	select {
	case tick <- time.Time{}:
	case <-time.After(testTimeout):
		h.abandon(run, "the idle watch did not take a tick in time")
	}
	if err := run.wait(t); err != nil {
		t.Fatalf("Run returned %s, want nil", runResult(err))
	}
	requireGone(t, "the upstream", pid)
	requireNoSocket(t, h.opts.SocketPath)
	if rec, ok := h.record(wantIdleMsg); !ok || rec["level"] != "INFO" {
		t.Errorf("the log has no INFO record %q: %v", wantIdleMsg, rec)
	}
}

// TestRunIdleExecLatch: §11.3 with the real exec upstream. After the claim,
// the child closes its listener and a dial fails the owner check before the
// stop: the latch wins (exit code 3), with the fixed line once. In the other
// order, a dial after the stop (which came while Done was open and no
// failure had latched) does not latch: the idle end, nil.
func TestRunIdleExecLatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		dialFirst bool
	}{
		{"dial first", true},
		{"stop first", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gate := filepath.Join(t.TempDir(), "close")
			h := newRunEnv(t, ownerConfig(gate)+"\n[lifecycle]\nidle_timeout = \"1m\"\n")
			h.withoutOp()
			clock, tick := newTestClock(), make(chan time.Time)
			h.opts.Clock, h.opts.IdleTick = clock.now, tick
			var dialErr error
			h.hooks.startExec = func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
				up, err := upstream.StartExec(ctx, s, o)
				if err != nil {
					return nil, err
				}
				return orderedStop{Upstream: up, dialFirst: tc.dialFirst, closed: func() error { return closeChild(h, gate) }, dialErr: &dialErr}, nil
			}
			run := h.startReady()
			pid := h.upstreamPID()

			clock.move(idleTestTimeout, idleTestTimeout)
			select {
			case tick <- time.Time{}:
			case <-time.After(testTimeout):
				h.abandon(run, "the idle watch did not take a tick in time")
			}
			err := run.wait(t)
			if tc.dialFirst {
				if !errors.Is(dialErr, upstream.ErrNotVerified) {
					t.Fatalf("the dial before the stop returned %v, want a failed owner check", dialErr)
				}
				h.requireStoppedNotVerified(err, "before_dial")
			} else {
				// The child is gone: the dial fails, but not on the check.
				if dialErr == nil || errors.Is(dialErr, upstream.ErrNotVerified) {
					t.Errorf("the dial after the stop returned %v, want a failure other than a failed owner check", dialErr)
				}
				if err != nil {
					t.Errorf("Run returned %s, want nil", runResult(err))
				}
				if _, ok := h.record(msgStoppedNotVerified); ok {
					t.Errorf("the log has %q", msgStoppedNotVerified)
				}
			}
			if rec, ok := h.record(wantIdleMsg); !ok || rec["level"] != "INFO" {
				t.Errorf("the log has no INFO record %q: %v", wantIdleMsg, rec)
			}
			requireGone(t, "the upstream", pid)
			requireNoSocket(t, h.opts.SocketPath)
			h.requireNoLeak(err, rawHeader)
		})
	}
}

// closeChild makes hub-test-child close its listener (the gate) and waits
// for its line that says so, looking at the log every 10ms; real time only
// bounds the failure. It runs in Run's goroutine: it returns an error
// instead of failing the test.
func closeChild(h *runEnv, gate string) error {
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		return err
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	limit := time.After(testTimeout)
	for {
		for _, rec := range h.attemptRecords() {
			if line, ok := rec["line"].(string); ok && rec["msg"] == msgUpstreamOutput && strings.Contains(line, "hub-test-child: closed") {
				return nil
			}
		}
		select {
		case <-tick.C:
		case <-limit:
			return errors.New("hub-test-child did not close its listener in time")
		}
	}
}

// orderedStop is a real exec upstream whose Stop puts a dial of its own
// before the real Stop (dialFirst) or after it, once the child has closed
// its listener. It keeps the result of that dial.
type orderedStop struct {
	upstream.Upstream
	dialFirst bool
	closed    func() error
	dialErr   *error
}

func (u orderedStop) dial() {
	conn, err := u.Dial(context.Background())
	if conn != nil {
		_ = conn.Close()
	}
	*u.dialErr = err
}

func (u orderedStop) Stop(ctx context.Context) error {
	if err := u.closed(); err != nil {
		return errors.Join(err, u.Upstream.Stop(ctx))
	}
	if u.dialFirst {
		u.dial()
	}
	err := u.Upstream.Stop(ctx)
	if !u.dialFirst {
		u.dial()
	}
	return err
}

// TestRunIdleDefault: without Clock and IdleTick, the watch uses time.Now and
// a ticker of idleInterval; a hub with a short idle_timeout ends by itself.
// Real time bounds only the failure (Run did not end in time).
func TestRunIdleDefault(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, strings.Replace(idleConfig, `"1m"`, `"50ms"`, 1))
	h.withoutOp()
	up := newFakeUpstream(t)
	h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
		return up, nil
	}
	// runOnce, not startReady: Run may end before the test sees it ready.
	if err := h.runOnce(context.Background()); err != nil {
		t.Fatalf("Run returned %s, want nil", runResult(err))
	}
	if rec, ok := h.record(wantIdleMsg); !ok || rec["level"] != "INFO" {
		t.Errorf("the log has no INFO record %q: %v", wantIdleMsg, rec)
	}
	if n := up.stopCount(); n != 1 {
		t.Errorf("Stop was called %d times, want once", n)
	}
}
