package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/ops"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// Tests of the operation command stop against hub processes
// (docs/dev/design/m3-lifecycle/ §7.3, §11.3, §11.5): stop runs as main runs
// it (startOps), and the hub is the hub role, bound to its state directory.
// The steps of stop one by one, and the hubs that change in between, are
// tested in internal/ops with hubs of the test.
//
// Not parallel, for the reason in hub_records_test.go (a hub.lock is held
// open while hubs are started).

// stopEnv returns the environment of a stop process for the state home home:
// a fake git and a fake docker first in PATH (checked), so that a call of
// either is seen.
func stopEnv(t *testing.T, home string) ([]string, *fakegit.Fake, *fakedocker.Fake) {
	t.Helper()
	g := fakegit.New(t)
	d := fakedocker.New(t)
	env := g.Env(d.Env([]string{"PATH=/usr/bin:/bin", "XDG_STATE_HOME=" + home}))
	g.RequireFirstInPath(t, pathOf(env))
	d.RequireFirstInPath(t, pathOf(env))
	return env, g, d
}

// requireNoGitNorDocker fails when stop ran git or docker.
func requireNoGitNorDocker(t *testing.T, g *fakegit.Fake, d *fakedocker.Fake) {
	t.Helper()
	if calls := g.Calls(); len(calls) != 0 {
		t.Errorf("stop ran git: %v", calls)
	}
	if calls := d.Calls(); len(calls) != 0 {
		t.Errorf("stop ran docker: %v", calls)
	}
}

// TestStopBoundHub: stop --all asks a hub that a relay would have started
// (bound to its state directory, on that directory's socket) to stop: the
// hub stops as on a cancel (exit 0, its upstream ended, its records say
// none), with no signal (neither signal line in its log), and stop says that
// the hub of its pid stopped, with 0. stop --all runs neither git nor
// docker.
func TestStopBoundHub(t *testing.T) {
	b, stopped := newOwnSocketHub(t, "")
	p := b.startBound()
	env, g, d := stopEnv(t, b.home)

	s := startOps(t, env, t.TempDir(), hubRoleArg, "stop", "--all")
	code := s.wait(t)
	want := "mcp-repo-relay: stop: key " + b.key + " (server srv): stopped: the hub pid " + strconv.Itoa(p.cmd.Process.Pid) + " has ended (nobody holds hub.lock)\n"
	if code != ExitOK || s.stderr.String() != want {
		t.Errorf("stop --all = %d, stderr %q; want 0 and %q", code, s.stderr.String(), want)
	}
	if out := s.stdout.String(); out != "" {
		t.Errorf("stop wrote to stdout: %q", out)
	}
	requireStoppedClean(t, b, p, stopped)
	for _, msg := range []string{msgStopping, msgAlreadyStopping} {
		if strings.Contains(p.stderr.String(), msg) {
			t.Errorf("the hub logged %q: it got a signal", msg)
		}
	}
	requireNoGitNorDocker(t, g, d)
}

// TestStopUnboundHub: a hub that holds the lock of the state directory and
// answers on its socket, but is not bound to it (started with --lock-fd
// only, as an older relay would), answers the stop request with 404: stop
// says that it cannot stop it, with the pid of the health answer, and ends
// with 2; the hub goes on. The hub writes no record, which stop tells (the
// directory is of the key of the current definition; §7.1). stop <name>
// --root runs neither git nor docker.
//
// Nobody waits for the hub until the test sends it SIGTERM (startUnreaped),
// so that the signal reaches this process; it is reaped once, after the
// signal, and nothing signals it after that.
func TestStopUnboundHub(t *testing.T) {
	b, _ := newOwnSocketHub(t, "")
	// The current definition of the server in the repo: it selects the state
	// directory by its key, as the hub writes no record.
	path := state.ConfigPath(b.root, "srv")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.content, 0o600); err != nil {
		t.Fatal(err)
	}
	lock := lockOf(t, b.dir)
	b.stdin = b.content
	b.extraFiles = []*os.File{lock.File()}
	b.hubArgs = []string{"--config-stdin", "--config-sha256", sha256Hex(b.content), "--key", b.key, "--lock-fd", "3"}
	p := b.startReadyUnreaped()
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	env, g, d := stopEnv(t, b.home)

	s := startOps(t, env, t.TempDir(), hubRoleArg, "stop", "srv", "--root", b.root)
	code := s.wait(t)
	want := "mcp-repo-relay: stop: key " + b.key + " (server srv) (no record): cannot stop: on this socket the hub takes no stop request (an older hub, a hub not bound to the state directory, or a hub on another socket); pid " + strconv.Itoa(p.cmd.Process.Pid) + " answered the health request just before\n"
	if code != ops.ExitIncomplete || s.stderr.String() != want {
		t.Errorf("stop srv = %d, stderr %q; want 2 and %q", code, s.stderr.String(), want)
	}
	requireHealthOK(t, b.sock)
	requireNoGitNorDocker(t, g, d)

	// The hub has not been reaped: its pid is still its own.
	p.signal(syscall.SIGTERM)
	p.reap()
	select {
	case <-p.done:
	case <-time.After(hubWait):
		// Nothing more is sent to it: it is waited for until it ends (the
		// timeout of go test bounds that).
		t.Errorf("the hub did not end in %s after SIGTERM; stderr:\n%s", hubWait, p.stderr.String())
		<-p.done
	}
	if code := p.cmd.ProcessState.ExitCode(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
}
