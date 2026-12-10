package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// testRef is a reference of the right form, made up for the tests.
const testRef = "op://E2E Test Vault/Made Up Item/credential"

// writeRef writes content to a new file of mode perm below dir.
func writeRef(t *testing.T, dir, content string, perm os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, "ref.txt")
	if err := os.WriteFile(p, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, perm); err != nil {
		t.Fatal(err)
	}
	return p
}

// requireRefStep checks that err is a RefFileError of step, and that its
// text shows neither the reference nor the path.
func requireRefStep(t *testing.T, err error, step, path string) {
	t.Helper()
	var re *RefFileError
	if !errors.As(err, &re) || re.Step != step {
		t.Fatalf("error = %v, want the step %q", err, step)
	}
	msg := err.Error()
	if msg != "the reference file is not usable: "+step {
		t.Errorf("error text = %q", msg)
	}
	for _, s := range []string{"op://", "Vault", path, filepath.Base(path)} {
		if s != "" && strings.Contains(msg, s) {
			t.Errorf("error text %q shows %q", msg, s)
		}
	}
}

func TestReadRefFile(t *testing.T) {
	worktree := t.TempDir()
	outside := t.TempDir()

	t.Run("ok", func(t *testing.T) {
		for _, content := range []string{testRef, testRef + "\n", `op://v/i"q/f\b`} {
			p := writeRef(t, t.TempDir(), content, 0o600)
			got, err := ReadRefFile(p, worktree)
			if err != nil || got != strings.TrimSuffix(content, "\n") {
				t.Errorf("ReadRefFile(%q) = %q, %v", content, got, err)
			}
		}
		p := writeRef(t, t.TempDir(), testRef, 0o400)
		if _, err := ReadRefFile(p, worktree); err != nil {
			t.Errorf("mode 0400: %v", err)
		}
	})
	t.Run("symbolic link", func(t *testing.T) {
		target := writeRef(t, outside, testRef, 0o600)
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		_, err := ReadRefFile(link, worktree)
		requireRefStep(t, err, "open", link)
	})
	t.Run("missing", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "missing")
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "open", p)
	})
	t.Run("directory", func(t *testing.T) {
		p := t.TempDir()
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "not-regular", p)
	})
	t.Run("fifo", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "fifo")
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "not-regular", p)
	})
	t.Run("mode", func(t *testing.T) {
		for _, perm := range []os.FileMode{0o640, 0o604, 0o644} {
			p := writeRef(t, t.TempDir(), testRef, perm)
			_, err := ReadRefFile(p, worktree)
			requireRefStep(t, err, "mode", p)
		}
	})
	t.Run("owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a file to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		p := writeRef(t, t.TempDir(), testRef, 0o600)
		if err := os.Chown(p, 12345, -1); err != nil {
			t.Fatal(err)
		}
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "owner", p)
	})
	t.Run("inside the worktree", func(t *testing.T) {
		sub := filepath.Join(worktree, "sub")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		p := writeRef(t, sub, testRef, 0o600)
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "inside-worktree", p)

		// Through a link to the worktree from outside.
		link := filepath.Join(outside, "into-worktree")
		if err := os.Symlink(sub, link); err != nil {
			t.Fatal(err)
		}
		lp := filepath.Join(link, "ref.txt")
		_, err = ReadRefFile(lp, worktree)
		requireRefStep(t, err, "inside-worktree", lp)
	})
	t.Run("not one line", func(t *testing.T) {
		p := writeRef(t, t.TempDir(), testRef+"\n"+testRef+"\n", 0o600)
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "not-one-line", p)
	})
	t.Run("form", func(t *testing.T) {
		for _, content := range []string{"", "\n", "op://only/two", "op://a//c", "https://example.com/a/b/c", "op://a/b/c\t", "op://a/b/c\r\n"} {
			p := writeRef(t, t.TempDir(), content, 0o600)
			_, err := ReadRefFile(p, worktree)
			requireRefStep(t, err, "form", p)
		}
	})
	t.Run("too large", func(t *testing.T) {
		p := writeRef(t, t.TempDir(), "op://a/b/"+strings.Repeat("c", maxRefFileBytes), 0o600)
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "read", p)
	})
}

func TestCheckOutside(t *testing.T) {
	root := t.TempDir()
	sibling := root + "-x"
	if err := os.MkdirAll(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sibling) })
	inside := filepath.Join(root, "a")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutside(sibling, root); err != nil {
		t.Errorf("a sibling with the root as a prefix of its name: %v", err)
	}
	for _, p := range []string{root, inside, filepath.Join(root, "a", "..", "a")} {
		if err := CheckOutside(p, root); err == nil {
			t.Errorf("CheckOutside(%q) succeeded", p)
		}
	}
	if err := CheckOutside(filepath.Join(root, "missing"), root); err == nil {
		t.Error("a path that cannot be resolved passed")
	}
}
