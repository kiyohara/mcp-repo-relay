package ops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// The tests of init change the seams of init.go (package variables), so none
// of them runs in parallel.

// initFixture is a repo root that the fake git finds; env has the fake first
// in PATH (checked).
type initFixture struct {
	root string
	git  *fakegit.Fake
	env  []string
}

func newInitFixture(t *testing.T) *initFixture {
	t.Helper()
	f := &initFixture{root: repoRoot(t), git: fakegit.New(t)}
	f.git.SetToplevel(f.root)
	f.env = f.git.Env(baseEnv(t.TempDir()))
	f.git.RequireFirstInPath(t, pathOf(f.env))
	return f
}

func (f *initFixture) run(t *testing.T, name string) (string, string, int) {
	t.Helper()
	var o output
	code := Init(context.Background(), o.options(f.env, f.root), InitRequest{Preset: name})
	return o.stdout.String(), o.stderr.String(), code
}

// folder is the folder of the templates, and final the template of github.
func (f *initFixture) folder() string { return filepath.Join(f.root, ".config", "mcp-repo-relay") }
func (f *initFixture) final() string  { return filepath.Join(f.folder(), "github.toml.example") }

// mkdirs creates the folder of the templates.
func (f *initFixture) mkdirs(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(f.folder(), 0o755); err != nil {
		t.Fatal(err)
	}
}

// requireRevParseOnly fails unless git ran n times, each time as git
// rev-parse --show-toplevel: init runs nothing else (memo §2.1). The fake
// would exit 64 for anything else, but the calls are looked at too.
func (f *initFixture) requireRevParseOnly(t *testing.T, n int) {
	t.Helper()
	calls := f.git.Calls()
	if len(calls) != n {
		t.Errorf("git ran %d times, want %d: %v", len(calls), n, calls)
	}
	for _, c := range calls {
		if !slices.Equal(c.Args, []string{"rev-parse", "--show-toplevel"}) {
			t.Errorf("git ran with %q", c.Args)
		}
	}
}

// githubExample is the template of the preset github.
func githubExample(t *testing.T) []byte {
	t.Helper()
	data, ok := preset.Example("github")
	if !ok {
		t.Fatal("no preset github")
	}
	return data
}

// entries returns the names in dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

// requireOnlyFinal fails unless the folder of the templates holds the
// template of github, with its content, and nothing else (no temporary
// file).
func (f *initFixture) requireOnlyFinal(t *testing.T) {
	t.Helper()
	if got := entries(t, f.folder()); !slices.Equal(got, []string{"github.toml.example"}) {
		t.Errorf("the folder holds %q, want the template only", got)
	}
	info, err := os.Lstat(f.final())
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("the template is not a regular file: %v, %v", info, err)
	}
	data, err := os.ReadFile(f.final())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, githubExample(t)) {
		t.Error("the template does not have the content of the preset")
	}
}

// requireNoFinal fails unless the folder of the templates is empty: no file
// under the final name, and no temporary file.
func (f *initFixture) requireNoFinal(t *testing.T) {
	t.Helper()
	if got := entries(t, f.folder()); len(got) != 0 {
		t.Errorf("the folder holds %q, want nothing", got)
	}
}

// setSeam sets *p to v until the test ends.
func setSeam[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// requireNoValue fails when out holds a value of the template or the text of
// an error (memo §8): the reference, the image, the allowlist, the marker.
func requireNoValue(t *testing.T, what, out string) {
	t.Helper()
	for _, v := range []string{"<VAULT>", "sha256:", "list_pull_requests", "Bearer", marker} {
		if strings.Contains(out, v) {
			t.Errorf("%s holds %q:\n%s", what, v, out)
		}
	}
}

// TestRootOpenFollowsLinks pins what init relies on (and why it does not open
// the final name through an os.Root): with the toolchain of go.mod, a Root
// follows a symbolic link at the last element that stays inside it, even when
// the caller passes O_NOFOLLOW (os/root_unix.go adds O_NOFOLLOW itself, and on
// ELOOP reads the link and follows it). An open by path with O_NOFOLLOW, as
// init does, is refused by the kernel. If a Go release changes the first, this
// test fails, and init may open the final name through the Root instead.
func TestRootOpenFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "target"), []byte("x"))
	symlink(t, "target", filepath.Join(dir, "link"))
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	target, err := os.Stat(filepath.Join(dir, "target"))
	if err != nil {
		t.Fatal(err)
	}

	f, err := r.OpenFile("link", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("Root.OpenFile with O_NOFOLLOW refused the link (%v): init could open the final name through the Root", err)
	}
	info, err := f.Stat()
	_ = f.Close()
	if err != nil || !os.SameFile(info, target) {
		t.Errorf("Root.OpenFile with O_NOFOLLOW opened something else than the target: %v", err)
	}

	f, err = os.OpenFile(filepath.Join(dir, "link"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err == nil {
		_ = f.Close()
		t.Fatal("an open by path with O_NOFOLLOW followed the link")
	}
	if !errors.Is(err, syscall.ELOOP) {
		t.Errorf("an open by path with O_NOFOLLOW of a link = %v, want ELOOP", err)
	}
}

// TestReadmeSections: README.md has the sections that the messages of init and
// doctor name (the messages are pinned in TestInitWrites and in the tests of
// doctor). The path is from the folder of this package, the working directory
// of go test and of scripts/test-darwin.sh.
func TestReadmeSections(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	have := strings.Split(string(data), "\n")
	for _, section := range []string{"Set up GitHub", "Set up the MCP host", "Security"} {
		if !slices.Contains(have, "## "+section) {
			t.Errorf("README.md has no section %q, which a message names", section)
		}
	}
}

// TestInitWrites: init writes the template into the folders it creates, and
// tells the next steps (the .gitignore line is fixed text: git runs for the
// repo root only); a second run finds the same file and changes nothing.
func TestInitWrites(t *testing.T) {
	f := newInitFixture(t)
	out, errOut, code := f.run(t, "github")
	if code != ExitOK || errOut != "" {
		t.Fatalf("init = %d, stderr %q", code, errOut)
	}
	f.requireOnlyFinal(t)
	rel := filepath.Join(".config", "mcp-repo-relay", "github.toml")
	want := `wrote "` + f.final() + `"` + "\n" +
		"next steps:\n" +
		`  1. copy it to "` + filepath.Join(f.folder(), "github.toml") + `", and there replace the op:// placeholder with the reference to your token (see the README, section "Set up GitHub")` + "\n" +
		"  2. add " + rel + " to .gitignore (to see whether it is ignored already, run git check-ignore -v " + rel + " in the root of the repository)\n" +
		`  3. for the settings of the MCP host, see the README (section "Set up the MCP host")` + "\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	requireNoValue(t, "stdout", out)
	// The mode of a file to commit: 0644, less what the umask takes away. The
	// reference is a file created asking for 0644 under the same umask.
	reference := filepath.Join(t.TempDir(), "reference")
	rf, err := os.OpenFile(reference, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := rf.Close(); err != nil {
		t.Fatal(err)
	}
	refInfo, err := os.Stat(reference)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(f.final()); err != nil || info.Mode().Perm() != refInfo.Mode().Perm() {
		t.Errorf("the mode of the template = %v, %v; want %v (0644 under the umask)", info, err, refInfo.Mode().Perm())
	}
	for _, dir := range []string{filepath.Join(f.root, ".config"), f.folder()} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0o700 != 0o700 {
			t.Errorf("the folder %s = %v, %v", dir, info, err)
		}
	}
	f.requireRevParseOnly(t, 1)

	before := snapshot(t, f.root)
	out, errOut, code = f.run(t, "github")
	if code != ExitOK || errOut != "" {
		t.Fatalf("init again = %d, stderr %q", code, errOut)
	}
	if !strings.HasPrefix(out, `"`+f.final()+`" is already present, with the content of the preset github`+"\n"+"next steps:\n") {
		t.Errorf("stdout = %q, want already present and the next steps", out)
	}
	requireSameTree(t, before, snapshot(t, f.root))
	f.requireRevParseOnly(t, 2)
}

// TestInitRefuses: init changes nothing, and ends with 1, when the final name
// holds another content or what is not a regular file (a symbolic link, also
// to the same content), or when a folder on the way is a symbolic link or not
// a folder.
func TestInitRefuses(t *testing.T) {
	for _, tt := range []struct {
		name    string
		prepare func(t *testing.T, f *initFixture)
		problem string
	}{
		{
			name: "other content",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				writeFile(t, f.final(), append(githubExample(t), '\n'))
			},
			problem: "holds another content",
		},
		{
			name: "shorter content",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				data := githubExample(t)
				writeFile(t, f.final(), data[:len(data)-1])
			},
			problem: "holds another content",
		},
		{
			name: "link to the same content",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				writeFile(t, filepath.Join(f.folder(), "same"), githubExample(t))
				symlink(t, "same", f.final())
			},
			problem: "is a symbolic link",
		},
		{
			name: "link to nothing",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				symlink(t, "missing", f.final())
			},
			problem: "is a symbolic link",
		},
		{
			name: "folder",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				if err := os.Mkdir(f.final(), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			problem: "is not a regular file",
		},
		{
			name: "fifo",
			prepare: func(t *testing.T, f *initFixture) {
				f.mkdirs(t)
				if err := syscall.Mkfifo(f.final(), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			problem: "is not a regular file",
		},
		{
			name: ".config is a link",
			prepare: func(t *testing.T, f *initFixture) {
				if err := os.MkdirAll(filepath.Join(f.root, "other", "mcp-repo-relay"), 0o755); err != nil {
					t.Fatal(err)
				}
				symlink(t, "other", filepath.Join(f.root, ".config"))
			},
			problem: "is a symbolic link",
		},
		{
			name: "mcp-repo-relay is a link",
			prepare: func(t *testing.T, f *initFixture) {
				if err := os.MkdirAll(filepath.Join(f.root, ".config", "other"), 0o755); err != nil {
					t.Fatal(err)
				}
				symlink(t, "other", f.folder())
			},
			problem: "is a symbolic link",
		},
		{
			name: ".config is a file",
			prepare: func(t *testing.T, f *initFixture) {
				writeFile(t, filepath.Join(f.root, ".config"), []byte("x"))
			},
			problem: "is not a folder",
		},
		{
			name: "mcp-repo-relay is a file",
			prepare: func(t *testing.T, f *initFixture) {
				if err := os.Mkdir(filepath.Join(f.root, ".config"), 0o755); err != nil {
					t.Fatal(err)
				}
				writeFile(t, f.folder(), []byte("x"))
			},
			problem: "is not a folder",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newInitFixture(t)
			tt.prepare(t, f)
			before := snapshot(t, f.root)
			out, errOut, code := f.run(t, "github")
			if code != ExitError {
				t.Errorf("init = %d, want %d; stderr %q", code, ExitError, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			if !strings.HasPrefix(errOut, "mcp-repo-relay: init: ") || !strings.Contains(errOut, tt.problem) || strings.Count(errOut, "\n") != 1 {
				t.Errorf("stderr = %q, want one line with %q", errOut, tt.problem)
			}
			// A refusal of a folder says that nothing changed (true here);
			// one of the final name says what to do instead.
			if strings.Contains(tt.problem, "folder") || strings.Contains(tt.name, "is a link") {
				if !strings.HasSuffix(errOut, "; init changed nothing\n") {
					t.Errorf("stderr = %q, want it to say that nothing changed", errOut)
				}
			}
			requireNoValue(t, "stderr", errOut)
			requireSameTree(t, before, snapshot(t, f.root))
			f.requireRevParseOnly(t, 1)
		})
	}
}

// TestInitRefusesAfterCreating: the rule for 1 (memo §2.1): a refusal after
// this run created a folder ends with 2, never says that nothing changed,
// and tells the folders that it created.
func TestInitRefusesAfterCreating(t *testing.T) {
	f := newInitFixture(t)
	// The folders do not exist: init creates both, and the second is swapped
	// for a link before it is opened.
	setSeam(t, &initBeforeOpen, func(rel string) {
		if rel != filepath.Join(".config", "mcp-repo-relay") {
			return
		}
		// Renamed, not removed: a new folder could get the inode of a
		// removed one, and look like it.
		if err := os.Rename(f.folder(), f.folder()+".moved"); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(filepath.Join(f.root, ".config", "other"), 0o755); err != nil {
			t.Error(err)
		}
		symlink(t, "other", f.folder())
	})
	out, errOut, code := f.run(t, "github")
	if code != ExitIncomplete || out != "" {
		t.Errorf("init = %d, stdout %q, stderr %q; want %d", code, out, errOut, ExitIncomplete)
	}
	if strings.Contains(errOut, "changed nothing") {
		t.Errorf("stderr says that nothing changed, after init created folders: %q", errOut)
	}
	for _, dir := range []string{filepath.Join(f.root, ".config"), f.folder()} {
		if !strings.Contains(errOut, `the folder "`+dir+`" was created by init and is left there`) {
			t.Errorf("stderr = %q, does not tell that %s was created", errOut, dir)
		}
	}
	if got := entries(t, filepath.Join(f.root, ".config", "other")); len(got) != 0 {
		t.Errorf("init wrote into the target of the link: %q", got)
	}
}

// TestInitLinkAtFinal: the final name is looked at with Lstat, and opened by
// its path with O_NOFOLLOW: a link put there between the look and the open,
// even one to the very file that the look saw, is refused (1: nothing was
// created), and stays as it is.
func TestInitLinkAtFinal(t *testing.T) {
	f := newInitFixture(t)
	f.mkdirs(t)
	writeFile(t, f.final(), githubExample(t))
	orig := filepath.Join(f.folder(), "orig")
	setSeam(t, &initBeforeFinalOpen, func() {
		if err := os.Rename(f.final(), orig); err != nil {
			t.Error(err)
		}
		symlink(t, "orig", f.final())
	})
	out, errOut, code := f.run(t, "github")
	if code != ExitError || out != "" || !strings.Contains(errOut, "is a symbolic link") {
		t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
	}
	if info, err := os.Lstat(f.final()); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is not left as it was: %v, %v", info, err)
	}
	if got := entries(t, f.folder()); !slices.Equal(got, []string{"github.toml.example", "orig"}) {
		t.Errorf("the folder holds %q", got)
	}
}

// TestInitFIFOAtFinal: a FIFO put at the final name between the look and the
// open is opened without blocking (O_NONBLOCK: no writer will come), seen
// not to be the file that the look saw, and refused (1: nothing was created).
// Without O_NONBLOCK, the open waits for a writer, and the test does not end.
func TestInitFIFOAtFinal(t *testing.T) {
	f := newInitFixture(t)
	f.mkdirs(t)
	writeFile(t, f.final(), githubExample(t))
	setSeam(t, &initBeforeFinalOpen, func() {
		if err := os.Remove(f.final()); err != nil {
			t.Error(err)
		}
		if err := syscall.Mkfifo(f.final(), 0o644); err != nil {
			t.Error(err)
		}
	})
	out, errOut, code := f.run(t, "github")
	if want := `mcp-repo-relay: init: "` + f.final() + `" changed while init looked at it; init does not replace it: run init again` + "\n"; code != ExitError || out != "" || errOut != want {
		t.Errorf("init = %d, stdout %q, stderr %q; want %d, %q", code, out, errOut, ExitError, want)
	}
	if info, err := os.Lstat(f.final()); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Errorf("the FIFO is not left as it was: %v, %v", info, err)
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// TestInitMistakes: an unknown preset (the presets are listed, and git does
// not run), and no repo root, end with 1 and create nothing; 1 stays 1 when
// stderr cannot be written (D87).
func TestInitMistakes(t *testing.T) {
	f := newInitFixture(t)
	before := snapshot(t, f.root)
	// The argument is not repeated (it may be something pasted by mistake).
	out, errOut, code := f.run(t, "github_pat_dummy_pasted")
	if code != ExitError || out != "" || errOut != "mcp-repo-relay: init: unknown preset; the presets are: "+strings.Join(preset.Names(), ", ")+"\n" {
		t.Errorf("init with an unknown preset = %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !strings.Contains(errOut, "github") {
		t.Errorf("stderr %q does not list github", errOut)
	}
	f.requireRevParseOnly(t, 0)

	code = Init(context.Background(), Options{Env: f.env, Dir: f.root, Stdout: failingWriter{}, Stderr: failingWriter{}}, InitRequest{Preset: "nope"})
	if code != ExitError {
		t.Errorf("init nope with failing output = %d, want %d", code, ExitError)
	}

	f.git.SetExit(128, "")
	f.env = f.git.Env(baseEnv(t.TempDir()))
	f.git.RequireFirstInPath(t, pathOf(f.env))
	out, errOut, code = f.run(t, "github")
	if code != ExitError || out != "" || errOut != "mcp-repo-relay: init: the repository root could not be found with git rev-parse --show-toplevel; run inside a git repository\n" {
		t.Errorf("init without a repo = %d, stdout %q, stderr %q", code, out, errOut)
	}
	requireSameTree(t, before, snapshot(t, f.root))
	f.requireRevParseOnly(t, 1)

	// No git in PATH (an empty folder only).
	f.env = withOnlyPath(f.env, t.TempDir())
	out, errOut, code = f.run(t, "github")
	if code != ExitError || out != "" || errOut != "mcp-repo-relay: init: git is not in PATH; install git or fix PATH\n" {
		t.Errorf("init without git = %d, stdout %q, stderr %q", code, out, errOut)
	}
	requireSameTree(t, before, snapshot(t, f.root))
	f.requireRevParseOnly(t, 1)
}

// TestInitPlacedBeforeLink: something put under the final name between the
// first look and the link (another init, or the user) is never replaced: with
// the same content init ends with 0 ("already present"); with another
// content, or a symbolic link (to the same content), with 2, since this run
// had made its temporary file by then (and, here, the folders). What was put
// there stays as it was, and the temporary file is removed.
func TestInitPlacedBeforeLink(t *testing.T) {
	for _, tt := range []struct {
		name    string
		place   func(t *testing.T, f *initFixture)
		code    int
		problem string
	}{
		{
			name:  "same content",
			place: func(t *testing.T, f *initFixture) { writeFile(t, f.final(), githubExample(t)) },
			code:  ExitOK,
		},
		{
			name:    "other content",
			place:   func(t *testing.T, f *initFixture) { writeFile(t, f.final(), []byte("# the user's own\n")) },
			code:    ExitIncomplete,
			problem: "holds another content",
		},
		{
			name: "link to the same content",
			place: func(t *testing.T, f *initFixture) {
				writeFile(t, filepath.Join(f.root, "same"), githubExample(t))
				symlink(t, filepath.Join("..", "..", "same"), f.final())
			},
			code:    ExitIncomplete,
			problem: "is a symbolic link",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newInitFixture(t)
			var placed treeSnapshot
			setSeam(t, &initBeforeLink, func() {
				tt.place(t, f)
				placed = snapshot(t, f.folder())
			})
			out, errOut, code := f.run(t, "github")
			if code != tt.code {
				t.Errorf("init = %d, want %d; stderr %q", code, tt.code, errOut)
			}
			// What was placed is left as it was, and the temporary file is
			// gone: the folder is as the placing left it, less the
			// temporary file.
			after := snapshot(t, f.folder())
			for path := range placed {
				if strings.Contains(filepath.Base(path), ".tmp-") {
					delete(placed, path)
				}
			}
			delete(placed, f.folder())
			delete(after, f.folder())
			requireSameTree(t, placed, after)
			if tt.code == ExitOK {
				if errOut != "" || !strings.HasPrefix(out, `"`+f.final()+`" is already present`) {
					t.Errorf("stdout %q, stderr %q", out, errOut)
				}
				return
			}
			if out != "" || !strings.Contains(errOut, tt.problem) || strings.Contains(errOut, "changed nothing") {
				t.Errorf("stdout %q, stderr %q", out, errOut)
			}
			if !strings.Contains(errOut, `the folder "`+f.folder()+`" was created by init`) {
				t.Errorf("stderr %q does not tell the folders that init created", errOut)
			}
		})
	}
}

// TestInitPlacedBeforeLinkFoldersThere: with the folders there before, a
// file of another content put there before the link still ends with 2: the
// temporary file was made (and removed), so the run changed something.
func TestInitPlacedBeforeLinkFoldersThere(t *testing.T) {
	f := newInitFixture(t)
	f.mkdirs(t)
	setSeam(t, &initBeforeLink, func() { writeFile(t, f.final(), []byte("# the user's own\n")) })
	_, errOut, code := f.run(t, "github")
	if code != ExitIncomplete || strings.Contains(errOut, "changed nothing") || strings.Contains(errOut, "was created by init") {
		t.Errorf("init = %d, stderr %q", code, errOut)
	}
	if got := entries(t, f.folder()); !slices.Equal(got, []string{"github.toml.example"}) {
		t.Errorf("the folder holds %q", got)
	}
}

// TestInitPlacedAndGone: a file put under the final name before the link,
// and gone again before init looks at it, is not taken for a success: init
// ends with 2, and says that nothing was put there.
func TestInitPlacedAndGone(t *testing.T) {
	f := newInitFixture(t)
	setSeam(t, &initBeforeLink, func() { writeFile(t, f.final(), []byte("# placed\n")) })
	// The removal of the temporary name comes right after the failed link,
	// before the second look.
	setSeam(t, &initRemove, func(d *os.Root, name string) error {
		if err := os.Remove(f.final()); err != nil {
			t.Error(err)
		}
		return d.Remove(name)
	})
	out, errOut, code := f.run(t, "github")
	if code != ExitIncomplete || out != "" || !strings.Contains(errOut, "was gone again") {
		t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
	}
	f.requireNoFinal(t)
}

// TestInitWriteFails: when the temporary file cannot be written or closed,
// init ends with 2, puts nothing under the final name, removes the temporary
// file, and tells that the folders it created are left; the text of the error
// is not shown.
func TestInitWriteFails(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  func(t *testing.T)
		says string
	}{
		{
			name: "write",
			set: func(t *testing.T) {
				setSeam(t, &initWrite, func(*os.File, []byte) error { return errors.New("no space " + marker) })
			},
			says: "cannot write the temporary file",
		},
		{
			name: "sync",
			set: func(t *testing.T) {
				setSeam(t, &initSync, func(*os.File) error { return errors.New("sync failed " + marker) })
			},
			says: "cannot sync the temporary file",
		},
		{
			name: "close",
			set: func(t *testing.T) {
				setSeam(t, &initClose, func(f *os.File) error {
					_ = f.Close()
					return errors.New("close failed " + marker)
				})
			},
			says: "cannot close the temporary file",
		},
		{
			// A failure of the link that is not "it exists".
			name: "link",
			set: func(t *testing.T) {
				setSeam(t, &initLink, func(*os.Root, string, string) error { return errors.New("not supported " + marker) })
			},
			says: "cannot put the file in place under",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newInitFixture(t)
			tt.set(t)
			out, errOut, code := f.run(t, "github")
			if code != ExitIncomplete {
				t.Errorf("init = %d, want %d; stderr %q", code, ExitIncomplete, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			f.requireNoFinal(t)
			if !strings.Contains(errOut, tt.says) || !strings.Contains(errOut, "nothing was put") {
				t.Errorf("stderr = %q, want %q", errOut, tt.says)
			}
			for _, dir := range []string{filepath.Join(f.root, ".config"), f.folder()} {
				if !strings.Contains(errOut, `the folder "`+dir+`" was created by init and is left there`) {
					t.Errorf("stderr = %q, does not tell that %s is left", errOut, dir)
				}
			}
			requireNoValue(t, "stderr", errOut)
		})
	}
}

// TestInitCleanupFails: the write fails, and then the temporary file cannot
// be removed either: init ends with 2, nothing is under the final name, and
// stderr names the temporary file that is left.
func TestInitCleanupFails(t *testing.T) {
	f := newInitFixture(t)
	setSeam(t, &initWrite, func(*os.File, []byte) error { return errors.New("no space " + marker) })
	setSeam(t, &initRemove, func(*os.Root, string) error { return errors.New("busy " + marker) })
	out, errOut, code := f.run(t, "github")
	if code != ExitIncomplete || out != "" {
		t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
	}
	names := entries(t, f.folder())
	if len(names) != 1 || !strings.HasPrefix(names[0], ".github.toml.example.tmp-") {
		t.Fatalf("the folder holds %q, want the temporary file only", names)
	}
	if want := `mcp-repo-relay: init: the temporary file "` + filepath.Join(f.folder(), names[0]) + `" could not be removed (` + classOther + "); remove it\n"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	requireNoValue(t, "stderr", errOut)
}

// TestInitAfterLinkFails: the file is in place, but the temporary name cannot
// be removed, or the next steps cannot be written: init ends with 2 and says
// that the file was written (and which temporary file is left).
func TestInitAfterLinkFails(t *testing.T) {
	t.Run("remove", func(t *testing.T) {
		f := newInitFixture(t)
		setSeam(t, &initRemove, func(*os.Root, string) error { return errors.New("busy " + marker) })
		out, errOut, code := f.run(t, "github")
		if code != ExitIncomplete || out != "" {
			t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
		}
		names := entries(t, f.folder())
		var temp string
		for _, n := range names {
			if strings.HasPrefix(n, ".github.toml.example.tmp-") {
				temp = n
			}
		}
		if len(names) != 2 || !slices.Contains(names, "github.toml.example") || temp == "" {
			t.Fatalf("the folder holds %q, want the template and the temporary file", names)
		}
		data, err := os.ReadFile(f.final())
		if err != nil || !bytes.Equal(data, githubExample(t)) {
			t.Errorf("the template was not written: %v", err)
		}
		want := `mcp-repo-relay: init: "` + f.final() + `" was written, but the temporary file "` + filepath.Join(f.folder(), temp) + `" could not be removed (` + classOther + "); remove it\n"
		if errOut != want {
			t.Errorf("stderr = %q, want %q", errOut, want)
		}
	})
	t.Run("stdout", func(t *testing.T) {
		f := newInitFixture(t)
		var errOut bytes.Buffer
		code := Init(context.Background(), Options{Env: f.env, Dir: f.root, Stdout: failingWriter{}, Stderr: &errOut}, InitRequest{Preset: "github"})
		if code != ExitIncomplete {
			t.Errorf("init = %d, want %d", code, ExitIncomplete)
		}
		f.requireOnlyFinal(t)
		if want := `mcp-repo-relay: init: "` + f.final() + `" was written, but the next steps could not be written to stdout` + "\n"; errOut.String() != want {
			t.Errorf("stderr = %q, want %q", errOut.String(), want)
		}
		// Already present, and stdout still fails: 2 as well.
		errOut.Reset()
		code = Init(context.Background(), Options{Env: f.env, Dir: f.root, Stdout: failingWriter{}, Stderr: &errOut}, InitRequest{Preset: "github"})
		if code != ExitIncomplete || !strings.Contains(errOut.String(), "is already present, but the next steps could not be written") {
			t.Errorf("init again = %d, stderr %q", code, errOut.String())
		}
	})
	// A writer that takes less than it was given, and says no error: the
	// count is looked at too.
	t.Run("stdout short", func(t *testing.T) {
		f := newInitFixture(t)
		var errOut bytes.Buffer
		code := Init(context.Background(), Options{Env: f.env, Dir: f.root, Stdout: shortWriter{}, Stderr: &errOut}, InitRequest{Preset: "github"})
		if code != ExitIncomplete {
			t.Errorf("init = %d, want %d", code, ExitIncomplete)
		}
		f.requireOnlyFinal(t)
		if want := `mcp-repo-relay: init: "` + f.final() + `" was written, but the next steps could not be written to stdout` + "\n"; errOut.String() != want {
			t.Errorf("stderr = %q, want %q", errOut.String(), want)
		}
		errOut.Reset()
		code = Init(context.Background(), Options{Env: f.env, Dir: f.root, Stdout: shortWriter{}, Stderr: &errOut}, InitRequest{Preset: "github"})
		if code != ExitIncomplete || !strings.Contains(errOut.String(), "is already present, but the next steps could not be written") {
			t.Errorf("init again = %d, stderr %q", code, errOut.String())
		}
	})
}

// shortWriter takes half of what it is given, and returns no error (which
// breaks the contract of io.Writer: init must not trust it).
type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) / 2, nil }

// TestInitPinsFolders: each folder is opened after it was looked at, and must
// be the one that was looked at (memo §2.2, 2): a folder swapped for a link
// between the look and the open is refused with 1 (the folders were there),
// and nothing is written anywhere. Once opened, a folder is used through the
// descriptor: a folder swapped for a link, or for another folder, after it
// was opened does not move the file there, and init does not say that it
// wrote (2).
func TestInitPinsFolders(t *testing.T) {
	for _, rel := range []string{".config", filepath.Join(".config", "mcp-repo-relay")} {
		t.Run("before open "+rel, func(t *testing.T) {
			f := newInitFixture(t)
			f.mkdirs(t)
			// A folder next to the one that is swapped, which a link may
			// point to: an os.Root opened on the parent follows that link
			// (it stays inside), so only the pin catches it.
			other := filepath.Join(f.root, filepath.Dir(rel), "other")
			if err := os.MkdirAll(filepath.Join(other, "mcp-repo-relay"), 0o755); err != nil {
				t.Fatal(err)
			}
			setSeam(t, &initBeforeOpen, func(at string) {
				if at != rel {
					return
				}
				path := filepath.Join(f.root, rel)
				if err := os.Rename(path, path+".moved"); err != nil {
					t.Error(err)
				}
				symlink(t, "other", path)
			})
			before := snapshot(t, f.root)
			out, errOut, code := f.run(t, "github")
			if code != ExitError || out != "" || !strings.Contains(errOut, `the folder "`+filepath.Join(f.root, rel)+`" changed while it was opened`) {
				t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
			}
			// The swap is the only change: no file anywhere.
			after := snapshot(t, f.root)
			for path := range after {
				if _, ok := before[path]; !ok && strings.HasSuffix(path, ".toml.example") {
					t.Errorf("init wrote %s", path)
				}
			}
			if got := entries(t, filepath.Join(other, "mcp-repo-relay")); len(got) != 0 {
				t.Errorf("init wrote into the target of the link: %q", got)
			}
			if got := entries(t, other); !slices.Equal(got, []string{"mcp-repo-relay"}) {
				t.Errorf("init wrote into the target of the link: %q", got)
			}
		})
	}
	// A link that leads out of the opened parent: the os.Root refuses to
	// open it (1: the folders were there, and nothing was created), and
	// nothing is written.
	t.Run("before open, out of the parent", func(t *testing.T) {
		f := newInitFixture(t)
		f.mkdirs(t)
		other := filepath.Join(f.root, "other")
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		setSeam(t, &initBeforeOpen, func(at string) {
			if at != filepath.Join(".config", "mcp-repo-relay") {
				return
			}
			if err := os.Rename(f.folder(), f.folder()+".moved"); err != nil {
				t.Error(err)
			}
			symlink(t, filepath.Join("..", "other"), f.folder())
		})
		out, errOut, code := f.run(t, "github")
		if code != ExitError || out != "" || !strings.Contains(errOut, `cannot open the folder "`+f.folder()+`"`) || !strings.HasSuffix(errOut, "; init changed nothing\n") {
			t.Errorf("init = %d, stdout %q, stderr %q", code, out, errOut)
		}
		if got := entries(t, other); len(got) != 0 {
			t.Errorf("init wrote into the target of the link: %q", got)
		}
	})
	t.Run("after open", func(t *testing.T) {
		f := newInitFixture(t)
		f.mkdirs(t)
		other := filepath.Join(f.root, "other")
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		moved := filepath.Join(f.root, ".config", "moved")
		setSeam(t, &initBeforeLink, func() {
			if err := os.Rename(f.folder(), moved); err != nil {
				t.Error(err)
			}
			symlink(t, filepath.Join("..", "other"), f.folder())
		})
		// The path that init would tell leads into "other", where the file
		// is not: init notices it before it says that it wrote, and ends
		// with 2.
		out, errOut, code := f.run(t, "github")
		if code != ExitIncomplete || out != "" || !strings.Contains(errOut, `but "`+f.final()+`" no longer leads to it`) {
			t.Errorf("init = %d, stdout %q, stderr %q; want %d", code, out, errOut, ExitIncomplete)
		}
		if got := entries(t, other); len(got) != 0 {
			t.Errorf("the file went through the new link: %q", got)
		}
		if got := entries(t, moved); !slices.Equal(got, []string{"github.toml.example"}) {
			t.Errorf("the opened folder holds %q, want the template only", got)
		}
	})
	// The path that init would tell leads to another regular file (another
	// inode), even with the content of the template: that is not the file
	// that init wrote, and init does not say that it wrote (2). A check that
	// only looks whether something is there would end with 0.
	t.Run("after open, another file at the path", func(t *testing.T) {
		f := newInitFixture(t)
		f.mkdirs(t)
		moved := filepath.Join(f.root, ".config", "moved")
		setSeam(t, &initBeforeLink, func() {
			if err := os.Rename(f.folder(), moved); err != nil {
				t.Error(err)
			}
			if err := os.Mkdir(f.folder(), 0o755); err != nil {
				t.Error(err)
			}
			writeFile(t, f.final(), githubExample(t))
		})
		out, errOut, code := f.run(t, "github")
		if code != ExitIncomplete || out != "" || !strings.Contains(errOut, `but "`+f.final()+`" no longer leads to it`) {
			t.Errorf("init = %d, stdout %q, stderr %q; want %d", code, out, errOut, ExitIncomplete)
		}
		if got := entries(t, moved); !slices.Equal(got, []string{"github.toml.example"}) {
			t.Errorf("the opened folder holds %q, want the template only", got)
		}
		if got := entries(t, f.folder()); !slices.Equal(got, []string{"github.toml.example"}) {
			t.Errorf("the new folder holds %q, want the other file only", got)
		}
	})
}

// TestInitConcurrent: several inits at once all end with 0; one file, with
// the content of the template, and no temporary file, is left. (The same
// holds when they happen to run one after another: the test does not force
// them to meet.)
func TestInitConcurrent(t *testing.T) {
	f := newInitFixture(t)
	const n = 8
	var wg sync.WaitGroup
	codes := make([]int, n)
	outs := make([]string, n)
	errOuts := make([]string, n)
	for i := range n {
		wg.Go(func() {
			var o output
			codes[i] = Init(context.Background(), o.options(f.env, f.root), InitRequest{Preset: "github"})
			outs[i], errOuts[i] = o.stdout.String(), o.stderr.String()
		})
	}
	wg.Wait()
	wrote := 0
	for i := range n {
		if codes[i] != ExitOK || errOuts[i] != "" {
			t.Errorf("init %d = %d, stderr %q", i, codes[i], errOuts[i])
		}
		switch {
		case strings.HasPrefix(outs[i], "wrote "):
			wrote++
		case strings.HasPrefix(outs[i], `"`+f.final()+`" is already present`):
		default:
			t.Errorf("init %d wrote %q", i, outs[i])
		}
	}
	if wrote != 1 {
		t.Errorf("%d inits wrote the file, want 1", wrote)
	}
	f.requireOnlyFinal(t)
	f.requireRevParseOnly(t, n)
}

// TestInitExampleIsNoDefinition: the template that init writes is not a
// server definition (only <name>.toml is), and doctor does not count it as a
// .toml file that is not a server name either (memo §2.4).
func TestInitExampleIsNoDefinition(t *testing.T) {
	f := newDoctorFixture(t)
	var o output
	if code := Init(context.Background(), o.options(f.env, f.root), InitRequest{Preset: "github"}); code != ExitOK {
		t.Fatalf("init = %d, stderr %q", code, o.stderr.String())
	}
	out, errOut, code := f.run(t, "")
	if code != ExitOK || errOut != "" {
		t.Fatalf("doctor = %d, stderr %q:\n%s", code, errOut, out)
	}
	// doctor read the folder and found no definition in it: the line that
	// says so, and no line about the template.
	requireLine(t, out, "warn", `config: no server definition in "`+filepath.Join(f.root, ".config", "mcp-repo-relay")+`"`)
	for _, part := range []string{"config github", "github.toml", "not a server name", "op:"} {
		if got := lines(out, part); len(got) != 0 {
			t.Errorf("doctor tells the template (%q): %q", part, got)
		}
	}
}
