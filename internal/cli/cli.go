// Package cli parses the command line and dispatches to subcommands.
//
// In relay mode stdout carries MCP JSON-RPC only, so everything diagnostic
// (usage, errors, logs) is written to stderr. Only subcommands whose purpose
// is to print a result (such as "version") write to stdout. The hub
// subcommand follows the same rule: it writes nothing to stdout.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/kiyohara/mcp-repo-relay/internal/ops"
	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Exit codes (spec §8). The hub subcommand has its own codes for the ways a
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
		// The operation commands (docs/dev/design/m3-lifecycle/ §7): their
		// exit codes are those of internal/ops (§7.6).
		return runOps(ctx, args, stdout, stderr)
	case "init":
		// An operation command too: the exit codes of internal/ops
		// (docs/dev/design/m4-github-e2e/ §2.1).
		return runInit(ctx, args[1:], stdout, stderr)
	default:
		// Anything else is a server name for relay mode, which refuses the
		// reserved names and the names that start with "-"
		// (docs/dev/design/m2-relay/ §3.5).
		return runRelay(ctx, args, stdin, stdout, stderr)
	}
}

// initUsage is the usage of init (spec §8; docs/dev/design/m4-github-e2e/
// §2.1), with the names of the presets.
func initUsage() string {
	return `Usage:
  mcp-repo-relay init <preset>

Writes <preset>.toml.example into .config/mcp-repo-relay/ of the repository
(git rev-parse --show-toplevel), and tells the next steps. It never replaces
a file, and writes nothing else. Presets: ` + strings.Join(preset.Names(), ", ") + `
`
}

// parseInit reads the command line of init (the arguments after "init"): the
// preset first, then no flag but --help. ok is false when init does not run:
// --help (code ExitOK) or a mistake (code ExitError, with the problem and the
// usage on stderr). The arguments are not repeated in a message.
func parseInit(args []string, stderr io.Writer) (name string, code int, ok bool) {
	usageError := func(problem string) (string, int, bool) {
		fmt.Fprintln(stderr, errorPrefix+"init: "+problem)
		fmt.Fprint(stderr, initUsage())
		return "", ExitError, false
	}
	nameGiven := false
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, nameGiven = args[0], true
		args = args[1:]
	}
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, initUsage())
			return "", ExitOK, false
		}
		// The text of flag is not shown: it quotes the arguments.
		return usageError("the flags are not valid")
	}
	if flags.NArg() > 0 {
		return usageError("unexpected arguments")
	}
	if !nameGiven {
		return usageError("a preset is needed")
	}
	return name, ExitOK, true
}

// runInit runs init as runOps runs the other operation commands: the command
// line first (nothing else is done for a mistake or --help), then the
// standard logger pointed at a writer of one fixed line, the environment
// (procenv.CompletePath(os.Environ(), completeDirs), then CleanPath), and the
// working directory, in which git rev-parse runs.
func runInit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	name, code, ok := parseInit(args, stderr)
	if !ok {
		return code
	}
	// Set before anything can write there, and never restored.
	// slog.SetDefault is not used.
	log.SetOutput(relayLogWriter{w: stderr})
	env, _ := procenv.CleanPath(procenv.CompletePath(os.Environ(), completeDirs))
	// "" when the working directory cannot be told: ops.FindRoot says so.
	wd, _ := os.Getwd()
	return ops.Init(ctx, ops.Options{Env: env, Dir: wd, Stdout: stdout, Stderr: stderr}, ops.InitRequest{Preset: name})
}
