package procenv_test

// The tests follow the rules in docs/design/m1-hub.md §2.3; each test names
// the rule it covers.
//
// Nothing here runs a program. The package under test only resolves names, and
// the files it finds are dummies under t.TempDir() or the op mock of the
// repository. No test reads the PATH of the test process: every PATH is built
// from temporary directories, so a lookup cannot reach a real `op` or
// `docker` on a developer machine (README §10, D20). The one test that touches
// the PATH of the test process sets it to a temporary directory.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// writeFile creates a dummy file with exactly the given mode (the umask does
// not apply). The content is a script that fails, in case anything ever ran it.
func writeFile(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 97\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeExecutable creates a dummy executable file.
func writeExecutable(t *testing.T, path string) string {
	t.Helper()
	return writeFile(t, path, 0o755)
}

// mkdir creates a directory and returns its path.
func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// symlink creates the symbolic link `link` that points to target.
func symlink(t *testing.T, target, link string) string {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	return link
}

// pathEnv returns an environment whose PATH has the given entries.
func pathEnv(entries ...string) []string {
	return []string{"HOME=/nonexistent", "PATH=" + strings.Join(entries, ":")}
}

// wantFound fails the test unless LookPath returns exactly want.
func wantFound(t *testing.T, name string, env []string, want string) {
	t.Helper()
	got, err := procenv.LookPath(name, env)
	if err != nil {
		t.Fatalf("LookPath(%q, %q) failed: %v; want %q", name, env, err, want)
	}
	if got != want {
		t.Fatalf("LookPath(%q, %q) = %q, want %q", name, env, got, want)
	}
}

// wantError fails the test unless LookPath fails with the error want and
// returns no path.
func wantError(t *testing.T, name string, env []string, want error) {
	t.Helper()
	got, err := procenv.LookPath(name, env)
	if !errors.Is(err, want) {
		t.Fatalf("LookPath(%q, %q) = %q, %v; want the error %q", name, env, got, err, want)
	}
	if got != "" {
		t.Fatalf("LookPath(%q, %q) returned the path %q together with the error %v", name, env, got, err)
	}
}

// §2.3, rule 1: a name with "/" that is an absolute path is checked and
// returned as given. Rule 4: PATH is not consulted, so it may be missing.
func TestLookPathAbsoluteName(t *testing.T) {
	dir := t.TempDir()
	tool := writeExecutable(t, filepath.Join(dir, "bin", "tool"))
	other := mkdir(t, filepath.Join(dir, "other"))

	envs := map[string][]string{
		"nil env":             nil,
		"empty env":           {},
		"no PATH":             {"HOME=/nonexistent"},
		"empty PATH":          {"PATH="},
		"PATH elsewhere":      pathEnv(other),
		"PATH of dots":        {"PATH=.::bin"},
		"PATH has the folder": pathEnv(filepath.Dir(tool)),
	}
	for name, env := range envs {
		t.Run("executable/"+name, func(t *testing.T) {
			wantFound(t, tool, env, tool)
		})
	}

	t.Run("returned as given, not cleaned", func(t *testing.T) {
		spelled := filepath.Dir(tool) + "/./tool"
		wantFound(t, spelled, nil, spelled)
	})

	t.Run("symlink is checked through but not resolved", func(t *testing.T) {
		link := symlink(t, tool, filepath.Join(dir, "tool-link"))
		wantFound(t, link, nil, link)
	})

	notExecutable := map[string]string{
		"missing file":       filepath.Join(dir, "bin", "missing"),
		"folder":             mkdir(t, filepath.Join(dir, "bin", "folder")),
		"no execute bit":     writeFile(t, filepath.Join(dir, "bin", "data"), 0o644),
		"dangling symlink":   symlink(t, filepath.Join(dir, "gone"), filepath.Join(dir, "dangling")),
		"symlink to a file":  symlink(t, filepath.Join(dir, "bin", "data"), filepath.Join(dir, "data-link")),
		"file below a file":  tool + "/tool",
		"folder with a file": filepath.Dir(tool) + "/",
	}
	for name, path := range notExecutable {
		t.Run("not executable/"+name, func(t *testing.T) {
			// A PATH that has an executable of the same base name must not help.
			wantError(t, path, pathEnv(filepath.Dir(tool)), procenv.ErrNotFound)
			wantError(t, path, nil, procenv.ErrNotFound)
		})
	}
}

// §2.3, rule 1: a name with "/" that is not absolute is ErrRelativeName, even
// when the file exists relative to the working directory, and with or without
// PATH.
func TestLookPathRelativeNameWithSlash(t *testing.T) {
	cwd := t.TempDir()
	writeExecutable(t, filepath.Join(cwd, "tool"))
	writeExecutable(t, filepath.Join(cwd, "bin", "tool"))
	sub := mkdir(t, filepath.Join(cwd, "sub"))
	t.Chdir(sub)
	writeExecutable(t, filepath.Join(sub, "tool"))

	// Control: the relative names below do name existing executables.
	for _, name := range []string{"./tool", "../tool", "../bin/tool"} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("test setup: %s is not an executable file relative to the working directory: %v", name, err)
		}
	}

	envs := map[string][]string{
		"nil env":       nil,
		"no PATH":       {"HOME=/nonexistent"},
		"empty PATH":    {"PATH="},
		"absolute PATH": pathEnv(sub, cwd),
		"PATH of dots":  {"PATH=.:..:"},
	}
	names := []string{"./tool", "../tool", "../bin/tool", "sub/tool", "tool/", "./", "missing/tool", "a//b"}
	for envName, env := range envs {
		for _, name := range names {
			t.Run(envName+"/"+strings.ReplaceAll(name, "/", "|"), func(t *testing.T) {
				wantError(t, name, env, procenv.ErrRelativeName)
			})
		}
	}
}

// §2.3, rule 2: a bare name is searched in the entries of PATH, in order.
func TestLookPathBareNameOrder(t *testing.T) {
	dir := t.TempDir()
	empty := mkdir(t, filepath.Join(dir, "empty"))
	first := mkdir(t, filepath.Join(dir, "first"))
	second := mkdir(t, filepath.Join(dir, "second"))
	missing := filepath.Join(dir, "missing")
	writeExecutable(t, filepath.Join(first, "tool"))
	writeExecutable(t, filepath.Join(second, "tool"))
	writeExecutable(t, filepath.Join(second, "only-second"))

	t.Run("first entry wins", func(t *testing.T) {
		wantFound(t, "tool", pathEnv(first, second), filepath.Join(first, "tool"))
		wantFound(t, "tool", pathEnv(second, first), filepath.Join(second, "tool"))
	})
	t.Run("entries without the file are passed", func(t *testing.T) {
		wantFound(t, "tool", pathEnv(empty, missing, second, first), filepath.Join(second, "tool"))
		wantFound(t, "only-second", pathEnv(first, second), filepath.Join(second, "only-second"))
	})
	t.Run("no entry has it", func(t *testing.T) {
		wantError(t, "tool", pathEnv(empty, missing), procenv.ErrNotFound)
		wantError(t, "only-second", pathEnv(first), procenv.ErrNotFound)
	})
	t.Run("the last PATH entry of env is used", func(t *testing.T) {
		env := []string{"PATH=" + first, "HOME=/nonexistent", "PATH=" + second}
		wantFound(t, "tool", env, filepath.Join(second, "tool"))
		env = []string{"PATH=" + second, "PATH=" + empty}
		wantError(t, "tool", env, procenv.ErrNotFound)
	})
	t.Run("only the variable named PATH counts", func(t *testing.T) {
		env := []string{"Path=" + first, "path=" + first, "XPATH=" + first, "PATHX=" + first, "PATH", first}
		wantError(t, "tool", env, procenv.ErrNotFound)
	})
	t.Run("entry with a trailing slash", func(t *testing.T) {
		// The entry is joined with the name like opmock.Resolve and os/exec do.
		wantFound(t, "tool", pathEnv(first+"/"), filepath.Join(first, "tool"))
	})
	t.Run("names that are folders of an entry", func(t *testing.T) {
		wantError(t, ".", pathEnv(first), procenv.ErrNotFound)
		wantError(t, "..", pathEnv(first), procenv.ErrNotFound)
	})
}

// §2.3, rule 3: executable means that os.Stat succeeds, the file is not a
// folder and any execute bit is set. An entry whose candidate fails the check
// is passed and the search goes on.
func TestLookPathExecutableCondition(t *testing.T) {
	dir := t.TempDir()
	good := mkdir(t, filepath.Join(dir, "good"))
	want := writeExecutable(t, filepath.Join(good, "tool"))

	for _, mode := range []os.FileMode{0o100, 0o010, 0o001, 0o111, 0o700, 0o755} {
		t.Run("mode "+mode.String()+" is executable", func(t *testing.T) {
			d := t.TempDir()
			f := writeFile(t, filepath.Join(d, "tool"), mode)
			wantFound(t, "tool", pathEnv(d, good), f)
		})
	}
	for _, mode := range []os.FileMode{0o000, 0o400, 0o644, 0o666} {
		t.Run("mode "+mode.String()+" is passed", func(t *testing.T) {
			d := t.TempDir()
			writeFile(t, filepath.Join(d, "tool"), mode)
			wantFound(t, "tool", pathEnv(d, good), want)
			wantError(t, "tool", pathEnv(d), procenv.ErrNotFound)
		})
	}
	t.Run("folder of the same name is passed", func(t *testing.T) {
		d := t.TempDir()
		mkdir(t, filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d, good), want)
		wantError(t, "tool", pathEnv(d), procenv.ErrNotFound)
	})
	t.Run("dangling symlink is passed", func(t *testing.T) {
		d := t.TempDir()
		symlink(t, filepath.Join(d, "gone"), filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d, good), want)
		wantError(t, "tool", pathEnv(d), procenv.ErrNotFound)
	})
	t.Run("symlink to a file without execute bit is passed", func(t *testing.T) {
		d := t.TempDir()
		data := writeFile(t, filepath.Join(d, "data"), 0o644)
		symlink(t, data, filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d, good), want)
	})
	t.Run("symlink to a folder is passed", func(t *testing.T) {
		d := t.TempDir()
		symlink(t, good, filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d, good), want)
	})
	t.Run("entry that is a file is passed", func(t *testing.T) {
		wantFound(t, "tool", pathEnv(want, good), want)
	})
}

// §2.3, rule 3: the result is <entry>/<name>; symbolic links are followed for
// the check but not resolved in the result.
func TestLookPathDoesNotResolveSymlinks(t *testing.T) {
	dir := t.TempDir()
	realDir := mkdir(t, filepath.Join(dir, "real"))
	realTool := writeExecutable(t, filepath.Join(realDir, "tool"))

	t.Run("entry is a symlink to a folder", func(t *testing.T) {
		linkDir := symlink(t, realDir, filepath.Join(dir, "link"))
		wantFound(t, "tool", pathEnv(linkDir), linkDir+"/tool")
	})
	t.Run("file is a symlink", func(t *testing.T) {
		d := mkdir(t, filepath.Join(dir, "links"))
		symlink(t, realTool, filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d), d+"/tool")
	})
	t.Run("file is a relative symlink", func(t *testing.T) {
		d := mkdir(t, filepath.Join(dir, "rel"))
		symlink(t, "../real/tool", filepath.Join(d, "tool"))
		wantFound(t, "tool", pathEnv(d), d+"/tool")
	})
}

// §2.3, rule 2 (the part in bold) and rule 7: empty entries and entries that
// are not absolute are ignored; they are not the working directory.
//
// The working directory holds dummy executables named `op` and `docker`, as a
// repository could. opmock.Resolve treats an empty entry as "." like a shell,
// so it serves as the control: it finds the dummy with the same PATH, which
// shows that the dummy is reachable and that only the rule keeps LookPath away
// from it.
func TestLookPathIgnoresEmptyAndRelativeEntries(t *testing.T) {
	root := t.TempDir()
	cwd := mkdir(t, filepath.Join(root, "repo"))
	for _, name := range []string{"op", "docker"} {
		writeExecutable(t, filepath.Join(cwd, name))
		writeExecutable(t, filepath.Join(cwd, "bin", name))
		writeExecutable(t, filepath.Join(root, name))
	}
	emptyDir := mkdir(t, filepath.Join(root, "empty"))
	realDir := mkdir(t, filepath.Join(root, "real"))
	for _, name := range []string{"op", "docker"} {
		writeExecutable(t, filepath.Join(realDir, name))
	}
	t.Chdir(cwd)

	tests := []struct {
		name string
		path string
		// shellFinds is what a lookup that treats these entries as folders
		// relative to the working directory finds for `op` (the control).
		shellFinds string
	}{
		{"only an empty entry twice", ":", "op"},
		{"leading empty entry", ":" + emptyDir, "op"},
		{"trailing empty entry", emptyDir + ":", "op"},
		{"empty entry in the middle", emptyDir + "::" + emptyDir, "op"},
		{"dot", ".", "op"},
		{"dot with slash", "./", "op"},
		{"dot after an absolute entry", emptyDir + ":.", "op"},
		{"relative folder", "bin", "bin/op"},
		{"relative folder with dot", "./bin", "bin/op"},
		{"parent folder", "..", "../op"},
		{"relative path through the parent", "../repo/bin", "../repo/bin/op"},
		{"several", ".::bin:..", "op"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := opmock.Resolve(tt.path)
			if !ok || got != tt.shellFinds {
				t.Fatalf("control: opmock.Resolve(%q) = %q, %v; want %q (the dummy in the working directory must be reachable)", tt.path, got, ok, tt.shellFinds)
			}
			for _, name := range []string{"op", "docker"} {
				wantError(t, name, []string{"PATH=" + tt.path}, procenv.ErrNotFound)
			}
		})
		t.Run(tt.name+", then an absolute entry", func(t *testing.T) {
			path := tt.path + ":" + realDir
			got, ok := opmock.Resolve(path)
			if !ok || got != tt.shellFinds {
				t.Fatalf("control: opmock.Resolve(%q) = %q, %v; want %q", path, got, ok, tt.shellFinds)
			}
			for _, name := range []string{"op", "docker"} {
				wantFound(t, name, []string{"PATH=" + path}, filepath.Join(realDir, name))
			}
		})
	}
}

// §2.3, rule 4: an empty name is ErrNotFound; so is a bare name when PATH is
// missing or empty. (An absolute name does not need PATH: see
// TestLookPathAbsoluteName.)
func TestLookPathEmptyNameAndMissingPath(t *testing.T) {
	root := t.TempDir()
	cwd := mkdir(t, filepath.Join(root, "repo"))
	writeExecutable(t, filepath.Join(cwd, "op"))
	dir := mkdir(t, filepath.Join(root, "bin"))
	writeExecutable(t, filepath.Join(dir, "op"))
	t.Chdir(cwd)

	// Control: `op` is an executable file in the working directory, so a
	// lookup that fell back to the working directory would find it.
	if got, ok := opmock.Resolve("."); !ok || got != "op" {
		t.Fatalf("control: opmock.Resolve(\".\") = %q, %v", got, ok)
	}

	t.Run("empty name", func(t *testing.T) {
		for _, env := range [][]string{nil, {}, {"PATH="}, {"PATH=."}, pathEnv(dir), pathEnv(cwd)} {
			wantError(t, "", env, procenv.ErrNotFound)
		}
	})
	t.Run("bare name without PATH", func(t *testing.T) {
		for _, env := range [][]string{nil, {}, {"HOME=/nonexistent"}, {"PATH"}, {"Path=" + dir}} {
			wantError(t, "op", env, procenv.ErrNotFound)
		}
	})
	t.Run("bare name with an empty PATH", func(t *testing.T) {
		wantError(t, "op", []string{"PATH="}, procenv.ErrNotFound)
		wantError(t, "op", []string{"PATH=" + dir, "PATH="}, procenv.ErrNotFound)
	})
	t.Run("the same name is found once PATH has the folder", func(t *testing.T) {
		wantFound(t, "op", pathEnv(dir), filepath.Join(dir, "op"))
	})
}

// §2.1: names are resolved only with the environment that is passed in.
// LookPath must never fall back to the PATH of its own process.
//
// The test sets the PATH of the test process (it does not read it) to a
// temporary directory that holds a dummy, so a fallback would find the dummy
// on every machine, also where no real `op` is installed (the container and
// CI). The dummy is not named `op` or `docker`.
func TestLookPathIgnoresProcessPath(t *testing.T) {
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "tool"))
	t.Setenv("PATH", dir)

	for _, env := range [][]string{nil, {}, {"HOME=/nonexistent"}, {"PATH="}, {"PATH"}} {
		wantError(t, "tool", env, procenv.ErrNotFound)
	}
	// Control: the dummy is reachable once the argument names the folder.
	wantFound(t, "tool", []string{"PATH=" + dir}, filepath.Join(dir, "tool"))
}

// §2.3, rule 7: with a PATH made only of absolute entries, LookPath agrees
// with opmock.Resolve. Tests of the hub rely on this: they predict with the op
// mock's helper where `op` resolves before the hub runs it (README §10, D20).
func TestLookPathMatchesOpmockResolve(t *testing.T) {
	m := opmock.New(t)
	dir := t.TempDir()
	empty := mkdir(t, filepath.Join(dir, "empty"))
	missing := filepath.Join(dir, "missing")
	other := mkdir(t, filepath.Join(dir, "other"))
	otherOp := writeExecutable(t, filepath.Join(other, "op"))
	notExec := mkdir(t, filepath.Join(dir, "not-exec"))
	writeFile(t, filepath.Join(notExec, "op"), 0o644)
	folder := mkdir(t, filepath.Join(dir, "folder"))
	mkdir(t, filepath.Join(folder, "op"))
	linkDir := symlink(t, m.BinDir(), filepath.Join(dir, "link"))

	tests := []struct {
		name    string
		entries []string
		want    string // "" means not found
	}{
		{"mock only", []string{m.BinDir()}, m.Path()},
		{"mock first", []string{m.BinDir(), other}, m.Path()},
		{"mock after folders without op", []string{empty, missing, m.BinDir(), other}, m.Path()},
		{"mock after unusable candidates", []string{notExec, folder, m.BinDir()}, m.Path()},
		{"another op first", []string{other, m.BinDir()}, otherOp},
		{"mock through a symlinked folder", []string{linkDir, m.BinDir()}, linkDir + "/op"},
		{"trailing slash", []string{m.BinDir() + "/"}, m.Path()},
		{"doubled slash", []string{strings.ReplaceAll(m.BinDir(), "/", "//")}, m.Path()},
		{"dot-dot element", []string{empty + "/../other", m.BinDir()}, otherOp},
		{"no op at all", []string{empty, missing, notExec, folder}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pathList := strings.Join(tt.entries, ":")
			resolved, ok := opmock.Resolve(pathList)
			got, err := procenv.LookPath("op", []string{"PATH=" + pathList})

			if tt.want == "" {
				if ok {
					t.Fatalf("opmock.Resolve(%q) = %q, want not found", pathList, resolved)
				}
				if !errors.Is(err, procenv.ErrNotFound) || got != "" {
					t.Fatalf("LookPath = %q, %v; want ErrNotFound", got, err)
				}
				return
			}
			if !ok || resolved != tt.want {
				t.Fatalf("opmock.Resolve(%q) = %q, %v; want %q", pathList, resolved, ok, tt.want)
			}
			if err != nil || got != resolved {
				t.Fatalf("LookPath = %q, %v; want the result of opmock.Resolve, %q", got, err, resolved)
			}
		})
	}

	t.Run("RequireFirstInPath predicts LookPath", func(t *testing.T) {
		env := m.Env([]string{"PATH=" + other + ":" + empty, "HOME=/nonexistent"})
		path, ok := procenv.Get(env, "PATH")
		if !ok {
			t.Fatal("the environment of the mock has no PATH")
		}
		m.RequireFirstInPath(t, path)
		wantFound(t, "op", env, m.Path())
	})
}

func TestGet(t *testing.T) {
	env := []string{
		"A=1",
		"EMPTY=",
		"A=2",
		"EQ=a=b=c",
		"NOEQUALS",
		"PATHX=x",
		"XPATH=y",
		"lower=l",
		"=odd",
		"",
		"A=3",
	}
	tests := []struct {
		key    string
		want   string
		wantOK bool
	}{
		{"A", "3", true}, // the last one wins, as in os/exec
		{"EMPTY", "", true},
		{"EQ", "a=b=c", true},
		{"NOEQUALS", "", false},
		{"PATH", "", false},
		{"LOWER", "", false},
		{"lower", "l", true},
		{"MISSING", "", false},
		{"A=1", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got, ok := procenv.Get(env, tt.key)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("Get(env, %q) = %q, %v; want %q, %v", tt.key, got, ok, tt.want, tt.wantOK)
			}
		})
	}
	t.Run("nil env", func(t *testing.T) {
		if got, ok := procenv.Get(nil, "PATH"); got != "" || ok {
			t.Fatalf("Get(nil, \"PATH\") = %q, %v; want \"\", false", got, ok)
		}
	})
	t.Run("last PATH wins", func(t *testing.T) {
		got, ok := procenv.Get([]string{"PATH=/a", "PATH=/b:/c", "HOME=/h"}, "PATH")
		if got != "/b:/c" || !ok {
			t.Fatalf("Get = %q, %v; want \"/b:/c\", true", got, ok)
		}
	})
}

// §2.3, rules 5 and 6.
func TestCleanPath(t *testing.T) {
	tests := []struct {
		name        string
		env         []string
		wantClean   []string
		wantRemoved []string // nil means that removed must be nil, not just empty
	}{
		{
			name:      "nil env gives an empty, non-nil clean",
			env:       nil,
			wantClean: []string{},
		},
		{
			name:      "empty env",
			env:       []string{},
			wantClean: []string{},
		},
		{
			name:      "no PATH: nothing is added",
			env:       []string{"HOME=/h", "TMPDIR=/t"},
			wantClean: []string{"HOME=/h", "TMPDIR=/t"},
		},
		{
			name:      "only absolute entries: unchanged",
			env:       []string{"HOME=/h", "PATH=/usr/bin:/bin:/opt/x", "LANG=C"},
			wantClean: []string{"HOME=/h", "PATH=/usr/bin:/bin:/opt/x", "LANG=C"},
		},
		{
			name:      "absolute entries keep their exact spelling",
			env:       []string{"PATH=/usr/bin/:/a//b:/a/x/..:/:/a/./b:/with space:/usr/bin/"},
			wantClean: []string{"PATH=/usr/bin/:/a//b:/a/x/..:/:/a/./b:/with space:/usr/bin/"},
		},
		{
			name:        "empty and relative entries are removed, the order is kept",
			env:         []string{"A=1", "PATH=:/a:.:bin:/b::./x:/c:", "B=2"},
			wantClean:   []string{"A=1", "PATH=/a:/b:/c", "B=2"},
			wantRemoved: []string{"", ".", "bin", "", "./x", ""},
		},
		{
			name:        "an entry removed twice is listed twice",
			env:         []string{"PATH=.:/a:.:..:~/bin:$HOME/bin"},
			wantClean:   []string{"PATH=/a"},
			wantRemoved: []string{".", ".", "..", "~/bin", "$HOME/bin"},
		},
		{
			name:        "leading empty entry",
			env:         []string{"PATH=:/a"},
			wantClean:   []string{"PATH=/a"},
			wantRemoved: []string{""},
		},
		{
			name:        "trailing empty entry",
			env:         []string{"PATH=/a:"},
			wantClean:   []string{"PATH=/a"},
			wantRemoved: []string{""},
		},
		{
			name:        "every entry removed: an empty PATH remains",
			env:         []string{"HOME=/h", "PATH=.::bin"},
			wantClean:   []string{"HOME=/h", "PATH="},
			wantRemoved: []string{".", "", "bin"},
		},
		{
			name:        "only separators",
			env:         []string{"PATH=::"},
			wantClean:   []string{"PATH="},
			wantRemoved: []string{"", "", ""},
		},
		{
			name:        "several PATH entries: the last one is cleaned and the result is one entry",
			env:         []string{"A=1", "PATH=.:/old:rel-old", "B=2", "PATH=/new:rel:/new2", "C=3"},
			wantClean:   []string{"A=1", "B=2", "PATH=/new:/new2", "C=3"},
			wantRemoved: []string{"rel"},
		},
		{
			name:      "several PATH entries, the last one clean: removed is nil",
			env:       []string{"PATH=.:rel", "PATH=", "A=1", "PATH=/new"},
			wantClean: []string{"A=1", "PATH=/new"},
		},
		{
			name: "other variables are copied as they are",
			env: []string{
				"Path=.:rel", "path=.", "XPATH=.:", "PATHX=:", "MANPATH=:/usr/share/man",
				"NOEQUALS", "PATH", "", "=odd", "DUP=1", "DUP=2", "EMPTY=", "PATH=/a:.",
			},
			wantClean: []string{
				"Path=.:rel", "path=.", "XPATH=.:", "PATHX=:", "MANPATH=:/usr/share/man",
				"NOEQUALS", "PATH", "", "=odd", "DUP=1", "DUP=2", "EMPTY=", "PATH=/a",
			},
			wantRemoved: []string{"."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := slices.Clone(tt.env)
			clean, removed := procenv.CleanPath(tt.env)

			if clean == nil {
				t.Fatal("clean is nil")
			}
			if !slices.Equal(clean, tt.wantClean) {
				t.Errorf("clean = %q, want %q", clean, tt.wantClean)
			}
			if tt.wantRemoved == nil {
				if removed != nil {
					t.Errorf("removed = %q, want nil", removed)
				}
			} else if !slices.Equal(removed, tt.wantRemoved) {
				t.Errorf("removed = %q, want %q", removed, tt.wantRemoved)
			}
			if !slices.Equal(tt.env, before) || (tt.env == nil) != (before == nil) {
				t.Errorf("CleanPath changed its argument: %q, was %q", tt.env, before)
			}

			// Cleaning again changes nothing and removes nothing.
			again, removedAgain := procenv.CleanPath(clean)
			if !slices.Equal(again, clean) {
				t.Errorf("CleanPath(clean) = %q, want %q", again, clean)
			}
			// An empty PATH is the one value that still has an (empty) entry;
			// see TestCleanPathEmptyValue.
			if value, ok := procenv.Get(clean, "PATH"); ok && value == "" {
				return
			}
			if removedAgain != nil {
				t.Errorf("CleanPath(clean) removed %q, want nil", removedAgain)
			}
		})
	}
}

// The design notes do not say what removed is for "PATH=" (an empty value).
// §2.3 splits PATH at ":" and names no exception, so the empty value is read
// as one empty entry, which is how a child treats it (it searches the working
// directory). removed therefore reports it, although the value stays the same.
// Reading it as "no entries" instead (removed == nil) is a one-line change in
// CleanPath.
func TestCleanPathEmptyValue(t *testing.T) {
	clean, removed := procenv.CleanPath([]string{"HOME=/h", "PATH="})
	if want := []string{"HOME=/h", "PATH="}; !slices.Equal(clean, want) {
		t.Errorf("clean = %q, want %q", clean, want)
	}
	if want := []string{""}; !slices.Equal(removed, want) {
		t.Errorf("removed = %q, want %q", removed, want)
	}
}

// clean must not share memory with env: the hub keeps using both.
func TestCleanPathDoesNotAliasItsArgument(t *testing.T) {
	for _, env := range [][]string{
		{"HOME=/h", "PATH=/a:/b", "LANG=C"}, // nothing to remove
		{"HOME=/h", "PATH=/a:.", "LANG=C"},
		{"HOME=/h", "LANG=C"}, // no PATH
	} {
		// Spare capacity, so that an append to env could show up in clean.
		env = append(make([]string, 0, len(env)+4), env...)
		before := slices.Clone(env)

		clean, _ := procenv.CleanPath(env)
		for i := range clean {
			clean[i] = "CHANGED=1"
		}
		_ = append(clean, "APPENDED=1")
		if !slices.Equal(env, before) {
			t.Errorf("writing to clean changed env: %q, was %q", env, before)
		}

		clean, _ = procenv.CleanPath(env)
		want := slices.Clone(clean)
		for i := range env {
			env[i] = "CHANGED=1"
		}
		_ = append(env, "APPENDED=1")
		if !slices.Equal(clean, want) {
			t.Errorf("writing to env changed clean: %q, was %q", clean, want)
		}
	}
}

// §2.1: the hub resolves names with the cleaned environment and hands the same
// environment to its children. Cleaning must not change where a name resolves.
func TestCleanPathKeepsResolution(t *testing.T) {
	root := t.TempDir()
	cwd := mkdir(t, filepath.Join(root, "repo"))
	writeExecutable(t, filepath.Join(cwd, "op"))
	writeExecutable(t, filepath.Join(cwd, "bin", "op"))
	writeExecutable(t, filepath.Join(cwd, "only-here"))
	first := mkdir(t, filepath.Join(root, "first"))
	second := mkdir(t, filepath.Join(root, "second"))
	writeExecutable(t, filepath.Join(first, "op"))
	writeExecutable(t, filepath.Join(second, "op"))
	writeExecutable(t, filepath.Join(second, "docker"))
	t.Chdir(cwd)

	envs := [][]string{
		{"PATH=.:bin::" + first + ":./bin:" + second + ":"},
		{"PATH=" + second + "::" + first},
		{"PATH=.::bin"},
		{"PATH="},
		{"HOME=/nonexistent"},
		{"PATH=" + first, "PATH=.:" + second},
	}
	for _, env := range envs {
		clean, _ := procenv.CleanPath(env)
		for _, name := range []string{"op", "docker", "only-here", "missing", "", "./op", filepath.Join(first, "op")} {
			got, err := procenv.LookPath(name, env)
			gotClean, errClean := procenv.LookPath(name, clean)
			if got != gotClean || !errors.Is(errClean, err) {
				t.Errorf("LookPath(%q) with %q = %q, %v; with the cleaned %q = %q, %v", name, env, got, err, clean, gotClean, errClean)
			}
		}
	}

	// The shape the hub uses: the mixed PATH resolves to the first absolute
	// entry, before and after cleaning.
	env := envs[0]
	clean, removed := procenv.CleanPath(env)
	wantFound(t, "op", env, filepath.Join(first, "op"))
	wantFound(t, "op", clean, filepath.Join(first, "op"))
	wantFound(t, "docker", clean, filepath.Join(second, "docker"))
	wantError(t, "only-here", clean, procenv.ErrNotFound)
	if want := []string{".", "bin", "", "./bin", ""}; !slices.Equal(removed, want) {
		t.Errorf("removed = %q, want %q", removed, want)
	}
	if want := []string{"PATH=" + first + ":" + second}; !slices.Equal(clean, want) {
		t.Errorf("clean = %q, want %q", clean, want)
	}
}
