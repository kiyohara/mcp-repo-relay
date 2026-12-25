package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// The paths the hub answers. Every other path is 404: the upstream may
// select tools by URL path, so forwarding arbitrary paths would bypass the
// injected tool allowlist (spec §10 D21). The relay uses the first two
// (docs/dev/design/m2-relay/ §3.4).
const (
	// MCPPath is forwarded to the upstream.
	MCPPath = "/mcp"
	// HealthPath answers GET with [Health].
	HealthPath = "/_relay/health"
	// StopPath takes POST with {"key":"<key>"} and makes the hub stop
	// (docs/dev/design/m3-lifecycle/ §6.1). Only a hub that has
	// RunOptions.RequestStop answers it; any other hub answers 404, as it
	// does an unknown path.
	StopPath = "/_relay/stop"
)

// maxStopBody is the largest body of a POST to [StopPath] that the hub reads
// (docs/dev/design/m3-lifecycle/ §6.1, §14). It is the limit of what the hub
// takes; a sender keeps its own limit on what it reads of the answer.
const maxStopBody = 1 << 10

// RelayErrorHeader marks a response that the hub produced itself, as opposed
// to one it passed on from the upstream. Its value is one of the Code*
// constants. The name is outside the "Mcp-" prefix on purpose.
const RelayErrorHeader = "X-Relay-Error"

// Values of [RelayErrorHeader] and of "code" in the error body. The relay
// reads them (docs/dev/design/m2-relay/ §7.1).
const (
	// CodeNotFound: 404, a path other than MCPPath and HealthPath.
	CodeNotFound = "not_found"
	// CodeMethodNotAllowed: 405, a method that the path does not take.
	CodeMethodNotAllowed = "method_not_allowed"
	// CodeUnsupportedEncoding: 415, a request with a Content-Encoding.
	CodeUnsupportedEncoding = "unsupported_content_encoding"
	// CodeRequestTooLarge: 413, a body larger than MaxRequestBody.
	CodeRequestTooLarge = "request_too_large"
	// CodeBadRequest: 400, the body could not be read.
	CodeBadRequest = "bad_request"
	// CodeUpstreamUnreachable: 502, the upstream did not take the request or
	// broke the connection before its response.
	CodeUpstreamUnreachable = "upstream_unreachable"
	// CodeShuttingDown: 503, the hub is stopping.
	CodeShuttingDown = "shutting_down"
	// CodeUpstreamExited: 503, the upstream has exited.
	CodeUpstreamExited = "upstream_exited"
	// CodeUpstreamNotVerified: 502, the owner check of the upstream's port
	// failed; nothing was sent to the upstream.
	CodeUpstreamNotVerified = "upstream_not_verified"
	// CodeKeyMismatch: 409, the key in the body of a POST to StopPath is not
	// the hub's key; the hub does not stop.
	CodeKeyMismatch = "key_mismatch"
)

// StopStatus is the "status" of the 202 answer to a POST to [StopPath].
const StopStatus = "stopping"

// StopAnswer is the body of the 202 answer to a POST to [StopPath]: the hub
// that accepted it, by its process id.
type StopAnswer struct {
	Status string `json:"status"` // StopStatus
	PID    int    `json:"pid"`
}

// notVerifiedMessage is the message of the 502 upstream_not_verified.
const notVerifiedMessage = "the hub could not verify that the upstream's port is held by the upstream"

// Values of [Health.Status].
const (
	// HealthOK: 200, the hub forwards.
	HealthOK = "ok"
	// HealthStopping: 503, the hub is stopping.
	HealthStopping = "stopping"
	// HealthUpstreamExited: 503, the upstream has exited.
	HealthUpstreamExited = "upstream_exited"
)

const (
	// defaultAccept is sent when the client has no Accept header. The
	// upstream answers 400 unless both media types are listed, and Go's
	// HTTP client sends no Accept header on its own.
	defaultAccept = "application/json, text/event-stream"

	// MaxRequestBody is the largest request body that the hub accepts
	// (spec §10 D51). The hub reads a body whole before it forwards it, so
	// this bounds what one request can make it hold in memory. It is a guard
	// against a broken client, not the upstream's limit: a body below it
	// reaches the upstream, which may refuse it itself.
	MaxRequestBody = 64 << 20

	readHeaderTimeout = 10 * time.Second
	dialTimeout       = 10 * time.Second
	idleConnTimeout   = 90 * time.Second
	maxIdleConns      = 32

	// drainGrace is how long a request that Drain had to cancel may take to
	// write its last bytes to the client. After that, reads and writes on
	// the client's connection fail, so that a client that has stopped
	// reading cannot keep Drain from returning.
	drainGrace = time.Second
)

// Values of the "reason" attribute in the log line of a request that could
// not be forwarded. The reason is chosen from the kind of the error, never
// from its text: the texts of net/http quote bytes that the upstream sent
// (a malformed status line, header line, Content-Length, trailer), and
// nothing the upstream can choose may get into what the hub writes itself.
const (
	reasonUpstreamExited     = "upstream_exited"        // UpstreamDone was closed; nothing was dialed
	reasonNotVerified        = "upstream_not_verified"  // the owner check of the upstream's port failed; nothing was written
	reasonShuttingDown       = "shutting_down"          // Drain canceled the request
	reasonClientGone         = "client_gone"            // the client closed its connection
	reasonConnectionRefused  = "connection_refused"     // nothing listens on the upstream's port
	reasonTimeout            = "timeout"                // connecting to the upstream took too long
	reasonConnectFailed      = "connect_failed"         // any other failure to connect
	reasonClosedBeforeAnswer = "closed_before_response" // the upstream closed the connection before a response
	reasonBadResponse        = "bad_response"           // everything else: in practice, a response that is not valid HTTP
	reasonBadRequest         = "bad_request"            // the client's request body could not be read: in practice, a broken chunked encoding; nothing was sent to the upstream
)

// withheldMessage is the only thing the hub logs about a message that
// net/http wrote to an ErrorLog.
const withheldMessage = "net/http reported an error; details withheld"

var (
	// errUpstreamExited is what the transport's dial returns once
	// UpstreamDone is closed.
	errUpstreamExited = errors.New("upstream has exited")
	// errDraining is the cancellation cause of requests that Drain cut off.
	errDraining = errors.New("hub is shutting down")
	// errUnexpectedUpgrade refuses a 101 response of the upstream.
	errUnexpectedUpgrade = errors.New("upstream answered 101 to a request without an upgrade")
)

// ErrUpstreamNotVerified is wrapped by the error of the Dial that [Run] gives
// the Server when the owner check of the upstream's port failed
// (docs/dev/design/m2-owner-check/ §5.1). The Server answers such a dial with
// 502 upstream_not_verified, and from then on forwards nothing.
var ErrUpstreamNotVerified = errors.New("the upstream's listener could not be verified")

// ServerOptions configures a [Server].
type ServerOptions struct {
	// Upstream is the base URL of the upstream (the value of
	// upstream.URL()): http://127.0.0.1:<port>, no path. Required.
	Upstream *url.URL
	// UpstreamPath is the path on the upstream that /mcp is forwarded to
	// (the config's path). It is never derived from the request. Required,
	// and starts with "/".
	UpstreamPath string
	// UpstreamDone is closed when the upstream has exited (the value of
	// upstream.Done()). From then on nothing is forwarded and nothing is
	// dialed. Nil means the upstream is never considered gone.
	UpstreamDone <-chan struct{}
	// Inject is called just before a request is forwarded, with the headers
	// that will be sent. It sets (Set, not Add) the headers to inject. It
	// runs after the client's headers have been filtered, so the client
	// cannot override or remove what it sets. It may be called from several
	// goroutines at once. Nil injects nothing.
	Inject func(h http.Header)
	// Health is the body of GET /_relay/health. The caller fills in
	// everything but Status.
	Health Health
	// Logger receives the Server's log. Header values, queries, bodies and
	// the texts of errors from net/http are never logged. Nil discards the
	// log; the Server does not fall back to slog.Default().
	Logger *slog.Logger
	// Dial opens a new connection to the upstream; the transport calls it
	// after its own look at UpstreamDone. Nil dials Upstream's host plainly
	// (the M1 behavior; for tests of the Server). An error that wraps
	// ErrUpstreamNotVerified is answered with 502 upstream_not_verified. It
	// also makes the Server close its idle connections to the upstream and
	// refuse every later /mcp request on entry with the same 502, until
	// UpstreamDone is closed (then 503 upstream_exited, as before): a request
	// that would reuse a kept-alive connection does not dial, and the
	// failed check stops all forwarding (spec §10 D55, D56).
	Dial func(ctx context.Context) (net.Conn, error)
}

// Health is the body of GET /_relay/health. It never contains a secret or a
// secret reference.
type Health struct {
	// Status is set by the Server: "ok", "stopping" (after Drain or
	// Shutdown) or "upstream_exited" (after UpstreamDone is closed).
	Status   string         `json:"status"`
	Name     string         `json:"name"`
	Version  string         `json:"version"`
	PID      int            `json:"pid"`
	Upstream HealthUpstream `json:"upstream"`
	// Key is RunOptions.Key: the key that the relay computed for this hub.
	// Empty (and left out) for a hub started without one.
	Key string `json:"key,omitempty"`
	// Activity is set by the Server of an M3 hub, in every answer; it is
	// absent from an older one (docs/dev/design/m3-lifecycle/ §3.2). The
	// caller leaves it nil.
	Activity *HealthActivity `json:"activity,omitempty"`
}

// HealthActivity is the activity of the /mcp requests in [Health]
// (docs/dev/design/m3-lifecycle/ §4.2).
type HealthActivity struct {
	// LastRequest is the latest of the times when a counted request arrived
	// or ended (see [Server.Activity]), in RFC 3339 and UTC; "" when no
	// request came.
	LastRequest string `json:"last_request"`
	// InFlight is how many counted requests are in flight.
	InFlight int `json:"in_flight"`
}

// HealthUpstream describes the upstream in [Health].
type HealthUpstream struct {
	// Kind is "docker" or "exec".
	Kind string `json:"kind"`
}

// Server is the HTTP side of the hub: it serves /mcp and /_relay/health on a
// listener (a unix socket, see [ListenUnix]) and forwards /mcp to the
// upstream with the injected headers. When [Run] gives it
// RunOptions.RequestStop, it also serves /_relay/stop (see serveStop).
//
// The Server reads the body of a /mcp request to the end before it sends
// anything to the upstream, and forwards it with its length; it never
// interprets it. A body larger than 64 MiB is refused with 413. Reading the
// body whole keeps the client's connection and the upstream's from sharing
// one reader: when they did, a response that the upstream started before it
// had read the body could be cut off, a client and an upstream that each
// write everything before they read could block each other, and the upstream
// could get a request whose body ends half way (spec §10 D51).
//
// What the Server writes itself (its log, its error responses) contains
// nothing that the upstream can choose: no error text of net/http, only fixed
// words. The upstream's responses are passed on to the client as they are.
//
// One path is outside the Server's reach. When the upstream writes bytes on a
// connection that is idle (kept alive, no request pending), Go's
// http.Transport reports it with the standard "log" package, quoting the
// first bytes ("Unsolicited response received on idle HTTP channel starting
// with ..."). Those bytes can repeat a header the hub sent earlier on that
// connection. That logger is global: neither ServerOptions.Logger nor an
// ErrorLog redirects it. The process that runs a Server has to decide where
// the standard logger writes, and must not let it print message contents
// (log.SetOutput with a writer that drops them).
type Server struct {
	opts      ServerOptions
	log       *slog.Logger
	userAgent string
	transport *http.Transport
	proxy     *httputil.ReverseProxy
	http      *http.Server
	maxBody   int64 // MaxRequestBody; a test may lower it before Serve
	// clock gives the times of the requests (systemClock; Run sets
	// RunOptions.Clock before Serve). It is called under mu, and must not
	// block.
	clock func() (wall time.Time, mono time.Duration)
	// requestStop is RunOptions.RequestStop (Run sets it before Serve, like
	// clock). Nil: StopPath is answered as an unknown path.
	requestStop func()

	mu           sync.Mutex
	draining     bool                 // set by Drain, Shutdown and claimIdle; cleared only by unclaimIdle
	claimed      bool                 // draining was set by claimIdle alone
	stopAccepted bool                 // a POST to StopPath called requestStop; never cleared
	failed       bool                 // a dial failed the owner check (ErrUpstreamNotVerified); never cleared
	failedCh     chan struct{}        // closed when failed is set
	last         stamp                // the latest arrival or end of a counted request
	flights      map[*flight]struct{} // the /mcp requests being forwarded

	watchOnce sync.Once
	stopOnce  sync.Once
	stop      chan struct{} // closed when Shutdown is done
}

// flight is one /mcp request that is being forwarded.
type flight struct {
	cancel context.CancelCauseFunc  // cancels the request to the upstream
	client *http.ResponseController // the client's connection, for deadlines
	done   chan struct{}            // closed when the handler has returned
}

// NewServer returns a Server for o. It panics if o.Upstream is nil or
// o.UpstreamPath does not start with "/": both are mistakes of the caller,
// and a Server that forwards to a wrong place must not come into being.
func NewServer(o ServerOptions) *Server {
	if o.Upstream == nil {
		panic("hub: ServerOptions.Upstream is required")
	}
	if !strings.HasPrefix(o.UpstreamPath, "/") {
		panic("hub: ServerOptions.UpstreamPath must start with \"/\"")
	}
	upstream := *o.Upstream
	o.Upstream = &upstream

	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{
		opts:      o,
		log:       logger,
		userAgent: "mcp-repo-relay/" + version.String(),
		maxBody:   MaxRequestBody,
		clock:     systemClock,
		flights:   map[*flight]struct{}{},
		failedCh:  make(chan struct{}),
		stop:      make(chan struct{}),
	}

	// A transport of its own: no proxy from the environment, no transparent
	// gzip (the Accept-Encoding it would add is not on the allowlist), and
	// no response header timeout (a tool call may take long).
	dialer := &net.Dialer{Timeout: dialTimeout}
	s.transport = &http.Transport{
		Proxy:              nil,
		DisableCompression: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// Second look at UpstreamDone, between the check on entry and
			// the dial. Once the upstream is gone another process may own
			// its port, and the injected headers must not reach it.
			if s.upstreamExited() {
				return nil, errUpstreamExited
			}
			if s.opts.Dial == nil {
				return dialer.DialContext(ctx, network, addr)
			}
			conn, err := s.opts.Dial(ctx)
			if errors.Is(err, ErrUpstreamNotVerified) {
				// Seen here also when the transport drops the error (a dial
				// started for a request that an idle connection took over).
				s.notVerified()
			}
			return conn, err
		},
		MaxIdleConns:        maxIdleConns,
		MaxIdleConnsPerHost: maxIdleConns,
		IdleConnTimeout:     idleConnTimeout,
	}

	// What net/http itself reports (a failed copy, a panic in a handler)
	// never goes to the default "log" output, and its text does not go to
	// the Logger either: see withheldLog.
	s.proxy = &httputil.ReverseProxy{
		// Rewrite, not Director: Rewrite runs after the hop-by-hop headers
		// are removed. Headers injected in Director could be removed again
		// by a client that names them in its Connection header.
		Rewrite:        s.rewrite,
		Transport:      s.transport,
		FlushInterval:  -1, // flush after every write: SSE must not be held back
		ErrorLog:       log.New(withheldLog{log: logger, source: "proxy"}, "", 0),
		ModifyResponse: checkResponse,
		ErrorHandler:   s.proxyError,
	}
	s.http = &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: readHeaderTimeout,
		ErrorLog:          log.New(withheldLog{log: logger, source: "server"}, "", 0),
	}
	return s
}

// withheldLog is the writer behind the ErrorLog of the HTTP server and of the
// reverse proxy. It drops the message and logs one fixed line in its place.
//
// The messages quote what the peer sent: the proxy's "read error during body
// copy" carries the parser's error, which contains the malformed line of the
// upstream's response, and that line can repeat the Authorization header the
// hub has just sent. A Redactor further down would not help, since it only
// knows the secrets that were resolved, not a token written into the config.
type withheldLog struct {
	log    *slog.Logger
	source string // "proxy" or "server"
}

func (w withheldLog) Write(p []byte) (int, error) {
	w.log.Warn(withheldMessage, "source", w.source, "bytes", len(p))
	return len(p), nil
}

// Serve accepts connections on l until [Server.Shutdown] is called, and then
// returns nil. Any other reason to stop is returned as an error. Serve closes
// l before it returns. It may be called once.
func (s *Server) Serve(l net.Listener) error {
	s.watchOnce.Do(func() {
		if s.opts.UpstreamDone != nil {
			go s.watchUpstream()
		}
	})
	err := s.http.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// watchUpstream closes the idle connections to the upstream when it exits.
// New connections are refused by the dial; this removes the ones kept alive.
func (s *Server) watchUpstream() {
	select {
	case <-s.opts.UpstreamDone:
		s.transport.CloseIdleConnections()
	case <-s.stop:
	}
}

// Drain puts the Server into the stopping state and returns when no request
// is being forwarded any more.
//
// From the call on, /mcp is answered with 503 (shutting_down) and health with
// 503 ("stopping"). Drain then waits for the /mcp requests in flight until
// ctx is done. The ones still running then have their upstream requests
// canceled; a client that is waiting for response headers gets 503
// (shutting_down), and a response that is already streaming is cut off. A
// request whose body the hub is still reading is ended without anything sent
// to the upstream. Drain waits for those handlers to return as well, which
// takes at most about a second more: after that grace period, reads and
// writes on the client's connection fail, so that a client that no longer
// reads, or no longer sends its body, cannot hold up the handler. It is this
// deadline that bounds the wait. The deadline stays on
// such a connection, so a client that keeps using it is cut off; the hub is
// stopping anyway.
//
// When Drain returns, the Server sends nothing to the upstream: the caller
// can stop the upstream. Drain may be called more than once.
func (s *Server) Drain(ctx context.Context) {
	s.mu.Lock()
	s.draining, s.claimed = true, false
	waiting := make([]*flight, 0, len(s.flights))
	for f := range s.flights {
		waiting = append(waiting, f)
	}
	s.mu.Unlock()

	if waitFlights(ctx.Done(), waiting) {
		return
	}

	deadline := time.Now().Add(drainGrace)
	s.mu.Lock()
	// A flight is in the map until its handler is about to return, and it
	// leaves the map under this lock, so the ResponseController is not used
	// after its handler has returned.
	canceled := len(s.flights)
	for f := range s.flights {
		f.cancel(errDraining)
		if err := errors.Join(f.client.SetReadDeadline(deadline), f.client.SetWriteDeadline(deadline)); err != nil {
			s.log.Warn("cannot set a deadline on a client connection while draining")
		}
	}
	s.mu.Unlock()
	if canceled > 0 {
		s.log.Info("canceled requests that were still in flight while draining", "count", canceled)
	}
	waitFlights(nil, waiting)
}

// waitFlights waits until every flight is done and returns true, or returns
// false as soon as stop is closed. A nil stop waits without limit.
func waitFlights(stop <-chan struct{}, flights []*flight) bool {
	for _, f := range flights {
		select {
		case <-f.done:
		case <-stop:
			return false
		}
	}
	return true
}

// Shutdown closes the listener, waits until ctx is done for the connections
// to finish, and closes the ones that are left. [Server.Serve] then returns
// nil. Closing a listener made by [ListenUnix] removes the socket file.
//
// Having to close connections after ctx is done is not an error; the result
// is non-nil only if closing the listener or a connection failed. Shutdown
// also puts the Server into the stopping state, like [Server.Drain], but it
// does not cancel requests to the upstream itself: call Drain first.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.draining, s.claimed = true, false
	s.mu.Unlock()

	err := s.http.Shutdown(ctx)
	if err != nil && ctx.Err() != nil {
		err = s.http.Close()
	}
	s.stopOnce.Do(func() { close(s.stop) })
	s.transport.CloseIdleConnections()
	return err
}

// Activity reports on the /mcp requests that passed the checks on entry
// (path, method, not stopping, upstream not gone, no Content-Encoding, no
// Content-Length over the limit): the latest time at which one of them
// arrived or ended (the zero time if there was none; see below) and how many
// are in flight. A request is in flight from the end of those checks, while
// the hub reads its body, until its handler returns, which for an SSE
// response is when the stream ends.
//
// Whatever happens after the checks does not change that a request counts:
// one that ends in the hub's own 400 or 413 (a body that could not be read,
// or that turned out too large while it was read), in its 502, or in the 503
// of a dial refused because the upstream had just exited, has counted. Health
// requests and requests refused on entry (404, 405, 415, the 413 of a
// Content-Length over the limit, 503 while stopping or after the upstream
// exited, and 502 upstream_not_verified after a dial failed the owner check)
// do not count.
//
// The time is the later of the arrival and the end of each counted request,
// the latest of them all (docs/dev/design/m3-lifecycle/ §4.2): the end of a
// long response moves it. It is the wall-clock time, without a monotonic
// reading. A request leaves the flights and moves the time in one step, so
// that inFlight 0 comes with the time of its end.
func (s *Server) Activity() (last time.Time, inFlight int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last.wall, len(s.flights)
}

// stamp is a time of the idle watch: a wall-clock time without a monotonic
// reading, and a monotonic reading, taken together
// (docs/dev/design/m3-lifecycle/ §4.3). set is false for "no time".
type stamp struct {
	wall time.Time
	mono time.Duration
	set  bool
}

// monoEpoch is the origin of the monotonic readings of systemClock.
var monoEpoch = time.Now()

// systemClock is the default clock: the wall-clock time of time.Now, and its
// monotonic reading as the time since monoEpoch.
func systemClock() (time.Time, time.Duration) {
	now := time.Now()
	return now, now.Sub(monoEpoch)
}

// stampOf reads clock. The monotonic reading of the wall-clock time is
// stripped (Round(0)): with it, Sub would compare the monotonic readings, not
// the wall-clock times.
func stampOf(clock func() (time.Time, time.Duration)) stamp {
	wall, mono := clock()
	return stamp{wall: wall.Round(0), mono: mono, set: true}
}

// later returns the later of older and newer by the monotonic reading, as a
// pair: a wall clock that was set back does not make the older pair win. On
// the same monotonic reading it is newer, the event seen later (its wall
// clock may have moved on alone). A stamp that is not set loses.
func later(older, newer stamp) stamp {
	switch {
	case !newer.set:
		return older
	case !older.set:
		return newer
	case newer.mono >= older.mono:
		return newer
	}
	return older
}

// idleSince reports whether timeout has passed from base to now by either
// clock: the monotonic readings, or the wall-clock times
// (docs/dev/design/m3-lifecycle/ §4.3, Y3 = (c)).
func idleSince(base, now stamp, timeout time.Duration) bool {
	return now.mono-base.mono >= timeout || now.wall.Sub(base.wall) >= timeout
}

// touchLocked moves the time of the latest request to now, if now is later.
// s.mu is held.
func (s *Server) touchLocked() {
	s.last = later(s.last, stampOf(s.clock))
}

// claimIdle decides, in one critical section with the checks on entry of
// /mcp, whether the hub is idle now, and if it is, puts the Server into the
// stopping state (as Drain does, without waiting: nothing is in flight) and
// returns true. The hub is idle when no request is in flight, the Server is
// not stopping, no dial failed the owner check, no stop was accepted on
// StopPath (docs/dev/design/m3-lifecycle/ §6.1), and timeout has passed since
// the later of ready (when Run became ready) and the latest request (the
// request on the same monotonic reading), by either clock
// (docs/dev/design/m3-lifecycle/ §4.4). The clock is read here, under the
// lock, after those checks: a request cannot end between the reading and the
// decision. A request that comes after a true is refused on entry with 503
// shutting_down, until unclaimIdle.
func (s *Server) claimIdle(ready stamp, timeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.flights) > 0 || s.draining || s.failed || s.stopAccepted {
		return false
	}
	if !idleSince(later(ready, s.last), stampOf(s.clock), timeout) {
		return false
	}
	s.draining, s.claimed = true, true
	return true
}

// unclaimIdle takes back a claim of claimIdle that lost to another end of Run
// (docs/dev/design/m3-lifecycle/ §4.4, 1): the stopping state goes, if the
// claim alone had set it. After Drain or Shutdown it stays.
func (s *Server) unclaimIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.claimed {
		s.draining, s.claimed = false, false
	}
}

// notVerified records that the owner check of the upstream's port failed:
// from now on /mcp is refused on entry, and the connections kept alive are
// closed, so that no request reuses one (spec §10 D55).
func (s *Server) notVerified() {
	s.mu.Lock()
	if !s.failed {
		s.failed = true
		close(s.failedCh)
	}
	s.mu.Unlock()
	s.transport.CloseIdleConnections()
}

// checkFailed is closed once a dial has failed the owner check. Run waits on
// it besides UpstreamDone: the stop that the failed check started may not
// be able to end the upstream, and then UpstreamDone never closes.
func (s *Server) checkFailed() <-chan struct{} { return s.failedCh }

// unverified reports whether a dial failed the owner check.
func (s *Server) unverified() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed
}

func (s *Server) upstreamExited() bool {
	if s.opts.UpstreamDone == nil {
		return false
	}
	select {
	case <-s.opts.UpstreamDone:
		return true
	default:
		return false
	}
}

// handle routes by exact path. http.ServeMux is not used because it cleans
// paths and redirects (//mcp would end up at /mcp).
//
// The route is chosen from the path as the debug line of the request names
// it (s.hubPath), so that the line can name every path the hub serves and
// nothing else.
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w}
	path := s.hubPath(r.URL.Path)
	// Also runs when the proxy aborts a response that was cut off (it
	// panics with http.ErrAbortHandler, which the HTTP server expects).
	defer s.logRequest(r, path, rec, start)

	switch {
	case path == HealthPath && r.Method == http.MethodGet:
		s.serveHealth(rec)
	case path == HealthPath:
		rec.Header().Set("Allow", http.MethodGet)
		refuseUnread(rec, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "the health endpoint accepts GET only")
	case path == StopPath && r.Method == http.MethodPost:
		s.serveStop(rec, r)
	case path == StopPath:
		rec.Header().Set("Allow", http.MethodPost)
		refuseUnread(rec, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "the stop endpoint accepts POST only")
	case path != MCPPath:
		// Also StopPath on a hub without RequestStop: the same answer as an
		// unknown path, as an older hub gives (docs/dev/design/m3-lifecycle/
		// §6.1).
		refuseUnread(rec, r, http.StatusNotFound, CodeNotFound, "the hub serves "+MCPPath+" and "+HealthPath+" only")
	case r.Method == http.MethodPost || r.Method == http.MethodGet || r.Method == http.MethodDelete:
		s.forward(rec, r)
	default:
		rec.Header().Set("Allow", "POST, GET, DELETE")
		refuseUnread(rec, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "the MCP endpoint accepts POST, GET and DELETE only")
	}
	rec.finished = true
}

func (s *Server) serveHealth(w http.ResponseWriter) {
	health := s.opts.Health
	health.Status = HealthOK
	status := http.StatusOK

	s.mu.Lock()
	draining := s.draining
	activity := &HealthActivity{InFlight: len(s.flights)}
	if s.last.set {
		activity.LastRequest = s.last.wall.UTC().Format(time.RFC3339)
	}
	s.mu.Unlock()
	health.Activity = activity
	switch {
	case draining:
		health.Status, status = HealthStopping, http.StatusServiceUnavailable
	case s.upstreamExited():
		health.Status, status = HealthUpstreamExited, http.StatusServiceUnavailable
	}
	writeJSON(w, status, health)
}

// stopEnabled reports whether the Server answers StopPath: only with a
// requestStop and a key to compare with (a hub without a key was not bound to
// a state directory; docs/dev/design/m3-lifecycle/ §6.1).
func (s *Server) stopEnabled() bool {
	return s.requestStop != nil && s.opts.Health.Key != ""
}

// stopBodyForm is the message of the 400 to a POST to StopPath whose body
// does not have the one form it takes.
const stopBodyForm = `the body must be one JSON object with one string field, "key"`

// serveStop answers a POST to StopPath (docs/dev/design/m3-lifecycle/ §6.1).
// The request is not forwarded, gets no injected header, and is not counted
// among the requests in flight.
//
// The body is read up to maxStopBody (413 beyond it) and must be
// {"key":"<key>"} and nothing else (400; stopKey). A key other than the hub's is
// answered with 409 key_mismatch, and the hub does not stop. Otherwise the
// answer is 202 with [StopAnswer]. requestStop is called at most once: not
// when an earlier request was accepted, the Server is stopping (Drain,
// Shutdown or the idle claim), a dial failed the owner check, or the upstream
// has exited. In those cases the end of the hub is decided already, and the
// answer is 202 all the same. The marks are looked at and stopAccepted is set
// under one lock; requestStop is called outside of it.
//
// Neither the answer nor the log has a byte of the request or the text of an
// error of encoding/json: the refusals have fixed messages, and only the
// debug line of the request (logRequest, with the method and the path as
// fixed words) is logged.
func (s *Server) serveStop(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxStopBody {
		// Refused before a byte of the body is read.
		refuseTooLarge(w, stopTooLargeMessage)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxStopBody))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		refuseTooLarge(w, stopTooLargeMessage)
		return
	case err != nil:
		refuse(w, http.StatusBadRequest, CodeBadRequest, "the request body could not be read")
		return
	}
	key, ok := stopKey(body)
	if !ok {
		refuse(w, http.StatusBadRequest, CodeBadRequest, stopBodyForm)
		return
	}
	if key != s.opts.Health.Key {
		refuse(w, http.StatusConflict, CodeKeyMismatch, "the key is not the key of this hub; it does not stop")
		return
	}

	s.mu.Lock()
	decided := s.stopAccepted || s.draining || s.failed || s.upstreamExited()
	if !decided {
		s.stopAccepted = true
	}
	s.mu.Unlock()
	if !decided {
		s.requestStop()
	}
	writeJSON(w, http.StatusAccepted, StopAnswer{Status: StopStatus, PID: s.opts.Health.PID})
}

var stopTooLargeMessage = fmt.Sprintf("the request body is larger than %d bytes, the most the stop endpoint accepts", maxStopBody)

// stopKey returns the key of a body of the form {"key":"<key>"}: valid UTF-8,
// one JSON object whose one member is "key" (by that exact name, once), a
// string, with nothing but white space after it.
//
// The body is read token by token, in that order: decoding it into a map
// would merge a member that comes twice into one (the last wins), and
// encoding/json replaces invalid UTF-8 in a string with U+FFFD, so a broken
// body could be compared as a key instead of being refused.
func stopKey(body []byte) (string, bool) {
	if !utf8.Valid(body) {
		return "", false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", false
	}
	if tok, err := dec.Token(); err != nil || tok != "key" {
		return "", false
	}
	tok, err := dec.Token()
	if err != nil {
		return "", false
	}
	// Not a string: null, a number, a bool, or the start of an object or an
	// array.
	key, ok := tok.(string)
	if !ok {
		return "", false
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return "", false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	return key, true
}

// forward reads the body of a /mcp request and hands the request to the
// reverse proxy, unless the hub is stopping, the upstream is gone, a dial
// failed the owner check, the body is encoded, or its announced length is
// over the limit.
func (s *Server) forward(w http.ResponseWriter, r *http.Request) {
	// Dropping Content-Encoding silently (it is not on the allowlist) would
	// deliver a compressed body as if it were plain.
	encoded := len(r.Header.Values("Content-Encoding")) > 0

	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	ctx = traceConns(ctx)
	f := &flight{cancel: cancel, client: http.NewResponseController(w), done: make(chan struct{})}

	// One critical section for "not stopping" and "now in flight": a request
	// cannot slip in after Drain has looked at the flights.
	s.mu.Lock()
	var status int
	var code, message string
	switch {
	case s.draining:
		status, code, message = http.StatusServiceUnavailable, CodeShuttingDown, "the hub is shutting down"
	case s.upstreamExited():
		// First look at UpstreamDone. The second one is in the dial.
		status, code, message = http.StatusServiceUnavailable, CodeUpstreamExited, "the upstream has exited"
	case s.failed:
		// A dial failed the owner check: nothing more is forwarded, not
		// even on a connection kept alive. The upstream is being stopped;
		// once it has exited, the case above answers.
		status, code, message = http.StatusBadGateway, CodeUpstreamNotVerified, notVerifiedMessage
	case encoded:
		status, code, message = http.StatusUnsupportedMediaType, CodeUnsupportedEncoding, "requests with a Content-Encoding are not supported"
	case r.ContentLength > s.maxBody:
		// Refused before a byte of the body is read (-1, a chunked body,
		// is checked while it is read).
		status, code, message = http.StatusRequestEntityTooLarge, CodeRequestTooLarge, s.tooLargeMessage()
	default:
		s.touchLocked()
		s.flights[f] = struct{}{}
	}
	s.mu.Unlock()
	if code != "" {
		if code == CodeRequestTooLarge {
			refuseTooLarge(w, message)
		} else {
			// Nothing of the body has been read (also for the 502 of a
			// failed owner check on entry).
			refuseUnread(w, r, status, code, message)
		}
		return
	}
	defer func() {
		s.mu.Lock()
		// The end of the request counts as well (docs/dev/design/m3-lifecycle/
		// §4.2), in the same step as leaving the flights.
		delete(s.flights, f)
		s.touchLocked()
		s.mu.Unlock()
		close(f.done)
		if s.upstreamExited() || s.unverified() {
			// The connection this request used may have gone back to the
			// idle pool after the watcher (or notVerified) emptied it.
			s.transport.CloseIdleConnections()
		}
	}()

	// The body is read inside the flight, so that Drain's deadline ends a
	// client that stops sending it.
	out, ok := s.readBody(w, r.WithContext(ctx))
	if !ok {
		return
	}
	s.proxy.ServeHTTP(w, out)
}

// gotConnKey is the context key of the *atomic.Bool that traceConns sets.
type gotConnKey struct{}

// traceConns returns ctx with a trace that records whether the Transport got
// a connection for the request, in any attempt. net/http's Transport sends a
// request without a body once more, on a new connection, when the connection
// it reused broke after (part of) the request was written (a GET, or any
// method with an Idempotency-Key or X-Idempotency-Key header, which
// [inject.headers] can set). If the dial of that second attempt fails the
// owner check, the first attempt may have reached the upstream, maybe only a
// part of its headers: see proxyError. The mark is set when a connection was
// got, before anything is written, so that no such attempt is missed; a
// request that got a connection and wrote nothing counts as "may have been
// sent", which errs on the safe side.
func traceConns(ctx context.Context) context.Context {
	got := &atomic.Bool{}
	ctx = context.WithValue(ctx, gotConnKey{}, got)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { got.Store(true) },
	})
}

// gotConn reports whether the Transport got a connection for the request of
// ctx in some attempt (see traceConns).
func gotConn(ctx context.Context) bool {
	got, ok := ctx.Value(gotConnKey{}).(*atomic.Bool)
	return ok && got.Load()
}

// readBody reads the whole body of r, a copy of the client's request that
// forward made, and puts it back into r in memory, with its length. It
// returns false if it could not, after it has answered the request itself.
// Nothing is sent to the upstream before the body is complete.
//
// The body is not interpreted (spec §15): it is one message of the client
// (an MCP POST body is one complete JSON-RPC message or batch), and it goes
// to the upstream as the same bytes.
func (s *Server) readBody(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if r.Body == nil || r.Body == http.NoBody {
		// GET, DELETE, and a POST with Content-Length: 0 go on as they are.
		return r, true
	}
	// What keeps the HTTP server from reading on after the limit is the
	// Connection: close of the 413 (refuseTooLarge), not MaxBytesReader.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxBody))
	if err != nil {
		s.bodyError(w, r, err)
		return nil, false
	}

	// Sent with Content-Length, also when the client sent it chunked. The
	// trailer, if the client sent one, is not forwarded (rewrite).
	r.ContentLength = int64(len(body))
	r.TransferEncoding = nil
	r.Body = http.NoBody
	if len(body) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	// No GetBody, although the body could now be read again: the
	// transport is not to send a request with a body a second time (spec
	// §10 D51). (It still may resend one without a body, as before.)
	r.GetBody = nil
	return r, true
}

// bodyError answers a request whose body could not be read. Nothing has been
// sent to the upstream. The failure is sorted by the context and the type of
// the error, never by its text, and logged like a failed forward.
func (s *Server) bodyError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()
	level, reason := slog.LevelWarn, reasonBadRequest
	status, code, message := http.StatusBadRequest, CodeBadRequest, "the request body could not be read"
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(context.Cause(ctx), errDraining):
		// Drain's deadline ended the read.
		level, reason = slog.LevelDebug, reasonShuttingDown
		status, code, message = http.StatusServiceUnavailable, CodeShuttingDown, "the hub is shutting down"
	case ctx.Err() != nil:
		// The client closed its connection before the body was complete.
		// Nobody reads this response.
		level, reason = slog.LevelDebug, reasonClientGone
	case errors.As(err, &tooLarge):
		// The hub's own limit, like the refusal on entry: not a failure.
		refuseTooLarge(w, s.tooLargeMessage())
		return
	}
	s.log.Log(ctx, level, "forwarding to the upstream failed",
		"code", code, "reason", reason, "error_type", fmt.Sprintf("%T", err))
	refuse(w, status, code, message)
}

func (s *Server) tooLargeMessage() string {
	return fmt.Sprintf("the request body is larger than %d bytes, the most the hub accepts", s.maxBody)
}

// refuseTooLarge answers 413 (request_too_large) with Connection: close.
// Without it, the HTTP server would try to read the rest of the body when it
// writes the answer (after the handler has returned), to keep the
// connection; a client that has stopped sending would then never get the
// 413. With it, the connection is closed after the answer. (net/http still
// reads at most 256 KiB of a chunked body after the answer, and nothing of a
// body whose announced length is larger than that.)
func refuseTooLarge(w http.ResponseWriter, message string) {
	w.Header().Set("Connection", "close")
	refuse(w, http.StatusRequestEntityTooLarge, CodeRequestTooLarge, message)
}

// refuseUnread answers a request that the hub refuses before it has read a
// byte of its body (404, 405, 415, and on entry to /mcp 503 shutting_down,
// 503 upstream_exited and 502 upstream_not_verified). When the request has a
// body (a Content-Length that is not 0, or chunked), the answer gets
// Connection: close, for the reason of refuseTooLarge: otherwise the HTTP
// server would read the rest of the body before it writes the answer, and a
// client that has stopped sending in the middle of its body would never get
// it (docs/dev/investigation/m1-hub-entry-refusals.md, case (b);
// docs/dev/design/m2-relay/ §13.3, B8). A refusal of a request without a body
// keeps the connection.
//
// The cost: a client that ignores the close and writes its next request on
// the same connection loses it without an answer (it never reaches the
// upstream). The refusals after the body was read (bodyError, proxyError)
// do not come here.
func refuseUnread(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if r.ContentLength != 0 {
		w.Header().Set("Connection", "close")
	}
	refuse(w, status, code, message)
}

// rewrite builds the request to the upstream. The order matters (design
// notes §6.2): fix the URL, drop everything the client sent that is not on
// the allowlist, add the defaults, and inject last.
func (s *Server) rewrite(pr *httputil.ProxyRequest) {
	// SetURL also makes the Host header the upstream's host:port. The
	// upstream rejects loopback requests with any other Host.
	pr.SetURL(s.opts.Upstream)
	pr.Out.URL.Path = s.opts.UpstreamPath
	pr.Out.URL.RawPath = ""
	pr.Out.URL.RawQuery = ""
	// The client's trailer is not forwarded. Since the body has been read
	// to the end, pr.Out.Trailer holds the names the client announced and
	// the values it sent.
	pr.Out.Trailer = nil

	for name := range pr.Out.Header {
		if !forwardedHeader(name) {
			delete(pr.Out.Header, name)
		}
	}
	if len(pr.Out.Header.Values("Accept")) == 0 {
		pr.Out.Header.Set("Accept", defaultAccept)
	}
	pr.Out.Header.Set("User-Agent", s.userAgent)

	if s.opts.Inject != nil {
		s.opts.Inject(pr.Out.Header)
	}
}

// forwardedHeader reports whether a client header is passed on to the
// upstream. Everything else is dropped, in particular Authorization, X-MCP-*,
// Cookie, Accept-Encoding, User-Agent, and the Connection, Upgrade and Te
// that the reverse proxy puts back after removing the hop-by-hop headers.
func forwardedHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Content-Type", "Accept", "Last-Event-Id":
		return true
	}
	// Mcp-Session-Id, MCP-Protocol-Version, Mcp-Method, ...
	return len(name) >= 4 && strings.EqualFold(name[:4], "Mcp-")
}

// checkResponse is the proxy's ModifyResponse. It removes the hub's own
// marker from an upstream response, so that the upstream cannot pass its
// response off as one made by the hub.
//
// It also refuses a 101 (Switching Protocols). The hub never forwards an
// Upgrade header, so the upstream has nothing to switch to. Returning an
// error here makes the proxy close the upstream's connection and call the
// error handler; left to itself, the proxy would reject the 101 as well but
// keep that connection open.
func checkResponse(res *http.Response) error {
	if res.StatusCode == http.StatusSwitchingProtocols {
		return errUnexpectedUpgrade
	}
	res.Header.Del(RelayErrorHeader)
	return nil
}

// proxyError answers a request that could not be forwarded: the upstream did
// not accept the connection or broke it before the response headers.
func (s *Server) proxyError(w http.ResponseWriter, r *http.Request, err error) {
	level := slog.LevelWarn
	status, code, message := http.StatusBadGateway, CodeUpstreamUnreachable, "the upstream could not be reached"
	reason := forwardFailure(r.Context(), err)
	if reason == reasonNotVerified && gotConn(r.Context()) {
		// The dial of a second attempt failed the check, but an earlier one
		// had a connection that had passed the check, may have written (a
		// part of) the request on it, and that connection broke before the
		// response. upstream_not_verified would say that the request reached
		// nobody (design notes §5.4).
		reason = reasonClosedBeforeAnswer
	}
	switch reason {
	case reasonNotVerified:
		code, message = CodeUpstreamNotVerified, notVerifiedMessage
	case reasonUpstreamExited:
		status, code, message = http.StatusServiceUnavailable, CodeUpstreamExited, "the upstream has exited"
	case reasonShuttingDown:
		level = slog.LevelDebug
		status, code, message = http.StatusServiceUnavailable, CodeShuttingDown, "the hub is shutting down"
	case reasonClientGone:
		// Nobody reads this response.
		level = slog.LevelDebug
	}
	// Never err.Error(): see the reason* constants. The type of the error
	// is a name from the Go source and safe to log.
	s.log.Log(r.Context(), level, "forwarding to the upstream failed",
		"code", code, "reason", reason, "error_type", fmt.Sprintf("%T", err))
	refuse(w, status, code, message)
}

// forwardFailure sorts the error of a failed forward into one of the reason*
// constants, by errors.Is and by type only.
func forwardFailure(ctx context.Context, err error) string {
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case errors.Is(err, ErrUpstreamNotVerified):
		return reasonNotVerified
	case errors.Is(err, errUpstreamExited):
		return reasonUpstreamExited
	case errors.Is(context.Cause(ctx), errDraining):
		return reasonShuttingDown
	case ctx.Err() != nil:
		return reasonClientGone
	case errors.Is(err, syscall.ECONNREFUSED):
		return reasonConnectionRefused
	case errors.As(err, &netErr) && netErr.Timeout():
		return reasonTimeout
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return reasonConnectFailed
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE),
		// The upstream closed the connection while the request body was
		// still being written. The transport's read side sees the EOF or
		// the reset and closes the connection; the write of the rest of
		// the body then fails with net.ErrClosed. net/http counts a failed
		// body copy as an error of the request body, and that error takes
		// precedence over the one the read side saw: what arrives here is
		// the *net.OpError of the write, wrapping net.ErrClosed.
		// Cancellation, the other way the transport closes a connection in
		// use, is sorted out above by the context. The cost: a malformed
		// response that arrives while the body is still being written can
		// end up here too, instead of in bad_response. Both are a 502.
		errors.Is(err, net.ErrClosed):
		return reasonClosedBeforeAnswer
	default:
		return reasonBadResponse
	}
}

// unknownPath is the path of a request as handle routes it and logRequest
// writes it when the hub does not serve the path. It cannot be the name of a
// path the hub serves, which starts with "/".
const unknownPath = "unknown"

// hubPath is the path of a request as handle routes it and logRequest writes
// it: one of the paths the hub serves, by its constant, and unknownPath for
// anything else. StopPath is unknownPath on a Server that does not answer it
// (stopEnabled), as it is answered as an unknown path.
func (s *Server) hubPath(path string) string {
	switch path {
	case MCPPath, HealthPath:
		return path
	case StopPath:
		if s.stopEnabled() {
			return path
		}
	}
	return unknownPath
}

// logRequest writes one debug line per request: method, path on the hub,
// status, duration and the X-Relay-Error code. Never header values, the query
// or the body (spec §7). The method and the path are fixed words, never the
// sender's bytes: the method is methodWord's (any token is a method that
// net/http takes; docs/dev/design/m3-lifecycle/ §6.1, §10.2), and the path is
// the one that handle routed by (hubPath; docs/dev/design/m4-github-e2e/ §0.7,
// K3).
func (s *Server) logRequest(r *http.Request, path string, rec *statusRecorder, start time.Time) {
	if !s.log.Enabled(r.Context(), slog.LevelDebug) {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", methodWord(r.Method)),
		slog.String("path", path),
		slog.Int("status", rec.status),
		slog.Duration("duration", time.Since(start)),
	}
	if rec.relayError != "" {
		attrs = append(attrs, slog.String("relay_error", rec.relayError))
	}
	if !rec.finished {
		attrs = append(attrs, slog.Bool("aborted", true))
	}
	s.log.LogAttrs(r.Context(), slog.LevelDebug, "request", attrs...)
}

// methodWord is method as logRequest writes it: one of the methods of
// net/http's constants, by its exact name, and "other" for anything else.
// The set is net/http's and not only the methods that handle routes by: every
// method that handle compares with is one of these constants, and a refused
// one (405) is named too.
func methodWord(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	}
	return "other"
}

// statusRecorder remembers the status of a response for the log. The
// reverse proxy reaches Flush and the deadlines through Unwrap.
type statusRecorder struct {
	http.ResponseWriter
	status     int    // 0 until the final header is written
	relayError string // code of a response made by the hub
	finished   bool   // the handler returned normally
}

func (w *statusRecorder) WriteHeader(code int) {
	if code < 200 {
		// An informational response of the upstream is passed on with its
		// headers, without going through ModifyResponse.
		w.Header().Del(RelayErrorHeader)
	} else if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController find the underlying writer.
func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// errorBody is the JSON body of a response made by the hub.
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// refuse writes a response of the hub's own: the status, X-Relay-Error with
// the code, and the JSON error body.
func refuse(w http.ResponseWriter, status int, code, message string) {
	if rec, ok := w.(*statusRecorder); ok {
		rec.relayError = code
	}
	w.Header().Set(RelayErrorHeader, code)
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		// Health and errorBody hold strings and numbers only.
		panic("hub: cannot encode a response: " + err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
