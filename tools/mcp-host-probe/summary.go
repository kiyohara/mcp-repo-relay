package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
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
	for i, run := range order {
		if i > 0 {
			out.WriteString("\n")
		}
		summarizeRun(&out, run, runs[run])
	}
	_, err := io.WriteString(w, out.String())
	return err
}

// summarizeRun writes the block of one process.
func summarizeRun(out *strings.Builder, run string, events []event) {
	field := func(name, format string, a ...any) {
		fmt.Fprintf(out, "  %-22s %s\n", name+":", fmt.Sprintf(format, a...))
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Seq < events[j].Seq })

	fmt.Fprintf(out, "run %s\n", run)
	if label := events[0].Label; label != "" {
		field("label", "%s", label)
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

	// What followed each "server/discover" and each "initialize". The lines are
	// keyed on the received message: when the host kills the probe right
	// after reading a reply, the record of that reply may be missing.
	for i, e := range events {
		if e.Event != eventRecv || e.Message == nil {
			continue
		}
		// The reply and the next message, if they were recorded.
		var reply *replyInfo
		var next *messageInfo
		for _, later := range events[i+1:] {
			if later.Event == eventRecv && later.Message != nil {
				next = later.Message
				break
			}
			if later.Event == eventSend && later.Reply != nil && reply == nil {
				reply = later.Reply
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
			answer := "the reply was not recorded"
			if reply != nil {
				answer = "answered " + orNone(reply.ProtocolVersion)
			}
			field("initialize", "requested %s, %s", orNone(e.Message.ProtocolVersion), answer)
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

	if start := firstStart(events); start != nil {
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
	} else {
		field("start", "(no start record)")
	}

	exit := "(no exit record: the process was killed without a catchable signal, or is still running)"
	for _, e := range events {
		if e.Event == eventExit && e.Exit != nil {
			exit = fmt.Sprintf("%s after %d ms", e.Exit.Reason, e.Exit.UptimeMS)
		}
	}
	field("exit", "%s", exit)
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
