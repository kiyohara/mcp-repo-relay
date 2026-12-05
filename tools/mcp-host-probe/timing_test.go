package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// fakeClock replaces time.Now and time.After in an in-process probe. Timers
// fire only when the test advances the clock, and every timer the probe
// starts is announced on armed, so that the test knows it is in place before
// it advances. Nothing here sleeps.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []fakeTimer
	armed  chan time.Duration
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), armed: make(chan time.Duration, 4096)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.timers = append(c.timers, fakeTimer{at: c.now.Add(d), ch: ch})
	c.mu.Unlock()
	c.armed <- d
	return ch
}

// Advance moves the clock and fires the timers that are due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	sort.SliceStable(c.timers, func(i, j int) bool { return c.timers[i].at.Before(c.timers[j].at) })
	kept := c.timers[:0]
	for _, timer := range c.timers {
		if timer.at.After(c.now) {
			kept = append(kept, timer)
			continue
		}
		timer.ch <- c.now
	}
	c.timers = kept
}

// waitArmed returns once the probe has started a timer, and checks its
// duration.
func (c *fakeClock) waitArmed(t *testing.T, want time.Duration) {
	t.Helper()
	select {
	case d := <-c.armed:
		if d != want {
			t.Fatalf("the probe started a timer of %s, want %s", d, want)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the probe started no timer, want one of %s", want)
	}
}

// waitArmedIgnoring is waitArmed that passes over timers of the duration
// ignore.
func (c *fakeClock) waitArmedIgnoring(t *testing.T, want, ignore time.Duration) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case d := <-c.armed:
			if d == want {
				return
			}
			if d != ignore {
				t.Fatalf("the probe started a timer of %s, want %s", d, want)
			}
		case <-deadline:
			t.Fatalf("the probe started no timer, want one of %s", want)
		}
	}
}

// drainArmed forgets the timers started so far. Call it only when the
// probe is known to be idle.
func (c *fakeClock) drainArmed() {
	for {
		select {
		case <-c.armed:
		default:
			return
		}
	}
}

// requireNoTimer fails when the probe has started a timer that the test did
// not wait for. Call it only when the probe is known to be idle.
func (c *fakeClock) requireNoTimer(t *testing.T) {
	t.Helper()
	select {
	case d := <-c.armed:
		t.Fatalf("the probe started an unexpected timer of %s", d)
	default:
	}
}

func initializeRequest(id int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"initialize","params":%s}`, id, fmt.Sprintf(initializeParams, "2025-11-25"))
}

// replyID returns the id of a reply as a number.
func replyID(t *testing.T, reply map[string]any) int {
	t.Helper()
	id, ok := reply["id"].(float64)
	if !ok {
		t.Fatalf("reply without a numeric id: %v", reply)
	}
	return int(id)
}

// eventsOf returns the events of a kind, in order.
func eventsOf(events []event, kind string) []event {
	var found []event
	for _, e := range events {
		if e.Event == kind {
			found = append(found, e)
		}
	}
	return found
}

// lastExit returns the exit record, failing when there is none.
func lastExit(t *testing.T, events []event) *exitInfo {
	t.Helper()
	last := events[len(events)-1]
	if last.Event != eventExit || last.Exit == nil {
		t.Fatalf("last event = %+v, want the exit record", last)
	}
	return last.Exit
}

func requireExitCode(t *testing.T, info *exitInfo, want int) {
	t.Helper()
	if info.ExitCode == nil || *info.ExitCode != want {
		t.Errorf("exit record: exit_code = %v, want %d (%+v)", info.ExitCode, want, info)
	}
}

// summaryOf runs the summary of a log and returns it with the column padding
// collapsed.
func summaryOf(t *testing.T, logPath string) string {
	t.Helper()
	code, stdout, stderr := runOnce(t, "summary", logPath)
	if code != exitOK {
		t.Fatalf("summary: exit code = %d, stderr = %s", code, stderr)
	}
	return strings.Join(strings.Fields(stdout), " ")
}

func requireContains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
}

// TestInitializeDelay holds back the reply to "initialize" (C3): later
// messages wait and are answered in order, "server/discover" is answered at
// once, and only the first "initialize" is delayed.
func TestInitializeDelay(t *testing.T) {
	clock := newFakeClock()
	s := startSessionWith(t, sessionConfig{clock: clock, flags: []string{"--initialize-delay", "150s", "--label", "slow"}})
	s.send(initializeRequest(1))
	clock.waitArmed(t, 150*time.Second)
	clock.waitArmed(t, delayHeartbeatInterval)
	s.send(`{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	s.send(`{"jsonrpc":"2.0","id":3,"method":"server/discover","params":` + discoverParams + `}`)
	// The discover reply comes first: it was not held back. Reading it also
	// shows that the probe has taken in the lines before it.
	if reply := s.recv(); replyID(t, reply) != 3 {
		t.Fatalf("first reply = %v, want the one to server/discover", reply)
	}
	clock.Advance(10 * time.Second)
	clock.waitArmed(t, delayHeartbeatInterval) // the first heartbeat is written
	// A host that gives up without stopping the probe. The discover reply
	// shows that the notification has been taken in before the clock moves.
	s.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	s.send(`{"jsonrpc":"2.0","id":4,"method":"server/discover","params":` + discoverParams + `}`)
	if reply := s.recv(); replyID(t, reply) != 4 {
		t.Fatalf("reply = %v, want the one to the second server/discover", reply)
	}
	clock.Advance(139 * time.Second)
	clock.waitArmed(t, delayHeartbeatInterval)
	clock.Advance(time.Second)
	if reply := s.recv(); replyID(t, reply) != 1 || replyResult(t, reply)["protocolVersion"] != "2025-11-25" {
		t.Fatalf("second reply = %v, want the one to initialize", reply)
	}
	if reply := s.recv(); replyID(t, reply) != 2 {
		t.Fatalf("third reply = %v, want the one to ping", reply)
	}
	// The last heartbeat may have come just before the reply and started
	// one more timer; after the reply, none is started.
	clock.drainArmed()
	// A second "initialize" is answered at once.
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	clock.requireNoTimer(t)
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}

	events := s.events()
	if got := methodsOf(received(events)); !slices.Equal(got, []string{"initialize", "ping", "server/discover", "notifications/cancelled", "server/discover", "initialize"}) {
		t.Errorf("recorded methods = %v", got)
	}
	if beats := eventsOf(events, eventDelayHeartbeat); len(beats) < 2 || beats[0].Delay.N != 1 || beats[0].Delay.SinceRequestMS != 10000 || beats[1].Delay.SinceRequestMS != 149000 {
		t.Errorf("delay heartbeats = %+v", beats)
	}
	replies := sent(events)
	var order []string
	for _, r := range replies {
		held := "-"
		if r.HeldMS != nil {
			held = fmt.Sprint(*r.HeldMS)
		}
		order = append(order, r.Method+":"+held)
	}
	if want := []string{"server/discover:-", "server/discover:-", "initialize:150000", "ping:150000", "initialize:-"}; !slices.Equal(order, want) {
		t.Errorf("replies (method:held_ms) = %v, want %v", order, want)
	}
	if got := events[0].Start.Options.InitializeDelayMS; got != 150000 {
		t.Errorf("options.initialize_delay_ms = %d", got)
	}
	exit := lastExit(t, events)
	if exit.Reason != "stdin_eof" || exit.InitializePendingMS != nil {
		t.Errorf("exit record = %+v", exit)
	}
	requireExitCode(t, exit, exitOK)
	summary := summaryOf(t, s.logPath)
	requireContains(t, summary,
		"initialize: requested 2025-11-25, answered 2025-11-25 after 150000 ms (--initialize-delay)",
		"during the delay: ping at +0 ms, server/discover at +0 ms, notifications/cancelled at +10000 ms, server/discover at +10000 ms server/discover:")
	// The second "initialize" was not delayed and has no such line.
	if got := strings.Count(summary, "during the delay:"); got != 1 {
		t.Errorf("%d \"during the delay\" lines, want 1:\n%s", got, summary)
	}
}

// TestInitializeDelayStopped covers a host that gives up while it waits for
// the "initialize" reply: the probe ends without answering and records how
// long the request waited.
func TestInitializeDelayStopped(t *testing.T) {
	tests := []struct {
		name       string
		signal     bool
		wantReason string
	}{
		{"stdin closed", false, "stdin_eof"},
		{"SIGTERM", true, "signal: terminated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newFakeClock()
			signals := make(chan os.Signal)
			s := startSessionWith(t, sessionConfig{clock: clock, signals: signals, flags: []string{"--initialize-delay", "150s"}})
			s.send(initializeRequest(1))
			clock.waitArmed(t, 150*time.Second)
			s.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
			s.send(`{"jsonrpc":"2.0","id":3,"method":"server/discover","params":` + discoverParams + `}`)
			s.recv() // the discover reply: the tools/list line has been taken in
			clock.Advance(3 * time.Second)
			var code int
			if tt.signal {
				signals <- syscall.SIGTERM
				code = s.wait()
			} else {
				code = s.close()
			}
			if code != exitOK {
				t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
			}
			events := s.events()
			exit := lastExit(t, events)
			if exit.Reason != tt.wantReason || exit.InitializePendingMS == nil || *exit.InitializePendingMS != 3000 || exit.HeldUnanswered != 2 {
				t.Errorf("exit record = %+v", exit)
			}
			requireExitCode(t, exit, exitOK)
			for _, r := range sent(events) {
				if r.Method != methodDiscover {
					t.Errorf("a held message was answered: %+v", r)
				}
			}
			requireContains(t, summaryOf(t, s.logPath),
				"initialize: requested 2025-11-25, not answered: the host stopped the probe ("+tt.wantReason+") after waiting 3000 ms")
		})
	}
}

// TestExitAfter makes the probe end on its own after the handshake (C8), with
// the exit code of the relay by default.
func TestExitAfter(t *testing.T) {
	tests := []struct {
		flags    []string
		wantCode int
	}{
		{nil, 3},
		{[]string{"--exit-code", "0"}, 0},
		{[]string{"--exit-code", "1"}, 1},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint("exit code ", tt.wantCode), func(t *testing.T) {
			clock := newFakeClock()
			s := startSessionWith(t, sessionConfig{clock: clock, flags: append([]string{"--exit-after", "5s", "--label", "c8"}, tt.flags...)})
			replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
			clock.waitArmed(t, 5*time.Second)
			replyResult(t, s.call("ping", ""))
			clock.Advance(5 * time.Second)
			if code := s.wait(); code != tt.wantCode {
				t.Fatalf("exit code = %d, want %d; stderr: %s", code, tt.wantCode, s.stderr)
			}
			events := s.events()
			start := events[0].Start
			if start.SelfExit == nil || !start.SelfExit.Armed || start.SelfExit.Before != 0 || start.SelfExit.Max != defaultExitMax {
				t.Errorf("start.self_exit = %+v", start.SelfExit)
			}
			if start.Options.ExitAfterMS != 5000 || start.Options.ExitCode == nil || *start.Options.ExitCode != tt.wantCode || start.Options.ExitMax != defaultExitMax {
				t.Errorf("options = %+v", start.Options)
			}
			decisions := eventsOf(events, eventSelfExit)
			if len(decisions) != 1 || decisions[0].SelfExit.Trigger != "exit-after" || decisions[0].SelfExit.ExitCode != tt.wantCode {
				t.Errorf("self_exit records = %+v", decisions)
			}
			exit := lastExit(t, events)
			if exit.Reason != "self: exit-after" || exit.UptimeMS != 5000 {
				t.Errorf("exit record = %+v", exit)
			}
			requireExitCode(t, exit, tt.wantCode)
			if !strings.Contains(s.stderr.String(), fmt.Sprintf("ending on its own (exit-after) with exit code %d", tt.wantCode)) {
				t.Errorf("stderr = %q", s.stderr)
			}
			requireContains(t, summaryOf(t, s.logPath),
				fmt.Sprintf("self exit: armed: 5000 ms after the initialize reply with exit code %d; earlier self exits with this label: 0 of 3", tt.wantCode),
				fmt.Sprintf("exit: self: exit-after after 5000 ms, exit code %d", tt.wantCode))
		})
	}
}

// TestExitAfterCountsFromInitializeReply: --exit-after counts from the first
// "initialize" reply, not from the start of the process, and with
// --initialize-delay from the delayed reply.
func TestExitAfterCountsFromInitializeReply(t *testing.T) {
	tests := []struct {
		name       string
		delay      time.Duration
		wantUptime int64
	}{
		{"without a delay", 0, 8000},             // 3 s before initialize, 5 s after the reply
		{"with a delay", 2 * time.Second, 10000}, // 3 s, 2 s of delay, 5 s
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newFakeClock()
			flags := []string{"--exit-after", "5s"}
			if tt.delay > 0 {
				flags = append(flags, "--initialize-delay", tt.delay.String())
			}
			s := startSessionWith(t, sessionConfig{clock: clock, flags: flags})
			// The probe is up and answering before the clock moves.
			replyResult(t, s.call("ping", ""))
			clock.Advance(3 * time.Second)
			s.send(initializeRequest(100))
			if tt.delay > 0 {
				clock.waitArmed(t, tt.delay)
				clock.waitArmed(t, delayHeartbeatInterval)
				clock.Advance(tt.delay)
			}
			if reply := s.recv(); replyID(t, reply) != 100 {
				t.Fatalf("reply = %v, want the one to initialize", reply)
			}
			// A delay heartbeat due at the same time may have started one
			// more heartbeat timer first.
			clock.waitArmedIgnoring(t, 5*time.Second, delayHeartbeatInterval)
			// One second before the end, the probe still answers.
			clock.Advance(4 * time.Second)
			replyResult(t, s.call("ping", ""))
			clock.Advance(time.Second)
			if code := s.wait(); code != defaultExitCode {
				t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
			}
			if exit := lastExit(t, s.events()); exit.Reason != "self: exit-after" || exit.UptimeMS != tt.wantUptime {
				t.Errorf("exit record = %+v, want uptime_ms %d", exit, tt.wantUptime)
			}
		})
	}
}

// TestInitializeDelayHeartbeats: while the reply is held back, a heartbeat
// is written every second, so that a SIGKILL during the delay can be dated.
func TestInitializeDelayHeartbeats(t *testing.T) {
	clock := newFakeClock()
	s := startSessionWith(t, sessionConfig{clock: clock, flags: []string{"--initialize-delay", "10s"}})
	s.send(initializeRequest(1))
	clock.waitArmed(t, 10*time.Second)
	clock.waitArmed(t, delayHeartbeatInterval)
	for i := 1; i <= 3; i++ {
		clock.Advance(delayHeartbeatInterval)
		clock.waitArmed(t, delayHeartbeatInterval)
	}
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	events := s.events()
	var since []int64
	for _, e := range eventsOf(events, eventDelayHeartbeat) {
		since = append(since, e.Delay.SinceRequestMS)
	}
	if want := []int64{1000, 2000, 3000}; !slices.Equal(since, want) {
		t.Errorf("delay heartbeats at %v ms, want %v", since, want)
	}
	if got := events[0].Start.Options.DelayHeartbeatIntervalMS; got != 1000 {
		t.Errorf("options.delay_heartbeat_interval_ms = %d", got)
	}
}

// TestSummaryDelayKilled reads a run that the host killed while the reply
// to "initialize" was held back: the last record and the heartbeat bound
// the time of the kill.
func TestSummaryDelayKilled(t *testing.T) {
	at := func(ms int) string {
		return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC).Add(time.Duration(ms) * time.Millisecond).Format(time.RFC3339Nano)
	}
	events := []event{
		{Run: "1@t", Seq: 1, Time: at(0), Event: eventStart, Start: &startInfo{Options: optionsInfo{InitializeDelayMS: 150000, DelayHeartbeatIntervalMS: 1000}}},
		{Run: "1@t", Seq: 2, Time: at(100), Event: eventRecv, Message: &messageInfo{Kind: kindRequest, ID: json.RawMessage("1"), Method: methodInitialize, ProtocolVersion: "2025-11-25"}},
		{Run: "1@t", Seq: 3, Time: at(1100), Event: eventDelayHeartbeat, Delay: &delayHeartbeatInfo{N: 1, SinceRequestMS: 1000}},
		{Run: "1@t", Seq: 4, Time: at(2100), Event: eventDelayHeartbeat, Delay: &delayHeartbeatInfo{N: 2, SinceRequestMS: 2000}},
		{Run: "1@t", Seq: 5, Time: at(2600), Event: eventRecv, Message: &messageInfo{Kind: kindNotification, Method: "notifications/cancelled"}},
	}
	var out strings.Builder
	if err := writeSummary(&out, events); err != nil {
		t.Fatal(err)
	}
	requireContains(t, strings.Join(strings.Fields(out.String()), " "),
		"initialize: requested 2025-11-25, not answered, and no exit record: killed between +2500 ms and +3000 ms after the request",
		"during the delay: notifications/cancelled at +2500 ms",
		"exit: (no exit record")
}

// TestChildKilledDuringDelay kills a real process while it holds back the
// reply: the summary dates the kill from the heartbeats.
func TestChildKilledDuringDelay(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry}, "--initialize-delay", "60s")
	request := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` + fmt.Sprintf(initializeParams, "2025-11-25") + "}\n"
	if _, err := io.WriteString(c.stdin, request); err != nil {
		t.Fatal(err)
	}
	c.stderr.waitFor(t, "recording to") // the log exists from here on
	waitForLog(t, c.logPath, func(events []event) bool { return len(eventsOf(events, eventDelayHeartbeat)) > 0 })
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(); code != -1 {
		t.Fatalf("exit code = %d, want -1 (killed by a signal)", code)
	}
	requireContains(t, summaryOf(t, c.logPath), "not answered, and no exit record: killed between +", "exit: (no exit record")
}

// TestExitOnToolCall answers a call of the probe's tool with a relay-style
// error, then ends with the given exit code. Nothing of the request reaches
// the error, the log or stderr.
func TestExitOnToolCall(t *testing.T) {
	s := startSessionWith(t, sessionConfig{flags: []string{"--exit-on-tool-call", "--exit-code", "2"}})
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	// Another tool name does not end the run.
	if code, _, _ := replyError(t, s.call("tools/call", `{"name":"no_such_tool"}`)); code != codeInvalidParams {
		t.Errorf("unknown tool: code = %d", code)
	}
	reply := s.call("tools/call", `{"name":"probe_ping","arguments":{"note":"`+dummySecret+`ARG"},"_meta":{"progressToken":"`+dummySecret+`META"}}`)
	code, message, data := replyError(t, reply)
	if code != codeInternalError || message != selfExitErrorText {
		t.Errorf("error = %d %q", code, message)
	}
	encodedData, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if string(encodedData) != `{"reason":"hub_unavailable","source":"mcp-host-probe"}` {
		t.Errorf("error data = %s", encodedData)
	}
	if exit := s.wait(); exit != 2 {
		t.Fatalf("exit code = %d, want 2; stderr: %s", exit, s.stderr)
	}

	encodedReply, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"reply": string(encodedReply), "log": string(log), "stderr": s.stderr.String()} {
		if strings.Contains(text, dummySecret) {
			t.Errorf("the %s contains a fake secret:\n%s", what, text)
		}
	}
	events := s.events()
	var kinds []string
	for _, e := range events[len(events)-4:] {
		kinds = append(kinds, e.Event)
	}
	// The decision is recorded before the reply.
	if want := []string{eventRecv, eventSelfExit, eventSend, eventExit}; !slices.Equal(kinds, want) {
		t.Errorf("last events = %v, want %v", kinds, want)
	}
	exit := lastExit(t, events)
	if exit.Reason != "self: exit-on-tool-call" {
		t.Errorf("exit record = %+v", exit)
	}
	requireExitCode(t, exit, 2)
}

// TestExitMax checks the bound on the chain of restarts: with --exit-max 2,
// the third and later runs with the same label no longer end on their own,
// and the self exits of another label do not count.
func TestExitMax(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	runOne := func(label string) (code int, endedOnOwn bool) {
		t.Helper()
		s := startSessionWith(t, sessionConfig{logPath: logPath, flags: []string{"--exit-on-tool-call", "--exit-max", "2", "--label", label}})
		replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
		reply := s.call("tools/call", `{"name":"probe_ping","arguments":{}}`)
		if _, isError := reply["error"]; isError {
			return s.wait(), true
		}
		return s.close(), false
	}
	if code, ended := runOne("other"); code != 3 || !ended {
		t.Fatalf("run of another label: code = %d, ended on its own = %v", code, ended)
	}
	want := []struct {
		code  int
		ended bool
	}{{3, true}, {3, true}, {0, false}, {0, false}}
	for i, w := range want {
		if code, ended := runOne("chain"); code != w.code || ended != w.ended {
			t.Fatalf("run %d: code = %d, ended on its own = %v; want %d, %v", i+1, code, ended, w.code, w.ended)
		}
	}

	var states []string
	for _, e := range eventsOf(readLog(t, logPath), eventStart) {
		if e.Label == "chain" {
			states = append(states, fmt.Sprintf("%v/%d", e.Start.SelfExit.Armed, e.Start.SelfExit.Before))
		}
	}
	if wantStates := []string{"true/0", "true/1", "false/2", "false/2"}; !slices.Equal(states, wantStates) {
		t.Errorf("start.self_exit (armed/before) of the chain = %v, want %v", states, wantStates)
	}
	summary := summaryOf(t, logPath)
	requireContains(t, summary,
		"self exit: disarmed: the log held 2 self exits with this label (--exit-max 2)",
		"ms before this start (self: exit-on-tool-call, exit code 3)",
		"ms before this start (stdin_eof, exit code 0)")
}

func TestCountSelfExits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.jsonl")
	lines := []string{
		`{"event":"self_exit","label":"a"}`,
		`{"event":"self_exit","label":"b"}`,
		`not a record`,
		`{"event":"exit","label":"a","exit":{"reason":"self: exit-after"}}`,
		`{"event":"self_exit","label":"a"}`,
		`{"event":"self_exit"}`,
		`{"event":"self_exit","label":"a"}`, // the last line has no newline
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	for label, want := range map[string]int{"a": 3, "b": 1, "": 1, "c": 0} {
		if got, err := countSelfExits(path, label); err != nil || got != want {
			t.Errorf("countSelfExits(%q) = %d, %v; want %d", label, got, err, want)
		}
	}
}

// TestSelfExitDisarmedWhenLogUnreadable: without a count, the run must not
// end on its own.
func TestSelfExitDisarmedWhenLogUnreadable(t *testing.T) {
	var stderr bytes.Buffer
	s := &server{
		p:    &process{stderr: &stderr},
		opts: &serveOptions{logPath: filepath.Join(t.TempDir(), "missing.jsonl"), exitOnToolCall: true, exitMax: 3},
	}
	s.decideSelfExit()
	if s.selfExit == nil || s.selfExit.Armed || !strings.Contains(s.selfExit.Problem, "cannot count the earlier self exits") {
		t.Errorf("self exit = %+v", s.selfExit)
	}
	if !strings.Contains(stderr.String(), "will not end on its own") {
		t.Errorf("stderr = %q", &stderr)
	}
}

// TestLingerAfterStdinEOF keeps the probe alive after stdin ends (C7): later
// signals are recorded, not obeyed, heartbeats are written, and the run ends
// when the time is over.
func TestLingerAfterStdinEOF(t *testing.T) {
	clock := newFakeClock()
	signals := make(chan os.Signal)
	s := startSessionWith(t, sessionConfig{clock: clock, signals: signals, flags: []string{"--linger", "2s"}})
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	_ = s.stdin.Close()
	clock.waitArmed(t, 2*time.Second)
	clock.waitArmed(t, heartbeatInterval)
	// The record of a signal takes its time after the signal is taken, so
	// the test waits for it before it moves the clock.
	afterStopRecords := func(n int) func([]event) bool {
		return func(events []event) bool { return len(eventsOf(events, eventAfterStop)) == n }
	}
	signals <- syscall.SIGTERM
	waitForLog(t, s.logPath, afterStopRecords(1))
	clock.Advance(heartbeatInterval)
	clock.waitArmed(t, heartbeatInterval)
	signals <- syscall.SIGINT
	waitForLog(t, s.logPath, afterStopRecords(2))
	clock.Advance(heartbeatInterval)
	clock.waitArmed(t, heartbeatInterval)
	clock.Advance(1500 * time.Millisecond)
	if code := s.wait(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}

	events := s.events()
	stops := eventsOf(events, eventStop)
	if len(stops) != 1 || stops[0].Stop.Reason != "stdin_eof" {
		t.Fatalf("stop records = %+v", stops)
	}
	var after []string
	for _, e := range eventsOf(events, eventAfterStop) {
		after = append(after, fmt.Sprintf("%s@%d", e.AfterStop.What, e.AfterStop.AfterStopMS))
	}
	if want := []string{"signal: terminated@0", "signal: interrupt@250"}; !slices.Equal(after, want) {
		t.Errorf("after_stop records = %v, want %v", after, want)
	}
	if beats := eventsOf(events, eventHeartbeat); len(beats) < 2 || beats[0].AfterStop.N != 1 || beats[0].AfterStop.AfterStopMS != 250 {
		t.Errorf("heartbeats = %+v", beats)
	}
	exit := lastExit(t, events)
	if exit.Reason != "stdin_eof" || exit.LingeredMS == nil || *exit.LingeredMS != 2000 {
		t.Errorf("exit record = %+v", exit)
	}
	requireExitCode(t, exit, exitOK)
	if got := len(sent(events)); got != 1 {
		t.Errorf("recorded %d replies, want only the initialize reply", got)
	}
	if opts := events[0].Start.Options; opts.LingerMS != 2000 || opts.HeartbeatIntervalMS != 250 {
		t.Errorf("options = %+v", opts)
	}
	requireContains(t, summaryOf(t, s.logPath),
		"stop: stdin_eof after 0 ms; the probe lingered",
		"after the stop: signal: terminated at +0 ms, signal: interrupt at +250 ms",
		"heartbeats: ",
		"exit: stdin_eof after 2000 ms, exit code 0, after lingering 2000 ms")
}

// TestLingerAfterSignal starts the linger with a signal. A line and the end
// of stdin that arrive afterwards are recorded the way any line is, by
// names only; the line is not answered, and no value of it reaches the log,
// the summary or stderr.
func TestLingerAfterSignal(t *testing.T) {
	clock := newFakeClock()
	signals := make(chan os.Signal)
	s := startSessionWith(t, sessionConfig{clock: clock, signals: signals, flags: []string{"--linger", "2s"}})
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	signals <- syscall.SIGHUP
	clock.waitArmed(t, 2*time.Second)
	clock.waitArmed(t, heartbeatInterval)
	s.send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_ping","arguments":{"note":"` + dummySecret + `LINGER"},"_meta":{"progressToken":"` + dummySecret + `META"}}}`)
	s.send(`not json ` + dummySecret + `RAW`)
	_ = s.stdin.Close()
	// The probe writes nothing to stdout here, so the test waits for the
	// records before it lets the time run out.
	waitForLog(t, s.logPath, func(events []event) bool {
		for _, e := range eventsOf(events, eventAfterStop) {
			if e.AfterStop.What == "stdin_eof" {
				return true
			}
		}
		return false
	})
	clock.Advance(2 * time.Second)
	if code := s.wait(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	events := s.events()
	in := received(events)
	if got := methodsOf(in); !slices.Equal(got, []string{"initialize", "tools/call", ""}) {
		t.Errorf("recorded methods = %v", got)
	}
	if call := in[1]; call.ToolName != toolName || !slices.Equal(call.ArgumentKeys, []string{"note"}) || !slices.Equal(call.MetaKeys, []string{"progressToken"}) {
		t.Errorf("tools/call during the linger recorded as %+v", call)
	}
	if got := len(sent(events)); got != 1 {
		t.Errorf("recorded %d replies, want only the initialize reply", got)
	}
	log, err := os.ReadFile(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"log": string(log), "summary": summaryOf(t, s.logPath), "stderr": s.stderr.String()} {
		if strings.Contains(text, dummySecret) {
			t.Errorf("the %s contains a fake secret:\n%s", what, text)
		}
	}
	exit := lastExit(t, events)
	if exit.Reason != "signal: hangup" || exit.LingeredMS == nil || *exit.LingeredMS != 2000 {
		t.Errorf("exit record = %+v", exit)
	}
	if !strings.Contains(s.stderr.String(), "stopped (signal: hangup); lingering for 2s") {
		t.Errorf("stderr = %q", s.stderr)
	}
}

// waitForLog re-reads the log until done reports true. It is for the few
// places where the probe gives no other sign of progress.
func waitForLog(t *testing.T, path string, done func([]event) bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for !done(readLog(t, path)) {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("the log never reached the expected state")
		}
	}
}

// TestLingerHeartbeatsBounded runs the longest linger: the heartbeats stop
// at maxHeartbeats, and the run ends at the bound.
func TestLingerHeartbeatsBounded(t *testing.T) {
	clock := newFakeClock()
	s := startSessionWith(t, sessionConfig{clock: clock, flags: []string{"--linger", "60s"}})
	_ = s.stdin.Close()
	clock.waitArmed(t, maxLinger)
	clock.waitArmed(t, heartbeatInterval)
	for i := 1; i < maxHeartbeats; i++ {
		clock.Advance(heartbeatInterval)
		clock.waitArmed(t, heartbeatInterval)
	}
	clock.Advance(heartbeatInterval)
	if code := s.wait(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	clock.requireNoTimer(t)
	events := s.events()
	if beats := len(eventsOf(events, eventHeartbeat)); beats < maxHeartbeats-1 || beats > maxHeartbeats {
		t.Errorf("heartbeats = %d, want %d or %d", beats, maxHeartbeats-1, maxHeartbeats)
	}
	if exit := lastExit(t, events); exit.LingeredMS == nil || *exit.LingeredMS != maxLinger.Milliseconds() {
		t.Errorf("exit record = %+v", exit)
	}
}

// TestNoValuesRecordedWithTimingFlags repeats TestNoValuesRecorded with the
// timing flags: held messages, the self exit and the summary must not repeat
// a value either.
func TestNoValuesRecordedWithTimingFlags(t *testing.T) {
	clock := newFakeClock()
	s := startSessionWith(t, sessionConfig{
		clock: clock,
		environ: []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + t.TempDir(),
			"GITHUB_TOKEN=" + dummySecret + "ENV1",
			"XDG_DATA_HOME=" + dummySecret + "ENV2",
		},
		flags: []string{"--initialize-delay", "1s", "--exit-on-tool-call", "--label", "secrets"},
	})
	s.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test-host","version":"1"},"extra":"` + dummySecret + `PARAM"}}`)
	clock.waitArmed(t, time.Second)
	s.send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_ping","arguments":{"note":"` + dummySecret + `ARG"}}}`)
	s.send(`{"jsonrpc":"2.0","id":4,"method":"ping"}`) // held, and never answered: the run ends first
	s.send(`{"jsonrpc":"2.0","id":3,"method":"server/discover","params":{"value":"` + dummySecret + `DISCOVER"}}`)
	var stdout []string
	keep := func(reply map[string]any) {
		encoded, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		stdout = append(stdout, string(encoded))
	}
	keep(s.recv()) // server/discover
	clock.Advance(time.Second)
	keep(s.recv()) // initialize
	keep(s.recv()) // the error that ends the run
	if code := s.wait(); code != defaultExitCode {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	log, err := os.ReadFile(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	summary := summaryOf(t, s.logPath)
	for what, text := range map[string]string{"log": string(log), "stdout": strings.Join(stdout, "\n"), "stderr": s.stderr.String(), "summary": summary} {
		if strings.Contains(text, dummySecret) {
			t.Errorf("the %s contains a fake secret:\n%s", what, text)
		}
	}
	requireContains(t, summary, "exit: self: exit-on-tool-call after 1000 ms, exit code 3")
	if exit := lastExit(t, s.events()); exit.HeldUnanswered != 1 {
		t.Errorf("exit record = %+v, want the held ping counted as unanswered", exit)
	}
}

// TestSummaryEnvValues prints HOME, TMPDIR and XDG_* from the allowlisted
// values only (C6). The log is made by hand, so that it can hold values
// under other names, the way --record-env can.
func TestSummaryEnvValues(t *testing.T) {
	for _, name := range summaryEnvNames {
		if !slices.Contains(envValueAllowlist, name) {
			t.Errorf("summaryEnvNames has %q, which is not in envValueAllowlist", name)
		}
	}
	events := []event{{
		Run: "1@t", Seq: 1, Event: eventStart,
		Start: &startInfo{
			Env: map[string]string{
				"HOME":            "/Users/someone",
				"TMPDIR":          "/var/folders/xy/T/",
				"XDG_CONFIG_HOME": "/Users/someone/.config",
				// Recorded through --record-env in a real log; never in the summary.
				"XDG_DATA_HOME":  dummySecret + "XDG",
				"SOME_DIRECTORY": dummySecret + "DIR",
			},
			EnvNames: []string{"HOME", "SOME_DIRECTORY", "TMPDIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME"},
		},
	}}
	var out strings.Builder
	if err := writeSummary(&out, events); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(out.String()), " ")
	requireContains(t, got,
		"env HOME: /Users/someone",
		"env TMPDIR: /var/folders/xy/T/",
		"env XDG_STATE_HOME: (not passed)",
		"env XDG_CONFIG_HOME: /Users/someone/.config",
		"env XDG_RUNTIME_DIR: (not passed)",
		"env CLAUDE_PROJECT_DIR: (not passed)")
	if strings.Contains(got, dummySecret) {
		t.Errorf("the summary prints a value outside the allowlist:\n%s", out.String())
	}
}

// TestSummaryPreviousRun relates each run to the previous one with the same
// label: the gap, and how that run ended. The line does not call it a
// restart: the previous run may belong to another session.
func TestSummaryPreviousRun(t *testing.T) {
	at := func(ms int) string {
		return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC).Add(time.Duration(ms) * time.Millisecond).Format(time.RFC3339Nano)
	}
	code3 := 3
	events := []event{
		{Run: "1@a", Label: "L", Seq: 1, Time: at(0), Event: eventStart, Start: &startInfo{}},
		{Run: "1@a", Label: "L", Seq: 2, Time: at(1000), Event: eventExit, Exit: &exitInfo{Reason: "self: exit-after", UptimeMS: 1000, ExitCode: &code3}},
		{Run: "2@b", Label: "L", Seq: 1, Time: at(1500), Event: eventStart, Start: &startInfo{}},
		{Run: "3@c", Label: "other", Seq: 1, Time: at(1600), Event: eventStart, Start: &startInfo{}},
		{Run: "2@b", Label: "L", Seq: 2, Time: at(2000), Event: eventRecv, Message: &messageInfo{Kind: kindRequest, Method: "ping"}},
		{Run: "4@d", Label: "L", Seq: 1, Time: at(2200), Event: eventStart, Start: &startInfo{}},
		{Run: "5@e", Label: "L", Seq: 1, Time: at(2100), Event: eventStart, Start: &startInfo{}},
	}
	var out strings.Builder
	if err := writeSummary(&out, events); err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(strings.TrimSpace(out.String()), "\n\n")
	if len(blocks) != 5 {
		t.Fatalf("summary has %d blocks, want 5:\n%s", len(blocks), out.String())
	}
	for i, block := range blocks {
		blocks[i] = strings.Join(strings.Fields(block), " ")
	}
	if strings.Contains(blocks[0], "previous run:") || strings.Contains(blocks[2], "previous run:") {
		t.Errorf("a first run of its label has a previous-run line:\n%s", out.String())
	}
	if strings.Contains(out.String(), "restart") {
		t.Errorf("the summary calls a run a restart:\n%s", out.String())
	}
	requireContains(t, blocks[0], "exit: self: exit-after after 1000 ms, exit code 3")
	requireContains(t, blocks[1], "previous run: same label, ended 500 ms before this start (self: exit-after, exit code 3)")
	requireContains(t, blocks[3], "previous run: same label, no exit record; its last record is 200 ms before this start")
	requireContains(t, blocks[4], "previous run: same label, still running when this run started (its last record is 100 ms after this start)")
}

// TestSummaryLingerKilled reads a run that the host killed while it
// lingered: the heartbeats bound the time of the kill.
func TestSummaryLingerKilled(t *testing.T) {
	events := []event{
		{Run: "1@t", Seq: 1, Event: eventStart, Start: &startInfo{Options: optionsInfo{LingerMS: 60000, HeartbeatIntervalMS: 250}}},
		{Run: "1@t", Seq: 2, Event: eventStop, Stop: &exitInfo{Reason: "stdin_eof", UptimeMS: 5000}},
		{Run: "1@t", Seq: 3, Event: eventHeartbeat, AfterStop: &afterStopInfo{N: 1, AfterStopMS: 250}},
		{Run: "1@t", Seq: 4, Event: eventHeartbeat, AfterStop: &afterStopInfo{N: 2, AfterStopMS: 500}},
		{Run: "1@t", Seq: 5, Event: eventAfterStop, AfterStop: &afterStopInfo{What: "signal: terminated", AfterStopMS: 600}},
		{Run: "1@t", Seq: 6, Event: eventHeartbeat, AfterStop: &afterStopInfo{N: 3, AfterStopMS: 750}},
	}
	var out strings.Builder
	if err := writeSummary(&out, events); err != nil {
		t.Fatal(err)
	}
	requireContains(t, strings.Join(strings.Fields(out.String()), " "),
		"stop: stdin_eof after 5000 ms; the probe lingered",
		"after the stop: signal: terminated at +600 ms",
		"heartbeats: 3, the last at +750 ms (every 250 ms)",
		"killed: between +750 ms and +1000 ms after the stop",
		"exit: (no exit record")
}

// TestChildExitOnToolCallChain runs the chain of restarts with real
// processes sharing one log: the exit codes come from Wait, and the third
// process no longer ends on its own (--exit-max 2).
func TestChildExitOnToolCallChain(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	// The probe exits with 0 at the end: GORACE turns off its sleep at exit
	// under the race detector (raceexit).
	env := []string{"PATH=/usr/bin:/bin", raceexit.Entry}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_ping","arguments":{"note":"` + dummySecret + `CHILD"}}}` + "\n"
	for i, wantCode := range []int{3, 3, 0} {
		c := startChildWithLog(t, t.TempDir(), env, logPath, "--exit-on-tool-call", "--exit-max", "2", "--label", "chain")
		c.initialize()
		if _, err := io.WriteString(c.stdin, call); err != nil {
			t.Fatal(err)
		}
		line, err := c.stdout.ReadString('\n')
		if err != nil {
			t.Fatalf("run %d: no reply: %v; stderr: %s", i+1, err, c.stderr)
		}
		if strings.Contains(line, dummySecret) {
			t.Errorf("run %d: the reply repeats the arguments: %s", i+1, line)
		}
		isError := strings.Contains(line, `"error"`)
		if isError != (wantCode != 0) {
			t.Fatalf("run %d: reply = %s", i+1, line)
		}
		if !isError {
			if err := c.stdin.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if code := c.wait(); code != wantCode {
			t.Fatalf("run %d: exit code = %d, want %d; stderr: %s", i+1, code, wantCode, c.stderr)
		}
	}
	var codes []string
	for _, e := range eventsOf(readLog(t, logPath), eventExit) {
		codes = append(codes, fmt.Sprintf("%s/%d", e.Exit.Reason, *e.Exit.ExitCode))
	}
	if want := []string{"self: exit-on-tool-call/3", "self: exit-on-tool-call/3", "stdin_eof/0"}; !slices.Equal(codes, want) {
		t.Errorf("exit records = %v, want %v", codes, want)
	}
}

// TestChildExitAfter ends a real process on its own after a short time.
func TestChildExitAfter(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry}, "--exit-after", "100ms")
	c.initialize()
	if code := c.wait(); code != defaultExitCode {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, defaultExitCode, c.stderr)
	}
	if exit := lastExit(t, readLog(t, c.logPath)); exit.Reason != "self: exit-after" {
		t.Errorf("exit record = %+v", exit)
	}
}

// TestChildLinger lingers a real process after stdin ends: it records a
// later SIGTERM, writes heartbeats, and ends by itself when the time is over.
func TestChildLinger(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry}, "--linger", "1s")
	c.initialize()
	if err := c.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	c.stderr.waitFor(t, "lingering for 1s")
	if err := c.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	// Nothing reaches stdout after the initialize reply. It is read to its
	// end before Wait, which closes the pipe.
	rest := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(c.stdout)
		rest <- string(data)
	}()
	select {
	case got := <-rest:
		if got != "" {
			t.Errorf("stdout after the initialize reply = %q, want nothing", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("stdout did not end; stderr: %s", c.stderr)
	}
	if code := c.wait(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, c.stderr)
	}
	events := readLog(t, c.logPath)
	after := eventsOf(events, eventAfterStop)
	if len(after) != 1 || after[0].AfterStop.What != "signal: terminated" {
		t.Errorf("after_stop records = %+v", after)
	}
	// Only a lower bound: a slow machine writes fewer heartbeats.
	if beats := eventsOf(events, eventHeartbeat); len(beats) < 1 {
		t.Errorf("no heartbeat in 1s of lingering")
	}
	exit := lastExit(t, events)
	if exit.Reason != "stdin_eof" || exit.LingeredMS == nil || *exit.LingeredMS < 1000 {
		t.Errorf("exit record = %+v", exit)
	}
}

// TestChildKilledWhileLingering kills a lingering process: there is no exit
// record, and the summary bounds the time of the kill.
func TestChildKilledWhileLingering(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry}, "--linger", "60s")
	c.initialize()
	if err := c.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	c.stderr.waitFor(t, "lingering for 1m0s")
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(); code != -1 {
		t.Fatalf("exit code = %d, want -1 (killed by a signal)", code)
	}
	requireContains(t, summaryOf(t, c.logPath), "stop: stdin_eof after ", "killed: between +", "exit: (no exit record")
}
