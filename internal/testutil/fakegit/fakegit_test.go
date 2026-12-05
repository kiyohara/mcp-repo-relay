package fakegit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pathOf returns the PATH of env.
func pathOf(env []string) string {
	path := ""
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = value
		}
	}
	return path
}

// run runs the fake directly (by its absolute path, never by name) in dir
// with env and returns its stdout, stderr and exit code.
func run(t *testing.T, f *Fake, dir string, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(f.Path(), args...)
	cmd.Dir = dir
	cmd.Env = env
	var out, errOut strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("run the fake: %v", err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

func TestToplevel(t *testing.T) {
	f := New(t)
	if !filepath.IsAbs(f.BinDir()) || !filepath.IsAbs(f.Path()) {
		t.Fatalf("BinDir %q and Path %q must be absolute", f.BinDir(), f.Path())
	}
	dir := t.TempDir()
	f.SetToplevel("/some/repo with space")
	env := f.Env([]string{"PATH=/usr/bin:/bin", "FAKE_GIT_EXIT=3", "HOME=/h"})
	f.RequireFirstInPath(t, pathOf(env))
	if got, want := pathOf(env), f.BinDir()+":/usr/bin:/bin"; got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}

	// FAKE_GIT_EXIT of the base was dropped.
	stdout, stderr, code := run(t, f, dir, env, "rev-parse", "--show-toplevel")
	if stdout != "/some/repo with space\n" || stderr != "" || code != 0 {
		t.Errorf("rev-parse = %q, %q, %d", stdout, stderr, code)
	}

	calls := f.Calls()
	if len(calls) != 1 || strings.Join(calls[0].Args, " ") != "rev-parse --show-toplevel" {
		t.Fatalf("Calls = %+v", calls)
	}
	gotDir, err := filepath.EvalSymlinks(calls[0].Dir)
	if err != nil {
		t.Fatal(err)
	}
	wantDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if gotDir != wantDir {
		t.Errorf("Calls()[0].Dir = %q, want %q", calls[0].Dir, dir)
	}
}

func TestExit(t *testing.T) {
	f := New(t)
	f.SetToplevel("/repo")
	f.SetExit(128, "fatal: chosen line")
	env := f.Env([]string{"PATH=/usr/bin:/bin"})
	stdout, stderr, code := run(t, f, t.TempDir(), env, "rev-parse", "--show-toplevel")
	if stdout != "" || stderr != "fatal: chosen line\n" || code != 128 {
		t.Errorf("rev-parse = %q, %q, %d", stdout, stderr, code)
	}

	f.SetExit(128, "")
	env = f.Env([]string{"PATH=/usr/bin:/bin"})
	_, stderr, code = run(t, f, t.TempDir(), env, "rev-parse", "--show-toplevel")
	if !strings.HasPrefix(stderr, "fatal: not a git repository") || code != 128 {
		t.Errorf("default line: %q, %d", stderr, code)
	}

	f.SetExit(0, "")
	env = f.Env([]string{"PATH=/usr/bin:/bin"})
	if stdout, _, code := run(t, f, t.TempDir(), env, "rev-parse", "--show-toplevel"); stdout != "/repo\n" || code != 0 {
		t.Errorf("after SetExit(0): %q, %d", stdout, code)
	}
}

func TestMisuse(t *testing.T) {
	f := New(t)
	dir := t.TempDir()

	// No top level set.
	env := f.Env([]string{"PATH=/usr/bin:/bin"})
	if _, stderr, code := run(t, f, dir, env, "rev-parse", "--show-toplevel"); code != ExitMisuse || !strings.HasPrefix(stderr, "git mock:") {
		t.Errorf("without a top level: %q, %d", stderr, code)
	}

	// Anything but rev-parse --show-toplevel.
	f.SetToplevel("/repo")
	env = f.Env([]string{"PATH=/usr/bin:/bin"})
	for _, args := range [][]string{
		nil,
		{"status"},
		{"rev-parse"},
		{"rev-parse", "--show-toplevel", "extra"},
		{"rev-parse", "--git-dir"},
		{"-C", "/x", "rev-parse", "--show-toplevel"},
	} {
		if stdout, stderr, code := run(t, f, dir, env, args...); code != ExitMisuse || stdout != "" || !strings.HasPrefix(stderr, "git mock:") {
			t.Errorf("%q: %q, %q, %d; want exit %d", args, stdout, stderr, code, ExitMisuse)
		}
	}

	// An invalid FAKE_GIT_EXIT.
	env = append(f.Env([]string{"PATH=/usr/bin:/bin"}), EnvExit+"=x1")
	if _, stderr, code := run(t, f, dir, env, "rev-parse", "--show-toplevel"); code != ExitMisuse || !strings.HasPrefix(stderr, "git mock:") {
		t.Errorf("invalid FAKE_GIT_EXIT: %q, %d", stderr, code)
	}

	// Refused runs are recorded too.
	if got := len(f.Calls()); got != 8 {
		t.Errorf("%d calls recorded, want 8", got)
	}
}

func TestResolve(t *testing.T) {
	f := New(t)
	if got, ok := Resolve(f.BinDir() + ":/usr/bin:/bin"); !ok || got != f.Path() {
		t.Errorf("Resolve = %q, %v; want %q", got, ok, f.Path())
	}
	empty := t.TempDir()
	if got, ok := Resolve(empty); ok {
		t.Errorf("Resolve of an empty directory = %q, want nothing", got)
	}
	// A directory named git is not an executable.
	withDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(withDir, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := Resolve(withDir); ok {
		t.Errorf("Resolve found the directory %q", got)
	}
}
