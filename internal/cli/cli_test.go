package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"version"}, nil, &stdout, &stderr); code != ExitOK {
		t.Fatalf("exit code = %d, want %d", code, ExitOK)
	}
	if !strings.HasPrefix(stdout.String(), "mcp-repo-relay ") {
		t.Errorf("stdout = %q, want prefix %q", stdout.String(), "mcp-repo-relay ")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

// Diagnostics must never reach stdout: in relay mode it is reserved for MCP
// JSON-RPC. Relay mode itself (a server name as the first argument) is not
// run in the test process, since it points the standard logger elsewhere and
// catches signals for the whole process: TestRelayArgs runs it in the relay
// role.
func TestDiagnosticsGoToStderr(t *testing.T) {
	// Not "ps" (as before M3): it runs now, and in this process it would read
	// the state home of the environment of the test.
	for _, args := range [][]string{nil, {"--help"}, {"init"}, {"hub"}, {"hub", "--help"}} {
		var stdout, stderr bytes.Buffer
		Run(context.Background(), args, nil, &stdout, &stderr)
		if stdout.Len() != 0 {
			t.Errorf("args %q: stdout = %q, want empty", args, stdout.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("args %q: stderr is empty, want a message", args)
		}
	}
}

func TestUnimplementedFailsLoudly(t *testing.T) {
	for _, args := range [][]string{nil, {"init"}} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), args, nil, &stdout, &stderr); code != ExitError {
			t.Errorf("args %q: exit code = %d, want %d", args, code, ExitError)
		}
	}
}
