package e2e

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
)

var (
	// errNotResolved: the name is not found in the PATH that the relay and
	// the hub would use.
	errNotResolved = errors.New("the executable is not found in the PATH that the relay would use")
	// errNotApproved: the name resolves to another file than the one the
	// user approved in this run.
	errNotApproved = errors.New("the executable resolves to another file than the one approved in this run")
	// errTestDouble: the name resolves to a file inside the working tree
	// (where the test doubles of this repository are), or to one of the two
	// test doubles that this package knows.
	errTestDouble = errors.New("the executable is inside the working tree, or is a test double of this repository; the E2E does not run it")
)

// The test doubles of this repository that run as op and docker, relative to
// the root of the working tree. A test checks that they are where
// internal/testutil/opmock and internal/testutil/fakedocker keep them.
const (
	opMockRel     = "internal/testutil/opmock/testdata/bin/op"
	fakeDockerRel = "internal/testutil/fakedocker/testdata/bin/docker"
)

// ResolveTool returns the absolute path of the executable name (op or
// docker) in the PATH of env, completed and cleaned the way the relay does
// it at its entry: procenv.CompletePath with procenv.CompleteDirs, then
// procenv.CleanPath (docs/dev/design/m4-github-e2e/ §3.2). It runs nothing.
// env is the environment that the harness gives the relay (§3.4).
//
// It fails when the path, with its symbolic links resolved, is inside
// worktree (by the identity of the folders, as CheckOutside), or is the
// same file (os.SameFile) as one of the two test doubles of the working
// tree. That keeps a PATH left from a test from sending the E2E to the op
// mock or the fake docker of this working tree. A copy of them elsewhere,
// and the test doubles of another checkout, are not told apart from any
// other file: what the path is (the 1Password CLI, a wrapper, a copy of a
// mock) is not checked here. The user looks at it and approves it (§3.2).
func ResolveTool(name string, env []string, worktree string) (string, error) {
	return resolveTool(name, env, procenv.CompleteDirs(), worktree)
}

func resolveTool(name string, env, dirs []string, worktree string) (string, error) {
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, dirs))
	p, err := procenv.LookPath(name, clean)
	if err != nil {
		return "", errNotResolved
	}
	if err := checkNotTestDouble(p, worktree); err != nil {
		return "", err
	}
	return p, nil
}

// checkNotTestDouble fails when p is inside worktree or is one of the test
// doubles of worktree. A worktree that cannot be read fails too.
func checkNotTestDouble(p, worktree string) error {
	target, err := filepath.EvalSymlinks(p)
	if err != nil {
		return errTestDouble
	}
	if err := checkOutsideResolved(target, worktree); err != nil {
		return errTestDouble
	}
	for _, rel := range []string{opMockRel, fakeDockerRel} {
		if sameFile(p, filepath.Join(worktree, filepath.FromSlash(rel))) {
			return errTestDouble
		}
	}
	return nil
}

// CheckApproved resolves name again, as ResolveTool does (the checks of the
// test doubles included), and fails unless it is the same file (os.SameFile,
// through symbolic links) as approved, the absolute path that the user
// approved in this run (§3.2). It runs nothing. It returns the path it
// resolved.
//
// What it guarantees ends there: at the moment of the check, the name
// resolved to the file that the user approved in this run. It does not tell
// what the file is.
func CheckApproved(name, approved string, env []string, worktree string) (string, error) {
	return checkApproved(name, approved, env, procenv.CompleteDirs(), worktree)
}

func checkApproved(name, approved string, env, dirs []string, worktree string) (string, error) {
	p, err := resolveTool(name, env, dirs, worktree)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(approved) || !sameFile(p, approved) {
		return "", errNotApproved
	}
	return p, nil
}

// sameFile reports whether a and b name the same file, following symbolic
// links.
func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}
