package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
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
	// A failure prints neither the text of the error nor the input: they
	// may hold the reference or the path (B-4). It names the step only.
	if got := refStep(err); got != strconv.Quote(step) {
		t.Fatalf("error step = %s, want the step %q", got, step)
	}
	msg := err.Error()
	if msg != "the reference file is not usable: "+step {
		t.Error("the error text is not the fixed text of its step")
	}
	for i, s := range []string{"op://", "Vault", path, filepath.Base(path)} {
		if s != "" && strings.Contains(msg, s) {
			t.Errorf("the error text shows forbidden string %d", i)
		}
	}
}

// refStep returns what a test may print of err: its step when it is a
// RefFileError, "none" for nil, and "other" for any other error.
func refStep(err error) string {
	var re *RefFileError
	switch {
	case err == nil:
		return "none"
	case errors.As(err, &re):
		return strconv.Quote(re.Step)
	default:
		return "other"
	}
}

func TestReadRefFile(t *testing.T) {
	worktree := t.TempDir()
	outside := t.TempDir()

	t.Run("ok", func(t *testing.T) {
		for i, content := range []string{testRef, testRef + "\n", `op://v/i"q/f\b`} {
			p := writeRef(t, t.TempDir(), content, 0o600)
			got, err := ReadRefFile(p, worktree)
			if err != nil || got != strings.TrimSuffix(content, "\n") {
				t.Errorf("ReadRefFile of content %d: not read back as it was (error step %s)", i, refStep(err))
			}
		}
		p := writeRef(t, t.TempDir(), testRef, 0o400)
		if _, err := ReadRefFile(p, worktree); err != nil {
			t.Errorf("mode 0400: error step %s", refStep(err))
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
		for _, perm := range []os.FileMode{0o640, 0o604, 0o644, 0o700, 0o500, 0o640 | os.ModeSetuid} {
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
	t.Run("link and dot-dot", func(t *testing.T) {
		// outside/l -> worktree/deep/inner; outside/l/../ref.txt opens
		// worktree/deep/ref.txt, as realpath(3) resolves it. A decoy at
		// outside/ref.txt is what a lexical clean would look at (A-8).
		dir := t.TempDir()
		inner := filepath.Join(worktree, "deep", "inner")
		if err := os.MkdirAll(inner, 0o700); err != nil {
			t.Fatal(err)
		}
		writeRef(t, filepath.Join(worktree, "deep"), testRef, 0o600)
		writeRef(t, dir, testRef, 0o600)
		if err := os.Symlink(inner, filepath.Join(dir, "l")); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "l") + string(filepath.Separator) + ".." + string(filepath.Separator) + "ref.txt"
		_, err := ReadRefFile(p, worktree)
		requireRefStep(t, err, "inside-worktree", p)

		// The same with a relative path, from the folder of the link.
		t.Chdir(dir)
		_, err = ReadRefFile("l/../ref.txt", worktree)
		requireRefStep(t, err, "inside-worktree", "l/../ref.txt")
	})
	t.Run("worktree under another case", func(t *testing.T) {
		upper := strings.ToUpper(worktree)
		a, errA := os.Stat(upper)
		b, errB := os.Stat(worktree)
		if upper == worktree || errA != nil || errB != nil || !os.SameFile(a, b) {
			t.Skip("the file system tells the cases apart")
		}
		sub := filepath.Join(worktree, "case")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		p := writeRef(t, sub, testRef, 0o600)
		_, err := ReadRefFile(strings.ToUpper(p[:len(worktree)])+p[len(worktree):], worktree)
		requireRefStep(t, err, "inside-worktree", p)
		_, err = ReadRefFile(p, upper)
		requireRefStep(t, err, "inside-worktree", p)
	})
	t.Run("resolved path names another file", func(t *testing.T) {
		// The name resolves, outside the worktree, to a file that is not
		// the one opened (as when a name changes between the open and the
		// resolution): the ancestor check passes, and only the check on the
		// open file refuses it (A-8).
		opened := writeRef(t, t.TempDir(), testRef, 0o600)
		decoy := writeRef(t, t.TempDir(), testRef, 0o600)
		t.Cleanup(func() { resolveRefPath = resolvePath })
		resolveRefPath = func(string) (string, error) { return decoy, nil }
		if err := CheckOutside(decoy, worktree); err != nil {
			t.Fatalf("the decoy is not outside the worktree: %v", err)
		}
		_, err := ReadRefFile(opened, worktree)
		requireRefStep(t, err, "resolve", opened)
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
		t.Errorf("a sibling with the root as a prefix of its name: error step %s", refStep(err))
	}
	for _, p := range []string{root, inside, filepath.Join(root, "a", "..", "a")} {
		if err := CheckOutside(p, root); err == nil {
			t.Errorf("CheckOutside(%q) succeeded", p)
		}
	}
	// A link from outside into the root, followed by "..": realpath(3)
	// goes to the parent of the link's target, inside the root.
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(inside, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(inside, "b"), filepath.Join(out, "l")); err != nil {
		t.Fatal(err)
	}
	if err := CheckOutside(filepath.Join(out, "l")+string(filepath.Separator)+"..", root); err == nil {
		t.Error("CheckOutside(link/..) into the root succeeded")
	}
	if err := CheckOutside(filepath.Join(root, "missing"), root); err == nil {
		t.Error("a path that cannot be resolved passed")
	}
}
