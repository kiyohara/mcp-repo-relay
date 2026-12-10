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
)

// ResolveTool returns the absolute path of the executable name (op or
// docker) in the PATH of env, completed and cleaned the way the relay does
// it at its entry: procenv.CompletePath with procenv.CompleteDirs, then
// procenv.CleanPath (docs/design/m4-github-e2e.md §3.2). It runs nothing.
// env is the environment that the harness gives the relay (§3.4).
//
// What the path is (the 1Password CLI, a wrapper, another mock) is not told
// here: the user looks at it and approves it (§3.2).
func ResolveTool(name string, env []string) (string, error) {
	return resolveTool(name, env, procenv.CompleteDirs())
}

func resolveTool(name string, env, dirs []string) (string, error) {
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, dirs))
	p, err := procenv.LookPath(name, clean)
	if err != nil {
		return "", errNotResolved
	}
	return p, nil
}

// CheckApproved resolves name again, as ResolveTool does, and fails unless
// it is the same file (os.SameFile, through symbolic links) as approved, the
// absolute path that the user approved in this run (§3.2). It runs nothing.
// It returns the path it resolved.
//
// What it guarantees ends there: the run uses the file that the user
// approved in this run. It does not tell what the file is.
func CheckApproved(name, approved string, env []string) (string, error) {
	return checkApproved(name, approved, env, procenv.CompleteDirs())
}

func checkApproved(name, approved string, env, dirs []string) (string, error) {
	p, err := resolveTool(name, env, dirs)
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
