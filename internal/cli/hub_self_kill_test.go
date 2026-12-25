package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// hubKill9DirEnv turns on the self-kill of the hub role (hubRole calls
// watchSelfKill): once <dir>/<pid>.kill9 exists, the hub sends SIGKILL to
// itself, and so ends as on a `kill -9` of its pid (T-kill9 of
// docs/dev/design/m3-lifecycle/ §11.1). The hub of a relay is the relay's child,
// not the test's: with this, the test never sends a signal to a pid that it
// read from a file or from health. Nothing of the hub's code changes, and the
// product code never reads this variable.
//
// The value is a directory of the test, which exists. The file is looked for
// every 10ms; no time decides anything. A hub killed this way writes no
// <pid>.exit (hubExitDirEnv).
const hubKill9DirEnv = "CLI_TEST_HUB_KILL9_DIR"

// watchSelfKill starts the watch of hubKill9DirEnv when the environment has
// it.
func watchSelfKill() {
	dir := os.Getenv(hubKill9DirEnv)
	if dir == "" {
		return
	}
	name := filepath.Join(dir, strconv.Itoa(os.Getpid())+".kill9")
	go func() {
		if waitForFile(name, time.Hour) {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		}
	}()
}
