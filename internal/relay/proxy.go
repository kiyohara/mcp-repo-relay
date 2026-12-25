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
// (docs/dev/design/m2-relay/ §6, §7).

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

// connectFunc returns the socket of a usable hub (docs/dev/design/m2-relay/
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
	maxQueued     int           // the bytes of the lines that wait (maxQueuedBytes)
	notifyTimeout time.Duration // notifyTimeout
	endGrace      time.Duration // stdinEndGrace

	// Test seams; nil means the default. afterFunc starts the deadline of a
	// notification (time.AfterFunc); gotLine is called when the main loop
	// receives an item of the stdin reader, with whether it then waits for
	// the "go on" of a message it sent (§6.6); onQueue sees the queue after a
	// line joined it; graceStarted is called when the wait after the end of
	// stdin begins; retried sees why a message is sent again.
	afterFunc    func(d time.Duration, f func()) (stop func() bool)
	gotLine      func(gated bool)
	onQueue      func(lines, bytes int)
	graceStarted func()
	retried      func(cause failure)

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

	mu      sync.Mutex
	session string // Mcp-Session-Id, once initialize answered with it
	version string // result.protocolVersion of the answer to initialize
	// issued is the last Mcp-Session-Id that the hub gave in a 2xx answer to
	// initialize and that can be sent in a header, and issuedOn the
	// transport that it came on: kept as soon as the status came, so that
	// the end of the relay can end the session before its answer was read
	// (§6.7). session is set only when the answer goes out.
	issued    string
	issuedOn  *http.Transport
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
		stderr:    &lockedWriter{w: stderr},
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

func (p *proxy) queueBudget() int {
	if p.maxQueued > 0 {
		return p.maxQueued
	}
	return maxQueuedBytes
}

// startDeadline calls f after d, unless the returned stop is called first.
func (p *proxy) startDeadline(d time.Duration, f func()) (stop func() bool) {
	if p.afterFunc != nil {
		return p.afterFunc(d, f)
	}
	return time.AfterFunc(d, f).Stop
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

// lockedWriter lets one goroutine at a time write to stderr: the stdin
// reader and the exchanges write lines there, and fmt.Fprintf writes a line
// with one Write.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write implements io.Writer.
func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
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

// stdinItem is a line of stdin (tooLong: over the limit, not kept).
type stdinItem struct {
	line    []byte
	tooLong bool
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
	// The exchanges and connect end only when the main loop cancels them,
	// after it marked the exchanges closed: a signal (ctx) must not end a
	// response first, which would look like a response that ended early
	// (§6.7, §9.1).
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	l := &loop{p: p, ctx: ctx, runCtx: runCtx, cancel: cancel, lines: make(chan stdinItem), ended: make(chan struct{})}
	go p.readStdin(l.lines, l.ended)
	l.startConnect(false)
	return l.run()
}

// loop is the state of the main loop. Only the main loop touches it.
type loop struct {
	p      *proxy
	ctx    context.Context
	runCtx context.Context
	cancel context.CancelFunc
	// lines are the lines of the stdin reader. The reader reads the next
	// line once the main loop received one, and then waits until it can
	// hand that one over: besides the queue, at most two lines wait (held,
	// and the one in the reader; §6.2).
	lines chan stdinItem
	// ended is closed by the stdin reader at the end of stdin, after the
	// last line it handed over. The main loop sees it also while it holds a
	// line, or waits for the "go on" of a message (§6.6, §6.7).
	ended chan struct{}
	// held is the line of the reader that the main loop received and has
	// not taken yet: the line after a message that may not go on yet
	// (§6.6), or a line that does not fit in the queue (§6.2).
	held *stdinItem

	// stdinEnded is true once the main loop saw the end of stdin. grace
	// then delivers the end of the wait after it (§6.7, 1 s), and graceOver
	// is true once it did.
	stdinEnded bool
	graceTimer *time.Timer
	grace      <-chan time.Time
	graceOver  bool

	queue       []*queued
	queuedBytes int

	connected bool
	gen       int
	transport *http.Transport

	// connCh delivers the result of the running connect; nil when none
	// runs.
	connCh     chan connectResult
	connCancel context.CancelFunc
	// lookRespawn and lookSession are what the last connect was asked
	// with. A message sent again shares a look at the hub only when the
	// session state is still the one that look was asked with (the
	// orchestrator's decision on D8, 2026-12-07).
	lookRespawn bool
	lookSession bool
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
	l.lookRespawn, l.lookSession = respawn, session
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
		if l.held != nil && l.fits(*l.held) {
			l.intake(l.take())
			continue
		}
		if l.stdinEnded && (!l.connected || (l.held == nil && len(l.queue) == 0)) {
			// Everything read went to the hub, or there is no hub to send
			// it to (§5.5): wait for the answers, within the grace (§6.7).
			return l.stop(true)
		}
		if l.connected && len(l.queue) > 0 {
			item := l.queue[0]
			if item.retried && l.lookRespawn && l.p.hasSession() != l.lookSession {
				// The session came (or went) since the look this message
				// shares was asked for: look again with the state now,
				// before it goes (the orchestrator's decision on D8).
				l.connected = false
				l.startConnect(true)
				continue
			}
			l.queue = l.queue[1:]
			l.queuedBytes -= item.msg.size()
			if end, err := l.send(item); end {
				return err
			}
			continue
		}
		select {
		case <-l.ctx.Done():
			return l.stop(false)
		case <-p.out.broken:
			return l.stop(false)
		case <-l.endWatch():
			l.endStdin()
		case <-l.grace:
			l.graceOver = true
			return l.stop(true)
		case r := <-l.connCh:
			if end, err := l.onConnect(r); end {
				return err
			}
		case it := <-l.reading():
			l.hold(it, false)
		case ev := <-p.events:
			if end, err := l.onEvent(ev); end {
				return err
			}
		}
	}
}

// onConnect handles the result of connect, in the main loop or while it waits
// for the "go on" of a message (N1 of the second review).
func (l *loop) onConnect(r connectResult) (end bool, err error) {
	l.connCh = nil
	l.connCancel()
	if r.err != nil {
		return true, l.connectFailed(r.err)
	}
	if l.lookRespawn && l.p.hasSession() != l.lookSession {
		// The session came (or went) during the look: look again with the
		// state now, before anything is sent again.
		l.startConnect(true)
		return false, nil
	}
	l.use(r.socket)
	return false, nil
}

// endWatch returns the channel that tells the end of stdin, or nil once the
// main loop saw it.
func (l *loop) endWatch() chan struct{} {
	if l.stdinEnded {
		return nil
	}
	return l.ended
}

// endStdin starts the wait after the end of stdin (§6.7). The lines read
// before it still go to the hub within that wait.
func (l *loop) endStdin() {
	l.stdinEnded = true
	l.graceTimer = time.NewTimer(l.p.stdinGrace())
	l.grace = l.graceTimer.C
	if l.p.graceStarted != nil {
		l.p.graceStarted()
	}
}

// reading returns the channel of the stdin reader, or nil while the main
// loop holds a line of it.
func (l *loop) reading() chan stdinItem {
	if l.held != nil {
		return nil
	}
	return l.lines
}

// hold keeps an item of the reader until the main loop takes it. gated is
// true when the main loop waits for the "go on" of a message (§6.6).
func (l *loop) hold(it stdinItem, gated bool) {
	if l.p.gotLine != nil {
		l.p.gotLine(gated)
	}
	l.held = &it
}

// fits reports whether the main loop may take it now. A line is taken while
// the lines that wait stay within 1024 lines and the budget of bytes (§6.2);
// a line always fits an empty queue. A line that does not fit stays held
// until the queue goes to the hub; the reader then holds at most one more.
func (l *loop) fits(it stdinItem) bool {
	if len(l.queue) == 0 {
		return true
	}
	return len(l.queue) < maxQueuedLines && l.queuedBytes+len(it.line) <= l.p.queueBudget()
}

// take takes the held line.
func (l *loop) take() stdinItem {
	it := *l.held
	l.held = nil
	return it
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
		if l.p.onQueue != nil {
			l.p.onQueue(len(l.queue), l.queuedBytes)
		}
	}
}

// send sends item to the hub, and returns when the main loop may go on
// (§6.6): for a request, once its body was written to the end or it could
// not be sent; for anything else, once the status came, or it could not be
// sent, or the time for the status ran out. end is true when the relay ends
// (with err). While it waits, the next line is received but not taken
// (§6.6); the end of stdin (its wait starts), a signal, the result of
// connect, and what other exchanges hand over are handled at once, also when
// the write of the message does not end (D2, N1 of the second review).
func (l *loop) send(item *queued) (end bool, err error) {
	p := l.p
	x := p.newExchange(l.runCtx, item, l.gen)
	p.wg.Add(1)
	go p.runExchange(x, l.transport)
	for {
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
		case <-l.endWatch():
			l.endStdin()
			if !l.connected {
				return true, l.stop(true)
			}
		case <-l.grace:
			l.graceOver = true
			return true, l.stop(true)
		case r := <-l.connCh:
			if end, err := l.onConnect(r); end {
				return true, err
			}
		case it := <-l.reading():
			l.hold(it, true)
		case ev := <-p.events:
			if end, err := l.onEvent(ev); end {
				return true, err
			}
		}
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
	if p.retried != nil {
		p.retried(ev.cause)
	}
	l.queue = append([]*queued{item}, l.queue...)
	l.queuedBytes += item.msg.size()
	switch {
	case l.connected && ev.gen == l.gen:
		// Look at the hub again before the message goes again (§7.5, §8).
		l.connected = false
		l.startConnect(true)
	case l.connected && ev.gen < l.gen && l.p.hasSession() != l.lookSession:
		// The hub it failed on was looked at again already, but with
		// another session state: look again with the state now.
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
	if l.held != nil {
		// A line that was read and not taken yet waits as well.
		l.intake(l.take())
	}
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

// stop ends the relay without an error: stdin ended (graceful: what is in
// flight gets the rest of the wait that began at the end of stdin), or a
// signal came, or stdout broke.
func (l *loop) stop(graceful bool) error {
	p := l.p
	close(p.stopping)
	// A hub that is still being started goes on starting (§5.5).
	l.stopConnect()
	if graceful {
		if !l.stdinEnded {
			l.endStdin()
		}
		if !l.graceOver {
			done := make(chan struct{})
			go func() {
				p.wg.Wait()
				close(done)
			}()
			select {
			case <-done:
			case <-l.grace:
			case <-l.ctx.Done():
			case <-p.out.broken:
			}
		}
	}
	if l.graceTimer != nil {
		l.graceTimer.Stop()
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
// one, on the last hub the relay used: also while it looks at the hub again
// (§7.5), when that hub may still be there. A session that the hub gave in
// answer to initialize before the answer went out is ended on the hub that
// gave it. Its result is not looked at.
func (l *loop) deleteSession() {
	session, version := l.p.sessionHeaders()
	transport := l.transport
	if session == "" {
		l.p.mu.Lock()
		session, transport = l.p.issued, l.p.issuedOn
		l.p.mu.Unlock()
	}
	if session == "" || transport == nil {
		return
	}
	if transport != l.transport {
		// finish closes only the connections of the last transport.
		defer transport.CloseIdleConnections()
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
	resp, err := transport.RoundTrip(req)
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

// answerAtEnd answers the requests of a message to send again that reached
// no main loop: with the error of the end, when the relay ends with one
// (§5.7), or not at all (§6.7, §9.1).
func (p *proxy) answerAtEnd(item *queued) {
	p.mu.Lock()
	f := p.endFailure
	p.mu.Unlock()
	if f != nil {
		p.answerQueued(item, *f, false)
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
// stdin, which it tells by closing ended, or until the relay ends. A read
// error ends stdin as well (§6.7). It reads a line, then waits until the main
// loop receives it: one line at most waits in the reader (§6.2), and the end
// of stdin after the lines it handed over is seen at once.
func (p *proxy) readStdin(out chan<- stdinItem, ended chan<- struct{}) {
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
		close(ended)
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

	// progress takes the one "go on" of the exchange (§6.6): nil, or what
	// the main loop has to do first. It is unbuffered: a value sent is a
	// value the main loop has, or the sender sees the end (stopping).
	progress chan *event
	once     sync.Once

	// wrote is true once a WroteRequest without an error came (§7.5).
	wrote atomic.Bool
	// sessionID is the Mcp-Session-Id of a 2xx answer to initialize, as it
	// came (§6.4), and hasSession whether the header was there (with an
	// empty value, too). Only the goroutine of the exchange touches them.
	sessionID  string
	hasSession bool
	// attempt is closed when the attempt of the transport that writes the
	// request ends; nil while none runs.
	wmu     sync.Mutex
	attempt chan struct{}

	mu sync.Mutex
	// waiting are the requests without an answer, in order.
	waiting []json.RawMessage
	// closed is true once the exchange answers nothing more: the relay is
	// ending, or the requests were handed over to be sent again.
	closed bool
}

func (p *proxy) newExchange(ctx context.Context, item *queued, gen int) *exchange {
	ctx, cancel := context.WithCancelCause(ctx)
	x := &exchange{
		p:        p,
		item:     item,
		gen:      gen,
		ctx:      ctx,
		cancel:   cancel,
		progress: make(chan *event),
		waiting:  append([]json.RawMessage(nil), item.msg.ids...),
	}
	p.mu.Lock()
	p.exchanges[x] = struct{}{}
	p.mu.Unlock()
	return x
}

// hand gives ev to the main loop: as the one "go on" of the exchange when
// that was not given yet, or else as an event (a nil ev then is dropped).
// After the main loop began to end, ev does not reach it: a message to send
// again then gets the error of the end, if there is one. Every message to
// send again goes this way, so it is either in the main loop or answered.
func (x *exchange) hand(ev *event) {
	p := x.p
	first := false
	x.once.Do(func() { first = true })
	switch {
	case first:
		select {
		case x.progress <- ev:
			return
		case <-p.stopping:
		}
	case ev != nil:
		select {
		case p.events <- *ev:
			return
		case <-p.stopping:
		}
	default:
		return
	}
	if ev != nil && ev.retry != nil {
		p.answerAtEnd(ev.retry)
	}
}

func (p *proxy) runExchange(x *exchange, transport *http.Transport) {
	defer p.wg.Done()
	defer func() {
		p.mu.Lock()
		delete(p.exchanges, x)
		p.mu.Unlock()
		x.cancel(nil)
	}()
	ev, responded := x.do(transport)
	if responded && x.item.msg.isRequest() {
		// A request goes on when it was written to the end (§6.6), also
		// when the hub answered before that: wait for the end of the
		// attempt that writes it. Its response is closed by now, which
		// ends the attempt. After a failed RoundTrip there is no wait: the
		// transport may end the attempt without a WroteRequest.
		if wait := x.writeWait(); wait != nil {
			select {
			case <-wait:
			case <-x.ctx.Done():
			}
		}
	}
	x.hand(ev)
}

// trace follows the attempts of the transport to write the request (§6.6,
// §7.5). A request goes on with a WroteRequest without an error; anything
// else goes on with its status (in do).
func (x *exchange) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) {
			x.wmu.Lock()
			x.attempt = make(chan struct{})
			x.wmu.Unlock()
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			x.wmu.Lock()
			if x.attempt != nil {
				close(x.attempt)
				x.attempt = nil
			}
			x.wmu.Unlock()
			if info.Err != nil {
				return
			}
			x.wrote.Store(true)
			if x.item.msg.isRequest() {
				x.hand(nil)
			}
		},
	}
}

// writeWait returns a channel that is closed when the attempt that writes
// the request ends, or nil when none runs.
func (x *exchange) writeWait() <-chan struct{} {
	x.wmu.Lock()
	defer x.wmu.Unlock()
	if x.attempt == nil {
		return nil
	}
	return x.attempt
}

// claimForRetry hands the requests of the exchange over to the message that
// is sent again (§7.5): the exchange answers none of them any more (§7.4).
// It reports false when the exchange was closed first: the end of the relay
// has dealt with them.
func (x *exchange) claimForRetry() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed {
		return false
	}
	x.closed = true
	x.waiting = nil
	return true
}

// do sends the message and handles the response. It returns what the main
// loop has to do, or nil, and whether a response came.
func (x *exchange) do(transport *http.Transport) (*event, bool) {
	p := x.p
	msg := x.item.msg
	req, err := http.NewRequestWithContext(x.ctx, http.MethodPost, hubURL, bytes.NewReader(msg.line))
	if err != nil {
		x.fail(failure{reason: reasonHubUnavailable})
		return nil, false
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

	req = req.WithContext(httptrace.WithClientTrace(x.ctx, x.trace()))
	var stopDeadline func() bool
	if !msg.isRequest() {
		stopDeadline = p.startDeadline(p.notifyLimit(), func() { x.cancel(errNotifyTimeout) })
	}
	resp, err := transport.RoundTrip(req)
	if stopDeadline != nil {
		stopDeadline()
	}
	if err != nil {
		cause := context.Cause(x.ctx)
		switch {
		case errors.Is(cause, errNotifyTimeout):
			fmt.Fprintf(p.stderr, "%sthe hub did not answer %s in time; going on\n", prefix, describe(msg))
			return nil, false
		case x.ctx.Err() != nil:
			// The relay is ending.
			return nil, false
		case !x.wrote.Load():
			// Nothing reached the hub, so nothing reached the upstream:
			// send it again, after a look at the hub (§7.5 (1)).
			return x.retry(failure{reason: reasonHubUnavailable}), false
		}
		// Written, and no response: it may have reached the upstream.
		x.fail(failure{reason: reasonResponseIncomplete})
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()

	mark := resp.Header.Get(hub.RelayErrorHeader)
	if mark == hub.CodeUpstreamExited {
		// Nothing reached the upstream (§7.1, §7.5 (2)). The mark is
		// enough: the body is not read (closing it unread drops the
		// connection, which a hub that is ending gives up anyway).
		return x.retry(failure{reason: reasonHubError, status: resp.StatusCode, relayError: mark}), true
	}
	if mark == "" && resp.StatusCode == http.StatusNotFound && session != "" {
		// The upstream ended the session (§6.4). The status is enough.
		x.fail(failure{reason: reasonSessionLost, status: resp.StatusCode})
		if !msg.isRequest() {
			fmt.Fprintf(p.stderr, "%sthe MCP session was lost (HTTP status 404 for %s)\n", prefix, describe(msg))
		}
		return &event{fatal: &Error{Kind: KindLost, Err: errors.New("the MCP session with the upstream was lost; restart the server in the host")}, fatalCause: failure{reason: reasonSessionLost}}, true
	}
	if msg.initialize && mark == "" && resp.StatusCode/100 == 2 {
		// Kept by deliver with the answer, before it goes to stdout (§6.4).
		// A header that is there with an empty value is a session id that
		// cannot be sent, not a missing one.
		if ids := resp.Header.Values("Mcp-Session-Id"); len(ids) > 0 {
			x.sessionID, x.hasSession = ids[0], true
			if headerSafe(ids[0]) {
				// The hub has the session from now on, whether or not the
				// answer reaches the host: the end of the relay ends it
				// (§6.7), also before the answer is read.
				p.mu.Lock()
				p.issued, p.issuedOn = ids[0], transport
				p.mu.Unlock()
			}
		}
	}
	if !msg.isRequest() {
		// The status came: the main loop goes on while the body is read
		// (§6.6). A request went on when it was written.
		x.hand(nil)
	}
	x.handle(resp, mark)
	return nil, true
}

// retry hands the message over to be sent again for cause, unless the
// exchange was closed first (§7.5).
func (x *exchange) retry(cause failure) *event {
	if !x.claimForRetry() {
		return nil
	}
	return &event{retry: x.item, gen: x.gen, cause: cause}
}

// handle reads the response and writes the messages of the hub to stdout,
// or the errors of the relay (§6.5, §7).
func (x *exchange) handle(resp *http.Response, mark string) {
	p := x.p
	msg := x.item.msg
	status := resp.StatusCode
	switch {
	case mark != "":
		// The mark is enough; its body is not read (§7.1).
		x.refused(mark, status)
	case status/100 == 2:
		x.success(resp)
	default:
		// No mark: net/http's own answer, or the upstream's (§7.2). The
		// JSON-RPC errors in it that answer requests that wait are passed
		// on; the other requests get http_error.
		if body, ok := readErrorBody(resp); ok {
			x.deliverError(body)
		}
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
	if resp.ContentLength == 0 {
		// No messages (a notification, a response of the host).
		x.fail(incomplete)
		return
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch mediaType {
	case "application/json":
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(p.lineLimit())+1))
		if err == nil && len(body) <= p.lineLimit() {
			if compact, ok := compactJSON(body); ok && x.deliver(compact) == stopped {
				return
			}
		}
	case "text/event-stream":
		events := newSSEReader(resp.Body, p.lineLimit())
		// refused is true when the relay stopped reading at a message it
		// does not pass on: the hub did not end the stream.
		refused := false
	read:
		for {
			data, err := events.next()
			if err != nil {
				break
			}
			compact, ok := compactJSON(data)
			if !ok {
				break
			}
			switch x.deliver(compact) {
			case notMessage:
				refused = true
				break read
			case stopped:
				return
			}
		}
		if !refused && events.lastID != "" && x.unanswered() {
			fmt.Fprintf(p.stderr, "%sthe hub ended the stream of %s after an event id; resuming a stream is not supported\n", prefix, describe(msg))
		}
	default:
		if resp.StatusCode == http.StatusAccepted && resp.ContentLength < 0 && emptyBody(resp.Body) {
			// A 202 without a body, of an unknown length: no messages
			// (§6.5). A known length over 0 is a body: not waited for.
			x.fail(incomplete)
			return
		}
		x.fail(failure{reason: reasonHTTPError, status: resp.StatusCode})
		if !msg.isRequest() {
			fmt.Fprintf(p.stderr, "%sthe hub answered %s with an unexpected content type\n", prefix, describe(msg))
		}
		return
	}
	x.fail(incomplete)
}

// emptyBody reports whether body ends before its first byte.
func emptyBody(body io.Reader) bool {
	var b [1]byte
	n, _ := io.ReadFull(body, b[:])
	return n == 0
}

// deliverResult is what became of a message of the hub.
type deliverResult int

const (
	// delivered: it was written to stdout.
	delivered deliverResult = iota
	// notMessage: it is not a JSON-RPC message, or an answer to initialize
	// that the relay cannot use, and was not written; the response is read
	// no further (§6.5, §7.3).
	notMessage
	// stopped: the exchange is closed, or stdout cannot be written.
	stopped
)

// deliver writes a message of the hub to stdout, and takes the requests it
// answers off the waiting list first, so that no error of the relay can
// follow it for the same request (§7.4). The version of the answer to
// initialize is kept before the answer goes out (§6.4). stdout is written
// without x.mu, so that a host that does not read cannot hold up the end of
// the exchange.
func (x *exchange) deliver(msg []byte) deliverResult {
	p := x.p
	hm, ok := readHubMessage(msg)
	if !ok {
		return notMessage
	}
	x.mu.Lock()
	if x.closed {
		x.mu.Unlock()
		return stopped
	}
	if x.item.msg.initialize && len(x.item.msg.ids) == 1 && slices.ContainsFunc(hm.answered, func(id json.RawMessage) bool {
		return idKey(id) == idKey(x.item.msg.ids[0])
	}) {
		// The answer to initialize: its session id and version are kept
		// before it goes to stdout, so that the next message of the host
		// carries them (§6.4). One that cannot be sent in a header makes the
		// answer unusable (§7.3; the orchestrator's decision on P7,
		// 2026-12-07): it is not passed on, and the request gets
		// response_incomplete from the caller.
		v, hasVersion := protocolVersion(msg, idKey(x.item.msg.ids[0]))
		if (x.hasSession && !headerSafe(x.sessionID)) || (hasVersion && !headerSafe(v)) {
			x.mu.Unlock()
			fmt.Fprintf(p.stderr, "%sthe answer to initialize has a session id or protocol version that cannot be sent in a header; it was not passed on\n", prefix)
			return notMessage
		}
		p.mu.Lock()
		if x.hasSession {
			p.session = x.sessionID
		}
		if hasVersion {
			p.version = v
		}
		p.mu.Unlock()
	}
	for _, id := range hm.answered {
		x.answered(idKey(id))
	}
	x.mu.Unlock()
	if !p.out.write(msg) {
		return stopped
	}
	return delivered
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

// deliverError passes on the body of a response that is not 2xx, when it is
// JSON-RPC errors and nothing else (one error, or a batch of errors), and
// answers at least one request that waits (§7.2). Each error uses up one
// waiting request: an error for a request of this message that no longer
// waits (a second error for the same id, or one already answered) would be
// a second answer to it, so the body is not passed on. An id that is not of
// this message is passed on, as in a 2xx answer: the relay does not rewrite
// a body (§6.1). The requests that the body does not answer get http_error
// from the caller.
func (x *exchange) deliverError(body []byte) {
	compact, ok := compactJSON(body)
	if !ok {
		return
	}
	hm, ok := readHubMessage(compact)
	if !ok || !hm.errorsOnly {
		return
	}
	x.mu.Lock()
	left := make([]string, 0, len(x.waiting))
	for _, w := range x.waiting {
		left = append(left, idKey(w))
	}
	own := make([]string, 0, len(x.item.msg.ids))
	for _, id := range x.item.msg.ids {
		own = append(own, idKey(id))
	}
	x.mu.Unlock()
	matched, pass := false, true
	for _, id := range hm.answered {
		key := idKey(id)
		if i := slices.Index(left, key); i >= 0 {
			left = slices.Delete(left, i, i+1)
			matched = true
			continue
		}
		if slices.Contains(own, key) {
			pass = false
		}
	}
	if matched && pass {
		x.deliver(compact)
	}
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
	x.answer(&f, false)
}

// close ends the exchange: the requests that still wait get the error of
// f, or nothing when f is nil, and nothing more is written for it.
func (x *exchange) close(f *failure) {
	x.answer(f, true)
	x.cancel(errStopped)
}

// answer takes the requests that still wait off the list, and closes the
// exchange in the same step when closing, so that neither an answer of the
// hub nor a second error can follow (§7.4). The errors (of f, if not nil)
// are written without x.mu, so that a host that does not read cannot hold
// up the end of the exchange.
func (x *exchange) answer(f *failure, closing bool) {
	x.mu.Lock()
	if x.closed {
		x.mu.Unlock()
		return
	}
	ids := x.waiting
	x.waiting = nil
	if closing {
		x.closed = true
	}
	x.mu.Unlock()
	if f == nil {
		return
	}
	for _, id := range ids {
		if !x.p.out.write(errorMessage(id, *f)) {
			return
		}
	}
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
