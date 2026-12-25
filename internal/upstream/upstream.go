package upstream

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// DefaultStopGrace is used when Options.StopGrace is zero. The hub uses
	// it for its stop times (hub.StopBudget).
	DefaultStopGrace = 5 * time.Second

	// CleanupMargin is how long a cleanup may take on top of StopGrace: after
	// the forced stop, this is the time allowed for confirming that nothing
	// is left before the cleanup gives up with ErrLeftBehind. It is the bound
	// of the exec upstream (StopGrace + 10s); docker has its own,
	// DockerCleanupMargin (StopGrace + 30s). The hub uses it for its stop
	// times (hub.StopBudget).
	CleanupMargin = 10 * time.Second

	// cleanupMargin is CleanupMargin, under the name the code of the exec
	// upstream uses.
	cleanupMargin = CleanupMargin

	// waitDelay is the exec.Cmd.WaitDelay of every supervised process (the
	// exec upstream and the `docker run` CLI). Without it, Wait does not
	// return while a grandchild keeps the output pipe open, and Done never
	// closes. Once it has elapsed after the exit of the process, os/exec
	// closes the pipes and the remaining output is dropped.
	waitDelay = 500 * time.Millisecond

	// readyInterval is the pause between two readiness requests, and
	// readyAttemptTimeout is the limit of a single one.
	readyInterval       = 100 * time.Millisecond
	readyAttemptTimeout = 2 * time.Second
)

// invalidEnvName stands in for an Env entry that has no name, so that the
// entry itself (which may be a secret) never reaches any output.
const invalidEnvName = "(invalid)"

// Env is a list of "NAME=value" strings. The values may be secrets, so
// printing an Env with fmt, slog or encoding/json shows the names only.
//
// That is a safety net and not a guarantee. The rule is not to hand an Env,
// or a spec that holds one, to anything that prints. One known gap: for a
// pointer inside a struct, slice or map (a *ExecSpec field, a []*ExecSpec)
// and a verb that fmt reports as wrong for a pointer (such as %s, %q or %t),
// fmt prints what the pointer points to without calling any Format method,
// values included. %v, %+v and %#v print the address there, and so do %d and
// %x.
type Env []string

// names returns the part before the first "=" of every entry.
func (e Env) names() []string {
	names := make([]string, 0, len(e))
	for _, entry := range e {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			name = invalidEnvName
		}
		names = append(names, name)
	}
	return names
}

// Format implements [fmt.Formatter]. Every verb prints the names the way it
// would print a []string.
func (e Env) Format(f fmt.State, verb rune) {
	fmt.Fprintf(f, fmt.FormatString(f, verb), e.names())
}

// LogValue implements [slog.LogValuer] with the names.
func (e Env) LogValue() slog.Value {
	return slog.AnyValue(e.names())
}

// MarshalJSON implements [json.Marshaler] with an array of the names.
func (e Env) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.names())
}

// Upstream is a running upstream MCP server. All methods may be called from
// any goroutine, any number of times.
type Upstream interface {
	// URL returns the base URL, http://127.0.0.1:<port>, without a path.
	URL() *url.URL

	// Done is closed when the started process (the exec child, or the
	// `docker run` CLI) has exited and its output has been read to the end
	// or cut off. Nothing is written to Options.Output after that. It says
	// that the process is gone, not that nothing is left behind: Stop
	// confirms that.
	Done() <-chan struct{}

	// Err is nil until Done is closed. After that it is nil if Stop was
	// called before Done closed, whatever the exit status; an *OwnerError
	// (wrapping ErrNotVerified) if a failed owner check latched before Done
	// closed and before any call of Stop; and otherwise an *ExitError, even
	// for exit code 0: an exit nobody asked for is a failure. The stop that
	// the latch starts is not a call of Stop: a later Stop shares it (and
	// returns its result) but does not change Err. A Stop after Done does
	// not change it.
	Err() error

	// Dial opens a new connection to the upstream's port. For exec, it checks
	// before and after the dial that the listener on 127.0.0.1:<port> is still
	// the one that was found in the process group of the child when it became
	// ready (and, on Linux, that no listener there has SO_REUSEPORT). If a
	// check fails, it closes the connection, returns an error that wraps
	// ErrNotVerified, and from then on fails every call without dialing; it
	// also starts to stop the child, so that Done closes and Err wraps
	// ErrNotVerified (see Err). One exception: if Stop was called before Done
	// closed and before the first failed check latched (the call that makes
	// Err nil), a check that fails after it is not counted as a failure of
	// the owner check (the child is closing its listener as asked). A Stop
	// after Done (the cleanup after an upstream that exited on its own) is not
	// such a call. In the exception, Dial closes the connection
	// and returns an error that does not wrap ErrNotVerified; it neither
	// latches nor logs an error. No byte has been written to a connection that
	// Dial returns, and none to a connection that Dial closed. The dial itself
	// is limited by ctx and by a limit of its own (10s, the dial timeout of
	// the M1 transport); the checks are not (they take milliseconds). For
	// docker, Dial is a plain dial with the same limit (D53: no check).
	Dial(ctx context.Context) (net.Conn, error)

	// Stop stops the upstream gracefully, moves on to a forced stop after
	// Options.StopGrace, and returns nil once it has confirmed that nothing
	// is left running. ctx is how long the caller can wait: when it ends,
	// Stop goes to the forced stop at once, but still returns only after the
	// confirmation. If it cannot confirm, the error wraps ErrLeftBehind and
	// names what may be left. Stop also cleans up after an upstream that
	// exited on its own. Every call returns the result of the first one.
	//
	// "Nothing is left" covers what the upstream was started as, not every
	// descendant. For exec that is the process group of the child: a process
	// that left the group (setsid, setpgid; a server that turns itself into
	// a daemon) is neither stopped nor noticed.
	//
	// For exec, signals go to the id of that group. The id cannot be reused
	// while the child has not been reaped or the group still has members.
	// Before every signal, Stop checks whether the child has been reaped and,
	// if it has, whether the group still has members, and it sends nothing to
	// a group that is gone. The check and the signal are separate steps. If,
	// between them, the child is reaped or the last member exits, and the
	// system then gives the id to a new group, the signal reaches that group.
	// That gap, a few system calls long, is not closed.
	Stop(ctx context.Context) error
}

// Options are the settings shared by every kind of upstream.
type Options struct {
	// ReadyPath is the path of the readiness request. Required; starts with "/".
	ReadyPath string
	// ReadyAnyStatus makes any HTTP response count as ready. Otherwise only
	// status 200 does.
	ReadyAnyStatus bool
	// ReadyTimeout limits the wait for readiness. Required (positive).
	ReadyTimeout time.Duration
	// StopGrace is the time between the graceful and the forced stop. Zero
	// means 5 seconds.
	StopGrace time.Duration
	// Output receives stdout and stderr of the upstream, in chunks cut at
	// arbitrary points. Write is never called concurrently, and never after
	// Done is closed. The package writes nothing of its own to it. Nil
	// discards the output.
	Output io.Writer
	// Logger receives the diagnostics of this package. Nil discards them.
	Logger *slog.Logger
	// OnSpawn is called, when not nil, right after cmd.Start and before the
	// wait for ready, in the goroutine of StartExec or StartDocker. An error
	// makes the start fail: what was started is stopped as after any failed
	// start (D37), and the error is a *StartError of a new stage StageRecord,
	// joined with an error that wraps ErrLeftBehind when that stop could not
	// confirm the end.
	//
	// It is not called when nothing was started (an invalid spec or invalid
	// options, a ctx that had ended, a failed cmd.Start). It is called whether
	// or not ctx has ended meanwhile. The text of its error is not logged by
	// this package.
	OnSpawn func(SpawnInfo) error
}

// SpawnInfo is what the upstream package tells its caller right after it
// started a process: the child (exec) or the docker CLI (docker).
type SpawnInfo struct {
	PID int
}

// spawned calls OnSpawn, if set, and turns its error into the error of the
// start (StageRecord). log gets a fixed line without the text of the error,
// which comes from the caller's package.
func (o Options) spawned(info SpawnInfo, log *slog.Logger) error {
	if o.OnSpawn == nil {
		return nil
	}
	if err := o.OnSpawn(info); err != nil {
		log.Warn("the caller could not record the started upstream process; stopping it", "pid", info.PID)
		return &StartError{Stage: StageRecord, Err: err}
	}
	return nil
}

// validate reports the first problem of o. The messages carry no values.
func (o Options) validate() error {
	switch {
	case o.ReadyPath == "":
		return errors.New("ready path is empty")
	case !strings.HasPrefix(o.ReadyPath, "/"):
		return errors.New("ready path does not start with a slash")
	case o.ReadyTimeout <= 0:
		return errors.New("ready timeout is not positive")
	case o.StopGrace < 0:
		return errors.New("stop grace is negative")
	}
	return nil
}

// stopGrace returns StopGrace with the default applied.
func (o Options) stopGrace() time.Duration {
	if o.StopGrace == 0 {
		return DefaultStopGrace
	}
	return o.StopGrace
}

// logger returns Logger, or a logger that discards everything.
func (o Options) logger() *slog.Logger {
	if o.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return o.Logger
}

// PickLoopbackPort listens on 127.0.0.1:0, closes the listener and returns
// its port. Nothing reserves the port afterwards: another process can take it
// before the upstream binds (docs/dev/design/m1-hub/ §5.1).
func PickLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick a loopback port: %w", err)
	}
	addr, ok := listener.Addr().(*net.TCPAddr)
	closeErr := listener.Close()
	if !ok {
		return 0, errors.New("pick a loopback port: the listener has no TCP address")
	}
	if closeErr != nil {
		return 0, fmt.Errorf("pick a loopback port: %w", closeErr)
	}
	return addr.Port, nil
}

// Stage says where starting an upstream failed.
type Stage int

// The stages of a start. The numbers follow the order in which the stages
// happen, except StageRecord, which comes right after the start of the
// process (before StagePort and StageReady) but has the last number.
const (
	// StagePreflight: CheckDockerImage failed.
	StagePreflight Stage = iota + 1
	// StageSpawn: the process could not be started, or the spec or the
	// options are invalid.
	StageSpawn
	// StagePort: `docker port` did not yield the published port.
	StagePort
	// StageReady: the upstream was not ready within Options.ReadyTimeout.
	StageReady
	// StageExited: the process exited before it was ready. StartError.Err is
	// an *ExitError.
	StageExited
	// StageOwner: the listener on the port is not the upstream's (exec
	// only). The child has been stopped. StartError.Err is an *OwnerError,
	// which wraps ErrNotVerified.
	StageOwner
	// StageRecord: Options.OnSpawn returned an error. What was started has
	// been stopped, or, when the stop could not confirm the end, the
	// returned error also wraps ErrLeftBehind. StartError.Err is the error
	// of OnSpawn; StartError.Error does not include its text. It comes after
	// the process was started and before the wait for the port and for
	// ready, but has the last number so that the numbers of the other stages
	// stay as they were.
	StageRecord
)

// String returns a short name of the stage.
func (s Stage) String() string {
	switch s {
	case StagePreflight:
		return "preflight"
	case StageSpawn:
		return "spawn"
	case StagePort:
		return "port"
	case StageReady:
		return "ready"
	case StageExited:
		return "exited"
	case StageOwner:
		return "owner"
	case StageRecord:
		return "record"
	}
	return "stage(" + strconv.Itoa(int(s)) + ")"
}

// StartError is a failed start of an upstream. When the cleanup after the
// failure could not confirm that nothing is left, the returned error also
// wraps ErrLeftBehind (errors.Join of the two).
type StartError struct {
	Stage Stage
	Err   error
}

// Error describes the stage and the cause.
func (e *StartError) Error() string {
	var what string
	switch e.Stage {
	case StagePreflight:
		what = "upstream preflight check failed"
	case StageSpawn:
		what = "upstream could not be started"
	case StagePort:
		what = "upstream port could not be determined"
	case StageReady:
		what = "upstream did not become ready"
	case StageExited:
		what = "upstream exited before it was ready"
	case StageOwner:
		what = "upstream port could not be verified"
	case StageRecord:
		// Only the fixed text: Err comes from the caller's OnSpawn, and its
		// text is not this package's to write (it may end up in a log).
		// errors.Is and errors.As still reach it through Unwrap.
		return "upstream process could not be recorded"
	default:
		what = "upstream failed to start (" + e.Stage.String() + ")"
	}
	if e.Err == nil {
		return what
	}
	return what + ": " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *StartError) Unwrap() error { return e.Err }

// ErrLeftBehind is wrapped by the error of a cleanup (Stop, and the cleanup
// after a failed start) that could not confirm that no process or container
// is left. Test for it with errors.Is. The message of the wrapping error
// names what may be left: the pid for exec, the container name for docker.
var ErrLeftBehind = errors.New("upstream may be left running")

// dialTimeout limits the dial of Upstream.Dial (the dial timeout of the M1
// transport of the hub).
const dialTimeout = 10 * time.Second

// OwnerCheckBudget is the time that the self-test and the check at ready are
// allowed in the start budget of the relay (hub.StartBudget) for an exec
// upstream. It is an estimate with a wide margin (each takes a few
// milliseconds; docs/dev/design/m2-owner-check/ §3.7), not a limit: nothing
// stops the check when it takes longer.
const OwnerCheckBudget = time.Second

// ErrNotVerified is wrapped by every failure of the owner check.
var ErrNotVerified = errors.New("the listener on the upstream's port could not be verified as the upstream's")

// OwnerReason is a fixed word for why the owner check failed.
type OwnerReason string

// The reasons of a failed owner check.
const (
	// OwnerNoListener: nothing of the group listens on exactly
	// 127.0.0.1:<port>.
	OwnerNoListener OwnerReason = "no_listener"
	// OwnerOther: (Linux) another listener can receive connections to
	// 127.0.0.1:<port>.
	OwnerOther OwnerReason = "other_listener"
	// OwnerReusePort: the listener has SO_REUSEPORT.
	OwnerReusePort OwnerReason = "reuse_port"
	// OwnerChanged: the listener is not the one found at ready.
	OwnerChanged OwnerReason = "changed"
	// OwnerUnreadable: the system did not tell (a read failed, an answer
	// did not parse).
	OwnerUnreadable OwnerReason = "unreadable"
)

// ownerHint is the fixed hint of a failed check at ready. It carries no
// value of the configuration.
const ownerHint = "the upstream must listen on exactly 127.0.0.1:${port}, without SO_REUSEPORT, " +
	"from the process group the hub started (for github-mcp-server: --listen-host 127.0.0.1)"

// OwnerError is a failed owner check. Reason is one of the fixed words
// (OwnerReason). Port is the upstream's port. Its message carries the
// reason, the port and, for a check at ready, a fixed hint, nothing else.
type OwnerError struct {
	Reason OwnerReason
	Port   int

	// atReady: the check at ready failed; the message adds the hint.
	atReady bool
}

// Error describes the failed check.
func (e *OwnerError) Error() string {
	msg := "the listener on 127.0.0.1:" + strconv.Itoa(e.Port) + " is not the upstream's (" + string(e.Reason) + ")"
	if e.atReady {
		msg += "; " + ownerHint
	}
	return msg
}

// Unwrap returns ErrNotVerified.
func (e *OwnerError) Unwrap() error { return ErrNotVerified }

// CheckOwnerSupport is the self-test of the owner check. It runs nothing; it
// opens and closes three listeners on 127.0.0.1 and looks for them in the
// process group of this process. An error means that the owner check does
// not work on this system. On a system other than Linux and macOS it always
// fails (exec is not supported there).
//
// Call it while this process starts no other process. A process that was
// just forked is in the same group and holds a copy of every fd (close-on-exec
// or not) until it calls exec: a listener that the self-test closed is then
// still open, and the self-test fails although the check works (on the safe
// side, but exec cannot be used). The hub calls it in prepare, which runs
// nothing (docs/dev/design/m2-owner-check/ §3.5).
func CheckOwnerSupport() error {
	return checkOwnerSupport(defaultOwnerHooks())
}

// ExitError is an exit of the upstream that nobody asked for. Code is the
// exit code. When a signal ended the process, Code is -1 and Signal is the
// name of the signal ([syscall.Signal.String]).
type ExitError struct {
	Code   int
	Signal string
}

// Error describes how the process ended.
func (e *ExitError) Error() string {
	if e.Signal != "" {
		return "process terminated by signal: " + e.Signal
	}
	return "process exited with code " + strconv.Itoa(e.Code)
}

// exitErrorFromState describes the end of a process that has been waited
// for. A nil state (Wait itself failed) becomes code -1 without a signal.
func exitErrorFromState(state *os.ProcessState) *ExitError {
	if state == nil {
		return &ExitError{Code: -1}
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return &ExitError{Code: -1, Signal: status.Signal().String()}
	}
	return &ExitError{Code: state.ExitCode()}
}

// spawnError takes the path out of the error of exec.Cmd.Start. The path of
// the executable and the working directory come from the configuration, and
// error messages carry no such values; the operation ("fork/exec", "chdir")
// and the cause stay. The caller knows the paths and may log them.
func spawnError(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return fmt.Errorf("%s: %w", pathErr.Op, pathErr.Err)
	}
	return err
}

// outputWriter passes the output of the supervised process on to
// Options.Output. One *outputWriter is set as both Stdout and Stderr of the
// exec.Cmd, which has two effects:
//
//   - os/exec always reads the output through one pipe and one goroutine,
//     also when Options.Output is an *os.File (which the child would
//     otherwise write to directly). Writes are therefore never concurrent,
//     and Wait, bounded by WaitDelay, ends them before Done closes.
//   - A failing Options.Output does not stop the reading. os/exec would
//     close the pipe on the first write error, and the upstream would then
//     die of SIGPIPE or block on its next write.
type outputWriter struct{ w io.Writer }

func (o *outputWriter) Write(p []byte) (int, error) {
	_, _ = o.w.Write(p)
	return len(p), nil
}

// loopbackURL returns http://127.0.0.1:<port>.
func loopbackURL(port int) *url.URL {
	return &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
}

// readyTarget returns the URL of the readiness request. readyPath is the
// path as written, not an escaped one: it is put into URL.Path, as the proxy
// of the hub does with the path of the configuration, so that the request
// line has the same bytes as a forwarded request (URL.EscapedPath). Joining
// the strings and parsing them would keep characters such as "(" or "!"
// unescaped where the proxy escapes them, and would read "%XX" as an escape.
func readyTarget(base *url.URL, readyPath string) string {
	target := url.URL{Scheme: base.Scheme, Host: base.Host, Path: readyPath}
	return target.String()
}

// readyOutcome is how waitReady ended.
type readyOutcome int

const (
	readyOK       readyOutcome = iota + 1
	readyExited                // the process exited first
	readyCanceled              // ctx ended first; the error is ctx.Err()
	readyTimedOut              // the timeout passed; the error is that of the last attempt that ended in time (see waitReadyWith)
)

// waitReady sends GET requests to target until one counts as ready: any HTTP
// response if anyStatus is set, otherwise status 200. It tries every
// readyInterval, gives one request readyAttemptTimeout, and gives up after
// timeout. Redirects are not followed and the proxy settings of the
// environment are not used: each request is written to its own connection to
// the address in target, without http.Client (see readyAttempt).
//
// exited must be closed when the supervised process is gone. A process that
// has exited is never ready, even when something answers on its port
// (docs/dev/design/m1-hub/ §5.1), so exited is also checked after a successful
// request. When ctx has ended and the process has exited, ctx wins.
func waitReady(ctx context.Context, target string, anyStatus bool, timeout time.Duration, exited <-chan struct{}) (readyOutcome, error) {
	attempt := func(ctx context.Context, limit time.Duration) error {
		return readyAttempt(ctx, target, anyStatus, limit)
	}
	return waitReadyWith(ctx, attempt, timeout, exited)
}

// waitReadyWith is waitReady with the single request passed in: attempt
// returns nil when its request counts as ready.
//
// On readyTimedOut, the error is that of the last attempt that ended before
// the timeout. The limit of an attempt is the rest of the timeout (or less),
// so an attempt cut by the timeout never ends before it; an attempt that ends
// after the timeout is treated as cut, and its error, which tells about the
// timeout rather than the upstream, does not replace the error of an earlier
// attempt that names the cause (for example the status of the answer). Only
// when no attempt ended in time is the error that of the cut one. An attempt
// that succeeds after the timeout still makes the upstream ready: success is
// checked before the timeout.
//
// The trade-off: an older error can outlive a later attempt that got further
// before it was cut (for example "connection refused" from an earlier
// attempt, when the cut one had connected but got no answer). That happens
// only when the upstream changed in the last min(timeout, readyAttemptTimeout)
// before the timeout: an attempt that started earlier ends by its own limit
// before the timeout and replaces the older error.
func waitReadyWith(ctx context.Context, attempt func(ctx context.Context, limit time.Duration) error, timeout time.Duration, exited <-chan struct{}) (readyOutcome, error) {
	// A request in flight ends when ctx ends and when the process exits.
	attemptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-exited:
			cancel()
		case <-attemptCtx.Done():
		}
	}()

	deadline := time.Now().Add(timeout)
	pause := time.NewTimer(0)
	defer pause.Stop()
	<-pause.C

	// lastErr is the error of the last attempt that ended in time, or of
	// the cut one if none did.
	var lastErr error
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return readyTimedOut, cmp.Or(lastErr, errors.New("no request was sent"))
		}
		err := attempt(attemptCtx, min(remaining, readyAttemptTimeout))
		if ctx.Err() != nil {
			return readyCanceled, ctx.Err()
		}
		// Also after a request that succeeded: if the process is gone, the
		// answer came from somebody else on its port (§5.1).
		if isClosed(exited) {
			return readyExited, nil
		}
		if err == nil {
			return readyOK, nil
		}
		remaining = time.Until(deadline)
		if lastErr == nil || remaining > 0 {
			lastErr = err
		}
		if remaining <= 0 {
			return readyTimedOut, lastErr
		}
		pause.Reset(min(remaining, readyInterval))
		select {
		case <-ctx.Done():
			return readyCanceled, ctx.Err()
		case <-exited:
			return readyExited, nil
		case <-pause.C:
		}
	}
}

// readyResponseLimit bounds how much of a response to a readiness request is
// read. Only the status line matters; a peer that never ends its header must
// not fill the memory.
const readyResponseLimit = 64 << 10

// readyAttempt sends one readiness request on a connection of its own and
// reads the head of the response. Its errors are made of fixed words (see
// readyFailure).
//
// It does not use http.Client. http.Transport writes to the standard logger
// when the other side sends bytes before the request ("Unsolicited response
// received on idle HTTP channel starting with ..."), quoting them: output of
// the child would reach stderr of the hub past the writer that redacts it
// (measured 2026-11-30). Without a client there is also nothing that could
// follow a redirect or pick up a proxy from the environment.
func readyAttempt(ctx context.Context, target string, anyStatus bool, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return readyFailure(err)
	}
	req.Close = true

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", req.URL.Host)
	if err != nil {
		return readyFailure(err)
	}
	defer func() { _ = conn.Close() }()
	// The end of ctx (the limit of the attempt, the caller's ctx, the exit of
	// the process) unblocks the write and the read.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	if err := req.Write(conn); err != nil {
		return readyFailure(cmp.Or(ctx.Err(), err))
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(conn, readyResponseLimit)), req)
	if err != nil {
		return readyFailure(cmp.Or(ctx.Err(), err))
	}
	// The status is all that matters. Close the connection first: closing the
	// body alone reads it to the end, and the answer may be a stream that
	// never ends (a GET on an MCP endpoint can be answered with one).
	_ = conn.Close()
	_ = resp.Body.Close()
	if anyStatus || resp.StatusCode == http.StatusOK {
		return nil
	}
	return fmt.Errorf("the readiness request was answered with status %d", resp.StatusCode)
}

// readyFailure turns the error of a readiness request into fixed words.
// The errors of net and net/http cannot go into a message as they are: they
// can repeat the URL (the path comes from the configuration), and for a
// response that is not HTTP they quote what the other side sent (output of
// the child).
func readyFailure(err error) error {
	var errno syscall.Errno
	switch {
	// A dial whose limit passes can return the deadline error of the poller
	// (os.ErrDeadlineExceeded) before ctx has ended, and that error is not
	// context.DeadlineExceeded (measured with go1.26.11 on Linux and macOS).
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return errors.New("the readiness request timed out")
	case errors.Is(err, context.Canceled):
		return errors.New("the readiness request was canceled")
	case errors.As(err, &errno):
		// For example "connection refused": nothing listens on the port yet.
		return errors.New("the readiness request failed: " + errno.Error())
	default:
		return errors.New("the readiness request got no valid HTTP response")
	}
}

// isClosed reports whether ch is closed, without blocking.
func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
