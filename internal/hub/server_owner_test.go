package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"
	"testing"
)

// Tests of the Server's side of the owner check of the upstream's port
// (docs/dev/design/m2-owner-check/ §5.1, §5.4, §6.3): ServerOptions.Dial, the
// 502 upstream_not_verified, and what the Server does after a dial failed the
// check. The check itself is in the upstream package; here Dial is a fake.

// checkedDial is a ServerOptions.Dial that dials the test upstream until fail
// is set, and from then on fails every call with ErrUpstreamNotVerified, as
// the Dial that Run gives the Server does after the upstream's check latched.
type checkedDial struct {
	addr  string
	fail  atomic.Bool
	calls atomic.Int64
}

func (d *checkedDial) dial(ctx context.Context) (net.Conn, error) {
	d.calls.Add(1)
	if d.fail.Load() {
		return nil, fmt.Errorf("%w: the check of the test failed", ErrUpstreamNotVerified)
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.addr)
}

// specNotVerifiedMessage is the message of the 502 upstream_not_verified as
// docs/dev/design/m2-owner-check/ §5.4 fixes it. Written out here, not taken
// from the product's constant, so that a change of that constant fails.
const specNotVerifiedMessage = "the hub could not verify that the upstream's port is held by the upstream"

// requireNotVerified fails unless r is the hub's 502 upstream_not_verified.
func requireNotVerified(t testing.TB, what string, r reply) {
	t.Helper()
	if r.Status != http.StatusBadGateway || r.relayError(t) != "upstream_not_verified" {
		t.Errorf("%s: status %d, X-Relay-Error %q; want 502 and %q", what, r.Status, r.Header.Get(RelayErrorHeader), "upstream_not_verified")
	}
	var body errorBody
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil || body.Error.Message != specNotVerifiedMessage {
		t.Errorf("%s: the body has the message %q (error %v), want %q", what, body.Error.Message, err, specNotVerifiedMessage)
	}
}

// TestUpstreamNotVerifiedDial: a request whose dial fails the check gets 502
// upstream_not_verified, nothing reaches the upstream's port, and the failure
// is logged with its fixed reason. The next request is refused on entry,
// without a dial.
func TestUpstreamNotVerifiedDial(t *testing.T) {
	up := startUpstream(t, nil)
	d := &checkedDial{addr: up.URL.Host}
	d.fail.Store(true)
	var injected atomic.Int64
	h := startHub(t, up.URL, func(o *ServerOptions) {
		o.Dial = d.dial
		o.Inject = func(h http.Header) { injected.Add(1); defaultInject(h) }
	})

	requireNotVerified(t, "the request whose dial failed", h.post(t, callEchoBody))
	if n := injected.Load(); n != 1 {
		t.Fatalf("Inject was called %d times, want 1: the request did not get to the dial", n)
	}
	requireFailureLogged(t, h, "WARN", CodeUpstreamNotVerified, reasonNotVerified)
	eventually(t, "the hub's handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	last, _ := h.Server.Activity()
	if last.IsZero() {
		t.Error("Activity() did not count the request that got past the checks on entry")
	}

	for _, method := range []string{"POST", "GET", "DELETE"} {
		requireNotVerified(t, method+" after the failed check", h.raw(t, rawRequest(method, "/mcp", callEchoBody, "Content-Type: application/json")))
	}
	if n := d.calls.Load(); n != 1 {
		t.Errorf("Dial was called %d times, want 1: the requests after the failed check were not refused on entry", n)
	}
	if n := injected.Load(); n != 1 {
		t.Errorf("Inject was called %d times, want 1", n)
	}
	if n := up.acceptsAfterProbe(t); n != 0 {
		t.Errorf("the hub opened %d connections to the upstream's port, want 0", n)
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0", n)
	}
	if again, _ := h.Server.Activity(); !again.Equal(last) {
		t.Error("Activity() counted a request that was refused on entry")
	}
	// Health does not know the check (§6.3): ok until the upstream exits.
	if status, health := h.health(t); status != http.StatusOK || health.Status != HealthOK {
		t.Errorf("health: %d %q, want 200 ok", status, health.Status)
	}
}

// TestUpstreamNotVerifiedIdle: the check fails while a connection to the
// upstream is idle in the hub's Transport, in a dial whose error no request
// sees (a dial the Transport started for a request that an idle connection
// then took over; net/http drops its error). A request after that must not
// reuse the idle connection, though that connection was verified when it was
// opened: the Server closes it, and refuses the request on entry with 502
// upstream_not_verified, without a dial (spec §10 D55: no forwarding after
// a failed check). Once the upstream has exited, the answer is 503
// upstream_exited as before.
//
// For a connection in the idle pool, the test posts until one is kept, as
// TestUpstreamDoneIdle does (see there).
func TestUpstreamNotVerifiedIdle(t *testing.T) {
	up := startUpstream(t, nil)
	d := &checkedDial{addr: up.URL.Host}
	done := make(chan struct{})
	var injected atomic.Int64
	trace := &idleTrace{}
	h := startHubWith(t, up.URL, func(o *ServerOptions) {
		o.Dial = d.dial
		o.UpstreamDone = done
		o.Inject = func(h http.Header) { injected.Add(1); defaultInject(h) }
	}, traceIdle(trace))

	posts := 0
	for {
		posts++
		echo(t, h.post(t, callEchoBody))
		eventually(t, "the hub's handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
		calls := trace.calls()
		if len(calls) == 1 && calls[0] == nil {
			break
		}
		if len(calls) != 0 {
			t.Fatalf("PutIdleConn reported %v, want one call with nil", calls)
		}
		if posts == idleAttempts {
			t.Fatalf("net/http's Transport did not keep the connection to the upstream after any of %d requests", posts)
		}
		t.Logf("net/http's Transport did not keep the connection to the upstream after request %d; posting again", posts)
	}
	if n := d.calls.Load(); n != int64(posts) {
		t.Fatalf("Dial was called %d times, want %d", n, posts)
	}
	eventually(t, "the connections that were not kept to be closed", func() bool { return up.closed.Load() == int64(posts-1) })
	last, _ := h.Server.Activity()

	// A dial of the Transport fails the check while the connection is idle.
	d.fail.Store(true)
	if _, err := h.Server.transport.DialContext(context.Background(), "tcp", up.URL.Host); !errors.Is(err, ErrUpstreamNotVerified) {
		t.Fatalf("the Transport's dial returned %v, want an error that wraps ErrUpstreamNotVerified", err)
	}
	eventually(t, "the hub to close its idle connection to the upstream", func() bool { return up.closed.Load() == int64(posts) })

	for _, method := range []string{"POST", "GET", "DELETE"} {
		requireNotVerified(t, method+" after the failed check", h.raw(t, rawRequest(method, "/mcp", callEchoBody, "Content-Type: application/json")))
	}
	if n := d.calls.Load(); n != int64(posts)+1 {
		t.Errorf("Dial was called %d times, want %d: a request after the failed check was not refused on entry", n, posts+1)
	}
	if n := injected.Load(); n != int64(posts) {
		t.Errorf("Inject was called %d times, want %d (only the requests before the failed check)", n, posts)
	}
	if n := len(up.requests()); n != posts {
		t.Errorf("%d requests reached the upstream, want %d", n, posts)
	}
	if n := up.acceptsAfterProbe(t); n != int64(posts) {
		t.Errorf("the hub opened %d connections in total, want %d", n, posts)
	}
	if again, _ := h.Server.Activity(); !again.Equal(last) {
		t.Error("Activity() counted a request that was refused on entry")
	}
	if status, health := h.health(t); status != http.StatusOK || health.Status != HealthOK {
		t.Errorf("health before the upstream exited: %d %q, want 200 ok", status, health.Status)
	}

	// The upstream has exited: 503 upstream_exited, as before.
	close(done)
	r := h.post(t, callEchoBody)
	if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeUpstreamExited {
		t.Errorf("after the exit: status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamExited)
	}
	if status, health := h.health(t); status != http.StatusServiceUnavailable || health.Status != HealthUpstreamExited {
		t.Errorf("health after the exit: %d %q, want 503 upstream_exited", status, health.Status)
	}
}

// TestNotVerifiedRetry: net/http's Transport sends a request without
// a body once more, on a new connection, when the connection it reused broke
// after the request was written: a GET, and any method with an
// Idempotency-Key header, which [inject.headers] can set. When the dial of
// that second attempt fails the check, the first attempt has already
// reached the upstream (on a connection that passed the check). The answer
// must then not be 502 upstream_not_verified, which says that the request
// reached nobody (docs/dev/design/m2-owner-check/ §5.4), but 502
// upstream_unreachable, as for a connection that broke before the response.
// The failed check still stops the forwarding: the next request is refused
// on entry.
//
// The names are short: the socket is in t.TempDir(), which contains them, and
// macOS allows 103 bytes for its path.
func TestNotVerifiedRetry(t *testing.T) {
	for _, tc := range []struct {
		name, method string
		inject       string // a header to inject besides defaultInject's
	}{
		{name: "idem", method: http.MethodDelete, inject: "Idempotency-Key"},
		{name: "xidem", method: http.MethodDelete, inject: "X-Idempotency-Key"},
		{name: "get", method: http.MethodGet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &checkedDial{}
			up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":3,"result":{}}`)
					return
				}
				// The request has arrived. From now on the check fails, and
				// the connection breaks before the response.
				d.fail.Store(true)
				conn, _, err := http.NewResponseController(w).Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}))
			d.addr = up.URL.Host // before the hub starts: nothing dials yet
			trace := &idleTrace{}
			h := startHubWith(t, up.URL, func(o *ServerOptions) {
				o.Dial = d.dial
				o.Inject = func(h http.Header) {
					defaultInject(h)
					if tc.inject != "" {
						h.Set(tc.inject, "key-1")
					}
				}
			}, traceIdle(trace))

			posts := 0
			for {
				posts++
				if r := h.post(t, callEchoBody); r.Status != http.StatusOK {
					t.Fatalf("post %d: status %d, want 200", posts, r.Status)
				}
				eventually(t, "the hub's handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
				calls := trace.calls()
				if len(calls) == 1 && calls[0] == nil {
					break
				}
				if len(calls) != 0 {
					t.Fatalf("PutIdleConn reported %v, want one call with nil", calls)
				}
				if posts == idleAttempts {
					t.Fatalf("net/http's Transport did not keep the connection to the upstream after any of %d requests", posts)
				}
			}

			r := h.raw(t, rawRequest(tc.method, "/mcp", "", "Mcp-Session-Id: session-1"))
			got := up.requests()
			if n := len(got); n != posts+1 || got[n-1].Method != tc.method {
				t.Fatalf("the upstream got %d requests, want %d with the %s last", n, posts+1, tc.method)
			}
			if n := d.calls.Load(); n != int64(posts)+1 {
				t.Fatalf("Dial was called %d times, want %d: the Transport did not send the %s again", n, posts+1, tc.method)
			}
			if r.Status != http.StatusBadGateway || r.relayError(t) != CodeUpstreamUnreachable {
				t.Errorf("the %s that reached the upstream: status %d, X-Relay-Error %q; want 502 and %q", tc.method, r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamUnreachable)
			}
			requireFailureLogged(t, h, "WARN", CodeUpstreamUnreachable, reasonClosedBeforeAnswer)

			// The failed check stopped the forwarding.
			requireNotVerified(t, "the request after the failed check", h.post(t, callEchoBody))
			if n := d.calls.Load(); n != int64(posts)+1 {
				t.Errorf("Dial was called %d times, want %d: the request after the failed check was not refused on entry", n, posts+1)
			}
		})
	}
}

// TestUpstreamDialOther: an error of Dial that is not the failed check is
// sorted as before (here: the connection was refused), and does not stop the
// Server. The fake Dial returns the error itself, so that no port has to
// stay free.
func TestUpstreamDialOther(t *testing.T) {
	up := startUpstream(t, nil)
	var calls atomic.Int64
	refused := func(context.Context) (net.Conn, error) {
		calls.Add(1)
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	h := startHub(t, up.URL, func(o *ServerOptions) { o.Dial = refused })

	// The Server's Upstream listens; Dial is what the Server uses.
	for i := 1; i <= 2; i++ {
		r := h.post(t, callEchoBody)
		if r.Status != http.StatusBadGateway || r.relayError(t) != CodeUpstreamUnreachable {
			t.Errorf("request %d: status %d, X-Relay-Error %q; want 502 and %q", i, r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamUnreachable)
		}
	}
	requireFailureLogged(t, h, "WARN", CodeUpstreamUnreachable, reasonConnectionRefused)
	// Another failure does not stop the forwarding: both requests dialed.
	if n := calls.Load(); n != 2 {
		t.Errorf("Dial was called %d times, want 2", n)
	}
	if n := up.acceptsAfterProbe(t); n != 0 {
		t.Errorf("the hub opened %d connections to its Upstream, want 0 (Dial is used)", n)
	}
}
