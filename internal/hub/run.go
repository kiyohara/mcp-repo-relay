package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
	"github.com/kiyohara/mcp-repo-relay/internal/version"
)

// Time limits of Run (docs/dev/design/m1-hub/ §4, §6.3).
const (
	// defaultSecretTimeout is used when RunOptions.SecretTimeout is not
	// positive. It includes the wait for an approval of `op`.
	defaultSecretTimeout = 90 * time.Second
	// drainTimeout is how long requests in flight may take when the hub
	// stops. Server.Drain may take about a second more.
	drainTimeout = 5 * time.Second
	// stopTimeoutExec and stopTimeoutDocker are how long Run waits for
	// Upstream.Stop before it tells it to go to the forced stop (the ctx of
	// Stop ends). They are not the time Stop takes: Stop returns only once it
	// has confirmed that nothing is left, or has given up, within the bound
	// that the upstream package keeps by itself (D37). With the default stop
	// grace (5s) that bound is 5s + 10s for exec and 5s + 30s for docker;
	// Run waits as long, so that the graceful stop gets its whole time.
	//
	// Stopping the hub (drain, stop, shutdown, the return of Serve) takes at
	// most about 6s + 15s + 2s + 5s = 28s with exec and 6s + 35s + 2s + 5s =
	// 48s with docker.
	stopTimeoutExec   = upstream.DefaultStopGrace + upstream.CleanupMargin
	stopTimeoutDocker = upstream.DefaultStopGrace + upstream.DockerCleanupMargin
	// shutdownTimeout is how long the connections of clients may take to
	// finish after the listener is closed.
	shutdownTimeout = 2 * time.Second
	// serveReturnTimeout bounds the wait for Server.Serve to return after
	// Shutdown.
	serveReturnTimeout = 5 * time.Second
)

// The executables that Run looks up by name.
const (
	opName     = "op"
	dockerName = "docker"
)

// The variables of the hub's environment that an exec upstream gets, besides
// [inject.env] (J7).
var execBaseEnv = []string{"PATH", "HOME", "TMPDIR", "USER", "LANG"}

// Log messages that tests and users look for.
const (
	msgPathEntriesRemoved = "removed PATH entries that are empty or not absolute"
	msgInjectPathRemoved  = "removed PATH entries that are empty or not absolute from inject.env.PATH"
	msgLeftBehind         = "upstream cleanup failed: a process or container may be left running"
	msgSecretFailed       = "reading a secret failed"
	msgUpstreamOutput     = "upstream output"
	msgReady              = "hub is ready"
	// msgStoppedNotVerified is logged at level ERROR when the owner check
	// of the upstream's port failed while the hub was running. Its level and
	// text are a contract with the relay (docs/dev/design/m2-owner-check/
	// §6.3, 4): change them only together with the relay.
	msgStoppedNotVerified = "the upstream was stopped because its port could not be verified"
	// msgIdle is logged at level INFO, with the attribute idle_timeout only,
	// when the hub stops because it was idle (docs/dev/design/m3-lifecycle/
	// §4.6). It says that the hub is going to stop, not that it stopped
	// cleanly. The relay does not read it.
	msgIdle = "stopping the hub because it was idle"
)

// The interval of the idle watch: idle_timeout / 4, at most
// maxIdleInterval and at least minIdleInterval (docs/dev/design/m3-lifecycle/
// §4.3, §14 A3).
const (
	maxIdleInterval = 30 * time.Second
	minIdleInterval = 10 * time.Millisecond
)

// errStoppedNotVerified is the cause of a Run whose upstream was stopped by a
// failed owner check, when the stop could not confirm the end of the child
// (Done did not close, and Err does not have the *upstream.OwnerError).
var errStoppedNotVerified = fmt.Errorf("the owner check of the upstream's port failed: %w", upstream.ErrNotVerified)

// RunOptions configures [Run].
type RunOptions struct {
	// ConfigPath is the server definition (TOML). Required. With ConfigData
	// it is not read, and only names the definition in errors and gives the
	// default of Name.
	ConfigPath string
	// ConfigData, when not nil, is the content of the server definition: Run
	// parses it (config.Parse(ConfigData, ConfigPath)) instead of reading
	// ConfigPath. An empty, non-nil slice is an empty definition. The CLI
	// passes what the relay wrote on the hub's stdin, after checking its
	// digest (docs/dev/design/m2-relay/ §5.2).
	ConfigData []byte
	// Key is the key that the relay computed for this hub. When not empty it
	// goes into the label mcp-repo-relay.key of a docker upstream's
	// container, into Health.Key and into the log record "hub is ready".
	// Run does not check its form.
	Key string
	// SocketPath is the unix socket to listen on. Required. Its directory has
	// to exist and be private (see [CheckSocketPath]).
	SocketPath string
	// Name is the server name. Empty means the file name of ConfigPath
	// without ".toml". It must match [A-Za-z0-9][A-Za-z0-9_.-]{0,62}.
	Name string
	// WorkDir is the working directory of an exec upstream. Empty means that
	// of the hub.
	WorkDir string
	// Env is the environment used to look up and start every child process
	// (op, docker, an exec upstream). Nil means empty: the environment of
	// this process is never read. The CLI passes os.Environ() with PATH
	// completed (D20).
	Env []string
	// Logger receives the log of the hub, of the Server and of the upstream
	// package, and the output of the upstream (one record per line, with the
	// resolved secrets redacted). Nil discards it.
	Logger *slog.Logger
	// SecretTimeout limits the resolution of all secrets. Zero (or less)
	// means 90s.
	SecretTimeout time.Duration
	// OnReady is called once, right after the hub has started to listen.
	// Nil is allowed.
	OnReady func()

	// Clock and IdleTick replace, when not nil, the clock and the ticker of
	// the idle watch. Clock returns a wall-clock time and a monotonic reading
	// taken together (§4.3). Only tests set them (§11.1, §11.2).
	//
	// (Sections of docs/dev/design/m3-lifecycle/.) Clock is called from several
	// goroutines, also while the Server holds its lock: it must not block.
	// Its wall-clock time is used without a monotonic reading. At each value
	// from IdleTick the watch asks the Server, which reads Clock unless a
	// request is in flight or the hub is stopping; the value itself is not
	// used.
	Clock    func() (wall time.Time, mono time.Duration)
	IdleTick <-chan time.Time

	// OnUpstream is called, when not nil, as the state of the upstream
	// changes (§5.2): pending right before the start (with the container
	// name for docker), running right after the process started (from
	// upstream.Options.OnSpawn), and none after a start that returned an
	// error not wrapping upstream.ErrLeftBehind, or a Stop that returned nil.
	// Run calls it from its own goroutine only, and waits for it. Its error:
	// §5.6.
	//
	// (Sections of docs/dev/design/m3-lifecycle/.) An error of pending ends Run
	// in PhasePrecondition, whether or not ctx has ended, and nothing is
	// started. An error of running fails the start (upstream.StageRecord):
	// PhaseUpstream, also when ctx has ended at the same time, or
	// PhaseCleanup when the stop after it could not confirm the end. An
	// error of none is logged as a warning, without its text, and changes
	// nothing else. Run never writes the text of an error of OnUpstream: the
	// errors it returns name only the state that could not be recorded
	// (errors.Is and errors.As still reach the error of OnUpstream).
	OnUpstream func(UpstreamRecord) error

	// RequestStop is called, when not nil, at most once, when the Server
	// accepts POST /_relay/stop (§6.1). The cli passes it only to a hub that
	// it has bound to its state directory and whose socket is that directory's
	// (§5.2); it is the cancel of the ctx
	// it gives Run, behind the one "stopping" state that its signal handling
	// shares. When nil, the Server answers /_relay/stop with 404, as it does
	// an unknown path.
	//
	// (Sections of docs/dev/design/m3-lifecycle/.) It is called from a
	// goroutine of the Server, and must not block for long: the 202 is
	// written after it returns. A hub without Key answers 404 as well.
	RequestStop func()
}

// UpstreamRecord is a state of the upstream for [RunOptions.OnUpstream].
type UpstreamRecord struct {
	State     string // "none", "pending" or "running"
	PID       int    // running only
	Container string // docker, pending and running
}

// The states of UpstreamRecord, as the records name them
// (state.UpstreamState).
const (
	upstreamNone    = "none"
	upstreamPending = "pending"
	upstreamRunning = "running"
)

// msgUpstreamNotRecorded is the warning when OnUpstream could not record
// that nothing of the upstream is left (none). The next hub then reports the
// upstream as one that may be left running: the safe side.
const msgUpstreamNotRecorded = "the end of the upstream could not be recorded; the next hub will report it as possibly left running"

// recordError is the error of Run for an error of OnUpstream. Its text is
// fixed: the error of OnUpstream comes from the caller, and Run does not
// write its text (it may name paths of the caller's records).
type recordError struct {
	state string
	err   error
}

func (e *recordError) Error() string {
	return "the state of the upstream could not be recorded (" + e.state + ")"
}

func (e *recordError) Unwrap() error { return e.err }

// Run starts a hub and serves it until ctx is done.
//
// In this order (docs/dev/design/m1-hub/ §7) it reads the server definition,
// checks everything that can be checked without running anything (secret
// references, executables, the socket path and, for exec, the self-test of
// the owner check of the upstream's port) and reports all of those problems
// at once, makes sure that the image of a docker upstream is present (the
// only command run before the secrets), resolves the secrets, starts the
// upstream, listens on the socket and serves. Executables are looked up only
// in the PATH of RunOptions.Env, and every child gets that PATH without its
// empty and relative entries.
//
// When ctx is done Run stops: it drains the requests in flight, stops the
// upstream, closes the socket and returns nil. When the hub has been idle for
// lifecycle.idle_timeout (no /mcp request in flight, and that long since the
// later of the ready and the latest request, by the wall clock or the
// monotonic clock), Run closes the socket first, stops the upstream and
// returns nil (docs/dev/design/m3-lifecycle/ §4); a cancellation, an exit of
// the upstream or a failed owner check that Run sees when it wakes up wins
// over the idle end. Every other end is an *Error.
// For exec, every new connection to the upstream goes through the owner check
// of its port (Upstream.Dial). A failed check at ready ends Run in
// PhaseUpstream; one while serving stops the forwarding and the upstream, and
// ends Run in PhaseRuntime with an error that wraps upstream.ErrNotVerified
// (in PhaseCleanup if that stop cannot confirm the end of the upstream).
// On every path where an upstream was started (also when it exited on its
// own) Run calls Upstream.Stop before it returns, to confirm that no process
// or container is left, and removes the socket. When that confirmation
// fails, the result is PhaseCleanup, whatever the end would have been
// otherwise, and the log has an error record that names what may be left.
//
// What Run writes itself (the log and its errors) never has the values of
// the definition that may hold a token (the values of [inject.headers] and
// [inject.env], and the arguments, before and after expansion), the names in
// env: references, a resolved secret, or bytes that the upstream chose.
// Other values of the definition, such as the image, the command, the paths
// and the ports, may appear. The upstream's own output goes to the log
// through a Redactor, which hides the resolved secrets only.
func Run(ctx context.Context, o RunOptions) error {
	return run(ctx, o, defaultRunHooks)
}

// runHooks are the points where the tests replace parts of Run: the start of
// the upstream, the check of a docker image, and the making of the secret
// resolver (to see the environment that op gets), and the self-test of the
// owner check; and afterWake, nil outside tests, which runs right after Run
// has taken what it saw when it woke up from serving, before it joins the
// idle watch. Tests replace single fields of defaultRunHooks.
type runHooks struct {
	startExec         func(ctx context.Context, s upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error)
	startDocker       func(ctx context.Context, s upstream.DockerSpec, o upstream.Options) (upstream.Upstream, error)
	checkDockerImage  func(ctx context.Context, s upstream.DockerSpec) error
	newResolver       func(env []string, opPath string) *secret.Resolver
	checkOwnerSupport func() error
	afterWake         func()
}

var defaultRunHooks = runHooks{
	startExec:         upstream.StartExec,
	startDocker:       upstream.StartDocker,
	checkDockerImage:  upstream.CheckDockerImage,
	newResolver:       newResolver,
	checkOwnerSupport: upstream.CheckOwnerSupport,
}

// Phase says where [Run] failed.
type Phase int

// The phases, in the order of Run. PhaseCleanup is not a step: it replaces
// whatever the end would have been when the upstream may be left running.
const (
	// PhaseConfig: the server definition cannot be read or is invalid, a
	// secret reference has a wrong form, or the name is invalid.
	PhaseConfig Phase = iota + 1
	// PhasePrecondition: an executable is missing, an env: variable is not
	// set, the socket path is unusable, or (exec) the owner check of the
	// upstream's port does not work on this system (its self-test failed).
	// Nothing has been started.
	PhasePrecondition
	// PhaseSecrets: resolving a secret failed, or a value after expansion is
	// not usable.
	PhaseSecrets
	// PhaseUpstream: the upstream could not be started.
	PhaseUpstream
	// PhaseListen: listening on the socket failed, or serving on it stopped.
	PhaseListen
	// PhaseRuntime: the upstream was lost while the hub was running: it
	// exited (Err holds the *upstream.ExitError), or the owner check of its
	// port failed and the upstream stopped it (Err holds the
	// *upstream.OwnerError, which wraps upstream.ErrNotVerified; the message
	// then says that the upstream was stopped, not that it exited).
	PhaseRuntime
	// PhaseCleanup: the cleanup of the upstream could not confirm that
	// nothing is left. It wins over every other end, including a stop by ctx.
	// Err joins the original cause, if any, and the error of the cleanup.
	PhaseCleanup
)

// String returns a short name of the phase.
func (p Phase) String() string {
	switch p {
	case PhaseConfig:
		return "config"
	case PhasePrecondition:
		return "precondition"
	case PhaseSecrets:
		return "secrets"
	case PhaseUpstream:
		return "upstream"
	case PhaseListen:
		return "listen"
	case PhaseRuntime:
		return "runtime"
	case PhaseCleanup:
		return "cleanup"
	}
	return "phase(" + strconv.Itoa(int(p)) + ")"
}

// describe returns the first words of the message of an Error.
func (p Phase) describe() string {
	switch p {
	case PhaseConfig:
		return "invalid server definition"
	case PhasePrecondition:
		return "preconditions are not met"
	case PhaseSecrets:
		return "resolving secrets failed"
	case PhaseUpstream:
		return "starting the upstream failed"
	case PhaseListen:
		return "serving on the socket failed"
	case PhaseRuntime:
		return "the upstream exited while the hub was running"
	case PhaseCleanup:
		return "stopping the upstream could not confirm that nothing is left running"
	}
	return "hub failed (" + p.String() + ")"
}

// Error is the error of [Run]. Use errors.As to get it; Err may be an
// errors.Join of several problems.
type Error struct {
	Phase Phase
	Err   error
}

// Error describes the phase and the cause. It never has the values of the
// definition that may hold a token (the values of [inject.headers] and
// [inject.env], and the arguments, before and after expansion), the names in
// env: references, a resolved secret, or bytes that the upstream chose.
// Other values of the definition, such as the image, the command, the paths
// and the ports, may appear.
func (e *Error) Error() string {
	describe := e.Phase.describe()
	if e.Phase == PhaseRuntime && errors.Is(e.Err, upstream.ErrNotVerified) {
		// It did not exit: the hub stopped it. The words of the fixed line.
		describe = msgStoppedNotVerified
	}
	if e.Err == nil {
		return describe
	}
	return describe + ": " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// plan is what the checks before any child process produce.
type plan struct {
	cfg        *config.Config
	name       string
	key        string // RunOptions.Key; may be empty
	opPath     string // empty when no secret uses op
	cmdPath    string // the exec upstream
	dockerPath string // the docker command, for a docker upstream
	container  string // the name of the container, for a docker upstream
}

// stopTimeout returns how long Run waits for Upstream.Stop of this kind of
// upstream before the forced stop.
func (p *plan) stopTimeout() time.Duration {
	if p.cfg.Upstream.Kind == config.KindDocker {
		return stopTimeoutDocker
	}
	return stopTimeoutExec
}

func run(ctx context.Context, o RunOptions, hooks runHooks) error {
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	// 1. From here on only env is used, for looking up and for the children.
	env, removed := procenv.CleanPath(o.Env)
	if len(removed) > 0 {
		log.Warn(msgPathEntriesRemoved,
			"removed", removed, "removed_count", len(removed), "remaining_count", pathEntryCount(env))
	}

	// 1, 2. Everything that can be checked without running anything.
	p, err := prepare(o, env, hooks)
	if err != nil {
		return err
	}
	// 3, 4. docker: the container's name, and the image. Before the secrets,
	// so that op is not run (and approved) for an upstream that cannot start.
	if p.cfg.Upstream.Kind == config.KindDocker {
		p.container = containerName(p.name)
		stopped, err := checkImage(ctx, p, env, hooks)
		if stopped {
			log.Info("stopped while checking the docker image")
			return nil
		}
		if err != nil {
			return err
		}
	}

	// 5. Secrets.
	if len(p.cfg.Secrets) > 0 {
		log.Info("resolving secrets", "count", len(p.cfg.Secrets))
	}
	values, err := resolveSecrets(ctx, p, env, o.SecretTimeout, hooks)
	if err != nil {
		if ctx.Err() != nil {
			// Stopped by the caller: not a failure of the secrets.
			log.Info("stopped while resolving secrets")
			return nil
		}
		var se *secret.Error
		if errors.As(err, &se) && se.Kind == secret.KindFailed {
			// Detail is not part of Error(); it is for display next to it. It
			// can repeat a well-formed op:// reference, as Error() does. The
			// reference itself is not logged.
			log.Error(msgSecretFailed, "secret", se.Name, "exit_code", se.ExitCode, "detail", se.Detail)
		}
		return err
	}

	// 6. Values for the upstream and for the headers. ${port} is the port the
	// upstream listens on: one the hub picks for exec, upstream.port (inside
	// the container) for docker.
	port := p.cfg.Upstream.Port
	if p.cfg.Upstream.Kind == config.KindExec {
		if port, err = upstream.PickLoopbackPort(); err != nil {
			return &Error{Phase: PhaseUpstream, Err: err}
		}
	}
	lookup := newLookup(values, port)
	inject, err := injectFunc(p.cfg.Headers, lookup)
	if err != nil {
		return &Error{Phase: PhaseSecrets, Err: err}
	}
	// start starts the upstream of the kind; the specs stay inside it.
	var start func(ctx context.Context, o upstream.Options) (upstream.Upstream, error)
	switch p.cfg.Upstream.Kind {
	case config.KindDocker:
		spec, err := dockerSpec(p, env, lookup)
		if err != nil {
			return &Error{Phase: PhaseSecrets, Err: err}
		}
		start = func(ctx context.Context, o upstream.Options) (upstream.Upstream, error) {
			up, err := hooks.startDocker(ctx, spec, o)
			if err != nil {
				return nil, withPortHint(err)
			}
			return up, nil
		}
	default:
		spec, err := execSpec(p, env, o.WorkDir, port, lookup, log)
		if err != nil {
			return &Error{Phase: PhaseSecrets, Err: err}
		}
		start = func(ctx context.Context, o upstream.Options) (upstream.Upstream, error) {
			return hooks.startExec(ctx, spec, o)
		}
	}
	// The record of the upstream (OnUpstream, docs/dev/design/m3-lifecycle/
	// §5.2): every call is made here, in Run's goroutine (OnSpawn runs in the
	// goroutine of the start, which is this one).
	record := func(r UpstreamRecord) error {
		if o.OnUpstream == nil {
			return nil
		}
		if err := o.OnUpstream(r); err != nil {
			return &recordError{state: r.State, err: err}
		}
		return nil
	}
	// recordNone records that nothing of the upstream is left. A failure
	// changes no result (§5.6): the next hub reports the upstream as one
	// that may be left, the safe side.
	recordNone := func() {
		if err := record(UpstreamRecord{State: upstreamNone}); err != nil {
			log.Warn(msgUpstreamNotRecorded)
		}
	}
	stop := func(up upstream.Upstream, output interface{ Close() error }) error {
		err := stopUpstream(up, output, p.stopTimeout())
		if err == nil {
			// Stop confirmed that nothing is left: the same condition that
			// finish uses.
			recordNone()
		}
		return err
	}

	// 7. The upstream. First the record that it is about to start (with the
	// container's name for docker): when that fails, nothing is started, and
	// the result does not depend on ctx (§5.6).
	if err := record(UpstreamRecord{State: upstreamPending, Container: p.container}); err != nil {
		return &Error{Phase: PhasePrecondition, Err: err}
	}
	var onSpawn func(upstream.SpawnInfo) error
	if o.OnUpstream != nil {
		onSpawn = func(info upstream.SpawnInfo) error {
			return record(UpstreamRecord{State: upstreamRunning, PID: info.PID, Container: p.container})
		}
	}
	// Its output goes through the Redactor to the log; the writer is closed
	// only after the upstream has stopped writing to it.
	redacted := make([]secret.Value, 0, len(values))
	for _, v := range values {
		redacted = append(redacted, v)
	}
	output := secret.NewRedactor(redacted...).Writer(logLines{log: log})
	readyPath, anyStatus := p.cfg.Upstream.ReadyPath, false
	if readyPath == "" {
		readyPath, anyStatus = p.cfg.Upstream.Path, true
	}
	up, err := start(ctx, upstream.Options{
		ReadyPath:      readyPath,
		ReadyAnyStatus: anyStatus,
		ReadyTimeout:   p.cfg.Upstream.ReadyTimeout,
		Output:         output,
		Logger:         log,
		OnSpawn:        onSpawn,
	})
	if err != nil {
		// A failed start has stopped what it started; nothing writes to
		// output any more.
		_ = output.Close()
		// Whether the start ended by a cancellation is decided here, before
		// the record below: a cancellation that arrives while none is
		// written does not turn a failed start into a stop by the caller.
		//
		// A failure to record the started upstream is one of the hub, also
		// when ctx ended at the same time: a 0 would hide a state directory
		// that cannot be written (§5.6). Only a cleanup that cannot confirm
		// the end (finish) comes before it.
		canceled := ctx.Err() != nil && !isRecordStage(err)
		if !errors.Is(err, upstream.ErrLeftBehind) {
			// Nothing was started, or what was started has been stopped and
			// its end confirmed.
			recordNone()
		}
		return finish(log, canceled, PhaseUpstream, err, nil)
	}

	// 8. The socket.
	if ctx.Err() != nil {
		return finish(log, true, 0, nil, stop(up, output))
	}
	srv := NewServer(ServerOptions{
		Upstream:     up.URL(),
		UpstreamPath: p.cfg.Upstream.Path,
		UpstreamDone: up.Done(),
		Inject:       inject,
		Health: Health{
			Name:     p.name,
			Version:  version.String(),
			PID:      os.Getpid(),
			Upstream: HealthUpstream{Kind: string(p.cfg.Upstream.Kind)},
			Key:      p.key,
		},
		Logger: log,
		Dial:   upstreamDial(up),
	})
	clock := o.Clock
	if clock == nil {
		clock = systemClock
	}
	// Before Serve, like maxBody: the Server reads them only while it serves.
	srv.clock = clock
	srv.requestStop = o.RequestStop
	l, err := ListenUnix(o.SocketPath)
	if err != nil {
		canceled := ctx.Err() != nil
		return finish(log, canceled, PhaseListen, err, stop(up, output))
	}

	// 9. Serve until ctx is done, the upstream exits, serving fails, or the
	// hub has been idle for idle_timeout.
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	readyAttrs := []any{"name", p.name, "socket", o.SocketPath}
	if p.key != "" {
		readyAttrs = append(readyAttrs, "key", p.key)
	}
	// The base of the idle watch when no request came
	// (docs/dev/design/m3-lifecycle/ §4.2).
	readyAt := stampOf(clock)
	log.Info(msgReady, readyAttrs...)
	if o.OnReady != nil {
		o.OnReady()
	}
	idleTimeout := p.cfg.Lifecycle.IdleTimeout
	idle, endWatch := watchIdle(srv, o.IdleTick, readyAt, idleTimeout)
	// The watch ends on every path from here; when Run returns, it has.
	defer endWatch()

	var (
		phase    Phase
		cause    error
		serveErr error
		serveEnd = served
		stopErr  error
		stopped  bool // stopErr is the result of the stop
	)
	var w wake
	select {
	case <-ctx.Done():
	case <-up.Done():
	case <-srv.checkFailed():
		w.onCheck = true
	case serveErr = <-served:
		serveEnd = nil
		if serveErr == nil {
			serveErr = errors.New("the server stopped unexpectedly")
		}
	case <-idle:
		w.onIdle = true
	}
	// Taken now, before anything waits (the join of the watch below, the
	// cleanup): a cancellation that comes later does not turn an exit of
	// the upstream, a failed check or a failure to serve into a stop.
	w.canceled = ctx.Err() != nil
	w.checkSeen = isDone(srv.checkFailed())
	w.upstreamGone = isDone(up.Done())
	if hooks.afterWake != nil {
		hooks.afterWake()
	}
	// No claim after this point. A claim that came with the wake-up and
	// lost is taken back below.
	endWatch()
	end := decideEnd(w)
	if end != endIdle {
		// On a path without Drain (the upstream exited, a failed check), the
		// requests during the cleanup get what they got before M3
		// (upstream_exited, upstream_not_verified), not shutting_down, which
		// the relay does not answer by starting a hub again (D66).
		srv.unclaimIdle()
	}
	canceled := end == endCanceled
	if end == endCheckFailed {
		// A dial failed the owner check: the upstream has latched and
		// started to stop its child. Done closes when the child is gone, but
		// not if that stop cannot end it; Stop shares the stop and returns
		// its result in either case (docs/dev/design/m2-owner-check/ §6.2).
		stopErr, stopped = stop(up, output), true
	}
	upstreamGone := end == endUpstreamGone || (stopped && isDone(up.Done()))
	switch {
	case canceled:
		// Cancellation wins over an upstream that ended at the same time.
		phase, cause = 0, nil
		log.Info("stopping the hub")
	case upstreamGone:
		// Also when Serve returned at the same time: one result for one
		// situation, whichever case select picked. The exit of the upstream
		// is the likelier cause of the two, and its exit status is what the
		// user needs to see.
		phase, cause = PhaseRuntime, up.Err()
		if errors.Is(cause, upstream.ErrNotVerified) {
			// A fixed line that the relay looks for in hub.log before it
			// starts a hub again (docs/dev/design/m2-owner-check/ §6.3, 4):
			// the level and the text are a contract; no attributes.
			log.Error(msgStoppedNotVerified)
		} else {
			log.Error("the upstream exited while the hub was running")
		}
		if serveErr != nil {
			// Not the result, but not lost either. The text of a net/http
			// error is not logged.
			log.Warn("serving on the socket stopped as well", "error_type", fmt.Sprintf("%T", serveErr))
		}
	case stopped:
		// The stop that the failed check started has ended without Done:
		// the child may be left (stopErr says so; finish makes it
		// PhaseCleanup). The upstream was stopped because of the check all
		// the same, and the relay reads that line.
		phase, cause = PhaseRuntime, errStoppedNotVerified
		log.Error(msgStoppedNotVerified)
	case end == endIdle:
		// Idle, and none of the above when Run woke up
		// (docs/dev/design/m3-lifecycle/ §4.4, 1).
		return stopIdle(log, srv, l, up, serveEnd, idleTimeout, func() error { return stop(up, output) })
	default:
		phase, cause = PhaseListen, fmt.Errorf("serving on the socket stopped: %w", serveErr)
		log.Error("serving on the socket stopped", "error_type", fmt.Sprintf("%T", serveErr))
	}

	// The Server must not forward anything once the upstream is being
	// stopped. After the upstream has exited it forwards nothing anyway.
	if phase != PhaseRuntime {
		drainCtx, cancel := context.WithTimeout(context.Background(), drainTimeout)
		srv.Drain(drainCtx)
		cancel()
	}
	if !stopped {
		stopErr = stop(up, output)
	}
	shutdown(log, srv)
	waitServe(log, serveEnd)
	// Serve has closed the listener, which removed the socket file. Closing
	// it once more makes sure of that if Serve did not return.
	_ = l.Close()
	return finish(log, canceled, phase, cause, stopErr)
}

// wake is what Run saw when the select of step 9 returned: the case it woke
// on (onCheck, onIdle) and the state of the other signals at that moment.
type wake struct {
	onCheck      bool // woke on the Server's failed check
	onIdle       bool // woke on the idle claim
	canceled     bool // ctx was done
	checkSeen    bool // the Server had seen a failed check
	upstreamGone bool // the upstream's Done was closed
}

// endKind is the end of a Run that was serving.
type endKind int

const (
	endServe        endKind = iota // serving on the socket stopped
	endCanceled                    // a stop by the caller
	endCheckFailed                 // a failed owner check
	endUpstreamGone                // the upstream exited
	endIdle                        // the hub was idle
)

// decideEnd decides the end from what Run saw when it woke up, and from
// nothing else (docs/dev/design/m3-lifecycle/ §4.4, 1). A cancellation wins,
// unless Run woke on the failed check; then a failed check, then an exit of
// the upstream; idle only when Run woke on it and none of those was seen.
func decideEnd(w wake) endKind {
	switch {
	case w.canceled && !w.onCheck:
		return endCanceled
	case w.onCheck || w.checkSeen:
		return endCheckFailed
	case w.upstreamGone:
		return endUpstreamGone
	case w.onIdle:
		return endIdle
	}
	return endServe
}

// shutdown closes the Server's listener (which removes the socket file) and
// its connections, within shutdownTimeout.
func shutdown(log *slog.Logger, srv *Server) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Warn("closing the socket failed", "error_type", fmt.Sprintf("%T", err))
	}
}

// waitServe waits, at most serveReturnTimeout, for Serve to return on
// serveEnd. A nil serveEnd (Serve has returned already) does not wait.
func waitServe(log *slog.Logger, serveEnd <-chan error) {
	if serveEnd == nil {
		return
	}
	select {
	case err := <-serveEnd:
		if err != nil {
			log.Warn("the server stopped with an error", "error_type", fmt.Sprintf("%T", err))
		}
	case <-time.After(serveReturnTimeout):
		log.Warn("the server did not stop in time")
	}
}

// stopIdle stops a hub whose Server claimIdle found idle, in the order of
// docs/dev/design/m3-lifecycle/ §4.5 (O-3, I1): the listener first (the Server
// is already stopping, and nothing is in flight, so there is nothing to
// drain), the fixed line, the return of Serve, the stop of the upstream
// (stop), and then the one look at a failed owner check (§4.4, 2).
//
// The result: nil when the upstream was stopped and nothing is left (also
// when it had exited on its own after the claim); PhaseRuntime with the
// failed check, and its fixed line once, when the Server had seen one or the
// upstream had latched one before the stop (exit code 3); PhaseCleanup when
// the stop could not confirm that nothing is left (exit code 4), which wins
// over both (finish).
func stopIdle(log *slog.Logger, srv *Server, l net.Listener, up upstream.Upstream, serveEnd <-chan error, timeout time.Duration, stop func() error) error {
	shutdown(log, srv)
	// Closed here as well, before the line: Shutdown cannot close a
	// listener that Serve has not taken yet.
	_ = l.Close()
	log.Info(msgIdle, "idle_timeout", timeout)
	waitServe(log, serveEnd)
	stopErr := stop()

	// What the stop shows: only a latch of the exec upstream that came before
	// the stop (Err keeps it), or the Server's mark of a failed dial. A
	// failed check after the stop began is not latched (§4.4, 2).
	latched := isDone(up.Done()) && errors.Is(up.Err(), upstream.ErrNotVerified)
	if latched || isDone(srv.checkFailed()) {
		cause := errStoppedNotVerified
		if latched {
			cause = up.Err()
		}
		log.Error(msgStoppedNotVerified)
		return finish(log, false, PhaseRuntime, cause, stopErr)
	}
	return finish(log, false, 0, nil, stopErr)
}

// watchIdle starts the idle watch of a ready hub: at each tick (of tick, or
// of a ticker of idleInterval(timeout) when tick is nil), it asks
// srv.claimIdle, which reads the Server's clock under its lock. It closes
// idle when the Server claimed it, and then ends. end stops the watch and
// returns once it has ended.
func watchIdle(srv *Server, tick <-chan time.Time, ready stamp, timeout time.Duration) (idle <-chan struct{}, end func()) {
	idleCh := make(chan struct{})
	quit := make(chan struct{})
	ended := make(chan struct{})
	var ticker *time.Ticker
	if tick == nil {
		ticker = time.NewTicker(idleInterval(timeout))
		tick = ticker.C
	}
	go func() {
		defer close(ended)
		if ticker != nil {
			defer ticker.Stop()
		}
		for {
			select {
			case <-quit:
				return
			case _, ok := <-tick:
				if !ok {
					// A closed tick never ticks again.
					tick = nil
					continue
				}
			}
			if isDone(quit) {
				return
			}
			if srv.claimIdle(ready, timeout) {
				close(idleCh)
				return
			}
		}
	}()
	var once sync.Once
	return idleCh, func() {
		once.Do(func() { close(quit) })
		<-ended
	}
}

// idleInterval is the interval of the idle watch: timeout / 4, at most
// maxIdleInterval and at least minIdleInterval.
func idleInterval(timeout time.Duration) time.Duration {
	return max(min(timeout/4, maxIdleInterval), minIdleInterval)
}

// finish decides the result of Run once an upstream has been started, with
// one order for every path:
//
//  1. The upstream may be left running (the cause or the cleanup wraps
//     upstream.ErrLeftBehind, or the cleanup failed): PhaseCleanup.
//  2. ctx was done when the path was decided (canceled): nil. A failure
//     during a stop by the caller is not one of the hub. A start that failed
//     because OnUpstream could not record it is passed with canceled false
//     (docs/dev/design/m3-lifecycle/ §5.6).
//  3. Otherwise the phase of the path with its cause, or nil without one.
func finish(log *slog.Logger, canceled bool, phase Phase, cause, cleanup error) error {
	leftCause := errors.Is(cause, upstream.ErrLeftBehind)
	if leftCause || cleanup != nil {
		// The texts of the upstream package name what may be left (a pid, a
		// container name) and carry no values.
		left := cleanup
		if left == nil {
			left = cause
		}
		log.Error(msgLeftBehind, "error", left.Error())
		return &Error{Phase: PhaseCleanup, Err: errors.Join(cause, cleanup)}
	}
	if canceled || cause == nil {
		return nil
	}
	return &Error{Phase: phase, Err: cause}
}

// isRecordStage reports whether err is a failed start of the upstream because
// OnUpstream could not record it (upstream.StageRecord).
func isRecordStage(err error) bool {
	var startErr *upstream.StartError
	return errors.As(err, &startErr) && startErr.Stage == upstream.StageRecord
}

// upstreamDial is the Dial that Run gives the Server: Upstream.Dial, which
// checks the owner of the port for exec (spec §10 D55), with a failed check
// wrapped in ErrUpstreamNotVerified (the Server does not import upstream).
func upstreamDial(up upstream.Upstream) func(ctx context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		conn, err := up.Dial(ctx)
		if errors.Is(err, upstream.ErrNotVerified) {
			return nil, fmt.Errorf("%w: %w", ErrUpstreamNotVerified, err)
		}
		return conn, err
	}
}

// stopUpstream stops up, confirms that nothing is left, and then closes the
// writer of its output (Stop has returned, so the upstream writes nothing
// more). It returns the error of Stop. After timeout Stop goes to the forced
// stop, and still returns only after its confirmation.
func stopUpstream(up upstream.Upstream, output interface{ Close() error }, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := up.Stop(ctx)
	_ = output.Close()
	return err
}

// prepare does steps 1 and 2 of docs/dev/design/m1-hub/ §7: nothing is run.
// It collects every problem and returns them at once: PhaseConfig if any of
// them is one of the definition, PhasePrecondition otherwise.
func prepare(o RunOptions, env []string, hooks runHooks) (*plan, error) {
	var configProblems, preconditions []error

	var cfg *config.Config
	if o.ConfigPath == "" {
		configProblems = append(configProblems, errors.New("no server definition was given"))
	} else {
		var err error
		if o.ConfigData != nil {
			cfg, err = config.Parse(o.ConfigData, o.ConfigPath)
		} else {
			cfg, err = config.Load(o.ConfigPath)
		}
		if err != nil {
			configProblems = append(configProblems, err)
		}
	}

	name := o.Name
	if name == "" && o.ConfigPath != "" {
		name = strings.TrimSuffix(filepath.Base(o.ConfigPath), ".toml")
	}
	if !validName(name) {
		// The name is not repeated: it may be anything.
		configProblems = append(configProblems, errors.New("the server name must match [A-Za-z0-9][A-Za-z0-9_.-]{0,62}"))
	}

	p := &plan{cfg: cfg, name: name, key: o.Key}
	if cfg != nil {
		// Secret references: the form, and whether env: variables are set.
		// The op provider can check without a path.
		resolver := hooks.newResolver(env, "")
		for _, problem := range unjoin(resolver.Check(cfg.Secrets)) {
			var se *secret.Error
			if errors.As(problem, &se) && se.Kind == secret.KindNotSet {
				preconditions = append(preconditions, problem)
			} else {
				configProblems = append(configProblems, problem)
			}
		}
		if usesOp(cfg.Secrets) {
			path, err := procenv.LookPath(opName, env)
			if err != nil {
				preconditions = append(preconditions, fmt.Errorf("the 1Password CLI (op) is needed for an op:// secret and was not found in PATH: %w", err))
			}
			p.opPath = path
		}
		if cfg.Upstream.Kind == config.KindExec {
			path, err := procenv.LookPath(cfg.Upstream.Command, env)
			if err != nil {
				// The command is a value of the definition: not repeated.
				preconditions = append(preconditions, fmt.Errorf("upstream.command was not found in PATH or is not an executable file: %w", err))
			}
			p.cmdPath = path
			// The self-test of the owner check (spec §10 D57): before the
			// secrets, so that op is not run (and approved) for a hub that
			// cannot verify its upstream. prepare runs nothing, which the
			// self-test needs (see upstream.CheckOwnerSupport).
			if err := hooks.checkOwnerSupport(); err != nil {
				preconditions = append(preconditions, err)
			}
		}
		if cfg.Upstream.Kind == config.KindDocker {
			path, err := procenv.LookPath(dockerName, env)
			if err != nil {
				preconditions = append(preconditions, fmt.Errorf("the docker command is needed for an upstream of kind docker and was not found in PATH: %w", err))
			}
			p.dockerPath = path
		}
	}

	if err := CheckSocketPath(o.SocketPath); err != nil {
		preconditions = append(preconditions, err)
	}

	switch {
	case len(configProblems) > 0:
		return nil, &Error{Phase: PhaseConfig, Err: errors.Join(append(configProblems, preconditions...)...)}
	case len(preconditions) > 0:
		return nil, &Error{Phase: PhasePrecondition, Err: errors.Join(preconditions...)}
	}
	return p, nil
}

// resolveSecrets does step 5: it resolves every secret within timeout. A
// failure is PhaseSecrets, or PhasePrecondition when op could not be started.
// The caller looks at its own ctx first, and logs the detail of a failure.
func resolveSecrets(ctx context.Context, p *plan, env []string, timeout time.Duration, hooks runHooks) (map[string]secret.Value, error) {
	if len(p.cfg.Secrets) == 0 {
		return map[string]secret.Value{}, nil
	}
	if timeout <= 0 {
		timeout = defaultSecretTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	values, err := hooks.newResolver(env, p.opPath).Resolve(ctx, p.cfg.Secrets)
	if err == nil {
		return values, nil
	}
	phase := PhaseSecrets
	var se *secret.Error
	if errors.As(err, &se) && se.Kind == secret.KindUnavailable {
		phase = PhasePrecondition
	}
	return nil, &Error{Phase: phase, Err: err}
}

// newResolver returns the resolver of Run: env: first, then op (§4.1).
func newResolver(env []string, opPath string) *secret.Resolver {
	return secret.NewResolver(
		&secret.EnvProvider{Env: env},
		&secret.OpProvider{Path: opPath, Env: env},
	)
}

// usesOp reports whether any reference needs op.
func usesOp(refs map[string]string) bool {
	for _, ref := range refs {
		if secret.SchemeOf(ref) == "op" {
			return true
		}
	}
	return false
}

// unjoin returns the errors that errors.Join put together, or err alone.
func unjoin(err error) []error {
	if err == nil {
		return nil
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		return joined.Unwrap()
	}
	return []error{err}
}

// validName reports whether name matches [A-Za-z0-9][A-Za-z0-9_.-]{0,62}.
func validName(name string) bool {
	if name == "" || len(name) > 63 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		case i > 0 && (c == '_' || c == '.' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// pathEntryCount returns how many entries the PATH of env has. An empty PATH
// has none.
func pathEntryCount(env []string) int {
	path, _ := procenv.Get(env, "PATH")
	if path == "" {
		return 0
	}
	return len(strings.Split(path, ":"))
}

// lookup gives the values of placeholders.
type lookup struct {
	secrets map[string]secret.Value
	port    string
}

func newLookup(values map[string]secret.Value, port int) lookup {
	return lookup{secrets: values, port: strconv.Itoa(port)}
}

// all resolves ${secrets.X} and ${port}. It is the one place where Run
// reveals a secret; the values go into the injected headers and the
// environment of the upstream, and nowhere else.
func (l lookup) all(r config.Ref) (string, bool) {
	if r == config.RefPort {
		return l.port, true
	}
	if r.Namespace != config.NamespaceSecrets {
		return "", false
	}
	v, ok := l.secrets[r.Name]
	if !ok {
		return "", false
	}
	return v.Reveal(), true
}

// portOnly resolves ${port} only: the arguments never get a secret.
func (l lookup) portOnly(r config.Ref) (string, bool) {
	if r == config.RefPort {
		return l.port, true
	}
	return "", false
}

// injectFunc expands [inject.headers] and checks the values. The values stay
// inside the returned function. Errors name the header, never its value.
func injectFunc(headers []config.Pair, l lookup) (func(h http.Header), error) {
	type header struct{ name, value string }
	expanded := make([]header, 0, len(headers))
	for _, pair := range headers {
		value, err := pair.Value.Expand(l.all)
		if err != nil {
			return nil, fmt.Errorf("inject.headers.%s: %w", pair.Name, err)
		}
		if err := config.CheckHeaderValue(value); err != nil {
			return nil, fmt.Errorf("inject.headers.%s: the value after expansion is not usable: %w", pair.Name, err)
		}
		expanded = append(expanded, header{name: pair.Name, value: value})
	}
	return func(h http.Header) {
		for _, e := range expanded {
			h.Set(e.name, e.value)
		}
	}, nil
}

// execSpec builds the spec of the exec upstream: the arguments with ${port},
// and an environment of the base variables of env and [inject.env] (which
// wins over a base variable of the same name).
//
// The PATH of that environment is cleaned whatever its source (U1). The PATH
// of env is clean already, so what is removed here came from
// inject.env.PATH: a value of the definition, which may hold a secret. Only
// the numbers are logged. The command was looked up with the PATH of env,
// not with this one.
func execSpec(p *plan, env []string, dir string, port int, l lookup, log *slog.Logger) (upstream.ExecSpec, error) {
	args, err := expandArgs(p.cfg.Upstream.Args, l)
	if err != nil {
		return upstream.ExecSpec{}, err
	}

	injected := make(map[string]bool, len(p.cfg.Env))
	for _, pair := range p.cfg.Env {
		injected[pair.Name] = true
	}
	childEnv := upstream.Env{}
	for _, name := range execBaseEnv {
		if value, ok := procenv.Get(env, name); ok && !injected[name] {
			childEnv = append(childEnv, name+"="+value)
		}
	}
	for _, pair := range p.cfg.Env {
		entry, err := expandEnv(pair, l)
		if err != nil {
			return upstream.ExecSpec{}, err
		}
		childEnv = append(childEnv, entry)
	}

	// Only a PATH from [inject.env] needs it: the PATH of env is clean, but
	// cleaning it again would report its "PATH=" (one empty entry) once more,
	// and as if it came from the definition.
	if injected["PATH"] {
		clean, removed := procenv.CleanPath(childEnv)
		if len(removed) > 0 {
			log.Warn(msgInjectPathRemoved, "removed_count", len(removed), "remaining_count", pathEntryCount(clean))
		}
		childEnv = clean
	}

	return upstream.ExecSpec{Path: p.cmdPath, Args: args, Env: childEnv, Dir: dir, Port: port}, nil
}

// expandArgs expands ${port} in upstream.args. Errors name the argument by
// its index, never its value.
func expandArgs(templates []config.Template, l lookup) ([]string, error) {
	args := make([]string, 0, len(templates))
	for i, arg := range templates {
		value, err := arg.Expand(l.portOnly)
		if err != nil {
			return nil, fmt.Errorf("upstream.args[%d]: %w", i, err)
		}
		args = append(args, value)
	}
	return args, nil
}

// expandEnv expands one variable of [inject.env] into "NAME=value". A value
// with a NUL byte cannot reach a process (an exec upstream, or `docker run`,
// which passes it into the container with -e NAME), so it is refused here,
// before anything is started. Errors name the variable, never its value.
func expandEnv(pair config.Pair, l lookup) (string, error) {
	value, err := pair.Value.Expand(l.all)
	if err != nil {
		return "", fmt.Errorf("inject.env.%s: %w", pair.Name, err)
	}
	if strings.ContainsRune(value, 0) {
		return "", fmt.Errorf("inject.env.%s: the value after expansion contains a NUL byte", pair.Name)
	}
	return pair.Name + "=" + value, nil
}

// isDone reports whether ch is closed, without blocking.
func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// logLines writes each line of the upstream's output as one log record. The
// Redactor's writer in front of it hands over whole lines, with the resolved
// secrets already replaced.
type logLines struct{ log *slog.Logger }

func (w logLines) Write(p []byte) (int, error) {
	w.log.Info(msgUpstreamOutput, "line", strings.TrimSuffix(string(p), "\n"))
	return len(p), nil
}
