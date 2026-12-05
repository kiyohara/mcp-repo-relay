package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the hub subcommand with the owner check of the upstream's port
// (docs/design/m2-owner-check.md §8.3, the rows of cli). The hub process runs
// the real self-test, and starts the upstream as a child in a session of its
// own (StartExec); nothing here changes how the hub process is started.

// msgStoppedNotVerified is the fixed ERROR line of the hub when the check
// failed while it served (§6.3, 4; a contract with the relay), as the text
// handler of the subcommand writes it.
const msgStoppedNotVerified = `level=ERROR msg="the upstream was stopped because its port could not be verified"` + "\n"

// TestHubNotVerified: the check fails while the hub serves (the upstream
// closes its listener and lives on): the request gets 502
// upstream_not_verified, and the hub ends with exit code 3 (README §10 D56),
// after its cleanup, with the fixed ERROR line and no piece of the token.
func TestHubNotVerified(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "close")
	s := newHubSetup(t, `, "-close-after", `+strconv.Quote(gate))
	p := s.startReady()

	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !p.waitStderr(upstreamRoleArg+": closed", 10*time.Second) {
		t.Fatalf("the upstream did not close its listener; stderr:\n%s", p.stderr.String())
	}
	client := unixClient(s.sock)
	defer client.CloseIdleConnections()
	resp, err := client.Post("http://hub/mcp", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if code := resp.Header.Get("X-Relay-Error"); resp.StatusCode != http.StatusBadGateway || code != "upstream_not_verified" {
		t.Errorf("POST /mcp: status %d, X-Relay-Error %q; want 502 and upstream_not_verified", resp.StatusCode, code)
	}

	if code := p.wait(); code != ExitUpstreamExited {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitUpstreamExited, p.stderr.String())
	}
	p.requireClean()
	requireErrorLines(t, p.stderr.String(), false)
	if !strings.Contains(p.stderr.String(), msgStoppedNotVerified) {
		t.Errorf("stderr has no line ending in %q; stderr:\n%s", msgStoppedNotVerified, p.stderr.String())
	}
	// The last line says why the hub ended: the upstream was stopped, not
	// that it exited (the words of the fixed line, then the failed check).
	if !strings.Contains(p.stderr.String(), "\n"+lastLineStoppedNotVerified) {
		t.Errorf("stderr has no line starting with %q; stderr:\n%s", lastLineStoppedNotVerified, p.stderr.String())
	}
	if strings.Contains(p.stderr.String(), "the upstream exited while the hub was running") {
		t.Errorf("stderr says that the upstream exited; stderr:\n%s", p.stderr.String())
	}
	requireNoSocket(t, s.sock)
}

// lastLineStoppedNotVerified is the start of the hub's last line (its error)
// after a check failed while it served.
const lastLineStoppedNotVerified = "mcp-repo-relay: the upstream was stopped because its port could not be verified: the listener on 127.0.0.1:"

// flowConfig is an exec upstream that is the fake upstream (an MCP server),
// with the token from an env: reference.
const flowConfig = `
[upstream]
kind = "exec"
command = @EXE@
args = ["` + fakeupstream.ChildArg + `", "http", "--listen-host", "127.0.0.1", "--port", "${port}"]
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[secrets]
TOKEN = "env:` + tokenEnv + `"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"

[inject.env]
` + fakeupstream.EnvExpectedAuthorization + ` = "Bearer ${secrets.TOKEN}"
` + fakeupstream.EnvMaxLifetime + ` = "60s"
` + raceexit.Name + ` = "` + raceexit.Value + `"
`

// TestHubFlow is the flow of the completion criterion through a hub process,
// with the owner check in place: initialize, tools/list and tools/call reach
// the fake upstream with the injected Authorization. The hub then stops on
// SIGTERM with 0, and leaves no socket.
func TestHubFlow(t *testing.T) {
	t.Parallel()
	s := newHubSetup(t, "")
	s.writeConfig(strings.ReplaceAll(flowConfig, "@EXE@", strconv.Quote(fakeupstream.Executable(t))))
	p := s.startReady()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	httpClient := unixClient(s.sock)
	defer httpClient.CloseIdleConnections()
	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             "http://hub/mcp",
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		t.Fatalf("initialize through the hub: %v; stderr:\n%s", err, p.stderr.String())
	}
	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("tools/list through the hub: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != fakeupstream.ToolName {
		t.Errorf("tools/list returned %d tools, want only %s", len(tools.Tools), fakeupstream.ToolName)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: fakeupstream.ToolName})
	if err != nil || res.IsError {
		t.Fatalf("tools/call through the hub: %v (error result: %v)", err, res != nil && res.IsError)
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var echo fakeupstream.EchoResult
	if err := json.Unmarshal(data, &echo); err != nil {
		t.Fatal(err)
	}
	if !echo.Authorization.MatchesExpected {
		t.Error("the upstream did not get the injected Authorization")
	}
	_ = session.Close()

	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
	if strings.Contains(p.stderr.String(), "could not be verified") {
		t.Errorf("the owner check failed; stderr:\n%s", p.stderr.String())
	}
}
