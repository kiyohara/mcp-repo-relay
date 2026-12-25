package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// hubReadyGateEnv turns on the ready gate of the hub role (hubRole calls
// setReadyGate): the hub holds in Run's first read of its clock, which is the
// base of the idle watch (readyAt). Run makes that read after Serve has
// started and before it waits for its end, outside the Server's lock. So
// while the hub holds there, it serves health and /_relay/stop (neither reads
// the clock), its signal handling runs, and Run has not begun to stop: a
// signal or a stop request that the test sends then is taken before the
// Server drains (docs/dev/design/m3-lifecycle/ §3.2, §6.1).
//
// The value is a directory of the test, which exists. On the first read the
// hub writes <dir>/<pid>.entered (renamed into place), and returns from the
// read once <dir>/<pid>.release exists (looked for every 10ms; no time
// decides anything). Every later read returns the system's time at once: the
// Server reads the clock under its lock. The test must send no /mcp request
// before the release (the end of a request reads the clock too). Nothing of
// the hub's code changes.
const hubReadyGateEnv = "CLI_TEST_HUB_READY_GATE_DIR"

// setReadyGate sets hubClock to the clock of the ready gate when the
// environment has hubReadyGateEnv. It refuses the clock gate of
// hubClockDirEnv at the same time: both set hubClock.
func setReadyGate() error {
	dir := os.Getenv(hubReadyGateEnv)
	if dir == "" {
		return nil
	}
	if hubClock != nil {
		return errors.New("the ready gate does not go with another clock")
	}
	prefix := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	start := time.Now()
	var read atomic.Bool
	hubClock = func() (time.Time, time.Duration) {
		if read.CompareAndSwap(false, true) {
			if err := writeRenamed(prefix+".entered", nil); err != nil {
				// The test that waits for the file fails.
				fmt.Fprintln(os.Stderr, "cli test hub: the ready gate file could not be written")
			} else {
				waitForFile(prefix+".release", time.Hour)
			}
		}
		now := time.Now()
		return now, now.Sub(start)
	}
	return nil
}

// startReadyGated starts the bound hub b with the ready gate, and returns
// once the hub holds there. release lets the hub go on; it is also called
// when the test ends, before the hub process is killed if it still runs.
func startReadyGated(t *testing.T, b *boundHub) (p *hubProcess, release func()) {
	t.Helper()
	gate := t.TempDir()
	b.environ = append(b.env(), hubReadyGateEnv+"="+gate)
	p = b.startBound()
	prefix := filepath.Join(gate, strconv.Itoa(p.cmd.Process.Pid))
	release = sync.OnceFunc(func() {
		if err := writeRenamed(prefix+".release", nil); err != nil {
			t.Errorf("release the ready gate: %v", err)
		}
	})
	// After the cleanup of start (which kills a hub that still runs), so it
	// runs first.
	t.Cleanup(release)
	if !waitForFile(prefix+".entered", hubWait) {
		t.Fatalf("the hub did not hold at the ready gate; stderr:\n%s", p.stderr.String())
	}
	return p, release
}
