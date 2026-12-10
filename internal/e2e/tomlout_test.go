package e2e

import (
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
)

// testTemplate is a small template of the form of the GitHub preset, with a
// placeholder reference (P2b passes preset.Example("github")).
const testTemplate = `# A template for the tests.
[upstream]
kind       = "docker"
image      = "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6"
args       = ["http"]
port       = 8082
ready_path = "/.well-known/oauth-protected-resource"

[secrets]
# Replace with your reference.
GITHUB_TOKEN = "op://<VAULT>/<ITEM>/<FIELD>" # placeholder

[inject.headers]
"Authorization" = "Bearer ${secrets.GITHUB_TOKEN}"
"X-MCP-Tools"   = "issue_read,issue_write"
`

// TestBuildConfig: whatever the reference holds, the definition reads back
// with exactly that reference, every other line is the template's, and the
// rest of the definition is what the template gives (§3.3).
func TestBuildConfig(t *testing.T) {
	base, err := config.Parse([]byte(testTemplate), "t")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{
		testRef,
		`op://a"b/c"d/e`,
		`op://a\b/c\\d/e\`,
		`op://a/b # not a comment/c`,
		`op://a/${secrets.GITHUB_TOKEN}/c`,
		`op://Vault/Item/section/field`,
		"op://ヴォールト/項目/フィールド",
		`op://a/b/c"""`,
		`op://a/b/cA`,
		"op://a/b/c ",
	} {
		out, err := BuildConfig([]byte(testTemplate), ref)
		if err != nil {
			t.Errorf("BuildConfig(%q): %v", ref, err)
			continue
		}
		got, err := config.Parse(out, "out")
		if err != nil {
			t.Errorf("the definition for %q does not parse", ref)
			continue
		}
		if got.Secrets["GITHUB_TOKEN"] != ref {
			t.Errorf("reference read back = %q, want %q", got.Secrets["GITHUB_TOKEN"], ref)
		}
		got.Secrets = base.Secrets
		if got.Upstream.Image != base.Upstream.Image || len(got.Headers) != len(base.Headers) {
			t.Errorf("the rest of the definition changed for %q", ref)
		}
		tl, ol := strings.Split(testTemplate, "\n"), strings.Split(string(out), "\n")
		if len(tl) != len(ol) {
			t.Fatalf("line count %d, want %d", len(ol), len(tl))
		}
		for i := range tl {
			if strings.HasPrefix(tl[i], "GITHUB_TOKEN") {
				if !strings.HasSuffix(ol[i], " # placeholder") || !strings.HasPrefix(ol[i], "GITHUB_TOKEN = \"") {
					t.Errorf("the entry line is %q", ol[i])
				}
				continue
			}
			if tl[i] != ol[i] {
				t.Errorf("line %d changed: %q, was %q", i+1, ol[i], tl[i])
			}
		}
	}
}

// TestBuildConfigRefusesOtherTemplates: a template that this function cannot
// change safely is refused, and the error shows nothing of the reference.
func TestBuildConfigRefusesOtherTemplates(t *testing.T) {
	two := strings.Replace(testTemplate, "[inject.headers]", "OTHER = \"op://a/b/c\"\n\n[inject.headers]", 1)
	literal := strings.Replace(testTemplate, `"op://<VAULT>/<ITEM>/<FIELD>"`, `'op://<VAULT>/<ITEM>/<FIELD>'`, 1)
	inline := strings.Replace(testTemplate, "[secrets]\n# Replace with your reference.\nGITHUB_TOKEN = \"op://<VAULT>/<ITEM>/<FIELD>\" # placeholder\n", "secrets = { GITHUB_TOKEN = \"op://<VAULT>/<ITEM>/<FIELD>\" }\n", 1)
	for name, tmpl := range map[string]string{
		"two entries":    two,
		"literal string": literal,
		"inline table":   inline,
		"no secrets":     strings.Replace(testTemplate, "[secrets]", "[other]", 1),
		"not toml":       "[secrets\n",
	} {
		_, err := BuildConfig([]byte(tmpl), testRef)
		if err == nil {
			t.Errorf("%s: BuildConfig succeeded", name)
			continue
		}
		if strings.Contains(err.Error(), "Vault") || strings.Contains(err.Error(), "op://") {
			t.Errorf("%s: error %q shows the reference", name, err)
		}
	}
	// A reference that does not survive the round trip is refused.
	if _, err := BuildConfig([]byte(testTemplate), "op://a/b/\xff"); err == nil {
		t.Error("a reference with invalid UTF-8 was accepted")
	}
}
