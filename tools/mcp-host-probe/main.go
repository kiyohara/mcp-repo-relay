// Command mcp-host-probe is a stdio MCP server that records how an MCP host
// starts it and what the host sends to it.
//
// It exists to answer the open questions of README §10 (D14), §11-2 and M4
// before the relay is designed: which message a host sends first
// ("initialize" or "server/discover"), which protocol version it announces,
// how it reacts when "server/discover" is answered with a JSON-RPC error, and
// with which working directory and PATH it starts a project-scoped server.
//
// It is a development tool, not part of the product. Everything lives in this
// one main package so that nothing can import it and it can never be linked
// into the mcp-repo-relay binary. It uses the standard library only.
//
// Like the relay, stdout carries MCP JSON-RPC only in serve mode. Diagnostics
// go to stderr and the record goes to the file named by --log. The record
// never holds the value of an environment variable outside a short allowlist;
// see record.go. Usage is described in docs/host-protocol-probe.md.
package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Exit codes.
const (
	exitOK      = 0
	exitFailure = 1 // the log or stdout could not be written, or stdin failed
	exitUsage   = 2 // unsupported command line
)

const usage = `Usage:
  mcp-host-probe serve --log <absolute path> [flags]
      Act as a stdio MCP server and append what happens to the log (JSON Lines).

      --label <text>                   copied into every record, to tell hosts apart
      --discover-error-code <int>      JSON-RPC error code for "server/discover" (default -32601)
      --discover-error-message <text>  error message for "server/discover" (default "Method not found")
      --discover-error-data <json>     optional "data" member of that error
      --initialize-version <version>   always answer "initialize" with this protocol version
                                       (default: echo 2024-11-05 .. 2025-11-25, otherwise 2025-11-25)
      --record-env <NAME>              also record the value of this environment variable (repeatable);
                                       names that look like credentials are refused, and a value is
                                       kept only when it is a path or a short word

  mcp-host-probe summary <log file>
      Print one block per recorded process: first message, versions, reaction to
      the "server/discover" error, working directory and PATH.
`

// process is everything the probe takes from its surroundings, so that tests
// can run it in-process with pipes and a fixed environment.
type process struct {
	args    []string // program name and arguments, like os.Args
	environ []string // "NAME=value" entries, like os.Environ()
	getwd   func() (string, error)
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	// signals delivers the signals that end serve mode. A nil channel means
	// that only the end of stdin ends it.
	signals <-chan os.Signal
	// supplementDirs are the directories the relay and the hub will append to
	// PATH (README §5.1, D20). They are only used to report where commands
	// would resolve; the probe never changes PATH and never runs anything.
	supplementDirs []string
	now            func() time.Time
}

// defaultSupplementDirs is the list of README §5.1, in that order.
var defaultSupplementDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func main() {
	os.Exit(run(realProcess(os.Args)))
}

// realProcess wires the probe to the real process. args are the program name
// and its arguments.
func realProcess(args []string) *process {
	// Without this, Go ends the process with SIGPIPE when stdout (or stderr)
	// is a pipe whose reader has gone, and the log would get no exit record.
	// Ignored, the write fails with EPIPE and serve mode records why it ends.
	signal.Ignore(syscall.SIGPIPE)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	return &process{
		args:           args,
		environ:        os.Environ(),
		getwd:          os.Getwd,
		stdin:          os.Stdin,
		stdout:         os.Stdout,
		stderr:         os.Stderr,
		signals:        signals,
		supplementDirs: defaultSupplementDirs,
		now:            time.Now,
	}
}

// run dispatches to the subcommand and returns the exit code.
func run(p *process) int {
	if len(p.args) < 2 {
		fmt.Fprint(p.stderr, usage)
		return exitUsage
	}
	switch p.args[1] {
	case "serve":
		return serve(p, p.args[2:])
	case "summary":
		return summary(p, p.args[2:])
	case "help", "-h", "--help":
		fmt.Fprint(p.stderr, usage)
		return exitOK
	default:
		fmt.Fprintf(p.stderr, "mcp-host-probe: unknown command %q\n\n%s", p.args[1], usage)
		return exitUsage
	}
}
