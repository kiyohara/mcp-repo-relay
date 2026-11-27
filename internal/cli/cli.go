// Package cli parses the command line and dispatches to subcommands.
//
// In relay mode stdout carries MCP JSON-RPC only, so everything diagnostic
// (usage, errors) is written to stderr. Only subcommands whose purpose is to
// print a result (such as "version") write to stdout.
package cli

import (
	"fmt"
	"io"

	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Exit codes (README §8).
const (
	ExitOK    = 0
	ExitError = 1 // configuration or precondition error
)

const usage = `Usage:
  mcp-repo-relay <name> [--root <dir>] [--config <file>]
  mcp-repo-relay ps
  mcp-repo-relay stop [<name>] [--root <dir>] [--all]
  mcp-repo-relay logs <name> [--root <dir>] [-f]
  mcp-repo-relay doctor [<name>]
  mcp-repo-relay init <preset>
  mcp-repo-relay version
`

// Run executes the command line args (without the program name) and returns
// the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return ExitError
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintf(stdout, "mcp-repo-relay %s\n", version.String())
		return ExitOK
	case "help", "-h", "--help":
		fmt.Fprint(stderr, usage)
		return ExitOK
	case "ps", "stop", "logs", "doctor", "init", "hub":
		fmt.Fprintf(stderr, "mcp-repo-relay: %q is not implemented yet\n", args[0])
		return ExitError
	default:
		// Anything else is a server name for relay mode.
		fmt.Fprintln(stderr, "mcp-repo-relay: relay mode is not implemented yet")
		return ExitError
	}
}
