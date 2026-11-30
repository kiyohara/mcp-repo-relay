package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"version"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("exit code = %d, want %d", code, ExitOK)
	}
	if !strings.HasPrefix(stdout.String(), "mcp-repo-relay ") {
		t.Errorf("stdout = %q, want prefix %q", stdout.String(), "mcp-repo-relay ")
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

// Diagnostics must never reach stdout: in relay mode it is reserved for MCP JSON-RPC.
func TestDiagnosticsGoToStderr(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"ps"}, {"hub"}, {"hub", "--help"}, {"github"}} {
		var stdout, stderr bytes.Buffer
		Run(context.Background(), args, &stdout, &stderr)
		if stdout.Len() != 0 {
			t.Errorf("args %q: stdout = %q, want empty", args, stdout.String())
		}
		if stderr.Len() == 0 {
			t.Errorf("args %q: stderr is empty, want a message", args)
		}
	}
}

func TestUnimplementedFailsLoudly(t *testing.T) {
	for _, args := range [][]string{nil, {"ps"}, {"github"}} {
		var stdout, stderr bytes.Buffer
		if code := Run(context.Background(), args, &stdout, &stderr); code != ExitError {
			t.Errorf("args %q: exit code = %d, want %d", args, code, ExitError)
		}
	}
}
