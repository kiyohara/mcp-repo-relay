package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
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
      [--key <key>] [--lock-fd <n>] [--config-stdin --config-sha256 <hex>]

Runs a hub in the foreground until SIGINT, SIGTERM or SIGHUP (internal; the
form may change). The log goes to stderr; nothing is written to stdout.

The relay starts the hub with these as well:
  --config-stdin         read the server definition from stdin (until EOF)
                         instead of the file of --config, which still names it
  --config-sha256 <hex>  the SHA-256 of what comes on stdin (required with
                         --config-stdin)
  --key <key>            the key of the hub, for its health and its container
                         (lowercase hexadecimal digits, at most 64)
  --lock-fd <n>          the descriptor of the lock that the relay hands over
                         (3 or more)
`

// Log messages of the hub subcommand.
const (
	// msgStandardLogWithheld replaces whatever a library writes to the
	// standard logger (D34). The text is never shown: net/http quotes bytes
	// that the upstream sent there.
	msgStandardLogWithheld = "a library wrote to the standard logger; its text is withheld because it may quote bytes sent by the upstream"
	msgStopping            = "stopping on a signal"
	msgAlreadyStopping     = "already stopping; waiting for the cleanup of the upstream (SIGKILL would leave the upstream running)"
	msgPathCompleted       = "added directories at the end of PATH"
)

// runHub is the hub subcommand: it parses args, then runs [hub.Run] in the
// foreground until SIGINT, SIGTERM or SIGHUP, and maps its result to an
// exit code.
//
// The flags that the relay adds (docs/design/m2-relay.md §3.4, §5.2) are
// handled before hub.Run: --lock-fd first (close-on-exec and the check of
// the lock), then --config-stdin, read from stdin (main passes the process's
// stdin) and checked
// against --config-sha256. A failure of either ends with ExitError, and
// nothing is started. Without them the hub runs as in M1.
func runHub(ctx context.Context, args []string, stdin io.Reader, stderr io.Writer) int {
	// Go ends the process with SIGPIPE when a write to stderr (or stdout)
	// fails with EPIPE, unless SIGPIPE is caught. The hub writes its log to
	// stderr; when the reader goes first (`hub ... 2>&1 | tee`, Ctrl-C), the
	// next record would kill the hub before the cleanup, leaving the upstream
	// and the socket. Caught, such a write only returns EPIPE. The channel is
	// never read: SIGPIPE for any fd lands there, also for a socket of a
	// client that went away, so it must not stop the hub. signal.Ignore is
	// not used, since SIG_IGN would be inherited by the upstream across exec.
	// It is set first, so that every error of the hub subcommand (usage
	// errors, --lock-fd, --config-stdin) ends with its exit code also when
	// nobody reads stderr.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)

	flags := flag.NewFlagSet("hub", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "server definition (TOML)")
	socketPath := flags.String("socket", "", "unix socket to listen on")
	name := flags.String("name", "", "server name (default: the file name of --config without .toml)")
	configStdin := flags.Bool("config-stdin", false, "read the server definition from stdin")
	configSHA256 := flags.String("config-sha256", "", "SHA-256 of the server definition on stdin, in hex")
	key := flags.String("key", "", "key of the hub")
	lockFD := flags.Int("lock-fd", noLockFD, "descriptor of the lock handed over by the relay")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stderr, hubUsage)
			return ExitOK
		}
		return hubUsageError(stderr, err.Error())
	}
	// Whether a flag was given, also with an empty value (--config-sha256=).
	var lockFDSet, digestSet bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "lock-fd":
			lockFDSet = true
		case "config-sha256":
			digestSet = true
		}
	})
	switch {
	case flags.NArg() > 0:
		// The arguments are not repeated: nothing is known about them.
		return hubUsageError(stderr, "unexpected arguments after the flags")
	case *configPath == "":
		return hubUsageError(stderr, "--config is required")
	case *socketPath == "":
		return hubUsageError(stderr, "--socket is required")
	case *configStdin && !digestSet:
		return hubUsageError(stderr, "--config-sha256 is required with --config-stdin")
	case !*configStdin && digestSet:
		return hubUsageError(stderr, "--config-sha256 is used only with --config-stdin")
	case lockFDSet && (*lockFD < minLockFD || *lockFD > math.MaxInt32):
		// 0 to 2 are stdin, stdout and stderr; a larger number would be cut
		// to another descriptor by the system call. The value is not
		// repeated.
		return hubUsageError(stderr, fmt.Sprintf("--lock-fd must be a descriptor number from %d to %d", minLockFD, math.MaxInt32))
	case !validKey(*key):
		// The value is not repeated.
		return hubUsageError(stderr, fmt.Sprintf("--key must be lowercase hexadecimal digits, at most %d", maxKeyLen))
	}
	var wantDigest []byte
	if *configStdin {
		var err error
		if wantDigest, err = hex.DecodeString(*configSHA256); err != nil || len(wantDigest) != sha256.Size {
			// The value is not repeated.
			return hubUsageError(stderr, "--config-sha256 must be 64 hexadecimal digits")
		}
	}

	// The lock first, before anything else runs: once a child (op, docker,
	// the upstream) inherits the descriptor, the lock outlives the hub
	// (docs/design/m2-relay.md §5.1).
	if lockFDSet {
		if err := takeLockFD(*lockFD); err != nil {
			fmt.Fprintln(stderr, errorPrefix+"hub: "+err.Error())
			return ExitError
		}
	}
	var configData []byte
	if *configStdin {
		var err error
		if configData, err = readConfigStdin(stdin, wantDigest); err != nil {
			fmt.Fprintln(stderr, errorPrefix+"hub: "+err.Error())
			return ExitError
		}
	}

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

	// The environment that the hub uses and passes to its children, built
	// once: PATH completed with completeDirs at its end (D20). The process's
	// own environment is not changed. A hub that a relay started got the
	// relay's completed environment, and adds nothing here.
	processEnv := os.Environ()
	env := procenv.CompletePath(processEnv, completeDirs)
	if added := addedPathDirs(processEnv, completeDirs); len(added) > 0 {
		// The dirs are the fixed list of this program: no value of the
		// server definition, nothing of the upstream. The rest of PATH is
		// not shown.
		logger.Info(msgPathCompleted, "added", added)
	}

	err := hub.Run(ctx, hub.RunOptions{
		ConfigPath: *configPath,
		ConfigData: configData,
		Key:        *key,
		SocketPath: *socketPath,
		Name:       *name,
		Env:        env,
		Logger:     logger,
	})
	if err != nil {
		printError(stderr, err)
	}
	return exitCode(err)
}

// addedPathDirs returns the dirs that procenv.CompletePath(env, dirs) adds to
// PATH: those that are not an entry of the PATH of env (the last "PATH="),
// each once, in order. It is nil when nothing is added.
func addedPathDirs(env, dirs []string) []string {
	var entries []string
	if value, _ := procenv.Get(env, "PATH"); value != "" {
		entries = strings.Split(value, ":")
	}
	var added []string
	for _, dir := range dirs {
		if !slices.Contains(entries, dir) && !slices.Contains(added, dir) {
			added = append(added, dir)
		}
	}
	return added
}

// hubUsageError reports a wrong command line of the hub subcommand.
func hubUsageError(stderr io.Writer, problem string) int {
	fmt.Fprintln(stderr, errorPrefix+"hub: "+problem)
	fmt.Fprint(stderr, hubUsage)
	return ExitError
}

// noLockFD is the default of --lock-fd; whether the flag was given is told by
// flag.Visit, not by this value.
const noLockFD = -1

// minLockFD is the lowest descriptor that --lock-fd takes: 0 to 2 are stdin,
// stdout and stderr.
const minLockFD = 3

// maxKeyLen is the longest --key: lowercase hexadecimal digits, as state.Key
// gives (16 of them).
const maxKeyLen = 64

// validKey reports whether key is a --key that the hub takes: at most
// maxKeyLen lowercase hexadecimal digits. Empty is no key.
func validKey(key string) bool {
	if len(key) > maxKeyLen {
		return false
	}
	for i := range len(key) {
		if c := key[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// msgConfigIncomplete is the error when the server definition on stdin does
// not have the digest of --config-sha256 (docs/design/m2-relay.md §3.4): the
// relay may have died while writing it.
const msgConfigIncomplete = "the server definition from the relay is incomplete"

// takeLockFD takes over the lock of hub.lock that the relay handed over as
// descriptor fd (docs/design/m2-relay.md §3.4, §5.1). It sets close-on-exec
// on fd, so that no child of the hub (op, docker, the upstream) inherits it:
// a child that held it would keep the lock after the hub has died. It then
// checks with flock(LOCK_EX|LOCK_NB) that this descriptor holds the lock,
// which it does when it shares the open file description of the relay's
// lock. That check tells two mistakes apart: fd is not open, and fd is
// another open file description of a file that someone else has locked.
// It cannot tell that fd is the relay's hub.lock: any unlocked file passes.
// The relay keeps that rule itself (it hands over the descriptor that
// state.Dir.TryLock gave it).
//
// No *os.File is made for fd: its finalizer could close the descriptor, and
// the lock has to stay until the process ends.
//
// syscall.CloseOnExec returns no error. fcntl(F_SETFD) fails when fd is not
// open (EBADF; the only error that fcntl(2) of macOS lists for it), and then
// the flock right after it fails as well: the hub ends with ExitError and
// starts nothing (TestHubLockFD/not_open). That close-on-exec takes effect
// is checked by TestHubLockFD/handed_over, which fails without it.
func takeLockFD(fd int) error {
	syscall.CloseOnExec(fd)
	for {
		err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EBADF):
			return fmt.Errorf("--lock-fd %d: the descriptor is not open", fd)
		case errors.Is(err, syscall.EWOULDBLOCK):
			return fmt.Errorf("--lock-fd %d: the descriptor is not the relay's lock: another open file holds the lock", fd)
		default:
			// An errno has a fixed text.
			return fmt.Errorf("--lock-fd %d: the lock could not be taken: %w", fd, err)
		}
	}
}

// readConfigStdin reads the server definition that the relay writes on the
// hub's stdin, until EOF, and checks it against want, the SHA-256 of
// --config-sha256. It reads at most state.MaxConfigBytes (the relay reads no
// more from the file). The result is never nil, also for an empty
// definition: a nil ConfigData would make hub.Run read the file of --config.
// No error repeats what was read.
func readConfigStdin(r io.Reader, want []byte) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, state.MaxConfigBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading the server definition from stdin failed (%T)", err)
	}
	if len(data) > state.MaxConfigBytes {
		return nil, fmt.Errorf("the server definition from the relay is larger than %d bytes", state.MaxConfigBytes)
	}
	if got := sha256.Sum256(data); !bytes.Equal(got[:], want) {
		return nil, errors.New(msgConfigIncomplete)
	}
	if data == nil {
		data = []byte{}
	}
	return data, nil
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
