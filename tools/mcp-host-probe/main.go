// Command mcp-host-probe is a stdio MCP server that records how an MCP host
// starts it and what the host sends to it.
//
// It exists to answer the open questions of README §10 (D14), §11-2 and M4
// before the relay is designed: which message a host sends first
// ("initialize" or "server/discover"), which protocol version it announces,
// how it reacts when "server/discover" is answered with a JSON-RPC error, and
// with which working directory and PATH it starts a project-scoped server.
//
// Optional timing flags measure what the M2 relay design leaves to the host
// checks (docs/design/m2-relay.md §0.8): how long a host waits for the
// "initialize" reply (C3, --initialize-delay), how it stops a server and how
// long it waits after the first step (C7, --linger), and whether it restarts
// a server that ends on its own while in use (C8, --exit-after,
// --exit-on-tool-call, --exit-code, bounded by --exit-max).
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

    Timing (all off by default; without them the probe behaves as before):
      --initialize-delay <duration>    hold back the reply to the first "initialize" this long (max 10m);
                                       later messages wait and are answered in order, except
                                       "server/discover", which is answered at once
      --exit-after <duration>          end on its own this long after the first "initialize" reply (max 1h)
      --exit-on-tool-call              answer a call of the probe's tool with a relay-style error
                                       (-32603), then end on its own
      --exit-code <int>                exit code when ending on its own (default 3, the relay's
                                       "hub lost"; 0..125)
      --exit-max <n>                   end on its own only while the log holds fewer than n such ends
                                       with the same --label (default 3, max 20); stops a host that
                                       restarts the probe each time from looping forever
      --linger <duration>              after stdin ends or the first signal, stay alive this long
                                       (max 60s), record later signals and a heartbeat every 250ms

    How they combine:
      - --linger applies only when the host stops the probe (stdin ends, a signal); not when
        the probe ends on its own (--exit-after, --exit-on-tool-call) or on an error.
      - With --initialize-delay, --exit-after counts from the delayed reply.
      - With both --exit-after and --exit-on-tool-call, whichever comes first ends the probe.
      - The count of --exit-max stays in the log, per --label: a later check that reuses the
        log and the label may no longer end on its own. Use a fresh --label (or log) per check.
      - While a reply is held back (--initialize-delay), a heartbeat is recorded every second.

  mcp-host-probe summary <log file>
      Print one block per recorded process: first message, versions, reaction to
      the "server/discover" error, timing, working directory, PATH, and the values
      of HOME, TMPDIR, XDG_STATE_HOME, XDG_CONFIG_HOME, XDG_RUNTIME_DIR and
      CLAUDE_PROJECT_DIR (they hold the user name; mask it before sharing).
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
	// after starts a timer, like time.After. Tests pass a fake clock, so
	// that the timing flags run without real waits. nil means time.After.
	after func(time.Duration) <-chan time.Time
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
	// Room for several signals: with --linger, the probe records the signals
	// that follow the first one, and signal.Notify drops what does not fit.
	signals := make(chan os.Signal, 8)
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
		after:          time.After,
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
