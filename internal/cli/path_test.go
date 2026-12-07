package cli

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// Tests of the completion of PATH at the entry of relay mode and of the hub
// subcommand (README §5.1, D20; docs/design/m3-lifecycle.md §8, §11.5). The
// process under test runs in the cli-test-completing role, with completeDirs
// set to directories below the test's t.TempDir(): never the directories of
// production, which on a developer's Mac hold the real op, docker and git.
//
// A directory that should serve a name holds a symbolic link to the test
// double (its script is used from the repository checkout, and does not look
// at its own path). The doubles' RequireFirstInPath compares the exact path,
// which is the link's here, so these tests check such a PATH with the
// doubles' Resolve and the target of the link instead (requireLinkFirst).
// Where the double comes first in PATH, RequireFirstInPath checks it as
// everywhere else, on the completed PATH.

// linkDir returns a new directory below t.TempDir() with a symbolic link
// name -> target for each entry of links.
func linkDir(t *testing.T, links map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	requireNoSeparator(t, dir)
	return dir
}

// decoyDir returns a new directory below t.TempDir() with an executable op,
// git and docker that only append their path to the file record and exit
// with status 97. A test puts it after the doubles, and checks that record
// was never written.
func decoyDir(t *testing.T) (dir, record string) {
	t.Helper()
	dir = t.TempDir()
	record = filepath.Join(t.TempDir(), "decoy-calls.log")
	if strings.ContainsAny(record, "'\n") {
		t.Fatalf("the record path %q cannot be quoted in the script", record)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$0\" >> '" + record + "'\nexit 97\n"
	for _, name := range []string{"op", "git", "docker"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	requireNoSeparator(t, dir)
	return dir, record
}

// requireNoDecoyCalls fails the test if a decoy of decoyDir ran.
func requireNoDecoyCalls(t *testing.T, record string) {
	t.Helper()
	data, err := os.ReadFile(record)
	switch {
	case err == nil:
		t.Errorf("a decoy in the added directory ran:\n%s", data)
	case !errors.Is(err, fs.ErrNotExist):
		t.Errorf("reading the record of the decoys: %v", err)
	}
}

// requireNoSeparator fails the test if dir cannot be one entry of PATH (the
// completing role splits its argument at ":").
func requireNoSeparator(t *testing.T, dir string) {
	t.Helper()
	if strings.Contains(dir, ":") {
		t.Fatalf("the directory %q has a %q", dir, ":")
	}
}

// withPath returns env without its PATH entries, and with "PATH=" + p for
// each of paths at the end.
func withPath(env []string, paths ...string) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "PATH=") })
	for _, p := range paths {
		env = append(env, "PATH="+p)
	}
	return env
}

// completedPath is the PATH that the process under test uses when it gets
// env and completes it with dirs: completed, then cleaned (D20, D29).
func completedPath(env, dirs []string) string {
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, dirs))
	return pathOf(clean)
}

// requireLinkFirst checks, before anything runs, that resolve (the Resolve
// of a test double) finds nothing in the PATH of env as the process under
// test cleans it, and finds link in the PATH that it completes with dirs,
// and that link points to target, the double.
func requireLinkFirst(t *testing.T, resolve func(string) (string, bool), env, dirs []string, link, target string) {
	t.Helper()
	clean, _ := procenv.CleanPath(env)
	if found, ok := resolve(pathOf(clean)); ok {
		t.Fatalf("%s resolves to %s before the completion; the test needs it to come from the added directory", filepath.Base(link), found)
	}
	found, ok := resolve(completedPath(env, dirs))
	if !ok || found != link {
		t.Fatalf("%s resolves to %q (found %v) after the completion, want %s", filepath.Base(link), found, ok, link)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("%s points to %q (%v), want the double %s", link, got, err, target)
	}
}

// startCompletingRelay starts a relay process for relayName in the root of f
// in the cli-test-completing role with dirs, and env.
func (f *relayFixture) startCompletingRelay(dirs, env []string) *relayProc {
	f.t.Helper()
	cmd := exec.Command(f.exe, completingRoleArg, strings.Join(dirs, ":"), relayRoleArg, relayName)
	cmd.Env = env
	cmd.Dir = f.root
	return startRelayCmd(f.t, cmd, false)
}

// requireRelayFlow runs initialize and tools/call of the echo tool through
// p, whose hub reads the token with the op mock, and ends p with ExitOK.
func requireRelayFlow(t *testing.T, p *relayProc) {
	t.Helper()
	result(t, p.call(1, "initialize", initializeParams("2025-06-18")))
	p.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	requireEcho(t, result(t, p.call(2, "tools/call", map[string]any{"name": fakeupstream.ToolName, "arguments": map[string]any{}})))
	p.closeStdin()
	p.requireExit(ExitOK)
}

// TestRelayCompletesPath: relay mode completes the PATH that it gets with
// completeDirs, finds git there, and passes the completed environment to
// the hub, which finds op there (§11.5 (2) for relay mode). PATH has neither:
// an empty directory, no PATH at all, or an empty PATH. A duplicated "PATH="
// cannot reach a child through os/exec, which keeps the last one only
// (TestCompletePath in internal/procenv has it).
func TestRelayCompletesPath(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		paths func(t *testing.T) []string
	}{
		{"empty directory", func(t *testing.T) []string { return []string{t.TempDir()} }},
		{"no PATH", func(*testing.T) []string { return nil }},
		{"empty PATH", func(*testing.T) []string { return []string{""} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newRelayFixture(t, config.KindExec, fixtureOptions{})
			added := linkDir(t, map[string]string{"git": f.git.Path(), "op": f.op.Path()})
			dirs := []string{added}
			env := withPath(f.git.Env(f.op.Env([]string{"HOME=" + f.home, "XDG_STATE_HOME=" + f.stateHome, "TMPDIR=" + f.tmpDir})), tt.paths(t)...)
			requireLinkFirst(t, fakegit.Resolve, env, dirs, filepath.Join(added, "git"), f.git.Path())
			requireLinkFirst(t, opmock.Resolve, env, dirs, filepath.Join(added, "op"), f.op.Path())

			p := f.startCompletingRelay(dirs, env)
			requireRelayFlow(t, p)
			if n := len(f.git.Calls()); n != 1 {
				t.Errorf("git was run %d times, want 1", n)
			}
			if n := len(f.op.ReadCalls()); n != 1 {
				t.Errorf("op read was called %d times, want 1", n)
			}
		})
	}
}

// TestRelayCompletesPathAtTheEnd: the added directory comes after what PATH
// has (§11.5 (1)). PATH has the doubles first; the added directory has
// decoys of op, git and docker, which never run.
func TestRelayCompletesPathAtTheEnd(t *testing.T) {
	t.Parallel()
	f := newRelayFixture(t, config.KindExec, fixtureOptions{})
	decoys, record := decoyDir(t)
	dirs := []string{decoys}
	env := f.env()
	path := completedPath(env, dirs)
	if !strings.HasSuffix(path, ":"+decoys) {
		t.Fatalf("the completed PATH %q does not end with the added directory", path)
	}
	f.git.RequireFirstInPath(t, path)
	f.op.RequireFirstInPath(t, path)

	p := f.startCompletingRelay(dirs, env)
	requireRelayFlow(t, p)
	requireNoDecoyCalls(t, record)
	if n := len(f.git.Calls()); n != 1 {
		t.Errorf("git was run %d times, want 1", n)
	}
	if n := len(f.op.ReadCalls()); n != 1 {
		t.Errorf("op read was called %d times, want 1", n)
	}
}

// pathHub is a hub of the hub tests whose token comes from the op mock, and
// whose upstream (the cli-test-upstream role) writes the PATH that it got to
// pathFile.
type pathHub struct {
	*hubSetup
	pathFile string
}

// pathHubSetup returns a pathHub in the cli-test-completing role with dirs,
// and an environment (of its own) whose PATH entries are paths.
func pathHubSetup(t *testing.T, op *opmock.Mock, dirs []string, paths ...string) *pathHub {
	t.Helper()
	const ref = "op://Vault/Item/token"
	s := newHubSetup(t, "")
	pathFile := filepath.Join(t.TempDir(), "upstream-path")
	text := strings.ReplaceAll(hubConfig, "@EXE@", strconv.Quote(s.exe))
	text = strings.ReplaceAll(text, "@ARGS@", `, "-pathfile", `+strconv.Quote(pathFile))
	envRef := `"env:` + tokenEnv + `"`
	if !strings.Contains(text, envRef) {
		t.Fatal("the definition has no env: reference to replace")
	}
	s.writeConfig(strings.Replace(text, envRef, `"`+ref+`"`, 1))
	op.SetSecret(ref, s.token)
	s.completeDirs = dirs
	s.environ = withPath(op.Env([]string{"HOME=" + s.dir}), paths...)
	return &pathHub{hubSetup: s, pathFile: pathFile}
}

// run starts the hub, waits until it is ready, checks that its upstream got
// the completed PATH (the hub passes what it completed to its children, not
// only uses it to look up names), stops the hub with SIGTERM, and returns its
// stderr; the hub must end with ExitOK.
func (h *pathHub) run(t *testing.T) string {
	t.Helper()
	stderr := runPathHub(t, h.hubSetup, func() {
		// Only whether it matches: the value is not shown.
		got, err := os.ReadFile(h.pathFile)
		switch {
		case err != nil:
			t.Errorf("the upstream wrote no PATH file: %v", err)
		case string(got) == upstreamNoPath:
			t.Errorf("the upstream got no PATH, want the completed one")
		case string(got) != "PATH="+completedPath(h.environ, h.completeDirs):
			t.Errorf("the upstream got a PATH other than the completed one")
		}
	})
	return stderr
}

// runPathHub starts the hub of s, waits until it is ready, runs ready (if not
// nil), stops it with SIGTERM, and returns its stderr; it must end with
// ExitOK.
func runPathHub(t *testing.T, s *hubSetup, ready func()) string {
	t.Helper()
	p := s.startReady()
	if ready != nil {
		ready()
	}
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code of the hub = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	p.requireClean()
	return p.stderr.String()
}

// pathCompletedLines returns the lines of stderr with msgPathCompleted.
func pathCompletedLines(stderr string) []string {
	var lines []string
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.Contains(line, msgPathCompleted) {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestHubCompletesPath: the hub subcommand completes the PATH that it gets
// with completeDirs, finds op there, and logs the added directory, and only
// that (§11.5 (2) for the hub). PATH has no op: an empty directory, no PATH
// at all, or an empty PATH.
func TestHubCompletesPath(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		paths func(t *testing.T) []string
	}{
		{"empty directory", func(t *testing.T) []string { return []string{t.TempDir()} }},
		{"no PATH", func(*testing.T) []string { return nil }},
		{"empty PATH", func(*testing.T) []string { return []string{""} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			op := opmock.New(t)
			added := linkDir(t, map[string]string{"op": op.Path()})
			paths := tt.paths(t)
			h := pathHubSetup(t, op, []string{added}, paths...)
			requireLinkFirst(t, opmock.Resolve, h.environ, h.completeDirs, filepath.Join(added, "op"), op.Path())

			stderr := h.run(t)
			requireOpRead(t, op)
			lines := pathCompletedLines(stderr)
			if len(lines) != 1 || !strings.Contains(lines[0], added) {
				t.Fatalf("lines with %q = %q, want one with %s; stderr:\n%s", msgPathCompleted, lines, added, stderr)
			}
			// The fixed list only: nothing else of PATH.
			for _, p := range paths {
				if p != "" && strings.Contains(stderr, p) {
					t.Errorf("stderr has the PATH entry %s:\n%s", p, stderr)
				}
			}
		})
	}
}

// TestHubCompletesPathAtTheEnd: the added directory comes after what PATH
// has (§11.5 (1)). PATH has the op mock first; the added directory has
// decoys, which never run.
func TestHubCompletesPathAtTheEnd(t *testing.T) {
	t.Parallel()
	decoys, record := decoyDir(t)
	op := opmock.New(t)
	h := pathHubSetup(t, op, []string{decoys}, op.BinDir())
	path := completedPath(h.environ, h.completeDirs)
	if !strings.HasSuffix(path, ":"+decoys) {
		t.Fatalf("the completed PATH %q does not end with the added directory", path)
	}
	op.RequireFirstInPath(t, path)

	stderr := h.run(t)
	requireNoDecoyCalls(t, record)
	requireOpRead(t, op)
	if lines := pathCompletedLines(stderr); len(lines) != 1 || !strings.Contains(lines[0], decoys) {
		t.Errorf("lines with %q = %q, want one with %s", msgPathCompleted, lines, decoys)
	}
}

// TestHubCompletedPathAddsNothing: a PATH that has the dirs already, as the
// one that a relay passes, gets nothing added, and the hub logs no line of
// the completion.
func TestHubCompletedPathAddsNothing(t *testing.T) {
	t.Parallel()
	op := opmock.New(t)
	added := linkDir(t, map[string]string{"op": op.Path()})
	empty := t.TempDir()
	h := pathHubSetup(t, op, []string{added}, empty+":"+added)
	if got, want := completedPath(h.environ, h.completeDirs), empty+":"+added; got != want {
		t.Fatalf("the completed PATH = %q, want %q", got, want)
	}
	if found, ok := opmock.Resolve(completedPath(h.environ, h.completeDirs)); !ok || found != filepath.Join(added, "op") {
		t.Fatalf("op resolves to %q (%v), want the link in %s", found, ok, added)
	}

	stderr := h.run(t)
	requireOpRead(t, op)
	if lines := pathCompletedLines(stderr); len(lines) != 0 {
		t.Errorf("lines with %q = %q, want none", msgPathCompleted, lines)
	}
}

// requireOpRead fails the test unless op read was called. It may be called
// more than once: startReady starts the hub again when the port of its
// upstream was taken, and every start reads the secret.
func requireOpRead(t *testing.T, op *opmock.Mock) {
	t.Helper()
	if len(op.ReadCalls()) == 0 {
		t.Error("op read was never called")
	}
}

// TestHubCompletesPathDocker: the hub of a docker upstream finds docker only
// in the added directory (the fake docker, through a link below t.TempDir()),
// and runs it there: the fake records the image check and the run. PATH is
// an empty directory, where docker resolves to nothing.
func TestHubCompletesPathDocker(t *testing.T) {
	t.Parallel()
	d := fakedocker.New(t)
	added := linkDir(t, map[string]string{"docker": d.Path()})
	s := newHubSetup(t, "")
	text := strings.ReplaceAll(relayDockerConfig, "@REF@", "env:"+tokenEnv)
	if strings.Contains(text, "@") {
		t.Fatal("the docker definition has a placeholder left")
	}
	s.writeConfig(text)
	s.completeDirs = []string{added}
	s.environ = withPath(d.Env([]string{"HOME=" + s.dir, tokenEnv + "=" + s.token}), t.TempDir())
	// The real docker must not be reached: nothing before the completion,
	// the link to the fake after it.
	requireLinkFirst(t, fakedocker.Resolve, s.environ, s.completeDirs, filepath.Join(added, "docker"), d.Path())

	stderr := runPathHub(t, s, nil)
	var inspected, ran bool
	for _, args := range d.Calls() {
		switch {
		case len(args) >= 2 && args[0] == "image" && args[1] == "inspect":
			inspected = true
		case len(args) >= 1 && args[0] == "run":
			ran = true
		}
	}
	if !inspected || !ran {
		t.Errorf("the fake docker saw image inspect: %v, run: %v; want both", inspected, ran)
	}
	if lines := pathCompletedLines(stderr); len(lines) != 1 || !strings.Contains(lines[0], added) {
		t.Errorf("lines with %q = %q, want one with %s", msgPathCompleted, lines, added)
	}
}

// TestDefaultCompleteDirs: the default of completeDirs is the list of D20, in
// its order. completeDirs itself is nil in the tests (TestMain).
func TestDefaultCompleteDirs(t *testing.T) {
	if want := []string{"/opt/homebrew/bin", "/usr/local/bin"}; !slices.Equal(defaultCompleteDirs(), want) {
		t.Errorf("defaultCompleteDirs() = %q, want %q (D20)", defaultCompleteDirs(), want)
	}
	if completeDirs != nil {
		t.Errorf("completeDirs = %q in the test process, want nil", completeDirs)
	}
}

// TestAddedPathDirs checks the list of the log line against
// procenv.CompletePath: the dirs it adds, in order, each once.
func TestAddedPathDirs(t *testing.T) {
	dirs := []string{"/a", "/b", "/a", "/c"}
	for _, env := range [][]string{
		nil,
		{"PATH="},
		{"PATH=/b"},
		{"PATH=/x", "PATH=/c:/b"},
		{"PATH=/a:/b:/c"},
		{"PATH=.::/b/"},
	} {
		got := addedPathDirs(env, dirs)
		var want []string
		before := strings.Split(pathOf(procenv.CompletePath(env, nil)), ":")
		for _, entry := range strings.Split(pathOf(procenv.CompletePath(env, dirs)), ":") {
			if !slices.Contains(before, entry) && !slices.Contains(want, entry) {
				want = append(want, entry)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("addedPathDirs(%q) = %q, want %q", env, got, want)
		}
	}
}
