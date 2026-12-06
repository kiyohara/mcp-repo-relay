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

// Tests of the bridge (docs/design/m2-relay.md §6, §7, §10.2, §12.3 "relay
// (中継)"). The hub is a hub.Server in the test process in front of an
// upstream in the test process, or, for the answers that a hub.Server cannot
// be made to give, a plain HTTP server on the socket ("fake hub"). The relay
// is a proxy whose stdin and stdout are pipes; the start of the hub is the
// connect seam. Nothing is timed: a test waits for what must happen, bounded
// by waitLimit for a failure.

// dummyToken stands for a token in the bodies that the relay must not repeat
// (docs/test-doubles.md §3).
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

// send writes one line to the relay's stdin.
func (b *bridge) send(line string) {
	b.t.Helper()
	if _, err := io.WriteString(b.stdin, line+"\n"); err != nil {
		b.t.Fatalf("writing to the relay's stdin: %v", err)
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
// s (docs/design/m2-relay.md §12.1).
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
	if _, err := io.WriteString(b.stdin, request(4, "tools/list")); err != nil {
		t.Fatal(err)
	}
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
	handlers map[string]func(w http.ResponseWriter, id json.RawMessage, body []byte)
}

func newFakeHub(t *testing.T) (*fakeHub, string) {
	t.Helper()
	f := &fakeHub{counts: map[string]int{}, handlers: map[string]func(http.ResponseWriter, json.RawMessage, []byte){}}
	socket := serveFakeHub(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method, id := methodOf(body)
		if bytes.HasPrefix(body, []byte("[")) {
			method = "batch"
		}
		f.mu.Lock()
		f.counts[method]++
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
// sends early is caught when its request reaches the upstream before the
// release; without timing, the test cannot wait for that.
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
	b := startBridge(t, connectTo(h.socket).connect, nil)

	b.send(notification("notifications/slow"))
	<-arrived
	b.send(request(1, "tools/list"))
	blocked.Store(false)
	releaseNow()
	b.send(request(2, "ping"))
	got := b.collect(2)
	requireResult(t, got["1"], "1")
	requireResult(t, got["2"], "2")
	if early.Load() {
		t.Fatal("tools/list reached the upstream before the notification was answered")
	}
	if m := up.methods(); !slices.Equal(m, []string{"notifications/slow", "tools/list", "ping"}) {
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
	stderr := b.stderr.String()
	requireNoToken(t, "stderr", stderr)
	if n := strings.Count(stderr, "this is a bug of mcp-repo-relay"); n != 4 {
		t.Errorf("%d bug lines on stderr, want 4:\n%s", n, stderr)
	}
	if !strings.Contains(stderr, `the hub could not pass on the notification "notifications/x" (shutting_down)`) {
		t.Errorf("stderr: %s", stderr)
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

// TestProxyKeepAliveExited sends requests of 16 KiB and 300 KiB to a hub
// whose upstream has exited: every one is read as 503 upstream_exited, none
// as a failed write (the relay keeps the connection alive; §6.3, §12.3).
func TestProxyKeepAliveExited(t *testing.T) {
	up := newTestUpstream(t)
	h := newTestHub(t, up.url(t), nil)
	close(h.upstreamDone)
	c := connectTo(h.socket)
	b := startBridge(t, c.connect, nil)
	id := 0
	for _, size := range []int{16 << 10, 300 << 10} {
		for range 20 {
			id++
			b.send(sized(id, size))
			requireError(t, b.nextMsg(), fmt.Sprint(id), reasonHubError, http.StatusServiceUnavailable, hub.CodeUpstreamExited)
		}
	}
	if n := len(c.callList()); n != 1+id {
		t.Fatalf("%d connect calls, want %d", n, 1+id)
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
	up.hook = func(_ http.ResponseWriter, r *http.Request, c upstreamCall) bool {
		if c.method == "notifications/stuck" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return true
		}
		return false
	}
	h := newTestHub(t, up.url(t), nil)
	b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) { p.notifyTimeout = 50 * time.Millisecond })
	b.send(notification("notifications/stuck"))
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
		b := startBridge(t, connectTo(h.socket).connect, func(p *proxy) { p.endGrace = waitLimit })
		b.send(request(1, "tools/call"))
		up.waitCalls(t, 1)
		b.closeStdin()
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
		<-canceled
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
	<-canceled
	b.noMore()
	calls := up.waitCalls(t, 3)
	if last := calls[len(calls)-1]; last.httpMethod != http.MethodDelete || last.header.Get("Mcp-Session-Id") != "sess-1" {
		t.Fatalf("last upstream request %s %v", last.httpMethod, last.header)
	}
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
	<-canceled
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
			<-c.canceled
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
		msg string
		ids []string
	}{
		{`{"jsonrpc":"2.0","id":1,"result":null}`, []string{"1"}},
		{`{"jsonrpc":"2.0","id":"x","error":{"code":1,"message":"m"}}`, []string{`"x"`}},
		{`{"jsonrpc":"2.0","id":1,"method":"sampling/createMessage"}`, nil},
		{`{"jsonrpc":"2.0","method":"notifications/progress"}`, nil},
		{`{"jsonrpc":"2.0","id":1}`, nil},
		{`[{"jsonrpc":"2.0","id":1,"result":{}},3,{"jsonrpc":"2.0","id":2,"error":{}}]`, []string{"1", "2"}},
	} {
		var ids []string
		for _, id := range readHubMessage([]byte(tc.msg)).answered {
			ids = append(ids, string(id))
		}
		if !slices.Equal(ids, tc.ids) {
			t.Errorf("%s: %q, want %q", tc.msg, ids, tc.ids)
		}
	}
	if v, ok := protocolVersion([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)); !ok || v != "2025-06-18" {
		t.Errorf("protocolVersion = %q, %v", v, ok)
	}
	for _, msg := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":7}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"a\nb"}}`,
		`{"jsonrpc":"2.0","id":1,"error":{}}`,
	} {
		if v, ok := protocolVersion([]byte(msg)); ok {
			t.Errorf("%s: protocolVersion %q", msg, v)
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
