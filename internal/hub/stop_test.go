package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Tests of POST /_relay/stop (docs/dev/design/m3-lifecycle/ §6.1, §11.2 for
// P10). The order of a request and the state of the Server is fixed by
// setting that state first, or by a RequestStop that holds until the test
// releases it; no test waits for time to pass.

// stopTestKey is the hub's key in these tests.
const stopTestKey = "ab12cd34ef567890"

// stopBody is the body of a stop request with key.
func stopBody(key string) string { return `{"key":"` + key + `"}` }

// stopHub is a Server with a RequestStop that counts its calls (and does
// nothing else), and an Inject that counts its calls.
type stopHub struct {
	*testHub
	up       *testUpstream
	calls    atomic.Int32
	injected atomic.Int32
}

// startStopHub starts a stopHub. modify may change the options and prepare
// the Server before it serves (after the test's RequestStop is set; it may
// take it away, or wrap it).
func startStopHub(t *testing.T, modify func(o *ServerOptions), prepare func(s *Server)) *stopHub {
	t.Helper()
	h := &stopHub{up: startUpstream(t, nil)}
	h.testHub = startHubWith(t, h.up.URL, func(o *ServerOptions) {
		o.Health.Key = stopTestKey
		o.Inject = func(hdr http.Header) {
			h.injected.Add(1)
			defaultInject(hdr)
		}
		if modify != nil {
			modify(o)
		}
	}, func(s *Server) {
		s.requestStop = func() {
			h.calls.Add(1)
		}
		if prepare != nil {
			prepare(s)
		}
	})
	return h
}

// stop sends a stop request with body on a new connection.
func (h *stopHub) stop(t *testing.T, body string, headers ...string) reply {
	t.Helper()
	return h.raw(t, rawRequest("POST", StopPath, body, append([]string{"Content-Type: application/json"}, headers...)...))
}

// requireAccepted checks a 202 with the answer of the hub of pid.
func requireAccepted(t *testing.T, what string, r reply, pid int) {
	t.Helper()
	if r.Status != http.StatusAccepted || r.Header.Get(RelayErrorHeader) != "" {
		t.Fatalf("%s: status %d, X-Relay-Error %q, body %q; want 202", what, r.Status, r.Header.Get(RelayErrorHeader), r.Body)
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("%s: Content-Type %q, want application/json", what, got)
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(r.Body), &answer); err != nil {
		t.Fatalf("%s: the body is not JSON: %v", what, err)
	}
	if want := map[string]any{"status": "stopping", "pid": float64(pid)}; len(answer) != 2 || answer["status"] != want["status"] || answer["pid"] != want["pid"] {
		t.Errorf("%s: the body is %v, want %v", what, answer, want)
	}
	// Whether the 202 closes the connection is not looked at: once Run
	// shuts the HTTP server down, net/http closes every connection after
	// its answer.
}

// requireRefused checks a refusal of the hub with status and code.
func requireRefused(t *testing.T, what string, r reply, status int, code string) {
	t.Helper()
	if r.Status != status || r.relayError(t) != code {
		t.Errorf("%s: status %d, X-Relay-Error %q; want %d and %q", what, r.Status, r.Header.Get(RelayErrorHeader), status, code)
	}
}

// requireUntouched checks that nothing of the stop requests reached the
// upstream or Inject, and that none of them counted as a request.
func (h *stopHub) requireUntouched(t *testing.T) {
	t.Helper()
	if n := h.up.acceptsAfterProbe(t); n != 0 {
		t.Errorf("the hub opened %d connections to the upstream, want 0", n)
	}
	if n := h.injected.Load(); n != 0 {
		t.Errorf("Inject was called %d times, want 0", n)
	}
	if last, inFlight := h.Server.Activity(); !last.IsZero() || inFlight != 0 {
		t.Errorf("Activity() = %v, %d; want no request counted", last, inFlight)
	}
}

// TestStopRefused: the refusals of §6.1, each with the hub's error form and
// a fixed message. None of them calls RequestStop or reaches the upstream,
// and neither the answers nor the log have a byte of the requests (each
// carries a dummy token; readReply and startHub's cleanup look for it) or
// the text of a JSON error.
func TestStopRefused(t *testing.T) {
	t.Parallel()
	h := startStopHub(t, nil, nil)
	marker := dummyTokenPrefix + "STOP"

	t.Run("method", func(t *testing.T) {
		for _, method := range []string{"GET", "PUT", "DELETE", "PATCH", "OPTIONS", "HEAD"} {
			for _, body := range []string{"", stopBody(marker)} {
				r := h.raw(t, rawRequest(method, StopPath, body))
				if r.Status != http.StatusMethodNotAllowed || r.Header.Get(RelayErrorHeader) != CodeMethodNotAllowed {
					t.Errorf("%s %s (body %d bytes): status %d, X-Relay-Error %q; want 405 and %q",
						method, StopPath, len(body), r.Status, r.Header.Get(RelayErrorHeader), CodeMethodNotAllowed)
				}
				if method != "HEAD" {
					r.relayError(t)
				}
				if got := r.Header.Get("Allow"); got != "POST" {
					t.Errorf("%s %s: Allow %q, want POST", method, StopPath, got)
				}
				// D67: a refusal before the body is read closes the
				// connection when there is a body, and only then.
				if r.Close != (body != "") {
					t.Errorf("%s %s (body %d bytes): Connection: close is %v", method, StopPath, len(body), r.Close)
				}
			}
		}
	})

	t.Run("size", func(t *testing.T) {
		// The body is never sent: the answer comes without it.
		r := h.raw(t, rawRequest("POST", StopPath, "", "Content-Length: 4096"))
		requireRefused(t, "an announced body over the limit", r, http.StatusRequestEntityTooLarge, CodeRequestTooLarge)
		if !r.Close {
			t.Error("the 413 of an announced length keeps the connection")
		}
		// Exactly the limit is read and decoded (here: the wrong key); one
		// byte more is too large, announced or chunked.
		padded := stopBody(marker) + strings.Repeat(" ", maxStopBody-len(stopBody(marker)))
		requireRefused(t, "a body of the limit", h.stop(t, padded), http.StatusConflict, CodeKeyMismatch)
		r = h.stop(t, padded+" ")
		requireRefused(t, "a body over the limit", r, http.StatusRequestEntityTooLarge, CodeRequestTooLarge)
		if !r.Close {
			t.Error("the 413 keeps the connection")
		}
		r = h.raw(t, rawRequest("POST", StopPath, "", "Transfer-Encoding: chunked")+chunk(padded+" ")+"0\r\n\r\n")
		requireRefused(t, "a chunked body over the limit", r, http.StatusRequestEntityTooLarge, CodeRequestTooLarge)
		if !r.Close {
			t.Error("the 413 of a chunked body keeps the connection")
		}
		// The same body of the limit, chunked, is read as a whole.
		r = h.raw(t, rawRequest("POST", StopPath, "", "Transfer-Encoding: chunked")+chunk(padded)+"0\r\n\r\n")
		requireRefused(t, "a chunked body of the limit", r, http.StatusConflict, CodeKeyMismatch)
	})

	t.Run("unreadable", func(t *testing.T) {
		// A chunked body whose second chunk size is not a number: reading the
		// body fails (not for its size), which is a 400 of its own message.
		r := h.raw(t, rawRequest("POST", StopPath, "", "Content-Type: application/json", "Transfer-Encoding: chunked")+chunk(`{"key`)+"zz\r\n")
		requireRefused(t, "a body that cannot be read", r, http.StatusBadRequest, CodeBadRequest)
		if !strings.Contains(r.Body, "could not be read") {
			t.Errorf("the 400 of an unreadable body is %q, want the message of a read error", r.Body)
		}
	})

	t.Run("form", func(t *testing.T) {
		for _, body := range []string{
			"",
			"null",
			"[]",
			`"` + stopTestKey + `"`,
			"{}",
			`{"key":1}`,
			`{"key":null}`,
			`{"key":["` + stopTestKey + `"]}`,
			`{"Key":"` + stopTestKey + `"}`,
			`{"KEY":"` + stopTestKey + `"}`,
			`{"key":"` + stopTestKey + `","x":"` + marker + `"}`,
			`{"key":"` + stopTestKey + `"}{}`,
			`{"key":"` + stopTestKey + `"} x`,
			`{"key":"` + stopTestKey + `"`,
			"not json " + marker,
			`{"key":"` + marker,
			// The member twice, in every order of the right and a wrong key:
			// refused before the key is compared (no 202, no 409).
			`{"key":"` + stopTestKey + `","key":"` + stopTestKey + `"}`,
			`{"key":"` + marker + `","key":"` + stopTestKey + `"}`,
			`{"key":"` + stopTestKey + `","key":"` + marker + `"}`,
			// Not UTF-8: refused before decoding (encoding/json would read
			// the byte as U+FFFD and compare the key).
			`{"key":"` + stopTestKey + "\xff" + `"}`,
			"{\"k\xffy\":\"" + stopTestKey + `"}`,
			`{"key":"` + stopTestKey + `"}` + "\xff",
		} {
			r := h.stop(t, body)
			requireRefused(t, "the body "+strconv.Quote(strings.ReplaceAll(body, marker, "<marker>")), r, http.StatusBadRequest, CodeBadRequest)
			if strings.Contains(r.Body, "invalid character") || strings.Contains(r.Body, "unexpected") {
				t.Errorf("the 400 quotes a JSON error: %q", r.Body)
			}
		}
	})

	t.Run("logmethod", func(t *testing.T) {
		// Any token is a method that net/http takes. The debug line of a
		// request to StopPath has a fixed word for it: the method itself if
		// it is a known one, "other" otherwise; never the sender's bytes.
		const methodMarker = "XSTOPMETHODMARKER"
		r := h.raw(t, rawRequest(methodMarker, StopPath, ""))
		requireRefused(t, "a method of the sender's own", r, http.StatusMethodNotAllowed, CodeMethodNotAllowed)
		requireRefused(t, "PUT", h.raw(t, rawRequest("PUT", StopPath, "")), http.StatusMethodNotAllowed, CodeMethodNotAllowed)
		// The line is written after the answer: wait for both lines first.
		for _, want := range []string{"other", "PUT"} {
			eventually(t, "the debug line of "+want, func() bool {
				for _, record := range h.Logs.records(t) {
					if record["msg"] == "request" && record["path"] == StopPath && record["method"] == want &&
						record["status"] == float64(http.StatusMethodNotAllowed) {
						return true
					}
				}
				return false
			})
		}
		if strings.Contains(h.Logs.String(), methodMarker) {
			t.Error("the log has the method of the sender")
		}
	})

	t.Run("key", func(t *testing.T) {
		for _, key := range []string{marker, strings.ToUpper(stopTestKey), stopTestKey + " ", "", stopTestKey[:8]} {
			r := h.stop(t, stopBody(key))
			requireRefused(t, "the key "+strings.ReplaceAll(key, marker, "<marker>"), r, http.StatusConflict, CodeKeyMismatch)
		}
	})

	if n := h.calls.Load(); n != 0 {
		t.Errorf("RequestStop was called %d times, want 0", n)
	}
	h.requireUntouched(t)
	if status, health := h.health(t); status != http.StatusOK || health.Status != HealthOK {
		t.Errorf("health after the refusals: %d %q, want 200 ok", status, health.Status)
	}
	// What the log has of the stop requests: the debug lines of the requests,
	// with the code, and nothing of a JSON error.
	log := h.Logs.String()
	for _, text := range []string{"invalid character", "unexpected end", "cannot unmarshal", marker} {
		if strings.Contains(log, text) {
			t.Errorf("the log has %q", strings.ReplaceAll(text, marker, "<marker>"))
		}
	}
	eventually(t, "the debug line of a 409", func() bool {
		for _, record := range h.Logs.records(t) {
			if record["msg"] == "request" && record["path"] == StopPath && record["relay_error"] == CodeKeyMismatch {
				return true
			}
		}
		return false
	})
}

// chunk is body as one chunk of a chunked body.
func chunk(body string) string {
	return strconv.FormatInt(int64(len(body)), 16) + "\r\n" + body + "\r\n"
}

// TestStopWire: what a sender of the stop request relies on, written here as
// literals and not with the constants of this package, so that a change of a
// constant fails a test (docs/dev/design/m3-lifecycle/ §6.1, §14): the path,
// the header and code of a wrong key, the limit of 1,024 bytes, and the
// answer of 202.
func TestStopWire(t *testing.T) {
	t.Parallel()
	h := startStopHub(t, nil, nil)
	wrong := `{"key":"0000000000000000"}`
	limit := wrong + strings.Repeat(" ", 1024-len(wrong))

	r := h.raw(t, rawRequest("POST", "/_relay/stop", limit))
	if r.Status != 409 || r.Header.Get("X-Relay-Error") != "key_mismatch" {
		t.Errorf("a wrong key in 1024 bytes: status %d, X-Relay-Error %q; want 409 key_mismatch", r.Status, r.Header.Get("X-Relay-Error"))
	}
	r = h.raw(t, rawRequest("POST", "/_relay/stop", limit+" "))
	if r.Status != 413 || r.Header.Get("X-Relay-Error") != "request_too_large" {
		t.Errorf("1025 bytes: status %d, X-Relay-Error %q; want 413 request_too_large", r.Status, r.Header.Get("X-Relay-Error"))
	}
	r = h.raw(t, rawRequest("POST", "/_relay/stop", `{"key":"`+stopTestKey+`"}`))
	var answer map[string]any
	if err := json.Unmarshal([]byte(r.Body), &answer); err != nil || r.Status != 202 ||
		len(answer) != 2 || answer["status"] != "stopping" || answer["pid"] != float64(testHealth.PID) {
		t.Errorf("the key: status %d, body %q; want 202 with status stopping and pid %d", r.Status, r.Body, testHealth.PID)
	}
	if n := h.calls.Load(); n != 1 {
		t.Errorf("RequestStop was called %d times, want once", n)
	}
}

// TestStopNotServed: a hub without RequestStop, or without a key, answers
// /_relay/stop as an unknown path: 404, for every method, with the answer
// of any other unknown path, and Connection: close with a body (D67).
func TestStopNotServed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		modify  func(o *ServerOptions)
		prepare func(s *Server)
	}{
		// Short names: t.TempDir() holds them, and the socket path below it
		// must fit into 103 bytes on darwin.
		{"nostop", nil, func(s *Server) { s.requestStop = nil }},
		{"nokey", func(o *ServerOptions) { o.Health.Key = "" }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := startStopHub(t, tc.modify, tc.prepare)
			unknown := h.raw(t, rawRequest("POST", "/_relay/other", ""))
			for _, method := range []string{"POST", "GET", "PUT"} {
				for _, body := range []string{"", stopBody(stopTestKey), stopBody("")} {
					r := h.raw(t, rawRequest(method, StopPath, body, "Content-Type: application/json"))
					requireRefused(t, method+" "+StopPath, r, http.StatusNotFound, CodeNotFound)
					if r.Body != unknown.Body || r.Header.Get("Allow") != "" {
						t.Errorf("%s %s: body %q, Allow %q; want the answer to an unknown path, %q", method, StopPath, r.Body, r.Header.Get("Allow"), unknown.Body)
					}
					if r.Close != (body != "") {
						t.Errorf("%s %s (body %d bytes): Connection: close is %v", method, StopPath, len(body), r.Close)
					}
				}
			}
			// The debug lines follow the routing: this hub does not serve
			// StopPath, so its path is "unknown" (docs/dev/design/m4-github-e2e/
			// §0.7, K3). One line for /_relay/other and nine for StopPath;
			// each is written after its answer.
			eventually(t, "the ten debug lines with the path unknown", func() bool {
				n := 0
				for _, record := range h.Logs.records(t) {
					if record["msg"] == "request" && record["path"] == "unknown" && record["status"] == float64(http.StatusNotFound) {
						n++
					}
				}
				return n == 10
			})
			for _, record := range h.Logs.records(t) {
				if record["msg"] == "request" && record["path"] != "unknown" {
					t.Errorf("a request line with the path %v on a hub that does not serve %s", record["path"], StopPath)
				}
			}
			if n := h.calls.Load(); n != 0 {
				t.Errorf("RequestStop was called %d times, want 0", n)
			}
			h.requireUntouched(t)
		})
	}
}

// TestStopOnce: the first stop request with the key calls RequestStop and
// gets 202 with the hub's pid; a later one gets 202 and calls nothing. After
// it, claimIdle does not claim, however late; the Server does not stop by
// itself (that is the caller's cancel), health stays ok, and nothing was
// forwarded or counted.
func TestStopOnce(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	h := startStopHub(t, nil, func(s *Server) { s.clock = clock.now })
	ready := clock.stamp()

	requireAccepted(t, "the first request", h.stop(t, stopBody(stopTestKey)), testHealth.PID)
	if n := h.calls.Load(); n != 1 {
		t.Fatalf("RequestStop was called %d times, want once", n)
	}
	clock.move(2*idleTestTimeout, 2*idleTestTimeout)
	if h.Server.claimIdle(ready, idleTestTimeout) {
		t.Error("claimIdle = true after a stop was accepted")
	}
	requireAccepted(t, "the second request", h.stop(t, stopBody(stopTestKey)), testHealth.PID)
	// White space around the object is the same form.
	requireAccepted(t, "a third request", h.stop(t, " \n"+stopBody(stopTestKey)+"\n"), testHealth.PID)
	if n := h.calls.Load(); n != 1 {
		t.Errorf("RequestStop was called %d times, want once", n)
	}
	if status, health := h.health(t); status != http.StatusOK || health.Status != HealthOK {
		t.Errorf("health after the stop request: %d %q, want 200 ok (the caller stops the Server)", status, health.Status)
	}
	h.requireUntouched(t)
}

// TestStopSecond: a second request that comes while the first is in
// RequestStop (before Run could put the Server into the stopping state) gets
// 202 at once and calls nothing (§11.2).
func TestStopSecond(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	// The hold is set before Serve, through prepare: the handler reads
	// requestStop on another goroutine.
	h := startStopHub(t, nil, func(s *Server) {
		counted := s.requestStop
		s.requestStop = func() {
			counted()
			close(entered)
			<-release
		}
	})
	// Registered after the hub, so that it runs (LIFO) before the hub's
	// Shutdown, which waits for the held handler.
	t.Cleanup(releaseOnce)

	first := h.dial(t)
	if _, err := io.WriteString(first, rawRequest("POST", StopPath, stopBody(stopTestKey))); err != nil {
		t.Fatal(err)
	}
	waitGate(t, "the first request in RequestStop", entered)

	requireAccepted(t, "the second request", h.stop(t, stopBody(stopTestKey)), testHealth.PID)
	releaseOnce()
	requireAccepted(t, "the first request", readReply(t, bufio.NewReader(first), "POST"), testHealth.PID)
	if n := h.calls.Load(); n != 1 {
		t.Errorf("RequestStop was called %d times, want once", n)
	}
}

// TestStopDecided: once the end of the hub is decided (the Server is
// stopping by Drain or by the idle claim, a dial failed the owner check, or
// the upstream has exited), a stop request with the key gets 202 and calls
// nothing. After a failed check, health still answers ok: the decision does
// not rely on health.
func TestStopDecided(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		modify  func(o *ServerOptions)
		prepare func(t *testing.T, h *stopHub, clock *testClock)
		health  string // the status of health right before the request
	}{
		{"drain", nil, func(_ *testing.T, h *stopHub, _ *testClock) { h.Server.Drain(context.Background()) }, HealthStopping},
		{"idle claim", nil, func(t *testing.T, h *stopHub, clock *testClock) {
			ready := clock.stamp()
			clock.move(idleTestTimeout, idleTestTimeout)
			if !h.Server.claimIdle(ready, idleTestTimeout) {
				t.Fatal("claimIdle = false")
			}
		}, HealthStopping},
		{"failed check", nil, func(_ *testing.T, h *stopHub, _ *testClock) { h.Server.notVerified() }, HealthOK},
		{"upstream exited", func(o *ServerOptions) {
			done := make(chan struct{})
			close(done)
			o.UpstreamDone = done
		}, nil, HealthUpstreamExited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := newTestClock()
			h := startStopHub(t, tc.modify, func(s *Server) { s.clock = clock.now })
			if tc.prepare != nil {
				tc.prepare(t, h, clock)
			}
			if _, health := h.health(t); health.Status != tc.health {
				t.Fatalf("health before the request: %q, want %q", health.Status, tc.health)
			}
			requireAccepted(t, "the request", h.stop(t, stopBody(stopTestKey)), testHealth.PID)
			if n := h.calls.Load(); n != 0 {
				t.Errorf("RequestStop was called %d times, want 0", n)
			}
		})
	}
}

// stopRun is an idleRun whose RequestStop cancels the Run, as the cli's
// does, and counts its calls.
type stopRun struct {
	*idleRun
	calls atomic.Int32
}

// startStopRun starts Run with the key and, unless without, a RequestStop.
func startStopRun(t *testing.T, without bool, modify func(r *idleRun)) *stopRun {
	t.Helper()
	s := &stopRun{}
	s.idleRun = startIdleRun(t, func(r *idleRun) {
		r.opts.Key = stopTestKey
		if !without {
			r.opts.RequestStop = func() {
				s.calls.Add(1)
				r.cancelRun()
			}
		}
		if modify != nil {
			modify(r)
		}
	})
	return s
}

// postStop sends a stop request with the key to the Run's socket.
func (s *stopRun) postStop(t *testing.T) reply {
	t.Helper()
	h := &testHub{Sock: s.opts.SocketPath}
	return h.raw(t, rawRequest("POST", StopPath, stopBody(stopTestKey)))
}

// TestRunStop: RunOptions.RequestStop through Run. A stop request with the
// key gets 202 with the pid of this process; Run then stops as on a cancel
// (Drain, Stop, Shutdown) and returns nil. A request while the upstream is
// being stopped gets 202 and calls nothing. When the stop cannot confirm the
// end of the upstream, PhaseCleanup (exit code 4) after the 202 as well.
// Without RequestStop, 404, and Run goes on.
func TestRunStop(t *testing.T) {
	t.Parallel()
	t.Run("accepted", func(t *testing.T) {
		t.Parallel()
		inStop, gate := make(chan struct{}), make(chan struct{})
		release := sync.OnceFunc(func() { close(gate) })
		s := startStopRun(t, false, func(r *idleRun) {
			r.up.beforeStop = func(*fakeUpstream) {
				close(inStop)
				<-gate
			}
		})
		t.Cleanup(release)
		requireAccepted(t, "the stop request", s.postStop(t), os.Getpid())
		select {
		case <-inStop:
		case <-time.After(testTimeout):
			release()
			s.abandon(s.run, "Run did not stop the upstream in time")
		}
		// Drain has run: the end is decided.
		requireAccepted(t, "a request while the upstream is stopped", s.postStop(t), os.Getpid())
		release()
		if err := s.run.wait(t); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
		if n := s.calls.Load(); n != 1 {
			t.Errorf("RequestStop was called %d times, want once", n)
		}
		if n := s.up.stopCount(); n != 1 {
			t.Errorf("Stop was called %d times, want once", n)
		}
		if _, ok := s.record("stopping the hub"); !ok {
			t.Error("the log has no line of a stop by the caller")
		}
		s.requireNoIdleLine()
	})
	t.Run("left", func(t *testing.T) {
		t.Parallel()
		s := startStopRun(t, false, func(r *idleRun) { r.up.stopResult = errTestLeft })
		requireAccepted(t, "the stop request", s.postStop(t), os.Getpid())
		requirePhase(t, s.run.wait(t), PhaseCleanup)
	})
	t.Run("nostop", func(t *testing.T) {
		t.Parallel()
		s := startStopRun(t, true, nil)
		requireRefused(t, "the stop request", s.postStop(t), http.StatusNotFound, CodeNotFound)
		var health Health
		if status := getJSON(t, unixClient(t, s.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK || health.Status != HealthOK {
			t.Errorf("health after the 404: %d %q, want 200 ok", status, health.Status)
		}
		s.cancelRun()
		if err := s.run.wait(t); err != nil {
			t.Errorf("Run returned %s, want nil", runResult(err))
		}
	})
}
