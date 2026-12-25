package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// Tests of the points of observation of the hub role
// (docs/dev/design/m3-lifecycle/ §11.1, see hubRole): that they work, for the
// tests of P9 (T-idle, T-kill9) that use them through a relay.

// readExitFile waits for <dir>/<pid>.exit and returns its exit code.
func readExitFile(t *testing.T, dir string, pid int) int {
	t.Helper()
	name := filepath.Join(dir, strconv.Itoa(pid)+".exit")
	if !waitForFile(name, hubWait) {
		t.Fatalf("%s did not appear", filepath.Base(name))
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	code, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatalf("%s has %q", filepath.Base(name), data)
	}
	return code
}

// TestHubRoleExitFile: with hubExitDirEnv the hub role writes its exit code
// to <dir>/<pid>.exit before it ends.
func TestHubRoleExitFile(t *testing.T) {
	t.Parallel()
	t.Run("stopped", func(t *testing.T) {
		t.Parallel()
		exitDir := t.TempDir()
		s := newHubSetup(t, "")
		s.environ = append(s.env(), hubExitDirEnv+"="+exitDir)
		p := s.startReady()
		p.signal(syscall.SIGTERM)
		if code := p.wait(); code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
		}
		if code := readExitFile(t, exitDir, p.cmd.Process.Pid); code != ExitOK {
			t.Errorf("the exit file has %d, want %d", code, ExitOK)
		}
	})
	t.Run("failed start", func(t *testing.T) {
		t.Parallel()
		exitDir := t.TempDir()
		s := newHubSetup(t, `, "-exit"`)
		s.environ = append(s.env(), hubExitDirEnv+"="+exitDir)
		p := s.start()
		if code := p.wait(); code != ExitStartFailed {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitStartFailed, p.stderr.String())
		}
		if code := readExitFile(t, exitDir, p.cmd.Process.Pid); code != ExitStartFailed {
			t.Errorf("the exit file has %d, want %d", code, ExitStartFailed)
		}
	})
}

// writeTick writes the tick file n of the clock gate of a hub, with the move
// d (a Go duration). It does not wait: the tick that ends the hub is seen by
// the exit file.
func writeTick(t *testing.T, gate string, n int, d string) {
	t.Helper()
	if err := writeRenamed(filepath.Join(gate, "tick-"+strconv.Itoa(n)), []byte(d)); err != nil {
		t.Fatal(err)
	}
}

// sendTick writes the tick file n with the move d, for a tick that must not
// end the hub, and waits until the idle watch has read the clock for it
// (tick-<n>.taken, see gateClock). The caller must have checked that nothing
// is in flight, and sends no request until it returns.
func sendTick(t *testing.T, gate string, n int, d string) {
	t.Helper()
	writeTick(t, gate, n, d)
	if !waitForFile(filepath.Join(gate, "tick-"+strconv.Itoa(n)+".taken"), hubWait) {
		t.Fatalf("tick %d was not taken, or the clock was not read for it", n)
	}
}

// requireNotStopping checks that the hub answers health with ok: a claim of
// the idle watch would have set it to stopping, under the lock that health
// takes too (docs/dev/design/m3-lifecycle/ §4.4).
func requireNotStopping(t *testing.T, sock, when string) {
	t.Helper()
	if h := hubHealth(t, sock); h.Status != hub.HealthOK || h.Activity == nil || h.Activity.InFlight != 0 {
		t.Fatalf("%s: health %+v, want ok with nothing in flight", when, h)
	}
}

// TestHubRoleClockGate: with hubClockDirEnv the idle watch runs on the clock
// of the test. The clock stands still between the ticks, so a hub with an
// idle_timeout of one hour stays at 59 minutes and stops once it is past the
// hour, at the tick that moves it there.
func TestHubRoleClockGate(t *testing.T) {
	t.Parallel()
	clockDir, exitDir := t.TempDir(), t.TempDir()
	s := newHubSetup(t, "")
	config, err := os.ReadFile(s.config)
	if err != nil {
		t.Fatal(err)
	}
	s.writeConfig(string(config) + "\n[lifecycle]\nidle_timeout = \"1h\"\n")
	s.environ = append(s.env(), hubClockDirEnv+"="+clockDir, hubExitDirEnv+"="+exitDir)
	p := s.startReady()
	gate := filepath.Join(clockDir, strconv.Itoa(p.cmd.Process.Pid))
	// Health answers before Run reads the clock for the base of the watch;
	// the ready line comes after that read (see gateClock).
	if !p.waitStderrFunc(hubWait, func(stderr string) bool { return readyLine(stderr) != "" }) {
		t.Fatalf("the hub did not log that it is ready; stderr:\n%s", p.stderr.String())
	}

	requireNotStopping(t, s.sock, "before the ticks")
	sendTick(t, gate, 1, "0s")
	requireNotStopping(t, s.sock, "at 0s")
	// The watch decided on tick 2 at 59 minutes: the move of tick 3 cannot
	// reach that decision.
	sendTick(t, gate, 2, "59m")
	requireNotStopping(t, s.sock, "at 59m")
	writeTick(t, gate, 3, "2m")

	// The end: the exit file, then the process.
	if code := readExitFile(t, exitDir, p.cmd.Process.Pid); code != ExitOK {
		t.Errorf("the exit file has %d, want %d", code, ExitOK)
	}
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	if !strings.Contains(p.stderr.String(), `msg="stopping the hub because it was idle" idle_timeout=1h0m0s`) {
		t.Errorf("stderr has no line of the idle end:\n%s", p.stderr.String())
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
}
