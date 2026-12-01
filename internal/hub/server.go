package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// The two paths the hub answers. Every other path is 404: the upstream may
// select tools by URL path, so forwarding arbitrary paths would bypass the
// injected tool allowlist (README §10 D21).
const (
	mcpPath    = "/mcp"
	healthPath = "/_relay/health"
)

// relayErrorHeader marks a response that the hub produced itself, as opposed
// to one it passed on from the upstream. Its value is one of the code*
// constants. The name is outside the "Mcp-" prefix on purpose.
const relayErrorHeader = "X-Relay-Error"

// Values of [relayErrorHeader] and of "code" in the error body.
const (
	codeNotFound            = "not_found"
	codeMethodNotAllowed    = "method_not_allowed"
	codeUnsupportedEncoding = "unsupported_content_encoding"
	codeUpstreamUnreachable = "upstream_unreachable"
	codeShuttingDown        = "shutting_down"
	codeUpstreamExited      = "upstream_exited"
	// codeInternalError: the hub cannot forward the request as it must
	// (full duplex could not be enabled). Not expected to happen.
	codeInternalError = "internal_error"
)

// Values of [Health.Status].
const (
	healthOK             = "ok"
	healthStopping       = "stopping"
	healthUpstreamExited = "upstream_exited"
)

const (
	// defaultAccept is sent when the client has no Accept header. The
	// upstream answers 400 unless both media types are listed, and Go's
	// HTTP client sends no Accept header on its own.
	defaultAccept = "application/json, text/event-stream"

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
	reasonShuttingDown       = "shutting_down"          // Drain canceled the request
	reasonClientGone         = "client_gone"            // the client closed its connection
	reasonConnectionRefused  = "connection_refused"     // nothing listens on the upstream's port
	reasonTimeout            = "timeout"                // connecting to the upstream took too long
	reasonConnectFailed      = "connect_failed"         // any other failure to connect
	reasonClosedBeforeAnswer = "closed_before_response" // the upstream closed the connection before a response
	reasonBadResponse        = "bad_response"           // everything else: in practice, a response that is not valid HTTP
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
}

// HealthUpstream describes the upstream in [Health].
type HealthUpstream struct {
	// Kind is "docker" or "exec".
	Kind string `json:"kind"`
}

// Server is the HTTP side of the hub: it serves /mcp and /_relay/health on a
// listener (a unix socket, see [ListenUnix]) and forwards /mcp to the
// upstream with the injected headers.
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

	mu       sync.Mutex
	draining bool                 // set by Drain and Shutdown, never cleared
	last     time.Time            // when the latest forwarded request arrived
	flights  map[*flight]struct{} // the /mcp requests being forwarded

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
		flights:   map[*flight]struct{}{},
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
			return dialer.DialContext(ctx, network, addr)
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
// (shutting_down), and a response that is already streaming is cut off. Drain
// waits for those handlers to return as well, which takes at most about a
// second more: after that grace period, reads and writes on the client's
// connection fail, so that a client that no longer reads cannot hold up the
// handler. It is this deadline that bounds the wait. The deadline stays on
// such a connection, so a client that keeps using it is cut off; the hub is
// stopping anyway.
//
// When Drain returns, the Server sends nothing to the upstream: the caller
// can stop the upstream. Drain may be called more than once.
func (s *Server) Drain(ctx context.Context) {
	s.mu.Lock()
	s.draining = true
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
	s.draining = true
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
// (path, method, not stopping, upstream not gone, no Content-Encoding): when
// the latest of them arrived (the zero time if there was none) and how many
// are in flight. A request is in flight until its handler returns, which for
// an SSE response is when the stream ends.
//
// Whatever happens after the checks does not change that a request counts:
// one that ends in the hub's own 502, or in the 503 of a dial refused because
// the upstream had just exited, has counted. Health requests and requests
// refused on entry (404, 405, 415, and 503 while stopping or after the
// upstream exited) do not count. The time is that of the arrival; the end of
// a long response does not move it.
func (s *Server) Activity() (last time.Time, inFlight int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, len(s.flights)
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
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w}
	// Also runs when the proxy aborts a response that was cut off (it
	// panics with http.ErrAbortHandler, which the HTTP server expects).
	defer s.logRequest(r, rec, start)

	switch {
	case r.URL.Path == healthPath && r.Method == http.MethodGet:
		s.serveHealth(rec)
	case r.URL.Path == healthPath:
		rec.Header().Set("Allow", http.MethodGet)
		refuse(rec, http.StatusMethodNotAllowed, codeMethodNotAllowed, "the health endpoint accepts GET only")
	case r.URL.Path != mcpPath:
		refuse(rec, http.StatusNotFound, codeNotFound, "the hub serves "+mcpPath+" and "+healthPath+" only")
	case r.Method == http.MethodPost || r.Method == http.MethodGet || r.Method == http.MethodDelete:
		s.forward(rec, r)
	default:
		rec.Header().Set("Allow", "POST, GET, DELETE")
		refuse(rec, http.StatusMethodNotAllowed, codeMethodNotAllowed, "the MCP endpoint accepts POST, GET and DELETE only")
	}
	rec.finished = true
}

func (s *Server) serveHealth(w http.ResponseWriter) {
	health := s.opts.Health
	health.Status = healthOK
	status := http.StatusOK

	s.mu.Lock()
	draining := s.draining
	s.mu.Unlock()
	switch {
	case draining:
		health.Status, status = healthStopping, http.StatusServiceUnavailable
	case s.upstreamExited():
		health.Status, status = healthUpstreamExited, http.StatusServiceUnavailable
	}
	writeJSON(w, status, health)
}

// forward hands a /mcp request to the reverse proxy in full duplex, unless
// the hub is stopping, the upstream is gone or the body is encoded.
func (s *Server) forward(w http.ResponseWriter, r *http.Request) {
	// Dropping Content-Encoding silently (it is not on the allowlist) would
	// deliver a compressed body as if it were plain.
	encoded := len(r.Header.Values("Content-Encoding")) > 0

	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	f := &flight{cancel: cancel, client: http.NewResponseController(w), done: make(chan struct{})}

	// One critical section for "not stopping" and "now in flight": a request
	// cannot slip in after Drain has looked at the flights.
	s.mu.Lock()
	var status int
	var code, message string
	var duplexErr error
	switch {
	case s.draining:
		status, code, message = http.StatusServiceUnavailable, codeShuttingDown, "the hub is shutting down"
	case s.upstreamExited():
		// First look at UpstreamDone. The second one is in the dial.
		status, code, message = http.StatusServiceUnavailable, codeUpstreamExited, "the upstream has exited"
	case encoded:
		status, code, message = http.StatusUnsupportedMediaType, codeUnsupportedEncoding, "requests with a Content-Encoding are not supported"
	default:
		// The upstream may start its response before the Transport has read
		// the request body to its end (it answers early, or the Transport is
		// a moment late for the final read). Without full duplex, writing
		// the response header closes the request body when less than 256 KiB
		// of it is unread; the Transport's next read of it fails, and it
		// closes the connection to the upstream: the response is cut off and
		// the upstream gets part of the body. On HTTP/1.x and HTTP/2 this
		// only sets a flag and cannot fail; an error means the writer chain
		// lost its Unwrap, and forwarding anyway would bring the cut back.
		if duplexErr = f.client.EnableFullDuplex(); duplexErr != nil {
			status, code, message = http.StatusInternalServerError, codeInternalError, "the hub cannot read the request body while it answers"
			break
		}
		s.last = time.Now()
		s.flights[f] = struct{}{}
	}
	s.mu.Unlock()
	if duplexErr != nil {
		// The error is net/http's: its type only (D34).
		s.log.Error("cannot enable full duplex on the client's connection; the request is not forwarded", "error_type", fmt.Sprintf("%T", duplexErr))
	}
	if code != "" {
		refuse(w, status, code, message)
		return
	}
	defer func() {
		s.mu.Lock()
		delete(s.flights, f)
		s.mu.Unlock()
		close(f.done)
		if s.upstreamExited() {
			// The connection this request used may have gone back to the
			// idle pool after the watcher emptied it.
			s.transport.CloseIdleConnections()
		}
	}()

	s.proxy.ServeHTTP(w, r.WithContext(ctx))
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
	// Trailer values would not get through the proxy, but the names the
	// client announces would.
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
	res.Header.Del(relayErrorHeader)
	return nil
}

// proxyError answers a request that could not be forwarded: the upstream did
// not accept the connection or broke it before the response headers.
func (s *Server) proxyError(w http.ResponseWriter, r *http.Request, err error) {
	level := slog.LevelWarn
	status, code, message := http.StatusBadGateway, codeUpstreamUnreachable, "the upstream could not be reached"
	reason := forwardFailure(r.Context(), err)
	switch reason {
	case reasonUpstreamExited:
		status, code, message = http.StatusServiceUnavailable, codeUpstreamExited, "the upstream has exited"
	case reasonShuttingDown:
		level = slog.LevelDebug
		status, code, message = http.StatusServiceUnavailable, codeShuttingDown, "the hub is shutting down"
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

// logRequest writes one debug line per request: method, path on the hub,
// status, duration and the X-Relay-Error code. Never header values, the query
// or the body (README §7).
func (s *Server) logRequest(r *http.Request, rec *statusRecorder, start time.Time) {
	if !s.log.Enabled(r.Context(), slog.LevelDebug) {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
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
		w.Header().Del(relayErrorHeader)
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
	w.Header().Set(relayErrorHeader, code)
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
