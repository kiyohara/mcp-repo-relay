package preset_test

import (
	"bytes"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// specPath is chapter 5 of the specification, from the folder of this package
// (the working directory of go test and of scripts/test-darwin.sh).
const specPath = "../../docs/dev/spec/05-config.md"

// specGitHubExample returns the code block of the example of github.toml in
// spec §5.2: the first block of TOML after the heading of §5.2.
func specGitHubExample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	section := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "## 5.2 ") })
	if section < 0 {
		t.Fatal("the specification has no section 5.2")
	}
	start := -1
	for i := section + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			break
		}
		if lines[i] == "```toml" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatal("section 5.2 of the specification has no TOML block")
	}
	end := slices.Index(lines[start:], "```")
	if end < 0 {
		t.Fatal("the TOML block of section 5.2 of the specification does not end")
	}
	return []byte(strings.Join(lines[start:start+end], "\n") + "\n")
}

// headers returns the [inject.headers] of c as name and raw value.
func headers(c *config.Config) [][2]string {
	var out [][2]string
	for _, h := range c.Headers {
		out = append(out, [2]string{h.Name, h.Value.String()})
	}
	return out
}

// header returns the raw value of the header name of c ("" and false when
// there is none), comparing the names as HTTP does.
func header(c *config.Config, name string) (string, bool) {
	for _, h := range c.Headers {
		if http.CanonicalHeaderKey(h.Name) == http.CanonicalHeaderKey(name) {
			return h.Value.String(), true
		}
	}
	return "", false
}

// TestGitHubExample: the template of the GitHub preset passes the checks of a
// server definition as it is, with its placeholder (memo §2.4; nothing runs
// op), and is the definition of the example of spec §5.2: the same
// upstream, secrets, headers (the allowlist of 16 tools, in the same order)
// and environment. A change to one of them that is not made to the other
// fails here.
func TestGitHubExample(t *testing.T) {
	t.Parallel()
	data, ok := preset.Example("github")
	if !ok {
		t.Fatal(`Example("github") = false`)
	}
	got, err := config.Parse(data, "github.toml.example")
	if err != nil {
		t.Fatalf("the template is not a valid definition:\n%v", err)
	}
	want, err := config.Parse(specGitHubExample(t), "05-config.md")
	if err != nil {
		t.Fatalf("the example of section 5.2 of the specification is not a valid definition:\n%v", err)
	}

	if g, w := got.Upstream, want.Upstream; g.Kind != w.Kind || g.Image != w.Image || g.Port != w.Port || g.Path != w.Path || g.ReadyPath != w.ReadyPath || g.ReadyTimeout != w.ReadyTimeout || !slices.Equal(templates(g.Args), templates(w.Args)) {
		t.Errorf("upstream = %+v, want that of the specification %+v", g, w)
	}
	if got.Upstream.Kind != config.KindDocker || got.Upstream.Image == "" {
		t.Errorf("upstream = %+v, want a docker image", got.Upstream)
	}
	if len(got.Secrets) != len(want.Secrets) {
		t.Errorf("secrets = %q, want those of the specification %q", got.Secrets, want.Secrets)
	}
	for name, ref := range want.Secrets {
		if got.Secrets[name] != ref {
			t.Errorf("secret %s = %q, want that of the specification %q", name, got.Secrets[name], ref)
		}
	}
	// The placeholder passes the check of the form of an op:// reference.
	ref := got.Secrets["GITHUB_TOKEN"]
	if !strings.HasPrefix(ref, "op://") {
		t.Errorf("GITHUB_TOKEN = %q, want an op:// reference", ref)
	}
	if err := (&secret.OpProvider{}).Check(ref); err != nil {
		t.Errorf("the reference of GITHUB_TOKEN does not pass the check of op: %v", err)
	}
	if g, w := headers(got), headers(want); !slices.Equal(g, w) {
		t.Errorf("headers = %q, want those of the specification %q", g, w)
	}
	if len(got.Env) != 0 || len(want.Env) != 0 {
		t.Errorf("env = %v (specification %v), want none", got.Env, want.Env)
	}

	// The allowlist: 16 tools, read from the specification line by line, not taken
	// from the template.
	tools, ok := header(got, "X-MCP-Tools")
	if !ok {
		t.Fatal("the template has no X-MCP-Tools")
	}
	specTools := specToolsLine(t)
	if tools != specTools {
		t.Errorf("X-MCP-Tools = %q, want that of the specification %q", tools, specTools)
	}
	if n := len(strings.Split(tools, ",")); n != 16 {
		t.Errorf("X-MCP-Tools has %d tools, want 16", n)
	}
	if v, ok := header(got, "Authorization"); !ok || v != "Bearer ${secrets.GITHUB_TOKEN}" {
		t.Errorf("Authorization = %q, %v", v, ok)
	}
	// Neither X-MCP-Toolsets (joined with the allowlist) nor an active
	// X-MCP-Readonly: the parsed headers are looked at, since the comments
	// name both.
	for _, name := range []string{"X-MCP-Toolsets", "X-MCP-Readonly"} {
		if _, ok := header(got, name); ok {
			t.Errorf("the template sets %s", name)
		}
	}
}

// specToolsLine returns the value of the line "X-MCP-Tools" of the TOML
// block of spec §5.2, cut from the text of the line.
func specToolsLine(t *testing.T) string {
	t.Helper()
	for _, l := range strings.Split(string(specGitHubExample(t)), "\n") {
		if !strings.HasPrefix(l, `"X-MCP-Tools"`) {
			continue
		}
		_, value, ok := strings.Cut(l, "=")
		value = strings.TrimSpace(value)
		if !ok || len(value) < 2 || value[0] != '"' || value[len(value)-1] != '"' {
			t.Fatalf("the line of X-MCP-Tools of the specification is not of the form expected: %q", l)
		}
		return value[1 : len(value)-1]
	}
	t.Fatal("the TOML block of section 5.2 of the specification has no line of X-MCP-Tools")
	return ""
}

func templates(ts []config.Template) []string {
	var out []string
	for _, x := range ts {
		out = append(out, x.String())
	}
	return out
}

// TestNames: every preset is a server name that is not reserved (memo §2.1:
// init never makes a reserved name), the names are sorted, and each has its
// template.
func TestNames(t *testing.T) {
	t.Parallel()
	names := preset.Names()
	if !slices.Contains(names, "github") {
		t.Errorf("Names() = %q, want github among them", names)
	}
	if !slices.IsSorted(names) {
		t.Errorf("Names() = %q, not sorted", names)
	}
	for _, n := range names {
		if !state.ValidName(n) {
			t.Errorf("the preset %q is not a server name", n)
		}
		if slices.Contains(state.Reserved, n) {
			t.Errorf("the preset %q is a reserved name", n)
		}
		if data, ok := preset.Example(n); !ok || len(data) == 0 {
			t.Errorf("Example(%q) = %d bytes, %v", n, len(data), ok)
		}
	}
}

// TestExampleUnknown: a name that is not a preset has no template, including
// names that would reach another file of the package.
func TestExampleUnknown(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "nope", "GitHub", "github.toml", "github.toml.example", "../preset/github", "./github", "github/", "*"} {
		if data, ok := preset.Example(name); ok || data != nil {
			t.Errorf("Example(%q) = %d bytes, %v; want none", name, len(data), ok)
		}
	}
}

// TestExampleCopy: the bytes that Example returns are the caller's: changing
// them does not change what the next call returns.
func TestExampleCopy(t *testing.T) {
	t.Parallel()
	first, _ := preset.Example("github")
	want := bytes.Clone(first)
	for i := range first {
		first[i] = 'x'
	}
	if second, _ := preset.Example("github"); !bytes.Equal(second, want) {
		t.Error("changing the bytes of Example changed the template")
	}
}
