package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

const (
	// stopInterval is the time between two looks of stop (at the lock, the
	// health of the hub, or a pid; docs/dev/design/m3-lifecycle/ §7.3).
	stopInterval = 200 * time.Millisecond
	// stopMargin is added to hub.StopBudget for the one deadline of stop
	// (§7.3): the round trip of the request, the delay of the looks, and the
	// time from the end of the hub's process until its lock is free. Not
	// measured (§14, §15.2).
	stopMargin = 10 * time.Second
	// startMargin is added to hub.StartBudget for the wait of Y4 = (a): the
	// relay's own margin for the start of the hub's process, the reading of
	// the definition and the listen (internal/cli's startBudgetMargin, which
	// this package cannot import; §7.3).
	startMargin = 5 * time.Second
	// maxStopAnswer is what is read of the answer to the stop request: the
	// limit of the sender, as the hub keeps its own limit on what it takes
	// (PR #78). The answer of a hub is far smaller; the limit of a health
	// answer.
	maxStopAnswer = maxHealthBody
)

// The clock and the pause of stop. The tests replace them, so that no
// deadline is decided by the time that passes.
var (
	// stopNow returns the time on which the deadlines of stop are counted.
	stopNow = time.Now
	// stopPause waits for d (stopInterval), or until ctx ends.
	stopPause = func(ctx context.Context, d time.Duration) {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
		}
	}
)

// beforeStopPost is nil except in tests: stop calls it with the directory
// after the health answer that makes it send the stop request, and before it
// sends it, so that a test can let another hub take the socket in between
// (§11.3).
var beforeStopPost func(d *state.Dir)

// stopPostContext bounds the stop request by what is left of the deadline
// (d). A test replaces it to end a request that a hub of the test never
// answers, as the clock of the test does not run in real time.
var stopPostContext = context.WithTimeout

// Stop asks the hubs of the targets to stop (docs/dev/design/m3-lifecycle/
// §7.3), and returns the exit code of §7.6. targets is what Select found for
// the command line (stop, stop <name>, --root, --all).
//
// The state directories are handled side by side. For each, it looks at the
// lock and, when it is held, at the health of the hub on the socket of the
// directory (§7.1); a hub that answers ok is sent one POST /_relay/stop with
// the key of the directory, and is then only watched: the hub that it stops
// is the one that took the request, whose pid is in the 202 answer. It sends
// no signal (signal 0 only looks whether a pid exists), creates, removes and
// changes nothing, runs neither docker nor git, and does not force a hub
// that does not end: it says what it saw last.
//
// What it finds of each directory is written to o.Stderr, one block of lines
// per directory once it is done (a line that it waits for a hub that starts
// comes at once), with the key, the server name of the current definition or
// of the record, and fixed words: never the body of an answer of a hub, a
// string of a health answer that is not one of its fixed values, or the text
// of an error of internal/state (§10.2).
//
// ExitIncomplete when one directory was not done (§7.6), a current
// definition could not be read, or a write to o.Stderr failed; ExitOK
// otherwise. The directories that the selection could not assign are told,
// and nothing is done to them.
func Stop(ctx context.Context, o Options, targets *Targets) (code int) {
	o, failed := trackOutput(o)
	defer func() {
		if failed() {
			code = ExitIncomplete
		}
	}()
	out := &stopLines{w: o.Stderr}
	code = ExitOK
	for _, c := range targets.Configs {
		for _, p := range c.Problems {
			out.write([]string{fmt.Sprintf("the server definition %q: %q", c.Path, p)})
			code = ExitIncomplete
		}
	}
	for _, u := range targets.Unassigned {
		// A directory that may be of the selection, but whose records cannot
		// tell whose it is: it may be of any repository of the state home.
		// Nothing is done to it, and it does not change the code (as with logs
		// and doctor).
		out.write([]string{unassignedText(u) + "; nothing was done to it"})
	}
	if len(targets.List) == 0 {
		out.write([]string{"no state directory of the selection was found; nothing was sent"})
		return code
	}
	codes := make([]int, len(targets.List))
	var wg sync.WaitGroup
	for i, t := range targets.List {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := &stopRun{ctx: ctx, out: out, t: t, label: stopLabel(t) + stopRecordNote(t)}
			codes[i] = s.run()
			out.write(s.lines)
		}()
	}
	wg.Wait()
	for _, c := range codes {
		code = max(code, c)
	}
	return code
}

// stopLines writes the lines of stop to w, a block at a time: the
// directories are handled side by side, and the lines of one stay together.
type stopLines struct {
	mu sync.Mutex
	w  io.Writer
}

// write writes lines, each with the prefix of the cli and "stop: ", in one
// write.
func (l *stopLines) write(lines []string) {
	if len(lines) == 0 {
		return
	}
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(errorPrefix + "stop: " + line + "\n")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = io.WriteString(l.w, b.String())
}

// stopLabel names the state directory of t in the lines of stop: its key,
// and the server name of the current definition or of the record. The
// record is read only for the name, when the selection did not read it
// (--all); a name of a record passed state.ValidName.
func stopLabel(t Target) string {
	name := t.Name
	if name == "" && t.Dir != nil && t.Err == nil {
		if m, err := t.Dir.ReadMeta(); err == nil && m != nil {
			name = m.Name
		}
	}
	if name == "" {
		return "key " + t.Key
	}
	return fmt.Sprintf("key %s (server %s)", t.Key, name)
}

// stopRecordNote tells, after the label, that a directory of the key of a
// current definition has no meta.json or one that cannot be used, as the
// selection read it (§7.1; Target.recordNote). Only for those: a directory
// selected by its record had one, and with --all the selection reads none,
// so that Target.Meta is nil there whatever the directory holds.
func stopRecordNote(t Target) string {
	if t.Current == nil {
		return ""
	}
	return t.recordNote()
}

// stopRun is the stop of one state directory.
type stopRun struct {
	ctx   context.Context
	out   *stopLines
	t     Target
	label string
	lines []string
}

// say adds a line about the directory to the block of the run.
func (s *stopRun) say(format string, args ...any) {
	s.lines = append(s.lines, s.label+": "+fmt.Sprintf(format, args...))
}

// sayNow writes a line about the directory at once (before the block).
func (s *stopRun) sayNow(format string, args ...any) {
	s.out.write([]string{s.label + ": " + fmt.Sprintf(format, args...)})
}

// Each stage that waits (the wait of Y4, the watch of a 503, the request and
// the watch after it) makes its deadline once, when it begins. Its pauses and
// its health requests are cut by what is left of it, and what is seen at or
// after it leads to the end of that stage at its deadline: never to a request,
// and never to "stopped" or "ended" (§7.3).

// pause waits for one interval of the watch, or for what is left until
// deadline when that is shorter. It reports false when nothing is left, or
// when ctx has ended: the stage ends then, as at its deadline.
func (s *stopRun) pause(deadline time.Time) bool {
	left := deadline.Sub(stopNow())
	if left <= 0 {
		return false
	}
	stopPause(s.ctx, min(stopInterval, left))
	return s.ctx.Err() == nil
}

// health looks once at the health of the hub of the directory, within what
// is left until deadline (and healthTimeout). asked is false when nothing was
// left, and no request was sent.
func (s *stopRun) health(deadline time.Time) (h healthResult, asked bool) {
	left := deadline.Sub(stopNow())
	if left <= 0 {
		return healthResult{kind: healthNone}, false
	}
	ctx, cancel := context.WithTimeout(s.ctx, left)
	defer cancel()
	return lookHealth(ctx, s.t.Dir), true
}

// due reports whether deadline has come.
func due(deadline time.Time) bool {
	return !stopNow().Before(deadline)
}

// run does the steps of §7.3 for the directory, and returns its exit code.
func (s *stopRun) run() int {
	t := s.t
	switch {
	case t.Err != nil:
		s.say("the state directory %q cannot be used: %s; it cannot be told whether a hub runs, and nothing was sent", t.Path, errorClass(t.Err))
		return ExitIncomplete
	case t.Dir == nil:
		// Nothing is looked at that could create it.
		s.say("not running: nobody was seen holding hub.lock (the state directory %q does not exist)", t.Path)
		return ExitOK
	}
	// 1. The lock.
	p := lookLock(t.Dir)
	switch {
	case p.free() && p.state == state.LockMissing:
		s.say("not running: nobody was seen holding hub.lock (the file hub.lock was not seen)")
		s.finalRead()
		return ExitOK
	case p.free():
		s.say("not running: nobody was seen holding hub.lock")
		s.finalRead()
		return ExitOK
	case !p.held():
		s.say("it cannot be told whether a hub runs: %s; nothing was sent", lockText(p))
		return ExitIncomplete
	}
	// 2. The health of the hub.
	return s.decide(lookHealth(s.ctx, t.Dir), nil)
}

// readyWait is the wait of Y4 = (a) that an answer came in: its deadline
// holds until the stop request is sent, and what it saw last.
type readyWait struct {
	deadline time.Time
	seen     watchSeen
}

// endText is the line of a wait of Y4 that came to its end.
func (w *readyWait) endText() string {
	return "the wait for the hub came to its end; last seen: " + w.seen.text("wait") + "; nothing was sent"
}

// decide takes the health answer h of a hub whose lock was held (§7.3, 2).
// wait is the wait of Y4 in which h came, or nil.
func (s *stopRun) decide(h healthResult, wait *readyWait) int {
	switch h.kind {
	case healthOK:
		return s.send(h, wait)
	case healthStopping, healthExited:
		return s.watchEnd(h)
	case healthNone:
		return s.waitReady()
	}
	s.say("hub.lock was held, but %s; nothing was sent", healthProblem(h))
	return ExitIncomplete
}

// healthProblem describes a health result that is not used: healthNoSocket
// or healthUnverified.
func healthProblem(h healthResult) string {
	if h.kind == healthNoSocket {
		return "the socket of the state directory cannot be told: " + errorClass(h.socketErr)
	}
	return "its health answer cannot be used (another key, or not of its form)"
}

// waitReady is the wait of Y4 = (a) for a hub that holds the lock and does
// not answer (§7.3, 2): only when the key of the directory is the key of the
// current definition, for the budget of the relay, looking at the lock and
// the health every stopInterval. Its deadline is its own, from its
// beginning (the line that tells of the wait is in it); an answer that comes
// at or after it is not used, and an ok that came before it sends the request
// only while the deadline has not come (send checks it again).
func (s *stopRun) waitReady() int {
	c := s.t.Current
	if c == nil || c.Config == nil || c.Key != s.t.Key {
		s.say("hub.lock was held, and no hub answers: a hub may be starting or stopping; it was not stopped (no current server definition has this key, so it is not waited for)")
		return ExitIncomplete
	}
	budget := hub.StartBudget(c.Config) + startMargin
	w := &readyWait{deadline: stopNow().Add(budget)}
	// What made stop wait: the lock held, and no health answer.
	w.seen = watchSeen{lock: probe{state: state.LockHeld}, health: healthResult{kind: healthNone}, asked: true}
	s.sayNow("hub.lock was held, and no hub answers: a hub may be starting or stopping; waiting up to %s for it to answer", budget)
	for {
		if !s.pause(w.deadline) {
			s.say("%s", w.endText())
			return ExitIncomplete
		}
		p, h, _ := w.seen.look(s, w.deadline)
		switch {
		case due(w.deadline):
			s.say("%s", w.endText())
			return ExitIncomplete
		case p.free():
			s.say("nobody holds hub.lock any more (it was let go during the wait); nothing was sent")
			s.finalRead()
			return ExitOK
		case !p.held():
			s.say("while waiting, it cannot be told whether a hub runs: %s; nothing was sent", lockText(p))
			return ExitIncomplete
		case h.kind != healthNone:
			// Back to the beginning of step 2 with the answer: ok sends (if
			// the wait has not come to its end by then), a 503 goes to its own
			// watch.
			return s.decide(h, w)
		}
	}
}

// watchEnd watches a hub that answered 503 stopping or upstream_exited
// (§7.3, 2): nothing is sent, and the hub has ended once its pid is gone.
// The lock is not used: a hub that answers may not hold it. The deadline,
// its own, counts from the answer; a pid that is gone only at or after it is
// not taken for the end of the hub.
func (s *stopRun) watchEnd(h healthResult) int {
	what := "is stopping"
	if h.kind == healthExited {
		what = "ends because its upstream exited"
	}
	deadline := stopNow().Add(hub.StopBudget(config.Kind(h.upstreamKind)) + stopMargin)
	for {
		ps := lookPIDFunc(h.pid)
		switch {
		// A pid that is still there is looked at again after a pause, unless
		// nothing is left of the deadline.
		case due(deadline), ps != pidGone && !s.pause(deadline):
			seen := pidText("hub", h.pid, ps)
			if ps == pidGone {
				seen += " (seen only at the end of the watch)"
			}
			s.say("the hub pid %d %s (not by this command); it could not be confirmed that it ended: %s; nothing was sent", h.pid, what, seen)
			return ExitIncomplete
		case ps == pidGone:
			s.say("the hub pid %d %s (not by this command); it has ended; nothing was sent", h.pid, what)
			s.finalRead()
			return ExitOK
		}
	}
}

// send sends the stop request once to the hub that answered h with ok
// (§7.3, 3), and watches what follows (4). From here, no request is sent
// again, and the one deadline counts from the request: the reading of the
// answer and the watch are in it. When h came in a wait of Y4 (wait), the
// request is sent only if the deadline of that wait has not come by then.
func (s *stopRun) send(h healthResult, wait *readyWait) int {
	d := s.t.Dir
	if beforeStopPost != nil {
		beforeStopPost(d)
	}
	path, ok, err := d.BoundSocketPath(hub.SocketPathLimit())
	switch {
	case err != nil:
		s.say("hub.lock was held, but the socket of the state directory cannot be told: %s; nothing was sent", errorClass(err))
		return ExitIncomplete
	case !ok:
		s.say("hub.lock was held, but where its socket is could not be told from the state directory; nothing was sent")
		return ExitIncomplete
	case wait != nil && due(wait.deadline):
		s.say("%s", wait.endText())
		return ExitIncomplete
	}
	deadline := stopNow().Add(hub.StopBudget(config.Kind(h.upstreamKind)) + stopMargin)
	ctx, cancel := stopPostContext(s.ctx, deadline.Sub(stopNow()))
	a := postStop(ctx, path, d.Key)
	cancel()
	switch a.kind {
	case stopAccepted:
		if a.pid != h.pid {
			s.say("the hub seen before (pid %d) was replaced; the stop request was taken by the current hub (pid %d)", h.pid, a.pid)
		}
		return s.watchStop(a.pid, deadline)
	case stopNotServed:
		s.say("cannot stop: on this socket the hub takes no stop request (an older hub, a hub not bound to the state directory, or a hub on another socket); pid %d answered the health request just before", h.pid)
		return ExitIncomplete
	case stopKeyMismatch:
		s.say("it cannot be confirmed: the hub that answered the stop request is not of the key of this state directory, and did not stop; pid %d answered the health request just before", h.pid)
		return ExitIncomplete
	}
	s.watchUnknown(h.pid, deadline)
	return ExitIncomplete
}

// watchStop watches the hub pid that took the stop request (§7.3, 4), until
// deadline: it has stopped once the lock is free (only a bound hub that holds
// the lock answers 202); when another pid answers the health request, it has
// ended once its pid is gone. What is seen at or after deadline is not taken
// for either. Nothing is sent, and nothing is forced.
func (s *stopRun) watchStop(pid int, deadline time.Time) int {
	var w watchSeen
	for {
		p, h, asked := w.look(s, deadline)
		other := asked && h.answered() && h.pid != pid && lookPIDFunc(pid) == pidGone
		switch {
		// A look that ends nothing is followed by a pause, unless nothing is
		// left of the deadline.
		case due(deadline), !p.free() && !other && !s.pause(deadline):
			s.say("it could not be confirmed that the hub pid %d ended; last seen: %s; nothing more was done", pid, w.text("watch"))
			return ExitIncomplete
		case p.free():
			s.say("stopped: the hub pid %d has ended (nobody holds hub.lock)", pid)
			s.finalRead()
			return ExitOK
		case other:
			s.say("the stopped hub (pid %d) has ended; another hub (pid %d) answers on the socket, and it was not stopped", pid, h.pid)
			s.finalRead()
			return ExitOK
		}
	}
}

// watchUnknown watches after a stop request whose result is unknown (§7.3,
// 3): only the looks of 4, until the lock is free or deadline. It ends with
// ExitIncomplete whatever it sees; there is no pid of a hub that took the
// request.
func (s *stopRun) watchUnknown(seen int, deadline time.Time) {
	const unknown = "the result of the stop request is unknown (no answer, a cut answer, or one not of its form; pid %d answered the health request just before)"
	var w watchSeen
	for {
		p, _, _ := w.look(s, deadline)
		switch {
		case due(deadline), !p.free() && !s.pause(deadline):
			s.say(unknown+"; last seen: %s; nothing more was done", seen, w.text("watch"))
			return
		case p.free():
			s.say(unknown+"; afterwards, nobody was seen holding hub.lock", seen)
			return
		}
	}
}

// watchSeen is what the watch after the stop request saw last: the lock of
// its last look, and the last health answer that it asked for.
type watchSeen struct {
	lock   probe
	health healthResult
	asked  bool // a health request was sent at least once
}

// look is one look of a watch (or of the wait of Y4): the lock, and, when it
// is not free, the health of the hub within what is left until deadline.
// asked is false when no health request was sent in this look.
func (w *watchSeen) look(s *stopRun, deadline time.Time) (p probe, h healthResult, asked bool) {
	p = lookLock(s.t.Dir)
	w.lock = p
	if p.free() {
		return p, healthResult{kind: healthNone}, false
	}
	h, asked = s.health(deadline)
	if asked {
		w.health, w.asked = h, true
	}
	return p, h, asked
}

// text describes what a watch (or a wait: what is "watch" or "wait") that
// came to its deadline saw last.
func (w *watchSeen) text(what string) string {
	switch {
	case w.lock.free():
		return "nobody held hub.lock, seen only at the end of the " + what
	case !w.asked:
		return lockText(w.lock) + ", and no time was left to ask the health of the hub"
	}
	return lockText(w.lock) + ", " + seenText(w.health)
}

// finalRead reads the records again in the order of §5.4, and adds a line
// for each upstream that may be left (§7.3, 5), and one when it cannot be
// told whether the upstream of meta.json is left (the lock changed while the
// records were read, or could not be looked at). It changes nothing.
func (s *stopRun) finalRead() {
	v := readView(s.ctx, s.t)
	for _, item := range v.leftItems() {
		s.say("may be left (from %s): %s", item.source, stopLeftText(item.hubPID, item.started, item.name, item.kind, item.upstream))
	}
	if m := v.meta; stopMetaUnknown(v) {
		why := "the lock changed while the records were read; a hub may be starting or stopping"
		if !v.lockKnown() {
			why = "the lock cannot be looked at"
		}
		s.say("it cannot be told whether it is left (from %s; %s): %s", state.MetaName, why, stopLeftText(m.HubPID, timeText(m.Started), m.Name, m.Kind, m.Upstream))
	}
}

// stopMetaUnknown reports whether the final read cannot tell whether the
// upstream of meta.json is left: a record that can be used and whose
// upstream is not none, while the two looks at the lock differed or one
// failed (§5.4). This is decided here for stop only, also when a hub answered
// with another pid than the record (which the view takes for the record of
// another hub, metaOther, before it looks at the lock): an answer of a new
// hub does not tell whether the upstream of the record is left. A record
// that leftovers also holds (the same hub pid and start) is told once, from
// leftovers.
func stopMetaUnknown(v *view) bool {
	m := v.meta
	if m == nil || m.Upstream.State == state.UpstreamNone {
		return false
	}
	if v.lockKnown() && v.first.state == v.second.state {
		return false
	}
	for _, e := range v.leftovers() {
		if e.HubPID == m.HubPID && e.Started.Equal(m.Started) {
			return false
		}
	}
	return true
}

// stopLeftText is leftText, with a note on a docker container, which stop
// does not ask Docker about.
func stopLeftText(hubPID int, started, name, kind string, u state.MetaUpstream) string {
	text := leftText(hubPID, started, name, kind, u)
	if kind == "docker" {
		text += "; the container is not checked (doctor checks it)"
	}
	return text
}

// lockText describes a look at the lock that is not free.
func lockText(p probe) string {
	switch {
	case p.err != nil:
		return "hub.lock cannot be looked at: " + errorClass(p.err)
	case p.state == state.LockInvalid:
		return "hub.lock is not a regular file of the user"
	}
	return "hub.lock was held"
}

// seenText describes the last health result of a watch, in fixed words.
func seenText(h healthResult) string {
	switch h.kind {
	case healthOK:
		return fmt.Sprintf("the hub pid %d answered ok", h.pid)
	case healthStopping:
		return fmt.Sprintf("the hub pid %d answered stopping", h.pid)
	case healthExited:
		return fmt.Sprintf("the hub pid %d answered upstream_exited", h.pid)
	case healthNone:
		return "no health answer"
	}
	return healthProblem(h)
}

// stopAnswerKind is what the answer to the stop request was.
type stopAnswerKind int

const (
	// stopUnknown: no answer, a cut one, or one not of the forms below
	// (another status code, a redirect, a 202 whose body is not of its form):
	// the result of the request is unknown.
	stopUnknown stopAnswerKind = iota
	// stopAccepted: 202 with status "stopping" and the pid of the hub.
	stopAccepted
	// stopNotServed: 404 not_found; the hub takes no stop request on this
	// socket (and says no pid).
	stopNotServed
	// stopKeyMismatch: 409 key_mismatch (no pid either).
	stopKeyMismatch
)

// stopResult is the answer to the stop request.
type stopResult struct {
	kind stopAnswerKind
	pid  int // with stopAccepted
}

// postStop sends POST /_relay/stop with {"key":"<key>"} to the hub on the
// unix socket at path, once: on a connection of its own (no connection is
// kept or used again), with no redirect followed, within ctx (which ends at
// the deadline of stop), and with at most maxStopAnswer of the answer read.
// Nothing of the answer but its status code, the codes of the hub's error
// header and the fields of a 202 is used.
func postStop(ctx context.Context, path, key string) stopResult {
	unknown := stopResult{kind: stopUnknown}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	body, err := json.Marshal(struct {
		Key string `json:"key"`
	}{key})
	if err != nil {
		return unknown
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://hub"+hub.StopPath, bytes.NewReader(body))
	if err != nil {
		return unknown
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return unknown
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxStopAnswer+1))
	if err != nil || len(data) > maxStopAnswer {
		return unknown
	}
	// Every value of the error header counts: a 202 has none (not even an
	// empty one), and a 404 or 409 has exactly one, its code.
	codes := resp.Header.Values(hub.RelayErrorHeader)
	only := func(code string) bool { return len(codes) == 1 && codes[0] == code }
	switch {
	case resp.StatusCode == http.StatusAccepted && len(codes) == 0:
		return checkStopAnswer(data)
	case resp.StatusCode == http.StatusNotFound && only(hub.CodeNotFound):
		return stopResult{kind: stopNotServed}
	case resp.StatusCode == http.StatusConflict && only(hub.CodeKeyMismatch):
		return stopResult{kind: stopKeyMismatch}
	}
	return unknown
}

// checkStopAnswer checks the body of a 202: a JSON object with the status
// hub.StopStatus and the pid of a process (minPID to maxPID), each of its
// type. Other fields are ignored.
func checkStopAnswer(data []byte) stopResult {
	var a struct {
		Status *string `json:"status"`
		PID    *int64  `json:"pid"`
	}
	if err := json.Unmarshal(data, &a); err != nil || a.Status == nil || a.PID == nil {
		return stopResult{kind: stopUnknown}
	}
	if *a.Status != hub.StopStatus || !validPID(*a.PID) {
		return stopResult{kind: stopUnknown}
	}
	return stopResult{kind: stopAccepted, pid: int(*a.PID)}
}
