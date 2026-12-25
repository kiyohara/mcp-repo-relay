package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// Tests of the bridge (docs/dev/design/m2-relay/ §6, §7, §10.2, §12.3 "relay
// (中継)"). The hub is a hub.Server in the test process in front of an
// upstream in the test process, or, for the answers that a hub.Server cannot
// be made to give, a plain HTTP server on the socket ("fake hub"). The relay
// is a proxy whose stdin and stdout are pipes; the start of the hub is the
// connect seam. Nothing is timed: a test waits for what must happen, bounded
// by waitLimit for a failure.

// dummyToken stands for a token in the bodies that the relay must not repeat
// (docs/dev/test-doubles/ §3).
const dummyToken = "github_pat_dummy_q3relay"

// --- The host's side ---------------------------------------------------

// bridge is a running proxy and the host's ends of its stdio.
type bridge struct {
	t       *testing.T
	p       *proxy
	stdin   *io.PipeWriter
	stdoutR *io.PipeReader
	out     chan []byte
	stderr  *stderrBuffer
	cancel  context.CancelFunc

	done   chan error
	once   sync.Once
	result error
}

// startBridge runs a proxy with connect. tune may change its limits first.
func startBridge(t *testing.T, connect connectFunc, tune func(*proxy)) *bridge {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	b := &bridge{
		t:       t,
		stdin:   inW,
		stdoutR: outR,
		out:     make(chan []byte, 4096),
		stderr:  newStderrBuffer(),
		done:    make(chan error, 1),
	}
	b.p = newProxy(Options{Stdin: inR, Stdout: outW, Stderr: b.stderr}, connect)
	if tune != nil {
		tune(b.p)
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	go func() { b.done <- b.p.run(ctx) }()
	go func() {
		defer close(b.out)
		r := bufio.NewReader(outR)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				b.out <- line
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
		_ = b.wait()
		_ = outW.Close()
		_ = inR.Close()
	})
	return b
}

// wait waits for the end of run and returns its result.
func (b *bridge) wait() error {
	b.t.Helper()
	b.once.Do(func() {
		select {
		case b.result = <-b.done:
		case <-time.After(waitLimit):
			b.t.Errorf("the relay did not end within %s", waitLimit)
			b.result = errors.New("did not end")
		}
	})
	return b.result
}

// send writes one line to the relay's stdin, and returns once the relay has
// read it. The write is bounded by waitLimit; a write that is still blocked
// then ends when the test closes the pipe.
func (b *bridge) send(line string) {
	b.t.Helper()
	b.sendRaw(line + "\n")
}

// sendRaw writes s to the relay's stdin as it is, like send.
func (b *bridge) sendRaw(s string) {
	b.t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(b.stdin, s)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			b.t.Fatalf("writing to the relay's stdin: %v", err)
		}
	case <-time.After(waitLimit):
		b.t.Fatalf("the relay did not read a line of stdin within %s", waitLimit)
	}
}

// closeStdin ends the relay's stdin.
func (b *bridge) closeStdin() { _ = b.stdin.Close() }

// next returns the next line of the relay's stdout.
func (b *bridge) next() []byte {
	b.t.Helper()
	select {
	case line, ok := <-b.out:
		if !ok {
			b.t.Fatalf("the relay's stdout ended")
		}
		if !bytes.HasSuffix(line, []byte("\n")) || bytes.Count(line, []byte("\n")) != 1 {
			b.t.Fatalf("stdout line is not one line: %q", line)
		}
		return line
	case <-time.After(waitLimit):
		b.t.Fatalf("no line on the relay's stdout within %s; stderr:\n%s", waitLimit, b.stderr.String())
	}
	return nil
}

// nextMsg returns the next message of the relay's stdout.
func (b *bridge) nextMsg() rpcOut {
	b.t.Helper()
	line := b.next()
	var m rpcOut
	if err := json.Unmarshal(line, &m); err != nil {
		b.t.Fatalf("stdout line is not JSON: %q", line)
	}
	m.raw = line
	return m
}

// noMore checks that stdout has nothing more after run has returned.
func (b *bridge) noMore() {
	b.t.Helper()
	_ = b.stdoutR.CloseWithError(io.EOF)
	for line := range b.out {
		b.t.Errorf("unexpected line on stdout: %q", line)
	}
}

// rpcOut is a message on the relay's stdout.
type rpcOut struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    *struct {
			Source     string `json:"source"`
			Reason     string `json:"reason"`
			HTTPStatus int    `json:"http_status"`
			RelayError string `json:"relay_error"`
		} `json:"data"`
	} `json:"error"`
	raw []byte
}

// requireResult checks that m answers id with a result.
func requireResult(t *testing.T, m rpcOut, id string) {
	t.Helper()
	if string(m.ID) != id || m.Error != nil || m.Result == nil {
		t.Fatalf("want a result for id %s, got %s", id, m.raw)
	}
}

// requireError checks that m is an error of the relay for id with reason,
// HTTP status and relay error (0 and "" for none).
func requireError(t *testing.T, m rpcOut, id, reason string, status int, relayError string) {
	t.Helper()
	if string(m.ID) != id || m.Error == nil || m.Error.Data == nil {
		t.Fatalf("want an error of the relay for id %s, got %s", id, m.raw)
	}
	wantCode := codeInternalError
	switch reason {
	case reasonParseError:
		wantCode = codeParseError
	case reasonInvalidRequest, reasonMessageTooLarge:
		wantCode = codeInvalidRequest
	}
	d := m.Error.Data
	if m.Error.Code != wantCode || d.Source != dataSource || d.Reason != reason || d.HTTPStatus != status || d.RelayError != relayError {
		t.Fatalf("error for id %s: got %s; want code %d, reason %s, http_status %d, relay_error %q", id, m.raw, wantCode, reason, status, relayError)
	}
	if !strings.HasPrefix(m.Error.Message, "mcp-repo-relay: ") {
		t.Fatalf("message %q does not name the relay", m.Error.Message)
	}
}

func request(id int, method string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q}`, id, method)
}

func notification(method string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","method":%q}`, method)
}

func initializeRequest(id int, version string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"initialize","params":{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`, id, version)
}

// --- The start of the hub ----------------------------------------------

type connectCall struct{ respawn, session bool }

type connectAnswer struct {
	socket string
	err    error
}

// connector is the connect seam: it records its calls and gives the answers
// in order (the last one again for more calls). When gate is not nil, the
// first call waits until gate is closed.
type connector struct {
	mu      sync.Mutex
	calls   []connectCall
	answers []connectAnswer
	gate    chan struct{}
	// canceled is closed when a call that waits sees its ctx end.
	canceled chan struct{}
}

func connectTo(sockets ...string) *connector {
	c := &connector{canceled: make(chan struct{})}
	for _, s := range sockets {
		c.answers = append(c.answers, connectAnswer{socket: s})
	}
	return c
}

func (c *connector) connect(ctx context.Context, respawn, session bool) (string, error) {
	c.mu.Lock()
	n := len(c.calls)
	c.calls = append(c.calls, connectCall{respawn: respawn, session: session})
	a := c.answers[min(n, len(c.answers)-1)]
	gate := c.gate
	c.mu.Unlock()
	if n == 0 && gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			close(c.canceled)
			return "", ctx.Err()
		}
	}
	return a.socket, a.err
}

func (c *connector) callList() []connectCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.calls)
}

// --- The upstream --------------------------------------------------------

// upstreamCall is a request that reached the upstream.
type upstreamCall struct {
	httpMethod string
	method     string
	id         json.RawMessage
	header     http.Header
	body       []byte
}

// testUpstream is an MCP server in the test process. By default it answers
// initialize with the version that was asked for, every other request with
// an empty result, and everything else with 202. hook, when set, may answer
// a request itself (it returns true then).
type testUpstream struct {
	srv *httptest.Server

	mu      sync.Mutex
	calls   []upstreamCall
	changed chan struct{}
	session string
	// version, when set, is the protocolVersion of the answer to
	// initialize; "-" leaves it out.
	version string
	hook    func(w http.ResponseWriter, r *http.Request, c upstreamCall) bool
}

func newTestUpstream(t *testing.T) *testUpstream {
	t.Helper()
	u := &testUpstream{changed: make(chan struct{})}
	u.srv = httptest.NewServer(http.HandlerFunc(u.serve))
	u.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	t.Cleanup(u.srv.Close)
	return u
}

func (u *testUpstream) url(t *testing.T) *url.URL {
	t.Helper()
	parsed, err := url.Parse(u.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func (u *testUpstream) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c := upstreamCall{httpMethod: r.Method, header: r.Header.Clone(), body: body}
	var f struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"params"`
	}
	_ = json.Unmarshal(body, &f)
	c.method, c.id = f.Method, f.ID
	u.mu.Lock()
	u.calls = append(u.calls, c)
	close(u.changed)
	u.changed = make(chan struct{})
	hook, session, version := u.hook, u.session, u.version
	u.mu.Unlock()
	if hook != nil && hook(w, r, c) {
		return
	}
	switch {
	case r.Method != http.MethodPost:
		w.WriteHeader(http.StatusOK)
	case f.ID == nil || f.Method == "":
		w.WriteHeader(http.StatusAccepted)
	case f.Method == "initialize":
		if session != "" {
			w.Header().Set("Mcp-Session-Id", session)
		}
		v := f.Params.ProtocolVersion
		if version != "" {
			v = version
		}
		result := map[string]any{"capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "up", "version": "1"}}
		if v != "-" {
			result["protocolVersion"] = v
		}
		writeResult(w, f.ID, result)
	default:
		writeResult(w, f.ID, map[string]any{"method": f.Method})
	}
}

func writeResult(w http.ResponseWriter, id json.RawMessage, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// callList returns the requests so far.
func (u *testUpstream) callList() []upstreamCall {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.calls)
}

// methods returns the methods of the requests so far ("" for a response,
// the HTTP method for one without a body).
func (u *testUpstream) methods() []string {
	var ms []string
	for _, c := range u.callList() {
		switch {
		case c.httpMethod != http.MethodPost:
			ms = append(ms, c.httpMethod)
		default:
			ms = append(ms, c.method)
		}
	}
	return ms
}

// waitCalls waits until the upstream has had n requests.
func (u *testUpstream) waitCalls(t *testing.T, n int) []upstreamCall {
	t.Helper()
	timeout := time.After(waitLimit)
	for {
		u.mu.Lock()
		calls, changed := slices.Clone(u.calls), u.changed
		u.mu.Unlock()
		if len(calls) >= n {
			return calls
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("the upstream had %d requests within %s, want %d", len(calls), waitLimit, n)
		}
	}
}

// --- The hub ---------------------------------------------------------------

// testHub is a hub.Server on a socket, with a listener that records the
// requests as the hub reads them (before its handler).
type testHub struct {
	socket       string
	srv          *hub.Server
	rec          *recListener
	upstreamDone chan struct{}
}

// newTestHub serves a hub.Server for upstream on a new socket. tune may
// change the options.
func newTestHub(t *testing.T, upstream *url.URL, tune func(*hub.ServerOptions)) *testHub {
	t.Helper()
	h := &testHub{socket: newSocketPath(t), upstreamDone: make(chan struct{})}
	o := hub.ServerOptions{
		Upstream:     upstream,
		UpstreamPath: "/mcp",
		UpstreamDone: h.upstreamDone,
		Health:       hub.Health{Name: testName, Key: "k"},
	}
	if tune != nil {
		tune(&o)
	}
	h.srv = hub.NewServer(o)
	l, err := net.Listen("unix", h.socket)
	if err != nil {
		t.Fatal(err)
	}
	h.rec = newRecListener(l)
	go func() { _ = h.srv.Serve(h.rec) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), waitLimit)
		defer cancel()
		h.srv.Drain(ctx)
		_ = h.srv.Shutdown(ctx)
	})
	return h
}

// newSocketPath returns a path for a socket in a new private directory.
func newSocketPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(socketDir(t, "s", len("/hub.sock")), "hub.sock")
}

// serveFakeHub serves handler on a new socket and returns its path.
func serveFakeHub(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	path := newSocketPath(t)
	serveHTTP(t, path, handler)
	return path
}

// recListener records every request that is read from its connections: a
// copy of the bytes goes to a parser, in the order they were read.
type recListener struct {
	net.Listener
	mu        sync.Mutex
	conns     int
	reqs      []recRequest
	parseErrs []string
	changed   chan struct{}
}

// recRequest is a request as the hub read it.
type recRequest struct {
	conn   int
	method string
	path   string
	header http.Header
	close  bool
	length int64
	body   []byte
}

func newRecListener(l net.Listener) *recListener {
	return &recListener{Listener: l, changed: make(chan struct{})}
}

func (l *recListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.conns++
	n := l.conns
	l.mu.Unlock()
	pr, pw := io.Pipe()
	go l.parse(n, pr)
	return &teeConn{Conn: c, copy: pw}, nil
}

func (l *recListener) parse(conn int, r *io.PipeReader) {
	br := bufio.NewReader(r)
	for {
		req, err := http.ReadRequest(br)
		if err == nil {
			var body []byte
			body, err = io.ReadAll(req.Body)
			if err == nil {
				l.record(conn, req, body)
				continue
			}
		}
		l.mu.Lock()
		l.parseErrs = append(l.parseErrs, fmt.Sprintf("conn %d: %v", conn, err))
		l.mu.Unlock()
		_ = r.CloseWithError(err)
		return
	}
}

func (l *recListener) record(conn int, req *http.Request, body []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, recRequest{
		conn: conn, method: req.Method, path: req.URL.Path, header: req.Header,
		close: req.Close, length: req.ContentLength, body: body,
	})
	close(l.changed)
	l.changed = make(chan struct{})
}

// waitRequests waits until n requests were read.
func (l *recListener) waitRequests(t *testing.T, n int) []recRequest {
	t.Helper()
	timeout := time.After(waitLimit)
	for {
		l.mu.Lock()
		reqs, changed := slices.Clone(l.reqs), l.changed
		l.mu.Unlock()
		if len(reqs) >= n {
			return reqs
		}
		select {
		case <-changed:
		case <-timeout:
			l.mu.Lock()
			errs := slices.Clone(l.parseErrs)
			l.mu.Unlock()
			t.Fatalf("the hub read %d requests within %s, want %d (parse errors: %q)", len(reqs), waitLimit, n, errs)
		}
	}
}

func (l *recListener) requests() []recRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.reqs)
}

func (l *recListener) connCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.conns
}

// teeConn copies what is read from the connection to a parser.
type teeConn struct {
	net.Conn
	copy *io.PipeWriter
}

func (c *teeConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 {
		_, _ = c.copy.Write(b[:n])
	}
	// The HTTP server ends its background read with a deadline in the past;
	// the connection goes on after that time-out.
	var netErr net.Error
	if err != nil && (!errors.As(err, &netErr) || !netErr.Timeout()) {
		_ = c.copy.CloseWithError(err)
	}
	return n, err
}

func (c *teeConn) Close() error {
	_ = c.copy.Close()
	return c.Conn.Close()
}

// requireNoToken checks that no part of 8 bytes or more of dummyToken is in
// s (docs/dev/design/m2-relay/ §12.1).
func requireNoToken(t *testing.T, what, s string) {
	t.Helper()
	for i := 0; i+8 <= len(dummyToken); i++ {
		if strings.Contains(s, dummyToken[i:i+8]) {
			t.Fatalf("%s holds a part of the token: %q", what, s)
		}
	}
}

// releaser is a channel that a test closes to let a blocked handler go on,
// closed at the end of the test at the latest.
func releaser(t *testing.T) (ch chan struct{}, release func()) {
	t.Helper()
	ch = make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(ch) }) }
	t.Cleanup(release)
	return ch, release
}

// waitClosed waits until ch is closed, bounded by waitLimit.
func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(waitLimit):
		t.Fatalf("%s did not happen within %s", what, waitLimit)
	}
}

// collect reads n messages and returns them by id.
func (b *bridge) collect(n int) map[string]rpcOut {
	b.t.Helper()
	got := map[string]rpcOut{}
	for range n {
		m := b.nextMsg()
		got[string(m.ID)] = m
	}
	return got
}

// methodOf returns the method of a JSON-RPC request body, or "" for none.
func methodOf(body []byte) (string, json.RawMessage) {
	var f struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	_ = json.Unmarshal(body, &f)
	return f.Method, f.ID
}

// --- The host's sequence and server/discover (§5.5, §6.2, §10.2) ---------

// TestProxyHostSequence sends what Claude Code and Codex sent in the probe
// (2026-12-06): server/discover first, before the hub is there, then
// initialize (Codex asks for 2025-06-18), notifications/initialized and the
// lists. server/discover is answered while connect still waits and never
// reaches the hub; initialize waits for the hub and goes then.
func TestProxyHostSequence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version string
		lists   []string
	}{
		{"claude-code", "2025-11-25", []string{"tools/list"}},
		{"codex", "2025-06-18", []string{"tools/list", "resources/list", "resources/templates/list"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := newTestUpstream(t)
			h := newTestHub(t, up.url(t), nil)
			c := connectTo(h.socket)
			c.gate = make(chan struct{})
			b := startBridge(t, c.connect, nil)

			b.send(`{"jsonrpc":"2.0","id":0,"method":"server/discover","params":{"_meta":{"protocolVersion":"2026-07-28"}}}`)
			m := b.nextMsg()
			if string(m.ID) != "0" || m.Error == nil || m.Error.Code != discoverCode || m.Error.Message != discoverMessage || m.Error.Data != nil {
				t.Fatalf("answer to server/discover = %s", m.raw)
			}
			b.send(initializeRequest(1, tc.version))
			// initialize waits for the hub: nothing has been sent yet.
			if n := len(up.callList()) + len(h.rec.requests()); n != 0 {
				t.Fatalf("%d requests before the hub was there", n)
			}
			close(c.gate)
			answer := b.nextMsg()
			requireResult(t, answer, "1")
			var result struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if err := json.Unmarshal(answer.Result, &result); err != nil || result.ProtocolVersion != tc.version {
				t.Fatalf("initialize answered %s", answer.raw)
			}
			b.send(notification("notifications/initialized"))
			for i, method := range tc.lists {
				b.send(request(2+i, method))
			}
			got := b.collect(len(tc.lists))
			for i := range tc.lists {
				requireResult(t, got[fmt.Sprint(2+i)], fmt.Sprint(2+i))
			}

			methods := up.methods()
			if want := []string{"initialize", "notifications/initialized"}; !slices.Equal(methods[:2], want) {
				t.Fatalf("upstream got %v first, want %v", methods, want)
			}
			if rest := slices.Sorted(slices.Values(methods[2:])); !slices.Equal(rest, slices.Sorted(slices.Values(tc.lists))) {
				t.Fatalf("upstream got %v, want the lists %v", methods, tc.lists)
			}
			for _, call := range up.callList() {
				v := call.header.Get("Mcp-Protocol-Version")
				switch {
				case call.method == "initialize" && v != "":
					t.Errorf("initialize was sent with MCP-Protocol-Version %q", v)
				case call.method != "initialize" && v != tc.version:
					t.Errorf("%s was sent with MCP-Protocol-Version %q, want %q", call.method, v, tc.version)
				}
			}
			if calls := c.callList(); !slices.Equal(calls, []connectCall{{}}) {
				t.Fatalf("connect calls = %v", calls)
			}
			b.closeStdin()
			if err := b.wait(); err != nil {
				t.Fatalf("run = %v", err)
			}
			if s := b.stderr.String(); s != "" {
				t.Fatalf("stderr: %q", s)
			}
		})
	}
}

// TestProxyQueueOrder: the lines read while the relay waits for the hub go
// to the hub in the order they were read, once it is there (§6.2).
// server/discover among them is answered at once.
func TestProxyQueueOrder(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	c := connectTo(h.socket)
	c.gate = make(chan struct{})
	b := startBridge(t, c.connect, nil)

	var want []string
	for i := range 20 {
		method := fmt.Sprintf("notifications/n%02d", i)
		want = append(want, method)
		b.send(notification(method))
		if i == 10 {
			b.send(request(99, discoverMethod))
			if m := b.nextMsg(); string(m.ID) != "99" || m.Error == nil || m.Error.Code != discoverCode {
				t.Fatalf("answer to server/discover = %s", m.raw)
			}
		}
	}
	b.send(request(1, "tools/list"))
	want = append(want, "tools/list")
	close(c.gate)
	requireResult(t, b.nextMsg(), "1")
	if got := up.methods(); !slices.Equal(got, want) {
		t.Fatalf("upstream got %v, want %v", got, want)
	}
}

// TestProxyDiscoverBatch: a batch with server/discover in it is not sent;
// its requests get invalid_request, its notifications nothing (the
// orchestrator's decision, 2026-12-06).
func TestProxyDiscoverBatch(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(`[{"jsonrpc":"2.0","id":7,"method":"server/discover"},{"jsonrpc":"2.0","method":"notifications/x"},{"jsonrpc":"2.0","id":"eight","method":"tools/list"}]`)
	requireError(t, b.nextMsg(), "7", reasonInvalidRequest, 0, "")
	requireError(t, b.nextMsg(), `"eight"`, reasonInvalidRequest, 0, "")
	b.send(request(9, "ping"))
	requireResult(t, b.nextMsg(), "9")
	if got := up.methods(); !slices.Equal(got, []string{"ping"}) {
		t.Fatalf("upstream got %v", got)
	}
}

// TestProxyDiscoverNotification: server/discover without an id is dropped:
// not sent, not answered, nothing on stderr (the orchestrator's decision,
// 2026-12-06).
func TestProxyDiscoverNotification(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(notification(discoverMethod))
	b.send(request(1, "ping"))
	requireResult(t, b.nextMsg(), "1")
	if got := up.methods(); !slices.Equal(got, []string{"ping"}) {
		t.Fatalf("upstream got %v", got)
	}
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	b.noMore()
	if s := b.stderr.String(); s != "" {
		t.Fatalf("stderr: %q", s)
	}
}

// --- stdin (§6.2) ---------------------------------------------------------

// sized returns a request with id whose line is n bytes long.
func sized(id, n int) string {
	head := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"`, id)
	return head + strings.Repeat("x", n-len(head)-2) + `"}`
}

func TestProxyStdinLines(t *testing.T) {
	const limit = 128
	up := newTestUpstream(t)
	// Short answers: the limit is that of the hub's messages as well.
	up.hook = func(w http.ResponseWriter, _ *http.Request, c upstreamCall) bool {
		writeResult(w, c.id, map[string]any{})
		return true
	}
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) { p.maxLine = limit })

	b.send("")
	b.send(" \t \r")
	b.send(`{"jsonrpc":`)
	requireError(t, b.nextMsg(), "null", reasonParseError, 0, "")
	b.send(`42`)
	requireError(t, b.nextMsg(), "null", reasonInvalidRequest, 0, "")
	b.send(`"text"`)
	requireError(t, b.nextMsg(), "null", reasonInvalidRequest, 0, "")
	b.send(sized(1, limit+1))
	requireError(t, b.nextMsg(), "null", reasonMessageTooLarge, 0, "")
	// The host's bytes go to the hub as they are, with a \r at the end.
	odd := `{ "jsonrpc" : "2.0", "id" : 2 ,"method":"tools/list" }` + "\r"
	b.send(odd)
	requireResult(t, b.nextMsg(), "2")
	b.send(sized(3, limit))
	requireResult(t, b.nextMsg(), "3")
	// A last line without a line break is dropped.
	b.sendRaw(request(4, "tools/list"))
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	b.noMore()
	calls := up.callList()
	if len(calls) != 2 || string(calls[0].body) != odd || string(calls[1].body) != sized(3, limit) {
		t.Fatalf("upstream got %d requests: %q", len(calls), calls)
	}
	if s := b.stderr.String(); !strings.Contains(s, "the last line of stdin had no line break") {
		t.Fatalf("stderr: %q", s)
	}
}

// --- POST, session and version (§6.3, §6.4) -------------------------------

// TestProxyHeaders checks the requests as the hub reads them: the headers
// of §6.3 and no others, no Connection: close, and one connection kept
// alive for the requests one after the other. An answer to initialize
// without a protocolVersion gives no MCP-Protocol-Version.
func TestProxyHeaders(t *testing.T) {
	up := newTestUpstream(t)
	up.version = "-"
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(initializeRequest(1, "2025-11-25"))
	requireResult(t, b.nextMsg(), "1")
	b.send(notification("notifications/initialized"))
	b.send(request(2, "tools/list"))
	requireResult(t, b.nextMsg(), "2")
	b.send(request(3, "tools/list"))
	requireResult(t, b.nextMsg(), "3")

	reqs := h.rec.waitRequests(t, 4)
	allowed := map[string]bool{"Content-Type": true, "Accept": true, "User-Agent": true, "Content-Length": true}
	for i, r := range reqs {
		if r.method != http.MethodPost || r.path != hub.MCPPath || r.close || r.conn != 1 {
			t.Errorf("request %d: %s %s close=%v conn=%d", i, r.method, r.path, r.close, r.conn)
		}
		for name := range r.header {
			if !allowed[name] {
				t.Errorf("request %d has the header %s", i, name)
			}
		}
		if r.header.Get("Content-Type") != "application/json" ||
			r.header.Get("Accept") != "application/json, text/event-stream" ||
			r.header.Get("User-Agent") != b.p.userAgent ||
			!strings.HasPrefix(b.p.userAgent, "mcp-repo-relay/") ||
			r.length != int64(len(r.body)) || r.length == 0 {
			t.Errorf("request %d: headers %v, length %d", i, r.header, r.length)
		}
	}
	if n := h.rec.connCount(); n != 1 {
		t.Fatalf("%d connections, want 1 kept alive", n)
	}
}

// TestProxySession: the session id and the version of the answer to
// initialize are kept before the answer is written, so the message that the
// host sends right after reading it carries them (§6.4). At the end of stdin
// the session is ended with DELETE (§6.7).
func TestProxySession(t *testing.T) {
	up := newTestUpstream(t)
	up.session = "sess-1"
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(initializeRequest(1, "2025-11-25"))
	requireResult(t, b.nextMsg(), "1")
	b.send(notification("notifications/initialized"))
	b.send(request(2, "tools/list"))
	requireResult(t, b.nextMsg(), "2")
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	calls := up.waitCalls(t, 4)
	if got := up.methods(); !slices.Equal(got, []string{"initialize", "notifications/initialized", "tools/list", http.MethodDelete}) {
		t.Fatalf("upstream got %v", got)
	}
	for _, c := range calls {
		session, version := c.header.Get("Mcp-Session-Id"), c.header.Get("Mcp-Protocol-Version")
		if c.method == "initialize" {
			if session != "" || version != "" {
				t.Errorf("initialize sent with %q %q", session, version)
			}
			continue
		}
		if session != "sess-1" || version != "2025-11-25" {
			t.Errorf("%s %s sent with session %q, version %q", c.httpMethod, c.method, session, version)
		}
	}
}

// TestProxySessionLost: with a session, an unmarked 404 means that the
// upstream ended it (§6.4). The request and the others that wait get
// session_lost, and the relay ends with KindLost, without a look at the hub.
func TestProxySessionLost(t *testing.T) {
	up := newTestUpstream(t)
	up.session = "sess-1"
	release, _ := releaser(t)
	up.hook = func(w http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		switch c.method {
		case "tools/call":
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return true
		case "gone":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, "no such session "+dummyToken)
			return true
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	c := connectTo(h.socket)
	b := startBridge(t, c.connect, nil)

	b.send(initializeRequest(1, "2025-11-25"))
	requireResult(t, b.nextMsg(), "1")
	b.send(request(2, "tools/call"))
	up.waitCalls(t, 2)
	b.send(request(3, "gone"))
	requireError(t, b.nextMsg(), "3", reasonSessionLost, http.StatusNotFound, "")
	requireError(t, b.nextMsg(), "2", reasonSessionLost, 0, "")
	err := b.wait()
	var re *Error
	if !errors.As(err, &re) || re.Kind != KindLost {
		t.Fatalf("run = %v, want KindLost", err)
	}
	b.noMore()
	if calls := c.callList(); len(calls) != 1 {
		t.Fatalf("connect calls = %v", calls)
	}
	requireNoToken(t, "stderr", b.stderr.String())
	requireNoToken(t, "the error", err.Error())
}

// --- Responses (§6.5) -----------------------------------------------------

// fakeHub answers by the method of the request with handlers[method], and
// counts the requests.
type fakeHub struct {
	mu       sync.Mutex
	counts   map[string]int
	headers  map[string]http.Header // of the last request, by method
	handlers map[string]func(w http.ResponseWriter, id json.RawMessage, body []byte)
}

func newFakeHub(t *testing.T) (*fakeHub, string) {
	t.Helper()
	f := &fakeHub{counts: map[string]int{}, headers: map[string]http.Header{}, handlers: map[string]func(http.ResponseWriter, json.RawMessage, []byte){}}
	socket := serveFakeHub(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method, id := methodOf(body)
		switch {
		case r.Method != http.MethodPost:
			method = r.Method
		case bytes.HasPrefix(body, []byte("[")):
			method = "batch"
		}
		f.mu.Lock()
		f.counts[method]++
		f.headers[method] = r.Header.Clone()
		handler := f.handlers[method]
		f.mu.Unlock()
		if handler == nil {
			if id == nil {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeResult(w, id, map[string]any{})
			return
		}
		handler(w, id, body)
	})
	return f, socket
}

func (f *fakeHub) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[method]
}

func (f *fakeHub) header(method string) http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.headers[method]
}

func writeSSE(w http.ResponseWriter, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	for _, c := range chunks {
		_, _ = io.WriteString(w, c)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	}
}

func TestProxyResponses(t *testing.T) {
	f, socket := newFakeHub(t)
	f.handlers["json"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, "{\n  \"jsonrpc\": \"2.0\",\n  \"id\": 1,\n  \"result\": {\"a\": [1, 2], \"s\": \"x y\"}\n}\n")
	}
	f.handlers["sse"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		writeSSE(w,
			": ok\n\n",
			"id: p1\ndata:\n\n", // the prime event: empty data
			"event: other\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"x/other\"}\n\n",
			"event: message\r\ndata: {\"jsonrpc\":\"2.0\",\r\ndata:  \"method\":\"notifications/progress\"}\r\n\r\n",
			"retry: 10\ndata: {\"jsonrpc\":\"2.0\",\ndata: \"id\":2,\ndata:\"result\":{}}\r\r",
		)
	}
	b := startBridge(t, connectTo(socket).connect, nil)

	b.send(request(1, "json"))
	if got, want := string(b.next()), `{"jsonrpc":"2.0","id":1,"result":{"a":[1,2],"s":"x y"}}`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	b.send(request(2, "sse"))
	if got, want := string(b.next()), `{"jsonrpc":"2.0","method":"notifications/progress"}`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	if got, want := string(b.next()), `{"jsonrpc":"2.0","id":2,"result":{}}`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	b.send(request(3, "next"))
	requireResult(t, b.nextMsg(), "3")
	if s := b.stderr.String(); s != "" {
		t.Fatalf("stderr: %q", s)
	}
}

// --- Order and concurrency (§6.6) -------------------------------------------

// TestProxyNotificationWaits: the line after a notification goes only once
// the hub answered the notification, not after the deadline. A relay that
// sends early is caught here when its request reaches the upstream before
// the answer to the notification; without timing, the test cannot wait for
// that. TestExchangeGate checks the rule itself, step by step.
func TestProxyNotificationWaits(t *testing.T) {
	up := newTestUpstream(t)
	release, releaseNow := releaser(t)
	arrived := make(chan struct{})
	var blocked, early atomic.Bool
	blocked.Store(true)
	up.hook = func(w http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		switch c.method {
		case "notifications/slow":
			close(arrived)
			select {
			case <-release:
			case <-r.Context().Done():
			}
			// Cleared only by the answer to the notification.
			blocked.Store(false)
			w.WriteHeader(http.StatusAccepted)
			return true
		case "tools/list":
			if blocked.Load() {
				early.Store(true)
			}
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	gated := make(chan bool, 8)
	b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) {
		p.gotLine = func(g bool) { gated <- g }
	})
	nextGated := func() bool {
		t.Helper()
		select {
		case g := <-gated:
			return g
		case <-time.After(waitLimit):
			t.Fatalf("the main loop did not receive a line within %s", waitLimit)
			return false
		}
	}

	b.send(notification("notifications/slow"))
	nextGated()
	waitClosed(t, arrived, "the notification at the upstream")
	b.send(request(1, "tools/list"))
	// The main loop has tools/list while the notification has no status:
	// it must still be waiting for the notification's "go on" (§6.6).
	if !nextGated() {
		t.Fatal("the main loop went on before the notification was answered")
	}
	releaseNow()
	b.send(request(2, "ping"))
	got := b.collect(2)
	requireResult(t, got["1"], "1")
	requireResult(t, got["2"], "2")
	if early.Load() {
		t.Fatal("tools/list reached the upstream before the notification was answered")
	}
	// tools/list and ping are two requests in flight: their order at the
	// upstream is not kept (§6.6).
	m := up.methods()
	if len(m) != 3 || m[0] != "notifications/slow" {
		t.Fatalf("upstream got %v", m)
	}
	if rest := slices.Sorted(slices.Values(m[1:])); !slices.Equal(rest, []string{"ping", "tools/list"}) {
		t.Fatalf("upstream got %v", m)
	}
	if stderr := b.stderr.String(); strings.Contains(stderr, "in time") {
		t.Fatalf("the notification ran into its deadline: %s", stderr)
	}
}

// TestProxyLongRequest: while a request waits for its answer, the next
// lines go (another request, a cancellation).
func TestProxyLongRequest(t *testing.T) {
	up := newTestUpstream(t)
	release, releaseNow := releaser(t)
	up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		if c.method == "tools/call" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(request(1, "tools/call"))
	up.waitCalls(t, 1)
	b.send(request(2, "tools/list"))
	requireResult(t, b.nextMsg(), "2")
	b.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	up.waitCalls(t, 3)
	releaseNow()
	requireResult(t, b.nextMsg(), "1")
}

// --- Failures of the hub (§7) ---------------------------------------------

// TestProxyRelayErrors: every X-Relay-Error gives hub_error with the code,
// nothing is sent again, and the hub's body is not read (§7.1). The codes
// that the relay never causes are reported as a bug on stderr. A trailer
// X-Relay-Error is not a mark.
func TestProxyRelayErrors(t *testing.T) {
	f, socket := newFakeHub(t)
	cases := []struct {
		method string
		status int
		code   string
		bug    bool
	}{
		{"e413", http.StatusRequestEntityTooLarge, hub.CodeRequestTooLarge, true},
		{"e400", http.StatusBadRequest, hub.CodeBadRequest, false},
		{"e415", http.StatusUnsupportedMediaType, hub.CodeUnsupportedEncoding, true},
		{"e404", http.StatusNotFound, hub.CodeNotFound, true},
		{"e405", http.StatusMethodNotAllowed, hub.CodeMethodNotAllowed, true},
		{"e503", http.StatusServiceUnavailable, hub.CodeShuttingDown, false},
		{"e502", http.StatusBadGateway, hub.CodeUpstreamUnreachable, false},
		{"e502nv", http.StatusBadGateway, hub.CodeUpstreamNotVerified, false},
		{"eunknown", http.StatusBadGateway, "some_new_code", false},
	}
	for _, tc := range cases {
		f.handlers[tc.method] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
			w.Header().Set(hub.RelayErrorHeader, tc.code)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprintf(w, `{"error":{"code":%q,"message":"%s"}}`, tc.code, dummyToken)
		}
	}
	f.handlers["trailer"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		w.Header().Set("Trailer", hub.RelayErrorHeader)
		writeResult(w, id, map[string]any{})
		w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
	}
	f.handlers["notifications/x"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set(hub.RelayErrorHeader, hub.CodeShuttingDown)
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	c := connectTo(socket)
	b := startBridge(t, c.connect, nil)

	for i, tc := range cases {
		b.send(request(i, tc.method))
		want := tc.code
		if tc.code == "some_new_code" {
			want = ""
		}
		m := b.nextMsg()
		requireError(t, m, fmt.Sprint(i), reasonHubError, tc.status, want)
		requireNoToken(t, "stdout", string(m.raw))
	}
	b.send(request(100, "trailer"))
	requireResult(t, b.nextMsg(), "100")
	b.send(notification("notifications/x"))
	b.send(request(101, "sync"))
	requireResult(t, b.nextMsg(), "101")

	for _, tc := range cases {
		if n := f.count(tc.method); n != 1 {
			t.Errorf("%s reached the hub %d times", tc.method, n)
		}
	}
	if calls := c.callList(); len(calls) != 1 {
		t.Fatalf("connect calls = %v", calls)
	}
	// The line about the notification is written after the main loop went on
	// (§6.6), so the answer to sync may come before it. The bug lines are
	// written before the errors that were read above.
	b.stderr.waitFor(t, `the hub could not pass on the notification "notifications/x" (shutting_down)`)
	stderr := b.stderr.String()
	requireNoToken(t, "stderr", stderr)
	if n := strings.Count(stderr, "this is a bug of mcp-repo-relay"); n != 4 {
		t.Errorf("%d bug lines on stderr, want 4:\n%s", n, stderr)
	}
	if strings.Contains(stderr, "some_new_code") {
		t.Errorf("stderr repeats an unknown code: %s", stderr)
	}
}

// TestProxyHTTPErrors: answers that are not 2xx and have no mark (§7.2), and
// 2xx answers of another content type.
func TestProxyHTTPErrors(t *testing.T) {
	f, socket := newFakeHub(t)
	f.handlers["plain400"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "bad "+dummyToken)
	}
	f.handlers["rpc4xx"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, "{\"jsonrpc\": \"2.0\", \"id\": %s, \"error\": {\"code\": -32602, \"message\": \"bad params\"}}", id)
	}
	f.handlers["rpc4xxother"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":12345,"error":{"code":-32602,"message":"`+dummyToken+`"}}`)
	}
	f.handlers["unauth"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "Unauthorized "+dummyToken)
	}
	f.handlers["html"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<p>"+dummyToken+"</p>")
	}
	f.handlers["notifications/bad"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.WriteHeader(http.StatusInternalServerError)
	}
	b := startBridge(t, connectTo(socket).connect, nil)

	b.send(request(1, "plain400"))
	requireError(t, b.nextMsg(), "1", reasonHTTPError, http.StatusBadRequest, "")
	b.send(request(2, "rpc4xx"))
	if got, want := string(b.next()), `{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"bad params"}}`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	b.send(request(3, "rpc4xxother"))
	requireError(t, b.nextMsg(), "3", reasonHTTPError, http.StatusBadRequest, "")
	b.send(request(4, "unauth"))
	requireError(t, b.nextMsg(), "4", reasonHTTPError, http.StatusUnauthorized, "")
	b.send(request(5, "html"))
	requireError(t, b.nextMsg(), "5", reasonHTTPError, http.StatusOK, "")
	b.send(notification("notifications/bad"))
	b.send(request(6, "sync"))
	requireResult(t, b.nextMsg(), "6")
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	stderr := b.stderr.String()
	if !strings.Contains(stderr, `the hub answered the notification "notifications/bad" with HTTP status 500`) {
		t.Fatalf("stderr: %q", stderr)
	}
	requireNoToken(t, "stderr", stderr)
}

// TestProxyIncomplete: a 2xx answer that ends before the answer to the
// request gives response_incomplete (§7.3); an answer that came is not
// followed by an error; a batch gets an error for each id without an
// answer.
func TestProxyIncomplete(t *testing.T) {
	const limit = 4096
	f, socket := newFakeHub(t)
	progress := "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n"
	f.handlers["cut"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) { writeSSE(w, progress) }
	f.handlers["cutid"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) { writeSSE(w, "id: 7\n"+progress) }
	f.handlers["badevent"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		writeSSE(w, "data: {oops "+dummyToken+"\n\n")
	}
	f.handlers["bigevent"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		writeSSE(w, "data: \""+strings.Repeat("x", limit)+"\"\n\n")
	}
	f.handlers["badjson"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{oops "+dummyToken)
	}
	f.handlers["bigjson"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `"`+strings.Repeat("x", limit)+`"`)
	}
	f.handlers["accepted"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) { w.WriteHeader(http.StatusAccepted) }
	f.handlers["abort"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		writeSSE(w, fmt.Sprintf("data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{}}\n\n", id))
		panic(http.ErrAbortHandler)
	}
	f.handlers["batch"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"jsonrpc":"2.0","id":10,"result":{}}]`)
	}
	b := startBridge(t, connectTo(socket).connect, func(p *proxy) { p.maxLine = limit })

	b.send(request(1, "cut"))
	if m := b.nextMsg(); m.Method != "notifications/progress" {
		t.Fatalf("stdout %s", m.raw)
	}
	requireError(t, b.nextMsg(), "1", reasonResponseIncomplete, http.StatusOK, "")
	b.send(request(2, "cutid"))
	b.nextMsg()
	requireError(t, b.nextMsg(), "2", reasonResponseIncomplete, http.StatusOK, "")
	b.stderr.waitFor(t, `the hub ended the stream of the request "cutid" after an event id; resuming a stream is not supported`)
	for i, method := range []string{"badevent", "bigevent", "badjson", "bigjson"} {
		b.send(request(3+i, method))
		requireError(t, b.nextMsg(), fmt.Sprint(3+i), reasonResponseIncomplete, http.StatusOK, "")
	}
	b.send(request(7, "accepted"))
	requireError(t, b.nextMsg(), "7", reasonResponseIncomplete, http.StatusAccepted, "")
	b.send(request(8, "abort"))
	requireResult(t, b.nextMsg(), "8")
	b.send(`[{"jsonrpc":"2.0","id":10,"method":"a"},{"jsonrpc":"2.0","method":"notifications/n"},{"jsonrpc":"2.0","id":11,"method":"b"}]`)
	if got, want := string(b.next()), `[{"jsonrpc":"2.0","id":10,"result":{}}]`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	requireError(t, b.nextMsg(), "11", reasonResponseIncomplete, http.StatusOK, "")
	b.send(request(12, "sync"))
	requireResult(t, b.nextMsg(), "12")
	requireNoToken(t, "stderr", b.stderr.String())
}

// jsonBody answers with status and body as application/json.
func jsonBody(status int, body string) func(http.ResponseWriter, json.RawMessage, []byte) {
	return func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// TestProxyIDsByValue: an answer of the hub matches a request by the value of
// its id, not by its spelling (P1): no error follows the answer, and the
// version of the answer to initialize is kept.
func TestProxyIDsByValue(t *testing.T) {
	f, socket := newFakeHub(t)
	f.handlers["initialize"] = jsonBody(http.StatusOK, `{"jsonrpc":"2.0","id":1.0,"result":{"protocolVersion":"2025-06-18"}}`)
	f.handlers["escaped"] = jsonBody(http.StatusOK, `{"jsonrpc":"2.0","id":"a<b","result":{}}`)
	b := startBridge(t, connectTo(socket).connect, nil)
	b.send(initializeRequest(1, "2025-06-18"))
	if m := b.nextMsg(); m.Error != nil || m.Result == nil {
		t.Fatalf("answer to initialize %s", m.raw)
	}
	b.send(`{"jsonrpc":"2.0","id":"a<b","method":"escaped"}`)
	if m := b.nextMsg(); m.Error != nil || m.Result == nil {
		t.Fatalf("answer to escaped %s", m.raw)
	}
	b.send(request(2, "sync"))
	requireResult(t, b.nextMsg(), "2")
	if v := f.header("sync").Get("MCP-Protocol-Version"); v != "2025-06-18" {
		t.Fatalf("MCP-Protocol-Version %q", v)
	}
}

// TestProxyNotAMessage: an answer of the hub that is valid JSON but not a
// JSON-RPC message is not written (P3, §6.5): the request gets
// response_incomplete.
func TestProxyNotAMessage(t *testing.T) {
	f, socket := newFakeHub(t)
	f.handlers["null"] = jsonBody(http.StatusOK, "null")
	f.handlers["number"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) { writeSSE(w, "data: 42\n\n") }
	f.handlers["mixed"] = jsonBody(http.StatusOK, `[{"jsonrpc":"2.0","id":3,"result":{}},5]`)
	b := startBridge(t, connectTo(socket).connect, nil)
	for i, method := range []string{"null", "number", "mixed"} {
		b.send(request(i+1, method))
		requireError(t, b.nextMsg(), fmt.Sprint(i+1), reasonResponseIncomplete, http.StatusOK, "")
	}
}

// TestProxyAcceptedWithBody: only a 202 without a body has no messages
// (§6.5; P5). A 202 with a body is read by its content type, also when its
// length is not known.
func TestProxyAcceptedWithBody(t *testing.T) {
	f, socket := newFakeHub(t)
	accepted := func(contentType string, flush bool, body func(id json.RawMessage) string) func(http.ResponseWriter, json.RawMessage, []byte) {
		return func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(http.StatusAccepted)
			if fl, ok := w.(http.Flusher); ok && flush {
				fl.Flush()
			}
			_, _ = io.WriteString(w, body(id))
		}
	}
	answer := func(id json.RawMessage) string { return fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, id) }
	f.handlers["json"] = accepted("application/json", false, answer)
	f.handlers["chunked"] = accepted("application/json", true, answer)
	f.handlers["empty"] = accepted("text/plain", true, func(json.RawMessage) string { return "" })
	f.handlers["text"] = accepted("text/plain", true, func(json.RawMessage) string { return "accepted" })
	// P5 of the second review: a 202 of another content type whose length
	// says it has a body is http_error at once; the body is not waited for.
	release, _ := releaser(t)
	f.handlers["sized"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", "1")
		w.WriteHeader(http.StatusAccepted)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-release
	}
	b := startBridge(t, connectTo(socket).connect, nil)
	b.send(request(1, "json"))
	requireResult(t, b.nextMsg(), "1")
	b.send(request(2, "chunked"))
	requireResult(t, b.nextMsg(), "2")
	b.send(request(3, "empty"))
	requireError(t, b.nextMsg(), "3", reasonResponseIncomplete, http.StatusAccepted, "")
	b.send(request(4, "text"))
	requireError(t, b.nextMsg(), "4", reasonHTTPError, http.StatusAccepted, "")
	b.send(request(5, "sync"))
	requireResult(t, b.nextMsg(), "5")
	b.send(request(6, "sized"))
	requireError(t, b.nextMsg(), "6", reasonHTTPError, http.StatusAccepted, "")
}

// TestProxyBatchHTTPError: an unmarked answer that is not 2xx, whose body
// answers requests of a batch with errors, passes those on; the other
// requests get http_error (§7.2; P6).
func TestProxyBatchHTTPError(t *testing.T) {
	f, socket := newFakeHub(t)
	var calls atomic.Int32
	f.handlers["batch"] = func(w http.ResponseWriter, id json.RawMessage, body []byte) {
		switch calls.Add(1) {
		case 1:
			jsonBody(http.StatusBadRequest, `{"jsonrpc":"2.0","id":10,"error":{"code":-32602,"message":"bad params"}}`)(w, id, body)
		case 2:
			jsonBody(http.StatusBadRequest, `[{"jsonrpc":"2.0","id":20,"error":{"code":-32602,"message":"a"}},{"jsonrpc":"2.0","id":21,"error":{"code":-32602,"message":"b"}}]`)(w, id, body)
		case 3:
			// An id that does not wait is passed on as it is, as in a 2xx.
			jsonBody(http.StatusBadRequest, `[{"jsonrpc":"2.0","id":40,"error":{"code":-32602,"message":"a"}},{"jsonrpc":"2.0","id":99,"error":{"code":-32602,"message":"b"}}]`)(w, id, body)
		default:
			// Two answers for one id: not passed on (one answer per id).
			jsonBody(http.StatusBadRequest, `[{"jsonrpc":"2.0","id":50,"error":{"code":-32602,"message":"a"}},{"jsonrpc":"2.0","id":50,"error":{"code":-32602,"message":"b"}}]`)(w, id, body)
		}
	}
	b := startBridge(t, connectTo(socket).connect, nil)
	b.send(`[{"jsonrpc":"2.0","id":10,"method":"a"},{"jsonrpc":"2.0","id":11,"method":"b"}]`)
	if got, want := string(b.next()), `{"jsonrpc":"2.0","id":10,"error":{"code":-32602,"message":"bad params"}}`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	requireError(t, b.nextMsg(), "11", reasonHTTPError, http.StatusBadRequest, "")
	b.send(`[{"jsonrpc":"2.0","id":20,"method":"a"},{"jsonrpc":"2.0","id":21,"method":"b"}]`)
	if got, want := string(b.next()), `[{"jsonrpc":"2.0","id":20,"error":{"code":-32602,"message":"a"}},{"jsonrpc":"2.0","id":21,"error":{"code":-32602,"message":"b"}}]`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	b.send(request(30, "sync"))
	requireResult(t, b.nextMsg(), "30")
	// P6 of the second review: the waiting ids are used one per element.
	b.send(`[{"jsonrpc":"2.0","id":40,"method":"a"},{"jsonrpc":"2.0","id":41,"method":"b"}]`)
	if got, want := string(b.next()), `[{"jsonrpc":"2.0","id":40,"error":{"code":-32602,"message":"a"}},{"jsonrpc":"2.0","id":99,"error":{"code":-32602,"message":"b"}}]`+"\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
	requireError(t, b.nextMsg(), "41", reasonHTTPError, http.StatusBadRequest, "")
	b.send(`[{"jsonrpc":"2.0","id":50,"method":"a"},{"jsonrpc":"2.0","id":51,"method":"b"}]`)
	got := b.collect(2)
	requireError(t, got["50"], "50", reasonHTTPError, http.StatusBadRequest, "")
	requireError(t, got["51"], "51", reasonHTTPError, http.StatusBadRequest, "")
	b.send(request(60, "sync"))
	requireResult(t, b.nextMsg(), "60")
}

// TestProxyMarkWithoutBody: the mark of the hub is enough (§7.1): the relay
// acts on the headers, and does not wait for a body that does not end (P4).
// The same for the 404 of a lost session (§6.4).
func TestProxyMarkWithoutBody(t *testing.T) {
	f, socket := newFakeHub(t)
	release, _ := releaser(t)
	stalled := func(mark string, status int) func(http.ResponseWriter, json.RawMessage, []byte) {
		return func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
			if mark != "" {
				w.Header().Set(hub.RelayErrorHeader, mark)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":`)
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-release
		}
	}
	f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		w.Header().Set("Mcp-Session-Id", "sess-1")
		writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
	}
	f.handlers["shutting"] = stalled(hub.CodeShuttingDown, http.StatusServiceUnavailable)
	f.handlers["exited"] = stalled(hub.CodeUpstreamExited, http.StatusServiceUnavailable)
	f.handlers["gone"] = stalled("", http.StatusNotFound)
	b := startBridge(t, connectTo(socket).connect, nil)
	b.send(request(1, "shutting"))
	requireError(t, b.nextMsg(), "1", reasonHubError, http.StatusServiceUnavailable, hub.CodeShuttingDown)
	b.send(request(2, "exited"))
	requireError(t, b.nextMsg(), "2", reasonHubError, http.StatusServiceUnavailable, hub.CodeUpstreamExited)
	b.send(initializeRequest(3, "2025-11-25"))
	requireResult(t, b.nextMsg(), "3")
	b.send(request(4, "gone"))
	requireError(t, b.nextMsg(), "4", reasonSessionLost, http.StatusNotFound, "")
	var re *Error
	if err := b.wait(); !errors.As(err, &re) || re.Kind != KindLost {
		t.Fatalf("run = %v, want KindLost", err)
	}
}

// TestProxyInitializeNotForHeader: an answer to initialize whose
// Mcp-Session-Id or protocolVersion cannot be sent in a header is not passed
// on: the request gets response_incomplete (§7.3, §7.4) before anything of
// the answer is on stdout, stderr has a fixed line without the value, nothing
// is kept, and the relay goes on (the orchestrator's decision on P7,
// 2026-12-07). A session id that is not visible ASCII comes through the
// transport when its bytes are not control bytes (here: non-ASCII).
func TestProxyInitializeNotForHeader(t *testing.T) {
	for _, tc := range []struct {
		name, session, version string
		// form: "" (one object), "array" (the answer in an array), "sse"
		// (an SSE event with an id).
		form string
	}{
		{"session", "qq-é", "2025-11-25", ""},
		{"sessionspace", "qq 1", "2025-11-25", ""},
		{"version", "qq-1", "qq-2025é", ""},
		{"emptyversion", "", "", ""},
		{"array", "qq-1", "", "array"},
		{"sse", "qq-1", "qq-2025é", "sse"},
		// The header is there, with an empty value (P7).
		{"emptysession", "-", "2025-11-25", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, socket := newFakeHub(t)
			f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
				switch tc.session {
				case "":
				case "-":
					w.Header()["Mcp-Session-Id"] = []string{""}
				default:
					w.Header().Set("Mcp-Session-Id", tc.session)
				}
				answer, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"protocolVersion": tc.version}})
				switch tc.form {
				case "array":
					jsonBody(http.StatusOK, "["+string(answer)+"]")(w, id, nil)
				case "sse":
					writeSSE(w, "id: 7\ndata: "+string(answer)+"\n\n")
				default:
					writeResult(w, id, map[string]any{"protocolVersion": tc.version})
				}
			}
			b := startBridge(t, connectTo(socket).connect, nil)
			b.send(initializeRequest(1, "2025-11-25"))
			requireError(t, b.nextMsg(), "1", reasonResponseIncomplete, http.StatusOK, "")
			b.send(request(2, "tools/list"))
			requireResult(t, b.nextMsg(), "2")
			h := f.header("tools/list")
			if v := h.Values("Mcp-Session-Id"); len(v) != 0 {
				t.Fatalf("tools/list carried Mcp-Session-Id %q", v)
			}
			if v := h.Values("MCP-Protocol-Version"); len(v) != 0 {
				t.Fatalf("tools/list carried MCP-Protocol-Version %q", v)
			}
			stderr := b.stderr.String()
			if !strings.Contains(stderr, "cannot be sent in a header") || strings.Count(stderr, "\n") != 1 {
				t.Fatalf("stderr, want the one fixed line: %q", stderr)
			}
			if strings.Contains(stderr, "qq") || strings.Contains(stderr, "2025") {
				t.Fatalf("stderr repeats a value of the hub: %q", stderr)
			}
			b.closeStdin()
			if err := b.wait(); err != nil {
				t.Fatalf("run = %v, want nil (the relay goes on)", err)
			}
		})
	}
}

// --- Sending again (§7.5) -------------------------------------------------

// TestProxyRetry: a message is sent again once, after a look at the hub,
// only when nothing reached the upstream: it was not written to the end, or
// the hub answered upstream_exited. Nothing else is sent again.
func TestProxyRetry(t *testing.T) {
	t.Run("unwritten", func(t *testing.T) {
		up := newTestUpstream(t)
		h := newTestHub(t, up.url(t), nil)
		c := connectTo(newSocketPath(t), h.socket) // nobody listens on the first
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/list"))
		requireResult(t, b.nextMsg(), "1")
		b.send(notification("notifications/x"))
		b.send(request(2, "tools/list"))
		requireResult(t, b.nextMsg(), "2")
		if got := c.callList(); !slices.Equal(got, []connectCall{{}, {respawn: true}}) {
			t.Fatalf("connect calls = %v", got)
		}
		if got := up.methods(); !slices.Equal(got, []string{"tools/list", "notifications/x", "tools/list"}) {
			t.Fatalf("upstream got %v", got)
		}
	})
	t.Run("unwrittentwice", func(t *testing.T) {
		c := connectTo(newSocketPath(t))
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/list"))
		requireError(t, b.nextMsg(), "1", reasonHubUnavailable, 0, "")
		if got := c.callList(); !slices.Equal(got, []connectCall{{}, {respawn: true}}) {
			t.Fatalf("connect calls = %v", got)
		}
		// The relay goes on: the next message looks at the hub again.
		b.send(notification("notifications/x"))
		b.send(request(2, "tools/list"))
		requireError(t, b.nextMsg(), "2", reasonHubUnavailable, 0, "")
		b.stderr.waitFor(t, `the notification "notifications/x" could not be sent to the hub`)
		b.closeStdin()
		if err := b.wait(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("exited", func(t *testing.T) {
		up := newTestUpstream(t)
		gone := newTestHub(t, up.url(t), nil)
		close(gone.upstreamDone)
		h := newTestHub(t, up.url(t), nil)
		c := connectTo(gone.socket, h.socket)
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/list"))
		requireResult(t, b.nextMsg(), "1")
		if got := c.callList(); !slices.Equal(got, []connectCall{{}, {respawn: true}}) {
			t.Fatalf("connect calls = %v", got)
		}
		if n := len(gone.rec.waitRequests(t, 1)); n != 1 {
			t.Fatalf("the hub without upstream read %d requests", n)
		}
		if got := up.methods(); !slices.Equal(got, []string{"tools/list"}) {
			t.Fatalf("upstream got %v", got)
		}
	})
	t.Run("exitedtwice", func(t *testing.T) {
		up := newTestUpstream(t)
		gone := newTestHub(t, up.url(t), nil)
		close(gone.upstreamDone)
		c := connectTo(gone.socket)
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/list"))
		requireError(t, b.nextMsg(), "1", reasonHubError, http.StatusServiceUnavailable, hub.CodeUpstreamExited)
		if got := c.callList(); !slices.Equal(got, []connectCall{{}, {respawn: true}}) {
			t.Fatalf("connect calls = %v", got)
		}
		if n := len(gone.rec.waitRequests(t, 2)); n != 2 {
			t.Fatalf("the hub read %d requests, want 2", n)
		}
	})
	t.Run("notverified", func(t *testing.T) {
		up := newTestUpstream(t)
		h := newTestHub(t, up.url(t), func(o *hub.ServerOptions) {
			o.Dial = func(context.Context) (net.Conn, error) {
				return nil, fmt.Errorf("test: %w", hub.ErrUpstreamNotVerified)
			}
		})
		c := connectTo(h.socket)
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/call"))
		requireError(t, b.nextMsg(), "1", reasonHubError, http.StatusBadGateway, hub.CodeUpstreamNotVerified)
		// A second message: the hub refuses it on entry with the same code;
		// it is not sent again either.
		b.send(request(2, "tools/call"))
		requireError(t, b.nextMsg(), "2", reasonHubError, http.StatusBadGateway, hub.CodeUpstreamNotVerified)
		if got := c.callList(); !slices.Equal(got, []connectCall{{}}) {
			t.Fatalf("connect calls = %v, want one (no look at the hub, nothing sent again)", got)
		}
		reqs := h.rec.waitRequests(t, 2)
		b.closeStdin()
		if err := b.wait(); err != nil {
			t.Fatal(err)
		}
		if n := len(h.rec.requests()); n != 2 || len(reqs) != 2 {
			t.Fatalf("the hub read %d requests, want 2", n)
		}
		if n := len(up.callList()); n != 0 {
			t.Fatalf("the upstream got %d requests", n)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		up := newTestUpstream(t)
		u := up.url(t)
		up.srv.Close()
		h := newTestHub(t, u, nil)
		c := connectTo(h.socket)
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/call"))
		requireError(t, b.nextMsg(), "1", reasonHubError, http.StatusBadGateway, hub.CodeUpstreamUnreachable)
		if got := c.callList(); len(got) != 1 {
			t.Fatalf("connect calls = %v", got)
		}
	})
	t.Run("written", func(t *testing.T) {
		var reads atomic.Int32
		socket := serveFakeHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.ReadAll(r.Body)
			reads.Add(1)
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		})
		c := connectTo(socket)
		b := startBridge(t, c.connect, nil)
		b.send(request(1, "tools/call"))
		requireError(t, b.nextMsg(), "1", reasonResponseIncomplete, 0, "")
		if got := c.callList(); len(got) != 1 || reads.Load() != 1 {
			t.Fatalf("connect calls = %v, hub reads %d", got, reads.Load())
		}
	})
	for _, session := range []bool{false, true} {
		t.Run(fmt.Sprintf("lookfails/session=%v", session), func(t *testing.T) {
			up := newTestUpstream(t)
			if session {
				up.session = "sess-1"
			}
			h := newTestHub(t, up.url(t), nil)
			lost := &Error{Kind: KindLost, Err: errors.New("test: the hub is gone")}
			c := connectTo(h.socket)
			c.answers = append(c.answers, connectAnswer{err: lost})
			b := startBridge(t, c.connect, nil)
			b.send(initializeRequest(1, "2025-11-25"))
			requireResult(t, b.nextMsg(), "1")
			close(h.upstreamDone)
			b.send(request(2, "tools/list"))
			want := reasonHubUnavailable
			if session {
				want = reasonSessionLost
			}
			requireError(t, b.nextMsg(), "2", want, 0, "")
			if err := b.wait(); err != lost { //nolint:errorlint // the very value of connect
				t.Fatalf("run = %v, want the error of connect", err)
			}
			if got := c.callList(); !slices.Equal(got, []connectCall{{}, {respawn: true, session: session}}) {
				t.Fatalf("connect calls = %v", got)
			}
			b.noMore()
		})
	}
}

// TestProxyLookWithSession: a look at the hub is shared only while the session
// state is the one it was asked with (the orchestrator's decision on D8,
// 2026-12-07). The answer to initialize, with a session, comes while the look
// that a message sent again asked for without a session still runs; before
// that message goes again, connect is asked once more, with the session.
func TestProxyLookWithSession(t *testing.T) {
	f, socket := newFakeHub(t)
	initRelease, answerInit := releaser(t)
	lookGate, openLook := releaser(t)
	f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		<-initRelease
		w.Header().Set("Mcp-Session-Id", "sess-1")
		writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
	}
	var exited atomic.Int32
	f.handlers["exited"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		if exited.Add(1) == 1 {
			w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeResult(w, id, map[string]any{})
	}
	var mu sync.Mutex
	var calls []connectCall
	looking := make(chan struct{})
	connect := func(ctx context.Context, respawn, session bool) (string, error) {
		mu.Lock()
		calls = append(calls, connectCall{respawn: respawn, session: session})
		n := len(calls)
		mu.Unlock()
		if n == 2 {
			close(looking)
			select {
			case <-lookGate:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return socket, nil
	}
	b := startBridge(t, connect, nil)

	b.send(initializeRequest(1, "2025-11-25"))
	b.send(request(2, "exited"))
	waitClosed(t, looking, "the look at the hub after upstream_exited")
	answerInit()
	requireResult(t, b.nextMsg(), "1")
	openLook()
	requireResult(t, b.nextMsg(), "2")

	mu.Lock()
	got := slices.Clone(calls)
	mu.Unlock()
	want := []connectCall{{respawn: false, session: false}, {respawn: true, session: false}, {respawn: true, session: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("connect calls = %v, want %v", got, want)
	}
	if n := exited.Load(); n != 2 {
		t.Fatalf("the message reached the hub %d times, want 2", n)
	}
}

// TestProxyLookWithSessionLater: the same, when the message fails on the old
// hub only after the look without a session has ended and the session came.
func TestProxyLookWithSessionLater(t *testing.T) {
	f, socket := newFakeHub(t)
	initRelease, answerInit := releaser(t)
	slowRelease, answerSlow := releaser(t)
	f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		<-initRelease
		w.Header().Set("Mcp-Session-Id", "sess-1")
		writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
	}
	exitOnce := func(wait <-chan struct{}) func(http.ResponseWriter, json.RawMessage, []byte) {
		var n atomic.Int32
		return func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
			if n.Add(1) == 1 {
				<-wait
				w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			writeResult(w, id, map[string]any{})
		}
	}
	now := make(chan struct{})
	close(now)
	f.handlers["slow"] = exitOnce(slowRelease)
	f.handlers["exited"] = exitOnce(now)
	c := connectTo(socket)
	b := startBridge(t, c.connect, nil)

	// Both go to the first hub; "exited" makes the relay look at the hub
	// (no session yet) and use it again, while "slow" still waits there.
	b.send(initializeRequest(1, "2025-11-25"))
	b.send(request(2, "slow"))
	b.send(request(3, "exited"))
	requireResult(t, b.nextMsg(), "3")
	answerInit()
	requireResult(t, b.nextMsg(), "1")
	answerSlow()
	requireResult(t, b.nextMsg(), "2")

	want := []connectCall{{respawn: false, session: false}, {respawn: true, session: false}, {respawn: true, session: true}}
	if got := c.callList(); !slices.Equal(got, want) {
		t.Fatalf("connect calls = %v, want %v", got, want)
	}
}

// TestProxyKeepAliveExited sends requests of 16 KiB and 300 KiB to a hub
// whose upstream has exited: every one is read as 503 upstream_exited, none
// as a failed write (the relay keeps the connection alive; §6.3, §12.3).
func TestProxyKeepAliveExited(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	close(h.upstreamDone)
	c := connectTo(h.socket)
	var mu sync.Mutex
	var causes []failure
	b := startBridge(t, c.connect, func(p *proxy) {
		p.retried = func(cause failure) {
			mu.Lock()
			causes = append(causes, cause)
			mu.Unlock()
		}
	})
	id := 0
	for _, size := range []int{16 << 10, 300 << 10} {
		for range 20 {
			id++
			b.send(sized(id, size))
			// The second attempt.
			requireError(t, b.nextMsg(), fmt.Sprint(id), reasonHubError, http.StatusServiceUnavailable, hub.CodeUpstreamExited)
		}
	}
	if n := len(c.callList()); n != 1+id {
		t.Fatalf("%d connect calls, want %d", n, 1+id)
	}
	// The first attempt of every request was read as the hub's refusal, not
	// as a write that failed (T2).
	mu.Lock()
	defer mu.Unlock()
	want := failure{reason: reasonHubError, status: http.StatusServiceUnavailable, relayError: hub.CodeUpstreamExited}
	if len(causes) != id {
		t.Fatalf("%d messages sent again, want %d", len(causes), id)
	}
	for i, cause := range causes {
		if cause != want {
			t.Errorf("request %d was sent again for %+v, want %+v", i+1, cause, want)
		}
	}
	if s := b.stderr.String(); s != "" {
		t.Fatalf("stderr: %q", s)
	}
}

// TestProxyNotifyTimeout: a notification that the hub does not answer holds
// up the next line only until its time runs out (§6.3).
func TestProxyNotifyTimeout(t *testing.T) {
	up := newTestUpstream(t)
	release, _ := releaser(t)
	arrived := make(chan struct{})
	up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		if c.method == "notifications/stuck" {
			close(arrived)
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return true
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	// The deadline is ended by the test, once the notification is at the
	// upstream (T3).
	var mu sync.Mutex
	var fire func()
	armed := make(chan struct{})
	b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) {
		p.afterFunc = func(_ time.Duration, f func()) func() bool {
			mu.Lock()
			defer mu.Unlock()
			if fire == nil {
				fire = f
				close(armed)
			}
			return func() bool { return true }
		}
	})
	b.send(notification("notifications/stuck"))
	waitClosed(t, arrived, "the notification at the upstream")
	waitClosed(t, armed, "the deadline of the notification")
	mu.Lock()
	f := fire
	mu.Unlock()
	f()
	b.send(request(1, "tools/list"))
	requireResult(t, b.nextMsg(), "1")
	b.stderr.waitFor(t, `the hub did not answer the notification "notifications/stuck" in time`)
}

// --- The end (§6.5, §6.7, §9.1) -------------------------------------------

func TestProxyStdinEnd(t *testing.T) {
	t.Run("answered", func(t *testing.T) {
		up := newTestUpstream(t)
		release, releaseNow := releaser(t)
		up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
			if c.method == "tools/call" {
				select {
				case <-release:
				case <-r.Context().Done():
				}
			}
			return false
		}
		h := newTestHub(t, up.url(t), nil)
		grace := make(chan struct{})
		b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) {
			p.endGrace = waitLimit
			p.graceStarted = func() { close(grace) }
		})
		b.send(request(1, "tools/call"))
		up.waitCalls(t, 1)
		b.closeStdin()
		// The answer comes only once the relay waits after the end of
		// stdin (T3).
		waitClosed(t, grace, "the wait after the end of stdin")
		releaseNow()
		requireResult(t, b.nextMsg(), "1")
		if err := b.wait(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		up := newTestUpstream(t)
		canceled := make(chan struct{})
		up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
			if c.method == "tools/call" {
				<-r.Context().Done()
				close(canceled)
				return true
			}
			return false
		}
		h := newTestHub(t, up.url(t), nil)
		b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) { p.endGrace = time.Millisecond })
		b.send(request(1, "tools/call"))
		up.waitCalls(t, 1)
		b.closeStdin()
		if err := b.wait(); err != nil {
			t.Fatal(err)
		}
		waitClosed(t, canceled, "the cancellation at the upstream")
		b.noMore()
	})
}

// TestProxySignal: when ctx ends, the requests in flight are canceled
// without an answer, and the session is ended with DELETE (§9.1).
func TestProxySignal(t *testing.T) {
	up := newTestUpstream(t)
	up.session = "sess-1"
	canceled := make(chan struct{})
	up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		if c.method == "tools/call" {
			<-r.Context().Done()
			close(canceled)
			return true
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)
	b.send(initializeRequest(1, "2025-11-25"))
	requireResult(t, b.nextMsg(), "1")
	b.send(request(2, "tools/call"))
	up.waitCalls(t, 2)
	b.cancel()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, canceled, "the cancellation at the upstream")
	b.noMore()
	calls := up.waitCalls(t, 3)
	if last := calls[len(calls)-1]; last.httpMethod != http.MethodDelete || last.header.Get("Mcp-Session-Id") != "sess-1" {
		t.Fatalf("last upstream request %s %v", last.httpMethod, last.header)
	}
}

// TestProxySignalDuringStream: a signal while the answer of a request is
// being read cancels the request without an answer (§6.7, §9.1): the end of
// the stream that the cancellation causes is not a response_incomplete.
func TestProxySignalDuringStream(t *testing.T) {
	f, socket := newFakeHub(t)
	release, _ := releaser(t)
	f.handlers["stream"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		writeSSE(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n")
		<-release
	}
	b := startBridge(t, connectTo(socket).connect, nil)
	b.send(request(1, "stream"))
	if m := b.nextMsg(); m.Method != "notifications/progress" {
		t.Fatalf("stdout %s", m.raw)
	}
	b.cancel()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	b.noMore()
}

// TestProxyStdoutFails: when stdout cannot be written, the relay stops, the
// requests in flight are canceled, and run returns nil (§6.5).
func TestProxyStdoutFails(t *testing.T) {
	up := newTestUpstream(t)
	canceled := make(chan struct{})
	up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		if c.method == "tools/call" {
			<-r.Context().Done()
			close(canceled)
			return true
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, nil)
	b.send(request(1, "tools/call"))
	up.waitCalls(t, 1)
	_ = b.stdoutR.CloseWithError(errors.New("test: the host is gone"))
	b.send(request(2, "tools/list"))
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, canceled, "the cancellation at the upstream")
}

// TestProxyEndWhileConnecting: when stdin ends or ctx ends while the relay
// waits for the hub, it ends at once, without an answer, and connect sees
// its ctx end (the hub is not stopped: §5.5).
func TestProxyEndWhileConnecting(t *testing.T) {
	for _, how := range []string{"stdin", "signal"} {
		t.Run(how, func(t *testing.T) {
			c := connectTo(newSocketPath(t))
			c.gate = make(chan struct{})
			t.Cleanup(func() { close(c.gate) })
			b := startBridge(t, c.connect, nil)
			b.send(initializeRequest(1, "2025-11-25"))
			if how == "stdin" {
				b.closeStdin()
			} else {
				b.cancel()
			}
			if err := b.wait(); err != nil {
				t.Fatal(err)
			}
			waitClosed(t, c.canceled, "the cancellation of connect")
			b.noMore()
		})
	}
}

// TestProxyFirstConnectFails: when the hub cannot be started, the requests
// that wait get hub_unavailable, and run returns the error of connect
// (§5.7).
func TestProxyFirstConnectFails(t *testing.T) {
	failed := &Error{Kind: KindStart, Err: errors.New("test: the hub did not start")}
	c := &connector{answers: []connectAnswer{{err: failed}}, gate: make(chan struct{}), canceled: make(chan struct{})}
	b := startBridge(t, c.connect, nil)
	b.send(request(0, discoverMethod))
	if m := b.nextMsg(); m.Error == nil || m.Error.Code != discoverCode {
		t.Fatalf("answer to server/discover = %s", m.raw)
	}
	b.send(initializeRequest(1, "2025-11-25"))
	b.send(notification("notifications/initialized"))
	b.send(request(2, "tools/list"))
	// Its answer tells that the relay has taken the lines before it.
	b.send(request(3, discoverMethod))
	if m := b.nextMsg(); string(m.ID) != "3" {
		t.Fatalf("answer to server/discover = %s", m.raw)
	}
	close(c.gate)
	requireError(t, b.nextMsg(), "1", reasonHubUnavailable, 0, "")
	requireError(t, b.nextMsg(), "2", reasonHubUnavailable, 0, "")
	if err := b.wait(); err != failed { //nolint:errorlint // the very value of connect
		t.Fatalf("run = %v, want the error of connect", err)
	}
	b.noMore()
}

// TestProxyEndWhileWaiting: while the relay waits for the status of a
// notification (§6.6), it still sees the end of stdin, and the end of the
// relay that another exchange brings (D2). The deadline of the notification
// is longer than the test.
func TestProxyEndWhileWaiting(t *testing.T) {
	t.Run("stdin", func(t *testing.T) {
		f, socket := newFakeHub(t)
		release, _ := releaser(t)
		arrived := make(chan struct{})
		f.handlers["notifications/stalled"] = func(http.ResponseWriter, json.RawMessage, []byte) {
			close(arrived)
			<-release
		}
		grace := make(chan struct{})
		b := startBridge(t, connectTo(socket).connect, func(p *proxy) {
			p.notifyTimeout = 2 * waitLimit
			p.endGrace = time.Millisecond
			p.graceStarted = func() { close(grace) }
		})
		b.send(notification("notifications/stalled"))
		waitClosed(t, arrived, "the notification at the hub")
		b.closeStdin()
		waitClosed(t, grace, "the wait after the end of stdin")
		if err := b.wait(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("lost", func(t *testing.T) {
		f, socket := newFakeHub(t)
		release, _ := releaser(t)
		gone, goneNow := releaser(t)
		heldArrived, stalledArrived := make(chan struct{}), make(chan struct{})
		f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
			w.Header().Set("Mcp-Session-Id", "sess-1")
			writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
		}
		f.handlers["held"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
			close(heldArrived)
			<-gone
			w.WriteHeader(http.StatusNotFound)
		}
		f.handlers["notifications/stalled"] = func(http.ResponseWriter, json.RawMessage, []byte) {
			close(stalledArrived)
			<-release
		}
		b := startBridge(t, connectTo(socket).connect, func(p *proxy) { p.notifyTimeout = 2 * waitLimit })
		b.send(initializeRequest(1, "2025-11-25"))
		requireResult(t, b.nextMsg(), "1")
		b.send(request(2, "held"))
		waitClosed(t, heldArrived, "the request at the hub")
		b.send(notification("notifications/stalled"))
		waitClosed(t, stalledArrived, "the notification at the hub")
		goneNow()
		requireError(t, b.nextMsg(), "2", reasonSessionLost, http.StatusNotFound, "")
		var re *Error
		if err := b.wait(); !errors.As(err, &re) || re.Kind != KindLost {
			t.Fatalf("run = %v, want KindLost", err)
		}
	})
}

// TestProxyDeleteWhileLooking: when stdin ends while the relay looks at the
// hub again before it sends a message a second time, the session is still
// ended with DELETE, on the hub it had (§6.7; D7).
func TestProxyDeleteWhileLooking(t *testing.T) {
	f, socket := newFakeHub(t)
	f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		w.Header().Set("Mcp-Session-Id", "sess-1")
		writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
	}
	f.handlers["exited"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	var calls atomic.Int32
	looking := make(chan struct{})
	connect := func(ctx context.Context, _, _ bool) (string, error) {
		if calls.Add(1) == 1 {
			return socket, nil
		}
		close(looking)
		<-ctx.Done()
		return "", ctx.Err()
	}
	b := startBridge(t, connect, nil)
	b.send(initializeRequest(1, "2025-11-25"))
	requireResult(t, b.nextMsg(), "1")
	b.send(request(2, "exited"))
	waitClosed(t, looking, "the second look at the hub")
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	if n := f.count(http.MethodDelete); n != 1 {
		t.Fatalf("DELETE reached the hub %d times, want 1", n)
	}
	if s := f.header(http.MethodDelete).Get("Mcp-Session-Id"); s != "sess-1" {
		t.Fatalf("DELETE with session %q", s)
	}
}

// bigRequest returns a request of 8 MiB: more than a socket holds, so that its
// write does not end while the hub does not read it.
func bigRequest(id int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"pad":"%s"}}`, id, strings.Repeat("x", 8<<20))
}

// stuckHub serves a fake hub that never reads a request body over 1 MiB and
// never answers it (arrived is closed when the first one is there), and
// answers the others with answer.
func stuckHub(t *testing.T, answer func(w http.ResponseWriter, r *http.Request, id json.RawMessage)) (socket string, arrived chan struct{}) {
	t.Helper()
	release, _ := releaser(t)
	arrived = make(chan struct{})
	var once sync.Once
	socket = serveFakeHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > 1<<20 {
			once.Do(func() { close(arrived) })
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		body, _ := io.ReadAll(r.Body)
		_, id := methodOf(body)
		answer(w, r, id)
	})
	return socket, arrived
}

// TestProxyEndWhileWriteStuck: while the write of a request does not end (the
// hub does not read it) and the next line waits, the end of stdin still
// starts the wait after it (§6.7; the rest of D2 in the second review).
func TestProxyEndWhileWriteStuck(t *testing.T) {
	socket, arrived := stuckHub(t, func(w http.ResponseWriter, _ *http.Request, id json.RawMessage) {
		writeResult(w, id, map[string]any{})
	})
	grace := make(chan struct{})
	gated := make(chan bool, 8)
	b := startBridge(t, connectTo(socket).connect, func(p *proxy) {
		p.endGrace = time.Millisecond
		p.graceStarted = func() { close(grace) }
		p.gotLine = func(g bool) { gated <- g }
	})
	nextGated := func() bool {
		t.Helper()
		select {
		case g := <-gated:
			return g
		case <-time.After(waitLimit):
			t.Fatalf("the main loop did not receive a line within %s", waitLimit)
			return false
		}
	}
	b.send(bigRequest(1))
	nextGated()
	waitClosed(t, arrived, "the big request at the hub")
	b.send(request(2, "ping"))
	if !nextGated() {
		t.Fatal("the next line was taken while the request was being written")
	}
	b.closeStdin()
	waitClosed(t, grace, "the wait after the end of stdin")
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
}

// TestProxyLookFailsWhileWriteStuck: while the write of a request does not
// end, a look at the hub that another exchange asked for, and that fails,
// still ends the relay with its error (N1 of the second review).
func TestProxyLookFailsWhileWriteStuck(t *testing.T) {
	exitGate, exitNow := releaser(t)
	socket, arrived := stuckHub(t, func(w http.ResponseWriter, r *http.Request, _ json.RawMessage) {
		select {
		case <-exitGate:
		case <-r.Context().Done():
			return
		}
		w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	lost := &Error{Kind: KindLost, Err: errors.New("test: the hub is gone")}
	c := connectTo(socket)
	c.answers = append(c.answers, connectAnswer{err: lost})
	b := startBridge(t, c.connect, nil)
	b.send(request(1, "tools/call"))
	b.send(bigRequest(2))
	waitClosed(t, arrived, "the big request at the hub")
	exitNow()
	got := b.collect(2)
	requireError(t, got["1"], "1", reasonHubUnavailable, 0, "")
	requireError(t, got["2"], "2", reasonHubUnavailable, 0, "")
	if err := b.wait(); err != lost { //nolint:errorlint // the very value of connect
		t.Fatalf("run = %v, want the error of connect", err)
	}
}

// TestProxyDeleteBeforeInitializeAnswer: a session id that came with the
// headers of the answer to initialize is ended with DELETE, also when the
// relay ends before the answer itself came (N3 of the second review).
func TestProxyDeleteBeforeInitializeAnswer(t *testing.T) {
	f, socket := newFakeHub(t)
	release, _ := releaser(t)
	f.handlers["initialize"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		w.Header().Set("Mcp-Session-Id", "sess-1")
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-release
	}
	b := startBridge(t, connectTo(socket).connect, func(p *proxy) { p.endGrace = time.Millisecond })
	b.send(initializeRequest(1, "2025-11-25"))
	if m := b.nextMsg(); m.Method != "notifications/progress" {
		t.Fatalf("stdout got %+v first", m)
	}
	b.closeStdin()
	if err := b.wait(); err != nil {
		t.Fatal(err)
	}
	if n := f.count(http.MethodDelete); n != 1 {
		t.Fatalf("DELETE reached the hub %d times, want 1", n)
	}
	if s := f.header(http.MethodDelete).Get("Mcp-Session-Id"); s != "sess-1" {
		t.Fatalf("DELETE with session %q", s)
	}
}

// TestProxyLookWithSessionQueued: two messages sent again share a look at the
// hub without a session; the session comes after the first of them went
// again. Before the second goes, connect is asked again, with the session
// (the rest of D8 in the second review).
func TestProxyLookWithSessionQueued(t *testing.T) {
	f, socket := newFakeHub(t)
	initGate, answerInit := releaser(t)
	rGate, failR := releaser(t)
	nGate, failN := releaser(t)
	n2Gate, answerN2 := releaser(t)
	n2Arrived := make(chan struct{})
	f.handlers["initialize"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		<-initGate
		w.Header().Set("Mcp-Session-Id", "sess-1")
		writeResult(w, id, map[string]any{"protocolVersion": "2025-11-25"})
	}
	var rCalls, nCalls atomic.Int32
	f.handlers["slow"] = func(w http.ResponseWriter, id json.RawMessage, _ []byte) {
		if rCalls.Add(1) == 1 {
			<-rGate
			w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeResult(w, id, map[string]any{})
	}
	f.handlers["notifications/x"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		if nCalls.Add(1) == 1 {
			<-nGate
			w.Header().Set(hub.RelayErrorHeader, hub.CodeUpstreamExited)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		close(n2Arrived)
		<-n2Gate
		w.WriteHeader(http.StatusAccepted)
	}
	var mu sync.Mutex
	var calls []connectCall
	looking := make(chan struct{})
	lookGate, openLook := releaser(t)
	connect := func(ctx context.Context, respawn, session bool) (string, error) {
		mu.Lock()
		calls = append(calls, connectCall{respawn: respawn, session: session})
		n := len(calls)
		mu.Unlock()
		if n == 2 {
			close(looking)
			select {
			case <-lookGate:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return socket, nil
	}
	b := startBridge(t, connect, nil)

	b.send(initializeRequest(1, "2025-11-25"))
	b.send(request(2, "slow"))
	b.send(notification("notifications/x"))
	// The request fails first: the relay looks at the hub (no session).
	failR()
	waitClosed(t, looking, "the look at the hub")
	// The notification fails on the same hub: it shares that look.
	failN()
	openLook()
	// The notification goes again first; while it waits for its status,
	// the session comes.
	waitClosed(t, n2Arrived, "the notification sent again")
	answerInit()
	requireResult(t, b.nextMsg(), "1")
	answerN2()
	requireResult(t, b.nextMsg(), "2")

	mu.Lock()
	got := slices.Clone(calls)
	mu.Unlock()
	want := []connectCall{{respawn: false, session: false}, {respawn: true, session: false}, {respawn: true, session: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("connect calls = %v, want %v", got, want)
	}
}

// TestProxyQueueBudget: while the hub is not there, the lines that wait stay
// within the budget of bytes (§6.2; D6): a line that does not fit is not
// taken into the queue until the hub is there. The main loop holds it, and
// the stdin reader holds at most one more line, read ahead.
func TestProxyQueueBudget(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	c := connectTo(h.socket)
	c.gate = make(chan struct{})
	var mu sync.Mutex
	most := 0
	second := make(chan struct{})
	var lines atomic.Int32
	b := startBridge(t, c.connect, func(p *proxy) {
		p.maxQueued = 100
		p.onQueue = func(_, bytes int) {
			mu.Lock()
			most = max(most, bytes)
			mu.Unlock()
		}
		p.gotLine = func(bool) {
			if lines.Add(1) == 2 {
				close(second)
			}
		}
	})
	b.send(sized(1, 60))
	b.send(sized(2, 60))
	// The main loop has the second line before the hub is there.
	waitClosed(t, second, "the second line at the main loop")
	close(c.gate)
	got := b.collect(2)
	requireResult(t, got["1"], "1")
	requireResult(t, got["2"], "2")
	mu.Lock()
	defer mu.Unlock()
	if most > 100 {
		t.Fatalf("%d bytes waited for the hub, over the budget of 100", most)
	}
}

// TestProxyStderrOneWriter: the lines of the stdin reader and of the
// exchanges go to stderr through one writer (D10): Options.Stderr may be a
// plain bytes.Buffer. A second writer is what the race detector sees.
func TestProxyStderrOneWriter(t *testing.T) {
	f, socket := newFakeHub(t)
	release, releaseNow := releaser(t)
	arrived := make(chan struct{})
	f.handlers["notifications/bad"] = func(w http.ResponseWriter, _ json.RawMessage, _ []byte) {
		close(arrived)
		<-release
		w.WriteHeader(http.StatusInternalServerError)
	}
	var stderr bytes.Buffer
	inR, inW := io.Pipe()
	t.Cleanup(func() { _ = inR.Close(); _ = inW.Close() })
	p := newProxy(Options{Stdin: inR, Stdout: io.Discard, Stderr: &stderr}, connectTo(socket).connect)
	// The wait after the end of stdin lasts until the notification is
	// answered: the end of stdin may come first.
	p.endGrace = 2 * waitLimit
	done := make(chan error, 1)
	go func() { done <- p.run(context.Background()) }()
	go func() { _, _ = io.WriteString(inW, notification("notifications/bad")+"\n") }()
	// The notification is at the hub (sent: the hub was there), so the end
	// of stdin cannot come before it. Then the reader (the last line) and
	// the exchange (the status) write to stderr, in no fixed order.
	waitClosed(t, arrived, "the notification at the hub")
	go func() {
		_, _ = io.WriteString(inW, "partial")
		_ = inW.Close()
	}()
	releaseNow()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(waitLimit):
		t.Fatalf("the relay did not end within %s", waitLimit)
	}
	s := stderr.String()
	for _, want := range []string{"HTTP status 500", "had no line break"} {
		if !strings.Contains(s, want) {
			t.Errorf("stderr %q has no %q", s, want)
		}
	}
}

// gateStep runs f, a callback of the transport, and reports whether the
// exchange let the main loop go on in it. The "go on" goes over an
// unbuffered channel, so the answer does not depend on timing.
func gateStep(t *testing.T, x *exchange, f func()) bool {
	t.Helper()
	done := make(chan struct{})
	go func() {
		f()
		close(done)
	}()
	select {
	case <-x.progress:
		waitClosed(t, done, "the end of the callback")
		return true
	case <-done:
		return false
	case <-time.After(waitLimit):
		t.Fatalf("the callback did not return within %s", waitLimit)
	}
	return false
}

// TestExchangeGate: when the main loop may go on after a message (§6.6),
// with the callbacks of the transport called by hand (T1, D3). A request
// goes on once it was written to the end; while an attempt writes it, a
// response that came first does not let it go on. A notification goes on
// with its status, not with its write.
func TestExchangeGate(t *testing.T) {
	p := newProxy(Options{Stdout: io.Discard}, nil)
	exchangeFor := func(line string) (*exchange, *httptrace.ClientTrace) {
		_, _, msg := classify([]byte(line))
		x := p.newExchange(context.Background(), &queued{msg: msg}, 1)
		return x, x.trace()
	}
	failed := httptrace.WroteRequestInfo{Err: errors.New("test: the write failed")}

	x, tr := exchangeFor(request(1, "tools/call"))
	tr.GotConn(httptrace.GotConnInfo{})
	if x.writeWait() == nil {
		t.Fatal("a request may go on while it is being written")
	}
	if gateStep(t, x, func() { tr.WroteRequest(failed) }) {
		t.Fatal("a write that failed let the main loop go on")
	}
	if x.writeWait() != nil {
		t.Fatal("the attempt ended, but the request still waits for it")
	}
	tr.GotConn(httptrace.GotConnInfo{}) // the transport tries again
	wait := x.writeWait()
	if wait == nil {
		t.Fatal("a request may go on while it is being written again")
	}
	if !gateStep(t, x, func() { tr.WroteRequest(httptrace.WroteRequestInfo{}) }) {
		t.Fatal("a request written to the end did not let the main loop go on")
	}
	select {
	case <-wait:
	default:
		t.Fatal("the end of the write was not told")
	}

	n, tn := exchangeFor(notification("notifications/x"))
	tn.GotConn(httptrace.GotConnInfo{})
	if gateStep(t, n, func() { tn.WroteRequest(httptrace.WroteRequestInfo{}) }) {
		t.Fatal("a notification went on when it was written")
	}
}

// TestExchangeStatusBeforeWritten: a request whose status comes while its body
// is still being written does not let the main loop go on at the status
// (§6.6; review D3). The fake hub answers with an SSE stream at once, without
// reading the body (8 MiB, more than a socket holds), and holds the stream
// open after a first event. That event reaches stdout while the "go on" must
// not have been given; the answer and the end of the stream come after the
// release, and only then the "go on".
func TestExchangeStatusBeforeWritten(t *testing.T) {
	release, releaseNow := releaser(t)
	socket := serveFakeHub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}\n\n")
	})
	outR, outW := io.Pipe()
	t.Cleanup(func() { _ = outW.Close(); _ = outR.Close() })
	lines := make(chan []byte, 4)
	go func() {
		r := bufio.NewReader(outR)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				lines <- line
			}
			if err != nil {
				return
			}
		}
	}()
	p := newProxy(Options{Stdout: outW}, nil)
	transport := newHubTransport(socket)
	t.Cleanup(transport.CloseIdleConnections)
	pad := strings.Repeat("x", 8<<20)
	_, _, msg := classify([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"pad":"` + pad + `"}}`))
	x := p.newExchange(context.Background(), &queued{msg: msg}, 1)
	t.Cleanup(func() { x.cancel(nil) })
	p.wg.Add(1)
	go p.runExchange(x, transport)

	select {
	case <-x.progress:
		t.Fatal("the main loop was let go on at the status, while the request was still being written")
	case line := <-lines:
		if !strings.Contains(string(line), "notifications/progress") {
			t.Fatalf("stdout got %q first", line)
		}
	case <-time.After(waitLimit):
		t.Fatalf("no event of the stream within %s", waitLimit)
	}
	releaseNow()
	select {
	case ev := <-x.progress:
		if ev != nil {
			t.Fatalf("the exchange handed over %+v", *ev)
		}
	case <-time.After(waitLimit):
		t.Fatalf("no \"go on\" after the end of the stream within %s", waitLimit)
	}
	select {
	case line := <-lines:
		if !strings.Contains(string(line), `"id":1`) {
			t.Fatalf("stdout got %q, want the answer to id 1", line)
		}
	case <-time.After(waitLimit):
		t.Fatalf("no answer to id 1 on stdout within %s", waitLimit)
	}
	ended := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(ended)
	}()
	waitClosed(t, ended, "the end of the exchange")
}

// TestExchangeOneAnswer: a request gets one answer (§7.4; D4). Once a
// message is handed over to be sent again, the end of the exchange answers
// none of its requests, and a closed exchange hands nothing over; once the
// relay answered a request, the hub's answer is not written for it, and the
// other way round.
func TestExchangeOneAnswer(t *testing.T) {
	var out bytes.Buffer
	p := newProxy(Options{Stdout: &out}, nil)
	exchangeFor := func(id int) *exchange {
		_, _, msg := classify([]byte(request(id, "tools/call")))
		return p.newExchange(context.Background(), &queued{msg: msg}, 1)
	}
	lost := failure{reason: reasonSessionLost}
	lines := func() []string { return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") }

	x := exchangeFor(1)
	if !x.claimForRetry() {
		t.Fatal("an open exchange did not hand over its requests")
	}
	x.close(&lost)
	if out.Len() != 0 {
		t.Fatalf("the end answered a request that was handed over: %s", out.String())
	}
	closed := exchangeFor(2)
	closed.close(nil)
	if closed.claimForRetry() {
		t.Fatal("a closed exchange handed over its requests")
	}

	y := exchangeFor(3)
	y.close(&lost)
	if r := y.deliver([]byte(`{"jsonrpc":"2.0","id":3,"result":{}}`)); r != stopped {
		t.Fatalf("deliver after close = %d", r)
	}
	z := exchangeFor(4)
	z.deliver([]byte(`{"jsonrpc":"2.0","id":4,"result":{}}`))
	z.close(&lost)
	got := lines()
	if len(got) != 2 || !strings.Contains(got[0], `"id":3,"error"`) || got[1] != `{"jsonrpc":"2.0","id":4,"result":{}}` {
		t.Fatalf("stdout %q", got)
	}
}

// --- Pieces ---------------------------------------------------------------

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		line    string
		kind    lineKind
		answers []string
		ids     []string
		init    bool
	}{
		{line: "", kind: lineSkip},
		{line: " \t\r", kind: lineSkip},
		{line: "{", kind: lineAnswer, answers: []string{`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"mcp-repo-relay: the message is not valid JSON","data":{"source":"mcp-repo-relay","reason":"parse_error"}}}`}},
		{line: "null", kind: lineAnswer, answers: []string{`{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"mcp-repo-relay: the message is not a valid JSON-RPC request","data":{"source":"mcp-repo-relay","reason":"invalid_request"}}}`}},
		{line: `{"jsonrpc":"2.0","id":"a","method":"server/discover"}`, kind: lineAnswer, answers: []string{`{"jsonrpc":"2.0","id":"a","error":{"code":-32601,"message":"` + discoverMessage + `"}}`}},
		{line: `{"jsonrpc":"2.0","method":"server/discover"}`, kind: lineSkip},
		{line: `{"jsonrpc":"2.0","id":null,"method":"x"}`, kind: lineSend, ids: []string{"null"}},
		{line: `{"jsonrpc":"2.0","id":1,"method":"initialize"}`, kind: lineSend, ids: []string{"1"}, init: true},
		{line: `{"jsonrpc":"2.0","method":"notifications/initialized"}`, kind: lineSend},
		{line: `{"jsonrpc":"2.0","id":5,"result":{}}`, kind: lineSend},
		{line: `[{"jsonrpc":"2.0","id":1,"method":"a"},2,{"jsonrpc":"2.0","method":"n"},{"jsonrpc":"2.0","id":3,"method":"b"}]`, kind: lineSend, ids: []string{"1", "3"}},
		{line: `[]`, kind: lineSend},
		{line: `[{"jsonrpc":"2.0","method":"server/discover"},{"jsonrpc":"2.0","id":4,"method":"b"}]`, kind: lineAnswer, answers: []string{`{"jsonrpc":"2.0","id":4,"error":{"code":-32600,"message":"mcp-repo-relay: the message is not a valid JSON-RPC request","data":{"source":"mcp-repo-relay","reason":"invalid_request"}}}`}},
		// Member names are matched exactly, as JSON-RPC does (P2), after
		// their escapes are read.
		{line: `{"jsonrpc":"2.0","id":1,"method":"server/discover","Method":"ping"}`, kind: lineAnswer, answers: []string{`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"` + discoverMessage + `"}}`}},
		{line: `{"jsonrpc":"2.0","ID":1,"method":"tools/list"}`, kind: lineSend},
		{line: `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, kind: lineSend, ids: []string{"2"}},
		{line: `{"jsonrpc":"2.0","id":3,"METHOD":"initialize","method":"x"}`, kind: lineSend, ids: []string{"3"}},
	} {
		kind, answers, msg := classify([]byte(tc.line))
		if kind != tc.kind {
			t.Errorf("%q: kind %d, want %d", tc.line, kind, tc.kind)
			continue
		}
		var got []string
		for _, a := range answers {
			got = append(got, string(a))
		}
		if !slices.Equal(got, tc.answers) {
			t.Errorf("%q: answers %q, want %q", tc.line, got, tc.answers)
		}
		if msg == nil {
			continue
		}
		var ids []string
		for _, id := range msg.ids {
			ids = append(ids, string(id))
		}
		if !slices.Equal(ids, tc.ids) || msg.initialize != tc.init || string(msg.line) != tc.line {
			t.Errorf("%q: ids %q, initialize %v", tc.line, ids, msg.initialize)
		}
	}
}

func TestReadHubMessage(t *testing.T) {
	for _, tc := range []struct {
		msg    string
		ok     bool
		ids    []string
		errors bool
	}{
		{`{"jsonrpc":"2.0","id":1,"result":null}`, true, []string{"1"}, false},
		{`{"jsonrpc":"2.0","id":"x","error":{"code":1,"message":"m"}}`, true, []string{`"x"`}, true},
		{`{"jsonrpc":"2.0","id":1,"method":"sampling/createMessage"}`, true, nil, false},
		{`{"jsonrpc":"2.0","method":"notifications/progress"}`, true, nil, false},
		{`[{"jsonrpc":"2.0","id":1,"error":{}},{"jsonrpc":"2.0","id":2,"error":{}}]`, true, []string{"1", "2"}, true},
		{`[{"jsonrpc":"2.0","id":1,"result":{}},{"jsonrpc":"2.0","id":2,"error":{}}]`, true, []string{"1", "2"}, false},
		// Not a JSON-RPC message (P3): nothing of it is written.
		{`{"jsonrpc":"2.0","id":1}`, false, nil, false},
		{`null`, false, nil, false},
		{`42`, false, nil, false},
		{`[]`, false, nil, false},
		{`[{"jsonrpc":"2.0","id":1,"result":{}},3]`, false, nil, false},
		// Exact member names (P2).
		{`{"jsonrpc":"2.0","id":1,"Result":{}}`, false, nil, false},
		{`{"jsonrpc":"2.0","ID":1,"result":{}}`, false, nil, false},
		{`{"jsonrpc":"2.0","id":1,"result":{},"Method":"x"}`, true, []string{"1"}, false},
	} {
		hm, ok := readHubMessage([]byte(tc.msg))
		if ok != tc.ok {
			t.Errorf("%s: ok %v, want %v", tc.msg, ok, tc.ok)
			continue
		}
		var ids []string
		for _, id := range hm.answered {
			ids = append(ids, string(id))
		}
		if !slices.Equal(ids, tc.ids) || hm.errorsOnly != tc.errors {
			t.Errorf("%s: %q (errors only %v), want %q (%v)", tc.msg, ids, hm.errorsOnly, tc.ids, tc.errors)
		}
	}
	one := idKey(json.RawMessage("1"))
	for _, tc := range []struct{ msg, want string }{
		{`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`, "2025-06-18"},
		{`{"jsonrpc":"2.0","id":1.0,"result":{"protocolVersion":"2025-06-18"}}`, "2025-06-18"},
		// Present, but not for a header (P7): the caller decides.
		{`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"a\nb"}}`, "a\nb"},
		{`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":""}}`, ""},
		// In a batch (P7): the element that answers the id.
		{`[{"jsonrpc":"2.0","id":2,"result":{"protocolVersion":"x"}},{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":""}}]`, ""},
		{`[{"jsonrpc":"2.0","method":"n"},{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}]`, "2025-06-18"},
	} {
		if v, ok := protocolVersion([]byte(tc.msg), one); !ok || v != tc.want {
			t.Errorf("%s: protocolVersion = %q, %v, want %q", tc.msg, v, ok, tc.want)
		}
	}
	for _, msg := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":7}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":null}}`, // N2: no version
		`{"jsonrpc":"2.0","id":1,"error":{}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"ProtocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":1,"Result":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"result":{"protocolVersion":"2025-06-18"}}`,
		`[{"jsonrpc":"2.0","id":2,"result":{"protocolVersion":"2025-06-18"}}]`,
	} {
		if v, ok := protocolVersion([]byte(msg), one); ok {
			t.Errorf("%s: protocolVersion %q", msg, v)
		}
	}
}

// TestIDKey: ids are compared by value (P1): a string by its characters, a
// number by its value, whatever their spelling.
func TestIDKey(t *testing.T) {
	for _, same := range [][]string{
		{`"a"`, `"a"`, ` "a" `},
		{`"a<b"`, `"a<b"`},
		{`1`, `1.0`, `10e-1`, `1E0`, `0.1e1`, `1e+0`},
		{`0`, `-0`, `0.000`, `0e5`},
		{`-25`, `-2.5e1`, `-250e-1`},
		{`null`, ` null`},
	} {
		for _, id := range same[1:] {
			if idKey(json.RawMessage(id)) != idKey(json.RawMessage(same[0])) {
				t.Errorf("idKey(%s) = %q, idKey(%s) = %q", id, idKey(json.RawMessage(id)), same[0], idKey(json.RawMessage(same[0])))
			}
		}
	}
	for _, pair := range [][2]string{
		{`1`, `"1"`}, {`1`, `2`}, {`1`, `-1`}, {`10`, `1`}, {`1e999999999`, `1e999999998`}, {`"a"`, `"A"`}, {`null`, `"null"`},
	} {
		if idKey(json.RawMessage(pair[0])) == idKey(json.RawMessage(pair[1])) {
			t.Errorf("idKey(%s) = idKey(%s)", pair[0], pair[1])
		}
	}
	// An exponent too large to read cheaply keeps its spelling.
	if k := idKey(json.RawMessage(`1e99999999999999999999`)); !strings.Contains(k, "99999999999999999999") {
		t.Errorf("idKey of a huge exponent = %q", k)
	}
}

// TestHeaderSafe: a value is sent as a header when it is visible ASCII, of
// any length (P7; §6.4 sets no limit).
func TestHeaderSafe(t *testing.T) {
	for v, want := range map[string]bool{
		"sess-1":                    true,
		strings.Repeat("s", 1025):   true,
		strings.Repeat("s", 64<<10): true,
		"":                          false,
		"a b":                       false,
		"a\x7f":                     false,
		"caf\xc3\xa9":               false,
	} {
		if headerSafe(v) != want {
			t.Errorf("headerSafe(%.20q) = %v", v, !want)
		}
	}
}

func TestSSEReader(t *testing.T) {
	stream := ": comment\n\n" +
		"data: one\n\n" +
		"event: other\ndata: skipped\n\n" +
		"id: 3\ndata:\n\n" +
		"event: message\r\ndata: a\r\ndata:b\r\n\r\n" +
		"data:  two spaces\rdata: x\r\r" +
		"data: after cr\n\n" +
		"field without colon\ndata: z\n\n" +
		"data: incomplete"
	s := newSSEReader(strings.NewReader(stream), 64)
	var got []string
	for {
		data, err := s.next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			break
		}
		got = append(got, string(data))
	}
	want := []string{"one", "a\nb", " two spaces\nx", "after cr", "z"}
	if !slices.Equal(got, want) || s.lastID != "3" {
		t.Fatalf("events %q (id %q), want %q (id 3)", got, s.lastID, want)
	}
	big := newSSEReader(strings.NewReader("data: "+strings.Repeat("x", 65)+"\n\n"), 64)
	if _, err := big.next(); !errors.Is(err, errEventTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	joined := newSSEReader(strings.NewReader("data: "+strings.Repeat("x", 40)+"\ndata: "+strings.Repeat("x", 40)+"\n\n"), 64)
	if _, err := joined.next(); !errors.Is(err, errEventTooLarge) {
		t.Fatalf("joined over the limit: %v", err)
	}
	// Every line of an event counts against the limit, not only its data
	// (P8).
	named := newSSEReader(strings.NewReader("event: "+strings.Repeat("x", 40)+"\nid: "+strings.Repeat("y", 40)+"\ndata: a\n\n"), 64)
	if _, err := named.next(); !errors.Is(err, errEventTooLarge) {
		t.Fatalf("event lines over the limit: %v", err)
	}
	// One byte order mark at the start of the stream is ignored (the
	// standard; P8); later ones are not.
	bom := newSSEReader(strings.NewReader("\xef\xbb\xbfdata: one\n\n\xef\xbb\xbfdata: two\n\ndata: three\n\n"), 64)
	var events []string
	for {
		data, err := bom.next()
		if err != nil {
			break
		}
		events = append(events, string(data))
	}
	if !slices.Equal(events, []string{"one", "three"}) {
		t.Fatalf("events with a BOM %q", events)
	}
}

func TestReadHostLine(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("abc\n\n"+strings.Repeat("y", 40)+"\n"+strings.Repeat("z", 20)+"\nlast"), 16)
	for _, want := range []struct {
		line    string
		tooLong bool
		err     error
	}{
		{"abc", false, nil},
		{"", false, nil},
		{"", true, nil},
		{strings.Repeat("z", 20), false, nil},
		{"last", false, io.EOF},
	} {
		line, tooLong, err := readHostLine(r, 20)
		if string(line) != want.line || tooLong != want.tooLong || !errors.Is(err, want.err) {
			t.Fatalf("got %q %v %v, want %q %v %v", line, tooLong, err, want.line, want.tooLong, want.err)
		}
	}
}

func TestErrorMessage(t *testing.T) {
	got := string(errorMessage(json.RawMessage(` "id-1" `), failure{reason: reasonHubError, status: 503, relayError: hub.CodeUpstreamExited}))
	want := `{"jsonrpc":"2.0","id":"id-1","error":{"code":-32603,"message":"mcp-repo-relay: the hub could not pass on the request","data":{"source":"mcp-repo-relay","reason":"hub_error","http_status":503,"relay_error":"upstream_exited"}}}`
	if got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	if got := string(errorMessage(nil, failure{reason: reasonHubError, relayError: "made_up " + dummyToken})); strings.Contains(got, "made_up") {
		t.Fatalf("an unknown code is repeated: %s", got)
	}
	for reason := range reasonMessages {
		if !strings.HasPrefix(reasonMessages[reason], "mcp-repo-relay: ") {
			t.Errorf("%s: %q", reason, reasonMessages[reason])
		}
	}
}
