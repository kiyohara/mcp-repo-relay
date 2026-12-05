package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// Exit codes of the hub subcommand (README §8, docs/design/m1-hub.md §7).
// ExitOK and ExitError keep their meaning: stopped by a signal with the
// cleanup done, and a wrong command line, configuration or precondition
// (nothing was started).
const (
	// ExitStartFailed: resolving the secrets, starting the upstream or
	// listening on the socket failed.
	ExitStartFailed = 2
	// ExitUpstreamExited: the upstream was lost while the hub was running:
	// it exited, or the owner check of its port failed and the hub stopped
	// it (README §10 D56). The cleanup is done.
	ExitUpstreamExited = 3
	// ExitCleanupFailed: the cleanup of the upstream could not confirm that
	// nothing is left; a process or a container may still be running. It
	// wins over every other end.
	ExitCleanupFailed = 4
)

const hubUsage = `Usage:
  mcp-repo-relay hub --config <file> --socket <path> [--name <n>]

Runs a hub in the foreground until SIGINT, SIGTERM or SIGHUP (internal; the
form may change in M2). The log goes to stderr; nothing is written to stdout.
`

// Log messages of the hub subcommand.
const (
	// msgStandardLogWithheld replaces whatever a library writes to the
	// standard logger (D34). The text is never shown: net/http quotes bytes
	// that the upstream sent there.
	msgStandardLogWithheld = "a library wrote to the standard logger; its text is withheld because it may quote bytes sent by the upstream"
	msgStopping            = "stopping on a signal"
	msgAlreadyStopping     = "already stopping; waiting for the cleanup of the upstream (SIGKILL would leave the upstream running)"
)

// runHub is the hub subcommand: it parses args, then runs [hub.Run] in the
// foreground until SIGINT, SIGTERM or SIGHUP, and maps its result to an
// exit code.
func runHub(ctx context.Context, args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("hub", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "server definition (TOML)")
	socketPath := flags.String("socket", "", "unix socket to listen on")
	name := flags.String("name", "", "server name (default: the file name of --config without .toml)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, hubUsage)
			return ExitOK
		}
		return hubUsageError(stderr, err.Error())
	}
	switch {
	case flags.NArg() > 0:
		// The arguments are not repeated: nothing is known about them.
		return hubUsageError(stderr, "unexpected arguments after the flags")
	case *configPath == "":
		return hubUsageError(stderr, "--config is required")
	case *socketPath == "":
		return hubUsageError(stderr, "--socket is required")
	}

	// Go ends the process with SIGPIPE when a write to stderr (or stdout)
	// fails with EPIPE, unless SIGPIPE is caught. The hub writes its log to
	// stderr; when the reader goes first (`hub ... 2>&1 | tee`, Ctrl-C), the
	// next record would kill the hub before the cleanup, leaving the upstream
	// and the socket. Caught, such a write only returns EPIPE. The channel is
	// never read: SIGPIPE for any fd lands there, also for a socket of a
	// client that went away, so it must not stop the hub. signal.Ignore is
	// not used, since SIG_IGN would be inherited by the upstream across exec.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// D34: net/http's Transport writes to the standard logger when the
	// upstream sends bytes on an idle connection, and quotes them; they may
	// repeat the Authorization that the hub injected on that connection. In
	// the hub process nothing reaches stderr through the standard logger
	// except one fixed line. This is set before Run and never restored: a
	// Transport may still write after Run has returned. slog.SetDefault is
	// not used, since it would point the standard logger elsewhere again.
	log.SetOutput(withheldLogWriter{logger: logger})

	ctx, stop := stopOnSignals(ctx, logger)
	defer stop()

	err := hub.Run(ctx, hub.RunOptions{
		ConfigPath: *configPath,
		SocketPath: *socketPath,
		Name:       *name,
		Env:        os.Environ(),
		Logger:     logger,
	})
	if err != nil {
		printError(stderr, err)
	}
	return exitCode(err)
}

// hubUsageError reports a wrong command line of the hub subcommand.
func hubUsageError(stderr io.Writer, problem string) int {
	fmt.Fprintln(stderr, errorPrefix+"hub: "+problem)
	fmt.Fprint(stderr, hubUsage)
	return ExitError
}

// withheldLogWriter is the output of the standard logger in the hub process.
// Every write becomes the same warn record, with only where it came from and
// its length (as the hub's own ErrorLog writers do); the text is dropped.
type withheldLogWriter struct{ logger *slog.Logger }

func (w withheldLogWriter) Write(p []byte) (int, error) {
	w.logger.Warn(msgStandardLogWithheld, "source", "standard_log", "bytes", len(p))
	return len(p), nil
}

// stopOnSignals returns a context that is canceled on the first SIGINT,
// SIGTERM or SIGHUP. SIGHUP is among them because closing the terminal of a
// hub in the foreground sends it, and by default it would kill the hub
// before the cleanup (the upstream, in a process group of its own, would
// not get it and would be left running, with the socket). Later signals are logged and otherwise ignored, so that the
// cleanup of the upstream (bounded by hub.Run) always finishes; only SIGKILL
// ends the hub before that.
//
// stop ends the watching but keeps the signals caught (signal.Stop is not
// called): a signal that comes after hub.Run has returned and before the
// process exits must not replace the exit code with a death by signal. The
// hub subcommand is the last thing the process does.
func stopOnSignals(parent context.Context, logger *slog.Logger) (ctx context.Context, stop func()) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		stopping := false
		for {
			select {
			case s := <-signals:
				if stopping {
					logger.Warn(msgAlreadyStopping, "signal", s.String())
					continue
				}
				stopping = true
				// Cancel first: a write to stderr may block (a reader that
				// does not read), and the stop must not wait for it.
				cancel()
				logger.Info(msgStopping, "signal", s.String())
			case <-done:
				return
			}
		}
	}()
	return ctx, func() {
		close(done)
		cancel()
	}
}

// printError writes the error of hub.Run to stderr, every line with the
// prefix of the CLI: a *config.Error has one line per problem, and an
// errors.Join one line (or more) per error. The text of a *hub.Error comes
// from this repository's packages, which put no value of the server
// definition and no secret into it.
//
// Any other error is outside the contract of hub.Run (it returns nil or a
// *hub.Error). Nobody knows where it comes from, and the text of an error
// of another package may quote bytes of the upstream (D34), so only its type
// is printed.
func printError(stderr io.Writer, err error) {
	if _, ok := err.(*hub.Error); !ok { //nolint:errorlint // only the error that Run returns itself
		fmt.Fprintf(stderr, errorPrefix+"internal error: the hub ended with an error of type %T\n", err)
		return
	}
	for line := range strings.SplitSeq(err.Error(), "\n") {
		fmt.Fprintln(stderr, errorPrefix+line)
	}
}

// exitCode maps the result of hub.Run to the exit code of the hub
// subcommand. A PhaseCleanup anywhere in the tree of err wins; otherwise the
// first *hub.Error (in the order of errors.As) decides. An error without a
// known phase cannot tell whether the upstream was cleaned up, so it is
// ExitCleanupFailed as well.
func exitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	found := hubErrors(err, nil)
	for _, e := range found {
		if e.Phase == hub.PhaseCleanup {
			return ExitCleanupFailed
		}
	}
	if len(found) == 0 {
		return ExitCleanupFailed
	}
	switch found[0].Phase {
	case hub.PhaseConfig, hub.PhasePrecondition:
		return ExitError
	case hub.PhaseSecrets, hub.PhaseUpstream, hub.PhaseListen:
		return ExitStartFailed
	case hub.PhaseRuntime:
		return ExitUpstreamExited
	}
	return ExitCleanupFailed
}

// hubErrors appends every *hub.Error in the tree of err to found, depth
// first, in the order errors.As visits them.
func hubErrors(err error, found []*hub.Error) []*hub.Error {
	if err == nil {
		return found
	}
	if e, ok := err.(*hub.Error); ok { //nolint:errorlint // walks the tree itself, to see every node
		found = append(found, e)
	}
	switch u := err.(type) { //nolint:errorlint // the unwrap interfaces, as errors.As uses them
	case interface{ Unwrap() error }:
		found = hubErrors(u.Unwrap(), found)
	case interface{ Unwrap() []error }:
		for _, e := range u.Unwrap() {
			found = hubErrors(e, found)
		}
	}
	return found
}
