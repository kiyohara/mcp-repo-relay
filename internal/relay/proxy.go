package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// The bridge between the host's stdio and the hub's Streamable HTTP
// (docs/design/m2-relay.md §6, §7).

const (
	// notifyTimeout bounds the wait for the response headers of a POST that
	// carries no request (a notification, or a response of the host), so
	// that a hub that does not answer cannot hold up the lines after it
	// (§6.3).
	notifyTimeout = 30 * time.Second
	// stdinEndGrace is how long the requests in flight may still finish
	// after stdin has ended (§6.7).
	stdinEndGrace = time.Second
	// deleteTimeout bounds the DELETE of the session at the end (§6.7, §9.1).
	deleteTimeout = time.Second
	// hubDialTimeout bounds a dial of the hub's socket (§6.3).
	hubDialTimeout = 5 * time.Second
	// hubIdleTimeout is how long an idle connection to the hub is kept
	// (§6.3).
	hubIdleTimeout = 90 * time.Second
	// hubIdleConns bounds the idle connections to the hub that are kept.
	hubIdleConns = 64
	// maxQueuedLines and maxQueuedBytes bound the lines that wait for the
	// hub; over them the relay stops reading stdin until it is connected
	// (§6.2).
	maxQueuedLines = 1024
	maxQueuedBytes = hub.MaxRequestBody
	// maxErrorBody bounds what is read of a response that is not 2xx, to
	// pass on the JSON-RPC error in it (§7.2).
	maxErrorBody = 64 << 10
	// hubURL is where the relay posts. The host name is never looked at:
	// the connection is the socket (§6.3).
	hubURL = "http://mcp-repo-relay" + hub.MCPPath
)

// connectFunc returns the socket of a usable hub (docs/design/m2-relay.md
// §5, §8). The bridge calls it once when it begins, with respawn false, and
// again before it sends a message a second time (§7.5), with respawn true.
// session tells whether the bridge holds an MCP session (Mcp-Session-Id):
// a relay with a session does not start a new hub (§8), and that decision is
// the caller's, not the bridge's. ctx is canceled when the bridge ends. A
// failure is an *Error, which the bridge returns as it is; ctx.Err() after
// the bridge canceled ctx is not a failure.
type connectFunc func(ctx context.Context, respawn, session bool) (string, error)

// proxy relays the host's stdio to the hub. One proxy runs once.
type proxy struct {
	o       Options
	connect connectFunc

	// Limits and times; the zero value means the constant. Tests make them
	// smaller.
	maxLine       int           // a line of stdin, and a message of the hub (hub.MaxRequestBody)
	notifyTimeout time.Duration // notifyTimeout
	endGrace      time.Duration // stdinEndGrace

	out       *stdoutWriter
	stderr    io.Writer
	userAgent string

	// events carries what the exchanges hand to the main loop after it went
	// on: a message to send again, or the end of the relay.
	events chan event
	// stopping is closed when the main loop begins to end.
	stopping chan struct{}
	// wg counts the exchanges.
	wg sync.WaitGroup

	mu        sync.Mutex
	session   string // Mcp-Session-Id, once initialize answered with it
	version   string // result.protocolVersion of the answer to initialize
	exchanges map[*exchange]struct{}
	// endFailure is set when the relay ends with an error: the requests
	// that an exchange hands over after the end get it as their answer.
	endFailure *failure
}

// newProxy returns the bridge for o. connect finds the hub.
func newProxy(o Options, connect connectFunc) *proxy {
	stderr := o.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	return &proxy{
		o:         o,
		connect:   connect,
		out:       &stdoutWriter{w: o.Stdout, broken: make(chan struct{})},
		stderr:    stderr,
		userAgent: "mcp-repo-relay/" + version.String(),
		events:    make(chan event),
		stopping:  make(chan struct{}),
		exchanges: map[*exchange]struct{}{},
	}
}

func (p *proxy) lineLimit() int {
	if p.maxLine > 0 {
		return p.maxLine
	}
	return hub.MaxRequestBody
}

func (p *proxy) notifyLimit() time.Duration {
	if p.notifyTimeout > 0 {
		return p.notifyTimeout
	}
	return notifyTimeout
}

func (p *proxy) stdinGrace() time.Duration {
	if p.endGrace > 0 {
		return p.endGrace
	}
	return stdinEndGrace
}

// stdoutWriter is the one writer of stdout (§6.5): one message and its line
// break in one Write, under a lock. After a failed write it writes nothing
// more, and broken is closed.
type stdoutWriter struct {
	mu     sync.Mutex
	w      io.Writer
	failed bool
	broken chan struct{}
}

// write writes msg, a compact JSON value, as one line. It reports whether it
// could.
func (s *stdoutWriter) write(msg []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return false
	}
	buf := make([]byte, 0, len(msg)+1)
	buf = append(buf, msg...)
	buf = append(buf, '\n')
	if _, err := s.w.Write(buf); err != nil {
		s.failed = true
		close(s.broken)
		return false
	}
	return true
}

// queued is a message of the host that waits to be sent.
type queued struct {
	msg *hostMessage
	// retried is true once it is sent the second time (§7.5).
	retried bool
}

// event is what an exchange hands to the main loop: a message to send again
// (retry), or the end of the relay (fatal).
type event struct {
	retry *queued
	// gen is the generation of the hub the message went to.
	gen int
	// cause answers the requests of retry when it was sent twice already.
	cause failure

	fatal error
	// fatalCause answers the requests that wait when the relay ends.
	fatalCause failure
}

// stdinItem is a line of stdin, or its end.
type stdinItem struct {
	line    []byte
	tooLong bool
	end     bool
}

// sessionHeaders returns the session id and the protocol version to send.
func (p *proxy) sessionHeaders() (session, version string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.session, p.version
}

func (p *proxy) hasSession() bool {
	s, _ := p.sessionHeaders()
	return s != ""
}

// run relays until stdin ends, ctx is done, stdout cannot be written, or the
// hub is lost. It returns nil, or the *Error of connect, or an *Error
// (KindLost) when the session was lost (§6.4).
func (p *proxy) run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	l := &loop{p: p, ctx: ctx, runCtx: runCtx, cancel: cancel, lines: make(chan stdinItem)}
	go p.readStdin(l.lines)
	l.startConnect(false)
	return l.run()
}

// loop is the state of the main loop. Only the main loop touches it.
type loop struct {
	p      *proxy
	ctx    context.Context
	runCtx context.Context
	cancel context.CancelFunc
	lines  chan stdinItem

	queue       []*queued
	queuedBytes int

	connected bool
	gen       int
	transport *http.Transport

	// connCh delivers the result of the running connect; nil when none
	// runs.
	connCh     chan connectResult
	connCancel context.CancelFunc
}

type connectResult struct {
	socket string
	err    error
}

func (l *loop) startConnect(respawn bool) {
	ctx, cancel := context.WithCancel(l.runCtx)
	ch := make(chan connectResult, 1)
	l.connCh, l.connCancel = ch, cancel
	session := l.p.hasSession()
	go func() {
		socket, err := l.p.connect(ctx, respawn, session)
		ch <- connectResult{socket: socket, err: err}
	}()
}

// stopConnect cancels a running connect and waits until it has returned.
func (l *loop) stopConnect() {
	if l.connCh == nil {
		return
	}
	l.connCancel()
	<-l.connCh
	l.connCh = nil
}

func (l *loop) run() error {
	p := l.p
	for {
		if l.connected && len(l.queue) > 0 {
			item := l.queue[0]
			l.queue = l.queue[1:]
			l.queuedBytes -= item.msg.size()
			if end, err := l.send(item); end {
				return err
			}
			continue
		}
		in := l.lines
		if len(l.queue) >= maxQueuedLines || l.queuedBytes >= maxQueuedBytes {
			in = nil
		}
		select {
		case <-l.ctx.Done():
			return l.stop(false)
		case <-p.out.broken:
			return l.stop(false)
		case r := <-l.connCh:
			l.connCh = nil
			l.connCancel()
			if r.err != nil {
				return l.connectFailed(r.err)
			}
			l.use(r.socket)
		case it := <-in:
			if it.end {
				return l.stop(true)
			}
			l.intake(it)
		case ev := <-p.events:
			if end, err := l.onEvent(ev); end {
				return err
			}
		}
	}
}

// use makes socket the hub that the messages go to.
func (l *loop) use(socket string) {
	if l.transport != nil {
		l.transport.CloseIdleConnections()
	}
	l.transport = newHubTransport(socket)
	l.connected = true
	l.gen++
}

// newHubTransport returns the transport to the hub at socket (§6.3):
// keep-alive, no proxy, no compression, no response header timeout.
func newHubTransport(socket string) *http.Transport {
	dialer := &net.Dialer{Timeout: hubDialTimeout}
	return &http.Transport{
		Proxy:              nil,
		DisableCompression: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:        hubIdleConns,
		MaxIdleConnsPerHost: hubIdleConns,
		IdleConnTimeout:     hubIdleTimeout,
	}
}

// intake handles a line of stdin: it answers it at once, or queues it for
// the hub (§6.2, §10.2).
func (l *loop) intake(it stdinItem) {
	if it.tooLong {
		l.p.out.write(errorMessage(nil, failure{reason: reasonMessageTooLarge}))
		return
	}
	kind, answers, msg := classify(it.line)
	switch kind {
	case lineAnswer:
		for _, a := range answers {
			if !l.p.out.write(a) {
				return
			}
		}
	case lineSend:
		l.queue = append(l.queue, &queued{msg: msg})
		l.queuedBytes += msg.size()
	}
}

// send sends item to the hub, and returns when the main loop may go on
// (§6.6): for a request, once its body was written to the end or it could
// not be sent; for anything else, once the status came, or it could not be
// sent, or the time for the status ran out. end is true when the relay ends
// (with err).
func (l *loop) send(item *queued) (end bool, err error) {
	p := l.p
	x := p.newExchange(l.runCtx, item, l.gen)
	p.wg.Add(1)
	go p.runExchange(x, l.transport)
	select {
	case note := <-x.progress:
		if note != nil {
			return l.onEvent(*note)
		}
		return false, nil
	case <-l.ctx.Done():
		return true, l.stop(false)
	case <-p.out.broken:
		return true, l.stop(false)
	}
}

// onEvent handles what an exchange handed over.
func (l *loop) onEvent(ev event) (end bool, err error) {
	p := l.p
	if ev.fatal != nil {
		return true, l.fail(ev.fatal, ev.fatalCause)
	}
	item := ev.retry
	if item.retried {
		// Sent once more already (§7.5): this time it fails.
		p.answerQueued(item, ev.cause, true)
		return false, nil
	}
	item.retried = true
	l.queue = append([]*queued{item}, l.queue...)
	l.queuedBytes += item.msg.size()
	if l.connected && ev.gen == l.gen {
		// Look at the hub again before the message goes again (§7.5, §8).
		l.connected = false
		l.startConnect(true)
	}
	return false, nil
}

// connectFailed ends the relay after connect failed: every request that
// waits gets an error first (§5.7, §8).
func (l *loop) connectFailed(err error) error {
	if l.ctx.Err() != nil {
		return l.stop(false)
	}
	var re *Error
	if !errors.As(err, &re) {
		err = &Error{Kind: KindStart, Err: errors.New("the hub could not be reached")}
	}
	reason := reasonHubUnavailable
	if l.p.hasSession() {
		reason = reasonSessionLost
	}
	return l.fail(err, failure{reason: reason})
}

// fail ends the relay with err; every request that has no answer yet gets
// the error of f.
func (l *loop) fail(err error, f failure) error {
	p := l.p
	p.mu.Lock()
	p.endFailure = &f
	p.mu.Unlock()
	close(p.stopping)
	for _, item := range l.queue {
		p.answerQueued(item, f, false)
	}
	l.queue = nil
	for _, x := range p.liveExchanges() {
		x.close(&f)
	}
	l.finish()
	return err
}

// stop ends the relay without an error: stdin ended (graceful), or a signal
// came, or stdout broke.
func (l *loop) stop(graceful bool) error {
	p := l.p
	close(p.stopping)
	// A hub that is still being started goes on starting (§5.5).
	l.stopConnect()
	if graceful {
		done := make(chan struct{})
		go func() {
			p.wg.Wait()
			close(done)
		}()
		timer := time.NewTimer(p.stdinGrace())
		select {
		case <-done:
		case <-timer.C:
		case <-l.ctx.Done():
		case <-p.out.broken:
		}
		timer.Stop()
	}
	for _, x := range p.liveExchanges() {
		x.close(nil)
	}
	l.cancelExchanges()
	select {
	case <-p.out.broken:
	default:
		l.deleteSession()
	}
	l.finish()
	return nil
}

// cancelExchanges cancels every exchange and waits until they have ended.
func (l *loop) cancelExchanges() {
	for _, x := range l.p.liveExchanges() {
		x.cancel(errStopped)
	}
	l.p.wg.Wait()
}

// finish cancels what is left and waits for it.
func (l *loop) finish() {
	l.stopConnect()
	l.cancel()
	l.p.wg.Wait()
	if l.transport != nil {
		l.transport.CloseIdleConnections()
	}
}

// deleteSession ends the MCP session with DELETE (§6.7, §9.1), when there is
// one and the hub is connected. Its result is not looked at.
func (l *loop) deleteSession() {
	session, version := l.p.sessionHeaders()
	if session == "" || !l.connected {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), deleteTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, hubURL, http.NoBody)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", l.p.userAgent)
	req.Header.Set("Mcp-Session-Id", session)
	if version != "" {
		req.Header.Set("MCP-Protocol-Version", version)
	}
	resp, err := l.transport.RoundTrip(req)
	if err != nil {
		return
	}
	drain(resp.Body)
	_ = resp.Body.Close()
}

// answerQueued answers the requests of item, which is not in flight, with
// the error of f. A message without requests gets a line on stderr when
// report is true (it could not be sent, and the relay goes on).
func (p *proxy) answerQueued(item *queued, f failure, report bool) {
	if !item.msg.isRequest() {
		if report {
			fmt.Fprintf(p.stderr, "%s%s could not be sent to the hub\n", prefix, describe(item.msg))
		}
		return
	}
	for _, id := range item.msg.ids {
		if !p.out.write(errorMessage(id, f)) {
			return
		}
	}
}

// post hands ev to the main loop. After the main loop began to end, it is
// dropped; a message to send again then gets the error of the end, if the
// relay ends with one.
func (p *proxy) post(ev event) {
	select {
	case p.events <- ev:
	case <-p.stopping:
		p.mu.Lock()
		f := p.endFailure
		p.mu.Unlock()
		if f != nil && ev.retry != nil {
			p.answerQueued(ev.retry, *f, false)
		}
	}
}

func (p *proxy) liveExchanges() []*exchange {
	p.mu.Lock()
	defer p.mu.Unlock()
	xs := make([]*exchange, 0, len(p.exchanges))
	for x := range p.exchanges {
		xs = append(xs, x)
	}
	return xs
}

// describe names a message of the host for a line on stderr: only its
// method, never its content (§3.2).
func describe(m *hostMessage) string {
	switch {
	case m.batch:
		return "a batch"
	case m.isRequest():
		return fmt.Sprintf("the request %q", m.method)
	case m.method == "":
		return "a response of the host"
	}
	return fmt.Sprintf("the notification %q", m.method)
}

// The reading of stdin (§6.2).

// readStdin reads the lines of stdin and hands them to out, until the end of
// stdin or until the relay ends. A read error ends stdin as well (§6.7).
func (p *proxy) readStdin(out chan<- stdinItem) {
	r := bufio.NewReaderSize(p.o.Stdin, 64<<10)
	for {
		line, tooLong, err := readHostLine(r, p.lineLimit())
		if err == nil {
			select {
			case out <- stdinItem{line: line, tooLong: tooLong}:
				continue
			case <-p.stopping:
				return
			}
		}
		select {
		case <-p.stopping:
			return
		default:
		}
		if len(line) > 0 || tooLong {
			fmt.Fprintf(p.stderr, "%sthe last line of stdin had no line break; it was not sent\n", prefix)
		}
		if !errors.Is(err, io.EOF) {
			fmt.Fprintf(p.stderr, "%sreading stdin failed (%s)\n", prefix, errorClass(err))
		}
		select {
		case out <- stdinItem{end: true}:
		case <-p.stopping:
		}
		return
	}
}

// readHostLine reads one line, without its line break. A line longer than
// limit is read to its end and not kept: tooLong is true then. At the end of
// the input it returns what came after the last line break, and the error.
func readHostLine(r *bufio.Reader, limit int) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			n := len(chunk)
			if err == nil {
				n-- // the line break
			}
			if len(line)+n > limit {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk[:n]...)
			}
		}
		switch {
		case err == nil:
			if line == nil && !tooLong {
				line = []byte{}
			}
			return line, tooLong, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return line, tooLong, err
		}
	}
}

// One message to the hub and its response.

var (
	// errStopped cancels the exchanges when the relay ends.
	errStopped = errors.New("the relay is stopping")
	// errNotifyTimeout cancels a POST without a request whose status did
	// not come in time (§6.3).
	errNotifyTimeout = errors.New("no status in time")
)

// exchange is one POST of a message of the host.
type exchange struct {
	p      *proxy
	item   *queued
	gen    int
	ctx    context.Context
	cancel context.CancelCauseFunc

	// progress gets one value, when the main loop may go on: nil, or what
	// to do first.
	progress chan *event
	once     sync.Once

	mu sync.Mutex
	// waiting are the requests without an answer, by idKey, in order.
	waiting []json.RawMessage
	closed  bool
}

func (p *proxy) newExchange(ctx context.Context, item *queued, gen int) *exchange {
	ctx, cancel := context.WithCancelCause(ctx)
	x := &exchange{
		p:        p,
		item:     item,
		gen:      gen,
		ctx:      ctx,
		cancel:   cancel,
		progress: make(chan *event, 1),
		waiting:  append([]json.RawMessage(nil), item.msg.ids...),
	}
	p.mu.Lock()
	p.exchanges[x] = struct{}{}
	p.mu.Unlock()
	return x
}

// signal lets the main loop go on, with ev to handle first. It reports
// whether this was the first signal.
func (x *exchange) signal(ev *event) bool {
	first := false
	x.once.Do(func() {
		x.progress <- ev
		first = true
	})
	return first
}

func (p *proxy) runExchange(x *exchange, transport *http.Transport) {
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		delete(p.exchanges, x)
		p.mu.Unlock()
		x.cancel(nil)
	}()
	ev := x.do(transport)
	if !x.signal(ev) && ev != nil {
		p.post(*ev)
	}
}

// do sends the message and handles the response. It returns what the main
// loop has to do, or nil.
func (x *exchange) do(transport *http.Transport) *event {
	p := x.p
	msg := x.item.msg
	req, err := http.NewRequestWithContext(x.ctx, http.MethodPost, hubURL, bytes.NewReader(msg.line))
	if err != nil {
		x.fail(failure{reason: reasonHubUnavailable})
		return nil
	}
	// The GetBody that NewRequestWithContext sets for a *bytes.Reader stays:
	// the transport may send the request again on a new connection when it
	// could not write a byte of it on a reused one (§6.3).
	session, version := p.sessionHeaders()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", p.userAgent)
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	if version != "" && !msg.initialize {
		req.Header.Set("MCP-Protocol-Version", version)
	}

	// Written to the end: a WroteRequest without an error, in any attempt
	// of the transport (§7.5).
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				wrote.Store(true)
				if msg.isRequest() {
					x.signal(nil)
				}
			}
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(x.ctx, trace))
	var timer *time.Timer
	if !msg.isRequest() {
		timer = time.AfterFunc(p.notifyLimit(), func() { x.cancel(errNotifyTimeout) })
	}
	resp, err := transport.RoundTrip(req)
	if timer != nil {
		timer.Stop()
	}
	if err != nil {
		cause := context.Cause(x.ctx)
		switch {
		case errors.Is(cause, errNotifyTimeout):
			fmt.Fprintf(p.stderr, "%sthe hub did not answer %s in time; going on\n", prefix, describe(msg))
			return nil
		case x.ctx.Err() != nil:
			// The relay is ending.
			return nil
		case !wrote.Load():
			// Nothing reached the hub, so nothing reached the upstream:
			// send it again, after a look at the hub (§7.5 (1)).
			return &event{retry: x.item, gen: x.gen, cause: failure{reason: reasonHubUnavailable}}
		}
		// Written, and no response: it may have reached the upstream.
		x.fail(failure{reason: reasonResponseIncomplete})
		return nil
	}
	defer func() { _ = resp.Body.Close() }()

	mark := resp.Header.Get(hub.RelayErrorHeader)
	if mark == hub.CodeUpstreamExited {
		// Nothing reached the upstream (§7.1, §7.5 (2)).
		drain(resp.Body)
		return &event{retry: x.item, gen: x.gen, cause: failure{reason: reasonHubError, status: resp.StatusCode, relayError: mark}}
	}
	if mark == "" && resp.StatusCode == http.StatusNotFound && session != "" {
		// The upstream ended the session (§6.4).
		drain(resp.Body)
		lost := failure{reason: reasonSessionLost, status: resp.StatusCode}
		x.fail(lost)
		if !msg.isRequest() {
			fmt.Fprintf(p.stderr, "%sthe MCP session was lost (HTTP status 404 for %s)\n", prefix, describe(msg))
		}
		return &event{fatal: &Error{Kind: KindLost, Err: errors.New("the MCP session with the upstream was lost; restart the server in the host")}, fatalCause: failure{reason: reasonSessionLost}}
	}
	if msg.initialize && mark == "" && resp.StatusCode/100 == 2 {
		// Kept before the answer goes to stdout, so that the next message
		// of the host carries it (§6.4).
		if id := resp.Header.Get("Mcp-Session-Id"); id != "" && headerSafe(id) {
			p.mu.Lock()
			p.session = id
			p.mu.Unlock()
		}
	}
	// The main loop goes on while the body is read (§6.6).
	x.signal(nil)
	x.handle(resp, mark)
	return nil
}

// handle reads the response and writes the messages of the hub to stdout,
// or the errors of the relay (§6.5, §7).
func (x *exchange) handle(resp *http.Response, mark string) {
	p := x.p
	msg := x.item.msg
	status := resp.StatusCode
	switch {
	case mark != "":
		drain(resp.Body)
		x.refused(mark, status)
	case status/100 == 2:
		x.success(resp)
	default:
		// No mark: net/http's own answer, or the upstream's (§7.2).
		if body, ok := readErrorBody(resp); ok && x.deliverError(body) {
			return
		}
		drain(resp.Body)
		x.fail(failure{reason: reasonHTTPError, status: status})
		if !msg.isRequest() {
			fmt.Fprintf(p.stderr, "%sthe hub answered %s with HTTP status %d\n", prefix, describe(msg), status)
		}
	}
}

// refused handles a response with X-Relay-Error (§7.1). upstream_exited is
// handled before.
func (x *exchange) refused(mark string, status int) {
	p := x.p
	msg := x.item.msg
	switch mark {
	case hub.CodeRequestTooLarge, hub.CodeUnsupportedEncoding, hub.CodeNotFound, hub.CodeMethodNotAllowed:
		// The relay never sends such a request: a bug.
		fmt.Fprintf(p.stderr, "%sthe hub refused %s (%s); this is a bug of mcp-repo-relay\n", prefix, describe(msg), mark)
	default:
		if !msg.isRequest() {
			code := mark
			if !knownRelayErrors[code] {
				code = "an unknown code"
			}
			fmt.Fprintf(p.stderr, "%sthe hub could not pass on %s (%s)\n", prefix, describe(msg), code)
		}
	}
	x.fail(failure{reason: reasonHubError, status: status, relayError: mark})
}

// success reads a 2xx response (§6.5, §7.3).
func (x *exchange) success(resp *http.Response) {
	p := x.p
	msg := x.item.msg
	incomplete := failure{reason: reasonResponseIncomplete, status: resp.StatusCode}
	if resp.StatusCode == http.StatusAccepted || resp.ContentLength == 0 {
		// No messages (a notification, a response of the host).
		drain(resp.Body)
		x.fail(incomplete)
		return
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch mediaType {
	case "application/json":
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(p.lineLimit())+1))
		if err == nil && len(body) <= p.lineLimit() {
			if compact, ok := compactJSON(body); ok {
				x.deliver(compact)
			}
		}
	case "text/event-stream":
		events := newSSEReader(resp.Body, p.lineLimit())
		for {
			data, err := events.next()
			if err != nil {
				break
			}
			compact, ok := compactJSON(data)
			if !ok {
				break
			}
			if !x.deliver(compact) {
				return
			}
		}
		if events.lastID != "" && x.unanswered() {
			fmt.Fprintf(p.stderr, "%sthe hub ended the stream of %s after an event id; resuming a stream is not supported\n", prefix, describe(msg))
		}
	default:
		drain(resp.Body)
		x.fail(failure{reason: reasonHTTPError, status: resp.StatusCode})
		if !msg.isRequest() {
			fmt.Fprintf(p.stderr, "%sthe hub answered %s with an unexpected content type\n", prefix, describe(msg))
		}
		return
	}
	x.fail(incomplete)
}

// deliver writes a message of the hub to stdout, and takes the requests it
// answers off the waiting list. The version of the answer to initialize is
// kept first (§6.4). It reports whether the relay goes on writing.
func (x *exchange) deliver(msg []byte) bool {
	p := x.p
	hm := readHubMessage(msg)
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return false
	}
	if x.item.msg.initialize && len(x.item.msg.ids) == 1 {
		key := idKey(x.item.msg.ids[0])
		for _, id := range hm.answered {
			if idKey(id) != key {
				continue
			}
			if v, ok := protocolVersion(msg); ok {
				p.mu.Lock()
				p.version = v
				p.mu.Unlock()
			}
		}
	}
	if !p.out.write(msg) {
		return false
	}
	for _, id := range hm.answered {
		x.answered(idKey(id))
	}
	return true
}

// answered takes the request with key off the waiting list. x.mu is held.
func (x *exchange) answered(key string) {
	for i, id := range x.waiting {
		if idKey(id) == key {
			x.waiting = slices.Delete(x.waiting, i, i+1)
			return
		}
	}
}

// deliverError passes on the JSON-RPC error in the body of a response that
// is not 2xx, when it answers the request (§7.2). It reports whether it did.
func (x *exchange) deliverError(body []byte) bool {
	msg := x.item.msg
	if msg.batch || !msg.isRequest() || !isObject(body) {
		return false
	}
	var f fields
	if json.Unmarshal(body, &f) != nil || f.ID == nil || f.Method != nil || !bool(f.Error) {
		return false
	}
	if idKey(f.ID) != idKey(msg.ids[0]) {
		return false
	}
	compact, ok := compactJSON(body)
	if !ok {
		return false
	}
	x.deliver(compact)
	return true
}

// unanswered reports whether a request still waits for its answer.
func (x *exchange) unanswered() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return !x.closed && len(x.waiting) > 0
}

// fail answers every request that still waits with the error of f (§7.4:
// one answer per id).
func (x *exchange) fail(f failure) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return
	}
	for _, id := range x.waiting {
		if !x.p.out.write(errorMessage(id, f)) {
			break
		}
	}
	x.waiting = nil
}

// close ends the exchange: the requests that still wait get the error of
// f, or nothing when f is nil, and nothing more is written for it.
func (x *exchange) close(f *failure) {
	if f != nil {
		x.fail(*f)
	}
	x.mu.Lock()
	x.closed = true
	x.mu.Unlock()
	x.cancel(errStopped)
}

// readErrorBody reads the body of a response that is not 2xx when it may be
// a JSON-RPC error: application/json, at most maxErrorBody.
func readErrorBody(resp *http.Response) ([]byte, bool) {
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody+1))
	if err != nil || len(body) > maxErrorBody {
		return nil, false
	}
	return body, true
}

// compactJSON returns v without white space outside its strings, and false
// when v is not valid JSON (§6.5).
func compactJSON(v []byte) ([]byte, bool) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// drain reads what is left of a body, up to a bound, so that the connection
// can be used again.
func drain(body io.Reader) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxErrorBody))
}
