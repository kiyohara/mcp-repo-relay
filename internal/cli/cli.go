// Package cli parses the command line and dispatches to subcommands.
//
// In relay mode stdout carries MCP JSON-RPC only, so everything diagnostic
// (usage, errors, logs) is written to stderr. Only subcommands whose purpose
// is to print a result (such as "version") write to stdout. The hub
// subcommand follows the same rule: it writes nothing to stdout.
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Exit codes (README §8). The hub subcommand has its own codes for the ways a
// hub can end; see the Exit* constants in hub.go.
const (
	ExitOK    = 0
	ExitError = 1 // configuration or precondition error, or a wrong command line
)

const usage = `Usage:
  mcp-repo-relay <name> [--root <dir>] [--config <file>]
  mcp-repo-relay ps
  mcp-repo-relay stop [<name>] [--root <dir>] [--all]
  mcp-repo-relay logs <name> [--root <dir>] [-f] [--raw]
  mcp-repo-relay doctor [<name>]
  mcp-repo-relay init <preset>
  mcp-repo-relay hub --config <file> --socket <path> [--name <n>]
      [--key <key>] [--lock-fd <n>] [--config-stdin --config-sha256 <hex>]
  mcp-repo-relay version
`

// errorPrefix starts every line of an error that the CLI prints.
const errorPrefix = "mcp-repo-relay: "

// Run executes the command line args (without the program name) and returns
// the process exit code. ctx bounds the work of the subcommand; the hub
// subcommand and relay mode also stop on SIGINT, SIGTERM and SIGHUP by
// themselves. stdin is read by relay mode, and by the hub subcommand with
// --config-stdin (main passes os.Stdin).
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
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
	case "hub":
		return runHub(ctx, args[1:], stdin, stderr)
	case "ps", "stop", "logs", "doctor":
		// The operation commands (docs/design/m3-lifecycle.md §7): their
		// exit codes are those of internal/ops (§7.6).
		return runOps(ctx, args, stdout, stderr)
	case "init":
		fmt.Fprintf(stderr, errorPrefix+"%q is not implemented yet\n", args[0])
		return ExitError
	default:
		// Anything else is a server name for relay mode, which refuses the
		// reserved names and the names that start with "-"
		// (docs/design/m2-relay.md §3.5).
		return runRelay(ctx, args, stdin, stdout, stderr)
	}
}
