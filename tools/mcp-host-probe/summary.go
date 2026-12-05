package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// summary prints one block per recorded process. This is the one mode whose
// purpose is to print, so it writes to stdout.
func summary(p *process, args []string) int {
	if len(args) != 1 {
		fmt.Fprintf(p.stderr, "mcp-host-probe: summary takes exactly one log file\n\n%s", usage)
		return exitUsage
	}
	file, err := os.Open(args[0])
	if err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	events, err := readEvents(file)
	_ = file.Close()
	if err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %s: %v\n", args[0], err)
		return exitFailure
	}
	if len(events) == 0 {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %s has no records: the host did not start the probe with this log\n", args[0])
		return exitFailure
	}
	if err := writeSummary(p.stdout, events); err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	return exitOK
}

// runBounds is what the block of a later run needs to know about an earlier
// one: when it started and how it ended.
type runBounds struct {
	label string
	first time.Time // time of the first record; zero when unknown
	last  time.Time // time of the last record; zero when unknown
	exit  *exitInfo // nil when there is no exit record
}

// writeSummary groups the events by run, in order of first appearance.
func writeSummary(w io.Writer, events []event) error {
	var order []string
	runs := map[string][]event{}
	for _, e := range events {
		if _, seen := runs[e.Run]; !seen {
			order = append(order, e.Run)
		}
		runs[e.Run] = append(runs[e.Run], e)
	}
	var out strings.Builder
	var earlier []runBounds
	for i, run := range order {
		if i > 0 {
			out.WriteString("\n")
		}
		runEvents := runs[run]
		sort.SliceStable(runEvents, func(i, j int) bool { return runEvents[i].Seq < runEvents[j].Seq })
		summarizeRun(&out, run, runEvents, earlier)
		earlier = append(earlier, boundsOf(runEvents))
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func boundsOf(events []event) runBounds {
	b := runBounds{label: events[0].Label, first: eventTime(events[0]), last: eventTime(events[len(events)-1])}
	for _, e := range events {
		if e.Event == eventExit && e.Exit != nil {
			b.exit = e.Exit
		}
	}
	return b
}

// eventTime parses the time of a record; zero when it is missing or broken.
func eventTime(e event) time.Time {
	t, err := time.Parse(time.RFC3339Nano, e.Time)
	if err != nil {
		return time.Time{}
	}
	return t
}

// summarizeRun writes the block of one process. events are sorted by Seq.
// earlier describes the runs before it in the log.
func summarizeRun(out *strings.Builder, run string, events []event, earlier []runBounds) {
	field := func(name, format string, a ...any) {
		fmt.Fprintf(out, "  %-22s %s\n", name+":", fmt.Sprintf(format, a...))
	}

	fmt.Fprintf(out, "run %s\n", run)
	if label := events[0].Label; label != "" {
		field("label", "%s", label)
	}
	if text := describePreviousRun(events, earlier); text != "" {
		field("previous run", "%s", text)
	}
	start := firstStart(events)
	if start != nil && start.SelfExit != nil {
		field("self exit", "%s", describeSelfExit(start))
	}

	var received []*messageInfo
	for _, e := range events {
		if e.Event == eventRecv && e.Message != nil {
			received = append(received, e.Message)
		}
	}

	client := "(not sent)"
	for _, m := range received {
		if len(m.ClientInfo) > 0 {
			client = describeClient(m.ClientInfo)
			break
		}
	}
	field("client", "%s", client)

	if len(received) == 0 {
		field("first message", "(none: the host started the probe but sent nothing)")
	} else {
		field("first message", "%s", describeMessage(received[0]))
	}

	// The record that says how the host stopped the run: the stop record of
	// a lingering run, otherwise the exit record.
	var stop *exitInfo
	for _, e := range events {
		if e.Event == eventStop && e.Stop != nil {
			stop = e.Stop
		}
		if e.Event == eventExit && e.Exit != nil && stop == nil {
			stop = e.Exit
		}
	}

	// What followed each "server/discover" and each "initialize". The lines are
	// keyed on the received message: when the host kills the probe right
	// after reading a reply, the record of that reply may be missing.
	seenInitialize := false
	for i, e := range events {
		if e.Event != eventRecv || e.Message == nil {
			continue
		}
		reply := replyTo(e.Message, events[i+1:])
		var next *messageInfo
		for _, later := range events[i+1:] {
			if later.Event == eventRecv && later.Message != nil {
				next = later.Message
				break
			}
		}
		switch e.Message.Method {
		case methodDiscover:
			answer := "the reply was not recorded"
			if reply != nil && reply.ErrorCode != nil {
				answer = fmt.Sprintf("answered with error %d", *reply.ErrorCode)
			}
			following := "nothing (no further message in this run)"
			if next != nil {
				following = describeMessage(next)
			}
			field("server/discover", "%s; next: %s", answer, following)
		case methodInitialize:
			// Only the first "initialize" of a run is delayed.
			delayed := start != nil && start.Options.InitializeDelayMS > 0 && !seenInitialize
			seenInitialize = true
			answer := "the reply was not recorded"
			switch {
			case reply != nil:
				answer = "answered " + orNone(reply.ProtocolVersion)
				if reply.HeldMS != nil {
					answer += fmt.Sprintf(" after %d ms (--initialize-delay)", *reply.HeldMS)
				}
			case stop != nil && stop.InitializePendingMS != nil:
				answer = fmt.Sprintf("not answered: the host stopped the probe (%s) after waiting %d ms", stop.Reason, *stop.InitializePendingMS)
			case delayed && stop == nil:
				answer = "not answered, and no exit record: " + describeDelayKill(start, e, events[i+1:])
			}
			field("initialize", "requested %s, %s", orNone(e.Message.ProtocolVersion), answer)
			if delayed {
				field("during the delay", "%s", describeDuringDelay(e, events[i+1:]))
			}
		}
	}

	if len(received) > 0 {
		var methods []string
		for _, m := range received {
			name := m.Method
			if name == "" {
				name = "(" + m.Kind + ")"
			}
			methods = append(methods, name)
		}
		field("messages", "%s", strings.Join(methods, ", "))
	}

	if start != nil {
		if start.CwdError != "" {
			field("cwd", "(error: %s)", start.CwdError)
		} else {
			field("cwd", "%s", start.Cwd)
		}
		field("repo root from cwd", "%s", orNone(start.RepoRootFromCwd))
		field("PATH", "%s", orNone(start.Env["PATH"]))
		names := make([]string, 0, len(start.Lookup))
		for name := range start.Lookup {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			found := start.Lookup[name]
			text := orNone(found.Path)
			if found.WithSupplement != found.Path {
				text += fmt.Sprintf(" (with the README §5.1 directories appended: %s)", orNone(found.WithSupplement))
			}
			field("lookup "+name, "%s", text)
		}
		field("stdio", "stdin %s, stdout %s, stderr %s", start.Stdio["stdin"], start.Stdio["stdout"], start.Stdio["stderr"])
		field("env values", "%s", strings.Join(sortedMapKeys(start.Env), ", "))
		field("env names", "%s", strings.Join(start.EnvNames, ", "))
		// Only the names of summaryEnvNames are looked up, all of them in
		// envValueAllowlist: no value recorded through --record-env is printed.
		for _, name := range summaryEnvNames {
			value, ok := start.Env[name]
			if !ok {
				value = "(not passed)"
			}
			field("env "+name, "%s", value)
		}
	} else {
		field("start", "(no start record)")
	}

	describeLinger(field, events)

	exit := "(no exit record: the process was killed without a catchable signal, or is still running)"
	for _, e := range events {
		if e.Event == eventExit && e.Exit != nil {
			exit = fmt.Sprintf("%s after %d ms", e.Exit.Reason, e.Exit.UptimeMS)
			if e.Exit.ExitCode != nil {
				exit += fmt.Sprintf(", exit code %d", *e.Exit.ExitCode)
			}
			if e.Exit.LingeredMS != nil {
				exit += fmt.Sprintf(", after lingering %d ms", *e.Exit.LingeredMS)
			}
		}
	}
	field("exit", "%s", exit)
}

// replyTo returns the recorded reply to a request among the later events: the
// first reply with the same id and method. It is nil for notifications and
// when no such reply was recorded.
func replyTo(request *messageInfo, later []event) *replyInfo {
	if request.Kind != kindRequest || len(request.ID) == 0 {
		return nil
	}
	for _, e := range later {
		if e.Event == eventSend && e.Reply != nil && e.Reply.Method == request.Method && bytes.Equal(e.Reply.ID, request.ID) {
			return e.Reply
		}
	}
	return nil
}

// maxListedDuringDelay bounds the messages listed on the "during the delay"
// line.
const maxListedDuringDelay = 10

// describeDuringDelay lists the messages that arrived while the reply to the
// delayed "initialize" request was held back, with their times since the
// request. A host that gives up without stopping the probe shows here, for
// example with "notifications/cancelled". Only names are listed, as
// elsewhere in the summary.
func describeDuringDelay(request event, later []event) string {
	requested := eventTime(request)
	var listed []string
	more := 0
	for _, e := range later {
		if e.Event == eventSend && e.Reply != nil && e.Reply.Method == methodInitialize && bytes.Equal(e.Reply.ID, request.Message.ID) {
			break
		}
		if e.Event != eventRecv || e.Message == nil {
			continue
		}
		if len(listed) == maxListedDuringDelay {
			more++
			continue
		}
		name := e.Message.Method
		if name == "" {
			name = "(" + e.Message.Kind + ")"
		}
		if at := eventTime(e); !requested.IsZero() && !at.IsZero() {
			name += fmt.Sprintf(" at +%d ms", at.Sub(requested).Milliseconds())
		}
		listed = append(listed, name)
	}
	if len(listed) == 0 {
		return "no message arrived"
	}
	text := strings.Join(listed, ", ")
	if more > 0 {
		text += fmt.Sprintf(", and %d more", more)
	}
	return text
}

// describeDelayKill bounds the end of a run that left no exit record while
// the reply to "initialize" was held back: after its last record, and
// before the heartbeat that would have followed the last one.
func describeDelayKill(start *startInfo, request event, later []event) string {
	interval := delayHeartbeatInterval.Milliseconds()
	if start.Options.DelayHeartbeatIntervalMS > 0 {
		interval = start.Options.DelayHeartbeatIntervalMS
	}
	var lastBeat int64
	for _, e := range later {
		if e.Event == eventDelayHeartbeat && e.Delay != nil {
			lastBeat = e.Delay.SinceRequestMS
		}
	}
	lower := lastBeat
	if len(later) > 0 {
		if requested, last := eventTime(request), eventTime(later[len(later)-1]); !requested.IsZero() && !last.IsZero() {
			lower = max(lower, last.Sub(requested).Milliseconds())
		}
	}
	return fmt.Sprintf("killed between +%d ms and +%d ms after the request (after the last record, before the next heartbeat), or still running", lower, max(lower, lastBeat+interval))
}

// describePreviousRun relates a run to the previous run with the same label
// in the log: the time from its end (or its last record) to the start of
// this run, and how it ended. It does not say whether the host restarted the
// probe: the previous run may belong to another session of the host, which
// the reader tells from the times and the steps taken. It is empty when
// there is no such run, or when a time is missing.
func describePreviousRun(events []event, earlier []runBounds) string {
	label := events[0].Label
	started := eventTime(events[0])
	if started.IsZero() {
		return ""
	}
	for i := len(earlier) - 1; i >= 0; i-- {
		previous := earlier[i]
		if previous.label != label || previous.last.IsZero() {
			continue
		}
		gap := started.Sub(previous.last).Milliseconds()
		switch {
		case gap < 0:
			return fmt.Sprintf("same label, still running when this run started (its last record is %d ms after this start)", -gap)
		case previous.exit == nil:
			return fmt.Sprintf("same label, no exit record; its last record is %d ms before this start", gap)
		default:
			text := fmt.Sprintf("same label, ended %d ms before this start (%s", gap, previous.exit.Reason)
			if previous.exit.ExitCode != nil {
				text += fmt.Sprintf(", exit code %d", *previous.exit.ExitCode)
			}
			return text + ")"
		}
	}
	return ""
}

// describeSelfExit renders the --exit-max decision of a run.
func describeSelfExit(start *startInfo) string {
	state := start.SelfExit
	var triggers []string
	if start.Options.ExitAfterMS > 0 {
		triggers = append(triggers, fmt.Sprintf("%d ms after the initialize reply", start.Options.ExitAfterMS))
	}
	if start.Options.ExitOnToolCall {
		triggers = append(triggers, "on a call of "+toolName)
	}
	code := ""
	if start.Options.ExitCode != nil {
		code = fmt.Sprintf(" with exit code %d", *start.Options.ExitCode)
	}
	switch {
	case state.Problem != "":
		return "disarmed: " + state.Problem
	case !state.Armed:
		return fmt.Sprintf("disarmed: the log held %d self exits with this label (--exit-max %d)", state.Before, state.Max)
	default:
		return fmt.Sprintf("armed: %s%s; earlier self exits with this label: %d of %d", strings.Join(triggers, " or "), code, state.Before, state.Max)
	}
}

// describeLinger writes the lines of a run that lingered after the host
// stopped it (--linger): the stop, what came after it, and the heartbeats
// that bound the time of a SIGKILL.
func describeLinger(field func(name, format string, a ...any), events []event) {
	var stop *exitInfo
	var after []string
	beats := 0
	var lastBeat, lastAfter int64
	exited := false
	for _, e := range events {
		switch {
		case e.Event == eventStop && e.Stop != nil:
			stop = e.Stop
		case e.Event == eventAfterStop && e.AfterStop != nil:
			after = append(after, fmt.Sprintf("%s at +%d ms", e.AfterStop.What, e.AfterStop.AfterStopMS))
			lastAfter = e.AfterStop.AfterStopMS
		case e.Event == eventHeartbeat && e.AfterStop != nil:
			beats++
			lastBeat = e.AfterStop.AfterStopMS
		case e.Event == eventExit:
			exited = true
		}
	}
	if stop == nil {
		return
	}
	field("stop", "%s after %d ms; the probe lingered", stop.Reason, stop.UptimeMS)
	if len(after) == 0 {
		field("after the stop", "nothing (no further signal, no end of stdin)")
	} else {
		field("after the stop", "%s", strings.Join(after, ", "))
	}
	interval := heartbeatInterval.Milliseconds()
	if start := firstStart(events); start != nil && start.Options.HeartbeatIntervalMS > 0 {
		interval = start.Options.HeartbeatIntervalMS
	}
	if beats == 0 {
		field("heartbeats", "none")
	} else {
		field("heartbeats", "%d, the last at +%d ms (every %d ms)", beats, lastBeat, interval)
	}
	if !exited {
		// After the last record, before the heartbeat that would have
		// followed the last one.
		lower := max(lastBeat, lastAfter)
		field("killed", "between +%d ms and +%d ms after the stop (no exit record; or the process is still running, or the log could not be written: see its stderr)", lower, max(lower, lastBeat+interval))
	}
}

func firstStart(events []event) *startInfo {
	for _, e := range events {
		if e.Event == eventStart && e.Start != nil {
			return e.Start
		}
	}
	return nil
}

// describeMessage renders a received message for the summary.
func describeMessage(m *messageInfo) string {
	if m.Method == "" {
		return "(" + m.Kind + ")"
	}
	var details []string
	if m.ProtocolVersion != "" {
		details = append(details, "protocolVersion "+m.ProtocolVersion)
	}
	if m.MetaProtocolVersion != "" {
		details = append(details, "_meta protocolVersion "+m.MetaProtocolVersion)
	}
	if len(details) == 0 {
		return m.Method
	}
	return m.Method + " (" + strings.Join(details, ", ") + ")"
}

// describeClient renders the client info as "name version".
func describeClient(raw json.RawMessage) string {
	var info struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &info); err != nil || info.Name == "" {
		return string(raw)
	}
	return strings.TrimSpace(info.Name + " " + info.Version)
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
