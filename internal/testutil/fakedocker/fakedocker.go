// Package fakedocker is a fake `docker` command for tests of the
// `kind = "docker"` upstream (docs/dev/design/m1-hub/ §5.3). It lets the hub run
// its real code — `docker run`, `docker port`, `docker stop`, `docker rm -f`
// and `docker image inspect` — without Docker, in the development container
// and on a Mac without Go.
//
// It has two parts. The file testdata/bin/docker next to this package is a
// fixed bash shim; tests put its directory at the front of PATH. The Go
// implementation is in this package. There is no extra binary: the shim
// starts the test binary itself again in the role [ChildArg], so the TestMain
// of every package that uses the fake must call [RunIfChild] (the order with
// fakeupstream.RunIfChild does not matter):
//
//	func TestMain(m *testing.M) {
//		fakeupstream.RunIfChild()
//		fakedocker.RunIfChild()
//		os.Exit(m.Run())
//	}
//
// A test configures the fake with a [Fake]:
//
//	f := fakedocker.New(t)
//	f.SetFail(fakedocker.FailRmFails)
//	// A narrow base: not os.Environ(), whose PATH holds the real docker.
//	env := f.Env([]string{"PATH=/usr/bin:/bin"})
//	f.RequireFirstInPath(t, pathOf(env)) // before anything runs `docker` by name
//	...
//	calls := f.Calls() // what the code under test ran, in order
//
// `docker run` accepts only the command line the hub is supposed to build
// (attached, --rm, --pull=never, a name, a loopback port with a port chosen by
// Docker, environment variables by name only). As with Docker, the CLI and
// the container are two processes: `docker run` starts a container process
// in a process group of its own, which serves [fakeupstream.NewHandler] on a
// free port of 127.0.0.1 and records itself in a state directory, where the
// other commands find it. The CLI only watches it, and ends when it ends;
// killing the CLI leaves the container running.
//
// A developer's Mac has the real `docker`. The fake only works while its
// directory comes before the real one in the PATH that the code under test
// finally uses, so a test must make sure that `docker` resolves to the shim
// before anything runs it by name: see [Fake.RequireFirstInPath] and
// [Resolve]. To run the fake directly, use [Fake.Path].
//
// Exit status 64 and a message that starts with "docker mock:" always mean a
// mistake in how the fake was used (a command line the hub must not build, an
// unsupported command, an invalid FAKE_DOCKER_* value). Every other status
// follows the real CLI. docs/dev/test-doubles/ §6 describes the commands, the
// failures that can be simulated and what differs from Docker.
package fakedocker

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// shimRel is the path of the shim, relative to the repository root.
const shimRel = "internal/testutil/fakedocker/testdata/bin/docker"

// Environment variables read by the fake. [Fake.Env] sets them.
const (
	// EnvBin is the absolute path of the test binary that the shim starts in
	// the role [ChildArg].
	EnvBin = "FAKE_DOCKER_BIN"
	// EnvState is the directory where `docker run` records its container.
	EnvState = "FAKE_DOCKER_STATE"
	// EnvCallLog is a file that gets one line per invocation.
	EnvCallLog = "FAKE_DOCKER_CALL_LOG"
	// EnvFail selects failures: [FailKind] values and "crash_after=<duration>",
	// separated by commas.
	EnvFail = "FAKE_DOCKER_FAIL"
	// EnvReadyDelay is a Go duration during which `docker run` does not accept
	// connections yet, although its port is already published.
	EnvReadyDelay = "FAKE_DOCKER_READY_DELAY"
	// EnvMaxLifetime is a positive Go duration after which a container exits
	// with status 3 (and its `docker run` with it, if that still runs), so
	// that a process left behind by a failed test does not stay around. The
	// container process starts to count once it has read its spec from the
	// CLI, before it publishes its state and before the handshake with the
	// CLI. The default is 10 minutes. The limit cannot be turned
	// off: "0" and negative values are a misuse (exit status 64).
	EnvMaxLifetime = "FAKE_DOCKER_MAX_LIFETIME"
	// EnvPauseBeforeGoAhead is for the tests of the fake itself: the absolute
	// path of a directory. The `docker run` CLI stops after the notice of its
	// container that the state is published, and never sends the go-ahead; it
	// writes the empty file <dir>/<its pid> and waits there until it is
	// killed, or until the container has ended without the go-ahead (by its
	// lifetime, for example).
	EnvPauseBeforeGoAhead = "FAKE_DOCKER_PAUSE_BEFORE_GO_AHEAD"
)

// Exit codes of the fake.
const (
	// ExitDockerError is the exit code of the simulated failures of the
	// docker CLI and of a container that fails ("exit_early", "crash_after").
	ExitDockerError = 1
	// ExitUpstreamUsage is the exit code of `docker run` when the arguments
	// after the image are not ones the upstream accepts. It is the upstream
	// in the container that fails, like the real one would, not the mock.
	ExitUpstreamUsage = 2
	// ExitLifetime is the exit code of `docker run` after [EnvMaxLifetime].
	ExitLifetime = 3
	// ExitMockMisuse is the exit code for mistakes in how the fake is used.
	// The message on stderr then starts with "docker mock:".
	ExitMockMisuse = 64
	// ExitRunFailed is the exit code of `docker run` when docker itself
	// fails: the image is missing or the container name is taken.
	ExitRunFailed = 125
)

// FailKind selects a failure to simulate (the [EnvFail] variable).
type FailKind string

// Failures the fake can simulate. Several can be combined.
const (
	// FailDaemonDown makes every command exit 1, as when the Docker daemon
	// cannot be reached.
	FailDaemonDown FailKind = "daemon_down"
	// FailImageMissing makes `docker run` exit 125 and `docker image inspect`
	// exit 1.
	FailImageMissing FailKind = "image_missing"
	// FailExitEarly makes `docker run` exit 1 before it is ready. Alone, that
	// happens before the container exists, so `docker port` never succeeds.
	// Together with a ready delay ([Fake.SetReadyDelay]), the container
	// exists first and `docker port` succeeds; when the delay is over,
	// `docker run` exits 1 without ever having accepted a connection.
	FailExitEarly FailKind = "exit_early"
	// FailStopFails makes `docker stop` exit 1 without doing anything, which
	// leads the caller to `docker rm -f`.
	FailStopFails FailKind = "stop_fails"
	// FailRmFails makes `docker rm -f` exit 1 without doing anything, so the
	// container starts normally and only the cleanup fails.
	FailRmFails FailKind = "rm_fails"
	// FailPortWildcard makes `docker port` print 0.0.0.0:<port>.
	FailPortWildcard FailKind = "port_wildcard"
	// FailPortMultiline makes `docker port` print two lines, 0.0.0.0:<port>
	// and [::]:<port>.
	FailPortMultiline FailKind = "port_multiline"
	// FailPsFails makes `docker ps` exit 1 without output, as when the daemon
	// answers with an error.
	FailPsFails FailKind = "ps_fails"
	// FailPsTruncated makes `docker ps` end its output in the middle of its
	// last line, without the line break, and still exit 0. Without a line to
	// print, the output stays empty.
	FailPsTruncated FailKind = "ps_truncated"
	// FailPsDuplicate makes `docker ps` print every line twice, so that one
	// container shows up two times.
	FailPsDuplicate FailKind = "ps_duplicate"
	// FailIgnoreTerm makes the container ignore SIGTERM (SIGINT still stops
	// it), so that `docker stop` has to kill it after its timeout.
	FailIgnoreTerm FailKind = "ignore_term"
)

// failCrashAfter is the name of the failure that takes a duration:
// "crash_after=<duration>" makes `docker run` exit 1 that long after it
// answered its first request. The helper sets it with SetCrashAfter.
const failCrashAfter = "crash_after"

// failKinds lists the failures without a parameter.
var failKinds = []FailKind{
	FailDaemonDown, FailImageMissing, FailExitEarly, FailStopFails,
	FailRmFails, FailPortWildcard, FailPortMultiline,
	FailPsFails, FailPsTruncated, FailPsDuplicate, FailIgnoreTerm,
}

// Fake is one configuration of the fake docker: a state directory, a call log
// and the failure settings. Each test should create its own with [New].
//
// The setters affect environments built afterwards with [Fake.Env]. The
// settings reach the fake through the environment of the docker command, so
// they cannot change for a container that is already running. A Fake is not
// safe for concurrent use, but the processes it configures may run
// concurrently.
type Fake struct {
	t          testing.TB
	binDir     string
	exe        string
	stateDir   string
	callLog    string
	fails      []FailKind
	crashAfter time.Duration
	readyDelay time.Duration
}

// New locates the shim and creates an empty state directory and call log
// under t.TempDir(). When the test ends (also when it fails or stops early
// with t.FailNow), it kills every container of this Fake that is still
// running, with SIGKILL to the container process; a `docker run` CLI that
// still watches one then ends as well.
//
// It fails the test when TestMain of the package does not call [RunIfChild]:
// without the hook the shim would start the tests again instead of the fake.
func New(t testing.TB) *Fake {
	t.Helper()
	if !childHookInstalled {
		t.Fatal("fakedocker: TestMain of this package must call fakedocker.RunIfChild() before m.Run()")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("fakedocker: %v", err)
	}
	binDir, err := findBinDir()
	if err != nil {
		t.Fatalf("fakedocker: %v", err)
	}
	dir := t.TempDir()
	f := &Fake{
		t:        t,
		binDir:   binDir,
		exe:      exe,
		stateDir: filepath.Join(dir, "docker-state"),
		callLog:  filepath.Join(dir, "docker-calls.log"),
	}
	if err := os.Mkdir(f.stateDir, 0o700); err != nil {
		t.Fatalf("fakedocker: %v", err)
	}
	if err := os.WriteFile(f.callLog, nil, 0o600); err != nil {
		t.Fatalf("fakedocker: %v", err)
	}
	// Registered after t.TempDir(), so it runs before the directory goes.
	t.Cleanup(f.killLeftovers)
	return f
}

// findBinDir walks up from the working directory to the repository root and
// returns the absolute path of the directory that holds the shim.
func findBinDir() (string, error) {
	start, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		shim := filepath.Join(dir, filepath.FromSlash(shimRel))
		info, err := os.Stat(shim)
		switch {
		case err == nil:
			if info.Mode().Perm()&0o111 == 0 {
				return "", fmt.Errorf("%s is not executable (it must be committed with mode 100755)", shim)
			}
			return filepath.Dir(shim), nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", fmt.Errorf("%s not found above %s; tests must run with the package directory as the working directory", shimRel, start)
		}
	}
}

// killLeftovers kills the containers that a test left running, without going
// through `docker rm` (which the test may have made fail).
func (f *Fake) killLeftovers() {
	containers, err := listContainers(f.stateDir)
	if err != nil {
		f.t.Errorf("fakedocker: cleanup: %v", err)
		return
	}
	for _, c := range containers {
		if err := killAndWait(f.stateDir, c.Name); err != nil {
			f.t.Errorf("fakedocker: cleanup: container %s (pid %d): %v", c.Name, c.PID, err)
		}
	}
}

// BinDir returns the absolute path of the directory to put at the front of
// PATH.
func (f *Fake) BinDir() string { return f.binDir }

// Path returns the absolute path of the shim. Use it to run the fake
// directly: exec.Command("docker") resolves the name with the PATH of the
// test process, which on a developer machine leads to the real docker.
func (f *Fake) Path() string { return filepath.Join(f.binDir, "docker") }

// StatePath returns the state directory ([EnvState]).
func (f *Fake) StatePath() string { return f.stateDir }

// CallLogPath returns the call log ([EnvCallLog]).
func (f *Fake) CallLogPath() string { return f.callLog }

// SetFail selects the failures to simulate, replacing the earlier selection.
// Without arguments it removes them. "crash_after" is set separately with
// [Fake.SetCrashAfter]; both end up in the one [EnvFail] variable.
func (f *Fake) SetFail(kinds ...FailKind) {
	f.t.Helper()
	for _, kind := range kinds {
		if !slices.Contains(failKinds, kind) {
			f.t.Fatalf("fakedocker: unknown failure %q (crash_after is set with SetCrashAfter)", kind)
		}
	}
	f.fails = slices.Clone(kinds)
}

// SetCrashAfter makes `docker run` exit with status 1 once d has passed since
// it answered its first request, whatever the request was. For a hub that is
// the readiness check, so the crash always comes after the hub has seen the
// container ready, and a short d is safe. A container that never gets a
// request does not crash. Zero removes the setting.
func (f *Fake) SetCrashAfter(d time.Duration) {
	f.t.Helper()
	if d < 0 {
		f.t.Fatalf("fakedocker: negative crash_after %v", d)
	}
	f.crashAfter = d
}

// SetReadyDelay makes `docker run` wait for d before it accepts connections.
// During that time the container already exists and `docker port` succeeds,
// but a request to the port gets no answer. With [FailExitEarly], the
// container ends at that point instead of becoming ready. Zero removes the
// delay.
func (f *Fake) SetReadyDelay(d time.Duration) {
	f.t.Helper()
	if d < 0 {
		f.t.Fatalf("fakedocker: negative ready delay %v", d)
	}
	f.readyDelay = d
}

// failValue returns the value of [EnvFail] for the current settings.
func (f *Fake) failValue() string {
	parts := make([]string, 0, len(f.fails)+1)
	for _, kind := range f.fails {
		parts = append(parts, string(kind))
	}
	if f.crashAfter > 0 {
		parts = append(parts, failCrashAfter+"="+f.crashAfter.String())
	}
	return strings.Join(parts, ",")
}

// Env returns a copy of base for the process that runs `docker` (for the hub
// this is RunOptions.Env): PATH starts with the directory of the shim,
// FAKE_DOCKER_* variables already in base are dropped, and the ones for the
// current settings are added. It can be combined with the op mock:
// f.Env(m.Env(base)).
func (f *Fake) Env(base []string) []string {
	env := make([]string, 0, len(base)+6)
	path := ""
	for _, kv := range base {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "PATH":
			path = value
		case strings.HasPrefix(name, "FAKE_DOCKER_"):
		default:
			env = append(env, kv)
		}
	}
	if path == "" {
		path = f.binDir
	} else {
		path = f.binDir + string(os.PathListSeparator) + path
	}
	env = append(env,
		"PATH="+path,
		EnvBin+"="+f.exe,
		EnvState+"="+f.stateDir,
		EnvCallLog+"="+f.callLog,
	)
	if fail := f.failValue(); fail != "" {
		env = append(env, EnvFail+"="+fail)
	}
	if f.readyDelay > 0 {
		env = append(env, EnvReadyDelay+"="+f.readyDelay.String())
	}
	return env
}

// Resolve returns the file that the name `docker` resolves to under pathList,
// the value of a PATH variable. It looks at the entries in order, like a
// shell does, and never runs anything. ok is false when no entry has an
// executable `docker`.
func Resolve(pathList string) (path string, ok bool) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, "docker")
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return candidate, true
		}
	}
	return "", false
}

// RequireFirstInPath fails the test unless `docker` resolves to this fake
// under pathList, the value of a PATH variable. Call it before the code under
// test runs `docker` by name.
func (f *Fake) RequireFirstInPath(t testing.TB, pathList string) {
	t.Helper()
	got, ok := Resolve(pathList)
	if !ok {
		t.Fatalf("fakedocker: `docker` is not in PATH (%s)", pathList)
	}
	if got != f.Path() {
		t.Fatalf("fakedocker: `docker` resolves to %s, not to the fake %s; stopping because that may be the real docker", got, f.Path())
	}
}

// callLogUnescaper reverses the escaping applied to arguments in the call log.
var callLogUnescaper = strings.NewReplacer("%25", "%", "%09", "\t", "%0A", "\n", "%0D", "\r")

// RunCall is one `docker run` invocation.
type RunCall struct {
	// Args are the arguments, starting with "run".
	Args []string
	// Env tells, for every -e NAME, whether NAME was set in the environment
	// of the docker command (and therefore passed into the container). It is
	// nil when the command line was rejected. Values are never recorded.
	Env map[string]bool
}

// readCallLog returns every invocation in the call log.
func (f *Fake) readCallLog() []RunCall {
	f.t.Helper()
	file, err := os.Open(f.callLog)
	if err != nil {
		f.t.Fatalf("fakedocker: %v", err)
	}
	defer func() { _ = file.Close() }()

	var calls []RunCall
	sc := bufio.NewScanner(file)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		if fields[0] != "docker" {
			f.t.Fatalf("fakedocker: malformed call log line %q", sc.Text())
		}
		call := RunCall{Args: []string{}}
		rest := fields[1:]
		if i := slices.Index(rest, callLogEnvMarker); i >= 0 {
			call.Env = map[string]bool{}
			for _, entry := range rest[i+1:] {
				name, state, _ := strings.Cut(entry, "=")
				if state != envSet && state != envUnset {
					f.t.Fatalf("fakedocker: malformed call log line %q", sc.Text())
				}
				call.Env[name] = state == envSet
			}
			rest = rest[:i]
		}
		for _, arg := range rest {
			call.Args = append(call.Args, callLogUnescaper.Replace(arg))
		}
		calls = append(calls, call)
	}
	if err := sc.Err(); err != nil {
		f.t.Fatalf("fakedocker: %v", err)
	}
	return calls
}

// Calls returns the arguments of every invocation so far, in order, without
// the program name. The fake records a call before it does anything else,
// also when it then rejects the command line. The value in a mistaken
// `-e NAME=value` is recorded as "[REDACTED]".
func (f *Fake) Calls() [][]string {
	f.t.Helper()
	var calls [][]string
	for _, call := range f.readCallLog() {
		calls = append(calls, call.Args)
	}
	return calls
}

// RunCalls returns the `docker run` invocations so far, in order.
func (f *Fake) RunCalls() []RunCall {
	f.t.Helper()
	var runs []RunCall
	for _, call := range f.readCallLog() {
		if len(call.Args) > 0 && call.Args[0] == "run" {
			runs = append(runs, call)
		}
	}
	return runs
}

// Containers returns the containers that are running now, sorted by name: the
// container processes of this Fake that are still alive, whether or not
// their `docker run` CLI still runs. Use it to check that the code under test
// left nothing behind.
func (f *Fake) Containers() []Container {
	f.t.Helper()
	containers, err := listContainers(f.stateDir)
	if err != nil {
		f.t.Fatalf("fakedocker: %v", err)
	}
	return containers
}

// killAndWait kills the container with SIGKILL and waits until its process is
// gone. A container that does not exist is not an error.
func killAndWait(stateDir, name string) error {
	c, lock, err := openContainer(stateDir, name)
	if errors.Is(err, errNoSuchContainer) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := signalContainer(c, syscall.SIGKILL); err != nil {
		return err
	}
	if !waitReleased(lock, killWait) {
		return fmt.Errorf("the process did not exit within %v of SIGKILL", killWait)
	}
	removeState(stateDir, name, lock)
	return nil
}
