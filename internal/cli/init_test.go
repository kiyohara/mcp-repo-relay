package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// TestParseInit: the command line of init: the preset first, no flag but
// --help; the mistakes end with ExitError and the usage, and never quote an
// argument.
func TestParseInit(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args    []string
		name    string
		code    int
		ok      bool
		problem string
	}{
		{args: []string{"github"}, name: "github", ok: true},
		// Not a preset: init itself says so (with the list), not the parse.
		{args: []string{"nope"}, name: "nope", ok: true},
		{args: []string{""}, name: "", ok: true},
		{args: nil, code: ExitError, problem: "init: a preset is needed"},
		{args: []string{"github", "extra"}, code: ExitError, problem: "init: unexpected arguments"},
		{args: []string{"--force", "github"}, code: ExitError, problem: "init: the flags are not valid"},
		{args: []string{"github", "--force"}, code: ExitError, problem: "init: the flags are not valid"},
		{args: []string{"--root", "/r"}, code: ExitError, problem: "init: the flags are not valid"},
		{args: []string{"--help"}, code: ExitOK},
		{args: []string{"github", "-h"}, code: ExitOK},
	} {
		var stderr bytes.Buffer
		name, code, ok := parseInit(tt.args, &stderr)
		if ok != tt.ok || code != tt.code || name != tt.name {
			t.Errorf("parseInit(%q) = %q, %d, %v; want %q, %d, %v (stderr %q)", tt.args, name, code, ok, tt.name, tt.code, tt.ok, stderr.String())
			continue
		}
		switch {
		case ok:
			if stderr.Len() != 0 {
				t.Errorf("parseInit(%q) wrote %q", tt.args, stderr.String())
			}
		case code == ExitOK:
			if stderr.String() != initUsage() {
				t.Errorf("parseInit(%q) wrote %q, want the usage", tt.args, stderr.String())
			}
		default:
			if stderr.String() != errorPrefix+tt.problem+"\n"+initUsage() {
				t.Errorf("parseInit(%q) wrote %q, want %q and the usage", tt.args, stderr.String(), tt.problem)
			}
		}
	}
	if !strings.HasPrefix(initUsage(), "Usage:\n  mcp-repo-relay init <preset>\n") || !strings.HasSuffix(initUsage(), "Presets: "+strings.Join(preset.Names(), ", ")+"\n") {
		t.Errorf("the usage of init is %q", initUsage())
	}
	var stderr bytes.Buffer
	if _, _, ok := parseInit([]string{"github", "--token=github_pat_dummy_flag"}, &stderr); ok || strings.Contains(stderr.String(), "github_pat_dummy") {
		t.Errorf("parseInit wrote %q", stderr.String())
	}
}

// TestInitCommand: init runs as main runs it, with the environment of the
// process: git (the fake, found in its PATH) finds the repo root of the
// working directory, and runs once; the template is written, and the next
// steps are on stdout. An unknown preset ends with 1, and runs no git.
func TestInitCommand(t *testing.T) {
	t.Parallel()
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := fakegit.New(t)
	g.SetToplevel(root)
	env := g.Env([]string{"PATH=/usr/bin:/bin", "XDG_STATE_HOME=" + opsHome(t)})
	g.RequireFirstInPath(t, pathOf(env))

	p := startOps(t, env, root, hubRoleArg, "init", "nope")
	if code := p.wait(t); code != ExitError || p.stdout.String() != "" || p.stderr.String() != "mcp-repo-relay: init: unknown preset; the presets are: "+strings.Join(preset.Names(), ", ")+"\n" {
		t.Errorf("init nope = %d, stdout %q, stderr %q", code, p.stdout.String(), p.stderr.String())
	}
	if calls := g.Calls(); len(calls) != 0 {
		t.Errorf("init nope ran git: %v", calls)
	}

	p = startOps(t, env, root, hubRoleArg, "init", "github")
	if code := p.wait(t); code != ExitOK || p.stderr.String() != "" {
		t.Errorf("init github = %d, stderr %q", code, p.stderr.String())
	}
	final := filepath.Join(root, ".config", "mcp-repo-relay", "github.toml.example")
	if !strings.HasPrefix(p.stdout.String(), `wrote "`+final+`"`+"\n") {
		t.Errorf("stdout = %q", p.stdout.String())
	}
	data, err := os.ReadFile(final)
	if want, _ := preset.Example("github"); err != nil || !bytes.Equal(data, want) {
		t.Errorf("the template was not written: %v", err)
	}
	calls := g.Calls()
	if len(calls) != 1 || !slices.Equal(calls[0].Args, []string{"rev-parse", "--show-toplevel"}) {
		t.Errorf("git calls = %v, want one rev-parse --show-toplevel", calls)
	}
}
