package upstream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// groupPollInterval is the pause between two looks at the process group
// while waiting for it to become empty.
const groupPollInterval = 10 * time.Millisecond

// ExecSpec describes an upstream that is an executable listening on a
// loopback port. Do not log or print a spec: Env may hold secrets.
type ExecSpec struct {
	// Path is the absolute path of the executable. It is not looked up.
	Path string
	// Args are the arguments, with every placeholder already expanded.
	Args []string
	// Env is the whole environment of the child. Nil means empty: the
	// environment of this process is never inherited.
	Env Env
	// Dir is the working directory of the child. Empty means that of this
	// process.
	Dir string
	// Port is the loopback port the child is told to listen on (from
	// PickLoopbackPort). URL() is built from it.
	Port int
}

// validate reports the first problem of s. The messages carry no values.
func (s ExecSpec) validate() error {
	switch {
	case s.Path == "":
		return errors.New("executable path is empty")
	case !filepath.IsAbs(s.Path):
		return errors.New("executable path is not absolute")
	case s.Port < 1 || s.Port > 65535:
		return errors.New("port is not between 1 and 65535")
	}
	return nil
}

// execHooks are the points where the tests replace the system: sending
// signals, how long a forced stop may take to be confirmed, the reads of the
// owner check, and two points inside Dial.
type execHooks struct {
	kill     func(pid int, sig syscall.Signal) error
	killWait time.Duration
	owner    ownerHooks
	// beforeDial, if not nil, runs in Dial after the check before the dial
	// and before the dial; afterDial runs after the dial and before the
	// check after it. They make the gaps between the steps deterministic.
	beforeDial func()
	afterDial  func()
}

var defaultExecHooks = execHooks{kill: syscall.Kill, killWait: cleanupMargin, owner: defaultOwnerHooks()}

// StartExec starts the executable of s in a session of its own (Setsid),
// whose process group id is its pid, and returns once it is ready and the
// listener on its port has been found in that group (the owner check).
//
// The owner check (docs/dev/design/m2-owner-check/ §3): after the readiness
// request, the listener on 127.0.0.1:<port> must be held by a process of the
// group of the child, on exactly 127.0.0.1 over AF_INET, without
// SO_REUSEPORT; on Linux, it must also be the only listener that can receive
// connections to 127.0.0.1:<port>. If it is not, the start fails with
// StageOwner (Err is an *OwnerError). The listener found here is the one
// that Dial checks for every new connection.
//
// ctx limits only the start and the wait for readiness. After StartExec has
// returned, ending ctx does nothing to the child, which lives until Stop is
// called or it exits on its own. If ctx ends during the start, the child is
// stopped and the error wraps ctx.Err().
//
// An invalid spec or invalid options, and a failure to start the process,
// are a *StartError with StageSpawn. A child that exits before it is ready
// is StageExited (Err is an *ExitError), and one that is not ready within
// Options.ReadyTimeout is StageReady. An error of Options.OnSpawn, which is
// called right after the start and before the wait for readiness, is
// StageRecord. Whenever StartExec returns an error,
// it has stopped the child first (SIGTERM to the group, SIGKILL after
// Options.StopGrace) and waited for it; if it could not confirm that, the
// error also wraps ErrLeftBehind.
func StartExec(ctx context.Context, s ExecSpec, o Options) (Upstream, error) {
	return startExec(ctx, s, o, defaultExecHooks)
}

func startExec(ctx context.Context, s ExecSpec, o Options, hooks execHooks) (Upstream, error) {
	if err := o.validate(); err != nil {
		return nil, &StartError{Stage: StageSpawn, Err: err}
	}
	if err := s.validate(); err != nil {
		return nil, &StartError{Stage: StageSpawn, Err: err}
	}
	base := loopbackURL(s.Port)
	target := readyTarget(base, o.ReadyPath)
	if err := ctx.Err(); err != nil {
		return nil, startCanceled(err)
	}
	log := o.logger()

	// The command is not built with exec.Command or exec.CommandContext:
	// nothing is looked up, and ctx must not kill the child after the start.
	cmd := &exec.Cmd{
		Path: s.Path,
		Args: append([]string{s.Path}, s.Args...),
		// Never nil: os/exec passes the environment of this process on then.
		Env: append([]string{}, s.Env...),
		Dir: s.Dir,
		// A session of its own, whose only process group has the id of the
		// child: signals reach the whole group, a Ctrl-C in the terminal of
		// the hub does not reach the child directly (the child is not in the
		// foreground job, and has no controlling terminal), and no process
		// outside the session can join the group (setpgid answers EPERM), so
		// that the owner check sees only the child and its descendants.
		// Setpgid must not be set as well: the child would call setpgid after
		// setsid and fail to start with EPERM.
		SysProcAttr: &syscall.SysProcAttr{Setsid: true},
		WaitDelay:   waitDelay,
	}
	if o.Output != nil {
		output := &outputWriter{w: o.Output}
		cmd.Stdout = output
		cmd.Stderr = output
	}
	if err := cmd.Start(); err != nil {
		log.Debug("upstream process could not be started", "path", s.Path, "error", spawnError(err).Error())
		return nil, &StartError{Stage: StageSpawn, Err: spawnError(err)}
	}

	u := &execUpstream{
		url:      *base,
		port:     s.Port,
		pid:      cmd.Process.Pid,
		cmd:      cmd,
		log:      log,
		grace:    o.stopGrace(),
		hooks:    hooks,
		done:     make(chan struct{}),
		stopDone: make(chan struct{}),
		force:    make(chan struct{}),
	}
	go u.wait()
	log.Info("upstream process started", "path", s.Path, "pid", u.pid, "port", s.Port, "env", s.Env)

	// Never return an error with the child still running. The cleanup has
	// its own time limit (StopGrace, then cleanupMargin), apart from ctx.
	fail := func(startErr error) (Upstream, error) {
		if err := u.Stop(context.Background()); err != nil {
			return nil, errors.Join(startErr, err)
		}
		return nil, startErr
	}

	// Before the wait for ready, and whatever ctx says: a caller that cannot
	// record the child must not have it running unrecorded (StageRecord).
	if err := o.spawned(SpawnInfo{PID: u.pid}, log); err != nil {
		return fail(err)
	}

	started := time.Now()
	outcome, readyErr := waitReady(ctx, target, o.ReadyAnyStatus, o.ReadyTimeout, u.done)
	var startErr error
	switch outcome {
	case readyOK:
		alive := func() bool { return !u.group().reaped() }
		id, reason := findListener(hooks.owner, u.pid, s.Port, alive)
		switch {
		case ctx.Err() != nil:
			// ctx ended during the check: the start was canceled, whatever
			// the check found.
			startErr = startCanceled(ctx.Err())
		case reason != "":
			u.logOwnerFailure(reason, "ready")
			startErr = &StartError{Stage: StageOwner, Err: &OwnerError{Reason: reason, Port: s.Port, atReady: true}}
		default:
			u.owner = id
			log.Info("upstream is ready", "pid", u.pid, "elapsed", time.Since(started))
			return u, nil
		}
	case readyExited:
		// Stop has not been called yet, so Err is the *ExitError.
		startErr = &StartError{Stage: StageExited, Err: u.Err()}
	case readyCanceled:
		startErr = startCanceled(readyErr)
	default:
		// The last attempt is flattened into the message: its error may be a
		// context.DeadlineExceeded of the attempt, which must not look like
		// the end of the caller's ctx.
		startErr = &StartError{Stage: StageReady, Err: errors.New("no ready response before the ready timeout (last attempt: " + readyErr.Error() + ")")}
	}

	return fail(startErr)
}

// startCanceled wraps the error of a ctx that ended during the start.
func startCanceled(err error) error {
	return fmt.Errorf("upstream start canceled: %w", err)
}

// execUpstream is the Upstream of StartExec.
type execUpstream struct {
	url   url.URL
	port  int
	pid   int // of the child; also the id of its process group
	cmd   *exec.Cmd
	log   *slog.Logger
	grace time.Duration
	hooks execHooks
	// owner is the listener found at ready. Set before StartExec returns u;
	// read only after.
	owner listenerID

	done chan struct{} // closed by wait

	mu sync.Mutex
	// stopFirst: Stop was called before done closed and before a failed
	// owner check latched. Decided under mu, together with closing done and
	// with ownerErr, so that Err has one answer.
	stopFirst bool
	// latched is the first failed owner check of Dial; from then on Dial
	// fails at once with it.
	latched *OwnerError
	// ownerErr is latched if the latch came before done closed and before
	// any call of Stop: then it is the value of Err.
	ownerErr *OwnerError
	// exitErr is the value of Err, set when done closes.
	exitErr error
	// groupEmptyAtExit: the process group had no member left when the child
	// was reaped. Written before done closes; read only after.
	groupEmptyAtExit bool

	stopOnce  sync.Once
	stopDone  chan struct{} // closed when the first Stop has finished
	stopErr   error         // result of the first Stop; read after stopDone
	force     chan struct{} // closed when a caller of Stop ran out of time
	forceOnce sync.Once
}

func (u *execUpstream) URL() *url.URL {
	copied := u.url
	return &copied
}

func (u *execUpstream) Done() <-chan struct{} { return u.done }

func (u *execUpstream) Err() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.exitErr
}

// wait reaps the child and closes done. cmd.Wait returns when the child has
// exited and its output has been read to the end, or WaitDelay after the
// exit, when os/exec closes the pipes. Either way nothing is written to
// Options.Output after it has returned.
func (u *execUpstream) wait() {
	waitErr := u.cmd.Wait()
	exitErr := exitErrorFromState(u.cmd.ProcessState)

	// Look at the group right after reaping the child. If it is already
	// empty, a later Stop neither looks at the group id again nor signals
	// it: from now on the id can be given to an unrelated group.
	groupEmpty := u.groupEmpty()

	u.mu.Lock()
	u.groupEmptyAtExit = groupEmpty
	requested := u.stopFirst
	switch {
	case requested:
	case u.ownerErr != nil:
		// The cause decided first wins: the exit is most likely the result
		// of the SIGTERM that the latch sent.
		u.exitErr = u.ownerErr
	default:
		u.exitErr = exitErr
	}
	close(u.done)
	u.mu.Unlock()

	// os/exec reports ErrWaitDelay only for a child that exited with code 0;
	// for any other exit the cut-off is not visible here.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		u.log.Warn("upstream output was cut off: another process kept it open after the upstream exited", "pid", u.pid)
	}
	level := slog.LevelWarn
	if requested {
		level = slog.LevelInfo
	}
	u.log.Log(context.Background(), level, "upstream process exited",
		"pid", u.pid, "code", exitErr.Code, "signal", exitErr.Signal, "requested", requested, "group_empty", groupEmpty)
}

func (u *execUpstream) Stop(ctx context.Context) error {
	// Which came first, this Stop or a latch, is decided here under mu; the
	// latch decides it the same way (latch). Who starts the termination
	// does not matter for Err.
	u.mu.Lock()
	if !isClosed(u.done) && u.ownerErr == nil {
		u.stopFirst = true
	}
	u.mu.Unlock()
	u.startTerminate()
	select {
	case <-u.stopDone:
	case <-ctx.Done():
		// This caller cannot wait any longer: go to the forced stop. The
		// result still comes only after the confirmation.
		u.forceOnce.Do(func() { close(u.force) })
		<-u.stopDone
	}
	return u.stopErr
}

// startTerminate starts the one termination of the child, for Stop and for
// the latch, unless it has started already.
func (u *execUpstream) startTerminate() {
	u.stopOnce.Do(func() {
		running := !isClosed(u.done)
		go func() {
			u.stopErr = u.terminate(running)
			close(u.stopDone)
		}()
	})
}

// Dial opens a new connection to the port of the child, checking the
// listener before and after the dial (see Upstream.Dial). The steps:
//
//  1. a failed check latched before: fail without dialing;
//  2. the check before the dial;
//  3. the dial;
//  4. the check after the dial, on the connection that is open now.
//
// A failure of step 2 or 4 latches (latch), unless Stop was called before
// done closed and before any latch.
// Nothing is written to the connection here.
func (u *execUpstream) Dial(ctx context.Context) (net.Conn, error) {
	u.mu.Lock()
	latched := u.latched
	u.mu.Unlock()
	if latched != nil {
		return nil, latched
	}
	if reason := recheckListener(u.hooks.owner, u.port, u.owner); reason != "" {
		return nil, u.latch(reason, "before_dial")
	}
	if u.hooks.beforeDial != nil {
		u.hooks.beforeDial()
	}
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp4", u.url.Host)
	if err != nil {
		return nil, err
	}
	if u.hooks.afterDial != nil {
		u.hooks.afterDial()
	}
	if reason := recheckListener(u.hooks.owner, u.port, u.owner); reason != "" {
		_ = conn.Close()
		return nil, u.latch(reason, "after_dial")
	}
	// Another Dial may have latched in the meantime: from then on, no
	// connection is handed out (spec §10 D55).
	u.mu.Lock()
	latched = u.latched
	u.mu.Unlock()
	if latched != nil {
		_ = conn.Close()
		return nil, latched
	}
	return conn, nil
}

// errStopping is what Dial returns when a check fails after a Stop that came
// before done closed and before anything latched (stopFirst): the listener is most likely gone because the
// child is being stopped, as asked. It does not wrap ErrNotVerified.
var errStopping = errors.New("the upstream is being stopped")

// latch records a failed check of Dial and returns the error of every later
// Dial. The first failure also logs it and starts to stop the child: the
// port can no longer be trusted, and the hub ends (spec §10 D53). Under mu
// it decides Err the way Stop does: the failure becomes Err only if done has
// not closed and Stop has not been called.
//
// A failure after a call of Stop that came before done closed and before the
// first latch (stopFirst; a Stop after done does not count) is not a failed
// owner check: the caller is stopping the child, which closes
// its listener (a dial that http.Transport goes on with after the hub has
// drained its requests ends here; docs/dev/design/m2-owner-check/ §5.1). It
// latches nothing, logs no error, starts no stop of its own, and returns
// errStopping. The connection is closed all the same. A child that exits or
// closes its listener without Stop is still a failed check.
func (u *execUpstream) latch(reason OwnerReason, when string) error {
	u.mu.Lock()
	if u.latched == nil && u.stopFirst {
		u.mu.Unlock()
		u.log.Debug("no connection to the upstream: its port was checked while it was being stopped",
			"reason", string(reason), "port", u.port, "pid", u.pid, "when", when)
		return errStopping
	}
	first := u.latched == nil
	if first {
		u.latched = &OwnerError{Reason: reason, Port: u.port}
		if !isClosed(u.done) && !u.stopFirst {
			u.ownerErr = u.latched
		}
	}
	latched := u.latched
	u.mu.Unlock()
	if first {
		u.logOwnerFailure(reason, when)
		u.startTerminate()
	}
	return latched
}

// logOwnerFailure logs a failed owner check: the fixed reason, the port, the
// pid of the child and when it happened (ready, before_dial, after_dial).
func (u *execUpstream) logOwnerFailure(reason OwnerReason, when string) {
	u.log.Error("the listener on the upstream's port could not be verified; stopping the upstream",
		"reason", string(reason), "port", u.port, "pid", u.pid, "when", when)
}

// terminate stops the process group and confirms that it is empty. running
// says whether the child was still running when the stop started (by Stop,
// or by the latch of a failed owner check).
func (u *execUpstream) terminate(running bool) error {
	if running {
		u.log.Info("stopping upstream process", "pid", u.pid)
		grace := time.NewTimer(u.grace)
		defer grace.Stop()
		u.signalGroup(syscall.SIGTERM)
		select {
		case <-u.done:
			// The child is gone. The rest of its group, if any, may use what
			// is left of the grace period.
			if u.waitGroupEmpty(grace.C, u.force) {
				return nil
			}
		case <-grace.C:
		case <-u.force:
		}
		u.log.Warn("upstream process group did not stop gracefully; sending SIGKILL", "pid", u.pid)
	} else if u.waitGroupEmpty(nil, closedChan) {
		// The child exited on its own and left nobody behind.
		return nil
	}

	// Forced stop, also for what an upstream that exited on its own left in
	// its group.
	u.signalGroup(syscall.SIGKILL)
	limit := time.NewTimer(u.hooks.killWait)
	defer limit.Stop()
	select {
	case <-u.done:
	case <-limit.C:
		return u.leftBehind("the process did not exit after SIGKILL")
	}
	if !u.waitGroupEmpty(limit.C, nil) {
		return u.leftBehind("its process group still has members after SIGKILL")
	}
	return nil
}

// closedChan is a channel that is always ready, for a waitGroupEmpty that
// looks once and does not wait.
var closedChan = func() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}()

// leftBehind builds the error of a cleanup that could not confirm that the
// process group is gone. The pid tells the user what to look for.
func (u *execUpstream) leftBehind(what string) error {
	return fmt.Errorf("upstream process (pid %d): %s: %w", u.pid, what, ErrLeftBehind)
}

// group returns the process group of the child, for signalGroup and
// probeGroup.
func (u *execUpstream) group() processGroup {
	return processGroup{pid: u.pid, process: u.cmd.Process, kill: u.hooks.kill, log: u.log}
}

// signalGroup sends sig to the process group of the child (see
// processGroup.signal).
func (u *execUpstream) signalGroup(sig syscall.Signal) { u.group().signal(sig) }

// probeGroup reports whether the process group of the child is empty (see
// processGroup.probe).
func (u *execUpstream) probeGroup() (empty bool, answer string) { return u.group().probe() }

// processGroup is a supervised process that was started in a process group
// of its own (Setpgid: every docker command of StartDocker) or in a session
// of its own (Setsid: the child of StartExec); either way the id of the
// group is its pid.
type processGroup struct {
	pid     int
	process *os.Process // started from the pid; tells whether it was reaped
	kill    func(pid int, sig syscall.Signal) error
	log     *slog.Logger
}

// reaped reports whether cmd.Wait has already reaped the process. Until then
// the pid, and with it the id of the group, cannot be given to anybody else.
// After that the id stays taken only while the group has members.
func (g processGroup) reaped() bool {
	return errors.Is(g.process.Signal(syscall.Signal(0)), os.ErrProcessDone)
}

// signal sends sig to the process group.
//
// A group id is signaled only before the child has been reaped, or right
// after the group was seen to have members. The child is reaped inside
// cmd.Wait, up to WaitDelay before Done closes, so Done does not tell: once
// the child is reaped and the group is empty, the id can belong to an
// unrelated group, which must not be signaled.
//
// What is left is the moment between the check (is the child reaped, and if
// so, does the group have members) and the signal. If the child is reaped
// within it, or the last member exits, and the id is then given to a new
// group, the signal goes there. Closing that gap would take learning of the
// exit without reaping the child (waitid with WNOWAIT, kqueue), which this
// does not do.
func (g processGroup) signal(sig syscall.Signal) {
	if g.pid <= 1 {
		return // never signal "every process" (-1) or the caller's own group (0)
	}
	if g.reaped() {
		if empty, answer := g.probe(); empty {
			g.log.Debug("not signaling the upstream process group: nothing is left of it",
				"pid", g.pid, "signal", sig.String(), "answer", answer)
			return
		}
	}
	err := g.kill(-g.pid, sig)
	if err != nil && !errors.Is(err, syscall.ESRCH) {
		g.log.Debug("signaling the upstream process group failed", "pid", g.pid, "signal", sig.String(), "error", err.Error())
	}
}

// waitGroupEmpty waits until the process group of the child has no member
// that is still running, and reports whether it saw that. It gives up when
// timeout fires or stop is closed; nil channels never do. It must only be
// called after done is closed.
func (u *execUpstream) waitGroupEmpty(timeout <-chan time.Time, stop <-chan struct{}) bool {
	u.mu.Lock()
	known := u.groupEmptyAtExit
	u.mu.Unlock()
	if known {
		return true
	}
	began := time.Now()
	var answers []string // the distinct answers of the probe, in order
	finish := func(empty bool) bool {
		u.log.Debug("looked for what is left of the upstream process group",
			"pid", u.pid, "empty", empty, "answers", answers, "elapsed", time.Since(began))
		return empty
	}
	ticker := time.NewTicker(groupPollInterval)
	defer ticker.Stop()
	for {
		empty, answer := u.probeGroup()
		if len(answers) == 0 || answers[len(answers)-1] != answer {
			answers = append(answers, answer)
		}
		if empty {
			return finish(true)
		}
		select {
		case <-timeout:
			return finish(false)
		case <-stop:
			return finish(false)
		case <-ticker.C:
		}
	}
}

// groupEmpty reports whether the process group of the child has no member
// that is still running. False also means "cannot tell".
func (u *execUpstream) groupEmpty() bool {
	empty, _ := u.probeGroup()
	return empty
}

// probe reports whether the process group has no member that is still
// running, with a word for the log about what it saw. False also means
// "cannot tell".
//
// Signal 0 to the group answers ESRCH when the group does not exist. A group
// that holds only zombies (killed processes that nobody has reaped yet) still
// exists, and the two systems answer differently for it (measured with the
// tests of this package, 2026-11-28):
//
//   - Linux answers success, the same as for running members, so the members
//     are looked up in /proc. Where nothing reaps orphans (a container whose
//     PID 1 is not an init), the zombies stay for good. The group counts as
//     empty only if /proc shows its members and every one is a zombie.
//   - macOS answers EPERM, the same as for members of another user. That is
//     "cannot tell", and the callers poll: launchd reaped the zombies within
//     about 10ms.
func (g processGroup) probe() (empty bool, answer string) {
	if g.pid <= 1 {
		return false, "not probed"
	}
	err := g.kill(-g.pid, 0)
	switch {
	case errors.Is(err, syscall.ESRCH):
		return true, "no such group"
	case err != nil:
		return false, err.Error()
	case runtime.GOOS != "linux":
		return false, "has members"
	default:
		return linuxGroupEmpty("/proc", g.pid)
	}
}

// linuxGroupEmpty decides about a group that answered signal 0 with success
// on Linux: it is empty only if procDir (/proc) shows members of it and every
// one is a zombie. When in doubt, something is left.
func linuxGroupEmpty(procDir string, pgid int) (empty bool, answer string) {
	switch running, zombies, ok := linuxGroupMembers(procDir, pgid); {
	case !ok:
		return false, "has members that /proc does not let us see"
	case running > 0:
		return false, "has running members"
	case zombies > 0:
		return true, "has only zombies"
	default:
		// The group exists but none of its members showed up. They may have
		// gone in between (the next look says ESRCH then), or /proc hides
		// them. Either way this is not the place to conclude "empty".
		return false, "has members that /proc does not show"
	}
}

// linuxGroupMembers counts the processes of the group pgid under procDir
// (/proc), split into zombies and the rest. ok is false when it cannot tell:
// procDir cannot be listed, or the stat file of some process cannot be read
// or parsed, so that a member may have been missed. A process whose stat file
// is gone has exited meanwhile and is not counted.
func linuxGroupMembers(procDir string, pgid int) (running, zombies int, ok bool) {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return 0, 0, false
	}
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(procDir, entry.Name(), "stat"))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			continue // the process went away meanwhile
		}
		if err != nil {
			return 0, 0, false
		}
		state, group, parsed := parseProcStat(data)
		if !parsed {
			return 0, 0, false
		}
		switch {
		case group != pgid:
		case state == 'Z' || state == 'X':
			zombies++
		default:
			running++
		}
	}
	return running, zombies, true
}

// parseProcStat reads the state and the process group from the contents of
// /proc/<pid>/stat: "pid (comm) state ppid pgrp ...". comm may contain
// spaces and parentheses, so the fields are counted from the last ")".
func parseProcStat(data []byte) (state byte, pgrp int, ok bool) {
	end := bytes.LastIndexByte(data, ')')
	if end < 0 {
		return 0, 0, false
	}
	fields := bytes.Fields(data[end+1:])
	if len(fields) < 3 || len(fields[0]) != 1 {
		return 0, 0, false
	}
	pgrp, err := strconv.Atoi(string(fields[2]))
	if err != nil {
		return 0, 0, false
	}
	return fields[0][0], pgrp, true
}
