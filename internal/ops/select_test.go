package ops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// TestRootProblem: every reason of FindRoot, with the advice for a command
// that has --root and for one that has not (init, doctor): the second never
// names --root, which those commands refuse.
func TestRootProblem(t *testing.T) {
	root := repoRoot(t)
	g := fakegit.New(t)
	g.SetExit(128, "")
	withGit := g.Env(baseEnv(t.TempDir()))
	g.RequireFirstInPath(t, pathOf(withGit))
	expired, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()

	for _, tt := range []struct {
		name string
		ctx  context.Context
		env  []string
		dir  string
		// The lines, without the prefix.
		with, without string
	}{
		{
			"no git", context.Background(), []string{"PATH=" + t.TempDir()}, root,
			"git is not in PATH; use --root",
			"git is not in PATH; install git or fix PATH",
		},
		{
			"no working directory", context.Background(), withGit, "",
			"cannot find the working directory to look for the repository root; use --root",
			"cannot find the working directory to look for the repository root; run inside a git repository",
		},
		{
			"git too slow", expired, withGit, root,
			"git rev-parse --show-toplevel did not finish in time; use --root",
			"git rev-parse --show-toplevel did not finish in time; run inside a git repository",
		},
		{
			"no repo", context.Background(), withGit, root,
			"the repository root could not be found with git rev-parse --show-toplevel; run inside a git repository or use --root",
			"the repository root could not be found with git rev-parse --show-toplevel; run inside a git repository",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var o output
			got, problem := FindRoot(tt.ctx, o.options(tt.env, tt.dir), "")
			if got != "" || problem == nil {
				t.Fatalf("FindRoot = %q, %v; want a problem", got, problem)
			}
			if line := problem.withRootFlag(); line != tt.with {
				t.Errorf("with --root: %q, want %q", line, tt.with)
			}
			if line := problem.withoutRootFlag(); line != tt.without {
				t.Errorf("without --root: %q, want %q", line, tt.without)
			}
		})
	}
}

// TestSelect: the targets of a selection (§7.1): the directories of the keys
// of the current definitions, and those whose meta.json has the root (and the
// name); a key of a definition without a directory is a target with no Dir;
// All takes every directory, without a repo.
func TestSelect(t *testing.T) {
	home := stateHome(t)
	root := repoRoot(t)
	ghKey := writeConfig(t, root, "gh", execConfig)
	linKey := writeConfig(t, root, "lin", execConfig)
	writeConfig(t, root, "help", execConfig)
	writeConfig(t, root, "bad", "[upstream]\n")

	openDir(t, home, ghKey) // the current gh, no record
	byRecord := openDir(t, home, keyA)
	writeMeta(t, byRecord, newMeta(root, "gh", "exec", 4242, upstreamNone()))
	otherName := openDir(t, home, keyB)
	writeMeta(t, otherName, newMeta(root, "sl", "exec", 4242, upstreamNone()))
	otherRoot := openDir(t, home, keyC)
	writeMeta(t, otherRoot, newMeta("/elsewhere", "gh", "exec", 4242, upstreamNone()))
	openDir(t, home, keyD) // no record, no definition

	sel := func(s Selection) *Targets {
		t.Helper()
		var o output
		targets, problem := Select(context.Background(), o.options(baseEnv(home), ""), s)
		if problem != "" {
			t.Fatalf("Select(%+v) = %q", s, problem)
		}
		return targets
	}
	keys := func(targets *Targets) string {
		var k []string
		for _, target := range targets.List {
			k = append(k, target.Key)
		}
		return strings.Join(k, " ")
	}
	sorted := func(k ...string) string {
		s := slices.Clone(k)
		slices.Sort(s)
		return strings.Join(s, " ")
	}

	t.Run("one name", func(t *testing.T) {
		got := sel(Selection{Root: root, Name: "gh"})
		if want := sorted(ghKey, keyA); keys(got) != want {
			t.Errorf("targets = %s, want %s", keys(got), want)
		}
		if len(got.Configs) != 1 || got.Configs[0].Key != ghKey || got.ConfigFailed() {
			t.Errorf("configs = %+v", got.Configs)
		}
		for _, target := range got.List {
			if target.Name != "gh" || target.Dir == nil {
				t.Errorf("target = %+v", target)
			}
		}
	})
	t.Run("every name", func(t *testing.T) {
		got := sel(Selection{Root: root})
		// lin has no directory: a target with no Dir, at its key's path.
		if want := sorted(ghKey, linKey, keyA, keyB); keys(got) != want {
			t.Errorf("targets = %s, want %s", keys(got), want)
		}
		for _, target := range got.List {
			if target.Key == linKey && (target.Dir != nil || target.Path != filepath.Join(home, "mcp-repo-relay", linKey) || target.Current == nil) {
				t.Errorf("target of lin = %+v", target)
			}
		}
		if !got.ConfigFailed() || strings.Join(got.Ignored, " ") != "help.toml" {
			t.Errorf("ignored = %q, failed = %v", got.Ignored, got.ConfigFailed())
		}
	})
	t.Run("all", func(t *testing.T) {
		got := sel(Selection{All: true})
		if want := sorted(ghKey, keyA, keyB, keyC, keyD); keys(got) != want {
			t.Errorf("targets = %s, want %s", keys(got), want)
		}
		if got.Root != "" || len(got.Configs) != 0 {
			t.Errorf("all read a repo: %+v", got)
		}
	})
	t.Run("all reads no record", func(t *testing.T) {
		for _, target := range sel(Selection{All: true}).List {
			if target.Meta != nil || target.MetaErr != nil || target.Name != "" {
				t.Errorf("all read the record of %s: %+v", target.Key, target)
			}
		}
	})
	t.Run("unassigned", func(t *testing.T) {
		// A directory that cannot be used, and one whose meta.json cannot be
		// used, are told apart from the selection when no current key selects
		// them; a current key whose meta.json cannot be used is selected, with
		// MetaErr.
		home := stateHome(t)
		root := repoRoot(t)
		ghKey := writeConfig(t, root, "gh", execConfig)
		cur := openDir(t, home, ghKey)
		writeRecordFile(t, cur, "meta.json", []byte("not json"))
		bad := openDir(t, home, keyA)
		if err := os.Chmod(bad.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		broken := openDir(t, home, keyB)
		writeRecordFile(t, broken, "meta.json", []byte("not json"))
		var o output
		got, problem := Select(context.Background(), o.options(baseEnv(home), ""), Selection{Root: root, Name: "gh"})
		if problem != "" {
			t.Fatal(problem)
		}
		if len(got.List) != 1 || got.List[0].Key != ghKey || got.List[0].MetaErr == nil || got.List[0].Meta != nil {
			t.Errorf("list = %+v", got.List)
		}
		if len(got.Unassigned) != 2 || got.Unassigned[0].Key != keyA || got.Unassigned[0].Err == nil || got.Unassigned[1].Key != keyB || got.Unassigned[1].MetaErr == nil {
			t.Errorf("unassigned = %+v", got.Unassigned)
		}
	})
	t.Run("root problems", func(t *testing.T) {
		var o output
		_, problem := Select(context.Background(), o.options(baseEnv(home), ""), Selection{Root: filepath.Join(root, "missing")})
		if !strings.HasPrefix(problem, "cannot use the root ") || !strings.HasSuffix(problem, ": it does not exist") {
			t.Errorf("problem = %q", problem)
		}
		_, problem = Select(context.Background(), o.options([]string{"XDG_STATE_HOME=" + home}, root), Selection{})
		if problem != "git is not in PATH; use --root" {
			t.Errorf("problem = %q", problem)
		}
	})
	t.Run("no repo", func(t *testing.T) {
		g := fakegit.New(t)
		g.SetExit(128, "")
		env := g.Env(baseEnv(home))
		g.RequireFirstInPath(t, pathOf(env))
		var o output
		_, problem := Select(context.Background(), o.options(env, root), Selection{})
		if problem != "the repository root could not be found with git rev-parse --show-toplevel; run inside a git repository or use --root" {
			t.Errorf("problem = %q", problem)
		}
	})
	t.Run("unlisted definitions", func(t *testing.T) {
		dir := filepath.Join(root, ".config", "mcp-repo-relay")
		if err := os.Chmod(dir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		if _, err := os.ReadDir(dir); err == nil {
			t.Skip("the folder can be listed without permission (root)")
		}
		configs, _ := ReadConfigs(root, "")
		if len(configs) != 1 || strings.Join(configs[0].Problems, "") != "cannot list the server definitions: permission denied" {
			t.Errorf("configs = %+v", configs)
		}
	})
}
