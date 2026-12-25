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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/relay"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// Exit codes of relay mode (docs/dev/design/m2-relay/ §9.2), besides ExitOK
// (stdin ended, the host closed stdout, or a signal stopped the relay) and
// ExitError (a wrong command line or name, a precondition, or a hub that
// ended with exit status 1 before it was ready: relay.KindPrecondition).
const (
	// ExitRelayStartFailed: the hub could not be made ready
	// (relay.KindStart).
	ExitRelayStartFailed = 2
	// ExitRelayLost: the hub or the session was lost while running, and the
	// relay cannot go on (relay.KindLost).
	ExitRelayLost = 3
)

const relayUsage = `Usage:
  mcp-repo-relay <name> [--root <dir>] [--config <file>]

Relays the MCP messages of the host (stdin and stdout) to the hub of the
server <name> of the repository, and starts the hub when none runs.

  --root <dir>     the repository root (default: the output of
                   git rev-parse --show-toplevel in the working directory)
  --config <file>  the server definition (default:
                   <root>/.config/mcp-repo-relay/<name>.toml)
`

const (
	// gitTimeout bounds `git rev-parse --show-toplevel` (§4.1).
	gitTimeout = 10 * time.Second
	// startBudgetMargin is added to hub.StartBudget for the start of the hub
	// process, the read of its definition and its listen (§5.5).
	startBudgetMargin = 5 * time.Second
	// stopBudgetMargin is added to hub.StopBudget for the wait for the end of
	// a hub that timed out (§5.5).
	stopBudgetMargin = 2 * time.Second
	// defaultSignalGrace bounds the wait for relay.Run after the first signal
	// (§9.1: about one second in all): the DELETE of the session (one second)
	// and a little more.
	defaultSignalGrace = 1500 * time.Millisecond
)

// signalGrace is how long relay mode waits for relay.Run after the first
// signal before it returns ExitOK anyway: a host that does not read stdout
// can hold a write of the relay. Only the relay role of the tests changes
// it, before Run; production has no way to change it.
var signalGrace = defaultSignalGrace

// respawnWindow and maxRespawns are relay.Options.RespawnWindow and
// MaxRespawns, the limit on the starts of the hub after it ended while
// running (docs/dev/design/m2-relay/ §8, K1b). 0 is the default of the relay
// (3 in 10 minutes). Only the relay role of the tests changes them, before
// Run; production has no way to change them (§12.1).
var (
	respawnWindow time.Duration
	maxRespawns   int
)

// completeDirs are the directories that relay mode and the hub subcommand
// add at the end of PATH, in this order, when PATH does not have them yet
// (spec §5.1, D20; docs/dev/design/m3-lifecycle/ §8). Both build the
// environment that they use and pass to their children once, at their entry,
// with procenv.CompletePath; the environment of the process itself is not
// changed. A host started from the GUI may have a narrow PATH without them.
//
// TestMain of this package sets it to nil first, in every role: on a
// developer's Mac these directories hold the real op, docker and git, which
// no test may reach. Only the tests of the completion set it again, to
// directories of their own; production has no way to change it.
var completeDirs = defaultCompleteDirs()

// defaultCompleteDirs returns the directories of D20, in its order: the
// default of completeDirs. The list lives in procenv, which the E2E harness
// uses too. A test checks this list, since completeDirs itself is nil in the
// tests.
func defaultCompleteDirs() []string {
	return procenv.CompleteDirs()
}

// msgRelayStandardLogWithheld is the line that replaces whatever a library
// writes to the standard logger in relay mode (§9.3, D34): the relay's
// http.Transport quotes there bytes that came from the hub, and through the
// hub from the upstream.
const msgRelayStandardLogWithheld = errorPrefix + "a library wrote to the standard logger; its text is withheld because it may quote bytes sent by the hub or the upstream\n"

// runRelay is relay mode: mcp-repo-relay <name> [--root <dir>] [--config
// <file>] (docs/dev/design/m2-relay/ §3.3, §3.5, §4, §9). In this order, it
// catches SIGPIPE, wraps stderr once in a writer with a lock, points the
// standard logger at a writer that writes one fixed line there, catches
// SIGINT, SIGTERM and SIGHUP, and then, in a goroutine of its own, reads the
// command line, finds the repo root, reads and checks the server definition,
// opens the state directory and runs [relay.Run]. The standard logger, the
// lines of relay mode and relay.Run all write to that one locked stderr.
//
// Once the first signal has come, the exit code is ExitOK, whatever result
// comes after it (§9.2: stopped by a signal); a result that came before it
// keeps its own code. The first signal cancels the work, and runRelay waits
// for it at most signalGrace: a host that keeps stdout open without reading
// can hold a write of the relay forever. A second signal returns at once
// (§9.1). stdin and stdout are never closed here; what still reads or writes
// them ends with the process.
//
// The signals are released (signal.Stop) when runRelay returns, so that a
// caller in the same process gets them back; a signal that comes between
// that and the end of the process ends it with the signal. The standard
// logger keeps its fixed-line writer, as in the hub subcommand: a Transport
// of the relay may still write after runRelay has returned.
//
// Nothing that runRelay writes holds a value of the server definition, a
// message, or bytes that the hub or the upstream chose (§3.2, §9.3).
func runRelay(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// As in the hub subcommand (D46): a write to stdout or stderr whose
	// reader went away returns EPIPE instead of killing the process. The
	// channel is never read; signal.Ignore would be inherited by the hub.
	sigpipe := make(chan os.Signal, 1)
	signal.Notify(sigpipe, syscall.SIGPIPE)
	defer signal.Stop(sigpipe)

	// One lock for every writer of stderr in this process: the standard
	// logger, the lines of relay mode, and relay.Run (which shares it between
	// the start and the bridge).
	stderr = &lockedWriter{w: stderr}

	// D34 for the relay: nothing reaches stderr through the standard logger
	// but one fixed line. It is set before anything can write there, and
	// never restored. slog.SetDefault is not used.
	log.SetOutput(relayLogWriter{w: stderr})

	// Two fit in the channel, so that the second is not lost while the first
	// is handled.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- relayMain(ctx, args, stdin, stdout, stderr) }()

	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	return awaitRelay(signals, done, cancel, func() <-chan time.Time {
		timer = time.NewTimer(signalGrace)
		return timer.C
	})
}

// awaitRelay waits for the result of relay mode on done, and returns its exit
// code (see runRelay). The first value on signals calls cancel and starts the
// bound (grace); from then on the result is ExitOK, whatever done brings. A
// result that is already on done when the first signal is handled keeps its
// code. The second signal, or the end of the bound, returns ExitOK at once.
// It writes nothing: a write to stderr could block, and the bound must hold.
func awaitRelay(signals <-chan os.Signal, done <-chan int, cancel func(), grace func() <-chan time.Time) int {
	signaled := false
	var expired <-chan time.Time
	for {
		select {
		case code := <-done:
			if signaled {
				return ExitOK
			}
			return code
		case <-signals:
			if signaled {
				return ExitOK
			}
			select {
			case code := <-done:
				// The result came first.
				return code
			default:
			}
			signaled = true
			cancel()
			expired = grace()
		case <-expired:
			return ExitOK
		}
	}
}

// relayMain does the work of relay mode after the signals are caught, and
// returns the exit code. When ctx is done (a signal) a failure of the steps
// before relay.Run is not reported: the relay was stopped (§9.2).
func relayMain(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(lines string) int {
		if ctx.Err() != nil {
			return ExitOK
		}
		printLines(stderr, lines)
		return ExitError
	}

	name := args[0]
	switch {
	case strings.HasPrefix(name, "-"):
		// Not repeated: it is not known what it is.
		return relayUsageError(stderr, "the first argument must be a server name or a subcommand")
	case slices.Contains(state.Reserved, name):
		return fail(fmt.Sprintf("%q is a reserved name and cannot be a server name", name))
	}

	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	rootFlag := flags.String("root", "", "repository root")
	configFlag := flags.String("config", "", "server definition (TOML)")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, relayUsage)
			return ExitOK
		}
		// The text of flag is not shown: it quotes the arguments, which may
		// hold anything (line breaks too).
		return relayUsageError(stderr, "the flags are not valid")
	}
	var rootSet, configSet bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "root":
			rootSet = true
		case "config":
			configSet = true
		}
	})
	switch {
	case flags.NArg() > 0:
		// The arguments are not repeated: nothing is known about them.
		return relayUsageError(stderr, "unexpected arguments after the flags")
	case configSet && *configFlag == "":
		return relayUsageError(stderr, "--config must not be empty")
	case !state.ValidName(name):
		return fail(fmt.Sprintf("%q is not a valid server name: letters, digits, \"_\", \".\" and \"-\", starting with a letter or a digit, at most 63 bytes", name))
	}

	// The environment that the relay uses and passes to the hub, built once:
	// PATH completed with completeDirs at its end (D20). The relay's own
	// environment is not changed; the hub gets this one, so its own
	// completion adds nothing.
	env := procenv.CompletePath(os.Environ(), completeDirs)

	// The repo root (§4.1).
	var root string
	if rootSet {
		r, err := state.ResolveRoot(*rootFlag)
		if err != nil {
			return fail(err.Error())
		}
		root = r
	} else {
		wd, err := os.Getwd()
		if err != nil {
			return fail("cannot find the working directory to look for the repository root; use --root")
		}
		// git is looked up in the completed PATH, cleaned (D20, D29).
		clean, _ := procenv.CleanPath(env)
		gitCtx, cancel := context.WithTimeout(ctx, gitTimeout)
		r, err := state.RepoRoot(gitCtx, wd, clean)
		cancel()
		if err != nil {
			return fail(err.Error())
		}
		root = r
	}

	// The server definition (§4.2). Its problems are reported here, before
	// a hub (and an approval of 1Password) could be asked for.
	configPath := state.ConfigPath(root, name)
	if configSet {
		configPath = *configFlag
		if !filepath.IsAbs(configPath) {
			wd, err := os.Getwd()
			if err != nil {
				return fail("cannot find the working directory to make the path of --config absolute")
			}
			// Not filepath.Abs or Join, which would clean "link/.." away
			// before the file is opened (as state.ResolveRoot does for
			// --root).
			configPath = wd + string(filepath.Separator) + configPath
		}
	}
	data, err := state.ReadConfig(configPath)
	if err != nil {
		return fail(err.Error())
	}
	cfg, err := config.Parse(data, configPath)
	if err != nil {
		// A *config.Error: one line per problem, without a value of the
		// definition.
		return fail(err.Error())
	}

	// The key and the state directory (§4.2, §4.3).
	key := state.Key(root, name, data)
	home, err := state.Home(env)
	if err != nil {
		return fail(err.Error())
	}
	dir, err := state.Open(home, key)
	if err != nil {
		return fail(err.Error())
	}
	if ctx.Err() != nil {
		return ExitOK
	}

	err = relay.Run(ctx, relay.Options{
		Name:        name,
		Root:        root,
		ConfigPath:  configPath,
		Config:      data,
		Kind:        cfg.Upstream.Kind,
		Dir:         dir,
		Env:         env,
		StartBudget: hub.StartBudget(cfg) + startBudgetMargin,
		StopBudget:  hub.StopBudget(cfg.Upstream.Kind) + stopBudgetMargin,
		// 0 unless a test changed them: the defaults of the relay.
		RespawnWindow: respawnWindow,
		MaxRespawns:   maxRespawns,
		Stdin:         stdin,
		Stdout:        stdout,
		Stderr:        stderr,
	})
	return relayExitCode(stderr, err)
}

// relayExitCode reports the result of relay.Run on stderr and maps it to the
// exit code of relay mode (§9.2). The text of a *relay.Error comes from this
// repository's packages only (§3.2). Any other error is outside the contract
// of relay.Run, and only its type is printed.
func relayExitCode(stderr io.Writer, err error) int {
	if err == nil {
		return ExitOK
	}
	re, ok := err.(*relay.Error) //nolint:errorlint // only the error that Run returns itself
	if !ok {
		fmt.Fprintf(stderr, errorPrefix+"internal error: the relay ended with an error of type %T\n", err)
		return ExitError
	}
	printLines(stderr, re.Error())
	switch re.Kind {
	case relay.KindStart:
		return ExitRelayStartFailed
	case relay.KindLost:
		return ExitRelayLost
	}
	return ExitError
}

// printLines writes text to stderr, every line with the prefix of the CLI.
func printLines(stderr io.Writer, text string) {
	for line := range strings.SplitSeq(text, "\n") {
		fmt.Fprintln(stderr, errorPrefix+line)
	}
}

// relayUsageError reports a wrong command line of relay mode.
func relayUsageError(stderr io.Writer, problem string) int {
	fmt.Fprintln(stderr, errorPrefix+problem)
	fmt.Fprint(stderr, relayUsage)
	return ExitError
}

// lockedWriter makes the writes of several goroutines to one writer whole
// and one at a time.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// relayLogWriter is the output of the standard logger in relay mode: every
// write becomes the same fixed line, and the text is dropped.
type relayLogWriter struct{ w io.Writer }

func (w relayLogWriter) Write(p []byte) (int, error) {
	_, _ = io.WriteString(w.w, msgRelayStandardLogWithheld)
	return len(p), nil
}
