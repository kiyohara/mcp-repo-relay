package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// The tests of this file resolve names in folders below t.TempDir() only,
// with dirs of their own in place of procenv.CompleteDirs(): on the Mac
// those folders hold the real op and docker. Nothing is run. The worktree
// that they pass is a folder below t.TempDir() too, except where a test
// says otherwise.

func executable(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 97\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolveTool(t *testing.T) {
	root := t.TempDir()
	wt := t.TempDir()
	first := filepath.Join(root, "first")
	added := filepath.Join(root, "added")
	inAdded := executable(t, added, "op")

	// Found in a completed folder, as the relay would complete PATH.
	got, err := resolveTool("op", []string{"PATH=relative:" + first}, []string{added}, wt)
	if err != nil || got != inAdded {
		t.Errorf("resolveTool = %q, %v; want %q", got, err, inAdded)
	}
	// The folder of PATH comes first.
	inFirst := executable(t, first, "op")
	if got, _ := resolveTool("op", []string{"PATH=" + first}, []string{added}, wt); got != inFirst {
		t.Errorf("resolveTool = %q, want %q", got, inFirst)
	}
	if _, err := resolveTool("docker", []string{"PATH=" + first}, []string{added}, wt); !errors.Is(err, errNotResolved) {
		t.Errorf("resolveTool(docker) = %v, want errNotResolved", err)
	}
}

// TestResolveRefusesTestDoubles: a name that resolves into the worktree
// (directly, or through a link from outside), or to a file that is one of
// the test doubles of the worktree (a hard link elsewhere), is refused
// (B-6).
func TestResolveRefusesTestDoubles(t *testing.T) {
	wt := t.TempDir()
	outside := t.TempDir()
	mock := executable(t, filepath.Join(wt, filepath.FromSlash(filepath.Dir(opMockRel))), "op")
	docker := executable(t, filepath.Join(wt, filepath.FromSlash(filepath.Dir(fakeDockerRel))), "docker")
	var dirs []string

	if _, err := resolveTool("op", []string{"PATH=" + filepath.Dir(mock)}, dirs, wt); !errors.Is(err, errTestDouble) {
		t.Errorf("the mock in the worktree = %v, want errTestDouble", err)
	}
	other := executable(t, filepath.Join(wt, "tools"), "op")
	if _, err := resolveTool("op", []string{"PATH=" + filepath.Dir(other)}, dirs, wt); !errors.Is(err, errTestDouble) {
		t.Errorf("another file in the worktree = %v, want errTestDouble", err)
	}
	linkDir := filepath.Join(outside, "links")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(docker, filepath.Join(linkDir, "docker")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTool("docker", []string{"PATH=" + linkDir}, dirs, wt); !errors.Is(err, errTestDouble) {
		t.Errorf("a link to the fake docker = %v, want errTestDouble", err)
	}
	hard := filepath.Join(outside, "hard")
	if err := os.MkdirAll(hard, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(mock, filepath.Join(hard, "op")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveTool("op", []string{"PATH=" + hard}, dirs, wt); !errors.Is(err, errTestDouble) {
		t.Errorf("a hard link of the mock = %v, want errTestDouble", err)
	}
	if _, err := checkApproved("op", filepath.Join(hard, "op"), []string{"PATH=" + hard}, dirs, wt); !errors.Is(err, errTestDouble) {
		t.Errorf("checkApproved of the mock = %v, want errTestDouble", err)
	}
	// A copy outside the worktree is not told apart: the user approves it.
	elsewhere := executable(t, filepath.Join(outside, "copy"), "op")
	if got, err := resolveTool("op", []string{"PATH=" + filepath.Dir(elsewhere)}, dirs, wt); err != nil || got != elsewhere {
		t.Errorf("a file outside = %q, %v", got, err)
	}
	if _, err := resolveTool("op", []string{"PATH=" + filepath.Dir(elsewhere)}, dirs, filepath.Join(outside, "missing")); !errors.Is(err, errTestDouble) {
		t.Errorf("a worktree that cannot be read = %v, want errTestDouble", err)
	}
}

// TestTestDoubleLocations: the constants of resolve.go name the op mock and
// the fake docker of this repository, where opmock and fakedocker keep them.
// The tests run with the package folder as the working directory, two
// levels below the root. The fake docker is looked up by path only
// (fakedocker.Resolve, which runs nothing): fakedocker.New needs the hook of
// RunIfChild in TestMain, which would let this test binary act as docker.
// What this shows is that an executable docker is at fakeDockerRel, in the
// folder of the fakedocker package; it does not compare with the unexported
// path that fakedocker itself uses.
func TestTestDoubleLocations(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if !sameFile(filepath.Join(root, filepath.FromSlash(opMockRel)), opmock.New(t).Path()) {
		t.Error("opMockRel is not the op mock of opmock")
	}
	dockerPath := filepath.Join(root, filepath.FromSlash(fakeDockerRel))
	if got, ok := fakedocker.Resolve(filepath.Dir(dockerPath)); !ok || got != dockerPath {
		t.Error("fakeDockerRel is not an executable docker")
	}
	if !strings.HasPrefix(fakeDockerRel, "internal/testutil/fakedocker/") {
		t.Error("fakeDockerRel is not in the folder of fakedocker")
	}
	if _, err := resolveTool("op", []string{"PATH=" + opmock.New(t).BinDir()}, nil, root); !errors.Is(err, errTestDouble) {
		t.Errorf("the op mock of this repository = %v, want errTestDouble", err)
	}
}

// TestCheckApproved: the name must resolve to the same file as the approved
// path (a link to it is the same file); another file stops the run (§3.2).
func TestCheckApproved(t *testing.T) {
	root := t.TempDir()
	wt := t.TempDir()
	bin := filepath.Join(root, "bin")
	op := executable(t, bin, "op")
	env := []string{"PATH=" + bin}
	var dirs []string

	if got, err := checkApproved("op", op, env, dirs, wt); err != nil || got != op {
		t.Errorf("checkApproved(same) = %q, %v", got, err)
	}
	link := filepath.Join(root, "approved-link")
	if err := os.Symlink(op, link); err != nil {
		t.Fatal(err)
	}
	if _, err := checkApproved("op", link, env, dirs, wt); err != nil {
		t.Errorf("checkApproved(link to it) = %v", err)
	}
	other := executable(t, filepath.Join(root, "other"), "op")
	if _, err := checkApproved("op", other, env, dirs, wt); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(other file) = %v, want errNotApproved", err)
	}
	// Approved, but PATH now finds another one first.
	shadow := filepath.Join(root, "shadow")
	executable(t, shadow, "op")
	if _, err := checkApproved("op", op, []string{"PATH=" + shadow + ":" + bin}, dirs, wt); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(shadowed) = %v, want errNotApproved", err)
	}
	if _, err := checkApproved("op", "bin/op", env, dirs, wt); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(relative) = %v, want errNotApproved", err)
	}
	if _, err := checkApproved("op", op, []string{"PATH=" + filepath.Join(root, "none")}, dirs, wt); !errors.Is(err, errNotResolved) {
		t.Errorf("checkApproved(not found) = %v, want errNotResolved", err)
	}
}

// TestResolveExported: the exported functions find a name in the first
// entry of PATH, a folder below t.TempDir(), before the folders that they
// add (procenv.CompleteDirs, which are not looked at when the first entry
// has the name).
func TestResolveExported(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	wt := t.TempDir()
	op := executable(t, bin, "op")
	env := []string{"PATH=" + bin}
	if got, err := ResolveTool("op", env, wt); err != nil || got != op {
		t.Errorf("ResolveTool = %q, %v; want %q", got, err, op)
	}
	if got, err := CheckApproved("op", op, env, wt); err != nil || got != op {
		t.Errorf("CheckApproved = %q, %v; want %q", got, err, op)
	}
	completed, _ := procenv.CleanPath(procenv.CompletePath(env, procenv.CompleteDirs()))
	if path, _ := procenv.Get(completed, "PATH"); !slices.Equal(filepath.SplitList(path)[1:], procenv.CompleteDirs()) {
		t.Errorf("completed PATH = %q, want the folders of the relay after the first entry", path)
	}
}
