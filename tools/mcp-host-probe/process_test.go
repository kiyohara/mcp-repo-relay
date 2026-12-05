package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// childCommand prepares the test binary to run as the probe (see TestMain) in
// dir, with exactly the given environment, and returns it with its log path.
// The environment is never inherited from the test process (README §14.1).
func childCommand(t *testing.T, dir string, env []string, flags ...string) (*exec.Cmd, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	return childCommandWithLog(t, dir, env, logPath, flags...), logPath
}

// childCommandWithLog is childCommand with a given log, so that several
// children can share one.
func childCommandWithLog(t *testing.T, dir string, env []string, logPath string, flags ...string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, append([]string{childArg, "serve", "--log", logPath}, flags...)...)
	cmd.Dir = dir
	cmd.Env = env
	return cmd
}

// syncBuffer collects the stderr of a child. The test may read it while the
// child runs, and wait for a text to appear, without sleeping.
type syncBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	changed chan struct{}
}

func newSyncBuffer() *syncBuffer {
	return &syncBuffer{changed: make(chan struct{}, 1)}
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n, err := b.buf.Write(p)
	b.mu.Unlock()
	select {
	case b.changed <- struct{}{}:
	default:
	}
	return n, err
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitFor returns once the buffer contains text.
func (b *syncBuffer) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for !strings.Contains(b.String(), text) {
		select {
		case <-b.changed:
		case <-deadline:
			t.Fatalf("stderr of the probe process never contained %q: %s", text, b)
		}
	}
}

// child is a probe process driven through its stdio.
type child struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	// stdoutPipe is the read end behind stdout; closing it makes the next
	// write of the probe fail.
	stdoutPipe io.Closer
	stderr     *syncBuffer
	logPath    string
}

func startChild(t *testing.T, dir string, env []string, flags ...string) *child {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "probe.jsonl")
	return startChildWithLog(t, dir, env, logPath, flags...)
}

func startChildWithLog(t *testing.T, dir string, env []string, logPath string, flags ...string) *child {
	t.Helper()
	cmd := childCommandWithLog(t, dir, env, logPath, flags...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := newSyncBuffer()
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		// A race in the probe does not always fail the test on its own
		// (raceexit).
		raceexit.RequireNoReport(t, "stderr of the probe process", stderr.String())
	})
	return &child{t: t, cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout), stdoutPipe: stdout, stderr: stderr, logPath: logPath}
}

// initialize performs the initialize request and returns the raw reply line.
// When it returns, the probe is known to be up and reading.
func (c *child) initialize() string {
	c.t.Helper()
	request := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` + fmt.Sprintf(initializeParams, "2025-11-25") + "}\n"
	if _, err := io.WriteString(c.stdin, request); err != nil {
		c.t.Fatal(err)
	}
	line, err := c.stdout.ReadString('\n')
	if err != nil {
		c.t.Fatalf("no reply from the probe process: %v; stderr: %s", err, c.stderr)
	}
	if !strings.Contains(line, `"protocolVersion":"2025-11-25"`) {
		c.t.Fatalf("unexpected initialize reply: %s", line)
	}
	return line
}

// wait returns the exit code, or -1 when a signal ended the process.
func (c *child) wait() int {
	c.t.Helper()
	done := make(chan struct{})
	go func() {
		_ = c.cmd.Wait() // the exit status is read from ProcessState below
		close(done)
	}()
	select {
	case <-done:
		return c.cmd.ProcessState.ExitCode()
	case <-time.After(30 * time.Second):
		c.t.Fatalf("the probe process did not exit; stderr: %s", c.stderr)
		return -1
	}
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func TestChildStartRecord(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "pkg", "deep")
	for _, dir := range []string{filepath.Join(root, ".git"), sub} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin, home := t.TempDir(), t.TempDir()
	// Empty files that are never run: the probe only resolves the names.
	opPath := writeExecutable(t, bin, "op")
	gitPath := writeExecutable(t, bin, "git")
	env := []string{
		"PATH=" + bin,
		"HOME=" + home,
		"CLAUDE_PROJECT_DIR=" + root,
		"PROBE_TEST_TOKEN=" + dummySecret + "CHILD",
	}

	c := startChild(t, sub, env, "--label", "child")
	reply := c.initialize()
	if err := c.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(); code != exitOK {
		t.Fatalf("exit code = %d, stderr: %s", code, c.stderr)
	}

	log, err := os.ReadFile(c.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), dummySecret) || strings.Contains(reply, dummySecret) || strings.Contains(c.stderr.String(), dummySecret) {
		t.Errorf("a fake secret from the environment leaked; log:\n%s", log)
	}

	events := readLog(t, c.logPath)
	start := events[0].Start
	if events[0].Event != eventStart || start == nil {
		t.Fatalf("first event = %+v", events[0])
	}
	// The working directory may be reported through a symlink (macOS puts
	// temporary directories under /var, a symlink to /private/var).
	if got := resolved(t, start.Cwd); got != resolved(t, sub) {
		t.Errorf("cwd = %q, want %q", start.Cwd, sub)
	}
	if got := resolved(t, start.RepoRootFromCwd); got != resolved(t, root) {
		t.Errorf("repo_root_from_cwd = %q, want %q", start.RepoRootFromCwd, root)
	}
	if start.Env["PATH"] != bin || start.Env["HOME"] != home || start.Env["CLAUDE_PROJECT_DIR"] != root {
		t.Errorf("env = %v", start.Env)
	}
	if _, recorded := start.Env["PROBE_TEST_TOKEN"]; recorded {
		t.Error("the value of a variable outside the allowlist was recorded")
	}
	if !slices.Contains(start.EnvNames, "PROBE_TEST_TOKEN") {
		t.Errorf("env_names = %v, want the name of every variable", start.EnvNames)
	}
	if got := start.Lookup["op"].Path; got != opPath {
		t.Errorf("lookup op = %q, want %q", got, opPath)
	}
	if got := start.Lookup["git"]; got.Path != gitPath || got.WithSupplement != gitPath {
		t.Errorf("lookup git = %+v, want %q", got, gitPath)
	}
	if got := start.Lookup["docker"].Path; got != "" {
		t.Errorf("lookup docker = %q, want none in a PATH without it", got)
	}
	for _, stream := range []string{"stdin", "stdout", "stderr"} {
		if start.Stdio[stream] != "pipe" {
			t.Errorf("stdio[%s] = %q, want pipe", stream, start.Stdio[stream])
		}
	}
	if len(start.Argv) < 2 || start.Argv[1] != "serve" || start.Executable == "" || start.PPID != os.Getpid() {
		t.Errorf("argv = %v, executable = %q, ppid = %d (test pid %d)", start.Argv, start.Executable, start.PPID, os.Getpid())
	}
	if events[0].PID != c.cmd.Process.Pid || events[0].Label != "child" {
		t.Errorf("pid = %d (want %d), label = %q", events[0].PID, c.cmd.Process.Pid, events[0].Label)
	}
	if last := events[len(events)-1]; last.Event != eventExit || last.Exit.Reason != "stdin_eof" {
		t.Errorf("last event = %+v", last)
	}
	if !strings.Contains(c.stderr.String(), "recording to "+c.logPath) {
		t.Errorf("stderr = %q", c.stderr)
	}
}

func TestChildSignals(t *testing.T) {
	tests := []struct {
		signal     syscall.Signal
		wantReason string
	}{
		{syscall.SIGTERM, "signal: terminated"},
		{syscall.SIGINT, "signal: interrupt"},
		{syscall.SIGHUP, "signal: hangup"},
	}
	for _, tt := range tests {
		t.Run(tt.wantReason, func(t *testing.T) {
			// The probe exits with 0 here: GORACE turns off its sleep at
			// exit under the race detector (raceexit).
			c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry})
			c.initialize()
			if err := c.cmd.Process.Signal(tt.signal); err != nil {
				t.Fatal(err)
			}
			if code := c.wait(); code != exitOK {
				t.Fatalf("exit code = %d, stderr: %s", code, c.stderr)
			}
			events := readLog(t, c.logPath)
			if last := events[len(events)-1]; last.Event != eventExit || last.Exit.Reason != tt.wantReason {
				t.Errorf("last event = %+v, exit = %+v", last, last.Exit)
			}
		})
	}
}

// TestChildKilled checks what the record looks like when the host kills the
// probe outright: there is no exit record, and the summary says so.
func TestChildKilled(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	c.initialize()
	if err := c.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(); code != -1 {
		t.Fatalf("exit code = %d, want -1 (killed by a signal)", code)
	}
	// The kill can land between the reply on stdout and its record, so the
	// reply may or may not be in the log. The request is, the exit is not.
	events := readLog(t, c.logPath)
	if got := methodsOf(received(events)); !slices.Equal(got, []string{"initialize"}) {
		t.Errorf("recorded methods = %v, want the initialize request", got)
	}
	for _, e := range events {
		if e.Event == eventExit {
			t.Errorf("a killed process left an exit record: %+v", e.Exit)
		}
	}
	code, stdout, stderr := runOnce(t, "summary", c.logPath)
	if code != exitOK || !strings.Contains(stdout, "(no exit record") || !strings.Contains(stdout, "requested 2025-11-25, ") {
		t.Errorf("summary: code = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}
}

// TestChildStdoutClosed checks the end of a probe whose reader has gone: the
// host closed its end of stdout but still writes requests. The write fails,
// and the probe must say so in the log instead of dying silently of SIGPIPE.
func TestChildStdoutClosed(t *testing.T) {
	c := startChild(t, t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	c.initialize()
	if err := c.stdoutPipe.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(c.stdin, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	if code := c.wait(); code != exitFailure {
		t.Fatalf("exit code = %d, want %d (not a signal); stderr: %s", code, exitFailure, c.stderr)
	}
	const wantReason = "error: cannot write to stdout"
	events := readLog(t, c.logPath)
	last := events[len(events)-1]
	if last.Event != eventExit || !strings.HasPrefix(last.Exit.Reason, wantReason) {
		t.Errorf("last event = %+v, exit = %+v", last, last.Exit)
	}
	// The ping was received and recorded; its reply was never written.
	if got := methodsOf(received(events)); !slices.Equal(got, []string{"initialize", "ping"}) {
		t.Errorf("recorded methods = %v", got)
	}
	if replies := sent(events); len(replies) != 1 || replies[0].Method != "initialize" {
		t.Errorf("recorded replies = %+v, want only the initialize reply", replies)
	}
	if !strings.Contains(c.stderr.String(), wantReason) {
		t.Errorf("stderr = %q", c.stderr)
	}
	code, stdout, stderr := runOnce(t, "summary", c.logPath)
	if code != exitOK || !strings.Contains(stdout, wantReason) {
		t.Errorf("summary: code = %d, stderr = %q, stdout:\n%s", code, stderr, stdout)
	}
}

// TestSDKClient connects the client of the MCP Go SDK v1.8.0 to the probe
// over stdio. That client speaks protocol 2026-07-28 by default: it sends
// "server/discover" first and falls back to "initialize" when the server
// answers with an error. It stands in for a real MCP host here, and shows
// that the answers of the probe are good enough for an independent client.
func TestSDKClient(t *testing.T) {
	const discover, initialize, initialized = "server/discover", "initialize", "notifications/initialized"
	tests := []struct {
		name    string
		flags   []string
		version string // protocol version the client is pinned to; "" for its default
		// wantHandshake is the sequence of messages up to the first tool request.
		wantHandshake []string
	}{
		{"default error (-32601)", nil, "", []string{discover, initialize, initialized}},
		{"invalid request (-32600)", []string{"--discover-error-code", "-32600"}, "", []string{discover, initialize, initialized}},
		{"internal error (-32603)", []string{"--discover-error-code", "-32603"}, "", []string{discover, initialize, initialized}},
		{"server error (-32000)", []string{"--discover-error-code", "-32000"}, "", []string{discover, initialize, initialized}},
		{"unsupported protocol version (-32022) without data", []string{"--discover-error-code", "-32022"}, "", []string{discover, initialize, initialized}},
		{
			"unsupported protocol version (-32022) listing legacy versions only",
			[]string{"--discover-error-code", "-32022", "--discover-error-data", `{"supported":["2025-11-25","2025-06-18"],"requested":"2026-07-28"}`},
			"", []string{discover, initialize, initialized},
		},
		{
			// The data claims that 2026-07-28 is supported, so the SDK asks
			// once more before it gives up on discovery.
			"unsupported protocol version (-32022) listing 2026-07-28",
			[]string{"--discover-error-code", "-32022", "--discover-error-data", `{"supported":["2026-07-28"],"requested":"2026-07-28"}`},
			"", []string{discover, discover, initialize, initialized},
		},
		{"client pinned to 2025-11-25", nil, "2025-11-25", []string{initialize, initialized}},
		{"client pinned to 2025-06-18", nil, "2025-06-18", []string{initialize, initialized}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			// The probe exits with 0 at the end: GORACE turns off its sleep
			// at exit under the race detector (raceexit).
			cmd, logPath := childCommand(t, t.TempDir(), []string{"PATH=/usr/bin:/bin", raceexit.Entry}, tt.flags...)
			client := mcp.NewClient(&mcp.Implementation{Name: "probe-test-client", Version: "1.2.3"}, nil)
			var opts *mcp.ClientSessionOptions
			if tt.version != "" {
				opts = &mcp.ClientSessionOptions{ProtocolVersion: tt.version}
			}
			session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, opts)
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			wantVersion := "2025-11-25"
			if tt.version != "" {
				wantVersion = tt.version
			}
			if got := session.InitializeResult().ProtocolVersion; got != wantVersion {
				t.Errorf("negotiated protocol version = %q, want %q", got, wantVersion)
			}
			tools, err := session.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("tools/list: %v", err)
			}
			if len(tools.Tools) != 1 || tools.Tools[0].Name != toolName {
				t.Errorf("tools = %+v", tools.Tools)
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName})
			if err != nil {
				t.Fatalf("tools/call: %v", err)
			}
			if text, ok := result.Content[0].(*mcp.TextContent); !ok || result.IsError || !strings.Contains(text.Text, "recorded") {
				t.Errorf("tools/call result = %+v", result)
			}
			if err := session.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}

			events := readLog(t, logPath)
			in := received(events)
			want := append(slices.Clone(tt.wantHandshake), "tools/list", "tools/call")
			if got := methodsOf(in); !slices.Equal(got, want) {
				t.Fatalf("recorded methods = %v, want %v", got, want)
			}
			first := in[0]
			if !strings.Contains(string(first.ClientInfo), `"probe-test-client"`) {
				t.Errorf("client_info of the first message = %s", first.ClientInfo)
			}
			if first.Method == discover && first.MetaProtocolVersion != "2026-07-28" {
				t.Errorf("server/discover: meta_protocol_version = %q", first.MetaProtocolVersion)
			}
			for _, m := range in {
				if m.Method == initialize && m.ProtocolVersion != wantVersion {
					t.Errorf("initialize: protocol_version = %q, want %q", m.ProtocolVersion, wantVersion)
				}
			}
			if last := events[len(events)-1]; last.Event != eventExit || last.Exit.Reason != "stdin_eof" {
				t.Errorf("last event = %+v", last)
			}
		})
	}
}
