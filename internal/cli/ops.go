package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/ops"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// The usage of each operation command (spec §8; docs/dev/design/m3-lifecycle/
// §3.5).
const (
	psUsage = `Usage:
  mcp-repo-relay ps

Lists the hubs of the state home that may run, what earlier hubs may have
left, and the records that could not be used. Runs neither git nor docker.
`
	stopUsage = `Usage:
  mcp-repo-relay stop [<name>] [--root <dir>] [--all]

Asks the hubs of the repository (or of the server <name>) to stop.

  --root <dir>  the repository root (default: git rev-parse --show-toplevel)
  --all         every hub of the state home; not with <name> or --root
`
	logsUsage = `Usage:
  mcp-repo-relay logs <name> [--root <dir>] [-f] [--raw]

Shows the lines that the hub of the server <name> wrote itself.

  --root <dir>  the repository root (default: git rev-parse --show-toplevel)
  -f            follow the log until SIGINT or SIGTERM
  --raw         show all of the log, the output of the upstream included
`
	doctorUsage = `Usage:
  mcp-repo-relay doctor [<name>]

Checks what the servers of the repository (or the server <name>) need, and
what earlier hubs may have left. Starts no hub, upstream, container or op.
`
)

// opsRequest is a command line of an operation command, read.
type opsRequest struct {
	command string // "ps", "stop", "logs" or "doctor"
	sel     ops.Selection
	follow  bool // logs -f
	raw     bool // logs --raw
}

// runOps runs the operation command args[0] (ps, stop, logs, doctor) as
// main does: it reads the command line, points the standard logger at a
// writer that writes one fixed line (as relay mode does: a library may quote
// there bytes of a hub's answer; D34, D71), builds the environment once
// (procenv.CompletePath(os.Environ(), completeDirs), then CleanPath; §7.1,
// §8), and runs the command of internal/ops. logs -f ends on SIGINT and
// SIGTERM with the code of logs; the other commands keep the default
// handling of the signals.
func runOps(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	req, code, ok := parseOps(args, stderr)
	if !ok {
		return code
	}
	// Set before anything can write there, and never restored.
	// slog.SetDefault is not used.
	log.SetOutput(relayLogWriter{w: stderr})
	env, _ := procenv.CleanPath(procenv.CompletePath(os.Environ(), completeDirs))
	// "" when the working directory cannot be told: the commands that need it
	// say so.
	wd, _ := os.Getwd()
	if req.follow {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		// A stdout that nobody reads must not keep logs -f from ending.
		stdout = &cancelWriter{ctx: ctx, w: stdout}
	}
	return dispatchOps(ctx, req, ops.Options{Env: env, Dir: wd, Stdout: stdout, Stderr: stderr})
}

// cancelWriter passes each write on to w, and returns when w has taken it or
// when ctx ends, whichever comes first (logs -f: SIGINT and SIGTERM end it
// even while its stdout is not read). After the end of ctx a write that w
// has not taken goes on in its goroutine, with its own copy of the bytes;
// nothing waits for it, and every later write fails at once.
//
// The rule: a canceled writer is used only when the process ends soon after
// (the command returns its code and the process exits, which ends that
// goroutine too). The write that hangs is not itself canceled, since an
// io.Writer has no way to be, and the chunk being written when ctx ends may
// never reach w. Nothing is added to make stdout a cancelable writer.
type cancelWriter struct {
	ctx context.Context
	w   io.Writer
}

func (c *cancelWriter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	type result struct {
		n   int
		err error
	}
	data := slices.Clone(p)
	done := make(chan result, 1)
	go func() {
		n, err := c.w.Write(data)
		done <- result{n, err}
	}()
	select {
	case r := <-done:
		return r.n, r.err
	case <-c.ctx.Done():
		return 0, c.ctx.Err()
	}
}

// dispatchOps runs the command of req with o.
func dispatchOps(ctx context.Context, req opsRequest, o ops.Options) int {
	switch req.command {
	case "ps":
		return ops.PS(ctx, o)
	case "logs":
		return ops.Logs(ctx, o, ops.LogsRequest{Selection: req.sel, Follow: req.follow, Raw: req.raw})
	case "doctor":
		return ops.Doctor(ctx, o, ops.DoctorRequest{Name: req.sel.Name})
	}
	// stop: the targets first, then the body (P7b).
	t, problem := ops.Select(ctx, o, req.sel)
	if problem != "" {
		fmt.Fprintln(o.Stderr, errorPrefix+"stop: "+problem)
		return ExitError
	}
	return ops.Stop(ctx, o, t)
}

// parseOps reads the command line of an operation command (§3.5). ok is false
// when the command does not run: --help (code ExitOK) or a mistake (code
// ExitError, with the problem and the usage on stderr). The arguments are not
// repeated in a message, but a server name (a mistake of its form is shown
// with %q, as in relay mode).
func parseOps(args []string, stderr io.Writer) (req opsRequest, code int, ok bool) {
	req.command = args[0]
	rest := args[1:]
	usage := map[string]string{"ps": psUsage, "stop": stopUsage, "logs": logsUsage, "doctor": doctorUsage}[req.command]
	usageError := func(problem string) (opsRequest, int, bool) {
		fmt.Fprintln(stderr, errorPrefix+req.command+": "+problem)
		fmt.Fprint(stderr, usage)
		return opsRequest{}, ExitError, false
	}
	nameError := func(name string) (opsRequest, int, bool) {
		if slices.Contains(state.Reserved, name) {
			fmt.Fprintf(stderr, errorPrefix+"%s: %q is a reserved name and cannot be a server name\n", req.command, name)
		} else {
			fmt.Fprintf(stderr, errorPrefix+"%s: %q is not a valid server name: letters, digits, \"_\", \".\" and \"-\", starting with a letter or a digit, at most 63 bytes\n", req.command, name)
		}
		return opsRequest{}, ExitError, false
	}

	// The server name comes first, when there is one. It is checked after
	// the flags: --help shows the usage whatever comes before it, and a
	// help-like word that a flag takes as its value (--root --help) is that
	// value, not a request for the usage.
	// nameGiven tells an empty argument ("") from no argument: a name that
	// is given is checked, even when it is empty, so that "" never widens
	// the selection to the whole repository.
	name, nameGiven := "", false
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") && req.command != "ps" {
		name, nameGiven = rest[0], true
		rest = rest[1:]
	}

	flags := flag.NewFlagSet(req.command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var rootFlag *string
	var allFlag, followFlag, rawFlag *bool
	switch req.command {
	case "stop":
		rootFlag = flags.String("root", "", "repository root")
		allFlag = flags.Bool("all", false, "every hub of the state home")
	case "logs":
		rootFlag = flags.String("root", "", "repository root")
		followFlag = flags.Bool("f", false, "follow")
		rawFlag = flags.Bool("raw", false, "all of the log")
	}
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, usage)
			return opsRequest{}, ExitOK, false
		}
		// The text of flag is not shown: it quotes the arguments.
		return usageError("the flags are not valid")
	}
	if flags.NArg() > 0 {
		return usageError("unexpected arguments")
	}
	if nameGiven && !state.ValidName(name) {
		return nameError(name)
	}
	req.sel.Name = name
	if req.command == "logs" && name == "" {
		return usageError("a server name is needed")
	}
	rootSet := false
	flags.Visit(func(f *flag.Flag) { rootSet = rootSet || f.Name == "root" })
	if rootFlag != nil {
		if rootSet && *rootFlag == "" {
			return usageError("--root must not be empty")
		}
		req.sel.Root = *rootFlag
	}
	if allFlag != nil && *allFlag {
		if req.sel.Name != "" || rootSet {
			return usageError("--all goes with neither a server name nor --root")
		}
		req.sel.All = true
	}
	if followFlag != nil {
		req.follow = *followFlag
		req.raw = *rawFlag
	}
	return req, ExitOK, true
}
