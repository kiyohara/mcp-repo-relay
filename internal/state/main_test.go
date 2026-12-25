package state

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// The test binary runs itself again as lockHolderArg: a process that holds
// a lock, because two descriptors of one process are not a reliable stand-in
// for two processes with flock (docs/dev/design/m2-relay/ §13.3, Q1).
const lockHolderArg = "state-test-lock-holder"

// Modes of the lock holder.
const (
	// holderTake opens the file named by the next argument and takes the
	// lock with LOCK_NB. It prints "locked" when it has it and "busy"
	// (exit 1) when someone else has it.
	holderTake = "take"
	// holderInherit holds what it got as fd 3 (exec.Cmd.ExtraFiles) and
	// does nothing with it. It prints "holding".
	holderInherit = "inherit"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == lockHolderArg {
		os.Exit(lockHolderMain(os.Args[2:], os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// lockHolderMain is the lock holder role. After its line on stdout it keeps
// what it holds until stdin ends (or it is killed), and then exits 0.
func lockHolderMain(args []string, stdin io.Reader, stdout io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == holderTake:
		f, err := os.OpenFile(args[1], os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "lock holder: open failed")
			return 2
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			fmt.Fprintln(stdout, "busy")
			return 1
		}
		fmt.Fprintln(stdout, "locked")
		_, _ = io.Copy(io.Discard, stdin)
		_ = f.Close()
		return 0
	case len(args) == 1 && args[0] == holderInherit:
		f := os.NewFile(3, "inherited")
		if f == nil {
			fmt.Fprintln(os.Stderr, "lock holder: no fd 3")
			return 2
		}
		fmt.Fprintln(stdout, "holding")
		_, _ = io.Copy(io.Discard, stdin)
		_ = f.Close()
		return 0
	default:
		fmt.Fprintln(os.Stderr, "lock holder: invalid arguments")
		return 2
	}
}

// holder is a running lock holder.
type holder struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *bytes.Buffer
	// first is the first line the holder printed.
	first string
	done  bool
}

// startHolder starts the lock holder with args and waits for its first
// line, which tells that it holds the lock (or that it could not take it).
// extra is handed over as fd 3 when it is not nil.
func startHolder(t *testing.T, extra *os.File, args ...string) *holder {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, append([]string{lockHolderArg}, args...)...)
	// A narrow environment; the holder is a test double (raceexit).
	cmd.Env = []string{raceexit.Entry}
	if extra != nil {
		cmd.ExtraFiles = []*os.File{extra}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	h := &holder{cmd: cmd, stdin: stdin, stderr: &bytes.Buffer{}}
	cmd.Stderr = h.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !h.done {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		raceexit.RequireNoReport(t, "lock holder", h.stderr.String())
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		h.wait()
		t.Fatalf("lock holder printed no line (%v); stderr: %s", err, h.stderr.String())
	}
	h.first = strings.TrimSuffix(line, "\n")
	return h
}

// kill ends the holder with SIGKILL and waits until it is gone.
func (h *holder) kill(t *testing.T) {
	t.Helper()
	if err := h.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	h.wait()
}

// wait waits for the holder to exit and returns its exit code.
func (h *holder) wait() int {
	_ = h.stdin.Close()
	_ = h.cmd.Wait()
	h.done = true
	return h.cmd.ProcessState.ExitCode()
}
