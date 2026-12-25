package hub

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Dummy values (docs/dev/test-doubles/ §3). Every one starts with
// dummyTokenPrefix, and requireNoSecret looks for that prefix: none of them
// may show up in a response of the hub or in its log.
const (
	dummyTokenPrefix = "github_pat_dummy"
	injectedToken    = dummyTokenPrefix + "HUB"
	clientToken      = dummyTokenPrefix + "CLI"
	queryToken       = dummyTokenPrefix + "QRY"

	injectedAuthorization = "Bearer " + injectedToken
	injectedTools         = "issue_read,list_issues"
)

// testTimeout bounds every wait in these tests. Nothing depends on it for
// passing; it only turns a hang into a failure.
const testTimeout = 20 * time.Second

// JSON-RPC requests for the fake upstream.
const (
	initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"hub-test","version":"0"}}}`
	initializedMsg = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	listToolsBody  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	callEchoBody   = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo_headers","arguments":{}}}`
)

// defaultInject is what the hub's Run will do with [inject.headers].
func defaultInject(h http.Header) {
	h.Set("Authorization", injectedAuthorization)
	h.Set("X-MCP-Tools", injectedTools)
	h.Set("X-MCP-Readonly", "true")
}

func requireNoSecret(t testing.TB, what, text string) {
	t.Helper()
	if strings.Contains(text, dummyTokenPrefix) {
		// Do not print the text: it contains the value.
		t.Errorf("%s contains a dummy token", what)
	}
}

// eventually polls cond until it is true. Use it for what the hub does after
// the client has its answer (the handler returning, a log line).
func eventually(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// waitClosed waits for ch to be closed.
func waitClosed(t testing.TB, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(testTimeout):
		t.Fatalf("timed out waiting for: %s", what)
	}
}

// ---- upstream ----

// seenRequest is a request as it arrived at the test upstream.
type seenRequest struct {
	Method     string
	Host       string
	RequestURI string
	Path       string
	RawQuery   string
	Header     http.Header
	Trailer    http.Header // the trailer names the request announced
}

// names returns the sorted header names.
func (r seenRequest) names() []string {
	names := make([]string, 0, len(r.Header))
	for name := range r.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// testUpstream is an HTTP server on 127.0.0.1 that records what reaches it
// and counts the connections it accepts.
type testUpstream struct {
	URL *url.URL

	accepts atomic.Int64 // connections accepted
	closed  atomic.Int64 // connections closed

	mu   sync.Mutex
	seen []seenRequest
}

type countingListener struct {
	net.Listener
	accepts *atomic.Int64
}

func (l countingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		l.accepts.Add(1)
	}
	return conn, err
}

// startUpstream serves handler; nil means the fake upstream, expecting the
// Authorization that defaultInject sets.
func startUpstream(t testing.TB, handler http.Handler) *testUpstream {
	t.Helper()
	if handler == nil {
		handler = fakeupstream.NewHandler(fakeupstream.Options{ExpectedAuthorization: injectedAuthorization})
	}
	up := &testUpstream{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up.mu.Lock()
		up.seen = append(up.seen, seenRequest{
			Method:     r.Method,
			Host:       r.Host,
			RequestURI: r.RequestURI,
			Path:       r.URL.Path,
			RawQuery:   r.URL.RawQuery,
			Header:     r.Header.Clone(),
			Trailer:    r.Trailer.Clone(),
		})
		up.mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	server.Listener = countingListener{Listener: server.Listener, accepts: &up.accepts}
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			up.closed.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	up.URL = u
	return up
}

// requests returns what arrived so far, without the probes.
func (up *testUpstream) requests() []seenRequest {
	up.mu.Lock()
	defer up.mu.Unlock()
	var out []seenRequest
	for _, r := range up.seen {
		if r.Header.Get("X-Test-Probe") == "" {
			out = append(out, r)
		}
	}
	return out
}

// last returns the latest request, which must exist.
func (up *testUpstream) last(t testing.TB) seenRequest {
	t.Helper()
	all := up.requests()
	if len(all) == 0 {
		t.Fatal("no request reached the upstream")
	}
	return all[len(all)-1]
}

// acceptsAfterProbe connects to the upstream once itself and returns how many
// connections the upstream has accepted, minus that one. Connections are
// accepted in order, so one that the hub had opened before is in the count:
// this is how a test sees "the hub did not dial" without sleeping.
func (up *testUpstream) acceptsAfterProbe(t testing.TB) int64 {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: testTimeout}
	req, err := http.NewRequest(http.MethodGet, up.URL.String()+"/probe", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Test-Probe", "1")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return up.accepts.Load() - 1
}

// ---- hub ----

// logBuffer collects the hub's log (JSON lines).
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// records returns the log lines, decoded.
func (b *logBuffer) records(t testing.TB) []map[string]any {
	t.Helper()
	return b.recordsFrom(t, 0)
}

// recordsFrom returns the complete log lines after the first offset bytes
// (a value of len(b.String()) taken earlier), decoded.
func (b *logBuffer) recordsFrom(t testing.TB, offset int) []map[string]any {
	t.Helper()
	text := b.String()[offset:]
	// A line that is being written is not there yet as a whole.
	if end := strings.LastIndexByte(text, '\n'); end >= 0 {
		text = text[:end]
	} else {
		text = ""
	}
	var out []map[string]any
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %v", err)
		}
		out = append(out, record)
	}
	return out
}

// testHub is a Server that listens on a unix socket.
type testHub struct {
	Server *Server
	Sock   string
	Logs   *logBuffer

	serveOnce sync.Once
	served    chan error
	serveErr  error
}

var testHealth = Health{Name: "github", Version: "v0.0.0-test", PID: 4242, Upstream: HealthUpstream{Kind: "exec"}}

// startHub starts a Server in front of upstream. modify may change the
// options. At the end of the test the Server is shut down, and the test fails
// if Serve returned an error, the socket is still there, or the log contains
// a dummy token.
func startHub(t testing.TB, upstream *url.URL, modify func(o *ServerOptions)) *testHub {
	t.Helper()
	return startHubWith(t, upstream, modify, nil)
}

// startHubWith is startHub, and calls prepare (if not nil) with the Server
// before it starts serving.
func startHubWith(t testing.TB, upstream *url.URL, modify func(o *ServerOptions), prepare func(s *Server)) *testHub {
	t.Helper()
	h := &testHub{Logs: &logBuffer{}, served: make(chan error, 1)}
	o := ServerOptions{
		Upstream:     upstream,
		UpstreamPath: "/mcp",
		Inject:       defaultInject,
		Health:       testHealth,
		Logger:       slog.New(slog.NewJSONHandler(h.Logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if modify != nil {
		modify(&o)
	}
	h.Server = NewServer(o)
	if prepare != nil {
		prepare(h.Server)
	}
	h.Sock = testSocketPath(t)
	l, err := ListenUnix(h.Sock)
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	go func() { h.served <- h.Server.Serve(l) }()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Server.Shutdown(ctx); err != nil {
			t.Errorf("Shutdown: %v", err)
		}
		if err := h.waitServed(t); err != nil {
			t.Errorf("Serve: %v", err)
		}
		if _, err := os.Lstat(h.Sock); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the socket is still there after Shutdown: Lstat error %v", err)
		}
		requireNoSecret(t, "the hub's log", h.Logs.String())
	})
	return h
}

// waitServed returns what Serve returned.
func (h *testHub) waitServed(t testing.TB) error {
	t.Helper()
	h.serveOnce.Do(func() {
		select {
		case h.serveErr = <-h.served:
		case <-time.After(testTimeout):
			h.serveErr = errors.New("Serve did not return")
		}
	})
	return h.serveErr
}

// dial connects to the hub's socket. The connection has a deadline, so a
// test that would hang fails instead, and it is closed when the test ends.
func (h *testHub) dial(t testing.TB) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", h.Sock)
	if err != nil {
		t.Fatalf("dial the hub: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	return conn
}

// rawRequest builds an HTTP/1.1 request byte for byte, so that nothing
// normalises the request target or the headers on the way. headers are
// complete lines ("Name: value"). Host and Content-Length are added unless
// given.
func rawRequest(method, target, body string, headers ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\n", method, target)
	hasHost, hasLength := false, false
	for _, header := range headers {
		name, _, _ := strings.Cut(header, ":")
		switch strings.ToLower(name) {
		case "host":
			hasHost = true
		case "content-length", "transfer-encoding":
			hasLength = true
		}
		b.WriteString(header + "\r\n")
	}
	if !hasHost {
		b.WriteString("Host: hub.test\r\n")
	}
	if !hasLength && body != "" {
		fmt.Fprintf(&b, "Content-Length: %d\r\n", len(body))
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String()
}

// reply is a complete response of the hub.
type reply struct {
	Status        int
	Header        http.Header
	Body          string
	BodyErr       error         // error while reading the body (a cut-off stream)
	Close         bool          // the response says the connection closes after it
	Informational []http.Header // headers of the 1xx responses before it
}

// relayError returns the X-Relay-Error code and checks that the body agrees.
func (r reply) relayError(t testing.TB) string {
	t.Helper()
	code := r.Header.Get(RelayErrorHeader)
	if code == "" {
		return ""
	}
	if got := r.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type of a hub error is %q, want application/json", got)
	}
	var body errorBody
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		t.Errorf("body of a hub error is not the error JSON: %v", err)
	} else if body.Error.Code != code || body.Error.Message == "" {
		t.Errorf("body of a hub error has code %q and message %q, header has %q", body.Error.Code, body.Error.Message, code)
	}
	return code
}

// readReply reads one response, with the 1xx responses before it.
func readReply(t testing.TB, br *bufio.Reader, method string) reply {
	t.Helper()
	var r reply
	for {
		resp, err := http.ReadResponse(br, &http.Request{Method: method})
		if err != nil {
			t.Fatalf("read the hub's response: %v", err)
		}
		var dump strings.Builder
		_ = resp.Header.Write(&dump)
		requireNoSecret(t, "a response header of the hub", dump.String())
		if resp.StatusCode < 200 {
			_ = resp.Body.Close()
			r.Informational = append(r.Informational, resp.Header)
			continue
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		r.Status, r.Header, r.Body, r.BodyErr, r.Close = resp.StatusCode, resp.Header, string(body), err, resp.Close
		requireNoSecret(t, "a response body of the hub", r.Body)
		return r
	}
}

// raw sends request on a new connection and returns the response.
func (h *testHub) raw(t testing.TB, request string) reply {
	t.Helper()
	conn := h.dial(t)
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatalf("write the request: %v", err)
	}
	method, _, _ := strings.Cut(request, " ")
	return readReply(t, bufio.NewReader(conn), method)
}

// post sends a JSON body to /mcp.
func (h *testHub) post(t testing.TB, body string, headers ...string) reply {
	t.Helper()
	return h.raw(t, rawRequest("POST", "/mcp", body, append([]string{"Content-Type: application/json"}, headers...)...))
}

// health returns the status and the decoded body of GET /_relay/health.
func (h *testHub) health(t testing.TB) (int, Health) {
	t.Helper()
	r := h.raw(t, rawRequest("GET", HealthPath, ""))
	var health Health
	if err := json.Unmarshal([]byte(r.Body), &health); err != nil {
		t.Fatalf("health body: %v", err)
	}
	if code := r.Header.Get(RelayErrorHeader); code != "" {
		t.Errorf("health response has X-Relay-Error %q", code)
	}
	return r.Status, health
}

// stream is a response that is read piece by piece.
type stream struct {
	Status int
	Header http.Header
	body   io.ReadCloser
	lines  *bufio.Reader
}

// open sends request and returns after the response headers.
func (h *testHub) open(t testing.TB, request string) *stream {
	t.Helper()
	conn := h.dial(t)
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatalf("write the request: %v", err)
	}
	method, _, _ := strings.Cut(request, " ")
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		t.Fatalf("read the hub's response: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return &stream{Status: resp.StatusCode, Header: resp.Header, body: resp.Body, lines: bufio.NewReader(resp.Body)}
}

// event reads one SSE event (the lines up to an empty one) and returns its
// data.
func (s *stream) event() (string, error) {
	var data []string
	for {
		line, err := s.lines.ReadString('\n')
		if err != nil {
			return strings.Join(data, "\n"), err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			return strings.Join(data, "\n"), nil
		}
		if value, ok := strings.CutPrefix(line, "data: "); ok {
			data = append(data, value)
		}
	}
}

// sseResults decodes the JSON-RPC messages of an SSE body.
func sseResults(t testing.TB, body string) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	for _, line := range strings.Split(body, "\n") {
		if data, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "data: "); ok {
			var message struct {
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal([]byte(data), &message); err != nil {
				t.Fatalf("SSE data is not JSON: %v", err)
			}
			if message.Error != nil {
				t.Fatalf("JSON-RPC error: %s", message.Error)
			}
			out = append(out, message.Result)
		}
	}
	return out
}

// echo decodes the result of a tools/call echo_headers response.
func echo(t testing.TB, r reply) fakeupstream.EchoResult {
	t.Helper()
	if r.Status != http.StatusOK {
		// The body is safe to print: requireNoSecret has seen it.
		t.Fatalf("status %d (X-Relay-Error %q), want 200; body: %.200q", r.Status, r.Header.Get(RelayErrorHeader), r.Body)
	}
	results := sseResults(t, r.Body)
	if len(results) != 1 {
		t.Fatalf("%d JSON-RPC results in the response, want 1", len(results))
	}
	var result struct {
		StructuredContent fakeupstream.EchoResult `json:"structuredContent"`
	}
	if err := json.Unmarshal(results[0], &result); err != nil {
		t.Fatal(err)
	}
	return result.StructuredContent
}

// flush sends what a test handler has written so far.
func flush(t testing.TB, w http.ResponseWriter) {
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Errorf("upstream handler: flush: %v", err)
	}
}

// ---- §6.1: endpoints ----

func TestHealth(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)

	for _, target := range []string{HealthPath, HealthPath + "?x=1"} {
		r := h.raw(t, rawRequest("GET", target, ""))
		if r.Status != http.StatusOK {
			t.Errorf("GET %s: status %d, want 200", target, r.Status)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("GET %s: Content-Type %q", target, got)
		}
		if code := r.Header.Get(RelayErrorHeader); code != "" {
			t.Errorf("GET %s: X-Relay-Error %q on a healthy answer", target, code)
		}
		var got Health
		if err := json.Unmarshal([]byte(r.Body), &got); err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		// The activity (M3, added only): no request has come.
		if got.Activity == nil || *got.Activity != (HealthActivity{}) {
			t.Errorf("GET %s: activity %+v, want an empty one", target, got.Activity)
		}
		got.Activity = nil
		want := testHealth
		want.Status = "ok"
		if got != want {
			t.Errorf("GET %s: body %+v, want %+v", target, got, want)
		}
		// The names are part of what M2's relay reads.
		var fields map[string]any
		if err := json.Unmarshal([]byte(r.Body), &fields); err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		if want := []string{"activity", "name", "pid", "status", "upstream", "version"}; !slices.Equal(names, want) {
			t.Errorf("GET %s: fields %v, want %v", target, names, want)
		}
	}

	for _, method := range []string{"POST", "HEAD", "PUT", "DELETE"} {
		r := h.raw(t, rawRequest(method, HealthPath, ""))
		if r.Status != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: status %d, want 405", method, HealthPath, r.Status)
		}
		if got := r.Header.Get(RelayErrorHeader); got != CodeMethodNotAllowed {
			t.Errorf("%s %s: X-Relay-Error %q, want %q", method, HealthPath, got, CodeMethodNotAllowed)
		}
		if got := r.Header.Get("Allow"); got != "GET" {
			t.Errorf("%s %s: Allow %q, want GET", method, HealthPath, got)
		}
		if method != "HEAD" {
			r.relayError(t)
		}
	}

	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0: health is answered by the hub", n)
	}
	if last, inFlight := h.Server.Activity(); !last.IsZero() || inFlight != 0 {
		t.Errorf("Activity() = %v, %d after health requests only, want the zero time and 0", last, inFlight)
	}
}

func TestRouting(t *testing.T) {
	up := startUpstream(t, nil)
	// A path that no request has: the upstream path comes from the options.
	const upstreamPath = "/configured/endpoint"
	h := startHub(t, up.URL, func(o *ServerOptions) { o.UpstreamPath = upstreamPath })
	jsonType := "Content-Type: application/json"

	t.Run("not_found", func(t *testing.T) {
		// With the real server, /x/all returns 94 tools even when
		// X-MCP-Tools asks for one (design notes §6.1). None of these may
		// be forwarded.
		for _, target := range []string{
			"/", "/mcp/", "//mcp", "/x/all", "/readonly", "/mcp/x/actions", "/mcp/../x/all",
			"/./mcp", "/MCP", "/mcp%2Fx%2Fall", "/_relay", "/_relay/health/", "/_relay/health/x",
			"http://other.example/x/all", "/x/all?path=/mcp",
		} {
			for _, method := range []string{"POST", "GET"} {
				r := h.raw(t, rawRequest(method, target, callEchoBody, jsonType))
				if r.Status != http.StatusNotFound || r.relayError(t) != CodeNotFound {
					t.Errorf("%s %s: status %d, X-Relay-Error %q, want 404 and %q",
						method, target, r.Status, r.Header.Get(RelayErrorHeader), CodeNotFound)
				}
			}
		}
		if n := len(up.requests()); n != 0 {
			t.Errorf("%d requests reached the upstream, want 0", n)
		}
	})

	t.Run("method_not_allowed", func(t *testing.T) {
		for _, method := range []string{"PUT", "PATCH", "HEAD", "OPTIONS", "TRACE", "PROPFIND"} {
			r := h.raw(t, rawRequest(method, "/mcp", ""))
			if r.Status != http.StatusMethodNotAllowed || r.Header.Get(RelayErrorHeader) != CodeMethodNotAllowed {
				t.Errorf("%s /mcp: status %d, X-Relay-Error %q, want 405 and %q",
					method, r.Status, r.Header.Get(RelayErrorHeader), CodeMethodNotAllowed)
			}
			if got := r.Header.Get("Allow"); got != "POST, GET, DELETE" {
				t.Errorf("%s /mcp: Allow %q", method, got)
			}
			if method != "HEAD" {
				r.relayError(t)
			}
		}
		if n := len(up.requests()); n != 0 {
			t.Errorf("%d requests reached the upstream, want 0", n)
		}
	})

	t.Run("forwarded", func(t *testing.T) {
		// Different spellings of /mcp. The query never reaches the
		// upstream, and neither does the Host of an absolute request
		// target.
		for _, target := range []string{
			"/mcp", "/mcp?toolsets=all", "/%6dcp", "/%6Dcp?x=/x/all",
			"/mcp?token=" + queryToken, "http://other.example/mcp?toolsets=all",
		} {
			before := len(up.requests())
			result := echo(t, h.raw(t, rawRequest("POST", target, callEchoBody, jsonType)))
			if n := len(up.requests()); n != before+1 {
				t.Fatalf("POST %s: %d requests reached the upstream, want 1", target, n-before)
			}
			got := up.last(t)
			if got.Path != upstreamPath || got.RequestURI != upstreamPath || got.RawQuery != "" {
				t.Errorf("POST %s: upstream got path %q, request URI %q, query %q; want %q and no query",
					target, got.Path, got.RequestURI, got.RawQuery, upstreamPath)
			}
			if got.Host != up.URL.Host || result.Host != up.URL.Host {
				t.Errorf("POST %s: upstream got Host %q (echo %q), want %q", target, got.Host, result.Host, up.URL.Host)
			}
			if result.Path != upstreamPath {
				t.Errorf("POST %s: echo has path %q, want %q", target, result.Path, upstreamPath)
			}
		}

		// GET and DELETE are forwarded too. The upstream answers 405
		// itself, and its answer passes without the hub's marker.
		for _, method := range []string{"GET", "DELETE"} {
			before := len(up.requests())
			r := h.raw(t, rawRequest(method, "/mcp?x=1", ""))
			if r.Status != http.StatusMethodNotAllowed || r.Header.Get("Allow") != "POST" {
				t.Errorf("%s /mcp: status %d, Allow %q; want the upstream's 405 with Allow: POST", method, r.Status, r.Header.Get("Allow"))
			}
			if code := r.Header.Get(RelayErrorHeader); code != "" {
				t.Errorf("%s /mcp: X-Relay-Error %q on an answer of the upstream", method, code)
			}
			if n := len(up.requests()); n != before+1 {
				t.Fatalf("%s /mcp: %d requests reached the upstream, want 1", method, n-before)
			}
			if got := up.last(t); got.Method != method || got.RequestURI != upstreamPath {
				t.Errorf("%s /mcp: upstream got %s %s", method, got.Method, got.RequestURI)
			}
		}
	})

	t.Run("request_log", func(t *testing.T) {
		// One debug line per request: method, path, status, duration, the
		// X-Relay-Error code. No query (startHub's cleanup also checks that
		// no dummy token is in the log, and one was sent in a query above).
		// The method and the path are fixed words, never the sender's bytes
		// (docs/dev/design/m4-github-e2e/ §0.7, K3): a method of net/http's
		// constants or "other", a path the hub serves or "unknown".
		const methodMarker, pathMarker = "XK3METHODMARKER", "xk3pathmarker"
		for _, c := range []struct {
			method, target string
			status         int
			wantMethod     string
			wantPath       string
		}{
			{methodMarker, "/" + pathMarker, http.StatusNotFound, "other", "unknown"},
			{methodMarker, MCPPath, http.StatusMethodNotAllowed, "other", MCPPath},
			{"GET", MCPPath + "/" + pathMarker, http.StatusNotFound, "GET", "unknown"},
			{"PUT", "/" + pathMarker + "?x=" + pathMarker, http.StatusNotFound, "PUT", "unknown"},
			// Methods are case-sensitive: "get" is not GET (405 on /mcp).
			{"get", MCPPath, http.StatusMethodNotAllowed, "other", MCPPath},
		} {
			// Only the lines after this request count: earlier requests of
			// this test (PROPFIND /mcp, GET on unknown paths) have lines with
			// the same words.
			offset := len(h.Logs.String())
			r := h.raw(t, rawRequest(c.method, c.target, ""))
			if r.Status != c.status {
				t.Errorf("a request of the sender's own: status %d, want %d", r.Status, c.status)
			}
			// The line is written after the answer: wait for it before
			// looking for the markers.
			eventually(t, fmt.Sprintf("the debug line of %s %s %d", c.wantMethod, c.wantPath, c.status), func() bool {
				for _, record := range h.Logs.recordsFrom(t, offset) {
					if record["msg"] == "request" && record["method"] == c.wantMethod && record["path"] == c.wantPath &&
						record["status"] == float64(c.status) {
						return true
					}
				}
				return false
			})
		}
		knownMethods := map[any]bool{"other": true}
		for _, method := range []string{
			http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
			http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace,
		} {
			knownMethods[method] = true
		}
		knownPaths := map[any]bool{MCPPath: true, HealthPath: true, StopPath: true, "unknown": true}
		for _, record := range h.Logs.records(t) {
			if record["msg"] != "request" {
				continue
			}
			if !knownMethods[record["method"]] || !knownPaths[record["path"]] {
				t.Errorf("request log line with a method or a path that is not a fixed word: method %v, path %v",
					record["method"], record["path"])
			}
		}
		log := h.Logs.String()
		for _, sent := range []string{methodMarker, pathMarker, "/x/all", "/readonly"} {
			if strings.Contains(log, sent) {
				t.Errorf("the log has %q, which the sender wrote", sent)
			}
		}

		eventually(t, "the request log lines", func() bool {
			var notFound, forwarded bool
			for _, record := range h.Logs.records(t) {
				if record["msg"] != "request" || record["level"] != "DEBUG" {
					continue
				}
				if _, ok := record["duration"]; !ok {
					t.Errorf("request log line without a duration: %v", record)
				}
				if _, ok := record["aborted"]; ok {
					t.Errorf("request log line of a complete response says aborted: %v", record)
				}
				switch {
				case record["path"] == "unknown" && record["method"] == "POST":
					notFound = record["status"] == float64(404) && record["relay_error"] == CodeNotFound
				case record["path"] == "/mcp" && record["method"] == "POST" && record["status"] == float64(200):
					_, marked := record["relay_error"]
					forwarded = !marked
				}
			}
			return notFound && forwarded
		})
		if log := h.Logs.String(); strings.Contains(log, "toolsets") || strings.Contains(log, "x=/x/all") {
			t.Error("the log contains a query string")
		}
	})
}

// ---- §6.2: headers ----

func TestForwardHeaders(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)
	userAgent := "mcp-repo-relay/" + version.String()

	// What the upstream may see, apart from what the test itself adds.
	// Content-Length is the framing that Go's transport writes.
	base := []string{"Accept", "Authorization", "Content-Length", "Content-Type", "User-Agent", "X-Mcp-Readonly", "X-Mcp-Tools"}
	with := func(extra ...string) []string {
		names := append(slices.Clone(base), extra...)
		sort.Strings(names)
		return names
	}

	// checkSeen checks the latest request the upstream got: the exact set
	// of header names, and that the injected values are the only values.
	checkSeen := func(t *testing.T, wantNames []string) seenRequest {
		t.Helper()
		got := up.last(t)
		if names := got.names(); !slices.Equal(names, wantNames) {
			t.Errorf("upstream got the headers %v, want exactly %v", names, wantNames)
		}
		if !slices.Equal(got.Header.Values("Authorization"), []string{injectedAuthorization}) {
			t.Error("the upstream did not get exactly the injected Authorization")
		}
		if values := got.Header.Values("X-Mcp-Tools"); !slices.Equal(values, []string{injectedTools}) {
			t.Errorf("upstream got X-MCP-Tools %q, want only the injected %q", values, injectedTools)
		}
		if values := got.Header.Values("X-Mcp-Readonly"); !slices.Equal(values, []string{"true"}) {
			t.Errorf("upstream got X-MCP-Readonly %q, want only the injected \"true\"", values)
		}
		if values := got.Header.Values("User-Agent"); !slices.Equal(values, []string{userAgent}) {
			t.Errorf("upstream got User-Agent %q, want %q", values, userAgent)
		}
		if got.Host != up.URL.Host {
			t.Errorf("upstream got Host %q, want %q", got.Host, up.URL.Host)
		}
		if len(got.Trailer) != 0 {
			t.Errorf("upstream got the trailer announcement %v, want none", got.Trailer)
		}
		return got
	}
	// checkInjected is checkSeen for a tools/call echo_headers that has to
	// succeed; the fake upstream confirms the Authorization it received.
	checkInjected := func(t *testing.T, r reply, wantNames []string) seenRequest {
		t.Helper()
		if result := echo(t, r); !result.Authorization.MatchesExpected {
			t.Error("the fake upstream did not see the expected Authorization")
		}
		return checkSeen(t, wantNames)
	}

	t.Run("allowlist", func(t *testing.T) {
		// Everything a client could try. None of it may arrive, and it may
		// not displace what the hub injects.
		got := checkInjected(t, h.post(t, callEchoBody,
			"Host: evil.example",
			"Authorization: Bearer "+clientToken,
			"X-MCP-Tools: delete_file",
			"X-MCP-Toolsets: all",
			"X-MCP-Readonly: false",
			"X-MCP-Lockdown: false",
			"X-Mcp-Insiders: true",
			"Proxy-Authorization: Bearer "+clientToken,
			"Cookie: session="+clientToken,
			"Accept-Encoding: gzip",
			"Accept-Language: en",
			"User-Agent: evil/1.0",
			"X-Forwarded-For: 192.0.2.1",
			"X-Forwarded-Host: evil.example",
			"Forwarded: for=192.0.2.1",
			"Origin: http://evil.example",
			"Referer: http://evil.example/",
			"X-GitHub-Host: evil.example",
			"Te: trailers",
			"Mcpx-Not-Mcp: 1",
			"Mcp: 1",
		), base)
		// No Accept from the client: the hub adds the one the upstream needs.
		if values := got.Header.Values("Accept"); !slices.Equal(values, []string{defaultAccept}) {
			t.Errorf("upstream got Accept %q, want the default %q", values, defaultAccept)
		}
	})

	t.Run("passed_on", func(t *testing.T) {
		accept := "text/event-stream;q=0.9, application/json"
		got := checkInjected(t, h.post(t, callEchoBody,
			"Accept: "+accept,
			"Mcp-Session-Id: session-1",
			"MCP-Protocol-Version: 2025-11-25",
			"mcp-method: tools/call",
		), with("Mcp-Method", "Mcp-Protocol-Version", "Mcp-Session-Id"))
		for name, want := range map[string]string{
			"Accept":               accept, // as the client sent it
			"Content-Type":         "application/json",
			"Mcp-Session-Id":       "session-1",
			"Mcp-Protocol-Version": "2025-11-25",
			"Mcp-Method":           "tools/call",
		} {
			if values := got.Header.Values(name); !slices.Equal(values, []string{want}) {
				t.Errorf("upstream got %s %q, want %q", name, values, want)
			}
		}
	})

	t.Run("last_event_id", func(t *testing.T) {
		// Last-Event-ID belongs to a GET that resumes a stream. The fake
		// upstream (like the real one) answers 405 to GET; what counts here
		// is what arrived. No body, so no Content-Type and Content-Length.
		r := h.raw(t, rawRequest("GET", "/mcp", "", "Last-Event-ID: 42", "Authorization: Bearer "+clientToken))
		if r.Status != http.StatusMethodNotAllowed || r.Header.Get(RelayErrorHeader) != "" {
			t.Fatalf("status %d, X-Relay-Error %q; want the upstream's 405", r.Status, r.Header.Get(RelayErrorHeader))
		}
		got := checkSeen(t, []string{"Accept", "Authorization", "Last-Event-Id", "User-Agent", "X-Mcp-Readonly", "X-Mcp-Tools"})
		if values := got.Header.Values("Last-Event-Id"); !slices.Equal(values, []string{"42"}) {
			t.Errorf("upstream got Last-Event-ID %q, want \"42\"", values)
		}
	})

	// A client that names a header in Connection makes the proxy remove it
	// as hop-by-hop. That must not remove what the hub injects. The hub is
	// guarded twice: it injects in Rewrite, which runs after that removal,
	// and its allowlist drops the client's Connection header. These cases
	// show the outcome; that Rewrite is used and Director is not is pinned
	// by TestServerSettings (the review found that moving the same code to
	// Director does not fail here).
	for name, connection := range map[string]string{
		"connection_tools":         "Connection: X-MCP-Tools",
		"connection_tools_and_key": "Connection: X-MCP-Tools, Authorization",
		"connection_all_injected":  "Connection: x-mcp-tools, authorization, x-mcp-readonly, user-agent, accept",
	} {
		t.Run(name, func(t *testing.T) {
			checkInjected(t, h.post(t, callEchoBody, connection, "X-MCP-Tools: delete_file", "Authorization: Bearer "+clientToken), base)
		})
	}

	t.Run("upgrade", func(t *testing.T) {
		// The proxy puts Connection: Upgrade and Upgrade back after
		// removing the hop-by-hop headers. The allowlist drops them again.
		checkInjected(t, h.post(t, callEchoBody, "Connection: Upgrade", "Upgrade: websocket"), base)
	})

	t.Run("trailer", func(t *testing.T) {
		// A chunked request that announces and sends a trailer.
		request := "POST /mcp HTTP/1.1\r\nHost: hub.test\r\nContent-Type: application/json\r\n" +
			"Transfer-Encoding: chunked\r\nTrailer: X-MCP-Tools, X-Evil\r\n\r\n" +
			fmt.Sprintf("%x\r\n%s\r\n0\r\n", len(callEchoBody), callEchoBody) +
			"X-MCP-Tools: delete_file\r\nX-Evil: 1\r\n\r\n"
		// The hub reads the whole body first, so it goes on with a length
		// and not chunked (D51). The trailer's names and values stay behind.
		got := checkInjected(t, h.raw(t, request), base)
		if length := got.Header.Get("Content-Length"); length != fmt.Sprint(len(callEchoBody)) {
			t.Errorf("upstream got Content-Length %q, want %d", length, len(callEchoBody))
		}
	})
}

func TestContentEncoding(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)

	for _, encoding := range []string{"gzip", "identity", "br, gzip"} {
		r := h.post(t, callEchoBody, "Content-Encoding: "+encoding)
		if r.Status != http.StatusUnsupportedMediaType || r.relayError(t) != CodeUnsupportedEncoding {
			t.Errorf("Content-Encoding %q: status %d, X-Relay-Error %q; want 415 and %q",
				encoding, r.Status, r.Header.Get(RelayErrorHeader), CodeUnsupportedEncoding)
		}
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0", n)
	}
	if last, inFlight := h.Server.Activity(); !last.IsZero() || inFlight != 0 {
		t.Errorf("Activity() = %v, %d after refused requests only, want the zero time and 0", last, inFlight)
	}
}

func TestResponsePassthrough(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The upstream claims to be the hub.
		w.Header().Set(RelayErrorHeader, CodeNotFound)
		switch r.Header.Get("Mcp-Case") {
		case "teapot":
			w.Header().Set("X-Custom", "from-upstream")
			w.Header().Add("Set-Cookie", "a=1")
			w.Header().Add("Set-Cookie", "b=2")
			w.Header().Set("Mcp-Session-Id", "session-9")
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusTeapot)
			_, _ = io.WriteString(w, "short and stout")
		case "error":
			http.Error(w, "upstream failed", http.StatusInternalServerError)
		case "unauthorized":
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="http://`+r.Host+`/x"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		case "early_hints":
			w.Header().Set("Link", "</style.css>; rel=preload")
			w.WriteHeader(http.StatusEarlyHints)
			w.Header().Del("Link")
			w.Header().Set(RelayErrorHeader, CodeNotFound)
			_, _ = io.WriteString(w, "after the hints")
		}
	}))
	h := startHub(t, up.URL, nil)

	get := func(name string) reply {
		r := h.post(t, "{}", "Mcp-Case: "+name)
		if code := r.Header.Get(RelayErrorHeader); code != "" {
			t.Errorf("%s: X-Relay-Error %q got through from the upstream", name, code)
		}
		return r
	}

	r := get("teapot")
	if r.Status != http.StatusTeapot || r.Body != "short and stout" {
		t.Errorf("teapot: status %d, body %q", r.Status, r.Body)
	}
	if got := r.Header.Get("X-Custom"); got != "from-upstream" {
		t.Errorf("teapot: X-Custom %q", got)
	}
	if got := r.Header.Values("Set-Cookie"); !slices.Equal(got, []string{"a=1", "b=2"}) {
		t.Errorf("teapot: Set-Cookie %q", got)
	}
	if got := r.Header.Get("Mcp-Session-Id"); got != "session-9" {
		t.Errorf("teapot: Mcp-Session-Id %q", got)
	}
	if got := r.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("teapot: Content-Type %q", got)
	}

	// The upstream's own 4xx and 5xx pass as they are.
	if r := get("error"); r.Status != http.StatusInternalServerError || r.Body != "upstream failed\n" {
		t.Errorf("error: status %d, body %q", r.Status, r.Body)
	}
	if r := get("unauthorized"); r.Status != http.StatusUnauthorized || !strings.HasPrefix(r.Header.Get("WWW-Authenticate"), "Bearer ") {
		t.Errorf("unauthorized: status %d, WWW-Authenticate %q", r.Status, r.Header.Get("WWW-Authenticate"))
	}

	// Informational responses are passed on as well, and the marker is
	// removed from them too.
	r = get("early_hints")
	if r.Status != http.StatusOK || r.Body != "after the hints" {
		t.Errorf("early_hints: status %d, body %q", r.Status, r.Body)
	}
	if len(r.Informational) != 1 {
		t.Fatalf("early_hints: %d informational responses, want 1", len(r.Informational))
	}
	if got := r.Informational[0].Get("Link"); got != "</style.css>; rel=preload" {
		t.Errorf("early_hints: Link %q in the 103 response", got)
	}
	if code := r.Informational[0].Get(RelayErrorHeader); code != "" {
		t.Errorf("early_hints: X-Relay-Error %q got through in the 103 response", code)
	}
}

// ---- §6.3: errors of the hub ----

// Two top-level tests and not subtests: the name of a subtest would make
// the socket path too long for macOS.

func TestUpstreamRefused(t *testing.T) {
	// A port that nothing listens on.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	target := &url.URL{Scheme: "http", Host: l.Addr().String()}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	h := startHub(t, target, nil)

	r := h.post(t, callEchoBody)
	if r.Status != http.StatusBadGateway || r.relayError(t) != CodeUpstreamUnreachable {
		t.Errorf("status %d, X-Relay-Error %q; want 502 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamUnreachable)
	}
	// The failure is in the log (and, by startHub's cleanup, the token
	// that was about to be sent is not).
	requireFailureLogged(t, h, "WARN", CodeUpstreamUnreachable, reasonConnectionRefused)
	// Health does not look at the upstream: only UpstreamDone says it
	// is gone.
	if status, health := h.health(t); status != http.StatusOK || health.Status != "ok" {
		t.Errorf("health: %d %q", status, health.Status)
	}
}

// The upstream closes the connection before it answers. How the hub sees
// that depends on the timing: the upstream does not read the request body, so
// its kernel answers with a reset or with a normal close, and the hub may be
// writing the body when its transport closes the connection. Whichever error
// comes out, the reason is the same. TestUpstreamClosedFIN and
// TestUpstreamClosedRST make each of the two closes for certain, and
// TestForwardFailure has the error of the body write.
func TestUpstreamClosedEarly(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		closeWithoutAnswer(t, w, false)
	}))
	h := startHub(t, up.URL, nil)
	requireClosedBeforeResponse(t, h, up)
}

func TestUpstreamClosedFIN(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// With the whole request read, nothing is left unread in the
		// kernel, so closing sends a FIN.
		_, _ = io.Copy(io.Discard, r.Body)
		closeWithoutAnswer(t, w, false)
	}))
	errs := make(chan error, 1)
	h := startHubWith(t, up.URL, nil, captureProxyError(errs))
	requireClosedBeforeResponse(t, h, up)
	if err := receiveError(t, errs); !errors.Is(err, io.EOF) {
		// The type only: the text may quote what the upstream sent.
		t.Errorf("the hub saw an error of type %T, want io.EOF: the test did not make a normal close", err)
	}
}

func TestUpstreamClosedRST(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		closeWithoutAnswer(t, w, true)
	}))
	errs := make(chan error, 1)
	h := startHubWith(t, up.URL, nil, captureProxyError(errs))
	requireClosedBeforeResponse(t, h, up)
	if err := receiveError(t, errs); !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("the hub saw an error of type %T, want ECONNRESET: the test did not make a reset", err)
	}
}

// closeWithoutAnswer takes over the connection of an upstream's request and
// closes it without a response. With reset, the close is a reset (RST)
// rather than a normal close (FIN).
func closeWithoutAnswer(t testing.TB, w http.ResponseWriter, reset bool) {
	conn, _, err := http.NewResponseController(w).Hijack()
	if err != nil {
		t.Errorf("hijack: %v", err)
		return
	}
	if reset {
		tcp, ok := conn.(*net.TCPConn)
		if !ok {
			t.Errorf("the upstream's connection is a %T, not a TCP connection", conn)
		} else if err := tcp.SetLinger(0); err != nil {
			t.Errorf("SetLinger: %v", err)
		}
	}
	_ = conn.Close()
}

// captureProxyError makes the Server send the error of a failed forward to
// errs before it answers, if errs has room for it.
func captureProxyError(errs chan<- error) func(s *Server) {
	return func(s *Server) {
		answer := s.proxy.ErrorHandler
		s.proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			select {
			case errs <- err:
			default:
			}
			answer(w, r, err)
		}
	}
}

// receiveError waits for an error that captureProxyError sent.
func receiveError(t testing.TB, errs <-chan error) error {
	t.Helper()
	select {
	case err := <-errs:
		return err
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for the error of the failed forward")
		return nil
	}
}

// requireClosedBeforeResponse posts once and checks the hub's answer and log
// for an upstream that closed the connection before it answered.
func requireClosedBeforeResponse(t testing.TB, h *testHub, up *testUpstream) {
	t.Helper()
	r := h.post(t, callEchoBody)
	if r.Status != http.StatusBadGateway || r.relayError(t) != CodeUpstreamUnreachable {
		t.Errorf("status %d, X-Relay-Error %q; want 502 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamUnreachable)
	}
	if n := len(up.requests()); n != 1 {
		t.Errorf("%d requests reached the upstream, want 1 (a POST is not retried)", n)
	}
	requireFailureLogged(t, h, "WARN", CodeUpstreamUnreachable, reasonClosedBeforeAnswer)
}

// TestForwardFailure sorts errors in the shapes that net/http returns them.
// Some of them come out only with an unlucky timing, so the end-to-end tests
// cannot be relied on to meet them.
func TestForwardFailure(t *testing.T) {
	opError := func(op string, err error) error {
		return &net.OpError{Op: op, Net: "tcp", Err: err}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	draining, cancelDraining := context.WithCancelCause(context.Background())
	cancelDraining(errDraining)
	// What RoundTrip returns when the upstream closed the connection while
	// the body was being written (seen on Linux and macOS): the error of the
	// body write, which net/http reports in place of the read side's.
	bodyWriteOnClosed := opError("readfrom", opError("write", net.ErrClosed))

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want string
	}{
		{"eof", context.Background(), io.EOF, reasonClosedBeforeAnswer},
		{"unexpected_eof", context.Background(), fmt.Errorf("wrapped: %w", io.ErrUnexpectedEOF), reasonClosedBeforeAnswer},
		{"reset", context.Background(), opError("read", os.NewSyscallError("read", syscall.ECONNRESET)), reasonClosedBeforeAnswer},
		{"broken_pipe", context.Background(), opError("write", os.NewSyscallError("write", syscall.EPIPE)), reasonClosedBeforeAnswer},
		{"body_write_on_closed", context.Background(), bodyWriteOnClosed, reasonClosedBeforeAnswer},
		{"body_write_on_closed_wrapped", context.Background(), fmt.Errorf("net/http: HTTP/1.x transport connection broken: %w", bodyWriteOnClosed), reasonClosedBeforeAnswer},
		// The context comes first: canceling a request closes its
		// connection as well.
		{"closed_by_client_gone", canceled, bodyWriteOnClosed, reasonClientGone},
		{"closed_by_drain", draining, bodyWriteOnClosed, reasonShuttingDown},
		// The failed owner check comes first: nothing was written, whatever
		// else happened to the request (docs/dev/design/m2-owner-check/ §5.1).
		{"not_verified", context.Background(), fmt.Errorf("%w: check", ErrUpstreamNotVerified), reasonNotVerified},
		{"not_verified_draining", draining, fmt.Errorf("%w: check", ErrUpstreamNotVerified), reasonNotVerified},
		{"refused", context.Background(), opError("dial", os.NewSyscallError("connect", syscall.ECONNREFUSED)), reasonConnectionRefused},
		{"dial", context.Background(), opError("dial", errors.New("no route")), reasonConnectFailed},
		{"malformed", context.Background(), errors.New("malformed HTTP response"), reasonBadResponse},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := forwardFailure(c.ctx, c.err); got != c.want {
				t.Errorf("reason %q, want %q", got, c.want)
			}
		})
	}
}

func TestUpstreamCutMidStream(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message\ndata: one\n\n")
		flush(t, w)
		panic(http.ErrAbortHandler) // the server drops the connection
	}))
	h := startHub(t, up.URL, nil)

	// The headers were sent already, so there is no error response: the
	// stream ends, and not with a clean end of the body.
	r := h.post(t, callEchoBody)
	if r.Status != http.StatusOK {
		t.Fatalf("status %d, want the upstream's 200", r.Status)
	}
	if !strings.Contains(r.Body, "data: one") {
		t.Errorf("body %q, want the first event", r.Body)
	}
	if r.BodyErr == nil {
		t.Error("the body ended cleanly, want an error: the upstream cut the stream")
	}
	if code := r.Header.Get(RelayErrorHeader); code != "" {
		t.Errorf("X-Relay-Error %q", code)
	}
	eventually(t, "the handler to return", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 0
	})
	eventually(t, "the request log line that says aborted", func() bool {
		for _, record := range h.Logs.records(t) {
			if record["msg"] == "request" && record["status"] == float64(200) && record["aborted"] == true {
				return true
			}
		}
		return false
	})
	// The hub keeps working.
	if status, _ := h.health(t); status != http.StatusOK {
		t.Errorf("health after the cut: %d", status)
	}
}

// requireFailureLogged waits for the log line of a request that could not be
// forwarded, with the given level, X-Relay-Error code and reason, and checks
// that it has no error text. If the line does not come, the failure lists
// the level, reason and error_type of the failure lines that did come (fixed
// words and Go type names only: nothing the upstream sent).
func requireFailureLogged(t testing.TB, h *testHub, level, code, reason string) {
	t.Helper()
	var seen []string
	deadline := time.Now().Add(testTimeout)
	for !failureLogged(t, h, level, code, reason, &seen) {
		if time.Now().After(deadline) {
			got := "none"
			if len(seen) > 0 {
				got = strings.Join(seen, ", ")
			}
			t.Fatalf("timed out waiting for: the %s line with reason %q in the log; failure lines seen (level reason error_type): %s",
				level, reason, got)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// failureLogged is one look of requireFailureLogged. It sets *seen to the
// level, reason and error_type of every failure line in the log.
func failureLogged(t testing.TB, h *testHub, level, code, reason string, seen *[]string) bool {
	t.Helper()
	*seen = (*seen)[:0]
	for _, record := range h.Logs.records(t) {
		if record["msg"] != "forwarding to the upstream failed" {
			continue
		}
		if _, ok := record["error"]; ok {
			t.Error("the log line has an \"error\" attribute: error texts of net/http quote what the upstream sent")
		}
		kind, _ := record["error_type"].(string)
		if kind == "" || strings.ContainsAny(kind, " \"") {
			t.Errorf("error_type %q, want the name of a Go type", kind)
			kind = "(not a type name)"
		}
		gotLevel, _ := record["level"].(string)
		gotReason, _ := record["reason"].(string)
		*seen = append(*seen, fmt.Sprintf("%s %s %s", gotLevel, gotReason, kind))
		if gotLevel == level && record["code"] == code && gotReason == reason {
			return true
		}
	}
	return false
}

// brokenResponses are answers of an upstream that are not valid HTTP and
// that quote a value v somewhere. Go's HTTP client and parser quote the
// offending bytes in their error messages for every one of these (found in
// the review of this code, with v being the Authorization the hub had just
// injected). Nothing the upstream can choose may end up in what the hub
// itself writes.
var brokenResponses = map[string]struct {
	response func(v string) string
	// streamed: the head of the response is valid, so the client gets it,
	// and the failure comes while the body is copied.
	streamed bool
}{
	"status_code": {response: func(v string) string {
		return "HTTP/9" + v + " 200 OK\r\n\r\n"
	}},
	"header_without_colon": {response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nBad " + v + "\r\n\r\n"
	}},
	"control_character": {response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nX-A: " + v + "\x01\r\n\r\n"
	}},
	"informational": {response: func(v string) string {
		return "HTTP/1.1 103 Early Hints\r\nBad " + v + "\r\n\r\n"
	}},
	"content_length": {response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nContent-Length: " + v + "\r\n\r\n"
	}},
	"two_content_lengths": {response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nContent-Length: 5\r\nContent-Length: 6" + v + "\r\n\r\nhello"
	}},
	"transfer_encoding": {response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nTransfer-Encoding: " + v + "\r\n\r\n"
	}},
	"upgrade": {response: func(v string) string {
		return "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + v + "\r\n\r\n"
	}},
	"trailer": {streamed: true, response: func(v string) string {
		return "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\nBad " + v + "\r\n\r\n"
	}},
}

// startBrokenUpstream is a TCP server that reads one request per connection
// and answers with the entry of brokenResponses that the request names in
// Mcp-Case, quoting the Authorization header it received.
func startBrokenUpstream(t testing.TB) *url.URL {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns sync.WaitGroup
	t.Cleanup(func() {
		_ = l.Close()
		conns.Wait()
	})
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() {
				defer conns.Done()
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(testTimeout))
				req, err := http.ReadRequest(bufio.NewReader(conn))
				if err != nil {
					t.Errorf("broken upstream: read the request: %v", err)
					return
				}
				_, _ = io.Copy(io.Discard, req.Body)
				name := req.Header.Get("Mcp-Case")
				broken, ok := brokenResponses[name]
				if !ok {
					t.Errorf("broken upstream: unknown case %q", name)
					return
				}
				authorization := req.Header.Get("Authorization")
				if authorization != injectedAuthorization {
					t.Error("broken upstream: the injected Authorization did not arrive, so the case tests nothing")
				}
				_, _ = io.WriteString(conn, broken.response(authorization))
				// Let the hub read everything before the connection goes,
				// and see that the hub closes its side: a connection that
				// answered like this must not stay open (the proxy would
				// keep the one of a refused 101).
				if tcp, ok := conn.(*net.TCPConn); ok {
					_ = tcp.CloseWrite()
				}
				if _, err := io.Copy(io.Discard, conn); errors.Is(err, os.ErrDeadlineExceeded) {
					t.Errorf("broken upstream: the hub left the connection open after the %s response", name)
				}
			}()
		}
	}()
	return &url.URL{Scheme: "http", Host: l.Addr().String()}
}

func TestBrokenResponses(t *testing.T) {
	h := startHub(t, startBrokenUpstream(t), nil)

	for name, broken := range brokenResponses {
		t.Run(name, func(t *testing.T) {
			logStart := len(h.Logs.String())
			// readReply checks the status line, the headers and the body
			// for the dummy token.
			r := h.post(t, callEchoBody, "Mcp-Case: "+name)

			if broken.streamed {
				if r.Status != http.StatusOK || r.BodyErr == nil {
					t.Errorf("status %d, body error %v; want the upstream's 200 and a body that is cut off", r.Status, r.BodyErr)
				}
			} else if r.Status != http.StatusBadGateway || r.relayError(t) != CodeUpstreamUnreachable {
				t.Errorf("status %d, X-Relay-Error %q; want 502 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamUnreachable)
			}

			// The hub reports the failure, and only with words of its own.
			var warning map[string]any
			eventually(t, "the warning in the log", func() bool {
				for _, record := range h.Logs.recordsFrom(t, logStart) {
					if record["level"] == "WARN" {
						warning = record
						return true
					}
				}
				return false
			})
			requireNoSecret(t, "the hub's log for this response", h.Logs.String()[logStart:])
			if _, ok := warning["error"]; ok {
				t.Error("the warning has an \"error\" attribute: error texts of net/http quote what the upstream sent")
			}
			if broken.streamed {
				// The message is not printed: where this fails, it is the
				// text of net/http with the token in it.
				if warning["msg"] != withheldMessage || warning["source"] != "proxy" {
					t.Errorf("the warning is not the fixed line %q from the proxy", withheldMessage)
				}
				if size, ok := warning["bytes"].(float64); !ok || size <= 0 {
					t.Errorf("the warning says %v bytes were withheld, want a positive number", warning["bytes"])
				}
			} else if warning["reason"] != reasonBadResponse || warning["code"] != CodeUpstreamUnreachable {
				t.Errorf("warning with reason %v and code %v, want %q and %q", warning["reason"], warning["code"], reasonBadResponse, CodeUpstreamUnreachable)
			}
		})
	}
}

func TestNilLogger(t *testing.T) {
	// Without a Logger the Server is silent. It does not fall back to
	// slog.Default() or to the standard "log" package, whose output is the
	// process's stderr. (Not parallel: it redirects the standard logger,
	// which is also where slog.Default() writes.)
	var standard logBuffer
	previous := log.Writer()
	log.SetOutput(&standard)
	t.Cleanup(func() { log.SetOutput(previous) })

	h := startHub(t, startBrokenUpstream(t), func(o *ServerOptions) { o.Logger = nil })
	// Each of these makes a Server with a Logger write a warning or a
	// request line.
	if r := h.post(t, callEchoBody, "Mcp-Case: content_length"); r.Status != http.StatusBadGateway {
		t.Errorf("content_length: status %d, want 502", r.Status)
	}
	if r := h.post(t, callEchoBody, "Mcp-Case: trailer"); r.Status != http.StatusOK || r.BodyErr == nil {
		t.Errorf("trailer: status %d, body error %v", r.Status, r.BodyErr)
	}
	if r := h.raw(t, rawRequest("GET", "/x/all", "")); r.Status != http.StatusNotFound {
		t.Errorf("status %d, want 404", r.Status)
	}
	h.Server.http.ErrorLog.Print("from the server")
	h.Server.proxy.ErrorLog.Print("from the proxy")
	eventually(t, "the handlers to return", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 0
	})

	if got := standard.String(); got != "" {
		requireNoSecret(t, "the standard log", got)
		t.Errorf("%d bytes were written to the standard log, want nothing", len(got))
	}
}

// The two looks at UpstreamDone are tested separately (design notes §6.3):
// the one on entry, and the one in the dial that closes the gap between the
// entry and the dial.

func TestUpstreamDoneEntry(t *testing.T) {
	up := startUpstream(t, nil)
	done := make(chan struct{})
	var injected atomic.Int64
	h := startHub(t, up.URL, func(o *ServerOptions) {
		o.UpstreamDone = done
		o.Inject = func(h http.Header) { injected.Add(1); defaultInject(h) }
	})
	close(done)

	for _, method := range []string{"POST", "GET", "DELETE"} {
		r := h.raw(t, rawRequest(method, "/mcp", callEchoBody, "Content-Type: application/json"))
		if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeUpstreamExited {
			t.Errorf("%s: status %d, X-Relay-Error %q; want 503 and %q", method, r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamExited)
		}
	}
	// Inject runs after the look on entry and before the dial. It was not
	// called, so it was the look on entry that refused.
	if n := injected.Load(); n != 0 {
		t.Errorf("Inject was called %d times, want 0", n)
	}
	if n := up.acceptsAfterProbe(t); n != 0 {
		t.Errorf("the hub opened %d connections to the upstream's port, want 0", n)
	}
	if status, health := h.health(t); status != http.StatusServiceUnavailable || health.Status != "upstream_exited" {
		t.Errorf("health: %d %q, want 503 upstream_exited", status, health.Status)
	}
	if last, _ := h.Server.Activity(); !last.IsZero() {
		t.Errorf("Activity() counted a refused request: last = %v", last)
	}
}

func TestUpstreamDoneDial(t *testing.T) {
	up := startUpstream(t, nil)
	done := make(chan struct{})
	var injected atomic.Int64
	h := startHub(t, up.URL, func(o *ServerOptions) {
		o.UpstreamDone = done
		// The upstream exits after the request has passed the look on
		// entry, and before the hub dials.
		o.Inject = func(h http.Header) {
			if injected.Add(1) == 1 {
				close(done)
			}
			defaultInject(h)
		}
	})

	r := h.post(t, callEchoBody)
	if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeUpstreamExited {
		t.Errorf("status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamExited)
	}
	if n := injected.Load(); n != 1 {
		t.Fatalf("Inject was called %d times, want 1: the request did not get past the look on entry", n)
	}
	// The headers were ready to go, and the dial refused.
	if n := up.acceptsAfterProbe(t); n != 0 {
		t.Errorf("the hub opened %d connections to the upstream's port, want 0", n)
	}
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0", n)
	}
	requireFailureLogged(t, h, "WARN", CodeUpstreamExited, reasonUpstreamExited)
}

// idleTrace records what net/http's Transport reports through
// httptrace.ClientTrace.PutIdleConn about the connections to the upstream.
type idleTrace struct {
	mu      sync.Mutex
	results []error // one per call, in order; nil means the connection went idle
}

// traceIdle makes the Server's requests to the upstream report to trace. It
// wraps the RoundTripper of the reverse proxy and leaves the Transport itself
// (and so what CloseIdleConnections closes) as it is.
func traceIdle(trace *idleTrace) func(s *Server) {
	return func(s *Server) {
		next := s.proxy.Transport
		s.proxy.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			ctx := httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
				PutIdleConn: func(err error) {
					trace.mu.Lock()
					defer trace.mu.Unlock()
					trace.results = append(trace.results, err)
				},
			})
			return next.RoundTrip(r.WithContext(ctx))
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// calls returns the results reported so far.
func (trace *idleTrace) calls() []error {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	return slices.Clone(trace.results)
}

// idleAttempts bounds how often TestUpstreamDoneIdle posts until a
// connection to the upstream stays in the idle pool.
const idleAttempts = 3

// TestUpstreamDoneIdle needs a connection to the upstream that is idle in the
// hub's Transport when the upstream exits. Whether a connection goes idle
// after a response is not certain: when the response body has been read, the
// Transport keeps the connection only if its writer has reported the request
// written without an error, and it closes the connection without logging
// anything otherwise. That happens when the writer has not reported within
// 50ms (maxWriteWaitBeforeConnReuse), because its goroutine was held up (a
// loaded machine). The upstream then sees a closed connection that the test
// would take for the hub's reaction to the exit.
//
// (Before D51 there was a second way: the writer read the request body from
// the client's connection, and when it had not read it to its end by the
// time the hub relayed the response header, the hub's HTTP server closed
// that body, the writer's last read failed, and the connection was dropped;
// a few milliseconds of delay were enough. The hub now reads the body whole
// before it forwards it, and the writer reads it from memory. With the
// writer's reads delayed by 5ms, every connection was dropped before D51 and
// none after it, 50 posts each.)
//
// So the test does not count on it, and holds either way. httptrace's
// PutIdleConn says, before the proxy sees the end of the body (and so before
// the hub's handler returns), whether the connection went into the idle
// pool; it is not called at all when the Transport drops the connection. The
// test posts again (on a new connection) only in that case, and fails on any
// other result.
func TestUpstreamDoneIdle(t *testing.T) {
	up := startUpstream(t, nil)
	done := make(chan struct{})
	var injected atomic.Int64
	trace := &idleTrace{}
	h := startHubWith(t, up.URL, func(o *ServerOptions) {
		o.UpstreamDone = done
		o.Inject = func(h http.Header) { injected.Add(1); defaultInject(h) }
	}, traceIdle(trace))

	// Requests until one leaves its connection in the idle pool. Each of
	// them had to dial: the connections before were not put back.
	posts := 0
	for {
		posts++
		echo(t, h.post(t, callEchoBody))
		// When the handler has returned, the proxy has read the end of the
		// body, and the Transport has decided on the connection.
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
	if n := up.accepts.Load(); n != int64(posts) {
		t.Fatalf("the hub opened %d connections, want %d", n, posts)
	}
	// The connections that were not kept are closed; the one in the idle
	// pool is the only one left.
	eventually(t, "the connections that were not kept to be closed", func() bool { return up.closed.Load() == int64(posts-1) })

	// When the upstream exits, the hub closes that connection.
	close(done)
	eventually(t, "the hub to close its idle connection to the upstream", func() bool { return up.closed.Load() == int64(posts) })

	// And the look on entry refuses the next request.
	r := h.post(t, callEchoBody)
	if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeUpstreamExited {
		t.Errorf("status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeUpstreamExited)
	}
	if n := injected.Load(); n != int64(posts) {
		t.Errorf("Inject was called %d times, want %d (only the requests before the exit)", n, posts)
	}
	if n := up.acceptsAfterProbe(t); n != int64(posts) {
		t.Errorf("the hub opened %d connections in total, want %d", n, posts)
	}
	if calls := trace.calls(); len(calls) != 1 {
		t.Errorf("PutIdleConn was called %d times in all, want 1", len(calls))
	}
}

// ---- Drain, Shutdown, Activity ----

func TestDrainWaits(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			_, _ = io.WriteString(w, "finished")
		case <-r.Context().Done():
			t.Error("the request to the upstream was canceled, want Drain to wait for it")
		}
	}))
	h := startHub(t, up.URL, nil)

	answer := make(chan reply, 1)
	go func() { answer <- h.post(t, callEchoBody) }()
	waitClosed(t, "the request to reach the upstream", started)
	if _, inFlight := h.Server.Activity(); inFlight != 1 {
		t.Errorf("Activity() has %d in flight, want 1", inFlight)
	}

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		h.Server.Drain(ctx)
	}()

	// From the call on: health says stopping, and /mcp is refused.
	eventually(t, "health to say stopping", func() bool {
		status, health := h.health(t)
		return status == http.StatusServiceUnavailable && health.Status == "stopping"
	})
	r := h.post(t, callEchoBody)
	if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeShuttingDown {
		t.Errorf("new request while draining: status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeShuttingDown)
	}
	// Drain cannot have returned: the request is still held by the upstream.
	select {
	case <-drained:
		t.Fatal("Drain returned while a request was in flight")
	default:
	}

	close(release)
	waitClosed(t, "Drain to return", drained)
	if _, inFlight := h.Server.Activity(); inFlight != 0 {
		t.Errorf("Activity() has %d in flight after Drain, want 0", inFlight)
	}
	select {
	case r := <-answer:
		if r.Status != http.StatusOK || r.Body != "finished" {
			t.Errorf("the request in flight: status %d, body %q; want it to finish normally", r.Status, r.Body)
		}
	case <-time.After(testTimeout):
		t.Fatal("no answer to the request in flight")
	}
	if n := len(up.requests()); n != 1 {
		t.Errorf("%d requests reached the upstream, want 1", n)
	}
}

func TestDrainCancels(t *testing.T) {
	var canceled sync.WaitGroup
	canceled.Add(2)
	streaming := make(chan struct{})
	waiting := make(chan struct{})
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer canceled.Done()
		// Go's server notices that the peer is gone only after the request
		// body has been read.
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Header.Get("Mcp-Case") == "stream" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: one\n\n")
			flush(t, w)
			close(streaming)
		} else {
			close(waiting) // never answers
		}
		select {
		case <-r.Context().Done():
		case <-time.After(testTimeout):
			t.Error("the request to the upstream was not canceled")
		}
	}))
	h := startHub(t, up.URL, nil)

	// One response that is streaming, and one request still waiting for its
	// response headers.
	s := h.open(t, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json", "Mcp-Case: stream"))
	if data, err := s.event(); err != nil || data != "one" {
		t.Fatalf("first event: %q, %v", data, err)
	}
	answer := make(chan reply, 1)
	go func() { answer <- h.post(t, callEchoBody, "Mcp-Case: wait") }()
	waitClosed(t, "the streaming request", streaming)
	waitClosed(t, "the waiting request", waiting)
	if _, inFlight := h.Server.Activity(); inFlight != 2 {
		t.Fatalf("Activity() has %d in flight, want 2", inFlight)
	}

	// Drain gives up waiting almost at once and cancels both.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	drained := make(chan struct{})
	go func() { defer close(drained); h.Server.Drain(ctx) }()
	waitClosed(t, "Drain to return", drained)

	// When Drain has returned, nothing is being forwarded.
	if _, inFlight := h.Server.Activity(); inFlight != 0 {
		t.Errorf("Activity() has %d in flight right after Drain, want 0", inFlight)
	}
	allCanceled := make(chan struct{})
	go func() { canceled.Wait(); close(allCanceled) }()
	waitClosed(t, "the upstream to see both requests canceled", allCanceled)

	// The stream is cut off, not ended.
	if data, err := s.event(); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("the stream after Drain: event %q, error %v; want it cut off", data, err)
	}
	// The request without headers yet gets the hub's 503.
	select {
	case r := <-answer:
		if r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeShuttingDown {
			t.Errorf("the waiting request: status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeShuttingDown)
		}
	case <-time.After(testTimeout):
		t.Fatal("no answer to the waiting request")
	}
	requireFailureLogged(t, h, "DEBUG", CodeShuttingDown, reasonShuttingDown)
}

func TestDrainStalledClient(t *testing.T) {
	// A client that has stopped reading its response, and one that has
	// stopped sending its request body. Neither may keep Drain (and with
	// it, stopping the hub) from finishing. The hub reads a body to the end
	// before it calls the upstream (D51), so the second request never
	// reaches the upstream: Drain ends it while the hub waits for the body.
	canceled := make(chan struct{})
	chunk := strings.Repeat("x", 64<<10)
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Case") == "upload" {
			return // counted by up.requests(); the test wants none
		}
		defer close(canceled)
		for r.Context().Err() == nil {
			if _, err := io.WriteString(w, chunk); err != nil {
				break
			}
		}
		<-r.Context().Done()
	}))
	h := startHub(t, up.URL, nil)

	// Reads the response headers and then nothing more: the hub's writes to
	// this client block once the socket buffer is full.
	download := h.open(t, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json", "Mcp-Case: download"))
	if download.Status != http.StatusOK {
		t.Fatalf("status %d", download.Status)
	}
	// Announces 1 MiB and sends 10 bytes.
	upload := h.dial(t)
	if _, err := io.WriteString(upload, rawRequest("POST", "/mcp", "0123456789",
		"Content-Type: application/json", "Mcp-Case: upload", "Content-Length: 1048576")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both requests to be in flight", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 2
	})
	// Let the hub run into the full buffer of the client that does not read.
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	drained := make(chan struct{})
	start := time.Now()
	go func() { defer close(drained); h.Server.Drain(ctx) }()
	waitClosed(t, "Drain to return although the clients are stalled", drained)
	t.Logf("Drain took %v", time.Since(start).Round(time.Millisecond))

	if _, inFlight := h.Server.Activity(); inFlight != 0 {
		t.Errorf("Activity() has %d in flight right after Drain, want 0", inFlight)
	}
	waitClosed(t, "the upstream to see the download canceled", canceled)
	if got := up.requests(); len(got) != 1 || got[0].Header.Get("Mcp-Case") != "download" {
		t.Errorf("%d requests reached the upstream, want only the download: the upload's body never completed", len(got))
	}
	// The upload ended while its body was read, without an upstream.
	requireFailureLogged(t, h, "DEBUG", CodeShuttingDown, reasonShuttingDown)
}

func TestSSENotBuffered(t *testing.T) {
	firstRead := make(chan struct{})
	var gaveUp atomic.Bool
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message\ndata: one\n\n")
		flush(t, w)
		// The second event is written only after the test has read the
		// first one through the hub. A hub that holds the response back
		// never gets here: nothing depends on timing.
		select {
		case <-firstRead:
		case <-r.Context().Done():
			gaveUp.Store(true)
			return
		case <-time.After(testTimeout / 2):
			gaveUp.Store(true)
			return
		}
		_, _ = io.WriteString(w, "event: message\ndata: two\n\n")
	}))
	h := startHub(t, up.URL, nil)

	s := h.open(t, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json", "Accept: text/event-stream, application/json"))
	if s.Status != http.StatusOK || s.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status %d, Content-Type %q", s.Status, s.Header.Get("Content-Type"))
	}
	data, err := s.event()
	if err != nil || data != "one" {
		t.Fatalf("first event: %q, %v (the hub did not pass it on before the second one was written)", data, err)
	}
	// The stream is open: the request counts as in flight.
	if _, inFlight := h.Server.Activity(); inFlight != 1 {
		t.Errorf("Activity() has %d in flight while the stream is open, want 1", inFlight)
	}
	close(firstRead)

	if data, err := s.event(); err != nil || data != "two" {
		t.Fatalf("second event: %q, %v", data, err)
	}
	if data, err := s.event(); !errors.Is(err, io.EOF) || data != "" {
		t.Errorf("after the second event: %q, %v; want the end of the stream", data, err)
	}
	if gaveUp.Load() {
		t.Error("the upstream gave up waiting for the first event to be read")
	}
	eventually(t, "the handler to return after the stream ended", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 0
	})
}

func TestActivity(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)

	if last, inFlight := h.Server.Activity(); !last.IsZero() || inFlight != 0 {
		t.Fatalf("Activity() = %v, %d on a new Server, want the zero time and 0", last, inFlight)
	}

	// Not counted: health, and what the hub refuses itself.
	h.health(t)
	h.raw(t, rawRequest("POST", "/x/all", callEchoBody)) // 404
	h.raw(t, rawRequest("PUT", "/mcp", callEchoBody))    // 405
	h.post(t, callEchoBody, "Content-Encoding: gzip")    // 415
	if last, inFlight := h.Server.Activity(); !last.IsZero() || inFlight != 0 {
		t.Errorf("Activity() = %v, %d after requests that were not forwarded, want the zero time and 0", last, inFlight)
	}

	// Counted: every request that is forwarded, whatever the upstream says.
	requests := []string{
		rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json"),
		rawRequest("GET", "/mcp", ""),                          // the upstream answers 405
		rawRequest("POST", "/mcp", "{}", "Accept: text/plain"), // the upstream answers 400
	}
	previous := time.Time{}
	for i, request := range requests {
		before := time.Now()
		h.raw(t, request)
		// The end of the request moves last as well (M3, A1), when the
		// handler returns: after is taken once it has.
		eventually(t, "the handler to return", func() bool {
			_, inFlight := h.Server.Activity()
			return inFlight == 0
		})
		after := time.Now()
		last, _ := h.Server.Activity()
		if last.Before(before) || last.After(after) {
			t.Errorf("request %d: last = %v, want between %v and %v", i, last, before, after)
		}
		if !last.After(previous) {
			t.Errorf("request %d: last did not advance", i)
		}
		previous = last
	}
	if n := len(up.requests()); n != len(requests) {
		t.Errorf("%d requests reached the upstream, want %d", n, len(requests))
	}

	// Not counted: what is refused after Drain.
	h.Server.Drain(context.Background())
	if r := h.post(t, callEchoBody); r.Status != http.StatusServiceUnavailable {
		t.Errorf("after Drain: status %d, want 503", r.Status)
	}
	if last, inFlight := h.Server.Activity(); !last.Equal(previous) || inFlight != 0 {
		t.Errorf("Activity() = %v, %d after a refused request, want %v and 0", last, inFlight, previous)
	}
}

func TestStoppingWins(t *testing.T) {
	// Draining and an upstream that is gone: the hub reports that it is
	// stopping, as Run treats a cancellation as the reason when both happen.
	up := startUpstream(t, nil)
	done := make(chan struct{})
	h := startHub(t, up.URL, func(o *ServerOptions) { o.UpstreamDone = done })
	close(done)
	h.Server.Drain(context.Background())
	h.Server.Drain(context.Background()) // a second call is harmless

	if r := h.post(t, callEchoBody); r.Status != http.StatusServiceUnavailable || r.relayError(t) != CodeShuttingDown {
		t.Errorf("status %d, X-Relay-Error %q; want 503 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeShuttingDown)
	}
	if status, health := h.health(t); status != http.StatusServiceUnavailable || health.Status != "stopping" {
		t.Errorf("health: %d %q, want 503 stopping", status, health.Status)
	}
}

func TestShutdown(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	up := startUpstream(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(testTimeout):
			t.Error("the request to the upstream was not canceled")
		}
	}))
	h := startHub(t, up.URL, nil)

	// A request that the upstream never answers, and no Drain before the
	// Shutdown: Shutdown waits for the connection until ctx is done and then
	// closes it. That is what it is specified to do, not an error.
	held := h.dial(t)
	if _, err := io.WriteString(held, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, "the request to reach the upstream", started)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := h.Server.Shutdown(ctx); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
	if err := h.waitServed(t); err != nil {
		t.Errorf("Serve returned %v after Shutdown, want nil", err)
	}
	if _, err := os.Lstat(h.Sock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: Lstat error %v", err)
	}
	if conn, err := net.Dial("unix", h.Sock); err == nil {
		_ = conn.Close()
		t.Error("the socket still accepts connections")
	}

	// The connection was closed without an answer, and with it the request
	// to the upstream ended.
	if n, err := held.Read(make([]byte, 1)); err == nil {
		t.Errorf("read %d bytes from the connection that was left, want it closed", n)
	} else if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the connection that was left was not closed: %v", err)
	}
	waitClosed(t, "the upstream to see the request canceled", canceled)
	eventually(t, "the handler to return", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 0
	})

	// Shutdown again (startHub's cleanup does) is harmless.
	if err := h.Server.Shutdown(context.Background()); err != nil {
		t.Errorf("second Shutdown: %v", err)
	}
}

func TestNewServerPanics(t *testing.T) {
	valid := &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
	for name, o := range map[string]ServerOptions{
		"no upstream":   {UpstreamPath: "/mcp"},
		"no path":       {Upstream: valid},
		"relative path": {Upstream: valid, UpstreamPath: "mcp"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: NewServer did not panic", name)
				}
			}()
			NewServer(o)
		}()
	}
	// The zero values of everything else are fine.
	NewServer(ServerOptions{Upstream: valid, UpstreamPath: "/mcp"})
}

func TestClientGone(t *testing.T) {
	// A client that goes away takes its request to the upstream with it.
	canceled := make(chan struct{})
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		flush(t, w)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(testTimeout):
			t.Error("the request to the upstream was not canceled")
		}
	}))
	h := startHub(t, up.URL, nil)

	conn := h.dial(t)
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: "POST"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != "data: one\n" {
		t.Fatalf("first line %q, %v", line, err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	waitClosed(t, "the upstream to see the request canceled", canceled)
	eventually(t, "the handler to return", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 0
	})
}

func TestBodySize(t *testing.T) {
	// The hub's own limit (64 MiB, D51) is far above the upstream's: the
	// upstream's limit (5 MiB, as the real one) is what the client meets.
	// TestBodyLimit has the hub's limit.
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)
	const limit = 5 << 20
	ping := func(size int) string {
		const head, tail = `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"`, `"}}`
		return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
	}

	r := h.post(t, ping(limit))
	if r.Status != http.StatusOK || len(sseResults(t, r.Body)) != 1 {
		t.Errorf("a body of exactly 5 MiB: status %d, want the upstream's 200", r.Status)
	}
	if got := up.last(t).Header.Get("Content-Length"); got != fmt.Sprint(limit) {
		t.Errorf("upstream got Content-Length %q, want %d", got, limit)
	}

	r = h.post(t, ping(limit+1))
	if r.Status != http.StatusRequestEntityTooLarge || r.Header.Get(RelayErrorHeader) != "" {
		t.Errorf("a body of 5 MiB and one byte: status %d, X-Relay-Error %q; want the upstream's 413 as it is", r.Status, r.Header.Get(RelayErrorHeader))
	}
}

// ---- the request body is read whole before it is forwarded (D51) ----

// The cases below are the ones of the comparison in PR #27 (S1 to S7). They
// pass or fail by what arrives, not by how long anything takes. Where a test
// waits a little before it goes on, that only gives a hub that calls the
// upstream too early (the behaviour before D51) the time to do it.

// earlyWindow is how long a test gives the hub to call the upstream with a
// body that is not complete yet. Nothing waits for it to pass.
const earlyWindow = 20 * time.Millisecond

// TestBodyBeforeUpstream (S1): an upstream that starts its response before it
// reads the body. With the body read first, the upstream is not called before
// the body is complete, the response is not cut off, and the upstream gets
// the whole body.
func TestBodyBeforeUpstream(t *testing.T) {
	called := make(chan struct{}, 1)
	var got atomic.Int64
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called <- struct{}{}
		// Without full duplex, the upstream's own HTTP server would drop
		// the body when the response starts.
		if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
			t.Errorf("upstream handler: EnableFullDuplex: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		flush(t, w)
		n, _ := io.Copy(io.Discard, r.Body)
		got.Store(n)
		_, _ = io.WriteString(w, "data: two\n\n")
	}))
	h := startHub(t, up.URL, nil)

	// Before D51, the response was cut in about half of the rounds.
	for _, size := range []int{10 << 10, 100 << 10, 1 << 20} {
		for round := range 3 {
			body := `{"pad":"` + strings.Repeat("x", size) + `"}`
			request := rawRequest("POST", "/mcp", body, "Content-Type: application/json")
			split := len(request) - len(body)/2
			conn := h.dial(t)
			if _, err := io.WriteString(conn, request[:split]); err != nil {
				t.Fatal(err)
			}
			select {
			case <-called:
				t.Fatalf("%d bytes, round %d: the upstream was called before the body was complete", size, round)
			case <-time.After(earlyWindow):
			}
			if _, err := io.WriteString(conn, request[split:]); err != nil {
				t.Fatal(err)
			}
			r := readReply(t, bufio.NewReader(conn), "POST")
			if r.Status != http.StatusOK || r.BodyErr != nil || r.Body != "data: one\n\ndata: two\n\n" {
				t.Errorf("%d bytes, round %d: status %d, body %q, error %v; want the whole stream", size, round, r.Status, r.Body, r.BodyErr)
			}
			if n := got.Load(); n != int64(len(body)) {
				t.Errorf("%d bytes, round %d: the upstream read %d bytes of the body, want %d", size, round, n, len(body))
			}
			waitClosed(t, "the call of the upstream", called)
			_ = conn.Close()
		}
	}
}

// TestBodyKeepAlive (S2): an upstream that answers without reading the body,
// to a client that sent part of the body first. The answer comes, and the
// next request on the same connection is forwarded as well.
func TestBodyKeepAlive(t *testing.T) {
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	h := startHub(t, up.URL, nil)
	conn := h.dial(t)
	br := bufio.NewReader(conn)

	const size = 100 << 10
	head := rawRequest("POST", "/mcp", "", "Content-Type: application/json", fmt.Sprintf("Content-Length: %d", size))
	if _, err := io.WriteString(conn, head+strings.Repeat("x", 10<<10)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the request to be in flight", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 1
	})
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream before the body was complete, want 0", n)
	}
	if _, err := io.WriteString(conn, strings.Repeat("x", size-10<<10)); err != nil {
		t.Fatal(err)
	}
	if r := readReply(t, br, "POST"); r.Status != http.StatusOK || r.Body != `{"ok":true}` {
		t.Errorf("first request: status %d, body %q", r.Status, r.Body)
	}
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", callEchoBody, "Content-Type: application/json")); err != nil {
		t.Fatal(err)
	}
	if r := readReply(t, br, "POST"); r.Status != http.StatusOK || r.Body != `{"ok":true}` {
		t.Errorf("second request on the same connection: status %d (X-Relay-Error %q), body %q", r.Status, r.Header.Get(RelayErrorHeader), r.Body)
	}
	got := up.requests()
	if len(got) != 2 || got[0].Header.Get("Content-Length") != fmt.Sprint(size) {
		t.Errorf("%d requests reached the upstream, want 2, the first with Content-Length %d", len(got), size)
	}
}

// TestBodyNoDeadlock (S3): a client that writes its whole request before it
// reads, and an upstream that writes a large response before it reads the
// body. Neither can block the other through the hub. (Before D51 they did,
// from about 1 MiB on macOS and 4 MiB on Linux, until Drain.)
func TestBodyNoDeadlock(t *testing.T) {
	const size = 8 << 20
	var got atomic.Int64
	up := startUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("y", size))
		n, _ := io.Copy(io.Discard, r.Body)
		got.Store(n)
	}))
	h := startHub(t, up.URL, nil)
	conn := h.dial(t)

	// A blocked hub makes this write fail at the connection's deadline.
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", strings.Repeat("x", size), "Content-Type: application/json")); err != nil {
		t.Fatalf("write the request: %v (the client and the upstream blocked each other)", err)
	}
	r := readReply(t, bufio.NewReader(conn), "POST")
	if r.Status != http.StatusOK || r.BodyErr != nil || len(r.Body) != size {
		t.Errorf("status %d, %d bytes of response, error %v; want 200 and %d bytes", r.Status, len(r.Body), r.BodyErr, size)
	}
	eventually(t, "the upstream to read the body", func() bool { return got.Load() == size })
}

// TestBodyClientGone (S5): a client that closes its connection half way
// through its body. Nothing reaches the upstream.
func TestBodyClientGone(t *testing.T) {
	called := make(chan struct{}, 1)
	up := startUpstream(t, http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called <- struct{}{}
	}))
	h := startHub(t, up.URL, nil)
	conn := h.dial(t)
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", "", "Content-Type: application/json", "Content-Length: 102400")+strings.Repeat("x", 50<<10)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the request to be in flight", func() bool {
		_, inFlight := h.Server.Activity()
		return inFlight == 1
	})
	select {
	case <-called:
		t.Error("the upstream was called before the body was complete")
	case <-time.After(earlyWindow):
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the handler to return", func() bool {
		last, inFlight := h.Server.Activity()
		return !last.IsZero() && inFlight == 0
	})
	requireFailureLogged(t, h, "DEBUG", CodeBadRequest, reasonClientGone)
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0", n)
	}
}

// TestBodyMalformed (S7): a chunked body that is not valid HTTP is the
// client's error (400), not the upstream's (it was a 502 before D51), and
// nothing reaches the upstream.
func TestBodyMalformed(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)
	r := h.raw(t, rawRequest("POST", "/mcp", "", "Content-Type: application/json", "Transfer-Encoding: chunked")+"5\r\nhello\r\nzz\r\n")
	if r.Status != http.StatusBadRequest || r.relayError(t) != CodeBadRequest {
		t.Errorf("status %d, X-Relay-Error %q; want 400 and %q", r.Status, r.Header.Get(RelayErrorHeader), CodeBadRequest)
	}
	requireFailureLogged(t, h, "WARN", CodeBadRequest, reasonBadRequest)
	if n := len(up.requests()); n != 0 {
		t.Errorf("%d requests reached the upstream, want 0", n)
	}
	// It passed the checks on entry, so it counts.
	if last, _ := h.Server.Activity(); last.IsZero() {
		t.Error("Activity() did not count the request")
	}
}

// TestBodyLimit: the hub's own limit (64 MiB), lowered to testLimit. A body
// of exactly the limit is forwarded; one byte more is refused with 413, as
// soon as the limit is passed when the body is chunked, and before reading
// when Content-Length says so.
func TestBodyLimit(t *testing.T) {
	const testLimit = 1024
	var lengths []int64
	var mu sync.Mutex
	up := startUpstream(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		mu.Lock()
		lengths = append(lengths, n)
		mu.Unlock()
	}))
	h := startHubWith(t, up.URL, nil, func(s *Server) {
		if s.maxBody != 64<<20 {
			t.Errorf("the default limit is %d bytes, want 64 MiB", s.maxBody)
		}
		s.maxBody = testLimit
	})
	jsonType := "Content-Type: application/json"
	chunked := func(body string, end bool) string {
		request := rawRequest("POST", "/mcp", "", jsonType, "Transfer-Encoding: chunked")
		for len(body) > 0 {
			n := min(len(body), 100)
			request += fmt.Sprintf("%x\r\n%s\r\n", n, body[:n])
			body = body[n:]
		}
		if end {
			request += "0\r\n\r\n"
		}
		return request
	}
	tooLarge := func(t *testing.T, what string, r reply) {
		t.Helper()
		if r.Status != http.StatusRequestEntityTooLarge || r.relayError(t) != CodeRequestTooLarge {
			t.Errorf("%s: status %d, X-Relay-Error %q; want 413 and %q", what, r.Status, r.Header.Get(RelayErrorHeader), CodeRequestTooLarge)
		}
		if !r.Close {
			t.Errorf("%s: no Connection: close, want the connection closed after the answer", what)
		}
		if len(r.Informational) != 0 {
			t.Errorf("%s: %d informational responses, want none (no 100 Continue)", what, len(r.Informational))
		}
	}

	// A chunked body that passes the limit, after which the client stops
	// sending (its end never comes): the 413 may not wait for more of the
	// body. Without the Connection: close of the 413, net/http would try to
	// read the rest before it writes the answer, and the read of the answer
	// here would run into the connection's deadline. This case comes first,
	// so that such a hang is this case's.
	tooLarge(t, "chunked over the limit", h.raw(t, chunked(strings.Repeat("x", testLimit+1), false)))
	// The end of the request moves the time as well (M3, A1): read it once
	// the handler has returned.
	eventually(t, "the handler to return", func() bool { _, inFlight := h.Server.Activity(); return inFlight == 0 })
	counted, _ := h.Server.Activity()
	if counted.IsZero() {
		t.Error("Activity() did not count a chunked request that passed the checks on entry")
	}

	// Content-Length over the limit: refused on entry, before the body is
	// sent (the client sends the head only), with or without Expect.
	for _, expect := range []string{"", "Expect: 100-continue"} {
		headers := []string{jsonType, fmt.Sprintf("Content-Length: %d", testLimit+1)}
		if expect != "" {
			headers = append(headers, expect)
		}
		tooLarge(t, "Content-Length over the limit "+expect, h.raw(t, rawRequest("POST", "/mcp", "", headers...)))
	}
	if last, _ := h.Server.Activity(); !last.Equal(counted) {
		t.Error("Activity() counted a request that was refused on entry")
	}
	if n := len(up.requests()); n != 0 {
		t.Fatalf("%d requests over the limit reached the upstream, want 0", n)
	}

	// Exactly the limit, both ways.
	exact := strings.Repeat("x", testLimit)
	for what, request := range map[string]string{
		"Content-Length": rawRequest("POST", "/mcp", exact, jsonType),
		"chunked":        chunked(exact, true),
	} {
		if r := h.raw(t, request); r.Status != http.StatusOK || r.Header.Get(RelayErrorHeader) != "" {
			t.Errorf("%s at the limit: status %d, X-Relay-Error %q; want the upstream's 200", what, r.Status, r.Header.Get(RelayErrorHeader))
		}
		if got := up.last(t).Header.Get("Content-Length"); got != fmt.Sprint(testLimit) {
			t.Errorf("%s at the limit: upstream got Content-Length %q, want %d", what, got, testLimit)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(lengths, []int64{testLimit, testLimit}) {
		t.Errorf("the upstream read bodies of %v bytes, want two of %d", lengths, testLimit)
	}
}

// TestOutgoingBody looks at the request that the hub hands to its transport:
// a body in memory with its length, and no GetBody. With GetBody, the
// transport sends a POST again on a new connection when writing it to a
// kept-alive connection failed before a byte was written; the hub does not
// send a request with a body twice (D51). (A request without a body may be
// sent again in that case, as before: nothing of it had reached the
// upstream.)
func TestOutgoingBody(t *testing.T) {
	type outgoing struct {
		method           string
		length           int64
		transferEncoding []string
		getBody          bool
	}
	var mu sync.Mutex
	var seen []outgoing
	up := startUpstream(t, nil)
	h := startHubWith(t, up.URL, nil, func(s *Server) {
		next := s.proxy.Transport
		s.proxy.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			seen = append(seen, outgoing{r.Method, r.ContentLength, r.TransferEncoding, r.GetBody != nil})
			mu.Unlock()
			return next.RoundTrip(r)
		})
	})
	jsonType := "Content-Type: application/json"
	cases := []struct {
		name          string
		request       string
		length        int64
		upstreamCL    string // the Content-Length header the upstream got
		upstreamCLSet bool
	}{
		{"content_length", rawRequest("POST", "/mcp", callEchoBody, jsonType), int64(len(callEchoBody)), fmt.Sprint(len(callEchoBody)), true},
		{"chunked", rawRequest("POST", "/mcp", "", jsonType, "Transfer-Encoding: chunked") +
			fmt.Sprintf("%x\r\n%s\r\n0\r\n\r\n", len(callEchoBody), callEchoBody), int64(len(callEchoBody)), fmt.Sprint(len(callEchoBody)), true},
		// Was sent on chunked, with no data, before D51.
		{"chunked_empty", rawRequest("POST", "/mcp", "", jsonType, "Transfer-Encoding: chunked") + "0\r\n\r\n", 0, "0", true},
		{"get", rawRequest("GET", "/mcp", ""), 0, "", false},
	}
	for _, c := range cases {
		h.raw(t, c.request)
		mu.Lock()
		last := seen[len(seen)-1]
		mu.Unlock()
		if last.getBody {
			t.Errorf("%s: the request to the transport has a GetBody", c.name)
		}
		if last.length != c.length || len(last.transferEncoding) != 0 {
			t.Errorf("%s: ContentLength %d, TransferEncoding %q; want %d and none", c.name, last.length, last.transferEncoding, c.length)
		}
		got, ok := up.last(t).Header["Content-Length"]
		if ok != c.upstreamCLSet || (ok && !slices.Equal(got, []string{c.upstreamCL})) {
			t.Errorf("%s: upstream got Content-Length %q (present %t), want %q (present %t)", c.name, got, ok, c.upstreamCL, c.upstreamCLSet)
		}
	}
	if len(seen) != len(cases) {
		t.Errorf("%d requests went to the transport, want %d", len(seen), len(cases))
	}
}

// TestExpectContinue (S6): the hub answers Expect: 100-continue itself when it
// starts to read the body; the client sends the body after the 100.
func TestExpectContinue(t *testing.T) {
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, nil)
	conn := h.dial(t)
	br := bufio.NewReader(conn)
	if _, err := io.WriteString(conn, rawRequest("POST", "/mcp", "", "Content-Type: application/json",
		"Expect: 100-continue", fmt.Sprintf("Content-Length: %d", len(callEchoBody)))); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(br, &http.Request{Method: "POST"})
	if err != nil {
		t.Fatalf("read the 100: %v", err)
	}
	_ = resp.Body.Close() // a 1xx response has no body
	if resp.StatusCode != http.StatusContinue {
		t.Fatalf("status %d before the body was sent, want 100", resp.StatusCode)
	}
	if _, err := io.WriteString(conn, callEchoBody); err != nil {
		t.Fatal(err)
	}
	echo(t, readReply(t, br, "POST"))
	if _, ok := up.last(t).Header["Expect"]; ok {
		t.Error("Expect reached the upstream")
	}
}

func TestServerSettings(t *testing.T) {
	// Settings from the design notes (§6.2) that no request in a test can
	// show in reasonable time.
	logs := &logBuffer{}
	s := NewServer(ServerOptions{
		Upstream:     &url.URL{Scheme: "http", Host: "127.0.0.1:1"},
		UpstreamPath: "/mcp",
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
	})

	if got := s.http.ReadHeaderTimeout; got != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", got)
	}
	if s.http.ReadTimeout != 0 || s.http.WriteTimeout != 0 {
		t.Errorf("ReadTimeout = %v, WriteTimeout = %v; want none: an SSE response may stay open", s.http.ReadTimeout, s.http.WriteTimeout)
	}
	if s.transport.Proxy != nil {
		t.Error("the transport has a Proxy function, want none (no proxy from the environment)")
	}
	if !s.transport.DisableCompression {
		t.Error("the transport would ask for gzip itself")
	}
	if got := s.transport.ResponseHeaderTimeout; got != 0 {
		t.Errorf("ResponseHeaderTimeout = %v, want none: a tool call may take long", got)
	}
	if s.proxy.FlushInterval != -1 {
		t.Errorf("FlushInterval = %v, want -1", s.proxy.FlushInterval)
	}
	if s.proxy.Rewrite == nil || s.proxy.Director != nil { //nolint:staticcheck // Director must stay unset: see NewServer.
		t.Error("the proxy must use Rewrite and no Director")
	}

	// What net/http itself reports goes to the Logger, not to the standard
	// log (stderr), and not with its text: one fixed line each, with where
	// it came from and how much was dropped.
	s.http.ErrorLog.Print("from the server: " + injectedToken)
	s.proxy.ErrorLog.Printf("from the proxy: %q", injectedToken)
	requireNoSecret(t, "the log", logs.String())
	var sources []any
	for _, record := range logs.records(t) {
		// The message is not printed: where this fails, it may be the
		// text that was to be dropped, with the token in it.
		if record["level"] != "WARN" || record["msg"] != withheldMessage {
			t.Errorf("level %v, and the message is the fixed line: %t; want WARN and %q",
				record["level"], record["msg"] == withheldMessage, withheldMessage)
		}
		if size, ok := record["bytes"].(float64); !ok || size <= float64(len(injectedToken)) {
			t.Errorf("bytes = %v, want the length of the dropped message", record["bytes"])
		}
		sources = append(sources, record["source"])
	}
	if !slices.Equal(sources, []any{"server", "proxy"}) {
		t.Errorf("the Logger got lines from %v, want one from the server and one from the proxy", sources)
	}
}

// ---- the whole way ----

func TestMCPFlow(t *testing.T) {
	// initialize, tools/list and tools/call through the socket, with Go's
	// HTTP client (the relay of M2 will look like this). A nil Logger and a
	// nil UpstreamDone are what a minimal caller passes.
	up := startUpstream(t, nil)
	h := startHub(t, up.URL, func(o *ServerOptions) { o.Logger = nil })
	client := &http.Client{
		Timeout: testTimeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", h.Sock)
			},
		},
	}
	t.Cleanup(client.CloseIdleConnections)

	call := func(body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, "http://hub.test/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		// The client tries to bring its own credentials and filters.
		req.Header.Set("Authorization", "Bearer "+clientToken)
		req.Header.Set("X-MCP-Toolsets", "all")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		requireNoSecret(t, "a response body of the hub", string(data))
		return resp.StatusCode, string(data)
	}

	status, body := call(initializeBody)
	if status != http.StatusOK || len(sseResults(t, body)) != 1 {
		t.Fatalf("initialize: status %d", status)
	}
	if status, _ := call(initializedMsg); status != http.StatusAccepted {
		t.Errorf("notifications/initialized: status %d, want 202", status)
	}

	status, body = call(listToolsBody)
	if status != http.StatusOK {
		t.Fatalf("tools/list: status %d", status)
	}
	var tools struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if results := sseResults(t, body); len(results) != 1 {
		t.Fatalf("tools/list: %d results", len(results))
	} else if err := json.Unmarshal(results[0], &tools); err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != fakeupstream.ToolName {
		t.Errorf("tools/list: %+v, want only %s", tools.Tools, fakeupstream.ToolName)
	}

	status, body = call(callEchoBody)
	result := echo(t, reply{Status: status, Body: body})
	if !result.Authorization.MatchesExpected {
		t.Error("tools/call: the upstream did not get the injected Authorization")
	}
	if got := result.Headers["X-Mcp-Tools"]; !slices.Equal(got, []string{injectedTools}) {
		t.Errorf("tools/call: X-MCP-Tools %q, want %q", got, injectedTools)
	}
	if _, ok := result.Headers["X-Mcp-Toolsets"]; ok {
		t.Error("tools/call: the client's X-MCP-Toolsets reached the upstream")
	}
	if result.Host != up.URL.Host || result.Path != "/mcp" || result.Method != http.MethodPost {
		t.Errorf("tools/call: %s %s on host %q", result.Method, result.Path, result.Host)
	}
}
