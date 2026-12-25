package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// The parts of the tests of stop (docs/dev/design/m3-lifecycle/ §7.3, §11.2,
// §11.3): a clock that moves only when stop pauses, a table of the pids that
// signal 0 would look at, and a hub of the test on the socket of a state
// directory. No test of stop runs a process or sends a signal; none decides
// by the time that passes.

// pauseLimit is the most pauses that a test lets stop make (1000 s of the
// clock of the test, longer than every deadline of stop): past it, the test
// fails and ends stop through its ctx, rather than wait for ever.
const pauseLimit = 5000

// stopClock is the clock of stop in a test: its time moves only when stop
// pauses, by the interval that stop asked for. onPause, when set, is called
// after each pause with the number of the pause (from 1), in the goroutine
// of the stop that paused.
type stopClock struct {
	t      *testing.T
	cancel context.CancelFunc

	mu      sync.Mutex
	now     time.Time
	pauses  int
	last    time.Duration // the length of the last pause
	onPause func(n int)
	over    bool
}

// lastPause returns the length of the last pause.
func (c *stopClock) lastPause() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// clockStart is the time of the clock of the tests when they begin.
var clockStart = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// setStopClock makes stop use a new stopClock until the test ends. cancel
// ends the ctx that the test gives stop.
func setStopClock(t *testing.T, cancel context.CancelFunc) *stopClock {
	t.Helper()
	c := &stopClock{t: t, cancel: cancel, now: clockStart}
	oldNow, oldPause := stopNow, stopPause
	stopNow, stopPause = c.Now, c.pause
	t.Cleanup(func() { stopNow, stopPause = oldNow, oldPause })
	return c
}

// Now returns the time of the clock.
func (c *stopClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// elapsed returns how far the clock has moved.
func (c *stopClock) elapsed() time.Duration { return c.Now().Sub(clockStart) }

// advance moves the clock by d without a pause (time that passes while stop
// waits for an answer).
func (c *stopClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// count returns the number of pauses so far.
func (c *stopClock) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pauses
}

// setOnPause sets the function that is called after each pause.
func (c *stopClock) setOnPause(f func(n int)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onPause = f
}

// pause is stopPause: the interval is 200ms (§7.3), written out here, or what
// is left of a deadline when that is shorter.
func (c *stopClock) pause(_ context.Context, d time.Duration) {
	if d <= 0 || d > 200*time.Millisecond {
		c.t.Errorf("stop paused for %s, want 200ms or less (and more than 0)", d)
	}
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.last = d
	c.pauses++
	n, f := c.pauses, c.onPause
	over := n > pauseLimit && !c.over
	if over {
		c.over = true
	}
	c.mu.Unlock()
	if over {
		c.t.Errorf("stop paused more than %d times: it does not come to its deadline", pauseLimit)
		c.cancel()
		return
	}
	if f != nil {
		f(n)
	}
}

// pidTable answers the looks of stop at a pid (signal 0) in a test: a pid
// that it does not have is gone. It notes which pids were looked at.
type pidTable struct {
	mu     sync.Mutex
	states map[int]pidState
	asked  map[int]int
}

// setPIDTable makes lookPIDFunc answer from a new pidTable until the test
// ends: no test looks at a real process.
func setPIDTable(t *testing.T) *pidTable {
	t.Helper()
	p := &pidTable{states: map[int]pidState{}, asked: map[int]int{}}
	old := lookPIDFunc
	lookPIDFunc = p.look
	t.Cleanup(func() { lookPIDFunc = old })
	return p
}

func (p *pidTable) look(pid int) pidState {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked[pid]++
	if s, ok := p.states[pid]; ok {
		return s
	}
	return pidGone
}

// set makes pid answer s.
func (p *pidTable) set(pid int, s pidState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.states[pid] = s
}

// wasAsked reports whether pid was looked at.
func (p *pidTable) wasAsked(pid int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[pid] > 0
}

// stopPost is one request that reached the stop path of a fakeStopHub.
type stopPost struct {
	method, contentType, body string
	at                        time.Time // the time of the clock of the test
}

// fakeStopHub is a hub of the test on the socket of a state directory
// (hub.sock). It answers GET /_relay/health as it is set (a hub of its key,
// its pid, status and upstream kind; or a raw answer; or no byte at all), and
// keeps every request to /_relay/stop, of any method, before it answers it
// (202 with its pid, or as the test sets). The paths are written out here,
// not taken from internal/hub. It holds no lock: the test holds the lock of
// the directory for it (holdLock).
type fakeStopHub struct {
	t     *testing.T
	d     *state.Dir
	clock *stopClock

	mu       sync.Mutex
	pid      int
	status   string // "ok", "stopping", "upstream_exited"; "" closes without a byte
	kind     string
	key      string
	raw      string                      // a raw HTTP answer to health instead
	answer   func(w http.ResponseWriter) // the answer to a stop request; nil: 202 with pid
	onPost   func()                      // called when a stop request came, before the answer
	onHealth func()                      // called when a health request came, before the answer
	posts    []stopPost

	close func() // ends the server and removes its socket; once
}

// newFakeStopHub starts a fakeStopHub on the socket of d, until the test
// ends: a hub of the key of d, of kind exec, with pid and status.
func newFakeStopHub(t *testing.T, d *state.Dir, clock *stopClock, pid int, status string) *fakeStopHub {
	t.Helper()
	f := &fakeStopHub{t: t, d: d, clock: clock, pid: pid, status: status, kind: "exec", key: d.Key}
	path := filepath.Join(d.Path, "hub.sock")
	if len(path) > hub.SocketPathLimit() {
		t.Fatalf("the socket path of the test is too long: %d bytes", len(path))
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	var once sync.Once
	f.close = func() {
		once.Do(func() {
			// Closing the listener removes the socket file.
			_ = srv.Close()
			<-done
		})
	}
	t.Cleanup(f.close)
	return f
}

// set changes the hub that answers: its pid and status.
func (f *fakeStopHub) set(pid int, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pid, f.status = pid, status
}

// setKind sets the upstream kind of the health answer.
func (f *fakeStopHub) setKind(kind string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kind = kind
}

// setKey sets the key of the health answer.
func (f *fakeStopHub) setKey(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.key = key
}

// setRaw makes health answer with raw, written as it is.
func (f *fakeStopHub) setRaw(raw string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw = raw
}

// setAnswer sets the answer to a stop request.
func (f *fakeStopHub) setAnswer(answer func(w http.ResponseWriter)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = answer
}

// setOnPost sets what is called when a stop request comes.
func (f *fakeStopHub) setOnPost(onPost func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onPost = onPost
}

// setOnHealth sets what is called when a health request comes, before it is
// answered (and before the hub that answers is read).
func (f *fakeStopHub) setOnHealth(onHealth func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onHealth = onHealth
}

// stopPosts returns the requests to /_relay/stop so far.
func (f *fakeStopHub) stopPosts() []stopPost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]stopPost(nil), f.posts...)
}

func (f *fakeStopHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/_relay/stop":
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		post := stopPost{method: r.Method, contentType: r.Header.Get("Content-Type"), body: string(body)}
		if f.clock != nil {
			post.at = f.clock.Now()
		}
		f.mu.Lock()
		f.posts = append(f.posts, post)
		onPost, answer, pid := f.onPost, f.answer, f.pid
		f.mu.Unlock()
		if onPost != nil {
			onPost()
		}
		if answer != nil {
			answer(w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"status":"stopping","pid":%d}`+"\n", pid)
	case "/_relay/health":
		f.mu.Lock()
		onHealth := f.onHealth
		f.mu.Unlock()
		if onHealth != nil {
			onHealth()
		}
		f.mu.Lock()
		status, pid, kind, key, raw := f.status, f.pid, f.kind, f.key, f.raw
		f.mu.Unlock()
		switch {
		case raw != "":
			writeRawAndClose(w, raw)
			return
		case status == "":
			writeRawAndClose(w, "")
			return
		}
		code := http.StatusOK
		if status != "ok" {
			code = http.StatusServiceUnavailable
		}
		// The name and the version are markers: stop never shows them.
		h := health(status, marker, pid, key, kind, ptr(""))
		h.Version = marker
		body, err := json.Marshal(h)
		if err != nil {
			f.t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write(body)
	default:
		http.NotFound(w, r)
	}
}

// writeRawAndClose writes raw on the connection of w as it is, and closes
// it: "" closes it without a byte.
func writeRawAndClose(w http.ResponseWriter, raw string) {
	c, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer func() { _ = c.Close() }()
	_, _ = buf.WriteString(raw)
	_ = buf.Flush()
}

// stopSetup is a state home, a repo root and the clock and pid table of a
// test of stop.
type stopSetup struct {
	home, root string
	env        []string
	ctx        context.Context
	clock      *stopClock
	pids       *pidTable
}

// newStopSetup makes a state home and a repo root, and sets the clock and the
// pid table of stop.
func newStopSetup(t *testing.T) *stopSetup {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	home := stateHome(t)
	return &stopSetup{home: home, root: repoRoot(t), env: baseEnv(home), ctx: ctx, clock: setStopClock(t, cancel), pids: setPIDTable(t)}
}

// server writes the definition of the server gh with content in the repo,
// and creates the state directory of its key.
func (s *stopSetup) server(t *testing.T, content string) *state.Dir {
	t.Helper()
	return openDir(t, s.home, writeConfig(t, s.root, "gh", content))
}

// stop selects the targets of sel (the repo of the setup when sel has
// neither Root nor All) and runs Stop. It returns what stop wrote to stderr
// and its code; stop writes nothing to stdout, and never the marker (the
// health answers of fakeStopHub carry it in their name and version).
func (s *stopSetup) stop(t *testing.T, sel Selection) (string, int) {
	t.Helper()
	if !sel.All && sel.Root == "" {
		sel.Root = s.root
	}
	var o output
	opts := o.options(s.env, "")
	targets, problem := Select(s.ctx, opts, sel)
	if problem != "" {
		t.Fatalf("Select: %s", problem)
	}
	code := Stop(s.ctx, opts, targets)
	if o.stdout.Len() != 0 {
		t.Errorf("stop wrote to stdout: %q", o.stdout.String())
	}
	requireNoMarker(t, o.stderr.String())
	return o.stderr.String(), code
}

// stopInBackground selects the targets of sel (as stop does) and runs Stop in
// a goroutine of its own, so that the test goroutine can change the hubs
// while stop waits in a hook, at one of gates. wait returns what stop wrote
// to stderr and its code. If the test ends before (a Fatal after a gate),
// the gates are opened and the end of Stop is waited for, before the
// functions that the test replaced (the clock, the pids, the hooks) are put
// back: those were set before this, so their cleanups run after this one.
func (s *stopSetup) stopInBackground(t *testing.T, sel Selection, gates ...*gate) (wait func() (string, int)) {
	t.Helper()
	if !sel.All && sel.Root == "" {
		sel.Root = s.root
	}
	var o output
	opts := o.options(s.env, "")
	targets, problem := Select(s.ctx, opts, sel)
	if problem != "" {
		t.Fatalf("Select: %s", problem)
	}
	var code int
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		code = Stop(s.ctx, opts, targets)
	}()
	t.Cleanup(func() {
		for _, g := range gates {
			g.open()
		}
		<-ended
	})
	return func() (string, int) {
		t.Helper()
		<-ended
		if o.stdout.Len() != 0 {
			t.Errorf("stop wrote to stdout: %q", o.stdout.String())
		}
		requireNoMarker(t, o.stderr.String())
		return o.stderr.String(), code
	}
}

// gate holds stop in a hook until the test goroutine opens it.
type gate struct {
	once    sync.Once
	reached chan struct{} // closed when stop came to the gate
	opened  chan struct{} // closed by open
	opening sync.Once
}

// newGate returns a closed gate, which is opened when the test ends at the
// latest (so that no stop is left waiting).
func newGate(t *testing.T) *gate {
	g := &gate{reached: make(chan struct{}), opened: make(chan struct{})}
	t.Cleanup(g.open)
	return g
}

// wait, in the hook of stop, tells that stop came to the gate the first time,
// and waits until it is opened.
func (g *gate) wait() {
	g.once.Do(func() { close(g.reached) })
	<-g.opened
}

// open lets stop go on.
func (g *gate) open() { g.opening.Do(func() { close(g.opened) }) }

// stopLine is a line of stop about the state directory of key of the server
// gh, as stop writes it: the prefix, "stop: ", the key, the server, and that
// the directory had no record when it was selected by the key of the current
// definition (§7.1).
func stopLine(key, text string) string {
	return "mcp-repo-relay: stop: key " + key + " (server gh) (no record): " + text + "\n"
}

// recordedLine is stopLine of a directory with a meta.json that the
// selection read, or of one that was selected by its record.
func recordedLine(key, text string) string {
	return "mcp-repo-relay: stop: key " + key + " (server gh): " + text + "\n"
}

// allLine is a line of stop --all about a directory with no meta.json: no
// server name (and no note, as --all reads no record to select).
func allLine(key, text string) string {
	return "mcp-repo-relay: stop: key " + key + ": " + text + "\n"
}

// requireLines fails unless out is lines, each whole, in this order, and
// nothing else.
func requireLines(t *testing.T, out string, lines ...string) {
	t.Helper()
	if want := strings.Join(lines, ""); out != want {
		t.Errorf("stop wrote:\n%s\nwant:\n%s", out, want)
	}
}

// requireBlocks fails unless out is the blocks, each whole, in some order,
// and nothing else: the directories are handled side by side, and the lines
// of each come in one block.
func requireBlocks(t *testing.T, out string, blocks ...string) {
	t.Helper()
	if !isBlocks(out, blocks) {
		t.Errorf("stop wrote:\n%s\nwant these blocks in any order:\n%s", out, strings.Join(blocks, "--\n"))
	}
}

// isBlocks reports whether out is the blocks in some order.
func isBlocks(out string, blocks []string) bool {
	if len(blocks) == 0 {
		return out == ""
	}
	for i, b := range blocks {
		if rest, ok := strings.CutPrefix(out, b); ok {
			others := append(append([]string(nil), blocks[:i]...), blocks[i+1:]...)
			if isBlocks(rest, others) {
				return true
			}
		}
	}
	return false
}

// requireNoMarker fails when out has the marker of the tests.
func requireNoMarker(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, marker) {
		t.Errorf("stop wrote the marker:\n%s", out)
	}
}
