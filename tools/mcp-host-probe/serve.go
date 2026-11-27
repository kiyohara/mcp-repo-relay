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
)

// legacyVersions are the protocol versions that use the initialize handshake.
// By default the probe answers "initialize" the way github-mcp-server v2.3.0
// does (docs/investigation/m0-github-mcp-server.md §3.5): it echoes one of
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
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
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
	return opts, nil
}

// server is one serve-mode run.
type server struct {
	p     *process
	opts  *serveOptions
	rec   *recorder
	start time.Time
}

// serve runs the probe as a stdio MCP server until stdin ends or a signal
// arrives.
func serve(p *process, args []string) int {
	opts, err := parseServeOptions(args, p.stderr)
	if err != nil {
		return exitUsage
	}
	start := p.now()
	rec, err := openRecorder(opts.logPath, opts.label, os.Getpid(), start, p.now)
	if err != nil {
		fmt.Fprintf(p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	s := &server{p: p, opts: opts, rec: rec, start: start}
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

func (s *server) loop() int {
	if err := s.rec.write(event{Event: eventStart, Start: collectStart(s.p, s.opts)}); err != nil {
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
			return s.exit("signal: "+sig.String(), exitOK)
		case line := <-lines:
			if line.end {
				if line.err != nil {
					return s.exit("error: reading stdin: "+line.err.Error(), exitFailure)
				}
				return s.exit("stdin_eof", exitOK)
			}
			if err := s.handleLine(line.data); err != nil {
				return s.exit("error: "+err.Error(), exitFailure)
			}
		}
	}
}

// exit writes the exit record and returns the exit code to use.
func (s *server) exit(reason string, code int) int {
	if code != exitOK {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %s\n", reason)
	}
	uptime := s.p.now().Sub(s.start).Milliseconds()
	if err := s.rec.write(event{Event: eventExit, Exit: &exitInfo{Reason: reason, UptimeMS: uptime}}); err != nil {
		fmt.Fprintf(s.p.stderr, "mcp-host-probe: %v\n", err)
		return exitFailure
	}
	return code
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

// handleLine records one line of stdin and answers it. A returned error means
// that the log or stdout could not be written.
func (s *server) handleLine(line []byte) error {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	msg, info := classify(line)
	if err := s.rec.write(event{Event: eventRecv, Message: info}); err != nil {
		return err
	}
	switch info.Kind {
	case kindInvalid:
		if info.Problem == problemNotJSON {
			return s.replyError(nullID, "", codeParseError, "Parse error", nil)
		}
		return s.replyError(nullID, "", codeInvalidRequest, "Invalid Request", nil)
	case kindBatch:
		return s.replyError(nullID, "", codeInvalidRequest, "Invalid Request: mcp-host-probe does not accept batches", nil)
	case kindNotification, kindResponse:
		return nil
	}

	method := *msg.Method
	switch method {
	case methodInitialize:
		version := s.negotiate(info.ProtocolVersion)
		result := map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "mcp-host-probe", "version": "0.1.0"},
		}
		return s.reply(msg.ID, result, &replyInfo{Method: method, ProtocolVersion: version})
	case methodDiscover:
		return s.replyError(msg.ID, method, s.opts.discoverCode, s.opts.discoverMessage, s.opts.discoverData)
	case methodPing:
		return s.reply(msg.ID, map[string]any{}, &replyInfo{Method: method})
	case methodToolsList:
		result := map[string]any{"tools": []any{map[string]any{
			"name":        toolName,
			"description": "Returns a fixed text. It exists so that a tool call can be observed by mcp-host-probe.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		}}}
		return s.reply(msg.ID, result, &replyInfo{Method: method})
	case methodToolsCall:
		if info.ToolName != toolName {
			return s.replyError(msg.ID, method, codeInvalidParams, "Unknown tool", nil)
		}
		result := map[string]any{
			"content": []any{map[string]any{"type": "text", "text": "mcp-host-probe recorded this call."}},
			"isError": false,
		}
		return s.reply(msg.ID, result, &replyInfo{Method: method})
	default:
		return s.replyError(msg.ID, method, codeMethodNotFound, "Method not found", nil)
	}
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

func (s *server) reply(id json.RawMessage, result any, info *replyInfo) error {
	return s.send(rpcReply{JSONRPC: "2.0", ID: id, Result: result}, info)
}

func (s *server) replyError(id json.RawMessage, method string, code int, message string, data json.RawMessage) error {
	reply := rpcReply{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}}
	return s.send(reply, &replyInfo{Method: method, ErrorCode: &code, ErrorMessage: message})
}

// send writes one reply to stdout as a single line and records it.
func (s *server) send(reply rpcReply, info *replyInfo) error {
	line, err := json.Marshal(reply)
	if err != nil {
		return fmt.Errorf("cannot encode a reply: %w", err)
	}
	if _, err := s.p.stdout.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("cannot write to stdout: %w", err)
	}
	info.ID = recordedJSON(reply.ID)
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
