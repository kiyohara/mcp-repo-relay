package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// childArg is the first argument that makes the test binary act as the probe
// instead of running tests. Tests cannot build the probe at run time (spec
// §14.1), so they start the test binary again in this role, the same way the
// fake upstream does (docs/dev/test-doubles/ §2.2).
const childArg = "probe-child"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == childArg {
		os.Exit(run(realProcess(append([]string{"mcp-host-probe"}, os.Args[2:]...))))
	}
	os.Exit(m.Run())
}

// dummySecret is the prefix of every fake secret in these tests
// (docs/dev/test-doubles/ §3). No record and no reply may contain it.
const dummySecret = "github_pat_dummy"

// session is a probe running in the test process, driven through pipes.
type session struct {
	t       *testing.T
	stdin   *io.PipeWriter
	stdout  *bufio.Reader
	stderr  *bytes.Buffer // read it only after close
	exited  chan int
	logPath string
	nextID  int
}

// sessionConfig adjusts the surroundings of an in-process probe.
type sessionConfig struct {
	environ []string
	cwd     string
	flags   []string
	// logPath is the log to use; a fresh one when empty.
	logPath string
	// clock replaces the real clock and timers when it is not nil.
	clock *fakeClock
	// signals is the signal channel of the probe; nil for none.
	signals chan os.Signal
}

func startSession(t *testing.T, flags ...string) *session {
	t.Helper()
	return startSessionWith(t, sessionConfig{flags: flags})
}

func startSessionWith(t *testing.T, cfg sessionConfig) *session {
	t.Helper()
	logPath := cfg.logPath
	if logPath == "" {
		logPath = filepath.Join(t.TempDir(), "probe.jsonl")
	}
	if cfg.cwd == "" {
		cfg.cwd = t.TempDir()
	}
	if cfg.environ == nil {
		cfg.environ = []string{"PATH=/usr/bin:/bin"}
	}
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	s := &session{
		t:       t,
		stdin:   stdinW,
		stdout:  bufio.NewReader(stdoutR),
		stderr:  &bytes.Buffer{},
		exited:  make(chan int, 1),
		logPath: logPath,
	}
	p := &process{
		args:    append([]string{"mcp-host-probe", "serve", "--log", logPath}, cfg.flags...),
		environ: cfg.environ,
		getwd:   func() (string, error) { return cfg.cwd, nil },
		stdin:   stdinR,
		stdout:  stdoutW,
		stderr:  s.stderr,
		now:     time.Now,
	}
	if cfg.clock != nil {
		p.now, p.after = cfg.clock.Now, cfg.clock.After
	}
	if cfg.signals != nil {
		p.signals = cfg.signals
	}
	go func() {
		code := run(p)
		_ = stdoutW.Close()
		s.exited <- code
	}()
	t.Cleanup(func() { _ = stdinW.Close() })
	return s
}

// send writes one line to the probe's stdin.
func (s *session) send(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.stdin, line+"\n"); err != nil {
		s.t.Fatalf("write to the probe: %v", err)
	}
}

// recv reads one reply from the probe's stdout.
func (s *session) recv() map[string]any {
	s.t.Helper()
	type result struct {
		line []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := s.stdout.ReadBytes('\n')
		ch <- result{line, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			s.t.Fatalf("read from the probe: %v", r.err)
		}
		var reply map[string]any
		if err := json.Unmarshal(r.line, &reply); err != nil {
			s.t.Fatalf("stdout line is not JSON: %v: %q", err, r.line)
		}
		if reply["jsonrpc"] != "2.0" {
			s.t.Fatalf("reply without jsonrpc 2.0: %q", r.line)
		}
		return reply
	case <-time.After(30 * time.Second):
		s.t.Fatal("no reply from the probe")
		return nil
	}
}

// call sends a request with a fresh numeric id and returns its reply.
func (s *session) call(method, params string) map[string]any {
	s.t.Helper()
	s.nextID++
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q`, s.nextID, method)
	if params != "" {
		request += `,"params":` + params
	}
	s.send(request + "}")
	reply := s.recv()
	if id, ok := reply["id"].(float64); !ok || int(id) != s.nextID {
		s.t.Fatalf("%s: reply has id %v, want %d", method, reply["id"], s.nextID)
	}
	return reply
}

// close ends stdin and returns the exit code of the probe.
func (s *session) close() int {
	s.t.Helper()
	_ = s.stdin.Close()
	return s.wait()
}

// wait returns the exit code of the probe once it has ended.
func (s *session) wait() int {
	s.t.Helper()
	select {
	case code := <-s.exited:
		return code
	case <-time.After(30 * time.Second):
		s.t.Fatal("the probe did not exit")
		return -1
	}
}

// events reads the log written so far.
func (s *session) events() []event {
	s.t.Helper()
	return readLog(s.t, s.logPath)
}

func readLog(t *testing.T, path string) []event {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	events, err := readEvents(file)
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	return events
}

// received returns the recorded incoming messages, in order.
func received(events []event) []*messageInfo {
	var messages []*messageInfo
	for _, e := range events {
		if e.Event == eventRecv {
			messages = append(messages, e.Message)
		}
	}
	return messages
}

// sent returns the recorded replies, in order.
func sent(events []event) []*replyInfo {
	var replies []*replyInfo
	for _, e := range events {
		if e.Event == eventSend {
			replies = append(replies, e.Reply)
		}
	}
	return replies
}

func methodsOf(messages []*messageInfo) []string {
	var methods []string
	for _, m := range messages {
		methods = append(methods, m.Method)
	}
	return methods
}

// replyError returns the code and message of an error reply.
func replyError(t *testing.T, reply map[string]any) (int, string, any) {
	t.Helper()
	if _, has := reply["result"]; has {
		t.Fatalf("reply has a result, want an error: %v", reply)
	}
	e, ok := reply["error"].(map[string]any)
	if !ok {
		t.Fatalf("reply has no error: %v", reply)
	}
	code, _ := e["code"].(float64)
	message, _ := e["message"].(string)
	return int(code), message, e["data"]
}

func replyResult(t *testing.T, reply map[string]any) map[string]any {
	t.Helper()
	result, ok := reply["result"].(map[string]any)
	if !ok {
		t.Fatalf("reply has no result: %v", reply)
	}
	return result
}

const initializeParams = `{"protocolVersion":%q,"capabilities":{"roots":{"listChanged":true}},"clientInfo":{"name":"test-host","version":"9.8.7"}}`

func TestInitializeVersion(t *testing.T) {
	tests := []struct {
		name      string
		flags     []string
		requested string
		want      string
	}{
		{"oldest legacy version is echoed", nil, "2024-11-05", "2024-11-05"},
		{"2025-06-18 is echoed", nil, "2025-06-18", "2025-06-18"},
		{"newest legacy version is echoed", nil, "2025-11-25", "2025-11-25"},
		{"2026-07-28 is answered with the newest legacy version", nil, "2026-07-28", "2025-11-25"},
		{"an unknown version is answered with the newest legacy version", nil, "1999-01-01", "2025-11-25"},
		{"--initialize-version overrides", []string{"--initialize-version", "2025-06-18"}, "2025-11-25", "2025-06-18"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := startSession(t, tt.flags...)
			result := replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, tt.requested)))
			if got := result["protocolVersion"]; got != tt.want {
				t.Errorf("protocolVersion = %v, want %s", got, tt.want)
			}
			if _, ok := result["capabilities"].(map[string]any)["tools"]; !ok {
				t.Errorf("capabilities do not announce tools: %v", result["capabilities"])
			}
			if name := result["serverInfo"].(map[string]any)["name"]; name != "mcp-host-probe" {
				t.Errorf("serverInfo.name = %v", name)
			}
			if code := s.close(); code != exitOK {
				t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
			}

			events := s.events()
			in := received(events)
			if len(in) != 1 {
				t.Fatalf("recorded %d messages, want 1", len(in))
			}
			m := in[0]
			if m.Kind != kindRequest || m.Method != "initialize" || m.ProtocolVersion != tt.requested {
				t.Errorf("recorded message = %+v", m)
			}
			if got := string(m.ClientInfo); got != `{"name":"test-host","version":"9.8.7"}` {
				t.Errorf("client_info = %s", got)
			}
			if got := string(m.Capabilities); got != `{"roots":{"listChanged":true}}` {
				t.Errorf("capabilities = %s", got)
			}
			out := sent(events)
			if len(out) != 1 || out[0].Method != "initialize" || out[0].ProtocolVersion != tt.want || out[0].ErrorCode != nil {
				t.Errorf("recorded reply = %+v", out)
			}
		})
	}
}

func TestToolsPingAndUnknownMethods(t *testing.T) {
	s := startSession(t)
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	// A notification gets no reply: the next line on stdout answers the ping.
	s.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if result := replyResult(t, s.call("ping", "")); len(result) != 0 {
		t.Errorf("ping result = %v, want {}", result)
	}

	tools, _ := replyResult(t, s.call("tools/list", "{}"))["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["name"] != toolName {
		t.Fatalf("tools = %v, want exactly %s", tools, toolName)
	}
	if schema, _ := tools[0].(map[string]any)["inputSchema"].(map[string]any); schema["type"] != "object" {
		t.Errorf("inputSchema = %v", schema)
	}

	result := replyResult(t, s.call("tools/call", `{"name":"probe_ping","arguments":{}}`))
	content, _ := result["content"].([]any)
	if len(content) != 1 || content[0].(map[string]any)["type"] != "text" || result["isError"] != false {
		t.Errorf("tools/call result = %v", result)
	}

	if code, _, _ := replyError(t, s.call("tools/call", `{"name":"no_such_tool"}`)); code != codeInvalidParams {
		t.Errorf("unknown tool: code = %d, want %d", code, codeInvalidParams)
	}
	for _, method := range []string{"resources/list", "prompts/list", "no/such/method"} {
		if code, _, _ := replyError(t, s.call(method, "{}")); code != codeMethodNotFound {
			t.Errorf("%s: code = %d, want %d", method, code, codeMethodNotFound)
		}
	}
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}

	events := s.events()
	want := []string{"initialize", "notifications/initialized", "ping", "tools/list", "tools/call", "tools/call", "resources/list", "prompts/list", "no/such/method"}
	in := received(events)
	if got := methodsOf(in); !slices.Equal(got, want) {
		t.Errorf("recorded methods = %v, want %v", got, want)
	}
	if in[1].Kind != kindNotification {
		t.Errorf("notifications/initialized recorded as %s", in[1].Kind)
	}
	if in[4].ToolName != toolName {
		t.Errorf("tool_name = %q", in[4].ToolName)
	}
	// One reply per request, none for the notification.
	if got := len(sent(events)); got != len(want)-1 {
		t.Errorf("recorded %d replies, want %d", got, len(want)-1)
	}

	// The record brackets the run with start and exit, numbered in order.
	if events[0].Event != eventStart || events[len(events)-1].Event != eventExit {
		t.Fatalf("first and last events = %s, %s", events[0].Event, events[len(events)-1].Event)
	}
	if reason := events[len(events)-1].Exit.Reason; reason != "stdin_eof" {
		t.Errorf("exit reason = %q", reason)
	}
	for i, e := range events {
		if e.Seq != i+1 || e.Run != events[0].Run || e.PID != os.Getpid() {
			t.Errorf("event %d: seq %d, run %q, pid %d", i, e.Seq, e.Run, e.PID)
		}
		if _, err := time.Parse(time.RFC3339Nano, e.Time); err != nil {
			t.Errorf("event %d: time %q: %v", i, e.Time, err)
		}
	}
}

const discoverParams = `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"test-host","version":"9.8.7"},"io.modelcontextprotocol/clientCapabilities":{"elicitation":{}}}}`

func TestDiscoverError(t *testing.T) {
	tests := []struct {
		name        string
		flags       []string
		wantCode    int
		wantMessage string
		wantData    string // JSON, "" for none
	}{
		{"default is method not found", nil, -32601, "Method not found", ""},
		{"custom code", []string{"--discover-error-code", "-32603"}, -32603, "Method not found", ""},
		{
			"custom code, message and data",
			[]string{
				"--discover-error-code=-32022", "--discover-error-message", "unsupported protocol version",
				"--discover-error-data", `{ "supported": ["2025-11-25"], "requested": "2026-07-28" }`,
			},
			-32022, "unsupported protocol version", `{"requested":"2026-07-28","supported":["2025-11-25"]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := startSession(t, append(tt.flags, "--label", "discover test")...)
			code, message, data := replyError(t, s.call("server/discover", discoverParams))
			if code != tt.wantCode || message != tt.wantMessage {
				t.Errorf("error = %d %q, want %d %q", code, message, tt.wantCode, tt.wantMessage)
			}
			gotData := ""
			if data != nil {
				encoded, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				gotData = string(encoded)
			}
			if gotData != tt.wantData {
				t.Errorf("error data = %s, want %s", gotData, tt.wantData)
			}
			// The probe keeps serving: a host that falls back gets an answer.
			result := replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
			if result["protocolVersion"] != "2025-11-25" {
				t.Errorf("initialize after discover: %v", result)
			}
			if code := s.close(); code != exitOK {
				t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
			}

			events := s.events()
			m := received(events)[0]
			if m.Method != "server/discover" || m.MetaProtocolVersion != "2026-07-28" || m.ProtocolVersion != "" {
				t.Errorf("recorded message = %+v", m)
			}
			wantKeys := []string{"io.modelcontextprotocol/clientCapabilities", "io.modelcontextprotocol/clientInfo", "io.modelcontextprotocol/protocolVersion"}
			if !slices.Equal(m.MetaKeys, wantKeys) {
				t.Errorf("meta_keys = %v", m.MetaKeys)
			}
			if string(m.ClientInfo) != `{"name":"test-host","version":"9.8.7"}` || string(m.Capabilities) != `{"elicitation":{}}` {
				t.Errorf("client_info = %s, capabilities = %s", m.ClientInfo, m.Capabilities)
			}
			r := sent(events)[0]
			if r.Method != "server/discover" || r.ErrorCode == nil || *r.ErrorCode != tt.wantCode || r.ErrorMessage != tt.wantMessage {
				t.Errorf("recorded reply = %+v", r)
			}
			if events[0].Label != "discover test" || events[0].Start.Options.DiscoverErrorCode != tt.wantCode {
				t.Errorf("start record: label %q, options %+v", events[0].Label, events[0].Start.Options)
			}
		})
	}
}

func TestInvalidInput(t *testing.T) {
	s := startSession(t)
	tests := []struct {
		line     string
		wantKind string
		wantCode int
	}{
		{`this is not json`, kindInvalid, codeParseError},
		{`{"jsonrpc":"2.0","id":1,"method":`, kindInvalid, codeParseError},
		{`[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"ping"}]`, kindBatch, codeInvalidRequest},
		{`{"hello":"world"}`, kindInvalid, codeInvalidRequest},
		{`"just a string"`, kindInvalid, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":1,"method":42}`, kindInvalid, codeInvalidRequest},
	}
	for _, tt := range tests {
		s.send(tt.line)
		reply := s.recv()
		if id, has := reply["id"]; !has || id != nil {
			t.Errorf("%s: reply id = %v, want null", tt.line, reply["id"])
		}
		if code, _, _ := replyError(t, reply); code != tt.wantCode {
			t.Errorf("%s: code = %d, want %d", tt.line, code, tt.wantCode)
		}
	}
	// Empty lines are skipped, and a response from the host gets no reply:
	// the next line on stdout answers the ping.
	s.send("")
	s.send("   ")
	s.send(`{"jsonrpc":"2.0","id":7,"result":{}}`)
	s.send(`{"jsonrpc":"2.0","id":"abc","method":"ping"}`)
	if reply := s.recv(); reply["id"] != "abc" {
		t.Errorf("reply id = %v, want the string id of the request", reply["id"])
	}
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}

	in := received(s.events())
	if len(in) != len(tests)+2 {
		t.Fatalf("recorded %d messages, want %d", len(in), len(tests)+2)
	}
	for i, tt := range tests {
		if in[i].Kind != tt.wantKind {
			t.Errorf("%s: recorded as %s, want %s", tt.line, in[i].Kind, tt.wantKind)
		}
	}
	if in[2].BatchSize != 2 {
		t.Errorf("batch_size = %d", in[2].BatchSize)
	}
	if in[len(tests)].Kind != kindResponse || string(in[len(tests)+1].ID) != `"abc"` {
		t.Errorf("recorded tail = %+v, %+v", in[len(tests)], in[len(tests)+1])
	}
}

// TestNoValuesRecorded sends fake secrets through every channel the host
// controls and checks that neither the log nor stdout repeats them.
func TestNoValuesRecorded(t *testing.T) {
	home := t.TempDir()
	s := startSessionWith(t, sessionConfig{environ: []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + home,
		"GITHUB_TOKEN=" + dummySecret + "ENV1",
		"SOME_OTHER_VARIABLE=" + dummySecret + "ENV2",
	}})
	var stdout []string
	keep := func(reply map[string]any) {
		encoded, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		stdout = append(stdout, string(encoded))
	}
	keep(s.call("initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test-host","version":"1"},"extra":"`+dummySecret+`PARAM"}`))
	keep(s.call("tools/call", `{"name":"probe_ping","arguments":{"note":"`+dummySecret+`ARG"},"_meta":{"progressToken":"`+dummySecret+`META"}}`))
	keep(s.call("some/method", `{"value":"`+dummySecret+`OTHER"}`))
	s.send(`{"jsonrpc":"2.0","method":"notifications/custom","params":{"value":"` + dummySecret + `NOTIFY"}}`)
	s.send(`not json ` + dummySecret + `RAW`)
	keep(s.recv())
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}

	log, err := os.ReadFile(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), dummySecret) {
		t.Errorf("the log contains a fake secret:\n%s", log)
	}
	if strings.Contains(strings.Join(stdout, "\n"), dummySecret) {
		t.Errorf("stdout contains a fake secret:\n%s", strings.Join(stdout, "\n"))
	}
	if strings.Contains(s.stderr.String(), dummySecret) {
		t.Errorf("stderr contains a fake secret:\n%s", s.stderr)
	}

	// Names are recorded, so that one can tell what the host passed.
	events := s.events()
	start := events[0].Start
	if !slices.Equal(start.EnvNames, []string{"GITHUB_TOKEN", "HOME", "PATH", "SOME_OTHER_VARIABLE"}) {
		t.Errorf("env_names = %v", start.EnvNames)
	}
	if len(start.Env) != 2 || start.Env["PATH"] != "/usr/bin:/bin" || start.Env["HOME"] != home {
		t.Errorf("env = %v, want only PATH and HOME", start.Env)
	}
	in := received(events)
	if !slices.Equal(in[0].ParamKeys, []string{"capabilities", "clientInfo", "extra", "protocolVersion"}) {
		t.Errorf("initialize param_keys = %v", in[0].ParamKeys)
	}
	if !slices.Equal(in[1].ArgumentKeys, []string{"note"}) || !slices.Equal(in[1].MetaKeys, []string{"progressToken"}) {
		t.Errorf("tools/call: argument_keys = %v, meta_keys = %v", in[1].ArgumentKeys, in[1].MetaKeys)
	}
}

func TestRecordEnv(t *testing.T) {
	workspace := t.TempDir()
	s := startSessionWith(t, sessionConfig{
		environ: []string{
			"PATH=/usr/bin:/bin",
			"WORKSPACE_DIR=" + workspace,
			"NEGOTIATION_MODE=auto",
			"EMPTY_VALUE=",
			"UNLISTED=value",
			// Harmless names whose values are not paths or short words.
			"OPAQUE_VALUE=" + dummySecret + "RECORDENV",
			"LONG_WORD=abcdefghijklmnopqrstuvwxyz0123456789",
			"ENDPOINT=https://user:" + dummySecret + "@example.invalid/db",
		},
		flags: []string{
			"--record-env", "WORKSPACE_DIR", "--record-env", "NEGOTIATION_MODE", "--record-env", "EMPTY_VALUE",
			"--record-env", "NOT_SET", "--record-env", "PATH",
			"--record-env", "OPAQUE_VALUE", "--record-env", "LONG_WORD", "--record-env", "ENDPOINT",
		},
	})
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	start := s.events()[0].Start
	want := map[string]string{
		"PATH":             "/usr/bin:/bin",
		"WORKSPACE_DIR":    workspace,
		"NEGOTIATION_MODE": "auto",
		"EMPTY_VALUE":      "",
	}
	for name, value := range want {
		if got, ok := start.Env[name]; !ok || got != value {
			t.Errorf("env[%s] = %q (recorded: %v), want %q", name, got, ok, value)
		}
	}
	for _, name := range []string{"OPAQUE_VALUE", "LONG_WORD", "ENDPOINT"} {
		if got := start.Env[name]; !strings.HasPrefix(got, "<withheld: ") {
			t.Errorf("env[%s] = %q, want it withheld", name, got)
		}
	}
	if len(start.Env) != len(want)+3 {
		t.Errorf("env = %v", start.Env)
	}
	log, err := os.ReadFile(s.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), dummySecret) || strings.Contains(string(log), "abcdefghijklmnopqrstuvwxyz") {
		t.Errorf("the log contains a withheld value:\n%s", log)
	}
}

func TestLooksSecret(t *testing.T) {
	secret := []string{
		"GITHUB_TOKEN", "github_token", "OP_SERVICE_ACCOUNT_TOKEN", "AWS_SECRET_ACCESS_KEY", "API_KEY",
		"DB_PASSWORD", "SSH_AUTH_SOCK", "SESSION_COOKIE", "GOOGLE_APPLICATION_CREDENTIALS",
		// Reported in the review of PR #5.
		"GITHUB_PAT", "GH_PAT", "gh-pat", "OP_SESSION_my", "OP_SESSION_abcdef", "DATABASE_URL", "PGPASS",
		// More of the same kinds.
		"PGPASSWORD", "MYSQL_PWD", "REDIS_URL", "SENTRY_DSN", "DB_CONNECTION_STRING", "SIGNING_CERT",
		"TLS_PRIVATE", "ID_JWT", "NPM_CONFIG__AUTH", "ADMIN_PW", "UNLOCK_PIN", "ANTHROPIC_BASE_URL", "OPENAI_API_BASE",
		"SLACK_WEBHOOK", "HMAC_SIG", "AZURE_SAS", "WIFI_PSK",
	}
	for _, name := range secret {
		if !looksSecret(name) {
			t.Errorf("looksSecret(%q) = false", name)
		}
	}
	harmless := []string{
		"PATH", "PWD", "OLDPWD", "HOME", "CLAUDE_PROJECT_DIR", "CODEX_HOME", "CURSOR_TRACE_ID", "TERM_PROGRAM",
		"MCP_PROTOCOL_NEGOTIATION", "MCP_SDK_GENERATION", "WORKSPACE_DIR", "VSCODE_CWD",
	}
	for _, name := range harmless {
		if looksSecret(name) {
			t.Errorf("looksSecret(%q) = true", name)
		}
	}
	// No allowlisted name may look like a secret.
	for _, name := range envValueAllowlist {
		if looksSecret(name) {
			t.Errorf("allowlisted name %q looks like a secret", name)
		}
	}
}

func TestRecordableValue(t *testing.T) {
	dir := t.TempDir()
	recordable := []string{
		"", "1", "true", "auto", "legacy", "v2", "vscode", "2.1.300", "en-US",
		"/", dir, dir + "/sub/dir with space", dir + ":" + dir + "/bin", "/" + strings.TrimLeft(dir, "/") + "//x",
	}
	for _, value := range recordable {
		if !recordableValue(value) {
			t.Errorf("recordableValue(%q) = false", value)
		}
	}
	withheld := []string{
		dummySecret, "ghp_dummy", "gho_dummy", "sk-dummy", "xoxb-dummy", "eyJhbGciOi", "AKIADUMMY", "ops_dummy",
		"thirteenchars", "abcdefghijklmnopqrstuvwxyz0123456789", "two words", "a=b", "user@host", "a_b",
		"https://example.invalid/", "postgres://u:p@example.invalid/db", "relative/path", "~/path",
		// Opaque strings that merely begin with "/" (base64 can).
		"/Zm9vYmFyYmF6cXV4", "/no-such-top-level-dir-for-the-probe/x", dir + ":relative", dir + "::" + dir,
		dir + "\nsecond line",
	}
	for _, value := range withheld {
		if recordableValue(value) {
			t.Errorf("recordableValue(%q) = true", value)
		}
	}
}

// runOnce runs the probe to completion with an empty stdin.
func runOnce(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(&process{
		args:    append([]string{"mcp-host-probe"}, args...),
		environ: []string{"PATH=/usr/bin:/bin"},
		getwd:   func() (string, error) { return t.TempDir(), nil },
		stdin:   strings.NewReader(""),
		stdout:  &out,
		stderr:  &errOut,
		now:     time.Now,
	})
	return code, out.String(), errOut.String()
}

func TestUsageErrors(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	tests := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{"no command", nil, "Usage:"},
		{"unknown command", []string{"frobnicate"}, `unknown command "frobnicate"`},
		{"serve without --log", []string{"serve"}, "--log is required"},
		{"relative --log", []string{"serve", "--log", "probe.jsonl"}, "--log must be an absolute path"},
		{"unknown flag", []string{"serve", "--log", logPath, "--no-such-flag"}, "flag provided but not defined"},
		{"positional argument", []string{"serve", "--log", logPath, "extra"}, "unexpected arguments"},
		{"error code is not a number", []string{"serve", "--log", logPath, "--discover-error-code", "abc"}, "invalid value"},
		{"error data is not JSON", []string{"serve", "--log", logPath, "--discover-error-data", "{oops"}, "--discover-error-data is not valid JSON"},
		{"--record-env with a secret-looking name", []string{"serve", "--log", logPath, "--record-env", "GITHUB_TOKEN"}, "looks like a credential"},
		{"--record-env with a personal access token name", []string{"serve", "--log", logPath, "--record-env", "GH_PAT"}, "looks like a credential"},
		{"--record-env with a URL name", []string{"serve", "--log", logPath, "--record-env", "DATABASE_URL"}, "looks like a credential"},
		{"summary without a file", []string{"summary"}, "summary takes exactly one log file"},
		{"--linger above its bound", []string{"serve", "--log", logPath, "--linger", "61s"}, "--linger must be between 0 and 1m0s"},
		{"negative --linger", []string{"serve", "--log", logPath, "--linger", "-1s"}, "--linger must be between"},
		{"--initialize-delay above its bound", []string{"serve", "--log", logPath, "--initialize-delay", "11m"}, "--initialize-delay must be between"},
		{"--exit-after above its bound", []string{"serve", "--log", logPath, "--exit-after", "2h"}, "--exit-after must be between"},
		{"--initialize-delay is not a duration", []string{"serve", "--log", logPath, "--initialize-delay", "150"}, "invalid value"},
		{"--exit-code out of range", []string{"serve", "--log", logPath, "--exit-on-tool-call", "--exit-code", "126"}, "--exit-code must be between 0 and 125"},
		{"negative --exit-code", []string{"serve", "--log", logPath, "--exit-on-tool-call", "--exit-code", "-1"}, "--exit-code must be between 0 and 125"},
		{"negative --initialize-delay", []string{"serve", "--log", logPath, "--initialize-delay", "-1s"}, "--initialize-delay must be between"},
		{"negative --exit-after", []string{"serve", "--log", logPath, "--exit-after", "-1s"}, "--exit-after must be between"},
		{"--exit-max of zero", []string{"serve", "--log", logPath, "--exit-on-tool-call", "--exit-max", "0"}, "--exit-max must be between 1 and 20"},
		{"--exit-max above its bound", []string{"serve", "--log", logPath, "--exit-after", "1s", "--exit-max", "21"}, "--exit-max must be between 1 and 20"},
		{"--exit-code without a trigger", []string{"serve", "--log", logPath, "--exit-code", "3"}, "need --exit-after or --exit-on-tool-call"},
		{"--exit-max without a trigger", []string{"serve", "--log", logPath, "--exit-max", "2"}, "need --exit-after or --exit-on-tool-call"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runOnce(t, tt.args...)
			if code != exitUsage {
				t.Errorf("exit code = %d, want %d", code, exitUsage)
			}
			if stdout != "" {
				t.Errorf("stdout must stay empty, got %q", stdout)
			}
			if !strings.Contains(stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantStderr)
			}
		})
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Error("a usage error created the log file")
	}
}

// TestTimingFlagBoundsAccepted: the bounds themselves are accepted. The
// probe runs on an empty stdin, so it ends at once and no timer runs.
// (--linger 60s, which would wait, is covered by the linger tests.)
func TestTimingFlagBoundsAccepted(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	code, stdout, stderr := runOnce(t, "serve", "--log", logPath,
		"--initialize-delay", "10m", "--exit-after", "1h", "--exit-code", "125", "--exit-max", "20")
	if code != exitOK || stdout != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	opts := readLog(t, logPath)[0].Start.Options
	if opts.InitializeDelayMS != 600000 || opts.ExitAfterMS != 3600000 || opts.ExitCode == nil || *opts.ExitCode != 125 || opts.ExitMax != 20 {
		t.Errorf("options = %+v", opts)
	}
	code, _, stderr = runOnce(t, "serve", "--log", logPath, "--exit-on-tool-call", "--exit-code", "0", "--exit-max", "1")
	if code != exitOK {
		t.Errorf("lower bounds: code = %d, stderr = %q", code, stderr)
	}
}

func TestLogCannotBeOpened(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-directory", "probe.jsonl")
	code, stdout, stderr := runOnce(t, "serve", "--log", missing)
	if code != exitFailure || stdout != "" || !strings.Contains(stderr, "cannot open the log") {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestLogIsAppendedAndPrivate(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	for i := 0; i < 2; i++ {
		if code, stdout, stderr := runOnce(t, "serve", "--log", logPath, "--label", fmt.Sprint("run", i)); code != exitOK || stdout != "" {
			t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
	}
	events := readLog(t, logPath)
	var labels []string
	for _, e := range events {
		labels = append(labels, e.Label+":"+e.Event)
	}
	if want := []string{"run0:start", "run0:exit", "run1:start", "run1:exit"}; !slices.Equal(labels, want) {
		t.Errorf("events = %v, want %v", labels, want)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("log permissions = %o, want 600", perm)
	}
}

// writeExecutable creates an empty executable file. The tests never run it;
// the probe only looks at its metadata.
func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindInPath(t *testing.T) {
	first, second, empty := t.TempDir(), t.TempDir(), t.TempDir()
	firstOp := writeExecutable(t, first, "op")
	secondOp := writeExecutable(t, second, "op")
	secondGit := writeExecutable(t, second, "git")
	if err := os.WriteFile(filepath.Join(first, "docker"), nil, 0o644); err != nil { // not executable
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(first, "git"), 0o755); err != nil { // a directory, not a command
		t.Fatal(err)
	}
	sep := string(os.PathListSeparator)

	tests := []struct {
		pathList string
		name     string
		want     string
	}{
		{first + sep + second, "op", firstOp},
		{second + sep + first, "op", secondOp},
		{first + sep + second, "git", secondGit},
		{first + sep + second, "docker", ""},
		{empty, "op", ""},
		{"", "op", ""},
		{sep + "relative/dir" + sep + "." + sep + second, "op", secondOp},
		{filepath.Join(first, "no-such-dir") + sep + second, "git", secondGit},
	}
	for _, tt := range tests {
		if got := findInPath(tt.pathList, tt.name); got != tt.want {
			t.Errorf("findInPath(%q, %q) = %q, want %q", tt.pathList, tt.name, got, tt.want)
		}
	}
}

func TestSupplementPath(t *testing.T) {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	tests := []struct{ pathList, want string }{
		{"/usr/bin:/bin", "/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"},
		{"/usr/local/bin:/usr/bin", "/usr/local/bin:/usr/bin:/opt/homebrew/bin"},
		{"/opt/homebrew/bin:/usr/local/bin:/usr/bin", "/opt/homebrew/bin:/usr/local/bin:/usr/bin"},
		{"", "/opt/homebrew/bin:/usr/local/bin"},
	}
	for _, tt := range tests {
		if got := supplementPath(tt.pathList, dirs); got != tt.want {
			t.Errorf("supplementPath(%q) = %q, want %q", tt.pathList, got, tt.want)
		}
	}
}

func TestStartRecordLookup(t *testing.T) {
	inPath, supplement := t.TempDir(), t.TempDir()
	gitPath := writeExecutable(t, inPath, "git")
	opPath := writeExecutable(t, supplement, "op")
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	var stdout, stderr bytes.Buffer
	code := run(&process{
		args:           []string{"mcp-host-probe", "serve", "--log", logPath},
		environ:        []string{"PATH=" + inPath},
		getwd:          func() (string, error) { return "", fmt.Errorf("getwd failed") },
		stdin:          strings.NewReader(""),
		stdout:         &stdout,
		stderr:         &stderr,
		supplementDirs: []string{supplement},
		now:            time.Now,
	})
	if code != exitOK || stdout.Len() != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, &stdout, &stderr)
	}
	if !strings.Contains(stderr.String(), "recording to "+logPath) {
		t.Errorf("stderr = %q", &stderr)
	}
	start := readLog(t, logPath)[0].Start
	want := map[string]lookupInfo{
		"mcp-repo-relay": {},
		"git":            {Path: gitPath, WithSupplement: gitPath},
		"op":             {Path: "", WithSupplement: opPath},
		"docker":         {},
	}
	for name, wantInfo := range want {
		if got := start.Lookup[name]; got != wantInfo {
			t.Errorf("lookup[%s] = %+v, want %+v", name, got, wantInfo)
		}
	}
	if len(start.Lookup) != len(want) {
		t.Errorf("lookup = %v", start.Lookup)
	}
	if start.Cwd != "" || start.CwdError != "getwd failed" || start.RepoRootFromCwd != "" {
		t.Errorf("cwd = %q, cwd_error = %q, repo root = %q", start.Cwd, start.CwdError, start.RepoRootFromCwd)
	}
	// In-process streams are neither files nor pipes of the process.
	if start.Stdio["stdin"] != "other" || start.Stdio["stdout"] != "other" {
		t.Errorf("stdio = %v", start.Stdio)
	}
}

func TestRepoRootFrom(t *testing.T) {
	base := t.TempDir()
	checkout := filepath.Join(base, "checkout")
	worktree := filepath.Join(base, "worktree")
	deep := filepath.Join(checkout, "a", "b")
	for _, dir := range []string{filepath.Join(checkout, ".git"), deep, worktree} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// In a git worktree, .git is a file.
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ dir, want string }{
		{checkout, checkout},
		{deep, checkout},
		{worktree, worktree},
	}
	for _, tt := range tests {
		if got := repoRootFrom(tt.dir); got != tt.want {
			t.Errorf("repoRootFrom(%q) = %q, want %q", tt.dir, got, tt.want)
		}
	}
	// A directory outside any checkout. The temporary directory itself may
	// sit inside one (it does not on the machines this runs on), so only
	// check that the answer is not below base.
	if got := repoRootFrom(base); strings.HasPrefix(got, base) {
		t.Errorf("repoRootFrom(%q) = %q, want nothing at or below it", base, got)
	}
}

func TestSummary(t *testing.T) {
	cwd := t.TempDir()
	if err := os.Mkdir(filepath.Join(cwd, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startSessionWith(t, sessionConfig{cwd: cwd, flags: []string{"--label", "host A"}})
	replyError(t, s.call("server/discover", discoverParams))
	replyResult(t, s.call("initialize", fmt.Sprintf(initializeParams, "2025-11-25")))
	s.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	replyResult(t, s.call("tools/list", "{}"))
	if code := s.close(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, s.stderr)
	}
	// A second process in the same log: the host gave up after the error.
	var out, errOut bytes.Buffer
	code := run(&process{
		args:    []string{"mcp-host-probe", "serve", "--log", s.logPath, "--label", "host B", "--discover-error-code", "-32000"},
		environ: []string{"PATH=/usr/bin:/bin"},
		getwd:   func() (string, error) { return cwd, nil },
		stdin:   strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":` + discoverParams + "}\n"),
		stdout:  &out,
		stderr:  &errOut,
		now:     time.Now,
	})
	if code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, &errOut)
	}

	code, stdout, stderr := runOnce(t, "summary", s.logPath)
	if code != exitOK {
		t.Fatalf("summary: exit code = %d, stderr: %s", code, stderr)
	}
	blocks := strings.Split(strings.TrimSpace(stdout), "\n\n")
	if len(blocks) != 2 {
		t.Fatalf("summary has %d blocks, want 2:\n%s", len(blocks), stdout)
	}
	// Compare with the column padding collapsed.
	for i, block := range blocks {
		blocks[i] = strings.Join(strings.Fields(block), " ")
	}
	wantA := []string{
		"label: host A",
		"client: test-host 9.8.7",
		"first message: server/discover (_meta protocolVersion 2026-07-28)",
		"server/discover: answered with error -32601; next: initialize (protocolVersion 2025-11-25)",
		"initialize: requested 2025-11-25, answered 2025-11-25",
		"messages: server/discover, initialize, notifications/initialized, tools/list",
		"cwd: " + cwd + " repo root from cwd: " + cwd,
		"PATH: /usr/bin:/bin",
		"lookup op: (none)",
		"env values: PATH env names: PATH",
		"exit: stdin_eof after ",
	}
	for _, want := range wantA {
		if !strings.Contains(blocks[0], want) {
			t.Errorf("first block lacks %q:\n%s", want, blocks[0])
		}
	}
	wantB := []string{
		"label: host B",
		"server/discover: answered with error -32000; next: nothing (no further message in this run)",
	}
	for _, want := range wantB {
		if !strings.Contains(blocks[1], want) {
			t.Errorf("second block lacks %q:\n%s", want, blocks[1])
		}
	}
	if strings.Contains(blocks[1], "initialize:") {
		t.Errorf("second block reports an initialize that never happened:\n%s", blocks[1])
	}
}

// TestSummaryWithoutReplyRecord covers a host that kills the probe right
// after reading a reply: the request is recorded, the reply may not be.
func TestSummaryWithoutReplyRecord(t *testing.T) {
	events := []event{
		{Run: "1@t", Seq: 1, Event: eventStart, Start: &startInfo{}},
		{Run: "1@t", Seq: 2, Event: eventRecv, Message: &messageInfo{Kind: kindRequest, Method: methodDiscover, MetaProtocolVersion: "2026-07-28"}},
	}
	var out strings.Builder
	if err := writeSummary(&out, events); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"server/discover: the reply was not recorded; next: nothing (no further message in this run)",
		"exit: (no exit record",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, out.String())
		}
	}
}

func TestSummaryErrors(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.jsonl")
	broken := filepath.Join(dir, "broken.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("{\"event\":\"start\"}\nnot a record\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ path, wantStderr string }{
		{filepath.Join(dir, "missing.jsonl"), "no such file"},
		{empty, "has no records"},
		{broken, "record 2"},
	}
	for _, tt := range tests {
		code, stdout, stderr := runOnce(t, "summary", tt.path)
		if code != exitFailure || stdout != "" || !strings.Contains(stderr, tt.wantStderr) {
			t.Errorf("summary %s: code = %d, stdout = %q, stderr = %q", tt.path, code, stdout, stderr)
		}
	}
}
