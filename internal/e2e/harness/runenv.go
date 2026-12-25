package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// This file holds the small decisions of the harness around the calls: the
// environment that it gives the relays, what it reads of the version
// commands, the check of one hub, the checks of the cleanup, and the lock of
// one run at a time (docs/dev/design/m4-github-e2e/ §3.4, §3.9, §3.10). It
// starts nothing: the files with the e2e tag run the commands and pass their
// output here.

// systemPath are the folders after the folders of op and docker in the PATH
// of the relays (§3.4 item 2). The relay and the hub complete it further
// (procenv.CompleteDirs), and op and docker are resolved after that.
const systemPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// RelayPath returns the PATH that the harness gives the relays: the folder of
// the approved op, the folder of the approved docker (once when they are the
// same), and systemPath.
func RelayPath(opPath, dockerPath string) string {
	dirs := []string{filepath.Dir(opPath)}
	if d := filepath.Dir(dockerPath); d != dirs[0] {
		dirs = append(dirs, d)
	}
	return strings.Join(dirs, string(os.PathListSeparator)) + string(os.PathListSeparator) + systemPath
}

// RelayEnv returns the whole environment of the relays and of the commands
// that the harness runs for the hub (stop, docker): PATH, HOME, and the
// TMPDIR and XDG_STATE_HOME of the temporary folder, and nothing else. No
// DOCKER_* variable: the docker CLI uses the context of the settings in HOME
// (§3.4 item 2). os.Environ is never passed.
func RelayEnv(path, home, tmpdir, stateHome string) []string {
	env := []string{"PATH=" + path, "HOME=" + home}
	if tmpdir != "" {
		env = append(env, "TMPDIR="+tmpdir)
	}
	if stateHome != "" {
		env = append(env, "XDG_STATE_HOME="+stateHome)
	}
	return env
}

// ResolvedPrefix starts the lines of ModeResolve that run.sh reads: the
// prefix, the name (op or docker), a space and the absolute path.
const ResolvedPrefix = "e2e-resolved: "

// ResolvedLine is the line of ModeResolve for name.
func ResolvedLine(name, path string) string { return ResolvedPrefix + name + " " + path }

// RelayVersion returns the version that `mcp-repo-relay version` printed
// ("mcp-repo-relay <version>"), or "" when the output is not of that form.
// The record keeps it only when it has the form of a version.
func RelayVersion(out string) string {
	v, ok := strings.CutPrefix(strings.TrimSpace(out), "mcp-repo-relay ")
	if !ok || strings.ContainsAny(v, " \n") {
		return ""
	}
	return v
}

// VersionLine returns the one line of the output of a version command (`op
// --version`, `docker version --format {{.Server.Version}}`), or "" when it
// is not one line.
func VersionLine(out string) string {
	v := strings.TrimSpace(out)
	if strings.ContainsAny(v, "\n\r") {
		return ""
	}
	return v
}

// errTemplate: the preset could not be read for its image.
var errTemplate = errors.New("the image of the github preset could not be read")

// digestRef matches an image pinned by its digest.
var digestRef = regexp.MustCompile(`^[a-z0-9./_-]+@(sha256:[0-9a-f]{64})$`)

// PresetImage returns the image of the preset template (the reference with
// its digest, which `docker image inspect` looks at) and its digest. An image
// that is not pinned by a digest is an error.
func PresetImage(template []byte) (image, digest string, err error) {
	c, err := config.Parse(template, "template")
	if err != nil {
		return "", "", errTemplate
	}
	m := digestRef.FindStringSubmatch(c.Upstream.Image)
	if m == nil {
		return "", "", errTemplate
	}
	return c.Upstream.Image, m[1], nil
}

// HubView is what the harness saw of the hub of the run at one moment
// (§3.4 item 4): meta.json of the state directory of the key, the health of
// its socket, and how many state directories the state home of the run has.
type HubView struct {
	Key     string
	HubPID  int
	Started time.Time
	// Container is the name of the upstream container in meta.json (D50).
	Container string
	// HealthPID and HealthKey are the pid and the key of the health answer.
	HealthPID int
	HealthKey string
	// StateDirs is the number of state directories below the state home.
	StateDirs int
}

// Problem returns "" when the view shows one hub of the key that answers its
// health with the pid of meta.json, and otherwise the fixed word of the
// first thing that does not hold.
func (h HubView) Problem() string {
	switch {
	case h.HubPID <= 0:
		return "no-hub-pid"
	case h.StateDirs != 1:
		return "state-dirs"
	case h.HealthKey != h.Key:
		return "health-key"
	case h.HealthPID != h.HubPID:
		return "health-pid"
	}
	return ""
}

// SameHub reports whether a and b show the same hub: the same pid and start
// time in meta.json.
func SameHub(a, b HubView) bool {
	return a.HubPID > 0 && a.HubPID == b.HubPID && a.Started.Equal(b.Started)
}

// CleanupChecks are the checks of §3.9 that the stop of the hub passed.
type CleanupChecks struct {
	// RelaysEnded: every relay that the harness started has ended, and the
	// harness has its end.
	RelaysEnded bool
	// StopOK: `mcp-repo-relay stop github --root <root>` ended with 0.
	StopOK bool
	// LockReleased: hub.lock of the state directory is free or missing.
	LockReleased bool
	// HubsGone: no hub pid that the run saw is a process any more.
	HubsGone bool
	// NoContainer: `docker ps -aq` with the key label (and the id that
	// --kill-upstream killed) printed nothing.
	NoContainer bool
	// Removed: the temporary folder was removed (false with --keep).
	Removed bool
}

// Failed returns the fixed names of the checks that did not pass (Removed
// is not one: it is the result).
func (c CleanupChecks) Failed() []string {
	var out []string
	for _, x := range []struct {
		ok   bool
		name string
	}{
		{c.RelaysEnded, "relays-ended"},
		{c.StopOK, "stop-exit-0"},
		{c.LockReleased, "hub-lock-free"},
		{c.HubsGone, "hub-gone"},
		{c.NoContainer, "no-container"},
	} {
		if !x.ok {
			out = append(out, x.name)
		}
	}
	return out
}

// Confirmed reports whether every check passed: only then may the
// temporary folder be removed.
func (c CleanupChecks) Confirmed() bool { return len(c.Failed()) == 0 }

// Class returns the class of the cleanup for the record: done when every
// check passed and the folder was removed, kept when they passed and the
// folder was kept on purpose, and otherwise not confirmed.
func (c CleanupChecks) Class(keep bool) e2e.Cleanup {
	switch {
	case !c.Confirmed():
		return e2e.CleanupNotConfirmed
	case keep && !c.Removed:
		return e2e.CleanupKept
	case c.Removed:
		return e2e.CleanupDone
	}
	return e2e.CleanupNotConfirmed
}

// LockReleased reports whether hub.lock of the state directory dir is free
// or missing at this moment (state.ProbeLock; held, invalid and an error are
// not).
func LockReleased(dir *state.Dir) bool {
	s, err := dir.ProbeLock()
	return err == nil && (s == state.LockFree || s == state.LockMissing)
}

// ProcessGone reports whether no process has the pid (signal 0 is refused
// with ESRCH). A pid that is not positive is gone.
func ProcessGone(pid int) bool {
	if pid <= 0 {
		return true
	}
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// containerID matches a line of `docker ps -q`.
var containerID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// ContainerIDs returns the lines of the output of `docker ps -aq`, and false
// when a line is not a container id.
func ContainerIDs(out string) ([]string, bool) {
	var ids []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if !containerID.MatchString(l) {
			return nil, false
		}
		ids = append(ids, l)
	}
	return ids, true
}

// containerName matches the name of an upstream container (D50).
var containerName = regexp.MustCompile(`^mcp-repo-relay-[a-z0-9][a-z0-9._-]*-[0-9a-f]{8}$`)

// ValidContainerName reports whether name has the form of an upstream
// container (D50), so that it may go into a filter of `docker ps`.
func ValidContainerName(name string) bool { return containerName.MatchString(name) }

// KeyLabel is the label of the upstream containers with the key of the hub.
const KeyLabel = "mcp-repo-relay.key"

// KillTargetArgs are the arguments of the `docker ps` that chooses the
// container of --kill-upstream (§3.7 #50, G-1): every container, the whole
// id, filtered by the key label and the exact name, printed as "<id> TAB
// <names> TAB <key label>".
func KillTargetArgs(key, name string) []string {
	return []string{"ps", "-a", "--no-trunc", "--filter", "label=" + KeyLabel + "=" + key, "--filter", "name=^" + name + "$",
		"--format", `{{.ID}}` + "\t" + `{{.Names}}` + "\t" + `{{.Label "` + KeyLabel + `"}}`}
}

// fullContainerID matches the whole id of a container: 64 hex digits.
var fullContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// KillTarget reads the output of the command of KillTargetArgs: it returns
// the id only when the output is exactly one line with a whole id, the name
// name and no other, and the key label key. Anything else chooses nothing.
func KillTarget(out, name, key string) (string, bool) {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 1 {
		return "", false
	}
	f := strings.Split(lines[0], "\t")
	if len(f) != 3 || !fullContainerID.MatchString(f[0]) || f[1] != name || f[2] != key {
		return "", false
	}
	return f[0], true
}

// HubsGone reports whether no hub of the run is a process any more (§3.9
// item 4, G-2): there is at least one hub pid that the run saw, and gone is
// true for each; or the run saw none because no hub was started at all
// (noStateDir: the state home of the run has no state directory of the
// key). Without a pid and with a state directory, nothing shows that no hub
// runs: false.
func HubsGone(pids map[int]bool, noStateDir bool, gone func(int) bool) bool {
	if len(pids) == 0 {
		return noStateDir
	}
	for pid := range pids {
		if !gone(pid) {
			return false
		}
	}
	return true
}

// The deadlines of the end of a run (F-6). When one passes, the harness
// stops waiting (it sends no signal: the command or the relay is left), and
// the check that needed it is not confirmed, so that the temporary folder is
// kept and shown.
const (
	// CommandTimeout bounds a read-only command of docker and the version
	// commands.
	CommandTimeout = 60 * time.Second
	// StopTimeout bounds `mcp-repo-relay stop`, which waits for the hub and
	// its upstream (internal/ops: up to some 140 s for docker).
	StopTimeout = 180 * time.Second
	// RelayEndTimeout bounds the wait for a relay to end once its stdin is
	// closed.
	RelayEndTimeout = 60 * time.Second
)

// CommandLeft is the line for a command that did not end within timeout: the
// harness left it, so that its effect (a kill, a stop) may still come. It
// names the program and its first argument, a word of the harness, only.
func CommandLeft(path string, args []string, timeout time.Duration) string {
	name := filepath.Base(path)
	if len(args) > 0 {
		name += " " + args[0]
	}
	return fmt.Sprintf("%s did not end within %s. It was not stopped: it may still be running, and may still take effect later", name, timeout)
}

// ParseCount reads the answer of the user to "how many": a number of 0 or
// more, or -1 (unknown) for anything else.
func ParseCount(line string) int {
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// runLockName is the lock of one E2E at a time, in the user's TMPDIR
// (§3.4 item 1). It works between runs of the same TMPDIR only (§3.4).
const runLockName = "mcp-repo-relay-e2e.lock"

// errRunLock: another E2E holds the lock, or the lock file cannot be used.
var errRunLock = errors.New("another E2E runs with this TMPDIR, or its lock file cannot be used")

// RunLock takes the lock of one E2E at a time in the folder tmpdir (the
// user's TMPDIR). It returns the function that releases it.
func RunLock(tmpdir string) (release func(), err error) {
	path := filepath.Join(tmpdir, runLockName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, errRunLock
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, errRunLock
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || int(st.Uid) != os.Geteuid() {
		_ = f.Close()
		return nil, errRunLock
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errRunLock
	}
	return func() { _ = f.Close() }, nil
}

// TempPrefix starts the names of the temporary folders of the runs: in the
// user's TMPDIR, and below /tmp (ShortTempDir).
const TempPrefix = "mrr-e2e-"

// shortTempBase is where ShortTempDir makes its folder.
const shortTempBase = "/tmp"

// ShortTempDir makes a temporary folder (0700) with a short name below /tmp,
// for the TMPDIR of the relays when the socket of the hub does not fit below
// the temporary folder of the run (§3.4 item 2: in the TMPDIR of a Mac, the
// state directory and the fallback socket below it are both some 110 bytes,
// over the 103 of macOS). The fallback socket goes below it. The caller
// removes it with the temporary folder of the run.
func ShortTempDir() (string, error) { return os.MkdirTemp(shortTempBase, TempPrefix) }

// LeftTempFolders returns the temporary folders of earlier runs that are
// still in tmpdir (§3.3: shown at the start of a run; the user removes them).
// Only what a run makes is shown: a folder (not a link) of the user, with
// the mode 0700 (os.MkdirTemp). Another entry with the prefix, in a shared
// /tmp, is not one of them.
func LeftTempFolders(tmpdir string) []string {
	m, err := filepath.Glob(filepath.Join(tmpdir, TempPrefix+"*"))
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range m {
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ShellQuote quotes s for a POSIX shell, for a command that the user copies
// from the terminal (rm -rf of a folder).
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
