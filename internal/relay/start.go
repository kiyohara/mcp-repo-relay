package relay

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// The start of the hub, or the reuse of a running one
// (docs/dev/design/m2-relay/ §5).

const (
	// pollInterval is the pause between the rounds of the wait (§5.5).
	pollInterval = 100 * time.Millisecond
	// healthTimeout bounds one health request (§5.4).
	healthTimeout = time.Second
	// maxHealthBody bounds what is read of a health response (§5.4).
	maxHealthBody = 4 << 10
	// defaultConfigWriteLimit bounds the write of the definition to the
	// stdin of the hub, right after its start (§5.5).
	defaultConfigWriteLimit = 5 * time.Second
	// maxCopiedLines and maxCopiedBytes bound what is copied from hub.log
	// to stderr after a failed start: the last lines that fit (§5.7).
	maxCopiedLines = 50
	maxCopiedBytes = 16 << 10
	// lockFD is the descriptor of the lock in the hub: ExtraFiles[0].
	lockFD = 3
	// logMode is the mode of hub.log when the relay creates it.
	logMode = 0o600
	// prefix starts every line that the relay writes to stderr (§9.3).
	prefix = "mcp-repo-relay: "
)

// starter starts the hub of a key or finds the running one. One relay keeps
// one starter for its life; Q5b sets allowStart.
type starter struct {
	o Options

	// allowStart, when not nil, is asked whether this relay may start the
	// hub, after it took the lock, found no record of a failed start since
	// it began to wait, and found no usable hub on a second look; it is
	// called with the lock held, before the stale socket is removed.
	// respawn is false for the first start of the relay (it has not been
	// connected to any hub yet) and true for a start after it lost a hub
	// it was connected to. A nil result allows the start. Otherwise the
	// relay releases the lock, writes no record, leaves the socket alone,
	// and returns that error (docs/dev/design/m2-relay/ §13.3, Q4): KindLost
	// when the hook decided to refuse, KindPrecondition when it could not
	// read or write the state that it needs to decide. nil allows every
	// start.
	allowStart func(respawn bool) *Error

	// configWriteLimit bounds the write of the definition to the hub's
	// stdin; 0 means defaultConfigWriteLimit. Tests make it shorter.
	configWriteLimit time.Duration

	// Seams for the tests; nil means the real thing.
	//
	// now is the clock of the deadlines (time.Now).
	now func() time.Time
	// health looks at the health of a socket (checkHealth).
	health func(ctx context.Context, path, key string, timeout time.Duration) (health, bool)
	// spawned is told of every hub that this relay started, with a channel
	// that is closed once the relay has waited for its end.
	spawned func(p *os.Process, done <-chan struct{})
}

// clock returns the time of the deadlines.
func (s *starter) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// look looks at the health of the socket at path once, for at most timeout.
// present tells whether something may be there (checkHealth).
func (s *starter) look(ctx context.Context, path string, timeout time.Duration) (h health, present bool) {
	if s.health != nil {
		return s.health(ctx, path, s.o.Dir.Key, timeout)
	}
	return checkHealth(ctx, path, s.o.Dir.Key, timeout)
}

// health is what one look at the health of a socket gives (§5.4).
type health int

const (
	// healthWait: nothing usable yet (no socket, refused, 503 of the own
	// key, a time-out, an answer that does not parse).
	healthWait health = iota
	// healthUsable: 200, status ok, and the own key.
	healthUsable
	// healthOtherKey: 200 or 503 with another key, or with none: another
	// key's hub, or a hub in the foreground, listens on this path.
	healthOtherKey
)

// ownHub is a hub that this relay started.
type ownHub struct {
	cmd *exec.Cmd
	// lock is this relay's descriptor of hub.lock. The hub holds the same
	// lock on its fd 3.
	lock *state.Lock
	// socket is the path the hub was told to listen on.
	socket string
	// logOffset is the size of hub.log right before the start: the lines
	// of this start come after it.
	logOffset int64
	// configWriter is the write end of the hub's stdin, until writeConfig.
	configWriter *os.File
	// done is closed when the hub has ended and state is set.
	done  chan struct{}
	state *os.ProcessState
}

// start returns the socket of a usable hub of the key: one that runs
// already, one that another relay starts, or one that it starts itself
// (docs/dev/design/m2-relay/ §5.5). respawn tells allowStart which start this
// is.
//
// A failure is an *Error. When ctx is done while it waits, it returns
// ctx.Err() at once, without stopping a hub that it started (the hub goes
// on starting, and the next relay uses it).
func (s *starter) start(ctx context.Context, respawn bool) (string, error) {
	o := s.o
	if err := checkOptions(o); err != nil {
		return "", err
	}
	stderr := o.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	t0 := s.clock()
	// Without a hub of its own, the wait ends at t0 + StartBudget; once it
	// starts one, at the start of that hub + StartBudget (§5.5). The
	// deadline is when the wait stops: from then on no look is begun, no
	// lock taken and nothing spawned, but a look begun before it that
	// answers usable is used. A look is bounded by the time left.
	deadline := t0.Add(o.StartBudget)
	expired := func() bool { return !s.clock().Before(deadline) }
	lookTimeout := func() time.Duration { return min(healthTimeout, deadline.Sub(s.clock())) }
	limit := hub.SocketPathLimit()
	waiting := false
	var own *ownHub
	end := func() error {
		if own != nil {
			return s.timedOut(ctx, own, stderr)
		}
		return s.waitTimedOut()
	}

	for {
		if err := ctx.Err(); err != nil {
			return "", s.abandon(own, err)
		}
		if expired() {
			return "", end()
		}
		if own != nil {
			// The relay holds the lock, and only a holder writes the record
			// of the socket: the path of its own hub stays.
			h, _ := s.look(ctx, own.socket, lookTimeout())
			if err := ctx.Err(); err != nil {
				return "", s.abandon(own, err)
			}
			if h == healthUsable {
				s.ready(own, stderr)
				return own.socket, nil
			}
			select {
			case <-own.done:
				return "", s.failed(own, stderr)
			default:
			}
		} else {
			path, ok, err := o.Dir.SocketPath(limit)
			if err != nil {
				return "", &Error{Kind: KindPrecondition, Err: err}
			}
			if ok {
				h, _ := s.look(ctx, path, lookTimeout())
				if err := ctx.Err(); err != nil {
					return "", err
				}
				switch h {
				case healthUsable:
					return path, nil
				case healthOtherKey:
					return "", otherKeyError(path)
				}
			}
			if expired() {
				return "", end()
			}
			lock, got, err := o.Dir.TryLock()
			if err != nil {
				return "", &Error{Kind: KindPrecondition, Err: err}
			}
			if got {
				socket, h, err := s.underLock(ctx, lock, t0, deadline, respawn, stderr)
				if err != nil {
					return "", err
				}
				if socket != "" {
					return socket, nil
				}
				own = h
				deadline = s.clock().Add(o.StartBudget)
				werr := s.writeConfig(own)
				if err := ctx.Err(); err != nil {
					return "", s.abandon(own, err)
				}
				select {
				case <-own.done:
					// It ended before it took the definition, or right
					// after: its exit code decides (§5.7).
					return "", s.failed(own, stderr)
				default:
				}
				if werr != nil {
					// The hub did not take the definition in time, or
					// closed its stdin and runs on: it is handled as the end
					// of the wait (§5.5).
					fmt.Fprintf(stderr, "%sthe server definition could not be handed to the hub (%s)\n", prefix, werr)
					return "", s.timedOut(ctx, own, stderr)
				}
				continue
			}
			if !waiting {
				waiting = true
				fmt.Fprintf(stderr, "%swaiting for the hub for %q that another session is starting\n", prefix, o.Name)
			}
		}

		var done <-chan struct{}
		if own != nil {
			done = own.done
		}
		if pause := min(pollInterval, deadline.Sub(s.clock())); pause > 0 {
			timer := time.NewTimer(pause)
			select {
			case <-ctx.Done():
			case <-done:
			case <-timer.C:
			}
			timer.Stop()
		}
	}
}

// waitTimedOut is the end of a wait for a hub that another session starts.
func (s *starter) waitTimedOut() error {
	o := s.o
	return &Error{Kind: KindStart, Err: fmt.Errorf("the hub for %q that another session is starting did not become ready within %s; see %q", o.Name, seconds(o.StartBudget), o.Dir.LogPath())}
}

// underLock does the steps of §5.5 for a relay that has just taken the lock.
// It returns the socket of a usable hub (the lock is released then), or the
// hub that it started (the lock is kept, and handed to the hub), or an
// error (the lock is released then; ctx.Err() when ctx is done).
//
// Its looks are not shortened by the deadline: a look cut short could take
// a socket that answers for stale. The deadline is checked before the spawn.
func (s *starter) underLock(ctx context.Context, lock *state.Lock, t0, deadline time.Time, respawn bool, stderr io.Writer) (string, *ownHub, error) {
	o := s.o
	release := func() { _ = lock.Close() }

	failed, line, err := o.Dir.StartFailedSince(t0)
	if err != nil {
		release()
		return "", nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot tell whether the last start of the hub for %q failed: %w", o.Name, err)}
	}
	if failed {
		release()
		return "", nil, otherStartFailed(o, line)
	}

	limit := hub.SocketPathLimit()
	old, ok, err := o.Dir.SocketPath(limit)
	if err != nil {
		release()
		return "", nil, &Error{Kind: KindPrecondition, Err: err}
	}
	if ok {
		// The known path: a usable hub there is used (§5.5). Anything else
		// that may be there is not stale (§5.6).
		if use, end, err := s.lookUnderLock(ctx, old); end {
			release()
			return use, nil, err
		}
	}

	// The deadline and ctx are checked before the hook too, so that a yes of
	// the hook is not followed by no start for these reasons (a look at a
	// new fallback socket, and a cancel after the hook, still can).
	if !s.clock().Before(deadline) {
		release()
		return "", nil, s.waitTimedOut()
	}
	if err := ctx.Err(); err != nil {
		release()
		return "", nil, err
	}
	if s.allowStart != nil {
		if e := s.allowStart(respawn); e != nil {
			release()
			return "", nil, e
		}
	}

	socket := old
	if !ok || filepath.Dir(old) != o.Dir.Path {
		// hub.sock does not fit: choose the fallback again and record it
		// (§4.4). The old record was read above.
		socket, err = o.Dir.ChooseFallbackSocket(o.Env, limit)
		if err != nil {
			release()
			return "", nil, &Error{Kind: KindPrecondition, Err: err}
		}
		// The fallback just chosen, even when it is the path of the old
		// record, is looked at again, and read as the known path is: it
		// lies outside the state directory, so this state directory's lock
		// says nothing about what may be there (a hub started by hand on
		// that path, say), and that is not stale. Its name depends on the
		// state directory, so a usable hub of the key there is used, as on
		// the known path (§5.5, §5.6).
		if use, end, err := s.lookUnderLock(ctx, socket); end {
			release()
			return use, nil, err
		}
	}

	// The lock is free and nobody is there (no socket, or a refused
	// connection), so no hub of the key is alive: whatever is left at the
	// sockets is stale (§5.6).
	stale := []string{socket}
	if ok && old != socket {
		stale = append(stale, old)
	}
	for _, path := range stale {
		if err := state.RemoveStaleSocket(path); err != nil {
			release()
			return "", nil, &Error{Kind: KindPrecondition, Err: err}
		}
	}

	if !s.clock().Before(deadline) {
		release()
		return "", nil, s.waitTimedOut()
	}
	if err := ctx.Err(); err != nil {
		release()
		return "", nil, err
	}
	fmt.Fprintf(stderr, "%sstarting the hub for %q; 1Password may ask for approval (waiting up to %s)\n", prefix, o.Name, seconds(o.StartBudget))
	h, err := s.spawn(ctx, deadline, lock, socket)
	if err != nil {
		release()
		return "", nil, err
	}
	return "", h, nil
}

// spawn starts the hub (§5.3). On an error nothing was started, and the
// caller releases the lock; no record is written (nothing ran). Right
// before the start it looks at ctx and the deadline once more (the lines
// before can block on stderr): ctx.Err(), or the end of the wait.
func (s *starter) spawn(ctx context.Context, deadline time.Time, lock *state.Lock, socket string) (*ownHub, error) {
	o := s.o
	command := o.HubCommand
	if len(command) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot find the executable of the relay to start the hub (%s)", errorClass(err))}
		}
		command = []string{exe, "hub"}
	}

	logPath := o.Dir.LogPath()
	logFile, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, logMode)
	if err != nil {
		return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot open the log of the hub %q (%s)", logPath, errorClass(err))}
	}
	defer func() { _ = logFile.Close() }()
	info, err := logFile.Stat()
	if err != nil {
		return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot open the log of the hub %q (%s)", logPath, errorClass(err))}
	}

	stdin, configWriter, err := os.Pipe()
	if err != nil {
		return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot make the pipe for the hub's stdin (%s)", errorClass(err))}
	}
	// The hub has its own copy of the read end once it runs.
	defer func() { _ = stdin.Close() }()

	digest := sha256.Sum256(o.Config)
	args := append(append([]string{}, command[1:]...),
		"--config", o.ConfigPath,
		"--config-stdin",
		"--config-sha256", hex.EncodeToString(digest[:]),
		"--name", o.Name,
		"--key", o.Dir.Key,
		"--socket", socket,
		"--lock-fd", strconv.Itoa(lockFD),
		// The hub binds itself to the state directory and writes its records
		// there (docs/dev/design/m3-lifecycle/ §5.2).
		"--state-dir", o.Dir.Path,
	)
	cmd := exec.Command(command[0], args...)
	cmd.Dir = o.Root
	cmd.Env = hubEnv(o.Env, o.Root)
	cmd.Stdin = stdin
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.ExtraFiles = []*os.File{lock.File()}
	// The hub leads a session of its own, without a controlling terminal:
	// signals to the host's terminal or process group do not reach it, and
	// it outlives the relay (§5.3).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := closeOnExec(); err != nil {
		_ = configWriter.Close()
		return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot list the open descriptors of the relay to start the hub (%s)", errorClass(err))}
	}
	if err := ctx.Err(); err != nil {
		_ = configWriter.Close()
		return nil, err
	}
	if !s.clock().Before(deadline) {
		_ = configWriter.Close()
		return nil, s.waitTimedOut()
	}
	if err := cmd.Start(); err != nil {
		_ = configWriter.Close()
		return nil, &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot start the hub for %q (%s)", o.Name, errorClass(err))}
	}

	h := &ownHub{
		cmd:          cmd,
		lock:         lock,
		socket:       socket,
		logOffset:    info.Size(),
		configWriter: configWriter,
		done:         make(chan struct{}),
	}
	// The relay waits for its hub while it lives, to know how it ended
	// (§5.3). A relay that ends first leaves the hub to init (launchd).
	go func() {
		_ = cmd.Wait()
		h.state = cmd.ProcessState
		close(h.done)
	}()
	if s.spawned != nil {
		s.spawned(cmd.Process, h.done)
	}
	return h, nil
}

// hubEnv returns the environment of a hub that starts in root: env, with PWD
// set to root, exactly once. It is never nil (a nil exec.Cmd.Env would give
// the hub the environment of this process).
//
// The hub computes its key again from its working directory, and refuses to
// start when it is not --key (docs/dev/design/m3-lifecycle/ §5.2). os.Getwd
// returns PWD when that names the working directory, and what the system says
// otherwise. On a volume that ignores case, one folder has several
// spellings: with the relay's own PWD, the hub could get another spelling
// than root, and so another key. os/exec sets PWD only when Env is nil.
func hubEnv(env []string, root string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PWD=") {
			out = append(out, kv)
		}
	}
	return append(out, "PWD="+root)
}

// closeOnExec marks every open descriptor of this process from 3 up as
// close-on-exec, so that the hub gets only its stdin, stdout, stderr and the
// lock (exec gives it copies of those). Go opens its own descriptors so
// already; this is for those that the relay got without the flag, from the
// host that started it (§5.3).
func closeOnExec() error {
	var (
		names []string
		err   error
	)
	for _, dir := range []string{"/proc/self/fd", "/dev/fd"} {
		if names, err = readDirNames(dir); err == nil {
			break
		}
	}
	if err != nil {
		return err
	}
	for _, name := range names {
		if fd, err := strconv.Atoi(name); err == nil && fd > 2 {
			syscall.CloseOnExec(fd)
		}
	}
	return nil
}

// readDirNames lists the names in dir, without a stat of each entry: on
// darwin the entries of /dev/fd have no type, so os.ReadDir would lstat each
// one, and a descriptor that another goroutine closes in between fails the
// whole list with EBADF.
func readDirNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

// writeConfig writes the definition to the stdin of the hub and closes it,
// within the limit, whatever ctx says: the write is part of the start (a
// relay that went away in the middle would leave the hub with a cut
// definition, which it refuses with exit code 1, with nobody to record it).
// A broken pipe means that the hub closed its stdin: writeConfig then waits,
// for the limit once more, for the end of the hub (not for ctx). A hub that
// ended is not an error here (the caller sees its end, §5.7); one that runs
// on is.
func (s *starter) writeConfig(h *ownHub) error {
	limit := s.configWriteLimit
	if limit <= 0 {
		limit = defaultConfigWriteLimit
	}
	w := h.configWriter
	h.configWriter = nil
	defer func() { _ = w.Close() }()
	if err := w.SetWriteDeadline(time.Now().Add(limit)); err != nil {
		return errors.New("the pipe has no deadline")
	}
	if _, err := w.Write(s.o.Config); err != nil {
		switch {
		case errors.Is(err, syscall.EPIPE):
			timer := time.NewTimer(limit)
			defer timer.Stop()
			select {
			case <-h.done:
				return nil
			case <-timer.C:
				return errors.New("it closed its stdin")
			}
		case errors.Is(err, os.ErrDeadlineExceeded):
			return fmt.Errorf("not taken within %s", seconds(limit))
		default:
			return errors.New(errorClass(err))
		}
	}
	if err := w.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return errors.New(errorClass(err))
	}
	return nil
}

// ready finishes the start of a hub of this relay that became ready: the
// record of a failed start goes, and the relay closes its descriptor of the
// lock (the hub keeps holding it).
func (s *starter) ready(h *ownHub, stderr io.Writer) {
	if err := s.o.Dir.ClearStartFailed(); err != nil {
		fmt.Fprintf(stderr, "%sthe hub is ready, but the record of an earlier failed start could not be removed: %s\n", prefix, err)
	}
	_ = h.lock.Close()
}

// abandon is the end of the wait when ctx is done. A hub of this relay is
// not stopped: the relay only closes its descriptor of the lock, which the
// hub keeps holding.
func (s *starter) abandon(h *ownHub, err error) error {
	if h != nil {
		_ = h.lock.Close()
	}
	return err
}

// failed handles a hub of this relay that ended before it was ready
// (§5.7): with the lock still held, it records the failure, removes the
// stale socket, closes its descriptor, and copies the hub's lines of this
// start to stderr.
func (s *starter) failed(h *ownHub, stderr io.Writer) error {
	o := s.o
	what, code := endOf(h.state)
	s.record(what, stderr)
	s.removeStale(h.socket, stderr)
	end, endErr := hubLogEnd(o.Dir.LogPath())
	_ = h.lock.Close()
	copyHubLog(stderr, o.Dir.LogPath(), h.logOffset, end, endErr)
	if code == 1 {
		return &Error{Kind: KindPrecondition, Err: fmt.Errorf("the hub for %q did not start (exit status 1): the server definition or a precondition is wrong", o.Name)}
	}
	return &Error{Kind: KindStart, Err: fmt.Errorf("the hub for %q failed before it was ready (%s); %s", o.Name, describeEnd(what), leftBehind(o))}
}

// timedOut handles a hub of this relay that did not become ready in time
// (§5.5, §5.7): one SIGTERM, a wait for its end of at most StopBudget, and
// the record "timeout". The socket is removed only when the hub has ended:
// a hub that still runs holds the lock, so its socket is not stale.
//
// When ctx is done before the SIGTERM, it does none of that and returns
// ctx.Err() as abandon does. Once the SIGTERM is sent, a ctx that is done
// ends the wait for the end of the hub, and the rest is done (§5.5).
func (s *starter) timedOut(ctx context.Context, h *ownHub, stderr io.Writer) error {
	o := s.o
	if err := ctx.Err(); err != nil {
		return s.abandon(h, err)
	}
	_ = h.cmd.Process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(o.StopBudget)
	ended, canceled := false, false
	select {
	case <-h.done:
		ended = true
	case <-timer.C:
	case <-ctx.Done():
		canceled = true
	}
	timer.Stop()
	switch {
	case ended:
		what, _ := endOf(h.state)
		fmt.Fprintf(stderr, "%sthe hub ended after SIGTERM (%s)\n", prefix, describeEnd(what))
	case canceled:
		fmt.Fprintf(stderr, "%sthe relay stopped waiting for the end of the hub after SIGTERM; it still holds the lock\n", prefix)
	default:
		fmt.Fprintf(stderr, "%sthe hub has not ended %s after SIGTERM; it still holds the lock\n", prefix, seconds(o.StopBudget))
	}
	s.record("timeout", stderr)
	if ended {
		s.removeStale(h.socket, stderr)
	}
	end, endErr := hubLogEnd(o.Dir.LogPath())
	_ = h.lock.Close()
	copyHubLog(stderr, o.Dir.LogPath(), h.logOffset, end, endErr)
	return &Error{Kind: KindStart, Err: fmt.Errorf("the hub for %q did not become ready within %s; %s", o.Name, seconds(o.StartBudget), leftBehind(o))}
}

// removeStale removes the socket of a hub of this relay that has ended,
// unless something may be there (it answers, or takes the connection without
// an answer): that is not stale (§5.6).
func (s *starter) removeStale(path string, stderr io.Writer) {
	if _, present := s.look(context.Background(), path, healthTimeout); present {
		fmt.Fprintf(stderr, "%ssomething else answers on the socket %q; it was left in place\n", prefix, path)
		return
	}
	if err := state.RemoveStaleSocket(path); err != nil {
		fmt.Fprintf(stderr, "%s%s\n", prefix, err)
	}
}

// record writes the record of a failed start. Its failure is reported, and
// the failure of the start stays what the relay returns.
func (s *starter) record(what string, stderr io.Writer) {
	if err := s.o.Dir.MarkStartFailed(what); err != nil {
		fmt.Fprintf(stderr, "%sthe failed start could not be recorded: %s\n", prefix, err)
	}
}

// otherStartFailed is the end of a relay that waited for a start by another
// relay, which failed (§5.8, B7 = F1). line is the record, in the form that
// state.Dir.MarkStartFailed writes.
func otherStartFailed(o Options, line string) error {
	_, what, _ := strings.Cut(line, " ")
	kind := KindStart
	if what == "exit 1" {
		kind = KindPrecondition
	}
	return &Error{Kind: kind, Err: fmt.Errorf("the hub for %q that another session started failed (%s); see %q", o.Name, describeEnd(what), o.Dir.LogPath())}
}

// otherKeyError is the end when a hub of another key, or one without a key
// (in the foreground), listens on the socket. The socket is left alone.
func otherKeyError(path string) error {
	return &Error{Kind: KindPrecondition, Err: fmt.Errorf("another hub (of another server definition, or one started by hand) listens on %q; stop it", path)}
}

// foreignError is the end when something that is neither a usable hub nor
// a hub of another key may be on the socket while this state directory's
// lock is free (a hub started by hand, say; the fallback socket's name
// depends on the state directory, so another state directory of the key
// does not choose it). Nothing is removed or started (§5.6).
func foreignError(path string) error {
	return &Error{Kind: KindPrecondition, Err: fmt.Errorf("something answers on the socket %q, but no hub of this state directory runs (a hub started by hand, say); use another XDG_STATE_HOME or TMPDIR, or stop it", path)}
}

// lookUnderLock looks at path while the lock is held, and reads what is
// there as on the known path (§5.5, §5.6): a usable hub is used (use is
// path), a hub of another key is otherKeyError, and anything else that may
// be there is foreignError. end is false when nobody is there (no socket,
// or a refused connection); with ctx done, end is true and err is
// ctx.Err().
func (s *starter) lookUnderLock(ctx context.Context, path string) (use string, end bool, err error) {
	h, present := s.look(ctx, path, healthTimeout)
	if err := ctx.Err(); err != nil {
		return "", true, err
	}
	switch {
	case h == healthUsable:
		return path, true, nil
	case h == healthOtherKey:
		return "", true, otherKeyError(path)
	case present:
		return "", true, foreignError(path)
	}
	return "", false, nil
}

// leftBehind is the hint after a hub that may have started something.
func leftBehind(o Options) string {
	if o.Kind == config.KindDocker {
		return fmt.Sprintf("its container may be left (docker ps --filter label=mcp-repo-relay.key=%s)", o.Dir.Key)
	}
	return "its upstream process may be left"
}

// endOf returns the record of how the hub ended ("exit <code>" or
// "signal") and its exit code (-1 for a signal).
func endOf(ps *os.ProcessState) (string, int) {
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return "signal", -1
	}
	code := ps.ExitCode()
	if code < 0 {
		return "signal", -1
	}
	return "exit " + strconv.Itoa(code), code
}

// describeEnd puts a record of how the hub ended into words.
func describeEnd(what string) string {
	switch what {
	case "signal":
		return "ended by a signal"
	case "timeout":
		return "did not become ready in time"
	}
	if code, ok := strings.CutPrefix(what, "exit "); ok {
		return "exit status " + code
	}
	return what
}

// checkOptions refuses Options that the cli must not pass. Nothing is done
// then.
func checkOptions(o Options) error {
	var problem string
	switch {
	case o.Dir == nil:
		problem = "no state directory"
	case o.Config == nil:
		problem = "no server definition"
	case o.StartBudget <= 0:
		problem = "no time to wait for the hub"
	case o.StopBudget <= 0:
		problem = "no time to wait for the end of the hub"
	default:
		return nil
	}
	return &Error{Kind: KindPrecondition, Err: fmt.Errorf("the relay was called wrongly: %s", problem)}
}

// checkHealth looks once at the health of the hub on the unix socket at
// path (§5.4). It judges the first response: a redirect is not followed, and
// a body over maxHealthBody is not used.
//
// present is false only when nobody can be there: no socket (ENOENT) or a
// refused connection (ECONNREFUSED). A connection that was taken, whatever
// came of it (no answer in time, a cut answer), and a dial that failed in
// another way, mean that something may be there (§5.6).
func checkHealth(ctx context.Context, path, key string, timeout time.Duration) (_ health, present bool) {
	// nobody is set when the dial finds nobody there. The dial runs in a
	// goroutine of the transport that can outlive Do.
	var nobody atomic.Bool
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			c, err := d.DialContext(ctx, "unix", path)
			if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
				nobody.Store(true)
			}
			return c, err
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://hub"+hub.HealthPath, http.NoBody)
	if err != nil {
		return healthWait, true
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return healthWait, !nobody.Load()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusServiceUnavailable {
		return healthWait, true
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBody+1))
	if err != nil || len(body) > maxHealthBody {
		return healthWait, true
	}
	var h hub.Health
	if err := json.Unmarshal(body, &h); err != nil {
		return healthWait, true
	}
	switch {
	case h.Key != key:
		return healthOtherKey, true
	case resp.StatusCode == http.StatusOK && h.Status == hub.HealthOK:
		return healthUsable, true
	}
	return healthWait, true
}

// copyHubLog copies to w the lines of hub.log after offset that the hub
// wrote itself about problems (§5.7): the slog lines whose second field is
// exactly level=WARN or level=ERROR, and the lines that start with
// "mcp-repo-relay: ". Only the last ones that fit into maxCopiedLines and
// maxCopiedBytes are kept; a single line that does not fit into
// maxCopiedBytes with its line break is skipped. Only the range from offset
// to end is read: end is the size of hub.log that hubLogEnd took before the
// relay closed its descriptor of the lock, so the lines of a hub that the
// next holder starts are not copied (endErr is the failure of hubLogEnd). A
// line of the relay comes before them, and one with the path of hub.log
// last.
func copyHubLog(w io.Writer, path string, offset, end int64, endErr error) {
	var lines []string
	err := endErr
	if err == nil {
		lines, err = hubLogLines(path, offset, end)
	}
	switch {
	case err != nil:
		fmt.Fprintf(w, "%sthe log of the hub could not be read (%s)\n", prefix, errorClass(err))
	case len(lines) == 0:
		fmt.Fprintf(w, "%sthe hub wrote no warnings or errors\n", prefix)
	default:
		fmt.Fprintf(w, "%sthe warnings and errors of the hub:\n", prefix)
		for _, line := range lines {
			fmt.Fprintf(w, "%s\n", line)
		}
	}
	fmt.Fprintf(w, "%sthe log of the hub: %q\n", prefix, path)
}

// hubLogEnd returns the size of hub.log now.
func hubLogEnd(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// hubLogLines returns the lines that copyHubLog copies, from the range of
// hub.log between offset and end. hub.log is opened with state.OpenPrivate
// (docs/dev/design/m3-lifecycle/ §9.2): a symbolic link, a FIFO or a file that
// is not private is an error.
func hubLogLines(path string, offset, end int64) ([]string, error) {
	f, err := state.OpenPrivate(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(io.NewSectionReader(f, offset, max(end-offset, 0)), maxCopiedBytes+1)
	var (
		kept  []string
		total int
	)
	for {
		line, tooLong, err := readLine(r)
		// A line that does not fit with its line break is skipped before
		// the kept lines are trimmed, so it does not push them out.
		if line != nil && !tooLong && len(line)+1 <= maxCopiedBytes && copiedLine(line) {
			kept = append(kept, string(line))
			total += len(line) + 1
			for len(kept) > maxCopiedLines || total > maxCopiedBytes {
				total -= len(kept[0]) + 1
				kept = kept[1:]
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return kept, nil
			}
			return kept, err
		}
	}
}

// readLine reads one line without its line break. tooLong is true for a
// line longer than the buffer of r, which is read to its end and not
// returned.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			continue
		}
		if tooLong {
			return []byte{}, true, err
		}
		if len(chunk) == 0 {
			return nil, false, err
		}
		return bytes.TrimSuffix(chunk, []byte("\n")), false, err
	}
}

// copiedLine reports whether the hub wrote line itself about a problem: a
// slog text line whose second field is exactly level=WARN or level=ERROR
// (not such text anywhere in the line: the output of the upstream is
// quoted in level=INFO lines), or a line of the hub's cli.
func copiedLine(line []byte) bool {
	s := string(line)
	if strings.HasPrefix(s, prefix) {
		return true
	}
	first, rest, ok := strings.Cut(s, " ")
	if !ok || !strings.HasPrefix(first, "time=") {
		return false
	}
	second, _, _ := strings.Cut(rest, " ")
	return second == "level=WARN" || second == "level=ERROR"
}

// seconds writes d as whole seconds, rounded up.
func seconds(d time.Duration) string {
	return strconv.FormatInt(int64(math.Ceil(d.Seconds())), 10) + "s"
}

// errorClass names a cause from another package without its text: a fixed
// class, or the type name (docs/dev/design/m2-relay/ §3.2).
func errorClass(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "does not exist"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, syscall.EPIPE):
		return "broken pipe"
	case errors.As(err, &errno):
		return "system error " + strconv.Itoa(int(errno))
	}
	return fmt.Sprintf("%T", err)
}
