// Package fakegit sets up a fake `git` command for tests that find the
// repository root (docs/dev/design/m2-relay/ §4.1, docs/dev/test-doubles/ §7).
//
// The fake is the POSIX sh script testdata/bin/git next to this file. It
// supports `git rev-parse --show-toplevel` only: it prints the value of
// FAKE_GIT_TOPLEVEL, or fails with a chosen status and stderr line, and
// exits 64 for any other arguments. Tests put its directory at the front of
// PATH:
//
//	g := fakegit.New(t)
//	g.SetToplevel(repo)
//	// A narrow base: not os.Environ(), whose PATH holds the real git.
//	env := g.Env([]string{"PATH=/usr/bin:/bin"})
//	g.RequireFirstInPath(t, pathOf(env)) // before anything runs `git` by name
//	root, err := state.RepoRoot(ctx, dir, env)
//
// Every machine that runs the tests has a real git. The fake only works
// while its directory comes before the real one in the PATH that the code
// under test uses, so a test must make sure that `git` resolves to the fake
// before anything runs it by name: see [Fake.RequireFirstInPath] and
// [Resolve].
//
// The script is used from the repository checkout, as the op mock's is:
// [New] finds it by walking up from the working directory, which `go test`
// and scripts/test-darwin.sh set to the package directory.
package fakegit

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// scriptRel is the path of the fake, relative to the repository root.
const scriptRel = "internal/testutil/fakegit/testdata/bin/git"

// Variables that the fake reads.
const (
	EnvToplevel = "FAKE_GIT_TOPLEVEL"
	EnvExit     = "FAKE_GIT_EXIT"
	EnvStderr   = "FAKE_GIT_STDERR"
	EnvCallLog  = "FAKE_GIT_CALL_LOG"
)

// ExitMisuse is the exit status for a mistake in the test setup: arguments
// other than `rev-parse --show-toplevel`, FAKE_GIT_TOPLEVEL missing, or an
// invalid FAKE_GIT_EXIT. The message on stderr starts with "git mock:".
const ExitMisuse = 64

// Fake is one configuration of the fake git. Each test creates its own with
// [New]. It is not safe for concurrent use, but the processes it configures
// may run the script concurrently.
type Fake struct {
	t        testing.TB
	binDir   string
	callLog  string
	toplevel *string
	exit     int
	stderr   string
}

// New locates the script and creates an empty call log under t.TempDir().
func New(t testing.TB) *Fake {
	t.Helper()
	binDir, err := findBinDir()
	if err != nil {
		t.Fatalf("fakegit: %v", err)
	}
	f := &Fake{t: t, binDir: binDir, callLog: filepath.Join(t.TempDir(), "git-calls.log")}
	if err := os.WriteFile(f.callLog, nil, 0o600); err != nil {
		t.Fatalf("fakegit: %v", err)
	}
	return f
}

// findBinDir walks up from the working directory to the repository root and
// returns the absolute path of the directory that holds the script.
func findBinDir() (string, error) {
	start, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		script := filepath.Join(dir, filepath.FromSlash(scriptRel))
		info, err := os.Stat(script)
		switch {
		case err == nil:
			if info.Mode().Perm()&0o111 == 0 {
				return "", fmt.Errorf("%s is not executable (it must be committed with mode 100755)", script)
			}
			return filepath.Dir(script), nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", fmt.Errorf("%s not found above %s; tests must run with the package directory as the working directory", scriptRel, start)
		}
	}
}

// BinDir returns the directory to put at the front of PATH (absolute).
func (f *Fake) BinDir() string { return f.binDir }

// Path returns the absolute path of the script.
func (f *Fake) Path() string { return filepath.Join(f.binDir, "git") }

// CallLogPath returns the call log (FAKE_GIT_CALL_LOG).
func (f *Fake) CallLogPath() string { return f.callLog }

// SetToplevel makes `git rev-parse --show-toplevel` print path. It cannot
// contain line breaks.
func (f *Fake) SetToplevel(path string) {
	f.t.Helper()
	if strings.ContainsAny(path, "\r\n\x00") {
		f.t.Fatalf("fakegit: SetToplevel needs a path without line breaks or NUL")
	}
	f.toplevel = &path
}

// SetExit makes `git rev-parse --show-toplevel` print stderrLine on stderr
// and exit with code, instead of printing the top level. Code 0 removes the
// failure; an empty stderrLine selects a line like the real "not a git
// repository".
func (f *Fake) SetExit(code int, stderrLine string) {
	f.t.Helper()
	if code < 0 || code > 255 || strings.ContainsAny(stderrLine, "\r\n\x00") {
		f.t.Fatalf("fakegit: SetExit needs a code from 0 to 255 and a single line (code %d)", code)
	}
	f.exit, f.stderr = code, stderrLine
}

// Env returns a copy of base for the code under test: PATH starts with the
// fake's directory, FAKE_GIT_* variables already in base are dropped, and
// the ones for the current settings are added. Settings made later do not
// change the returned environment.
func (f *Fake) Env(base []string) []string {
	env := make([]string, 0, len(base)+5)
	path := ""
	for _, kv := range base {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "PATH":
			path = value
		case strings.HasPrefix(name, "FAKE_GIT_"):
		default:
			env = append(env, kv)
		}
	}
	if path == "" {
		path = f.binDir
	} else {
		path = f.binDir + string(os.PathListSeparator) + path
	}
	env = append(env, "PATH="+path, EnvCallLog+"="+f.callLog)
	if f.toplevel != nil {
		env = append(env, EnvToplevel+"="+*f.toplevel)
	}
	if f.exit != 0 {
		env = append(env, EnvExit+"="+strconv.Itoa(f.exit))
		if f.stderr != "" {
			env = append(env, EnvStderr+"="+f.stderr)
		}
	}
	return env
}

// Resolve returns the file that the name `git` resolves to under pathList,
// the value of a PATH variable. It looks at the entries in order, like a
// shell, and never runs anything. ok is false when no entry has an
// executable `git`.
func Resolve(pathList string) (path string, ok bool) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, "git")
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return candidate, true
		}
	}
	return "", false
}

// RequireFirstInPath fails the test unless `git` resolves to this fake
// under pathList, the value of a PATH variable. Call it before the code
// under test runs `git` by name.
func (f *Fake) RequireFirstInPath(t testing.TB, pathList string) {
	t.Helper()
	got, ok := Resolve(pathList)
	if !ok {
		t.Fatalf("fakegit: `git` is not in PATH (%s)", pathList)
	}
	if got != f.Path() {
		t.Fatalf("fakegit: `git` resolves to %s, not to the fake %s; stopping because that is a real git", got, f.Path())
	}
}

// Call is one run of the fake.
type Call struct {
	// Dir is the working directory of the run, as `pwd` printed it.
	Dir string
	// Args are the arguments, without the program name.
	Args []string
}

// Calls returns the runs so far, in order. The fake records a run before
// it checks its arguments, so refused runs are included.
func (f *Fake) Calls() []Call {
	f.t.Helper()
	file, err := os.Open(f.callLog)
	if err != nil {
		f.t.Fatalf("fakegit: %v", err)
	}
	defer func() { _ = file.Close() }()
	var calls []Call
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		calls = append(calls, Call{Dir: fields[0], Args: fields[1:]})
	}
	if err := sc.Err(); err != nil {
		f.t.Fatalf("fakegit: %v", err)
	}
	return calls
}
