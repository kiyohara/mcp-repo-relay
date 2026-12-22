//go:build e2e

package harness

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file starts the processes of the E2E: the relays, and the commands
// that the harness runs (the relay's version and stop, and docker and op
// with read-only arguments). Only scripts/manual/e2e/run.sh builds it
// (docs/design/m4-github-e2e.md §3.2). Every process gets the environment
// that the caller built (RelayEnv), never os.Environ, and a process group of
// its own, so that the Ctrl-C of the terminal reaches the harness only: the
// harness ends the relays itself after the recovery (§3.9). Their stderr goes
// to the user's terminal only.
//
// This differs from memo §3.9, where the Ctrl-C of the terminal reaches the
// relays too. When the harness itself is killed (a second Ctrl-C ends it at
// once, or SIGKILL), nothing signals the relays: each one ends when its stdin
// reaches EOF, which the end of the harness closes. The hub is detached from
// the relay and stays, with its upstream container, holding the hub.lock of
// its state directory in the temporary folder of the run. The run lock of the
// harness (RunLock, a flock) ends with the harness; the next run lists the
// temporary folders that are left (LeftTempFolders), where that hub.lock
// names the hub, and README §7 says how to stop it.

// relayProc is a relay that the harness started: its stdin, the client on
// its stdout, and the end of its process.
type relayProc struct {
	cmd    *exec.Cmd
	stdin  *os.File
	client *Client
	done   chan struct{}
}

// startRelay starts `<bin> github --root <root>` with env. It sends nothing:
// launchRelay puts the relay on the list of the started ones, and then
// initializes it. An error means that no process runs.
func startRelay(bin, root string, env []string) (*relayProc, error) {
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}
	cmd := exec.Command(bin, "github", "--root", root)
	cmd.Env = env
	cmd.Dir = root
	cmd.Stdin = inR
	cmd.Stdout = outW
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	_ = inR.Close()
	_ = outW.Close()
	if err != nil {
		_ = inW.Close()
		_ = outR.Close()
		return nil, err
	}
	p := &relayProc{cmd: cmd, stdin: inW, client: NewClient(outR, inW), done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		_ = outR.Close()
		close(p.done)
	}()
	return p, nil
}

// initialize sends initialize and waits for its answer (the hub is ready;
// for the first relay, after the approval of 1Password). It has no deadline
// but ctx.
func (p *relayProc) initialize(ctx context.Context) error { return p.client.Initialize(ctx) }

// ended reports whether the relay has ended.
func (p *relayProc) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// stop closes the stdin of the relay, which ends it (after the requests in
// flight), and waits for its end, at most RelayEndTimeout (F-6). It reports
// whether the relay ended; when it did not, it is left as it is (no signal).
func (p *relayProc) stop() bool {
	_ = p.stdin.Close()
	t := time.NewTimer(RelayEndTimeout)
	defer t.Stop()
	select {
	case <-p.done:
		return true
	case <-t.C:
		return false
	}
}

// lateRelay is a relay of the session that is set once it has started:
// until then, every request is answered with errRelayClosed (no request is
// sent before the relays have started).
type lateRelay struct {
	mu sync.Mutex
	c  *Client
}

func (l *lateRelay) set(c *Client) { l.mu.Lock(); l.c = c; l.mu.Unlock() }

func (l *lateRelay) get() *Client { l.mu.Lock(); defer l.mu.Unlock(); return l.c }

func (l *lateRelay) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	c := l.get()
	if c == nil {
		return e2e.Reply{}, errRelayClosed
	}
	return c.CallTool(ctx, name, args)
}

func (l *lateRelay) ListTools(ctx context.Context) ([]byte, error) {
	c := l.get()
	if c == nil {
		return nil, errRelayClosed
	}
	return c.ListTools(ctx)
}

// maxCommandOutput bounds what the harness reads of the stdout of a command.
const maxCommandOutput = 64 << 10

// errCommandTimeout: the command did not end within its deadline; it is left
// running (no signal), and its output is not read.
var errCommandTimeout = errors.New("the command did not end within its deadline")

// runCommand runs path with args and env, its stderr to the user's terminal,
// and returns its stdout and exit code. err is set when it could not be
// started or waited for, or when it did not end within timeout (F-6): then
// the harness stops waiting, sends no signal, says that the command is left
// (CommandLeft), and does not read the output (the copy of exec may still
// write it).
func runCommand(path string, args, env []string, timeout time.Duration) (string, int, error) {
	var out bytes.Buffer
	cmd := exec.Command(path, args...)
	cmd.Env = env
	cmd.Stdin = nil
	cmd.Stdout = &limitWriter{w: &out, n: maxCommandOutput}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return "", -1, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t := time.NewTimer(timeout)
	defer t.Stop()
	var err error
	select {
	case err = <-done:
	case <-t.C:
		say("%s", CommandLeft(path, args, timeout))
		return "", -1, errCommandTimeout
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out.String(), 0, nil
	case errors.As(err, &exit):
		return out.String(), exit.ExitCode(), nil
	}
	return "", -1, err
}

// limitWriter keeps the first n bytes and drops the rest.
type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		if _, err := l.w.Write(p[:k]); err != nil {
			return 0, err
		}
		l.n -= k
	}
	return len(p), nil
}
