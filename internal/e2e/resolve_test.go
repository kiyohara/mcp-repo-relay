package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
)

// The tests of this file resolve names in folders below t.TempDir() only,
// with dirs of their own in place of procenv.CompleteDirs(): on the Mac
// those folders hold the real op and docker. Nothing is run.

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
	first := filepath.Join(root, "first")
	added := filepath.Join(root, "added")
	inAdded := executable(t, added, "op")

	// Found in a completed folder, as the relay would complete PATH.
	got, err := resolveTool("op", []string{"PATH=relative:" + first}, []string{added})
	if err != nil || got != inAdded {
		t.Errorf("resolveTool = %q, %v; want %q", got, err, inAdded)
	}
	// The folder of PATH comes first.
	inFirst := executable(t, first, "op")
	if got, _ := resolveTool("op", []string{"PATH=" + first}, []string{added}); got != inFirst {
		t.Errorf("resolveTool = %q, want %q", got, inFirst)
	}
	if _, err := resolveTool("docker", []string{"PATH=" + first}, []string{added}); !errors.Is(err, errNotResolved) {
		t.Errorf("resolveTool(docker) = %v, want errNotResolved", err)
	}
}

// TestCheckApproved: the name must resolve to the same file as the approved
// path (a link to it is the same file); another file stops the run (§3.2).
func TestCheckApproved(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	op := executable(t, bin, "op")
	env := []string{"PATH=" + bin}
	var dirs []string

	if got, err := checkApproved("op", op, env, dirs); err != nil || got != op {
		t.Errorf("checkApproved(same) = %q, %v", got, err)
	}
	link := filepath.Join(root, "approved-link")
	if err := os.Symlink(op, link); err != nil {
		t.Fatal(err)
	}
	if _, err := checkApproved("op", link, env, dirs); err != nil {
		t.Errorf("checkApproved(link to it) = %v", err)
	}
	other := executable(t, filepath.Join(root, "other"), "op")
	if _, err := checkApproved("op", other, env, dirs); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(other file) = %v, want errNotApproved", err)
	}
	// Approved, but PATH now finds another one first.
	shadow := filepath.Join(root, "shadow")
	executable(t, shadow, "op")
	if _, err := checkApproved("op", op, []string{"PATH=" + shadow + ":" + bin}, dirs); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(shadowed) = %v, want errNotApproved", err)
	}
	if _, err := checkApproved("op", "bin/op", env, dirs); !errors.Is(err, errNotApproved) {
		t.Errorf("checkApproved(relative) = %v, want errNotApproved", err)
	}
	if _, err := checkApproved("op", op, []string{"PATH=" + filepath.Join(root, "none")}, dirs); !errors.Is(err, errNotResolved) {
		t.Errorf("checkApproved(not found) = %v, want errNotResolved", err)
	}
}

// TestResolveExported: the exported functions find a name in the first
// entry of PATH, a folder below t.TempDir(), before the folders that they
// add (procenv.CompleteDirs, which are not looked at when the first entry
// has the name).
func TestResolveExported(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	op := executable(t, bin, "op")
	env := []string{"PATH=" + bin}
	if got, err := ResolveTool("op", env); err != nil || got != op {
		t.Errorf("ResolveTool = %q, %v; want %q", got, err, op)
	}
	if got, err := CheckApproved("op", op, env); err != nil || got != op {
		t.Errorf("CheckApproved = %q, %v; want %q", got, err, op)
	}
	completed, _ := procenv.CleanPath(procenv.CompletePath(env, procenv.CompleteDirs()))
	if path, _ := procenv.Get(completed, "PATH"); !slices.Equal(filepath.SplitList(path)[1:], procenv.CompleteDirs()) {
		t.Errorf("completed PATH = %q, want the folders of the relay after the first entry", path)
	}
}
