package secret

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	// DefaultKillGrace is the time between SIGTERM and SIGKILL when
	// OpProvider.KillGrace is zero. hub.StartBudget uses it.
	DefaultKillGrace = 2 * time.Second
	// maxValueBytes is the largest stdout that is accepted as a value.
	maxValueBytes = 64 << 10
	// maxStderrBytes is how much of the end of stderr is kept for Detail.
	maxStderrBytes = 4 << 10
	// maxDetailRunes is the length Detail is cut to.
	maxDetailRunes = 300
	// PipeGrace is how much longer than the kill grace the output pipes may
	// stay open after `op` itself has exited (see OpProvider.read).
	// hub.StartBudget uses it.
	PipeGrace = time.Second
)

var (
	errOpRefForm    = errors.New("want op://<vault>/<item>[/<section>]/<field> without control characters")
	errOpPathNotAbs = errors.New("the path of the op executable is empty or not absolute")
	errValueEmpty   = errors.New("the value is empty")
	errValueTooLong = errors.New("the value is longer than 64 KiB")
)

// OpProvider resolves op:// references with the 1Password CLI, one
// `op read --no-newline <ref>` per reference.
//
// It starts the executable only by the absolute Path and passes exactly Env:
// it resolves no name and reads nothing from the environment of its own
// process (docs/dev/design/m1-hub/ §2.1). Each `op` runs in its own process
// group with /dev/null as stdin.
type OpProvider struct {
	// Path is the absolute path of op. Check works without it.
	Path string
	// Env is the whole environment of op. nil means an empty environment, not
	// the environment of this process.
	Env []string
	// KillGrace is the time between SIGTERM and SIGKILL when the context ends
	// while op runs. Zero means 2s.
	KillGrace time.Duration
}

// Scheme returns "op".
func (p *OpProvider) Scheme() string { return opScheme }

// Check reports KindInvalidRef unless ref is "op://" followed by three or
// four non-empty parts separated by "/", without control characters. It runs
// nothing.
func (p *OpProvider) Check(ref string) error {
	if !validOpRef(ref) {
		return &Error{Kind: KindInvalidRef, Ref: ref, Err: errOpRefForm}
	}
	return nil
}

func validOpRef(ref string) bool {
	rest, ok := strings.CutPrefix(ref, opPrefix)
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 3 || len(parts) > 4 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	return !strings.ContainsFunc(ref, unicode.IsControl)
}

// Resolve reads refs one after another and stops at the first failure, so
// that a refused approval is not followed by another prompt. Nothing runs
// unless every reference is well-formed and Path is absolute.
//
// When ctx ends while op runs, the process group of op gets SIGTERM. What is
// left of the group gets SIGKILL after KillGrace, or as soon as op itself has
// ended and nothing holds its output. The result is then KindTimeout or
// KindCanceled, whatever op did in the end. The same holds when ctx is done
// before an op is started. An op that finished before ctx ended is judged by
// its exit code and output, and what it started is left alone.
func (p *OpProvider) Resolve(ctx context.Context, refs []string) ([]Value, error) {
	for _, ref := range refs {
		if err := p.Check(ref); err != nil {
			return nil, err
		}
	}
	values := make([]Value, 0, len(refs))
	for _, ref := range refs {
		value, err := p.read(ctx, ref)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// read runs op for one reference. The classification follows
// docs/dev/design/m1-hub/ §4.1, in this order: could it be started, did the
// context end first, the exit code, the shape of stdout. It does not look at
// what op printed.
func (p *OpProvider) read(ctx context.Context, ref string) (Value, *Error) {
	if err := ctx.Err(); err != nil {
		return Value{}, contextError(ref, err)
	}
	// exec.Command would resolve a bare name with the PATH of this process,
	// which can lead to another executable than the caller chose.
	if !filepath.IsAbs(p.Path) {
		return Value{}, &Error{Kind: KindUnavailable, Ref: ref, Err: errOpPathNotAbs}
	}
	grace := p.KillGrace
	if grace <= 0 {
		grace = DefaultKillGrace
	}

	stdout := &headBuffer{limit: maxValueBytes}
	stderr := &tailBuffer{limit: maxStderrBytes}
	cmd := &exec.Cmd{
		Path: p.Path,
		Args: []string{p.Path, "read", "--no-newline", ref},
		// Never nil: os/exec would pass the environment of this process.
		Env: append([]string{}, p.Env...),
		// Stdin stays nil, which os/exec turns into /dev/null.
		Stdout: stdout,
		Stderr: stderr,
		// Its own process group: the signals below reach what op started, and
		// a Ctrl-C in the terminal of a foreground hub does not reach op.
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true},
		// Bounds Wait when something still holds the output pipes after op
		// has exited. It is longer than the kill grace so that, after an
		// interruption, a holder inside the group gets SIGKILL at the end of
		// the grace and only a holder outside the group runs into this.
		WaitDelay: grace + PipeGrace,
	}
	if err := cmd.Start(); err != nil {
		return Value{}, &Error{Kind: KindUnavailable, Ref: ref, Err: err}
	}

	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	// Setpgid made op the leader of its group, so its process ID is the ID of
	// the group.
	interrupted, waitErr := waitOrInterrupt(ctx, waited, cmd.Process.Pid, grace)
	if interrupted {
		return Value{}, contextError(ref, ctx.Err())
	}
	state := cmd.ProcessState
	if state == nil {
		return Value{}, &Error{Kind: KindFailed, Ref: ref, ExitCode: -1, Err: waitErr}
	}
	if code := state.ExitCode(); code != 0 {
		return Value{}, &Error{
			Kind:     KindFailed,
			Ref:      ref,
			ExitCode: code,
			Detail:   detailFromStderr(stderr.buf),
			Err:      waitErr,
		}
	}
	// Exit code 0. Stdout is the value itself (--no-newline).
	switch {
	case stdout.overflow:
		return Value{}, &Error{Kind: KindInvalidValue, Ref: ref, Err: errValueTooLong}
	case len(stdout.buf) == 0:
		return Value{}, &Error{Kind: KindInvalidValue, Ref: ref, Err: errValueEmpty}
	}
	return NewValue(string(stdout.buf)), nil
}

// waitOrInterrupt waits for the result of cmd.Wait, which arrives on waited.
// When ctx ends first, it stops the process group pgid: SIGTERM, and then
// SIGKILL for what is left of the group, as soon as Wait has returned or when
// grace is over, whichever comes first. interrupted reports whether it sent a
// signal. An op that finished before ctx ended is left alone, and so is what
// it started.
//
// Wait returns when op has exited and nothing holds its output any more. If
// op ends on SIGTERM while something it started ignores the signal, that
// process is killed right then, without the rest of the grace: it has had
// SIGTERM with the group, and nobody would be left to wait for it.
//
// Not signaling a process ID that has been reused is best effort. op may
// already have been reaped when a signal is sent (Wait reaps op before it
// waits for the output, and can return between the look at waited and the
// signal). killGroupIfLeft therefore asks first: as long as a group has a
// member, its ID is not given to another process. What remains is the moment
// between that question and the SIGKILL.
func waitOrInterrupt(ctx context.Context, waited <-chan error, pgid int, grace time.Duration) (interrupted bool, waitErr error) {
	select {
	case err := <-waited:
		return false, err
	case <-ctx.Done():
	}
	select {
	case err := <-waited: // op finished at the same moment
		return false, err
	default:
	}
	signalGroup(pgid, syscall.SIGTERM)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-waited:
		killGroupIfLeft(pgid)
		return true, err
	case <-timer.C:
	}
	killGroupIfLeft(pgid)
	// Bounded by WaitDelay when something outside the group holds the output.
	return true, <-waited
}

// signalGroup sends sig to the process group pgid. Errors are ignored: the
// group may be gone already.
func signalGroup(pgid int, sig syscall.Signal) {
	if pgid <= 1 {
		return // never "every process" (-1) or the group of this process (0)
	}
	_ = syscall.Kill(-pgid, sig)
}

// killGroupIfLeft sends SIGKILL to the process group pgid unless the group
// has no member any more (signal 0 answers ESRCH). Members that are dead but
// not reaped count as members where the system says so; SIGKILL does them no
// harm.
func killGroupIfLeft(pgid int) {
	if pgid <= 1 {
		return
	}
	if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// headBuffer keeps the first limit bytes written to it and notes whether more
// were written. Write never fails, so the writer on the other end of the pipe
// is not blocked or killed by a full buffer.
type headBuffer struct {
	limit    int
	buf      []byte
	overflow bool
}

func (b *headBuffer) Write(p []byte) (int, error) {
	if b.overflow {
		return len(p), nil
	}
	if len(b.buf)+len(p) > b.limit {
		// An oversized value is rejected as a whole, so nothing is kept.
		b.overflow = true
		b.buf = nil
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	limit int
	buf   []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) >= b.limit {
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		return n, nil
	}
	if over := len(b.buf) + len(p) - b.limit; over > 0 {
		b.buf = append(b.buf[:0], b.buf[over:]...)
	}
	b.buf = append(b.buf, p...)
	return n, nil
}

// detailFromStderr returns the last line of stderr that has anything to show,
// with a space in place of every control character (a tab between two words
// keeps them apart) and cut to maxDetailRunes characters.
func detailFromStderr(stderr []byte) string {
	lines := bytes.Split(stderr, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, strings.ToValidUTF8(string(lines[i]), "�"))
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > maxDetailRunes {
			line = string(runes[:maxDetailRunes])
		}
		return line
	}
	return ""
}
