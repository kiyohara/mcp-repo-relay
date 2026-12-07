package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// Tests of the points of observation of the hub role
// (docs/design/m3-lifecycle.md §11.1, see hubRole): that they work, for the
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

// sendTick writes the tick file n of the clock gate of a hub, with the move
// d (a Go duration), and waits until the idle watch has taken it.
func sendTick(t *testing.T, gate string, n int, d string) {
	t.Helper()
	name := filepath.Join(gate, "tick-"+strconv.Itoa(n))
	if err := writeRenamed(name, []byte(d)); err != nil {
		t.Fatal(err)
	}
	if !waitForFile(name+".taken", hubWait) {
		t.Fatalf("tick %d was not taken", n)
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

	sendTick(t, gate, 1, "0s")
	sendTick(t, gate, 2, "59m")
	// Taken only once the watch has handled tick 2, without stopping.
	sendTick(t, gate, 3, "2m")

	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	if !strings.Contains(p.stderr.String(), `msg="stopping the hub because it was idle" idle_timeout=1h0m0s`) {
		t.Errorf("stderr has no line of the idle end:\n%s", p.stderr.String())
	}
	if code := readExitFile(t, exitDir, p.cmd.Process.Pid); code != ExitOK {
		t.Errorf("the exit file has %d, want %d", code, ExitOK)
	}
	p.requireClean()
	requireNoSocket(t, s.sock)
}
