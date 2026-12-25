package secret_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

// The tests in this file check where the signals go when the context ends
// while `op` runs: to the whole process group of op, first SIGTERM and after
// KillGrace SIGKILL (docs/dev/design/m1-hub/ §9.3). Process groups behave a
// little differently on macOS, so these tests matter most under
// scripts/test-darwin.sh.
//
// The op mock ends on SIGTERM by itself and does not tell its process ID, so
// the stand-in testdata/bin/fake-op plays op here. It starts a `sleep` that
// holds a FIFO open for writing. The test reads the FIFO: it sees the end
// when the sleep is gone, whether or not anything has reaped it. (Asking with
// kill(pid, 0) would not work in the development container, where nothing
// reaps orphans and a dead process stays visible.)

// fifo is the reading end of a named pipe, opened without blocking.
type fifo struct {
	t    *testing.T
	path string
	fd   int
}

func newFIFO(t *testing.T) *fifo {
	t.Helper()
	path := filepath.Join(t.TempDir(), "alive")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	// Opened before any writer exists, so that the writer's open does not
	// block and this open does not either.
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open the FIFO: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	return &fifo{t: t, path: path, fd: fd}
}

// read returns the bytes that are there, and whether any process has the
// FIFO open for writing.
func (f *fifo) read() (data []byte, writers bool) {
	f.t.Helper()
	buf := make([]byte, 256)
	for {
		n, err := syscall.Read(f.fd, buf)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EAGAIN):
			return nil, true // open for writing, nothing to read
		case err != nil:
			f.t.Fatalf("read the FIFO: %v", err)
		case n == 0:
			return nil, false // nobody has it open for writing
		}
		return buf[:n], true
	}
}

// waitLine returns the first line a writer sends. early is checked while
// waiting: a value there means that the writer's parent gave up.
func (f *fifo) waitLine(early <-chan error) string {
	f.t.Helper()
	var line []byte
	for deadline := time.Now().Add(soon); ; time.Sleep(5 * time.Millisecond) {
		data, _ := f.read()
		line = append(line, data...)
		if i := strings.IndexByte(string(line), '\n'); i >= 0 {
			return string(line[:i])
		}
		select {
		case err := <-early:
			f.t.Fatalf("Resolve returned before the stand-in was ready: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			f.t.Fatal("the stand-in did not get ready")
		}
	}
}

// waitNoWriters reports whether every process that held the FIFO open for
// writing is gone within the given time.
func (f *fifo) waitNoWriters(within time.Duration) bool {
	f.t.Helper()
	for deadline := time.Now().Add(within); ; time.Sleep(5 * time.Millisecond) {
		if _, writers := f.read(); !writers {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// cancelWhileRunning starts the stand-in in the given mode, waits until its
// sleep runs, cancels the context and returns how long Resolve took to return
// after that.
func cancelWhileRunning(t *testing.T, mode string, grace time.Duration) (elapsed time.Duration, alive *fifo) {
	t.Helper()
	alive = newFIFO(t)
	p := fakeProvider(t, "FAKE_OP_MODE=group", "FAKE_OP_GROUP="+mode, "FAKE_OP_FIFO="+alive.path)
	p.KillGrace = grace

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Resolve(ctx, []string{refToken})
		done <- err
	}()

	// The line is the process ID of the stand-in, the child of this process.
	pid, err := strconv.Atoi(alive.waitLine(done))
	if err != nil || pid <= 1 {
		t.Fatalf("the stand-in sent no process ID: %v", err)
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		t.Fatalf("getpgid(%d): %v", pid, err)
	}
	if pgid != pid {
		t.Errorf("op runs in the process group %d, want its own (%d)", pgid, pid)
	}
	if pgid == syscall.Getpgrp() {
		t.Error("op runs in the process group of the test process")
	}

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		elapsed = time.Since(start)
		requireKind(t, err, secret.KindCanceled)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("errors.Is(err, context.Canceled) is false: %v", err)
		}
	case <-time.After(2 * soon):
		t.Fatalf("Resolve did not return within %v of the cancellation", 2*soon)
	}
	return elapsed, alive
}

// SIGTERM goes to the group: the sleep, which op started and which does not
// hold op's output, ends as well. With SIGTERM to op alone it would live on.
func TestOpCancelSendsSIGTERMToGroup(t *testing.T) {
	t.Parallel()
	// Long, so that SIGKILL cannot be what ends the sleep.
	elapsed, alive := cancelWhileRunning(t, "plain", slow)
	if elapsed >= soon {
		t.Errorf("Resolve returned %v after the cancellation; SIGTERM did not end op", elapsed)
	}
	if !alive.waitNoWriters(soon) {
		t.Error("the child of op is still running: SIGTERM did not reach the process group")
	}
}

// When SIGTERM is ignored, SIGKILL follows after KillGrace, also to the
// group: the sleep ignores SIGTERM as well and does not hold op's output.
func TestOpCancelSendsSIGKILLToGroupAfterGrace(t *testing.T) {
	t.Parallel()
	const grace = 400 * time.Millisecond
	elapsed, alive := cancelWhileRunning(t, "ignore-term", grace)
	if elapsed < grace {
		t.Errorf("Resolve returned %v after the cancellation, before the grace of %v: SIGTERM was not tried first", elapsed, grace)
	}
	if elapsed >= soon {
		t.Errorf("Resolve returned %v after the cancellation; SIGKILL did not follow the grace of %v", elapsed, grace)
	}
	if !alive.waitNoWriters(soon) {
		t.Error("the child of op is still running: SIGKILL did not reach the process group")
	}
}

// op itself ends on SIGTERM, but its child ignores it and keeps op's stdout
// and stderr open. The provider keeps waiting for the output and, after
// KillGrace, ends the child with SIGKILL to the group.
func TestOpCancelKillsChildThatHoldsOutput(t *testing.T) {
	t.Parallel()
	const grace = 400 * time.Millisecond
	elapsed, alive := cancelWhileRunning(t, "hold-pipe", grace)
	if elapsed < grace {
		t.Errorf("Resolve returned %v after the cancellation, before the grace of %v", elapsed, grace)
	}
	if elapsed >= soon {
		t.Errorf("Resolve returned %v after the cancellation", elapsed)
	}
	if !alive.waitNoWriters(soon) {
		t.Error("the child of op is still running: SIGKILL did not reach the process group")
	}
}

// op itself ends on SIGTERM at once. Its child ignores SIGTERM and holds
// nothing of op's output, so nothing keeps the provider waiting. The child
// must not be left behind: what remains of the group gets SIGKILL as soon as
// op is gone, without the grace (it has had SIGTERM with the group).
func TestOpCancelKillsChildThatOutlivesOp(t *testing.T) {
	t.Parallel()
	// Long: the child must be gone long before the grace would end.
	elapsed, alive := cancelWhileRunning(t, "child-ignores-term", slow)
	if elapsed >= soon {
		t.Errorf("Resolve returned %v after the cancellation; SIGTERM did not end op", elapsed)
	}
	if !alive.waitNoWriters(soon) {
		t.Error("the child of op is still running after op ended: the rest of the process group was not killed")
	}
}

// KillGrace 0 means 2 seconds.
func TestOpDefaultKillGrace(t *testing.T) {
	t.Parallel()
	elapsed, alive := cancelWhileRunning(t, "ignore-term", 0)
	if elapsed < 2*time.Second || elapsed >= soon {
		t.Errorf("Resolve returned %v after the cancellation, want about 2s", elapsed)
	}
	if !alive.waitNoWriters(soon) {
		t.Error("the child of op is still running")
	}
}
