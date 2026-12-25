package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

// Message kinds in the log.
const (
	kindRequest      = "request"
	kindNotification = "notification"
	kindResponse     = "response"
	kindBatch        = "batch"
	kindInvalid      = "invalid"
)

// Methods the probe knows.
const (
	methodInitialize = "initialize"
	methodDiscover   = "server/discover"
	methodPing       = "ping"
	methodToolsList  = "tools/list"
	methodToolsCall  = "tools/call"
)

// Names in params._meta that protocol 2026-07-28 uses instead of the
// initialize handshake (taken from the MCP Go SDK v1.8.0, mcp/protocol.go).
const (
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientInfo         = "io.modelcontextprotocol/clientInfo"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
)

// JSON-RPC error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternalError  = -32603
)

// Bounds and defaults of the timing flags. Each timed wait of the probe ends
// by itself; they bound the waits, not the life of the process. Without a
// self exit, the probe still lives until stdin ends or a signal arrives, as
// it does without these flags.
const (
	// maxInitializeDelay covers the longest start of the relay (about 140
	// seconds with the default docker settings, M2 relay design §5.5) with
	// room to spare.
	maxInitializeDelay = 10 * time.Minute
	maxExitAfter       = time.Hour
	// maxLinger bounds --linger. The relay stops within about 2 seconds after
	// stdin ends and about 1 second after a signal (M2 relay design §6.7,
	// §9.1); a minute shows whether a host waits much longer than that.
	maxLinger = 60 * time.Second
	// heartbeatInterval is the resolution of the time of a SIGKILL during
	// --linger. maxHeartbeats bounds the heartbeats of one run. With --linger
	// at most maxLinger, the linger ends no later than the last heartbeat, so
	// the count is a second guard, kept in case maxLinger changes.
	heartbeatInterval = 250 * time.Millisecond
	maxHeartbeats     = int(maxLinger / heartbeatInterval)
	// delayHeartbeatInterval is the resolution of the time of a SIGKILL while
	// the reply to "initialize" is held back (--initialize-delay). The delay
	// lasts minutes, so it is coarser than heartbeatInterval.
	// maxDelayHeartbeats is a second guard like maxHeartbeats: the delay ends
	// first.
	delayHeartbeatInterval = time.Second
	maxDelayHeartbeats     = int(maxInitializeDelay / delayHeartbeatInterval)
	// defaultExitCode is the exit code of the relay when it loses the hub and
	// cannot go on (KindLost, M2 relay design §9.2).
	defaultExitCode = 3
	maxExitCode     = 125
	// defaultExitMax and maxExitMax bound the chain of restarts when a host
	// starts the probe again each time it ends on its own.
	defaultExitMax = 3
	maxExitMax     = 20
	// maxHeldMessages bounds the messages held back by --initialize-delay.
	maxHeldMessages = 1024
)

// selfExitPrefix starts the exit reason of a probe that ends on its own.
const selfExitPrefix = "self: "

// Triggers of a self exit.
const (
	triggerExitAfter  = "exit-after"
	triggerToolCall   = "exit-on-tool-call"
	selfExitErrorText = "mcp-host-probe: the hub is not available (a simulated relay failure); the server exits now"
)

// selfExitErrorData is the "data" member of the error that --exit-on-tool-call
// returns. It has the shape of the errors the relay makes (M2 relay design
// §7.4) and is fixed: nothing of the request is copied into it.
var selfExitErrorData = json.RawMessage(`{"source":"mcp-host-probe","reason":"hub_unavailable"}`)

// legacyVersions are the protocol versions that use the initialize handshake.
// By default the probe answers "initialize" the way github-mcp-server v2.3.0
// does (docs/dev/investigation/m0-github-mcp-server.md §3.5): it echoes one of
// these and answers anything else with the newest of them.
var legacyVersions = []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"}

const latestLegacyVersion = "2025-11-25"

// toolName is the one tool the probe offers. It takes no arguments and
// returns a fixed text, so that nothing recorded or returned depends on what
// a model sends.
const toolName = "probe_ping"

// maxLineBytes bounds one line on stdin.
const maxLineBytes = 16 * 1024 * 1024

// maxRecordedJSONBytes bounds a JSON value copied into the log (the client
// info, the capabilities and the request id).
const maxRecordedJSONBytes = 16 * 1024

// serveOptions are the flags of serve mode.
type serveOptions struct {
	logPath           string
	label             string
	discoverCode      int
	discoverMessage   string
	discoverData      json.RawMessage
	initializeVersion string
	recordEnv         []string
	// initializeDelay holds back the reply to the first "initialize" (C3).
	initializeDelay time.Duration
	// exitAfter and exitOnToolCall make the probe end on its own (C8), with
	// exitCode, as long as the log holds fewer than exitMax self exits with
	// the same label.
	exitAfter      time.Duration
	exitOnToolCall bool
	exitCode       int
	exitMax        int
	// linger keeps the probe alive after the host stops it (C7).
	linger time.Duration
}

// selfExitRequested reports whether a flag asks the probe to end on its own.
func (o *serveOptions) selfExitRequested() bool {
	return o.exitAfter > 0 || o.exitOnToolCall
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string { return fmt.Sprint(*l) }

func (l *stringList) Set(value string) error {
	*l = append(*l, value)
	return nil
}

// parseServeOptions parses and validates the flags. Messages go to stderr.
func parseServeOptions(args []string, stderr io.Writer) (*serveOptions, error) {
	opts := &serveOptions{}
	var data string
	var recordEnv stringList
	flags := flag.NewFlagSet("mcp-host-probe serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.logPath, "log", "", "absolute path of the log file (required)")
	flags.StringVar(&opts.label, "label", "", "text copied into every record")
	flags.IntVar(&opts.discoverCode, "discover-error-code", codeMethodNotFound, `JSON-RPC error code for "server/discover"`)
	flags.StringVar(&opts.discoverMessage, "discover-error-message", "Method not found", `error message for "server/discover"`)
	flags.StringVar(&data, "discover-error-data", "", `JSON value for the "data" member of that error`)
	flags.StringVar(&opts.initializeVersion, "initialize-version", "", `always answer "initialize" with this protocol version`)
	flags.Var(&recordEnv, "record-env", "also record the value of this environment variable (repeatable)")
	flags.DurationVar(&opts.initializeDelay, "initialize-delay", 0, `hold back the reply to the first "initialize" this long`)
	flags.DurationVar(&opts.exitAfter, "exit-after", 0, `end on its own this long after answering "initialize"`)
	flags.BoolVar(&opts.exitOnToolCall, "exit-on-tool-call", false, "answer a call of the probe's tool with an error, then end")
	flags.IntVar(&opts.exitCode, "exit-code", defaultExitCode, "exit code when the probe ends on its own")
	flags.IntVar(&opts.exitMax, "exit-max", defaultExitMax, "end on its own only while the log holds fewer such ends with this label")
	flags.DurationVar(&opts.linger, "linger", 0, "stay alive this long after stdin ends or the first signal")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	fail := func(format string, a ...any) (*serveOptions, error) {
		err := fmt.Errorf(format, a...)
		fmt.Fprintf(stderr, "mcp-host-probe: %v\n", err)
		return nil, err
	}
	if flags.NArg() > 0 {
		return fail("unexpected arguments: %q", flags.Args())
	}
	if opts.logPath == "" {
		return fail("--log is required")
	}
	// The working directory is one of the things being measured, so a relative
	// path would put the log in a place that is not known in advance.
	if !filepath.IsAbs(opts.logPath) {
		return fail("--log must be an absolute path, got %q", opts.logPath)
	}
	if data != "" {
		if !json.Valid([]byte(data)) {
			return fail("--discover-error-data is not valid JSON")
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(data)); err != nil {
			return fail("--discover-error-data is not valid JSON")
		}
		opts.discoverData = compact.Bytes()
	}
	for _, name := range recordEnv {
		if name == "" {
			return fail("--record-env needs a variable name")
		}
		if looksSecret(name) {
			return fail("--record-env %s: the name looks like a credential; the probe does not record such values", name)
		}
	}
	opts.recordEnv = recordEnv
	durations := []struct {
		name  string
		value time.Duration
		limit time.Duration
	}{
		{"initialize-delay", opts.initializeDelay, maxInitializeDelay},
		{"exit-after", opts.exitAfter, maxExitAfter},
		{"linger", opts.linger, maxLinger},
	}
	for _, d := range durations {
		if d.value < 0 || d.value > d.limit {
			return fail("--%s must be between 0 and %s, got %s", d.name, d.limit, d.value)
		}
	}
	if opts.exitCode < 0 || opts.exitCode > maxExitCode {
		return fail("--exit-code must be between 0 and %d, got %d", maxExitCode, opts.exitCode)
	}
	if opts.exitMax < 1 || opts.exitMax > maxExitMax {
		return fail("--exit-max must be between 1 and %d, got %d", maxExitMax, opts.exitMax)
	}
	if (given["exit-code"] || given["exit-max"]) && !opts.selfExitRequested() {
		return fail("--exit-code and --exit-max need --exit-after or --exit-on-tool-call")
	}
	return opts, nil
}

// server is one serve-mode run.
type server struct {
	p     *process
	opts  *serveOptions
	rec   *recorder
	start time.Time

	// selfExit is the decision of --exit-max; nil without a self-exit flag.
	selfExit *selfExitState
	// endOnOwn is set to a trigger when the run is to end on its own after the
	// message being handled.
	endOnOwn string

	// The reply to the first "initialize" is held back while delayC is not
	// nil (--initialize-delay), and so are the messages after it, except
	// "server/discover".
	delayUsed  bool
	delayC     <-chan time.Time
	delayStart time.Time
	held       []heldMessage
	// delayBeatC fires the heartbeats written while the reply is held back.
	delayBeatC <-chan time.Time
	delayBeats int

	// exitAfterC fires --exit-after after the first "initialize" reply.
	exitAfterUsed bool
	exitAfterC    <-chan time.Time
}

// heldMessage is a message whose reply waits for the delayed "initialize".
type heldMessage struct {
	msg   *rpcMessage
	info  *messageInfo
	since time.Time
}

// serve runs the probe as a stdio MCP server until stdin ends, a signal
// arrives or, when a flag asks for it, the probe decides to end.
func serve(p *process, args []string) int {
	opts, err := parseServeOptions(args, p.stderr)
	if err != nil {
		return exitUsage
	}
	if p.after == nil {
		p.after = time.After
	}
	start := p.now()
	rec, err := openRecorder(opts.logPath, opts.label, os.Getpid(), start, p.now)
	if err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	s := &server{p: p, opts: opts, rec: rec, start: start}
	s.decideSelfExit()
	code := s.loop()
	if err := rec.close(); err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: cannot close the log: %v\n", err)
		return exitFailure
	}
	return code
}

// inputLine is one line of stdin, or the end of stdin.
type inputLine struct {
	data []byte
	end  bool
	err  error // set with end when reading failed
}

// decideSelfExit counts the earlier self exits with this label (--exit-max)
// and decides whether this run may end on its own. When the log cannot be
// counted, the run is not armed: a probe that a host restarts each time it
// ends must have a bound, and an unknown count gives none.
func (s *server) decideSelfExit() {
	if !s.opts.selfExitRequested() {
		return
	}
	state := &selfExitState{Max: s.opts.exitMax}
	count, err := countSelfExits(s.opts.logPath, s.opts.label)
	switch {
	case err != nil:
		state.Problem = "cannot count the earlier self exits in the log: " + err.Error()
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: will not end on its own: %s\n", state.Problem)
	case count >= s.opts.exitMax:
		state.Before = count
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: will not end on its own: the log already holds %d self exits with this label (--exit-max %d)\n", count, s.opts.exitMax)
	default:
		state.Before = count
		state.Armed = true
	}
	s.selfExit = state
}

func (s *server) loop() int {
	start := collectStart(s.p, s.opts)
	start.SelfExit = s.selfExit
	if err := s.rec.write(event{Event: eventStart, Start: start}); err != nil {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(s.p.stderr, "mcp-host-probe: recording to %s\n", s.opts.logPath)

	lines := make(chan inputLine)
	go func() {
		scanner := bufio.NewScanner(s.p.stdin)
		scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
		for scanner.Scan() {
			lines <- inputLine{data: bytes.Clone(scanner.Bytes())}
		}
		lines <- inputLine{end: true, err: scanner.Err()}
	}()

	for {
		select {
		case sig := <-s.p.signals:
			return s.stopped("signal: "+sig.String(), lines)
		case line := <-lines:
			if line.end {
				if line.err != nil {
					return s.exit("error: reading stdin: "+line.err.Error(), exitFailure)
				}
				return s.stopped("stdin_eof", nil)
			}
			if err := s.handleLine(line.data); err != nil {
				return s.exit("error: "+err.Error(), exitFailure)
			}
		case <-s.delayC:
			s.delayC = nil
			s.delayBeatC = nil
			if err := s.releaseHeld(); err != nil {
				return s.exit("error: "+err.Error(), exitFailure)
			}
		case <-s.delayBeatC:
			s.delayBeatC = nil
			s.delayBeats++
			since := s.p.now().Sub(s.delayStart).Milliseconds()
			if err := s.rec.write(event{Event: eventDelayHeartbeat, Delay: &delayHeartbeatInfo{N: s.delayBeats, SinceRequestMS: since}}); err != nil {
				return s.exit("error: "+err.Error(), exitFailure)
			}
			if s.delayBeats < maxDelayHeartbeats {
				s.delayBeatC = s.p.after(delayHeartbeatInterval)
			}
		case <-s.exitAfterC:
			s.exitAfterC = nil
			if err := s.decideToEnd(triggerExitAfter); err != nil {
				return s.exit("error: "+err.Error(), exitFailure)
			}
		}
		if s.endOnOwn != "" {
			return s.endOnItsOwn()
		}
	}
}

// exit writes the exit record and returns the exit code to use.
func (s *server) exit(reason string, code int) int {
	if code != exitOK {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %s\n", reason)
	}
	return s.finish(exitInfo{Reason: reason}, code)
}

// finish completes info with the uptime and the exit code, writes it as the
// exit record and returns the exit code to use.
func (s *server) finish(info exitInfo, code int) int {
	info.UptimeMS = s.p.now().Sub(s.start).Milliseconds()
	info.ExitCode = &code
	if err := s.rec.write(event{Event: eventExit, Exit: &info}); err != nil {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	return code
}

// decideToEnd writes the self_exit record and makes the loop end after the
// current message. The record comes first, so that --exit-max counts this
// end even when the host kills the probe as soon as it reads the reply.
func (s *server) decideToEnd(trigger string) error {
	if err := s.rec.write(event{Event: eventSelfExit, SelfExit: &selfExitRecord{Trigger: trigger, ExitCode: s.opts.exitCode}}); err != nil {
		return err
	}
	s.endOnOwn = trigger
	return nil
}

// endOnItsOwn ends a run that decided to end (--exit-after,
// --exit-on-tool-call).
func (s *server) endOnItsOwn() int {
	fmt.Fprintf(s.p.stderr, "mcp-host-probe: ending on its own (%s) with exit code %d\n", s.endOnOwn, s.opts.exitCode)
	return s.finish(exitInfo{Reason: selfExitPrefix + s.endOnOwn, HeldUnanswered: len(s.held)}, s.opts.exitCode)
}

// stopped ends a run that the host stopped: stdin ended, or a signal
// arrived. lines is the channel of stdin while it is still open, nil after
// its end. Without --linger, the run ends at once.
func (s *server) stopped(reason string, lines <-chan inputLine) int {
	info := exitInfo{Reason: reason}
	if s.delayC != nil {
		pending := s.p.now().Sub(s.delayStart).Milliseconds()
		info.InitializePendingMS = &pending
		info.HeldUnanswered = len(s.held)
	}
	if s.opts.linger == 0 {
		return s.finish(info, exitOK)
	}
	return s.linger(info, lines)
}

// linger keeps a stopped run alive for --linger. It writes nothing to
// stdout. It records the signals and the end of stdin that arrive in the
// meantime, and a heartbeat every heartbeatInterval, and always ends when
// the time is over: a second signal is recorded, not obeyed.
func (s *server) linger(info exitInfo, lines <-chan inputLine) int {
	stopAt := s.p.now()
	stop := info
	stop.UptimeMS = stopAt.Sub(s.start).Milliseconds()
	fail := func(err error) int {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	if err := s.rec.write(event{Event: eventStop, Stop: &stop}); err != nil {
		return fail(err)
	}
	fmt.Fprintf(s.p.stderr, "mcp-host-probe: stopped (%s); lingering for %s\n", info.Reason, s.opts.linger)
	end := s.p.after(s.opts.linger)
	beat := s.p.after(heartbeatInterval)
	beats := 0
	sinceStop := func() int64 { return s.p.now().Sub(stopAt).Milliseconds() }
	for {
		var err error
		select {
		case sig := <-s.p.signals:
			err = s.rec.write(event{Event: eventAfterStop, AfterStop: &afterStopInfo{What: "signal: " + sig.String(), AfterStopMS: sinceStop()}})
		case line := <-lines:
			if line.end {
				lines = nil
				what := "stdin_eof"
				if line.err != nil {
					what = "stdin_error"
				}
				err = s.rec.write(event{Event: eventAfterStop, AfterStop: &afterStopInfo{What: what, AfterStopMS: sinceStop()}})
			} else if trimmed := bytes.TrimSpace(line.data); len(trimmed) > 0 {
				// Recorded like any message, but not answered.
				_, message := classify(trimmed)
				err = s.rec.write(event{Event: eventRecv, Message: message})
			}
		case <-beat:
			beats++
			beat = nil
			err = s.rec.write(event{Event: eventHeartbeat, AfterStop: &afterStopInfo{N: beats, AfterStopMS: sinceStop()}})
			if err == nil && beats < maxHeartbeats {
				beat = s.p.after(heartbeatInterval)
			}
		case <-end:
			lingered := sinceStop()
			info.LingeredMS = &lingered
			return s.finish(info, exitOK)
		}
		if err != nil {
			return fail(err)
		}
	}
}

// rpcMessage is the envelope of an incoming JSON-RPC message.
type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method *string         `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

// rpcReply is an outgoing JSON-RPC response.
type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

var nullID = json.RawMessage("null")

// handleLine records one line of stdin and answers it, or holds it back
// while the reply to "initialize" is delayed. A returned error means that the
// log or stdout could not be written.
func (s *server) handleLine(line []byte) error {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	msg, info := classify(line)
	if err := s.rec.write(event{Event: eventRecv, Message: info}); err != nil {
		return err
	}
	// The relay answers "server/discover" without waiting for the hub (M2
	// relay design §10.2); everything else waits for "initialize", in order.
	if s.delayC != nil && (info.Kind != kindRequest || info.Method != methodDiscover) {
		if len(s.held) >= maxHeldMessages {
			return fmt.Errorf("more than %d messages arrived while the reply to initialize was held back", maxHeldMessages)
		}
		s.held = append(s.held, heldMessage{msg: msg, info: info, since: s.p.now()})
		return nil
	}
	return s.answer(msg, info, time.Time{})
}

// releaseHeld answers the delayed "initialize" and the messages held back
// after it, in the order they arrived. It stops early when one of them makes
// the run end on its own.
func (s *server) releaseHeld() error {
	held := s.held
	s.held = nil
	for i, h := range held {
		if err := s.answer(h.msg, h.info, h.since); err != nil {
			return err
		}
		if s.endOnOwn != "" {
			// The rest stays unanswered; the exit record counts it.
			s.held = held[i+1:]
			return nil
		}
	}
	return nil
}

// answer writes the reply to one recorded message. since is when a held
// message arrived; it is zero for a message answered at once.
func (s *server) answer(msg *rpcMessage, info *messageInfo, since time.Time) error {
	switch info.Kind {
	case kindInvalid:
		if info.Problem == problemNotJSON {
			return s.replyError(nullID, "", codeParseError, "Parse error", nil, since)
		}
		return s.replyError(nullID, "", codeInvalidRequest, "Invalid Request", nil, since)
	case kindBatch:
		return s.replyError(nullID, "", codeInvalidRequest, "Invalid Request: mcp-host-probe does not accept batches", nil, since)
	case kindNotification, kindResponse:
		return nil
	}

	method := *msg.Method
	switch method {
	case methodInitialize:
		if s.opts.initializeDelay > 0 && !s.delayUsed {
			// Only the first "initialize" of the run is delayed.
			s.delayUsed = true
			s.delayStart = s.p.now()
			s.held = append(s.held, heldMessage{msg: msg, info: info, since: s.delayStart})
			s.delayC = s.p.after(s.opts.initializeDelay)
			s.delayBeatC = s.p.after(delayHeartbeatInterval)
			return nil
		}
		version := s.negotiate(info.ProtocolVersion)
		result := map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "mcp-host-probe", "version": "0.1.0"},
		}
		if err := s.reply(msg.ID, result, &replyInfo{Method: method, ProtocolVersion: version}, since); err != nil {
			return err
		}
		s.startExitAfter()
		return nil
	case methodDiscover:
		return s.replyError(msg.ID, method, s.opts.discoverCode, s.opts.discoverMessage, s.opts.discoverData, since)
	case methodPing:
		return s.reply(msg.ID, map[string]any{}, &replyInfo{Method: method}, since)
	case methodToolsList:
		result := map[string]any{"tools": []any{map[string]any{
			"name":        toolName,
			"description": "Returns a fixed text. It exists so that a tool call can be observed by mcp-host-probe.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		}}}
		return s.reply(msg.ID, result, &replyInfo{Method: method}, since)
	case methodToolsCall:
		if info.ToolName != toolName {
			return s.replyError(msg.ID, method, codeInvalidParams, "Unknown tool", nil, since)
		}
		if s.opts.exitOnToolCall && s.selfExit.Armed {
			// The decision is recorded before the reply (decideToEnd).
			if err := s.decideToEnd(triggerToolCall); err != nil {
				return err
			}
			return s.replyError(msg.ID, method, codeInternalError, selfExitErrorText, selfExitErrorData, since)
		}
		result := map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "mcp-host-probe recorded this call."}},
			"isError": false,
		}
		return s.reply(msg.ID, result, &replyInfo{Method: method}, since)
	default:
		return s.replyError(msg.ID, method, codeMethodNotFound, "Method not found", nil, since)
	}
}

// startExitAfter starts the --exit-after timer at the first "initialize"
// reply of an armed run.
func (s *server) startExitAfter() {
	if s.opts.exitAfter == 0 || !s.selfExit.Armed || s.exitAfterUsed {
		return
	}
	s.exitAfterUsed = true
	s.exitAfterC = s.p.after(s.opts.exitAfter)
}

// negotiate picks the protocol version for the "initialize" result.
func (s *server) negotiate(requested string) string {
	if s.opts.initializeVersion != "" {
		return s.opts.initializeVersion
	}
	if slices.Contains(legacyVersions, requested) {
		return requested
	}
	return latestLegacyVersion
}

func (s *server) reply(id json.RawMessage, result any, info *replyInfo, since time.Time) error {
	return s.send(rpcReply{JSONRPC: "2.0", ID: id, Result: result}, info, since)
}

func (s *server) replyError(id json.RawMessage, method string, code int, message string, data json.RawMessage, since time.Time) error {
	reply := rpcReply{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}}
	return s.send(reply, &replyInfo{Method: method, ErrorCode: &code, ErrorMessage: message}, since)
}

// send writes one reply to stdout as a single line and records it. since is
// when a held message arrived, zero otherwise.
func (s *server) send(reply rpcReply, info *replyInfo, since time.Time) error {
	line, err := json.Marshal(reply)
	if err != nil {
		return fmt.Errorf("cannot encode a reply: %w", err)
	}
	if _, err := s.p.stdout.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("cannot write to stdout: %w", err)
	}
	info.ID = recordedJSON(reply.ID)
	if !since.IsZero() {
		held := s.p.now().Sub(since).Milliseconds()
		info.HeldMS = &held
	}
	return s.rec.write(event{Event: eventSend, Reply: info})
}

// Values of messageInfo.Problem.
const (
	problemNotJSON    = "not valid JSON"
	problemNotMessage = "not a JSON-RPC request, notification or response"
)

// classify parses one line and extracts what is recorded about it. The
// returned message is nil unless the line is a single JSON-RPC message.
func classify(line []byte) (*rpcMessage, *messageInfo) {
	info := &messageInfo{Bytes: len(line)}
	if !json.Valid(line) {
		info.Kind, info.Problem = kindInvalid, problemNotJSON
		return nil, info
	}
	if line[0] == '[' {
		var elements []json.RawMessage
		_ = json.Unmarshal(line, &elements) // cannot fail: the line is a valid JSON array
		info.Kind, info.BatchSize = kindBatch, len(elements)
		return nil, info
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		info.Kind, info.Problem = kindInvalid, problemNotMessage
		return nil, info
	}
	hasID := len(msg.ID) > 0
	switch {
	case msg.Method != nil && hasID:
		info.Kind = kindRequest
	case msg.Method != nil:
		info.Kind = kindNotification
	case hasID && (len(msg.Result) > 0 || len(msg.Error) > 0):
		info.Kind = kindResponse
	default:
		info.Kind, info.Problem = kindInvalid, problemNotMessage
		return nil, info
	}
	if hasID {
		info.ID = recordedJSON(msg.ID)
	}
	if msg.Method != nil {
		info.Method = *msg.Method
		describeParams(info, msg.Params)
	}
	return &msg, info
}

// describeParams copies names and protocol metadata from the parameters into
// info. It never copies a whole parameter object.
func describeParams(info *messageInfo, raw json.RawMessage) {
	var params map[string]json.RawMessage
	if json.Unmarshal(raw, &params) != nil || params == nil {
		return
	}
	info.ParamKeys = sortedKeys(params)
	switch info.Method {
	case methodInitialize:
		info.ProtocolVersion = stringValue(params["protocolVersion"])
		info.ClientInfo = recordedJSON(params["clientInfo"])
		info.Capabilities = recordedJSON(params["capabilities"])
	case methodToolsCall:
		info.ToolName = stringValue(params["name"])
		var arguments map[string]json.RawMessage
		if json.Unmarshal(params["arguments"], &arguments) == nil {
			info.ArgumentKeys = sortedKeys(arguments)
		}
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(params["_meta"], &meta) != nil || meta == nil {
		return
	}
	info.MetaKeys = sortedKeys(meta)
	info.MetaProtocolVersion = stringValue(meta[metaProtocolVersion])
	if info.ClientInfo == nil {
		info.ClientInfo = recordedJSON(meta[metaClientInfo])
	}
	if info.Capabilities == nil {
		info.Capabilities = recordedJSON(meta[metaClientCapabilities])
	}
}

// recordedJSON returns a JSON value for the log: nil when it is absent, the
// value itself when it is small, and a placeholder when it is large.
func recordedJSON(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return nil
	}
	if len(value) > maxRecordedJSONBytes {
		placeholder, err := json.Marshal(map[string]int{"omitted_bytes": len(value)})
		if err != nil {
			return nil
		}
		return placeholder
	}
	return value
}

// stringValue returns the string a JSON value holds, or "" when it is not a
// string.
func stringValue(value json.RawMessage) string {
	var s string
	if err := json.Unmarshal(value, &s); err != nil {
		return ""
	}
	return s
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
