package state

import (
	"context"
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

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// mkdirMode creates a directory whose mode is exactly mode, whatever the
// umask is.
func mkdirMode(t testing.TB, dir string, mode fs.FileMode) {
	t.Helper()
	if err := os.Mkdir(dir, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
}

// realTempDir returns t.TempDir() with its symbolic links resolved (on
// macOS, $TMPDIR is below /var, a link to /private/var).
func realTempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// requireMode fails unless path has exactly the permission bits want.
func requireMode(t testing.TB, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("mode of %s is %04o, want %04o", path, got, want)
	}
}

func TestKey(t *testing.T) {
	// A fixed example, computed outside Go:
	// perl -MDigest::SHA=sha256_hex -e 'print substr(sha256_hex("/home/user/repo\0github\0x = 1\n"),0,16)'
	const root, name, config = "/home/user/repo", "github", "x = 1\n"
	if got, want := Key(root, name, []byte(config)), "dce646e28cec0c00"; got != want {
		t.Errorf("Key = %q, want %q", got, want)
	}

	base := Key(root, name, []byte(config))
	if len(base) != 16 || strings.Trim(base, "0123456789abcdef") != "" {
		t.Errorf("Key = %q, want 16 lower-case hexadecimal digits", base)
	}
	// Each part changes the key: one byte of the content (an edit of a
	// comment or of white space too), the name, the root.
	for _, tc := range []struct {
		what               string
		root, name, config string
	}{
		{"content", root, name, "x = 2\n"},
		{"white space", root, name, "x =  1\n"},
		{"trailing line break", root, name, "x = 1"},
		{"name", root, "github2", config},
		{"root", "/home/user/repo2", name, config},
	} {
		if got := Key(tc.root, tc.name, []byte(tc.config)); got == base {
			t.Errorf("changing the %s left the key at %q", tc.what, got)
		}
	}
}

func TestConfigPath(t *testing.T) {
	if got, want := ConfigPath("/home/user/repo", "github"), "/home/user/repo/.config/mcp-repo-relay/github.toml"; got != want {
		t.Errorf("ConfigPath = %q, want %q", got, want)
	}
}

func TestReadConfig(t *testing.T) {
	dir := t.TempDir()

	atLimit := filepath.Join(dir, "at-limit.toml")
	content := strings.Repeat("#", MaxConfigBytes-1) + "\n"
	if err := os.WriteFile(atLimit, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := ReadConfig(atLimit)
	if err != nil {
		t.Fatalf("ReadConfig of %d bytes: %v", MaxConfigBytes, err)
	}
	if string(data) != content {
		t.Errorf("ReadConfig returned %d bytes, want the %d of the file", len(data), len(content))
	}

	// One byte over: an error that does not show the content.
	over := filepath.Join(dir, "over.toml")
	marker := "github_pat_dummy_marker"
	big := marker + strings.Repeat("x", MaxConfigBytes+1-len(marker))
	if err := os.WriteFile(over, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadConfig(over); err == nil {
		t.Error("ReadConfig accepted a file one byte over the limit")
	} else if strings.Contains(err.Error(), marker) {
		t.Errorf("the error shows the content: %v", err)
	}

	if _, err := ReadConfig(filepath.Join(dir, "missing.toml")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadConfig of a missing file: error %v, want one that is fs.ErrNotExist", err)
	}
}

func TestValidName(t *testing.T) {
	valid := []string{
		"github", "a", "A", "0", "my-server", "my_server", "my.server", "a-_.",
		strings.Repeat("a", 63),
		// Reserved names are compared exactly, as the subcommands are.
		"Stop", "HUB", "stopped", "help2",
	}
	for _, name := range valid {
		if !ValidName(name) {
			t.Errorf("ValidName(%q) = false, want true", name)
		}
	}
	invalid := []string{
		"", strings.Repeat("a", 64), "-github", "_github", ".github", ".", "..",
		"git/hub", "git hub", "git\x00hub", "gït", "a:b", "--help",
	}
	invalid = append(invalid, Reserved...)
	for _, name := range invalid {
		if ValidName(name) {
			t.Errorf("ValidName(%q) = true, want false", name)
		}
	}

	want := []string{"ps", "stop", "logs", "doctor", "init", "hub", "version", "help", "run", "relay", "status"}
	if strings.Join(Reserved, ",") != strings.Join(want, ",") {
		t.Errorf("Reserved = %v, want %v (docs/dev/design/m2-relay/ §3.5)", Reserved, want)
	}
}

func TestHome(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		want string // "" for an error
	}{
		{"xdg", []string{"HOME=/home/u", "XDG_STATE_HOME=/xdg/state"}, "/xdg/state"},
		{"xdg_cleaned", []string{"XDG_STATE_HOME=/xdg/state/"}, "/xdg/state"},
		{"home", []string{"HOME=/home/u"}, "/home/u/.local/state"},
		{"xdg_relative_ignored", []string{"HOME=/home/u", "XDG_STATE_HOME=xdg"}, "/home/u/.local/state"},
		{"xdg_empty_ignored", []string{"HOME=/home/u", "XDG_STATE_HOME="}, "/home/u/.local/state"},
		{"last_entry_wins", []string{"HOME=/first", "HOME=/second"}, "/second/.local/state"},
		{"none", []string{"PATH=/usr/bin"}, ""},
		{"home_relative", []string{"HOME=home"}, ""},
		{"home_empty", []string{"HOME="}, ""},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Home(tc.env)
			if tc.want == "" {
				if err == nil {
					t.Errorf("Home = %q, want an error", got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("Home = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestResolveRoot(t *testing.T) {
	base := realTempDir(t)
	repo := filepath.Join(base, "repo")
	mkdirMode(t, repo, 0o755)
	link := filepath.Join(base, "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, in := range []string{repo, link, repo + "/", link + "/./"} {
		if got, err := ResolveRoot(in); err != nil || got != repo {
			t.Errorf("ResolveRoot(%q) = %q, %v; want %q", in, got, err, repo)
		}
	}

	// t.TempDir() itself: on macOS it is below /var, a link to /private/var.
	tmp := t.TempDir()
	want, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveRoot(tmp); err != nil || got != want {
		t.Errorf("ResolveRoot(%q) = %q, %v; want %q", tmp, got, err, want)
	}

	// A relative path is taken from the working directory of the process
	// (the package directory under go test).
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wantWD, err := filepath.EvalSymlinks(wd)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveRoot("."); err != nil || got != wantWD {
		t.Errorf("ResolveRoot(\".\") = %q, %v; want %q", got, err, wantWD)
	}

	for _, bad := range []string{"", file, filepath.Join(base, "missing"), filepath.Join(file, "below")} {
		if got, err := ResolveRoot(bad); err == nil {
			t.Errorf("ResolveRoot(%q) = %q, want an error", bad, got)
		}
	}
}

// pathOf returns the PATH of env.
func pathOf(env []string) string {
	path, _ := procenv.Get(env, "PATH")
	return path
}

func TestRepoRoot(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	repo := filepath.Join(base, "repo")
	mkdirMode(t, repo, 0o755)
	sub := filepath.Join(repo, "sub")
	mkdirMode(t, sub, 0o755)
	link := filepath.Join(base, "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	// The base of every environment: not os.Environ(), whose PATH holds the
	// real git.
	narrow := []string{"PATH=/usr/bin:/bin", "HOME=" + base}

	t.Run("toplevel", func(t *testing.T) {
		g := fakegit.New(t)
		// git prints the top level; a link in it is resolved.
		g.SetToplevel(link)
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		got, err := RepoRoot(ctx, sub, env)
		if err != nil || got != repo {
			t.Fatalf("RepoRoot = %q, %v; want %q", got, err, repo)
		}
		// One run, in dir, with exactly these arguments. That the fake saw
		// FAKE_GIT_TOPLEVEL at all shows that it got env: the test process
		// does not have that variable.
		calls := g.Calls()
		if len(calls) != 1 {
			t.Fatalf("git ran %d times, want 1: %v", len(calls), calls)
		}
		if strings.Join(calls[0].Args, " ") != "rev-parse --show-toplevel" {
			t.Errorf("git arguments %q, want rev-parse --show-toplevel", calls[0].Args)
		}
		if gotDir, err := filepath.EvalSymlinks(calls[0].Dir); err != nil || gotDir != sub {
			t.Errorf("git ran in %q (%v), want %q", calls[0].Dir, err, sub)
		}
	})

	t.Run("not_in_path", func(t *testing.T) {
		// Only an empty directory and relative entries: there is no git,
		// and nothing is run.
		empty := t.TempDir()
		env := []string{"PATH=" + empty + ":.:bin:", "HOME=" + base}
		if got, ok := fakegit.Resolve(empty); ok {
			t.Fatalf("git found at %s in the empty directory", got)
		}
		_, err := RepoRoot(ctx, repo, env)
		if !errors.Is(err, procenv.ErrNotFound) {
			t.Errorf("error %v, want one that is procenv.ErrNotFound", err)
		}
		if err != nil && !strings.Contains(err.Error(), "--root") {
			t.Errorf("error %q does not point to --root", err)
		}
	})

	t.Run("no_path", func(t *testing.T) {
		if _, err := RepoRoot(ctx, repo, []string{"HOME=" + base}); !errors.Is(err, procenv.ErrNotFound) {
			t.Errorf("error %v, want one that is procenv.ErrNotFound", err)
		}
	})

	t.Run("git_fails", func(t *testing.T) {
		g := fakegit.New(t)
		const marker = "MARKER_FROM_GIT_STDERR"
		g.SetExit(128, "fatal: "+marker)
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		_, err := RepoRoot(ctx, repo, env)
		if err == nil {
			t.Fatal("no error when git exits with 128")
		}
		if msg := err.Error(); !strings.Contains(msg, "status 128") || !strings.Contains(msg, "--root") {
			t.Errorf("error %q, want the status and a pointer to --root", msg)
		}
		if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "fatal") {
			t.Errorf("the error quotes git: %v", err)
		}
	})

	t.Run("misuse_is_an_exit", func(t *testing.T) {
		// Without a top level, the fake exits 64: still only the status.
		g := fakegit.New(t)
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		_, err := RepoRoot(ctx, repo, env)
		if err == nil || !strings.Contains(err.Error(), "status 64") {
			t.Errorf("error %v, want status 64", err)
		}
		if err != nil && strings.Contains(err.Error(), "git mock") {
			t.Errorf("the error quotes git: %v", err)
		}
	})

	t.Run("bad_output", func(t *testing.T) {
		file := filepath.Join(base, "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for name, toplevel := range map[string]string{
			"empty":         "",
			"relative":      "repo",
			"too_long":      "/" + strings.Repeat("a", 5000),
			"not_a_dir":     file,
			"missing":       filepath.Join(base, "missing"),
			"just_too_long": "/" + strings.Repeat("a", gitOutputLimit-1), // 4 KiB and the line break
		} {
			t.Run(name, func(t *testing.T) {
				g := fakegit.New(t)
				g.SetToplevel(toplevel)
				env := g.Env(narrow)
				g.RequireFirstInPath(t, pathOf(env))
				if got, err := RepoRoot(ctx, repo, env); err == nil {
					t.Errorf("RepoRoot = %q, want an error", got)
				}
			})
		}
	})

	t.Run("output_at_limit", func(t *testing.T) {
		// A path of 4 KiB - 1 bytes and its line break: the whole output is
		// read, and the error is the one of ResolveRoot, not of the limit.
		g := fakegit.New(t)
		g.SetToplevel(repo + "/" + strings.Repeat("a", gitOutputLimit-2-len(repo)))
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		_, err := RepoRoot(ctx, repo, env)
		if err == nil || errors.Is(err, errGitOutput) {
			t.Errorf("error %v, want the one of ResolveRoot", err)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		g := fakegit.New(t)
		g.SetToplevel(repo)
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := RepoRoot(canceled, repo, env); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v, want one that is context.Canceled", err)
		}
	})
}

func TestOpen(t *testing.T) {
	const key = "0123456789abcdef"

	t.Run("creates_0700", func(t *testing.T) {
		// home and its parents are missing: all are created with 0700.
		home := filepath.Join(t.TempDir(), "h", ".local", "state")
		d, err := Open(home, key)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		want := filepath.Join(home, "mcp-repo-relay", key)
		if d.Path != want || d.Key != key {
			t.Errorf("Dir = %+v, want Path %q and Key %q", d, want, key)
		}
		for _, dir := range []string{want, filepath.Dir(want), home, filepath.Dir(home)} {
			requireMode(t, dir, 0o700)
		}
		if got := d.LockPath(); got != filepath.Join(want, "hub.lock") {
			t.Errorf("LockPath = %q", got)
		}
		if got := d.LogPath(); got != filepath.Join(want, "hub.log") {
			t.Errorf("LogPath = %q", got)
		}

		// Opening again is fine.
		if _, err := Open(home, key); err != nil {
			t.Errorf("second Open: %v", err)
		}
	})

	t.Run("not_private", func(t *testing.T) {
		home := t.TempDir()
		parent := filepath.Join(home, "mcp-repo-relay")
		mkdirMode(t, parent, 0o700)
		for _, mode := range []fs.FileMode{0o755, 0o750, 0o710, 0o701, 0o770, 0o777} {
			key := fmt.Sprintf("m%03o", mode)
			dir := filepath.Join(parent, key)
			mkdirMode(t, dir, mode)
			if _, err := Open(home, key); !errors.Is(err, ErrNotPrivate) {
				t.Errorf("Open of a %04o directory: error %v, want ErrNotPrivate", mode, err)
			}
			// No chmod.
			requireMode(t, dir, mode)
		}
	})

	t.Run("other_owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a directory to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		home := t.TempDir()
		mkdirMode(t, filepath.Join(home, "mcp-repo-relay"), 0o700)
		dir := filepath.Join(home, "mcp-repo-relay", key)
		mkdirMode(t, dir, 0o700)
		if err := os.Chown(dir, 12345, -1); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(home, key); !errors.Is(err, ErrNotPrivate) {
			t.Errorf("error %v, want ErrNotPrivate", err)
		}
	})

	t.Run("not_a_directory", func(t *testing.T) {
		home := t.TempDir()
		mkdirMode(t, filepath.Join(home, "mcp-repo-relay"), 0o700)
		if err := os.WriteFile(filepath.Join(home, "mcp-repo-relay", key), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Open(home, key)
		if err == nil || errors.Is(err, ErrNotPrivate) {
			t.Errorf("error %v, want one that is not ErrNotPrivate", err)
		}
	})

	t.Run("bad_arguments", func(t *testing.T) {
		home := t.TempDir()
		for _, bad := range []string{"", ".", "..", "a/b", "/abs", "a\x00b"} {
			if _, err := Open(home, bad); err == nil {
				t.Errorf("Open with key %q: no error", bad)
			}
		}
		if _, err := Open("relative/home", key); err == nil {
			t.Error("Open with a relative home: no error")
		}
		entries, err := os.ReadDir(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("Open with bad arguments created %d entries", len(entries))
		}
	})
}

// openTestDir returns a new state directory below t.TempDir().
func openTestDir(t testing.TB) *Dir {
	t.Helper()
	d, err := Open(filepath.Join(realTempDir(t), "state"), Key("/repo", "github", []byte(t.Name())))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// requireOwnerIsMe fails unless path belongs to the current user.
func requireOwnerIsMe(t testing.TB, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		t.Errorf("%s does not belong to the current user", path)
	}
}

func TestErrorsDoNotQuoteOutsideText(t *testing.T) {
	// The errors are written to stderr by the relay. They hold no text that
	// git or another package chose (docs/dev/design/m2-relay/ §3.2): git's
	// output is not shown at all, and an error of the operating system is
	// given as a fixed class. The cause stays available to errors.Is.
	ctx := context.Background()
	base := realTempDir(t)
	narrow := []string{"PATH=/usr/bin:/bin", "HOME=" + base}

	notADir := filepath.Join(base, "MARKER_FROM_GIT_STDOUT")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, toplevel := range []string{notADir, filepath.Join(base, "MARKER_MISSING")} {
		g := fakegit.New(t)
		g.SetToplevel(toplevel)
		env := g.Env(narrow)
		g.RequireFirstInPath(t, pathOf(env))
		_, err := RepoRoot(ctx, base, env)
		if err == nil {
			t.Fatalf("RepoRoot accepted %q", toplevel)
		}
		if strings.Contains(err.Error(), "MARKER") {
			t.Errorf("the error shows what git printed: %v", err)
		}
		if !strings.Contains(err.Error(), "--root") {
			t.Errorf("error %q does not point to --root", err)
		}
	}

	missing := filepath.Join(base, "missing.toml")
	_, err := ReadConfig(missing)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v, want one that is fs.ErrNotExist", err)
	}
	if want := fmt.Sprintf("read the config file %q: does not exist", missing); err == nil || err.Error() != want {
		t.Errorf("error %q, want %q", err, want)
	}

	if _, err := ResolveRoot(filepath.Join(base, "missing")); err == nil || strings.Contains(err.Error(), "no such file") {
		t.Errorf("error %v, want one in fixed words", err)
	}
}

func TestResolveRootDotDot(t *testing.T) {
	// ".." after a symbolic link is the parent of the link's target, as for
	// realpath(3) (spec §6.1), not the directory that holds the link.
	base := realTempDir(t)
	mkdirMode(t, filepath.Join(base, "a"), 0o755)
	mkdirMode(t, filepath.Join(base, "a", "b"), 0o755)
	if err := os.Symlink(filepath.Join(base, "a", "b"), filepath.Join(base, "l")); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, "a")
	for _, in := range []string{base + "/l/..", base + "/l/../", base + "/l/./.."} {
		if got, err := ResolveRoot(in); err != nil || got != want {
			t.Errorf("ResolveRoot(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// stickyShared creates a directory of the current user that everyone can
// write, with the sticky bit (like /tmp), and checks that the bit is there.
func stickyShared(t testing.TB, dir string) {
	t.Helper()
	mkdirMode(t, dir, fs.ModeSticky|0o777)
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&fs.ModeSticky == 0 || info.Mode().Perm() != 0o777 {
		t.Fatalf("mode of %s is %v, want sticky and 0777", dir, info.Mode())
	}
}

func symlink(t testing.TB, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// tree lists what is below dir (links are not followed).
func tree(t testing.TB, dir string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		names = append(names, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestOpenPlaces(t *testing.T) {
	// The line of Open (its doc comment): no other user can replace a name
	// on the way to <home>/mcp-repo-relay, that directory belongs to the
	// current user and others cannot write it, and the key's directory is a
	// private directory that is not a symbolic link.
	const key = "0123456789abcdef"
	type place struct {
		name string
		ok   bool
		// root marks a place that needs root to give a file to another
		// user (the dev container runs the tests as root; the Mac and CI do
		// not).
		root bool
		// setup makes the place below base, a directory of the current user
		// with mode 0755 whose parents pass, and returns the state home.
		setup func(t *testing.T, base string) string
	}
	places := []place{
		// Places that pass.
		{name: "home_0700", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			return filepath.Join(base, "h")
		}},
		{name: "home_0755", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o755)
			return filepath.Join(base, "h")
		}},
		{name: "home_missing", ok: true, setup: func(_ *testing.T, base string) string {
			return filepath.Join(base, "h", ".local", "state")
		}},
		{name: "app_0755", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o755)
			return filepath.Join(base, "h")
		}},
		{name: "app_and_key_0755_and_0700", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o755)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay", key), 0o700)
			return filepath.Join(base, "h")
		}},
		{name: "home_through_link", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "real"), 0o700)
			symlink(t, filepath.Join(base, "real"), filepath.Join(base, "link"))
			return filepath.Join(base, "link")
		}},
		{name: "parent_through_relative_link_missing_tail", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "a"), 0o755)
			mkdirMode(t, filepath.Join(base, "a", "real"), 0o700)
			mkdirMode(t, filepath.Join(base, "b"), 0o755)
			symlink(t, "../a/real", filepath.Join(base, "b", "link"))
			return filepath.Join(base, "b", "link", ".local", "state")
		}},
		{name: "app_through_link", ok: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "elsewhere"), 0o700)
			symlink(t, "../elsewhere", filepath.Join(base, "h", "mcp-repo-relay"))
			return filepath.Join(base, "h")
		}},
		{name: "own_dir_in_sticky_shared_dir", ok: true, setup: func(t *testing.T, base string) string {
			stickyShared(t, filepath.Join(base, "shared"))
			mkdirMode(t, filepath.Join(base, "shared", "h"), 0o700)
			return filepath.Join(base, "shared", "h")
		}},
		{name: "missing_tail_in_sticky_shared_dir", ok: true, setup: func(t *testing.T, base string) string {
			stickyShared(t, filepath.Join(base, "shared"))
			return filepath.Join(base, "shared", "h", ".local", "state")
		}},

		// Places that are refused.
		{name: "home_0777", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o777)
			return filepath.Join(base, "h")
		}},
		{name: "home_0770", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o770)
			return filepath.Join(base, "h")
		}},
		{name: "home_0775", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o775)
			return filepath.Join(base, "h")
		}},
		{name: "app_0775", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o775)
			return filepath.Join(base, "h")
		}},
		{name: "app_0757", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o757)
			return filepath.Join(base, "h")
		}},
		{name: "key_0755", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay", key), 0o755)
			return filepath.Join(base, "h")
		}},
		{name: "key_link", setup: func(t *testing.T, base string) string {
			// Even a link to a private directory of the current user.
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o700)
			mkdirMode(t, filepath.Join(base, "target"), 0o700)
			symlink(t, filepath.Join(base, "target"), filepath.Join(base, "h", "mcp-repo-relay", key))
			return filepath.Join(base, "h")
		}},
		{name: "ancestor_0777", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "shared"), 0o777)
			mkdirMode(t, filepath.Join(base, "shared", "h"), 0o700)
			return filepath.Join(base, "shared", "h")
		}},
		{name: "missing_tail_in_shared_dir", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "shared"), 0o777)
			return filepath.Join(base, "shared", "h", ".local", "state")
		}},
		{name: "link_into_shared_dir", setup: func(t *testing.T, base string) string {
			// The name of the target is not shown (it is not a part of
			// the path that Open was given).
			mkdirMode(t, filepath.Join(base, "MARKER_SHARED"), 0o777)
			mkdirMode(t, filepath.Join(base, "MARKER_SHARED", "h"), 0o700)
			symlink(t, "MARKER_SHARED/h", filepath.Join(base, "link"))
			return filepath.Join(base, "link")
		}},
		{name: "link_in_shared_dir", setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "real"), 0o700)
			mkdirMode(t, filepath.Join(base, "shared"), 0o777)
			symlink(t, "../real", filepath.Join(base, "shared", "link"))
			return filepath.Join(base, "shared", "link")
		}},
		{name: "ancestor_of_another_user", root: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "other"), 0o755)
			mkdirMode(t, filepath.Join(base, "other", "h"), 0o700)
			if err := os.Chown(filepath.Join(base, "other"), 12345, -1); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(base, "other", "h")
		}},
		{name: "app_of_another_user", root: true, setup: func(t *testing.T, base string) string {
			mkdirMode(t, filepath.Join(base, "h"), 0o700)
			mkdirMode(t, filepath.Join(base, "h", "mcp-repo-relay"), 0o700)
			if err := os.Chown(filepath.Join(base, "h", "mcp-repo-relay"), 12345, -1); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(base, "h")
		}},
		{name: "link_of_another_user_in_sticky_shared_dir", root: true, setup: func(t *testing.T, base string) string {
			// Its owner can replace it, even with the sticky bit.
			mkdirMode(t, filepath.Join(base, "real"), 0o700)
			stickyShared(t, filepath.Join(base, "shared"))
			symlink(t, "../real", filepath.Join(base, "shared", "link"))
			if err := os.Lchown(filepath.Join(base, "shared", "link"), 12345, -1); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(base, "shared", "link")
		}},
	}
	for _, p := range places {
		t.Run(p.name, func(t *testing.T) {
			if p.root && os.Geteuid() != 0 {
				t.Skip("needs root to give a file to another user (the dev container runs the tests as root; the Mac and CI do not)")
			}
			base := realTempDir(t)
			home := p.setup(t, base)
			before := tree(t, base)
			d, err := Open(home, key)
			if p.ok {
				if err != nil {
					t.Fatalf("Open: %v", err)
				}
				if want := filepath.Join(home, "mcp-repo-relay", key); d.Path != want {
					t.Errorf("Path = %q, want %q", d.Path, want)
				}
				info, err := os.Lstat(d.Path)
				if err != nil {
					t.Fatal(err)
				}
				if !info.IsDir() || info.Mode().Perm() != 0o700 {
					t.Errorf("the state directory has mode %v, want a 0700 directory", info.Mode())
				}
				return
			}
			if !errors.Is(err, ErrNotPrivate) {
				t.Fatalf("error %v, want ErrNotPrivate", err)
			}
			if strings.Contains(err.Error(), "MARKER") || strings.Contains(err.Error(), "\n") {
				t.Errorf("the error shows the target of a link or is not one line: %q", err)
			}
			// Nothing was created.
			if after := tree(t, base); !slices.Equal(before, after) {
				t.Errorf("Open changed the tree:\nbefore %q\nafter  %q", before, after)
			}
		})
	}
}

func TestOpenRecheckNeedsTheWholePath(t *testing.T) {
	// After the creation, every name on the way must exist: a name that is
	// missing while Open checks again (another user removed it, in a sticky
	// directory, and may put something else there before Open goes on)
	// would leave the rest of the way unchecked.
	const key = "0123456789abcdef"
	base := realTempDir(t)
	home := filepath.Join(base, "h", ".local", "state")
	middle := filepath.Join(base, "h", ".local")
	away := filepath.Join(base, "away")
	t.Cleanup(func() { openHook = nil })
	openHook = func(step string) {
		var err error
		switch step {
		case "created":
			err = os.Rename(middle, away)
		case "checked":
			err = os.Rename(away, middle)
		}
		if err != nil {
			t.Errorf("%s: %v", step, err)
		}
	}
	d, err := Open(home, key)
	if !errors.Is(err, ErrNotPrivate) {
		t.Errorf("Open = %+v, %v; want an error that is ErrNotPrivate", d, err)
	}
}

func TestOpenRefusalSaysHowToFix(t *testing.T) {
	// A state home that the group can write (what a umask of 002 gives) is
	// refused (the user's decision, 2026-12-06); the error tells how to fix
	// it, in fixed words.
	const key = "0123456789abcdef"
	const hint = "(chmod g-w, or chmod go-w)"

	base := realTempDir(t)
	home := filepath.Join(base, "h")
	mkdirMode(t, home, 0o775)
	_, err := Open(home, key)
	if !errors.Is(err, ErrNotPrivate) || !strings.Contains(err.Error(), hint) {
		t.Errorf("state home 0775: error %v, want ErrNotPrivate with %q", err, hint)
	}

	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	mkdirMode(t, filepath.Join(home, "mcp-repo-relay"), 0o775)
	_, err = Open(home, key)
	if !errors.Is(err, ErrNotPrivate) || !strings.Contains(err.Error(), hint) {
		t.Errorf("mcp-repo-relay 0775: error %v, want ErrNotPrivate with %q", err, hint)
	}
}

func TestOpenUsualPlaces(t *testing.T) {
	// The usual places pass the check of Open on this system (macOS on the
	// Mac, Linux in the dev container and CI). This reads the environment of
	// the test: HOME (and XDG_STATE_HOME when it is set). Nothing is created.
	var homes []string
	if home := os.Getenv("HOME"); filepath.IsAbs(home) {
		homes = append(homes, filepath.Join(home, ".local", "state"))
	}
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		homes = append(homes, dir)
	}
	if len(homes) == 0 {
		t.Skip("neither HOME nor XDG_STATE_HOME is an absolute path")
	}
	for _, home := range homes {
		if err := checkNotReplaceable(filepath.Join(home, "mcp-repo-relay"), placeCheck{what: "check the state directory"}); err != nil {
			t.Errorf("state home %s: %v", home, err)
		}
	}
}

func TestReadConfigNotRegular(t *testing.T) {
	dir := t.TempDir()

	// A FIFO without a writer: opening it for reading would wait for one.
	fifo := filepath.Join(dir, "fifo.toml")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ReadConfig(fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("ReadConfig accepted a FIFO")
		}
	case <-time.After(10 * time.Second):
		// Only a guard against a hang: let the blocked open finish.
		if w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
		err := <-done
		t.Fatalf("ReadConfig blocked on a FIFO without a writer (it returned %v after the writer came)", err)
	}

	if _, err := ReadConfig(dir); err == nil {
		t.Error("ReadConfig accepted a directory")
	}
}
