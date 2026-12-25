package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// headings.anchors was taken from the HTML that GitHub renders for headings.md
// (gh api -H "Accept: application/vnd.github.html" .../contents/...), so this
// compares the tool with GitHub, not with itself.
func TestHeadingAnchorsMatchGitHub(t *testing.T) {
	src, err := os.ReadFile("testdata/github/headings.md")
	if err != nil {
		t.Fatal(err)
	}
	anchors, err := os.ReadFile("testdata/github/headings.anchors")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimSuffix(string(anchors), "\n"), "\n")
	got := parseDocument(string(src)).headingAnchors()
	for i := range max(len(got), len(want)) {
		g, w := "(none)", "(none)"
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			t.Errorf("heading %d: got %q, GitHub has %q", i+1, g, w)
		}
	}
}

func TestCheckLinks(t *testing.T) {
	res, err := check(os.DirFS("testdata/tree"), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.problems {
		if p.path != "docs/broken.md" {
			t.Errorf("unexpected problem: %+v", p)
			continue
		}
		got = append(got, strings.Join([]string{lineOf(t, "testdata/tree/"+p.path, p.line), p.message}, " => "))
	}
	want := []string{
		`[file](missing.md) => broken link "missing.md": docs/missing.md does not exist`,
		`![image](missing.png) => broken link "missing.png": docs/missing.png does not exist`,
		`[case](Guide.md) => broken link "Guide.md": docs/Guide.md does not exist`,
		`[anchor](guide.md#使い方の「要点」) => broken link "guide.md#使い方の「要点」": docs/guide.md has no heading or <a id> for #使い方の「要点」`,
		`[anchor](guide.md#notes-2) => broken link "guide.md#notes-2": docs/guide.md has no heading or <a id> for #notes-2`,
		`[here](#nowhere) => broken link "#nowhere": docs/broken.md has no heading or <a id> for #nowhere`,
		`[code](code.go#anchor) => broken link "code.go#anchor": docs/code.go can only have an anchor to lines, such as #L10`,
		`[folder](sub/#data) => broken link "sub/#data": docs/sub has no README.md that could have the anchor`,
		`[not a folder](guide.md/) => broken link "guide.md/": docs/guide.md is not a folder`,
		`[outside](../../other/README.md) => broken link "../../other/README.md": it leads out of the repository`,
		`[scheme](file:///etc/hosts) => broken link "file:///etc/hosts": the scheme "file:" is not allowed`,
		`[empty]() => broken link "": the link is empty`,
		`[text][undefined] => broken link: no definition for the reference [undefined]`,
		`<img src="missing.svg"> => broken link "missing.svg": docs/missing.svg does not exist`,
		`<a href="missing.html">x</a> => broken link "missing.html": docs/missing.html does not exist`,
		`[in an item](missing.md) => broken link "missing.md": docs/missing.md does not exist`,
		`> [in a quote](missing.md) => broken link "missing.md": docs/missing.md does not exist`,
		"| ` | [after a lone backtick](missing.md) | => broken link \"missing.md\": docs/missing.md does not exist",
		`## [In a heading](missing.md) => broken link "missing.md": docs/missing.md does not exist`,
		`[definition]: missing.md => broken link "missing.md": docs/missing.md does not exist`,
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			t.Errorf("unexpected: %s", g)
		}
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("not reported: %s", w)
		}
	}
	// testdata/data.md is a target, but not a document.
	if res.documents != 6 {
		t.Errorf("checked %d documents, want 6", res.documents)
	}
}

// lineOf returns the text of a line, so that the test shows that a problem is
// reported where it is.
func lineOf(t *testing.T, name string, n int) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	if n < 1 || n > len(lines) {
		t.Fatalf("%s has no line %d", name, n)
	}
	return strings.TrimSpace(lines[n-1])
}

func TestRules(t *testing.T) {
	people := rule{files: []string{"README.md", "docs/*.md"}, maxBytes: 200, noDecisionNumbers: true}
	withSections := people
	withSections.noSectionSigns = true

	for _, tt := range []struct {
		name  string
		path  string
		src   string
		rules []rule
		want  []string
	}{
		{"clean", "README.md", "# Title\n", []rule{people}, nil},
		{"decision numbers", "README.md", "a\n\nSee D1 and\n設計判断のD115、D42。\n", []rule{people}, []string{
			"README.md:3: internal decision number D1 in a document for people",
			"README.md:4: internal decision number D115 in a document for people",
			"README.md:4: internal decision number D42 in a document for people",
		}},
		{"in a heading, a table and HTML", "docs/a.md", "# D1\n\n| a |\n|---|\n| D2 |\n\n<p>D3</p>\n", []rule{people}, []string{
			"docs/a.md:1: internal decision number D1 in a document for people",
			"docs/a.md:5: internal decision number D2 in a document for people",
			"docs/a.md:7: internal decision number D3 in a document for people",
		}},
		{"not decision numbers", "README.md", "D, D1234, 3D, ID12, D1a, `D12`\n\n```\nD12\n```\n\n<!-- D12 -->\n", []rule{people}, nil},
		{"section signs are off", "README.md", "See §4.\n", []rule{people}, nil},
		{"section signs are on", "README.md", "See §4 and `§5`.\n", []rule{withSections}, []string{
			`README.md:1: internal section reference ("§") in a document for people`,
		}},
		{"too large", "README.md", strings.Repeat("word ", 41), []rule{people}, []string{
			"README.md:1: the file has 205 bytes; the limit for it is 200",
		}},
		{"other documents", "docs/dev/a.md", "D12 " + strings.Repeat("word ", 41), []rule{people}, nil},
		{"every rule applies", "docs/dev/x/a.md", "D12 " + strings.Repeat("word ", 41), []rule{
			{files: []string{"docs/dev/**"}, maxBytes: 100},
			{files: []string{"docs/dev/x/a.md"}, noDecisionNumbers: true},
		}, []string{
			"docs/dev/x/a.md:1: the file has 209 bytes; the limit for it is 100",
			"docs/dev/x/a.md:1: internal decision number D12 in a document for people",
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := fstest.MapFS{
				"go.mod":        {},
				"README.md":     {Data: []byte("# Title\n")},
				"docs/other.md": {Data: []byte("# Other\n")},
			}
			root[tt.path] = &fstest.MapFile{Data: []byte(tt.src)}
			var stdout, stderr bytes.Buffer
			code := run(nil, root, tt.rules, &stdout, &stderr)
			wantCode, want := exitOK, ""
			if len(tt.want) > 0 {
				wantCode, want = exitProblems, strings.Join(tt.want, "\n")+"\n"
			}
			if code != wantCode || stdout.String() != want {
				t.Errorf("exit code %d, want %d; got:\n%swant:\n%s(stderr: %s)", code, wantCode, stdout.String(), want, stderr.String())
			}
		})
	}
}

// TestLinksIntoDev uses the real rules, so it also shows which documents they
// cover.
func TestLinksIntoDev(t *testing.T) {
	res, err := check(os.DirFS("testdata/people"), rules)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.problems {
		got = append(got, p.path+": "+lineOf(t, "testdata/people/"+p.path, p.line)+" => "+p.message)
	}
	want := []string{
		`CHANGELOG.md: [a record](docs/dev/README.md) => link "docs/dev/README.md" into docs/dev in a document for people`,
		`README.ja.md: [a record](docs/dev/README.md) => link "docs/dev/README.md" into docs/dev in a document for people`,
		`README.md: - [a file](docs/dev/README.md) => link "docs/dev/README.md" into docs/dev in a document for people`,
		`README.md: - [an anchor](docs/dev/README.md#records) => link "docs/dev/README.md#records" into docs/dev in a document for people`,
		`README.md: - [the folder](docs/dev) => link "docs/dev" into docs/dev in a document for people`,
		`README.md: - [the folder with a slash](docs/dev/) => link "docs/dev/" into docs/dev in a document for people`,
		`README.md: - [from the root](/docs/dev/README.md) => link "/docs/dev/README.md" into docs/dev in a document for people`,
		`README.md: - [another way](docs/../docs/dev/README.md) => link "docs/../docs/dev/README.md" into docs/dev in a document for people`,
		`README.md: - <a href="docs/dev/README.md">HTML</a> => link "docs/dev/README.md" into docs/dev in a document for people`,
		`README.md: [dev]: docs/dev/README.md => link "docs/dev/README.md" into docs/dev in a document for people`,
		`SECURITY.md: [a record](docs/dev/README.md) => link "docs/dev/README.md" into docs/dev in a document for people`,
		`docs/dev-tools.md: [a record](dev/README.md) => link "dev/README.md" into docs/dev in a document for people`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRunFails(t *testing.T) {
	readme := &fstest.MapFile{Data: []byte("# Title\n")}
	for _, tt := range []struct {
		name  string
		args  []string
		root  fstest.MapFS
		rules []rule
		want  string
	}{
		{"arguments", []string{"README.md"}, fstest.MapFS{"go.mod": {}, "README.md": readme}, nil, "takes no arguments"},
		{"not the root", nil, fstest.MapFS{"README.md": readme}, nil, "no go.mod here"},
		{"no documents", nil, fstest.MapFS{"go.mod": {}}, nil, "found no Markdown documents"},
		{"pattern without a document", nil, fstest.MapFS{"go.mod": {}, "README.md": readme},
			[]rule{{files: []string{"README.md", "docs/*.md"}}}, `pattern "docs/*.md" matches no document`},
		{"exception without a document", nil, fstest.MapFS{"go.mod": {}, "README.md": readme},
			[]rule{{files: []string{"README.md"}, except: []string{"docs/README.md"}}}, `pattern "docs/README.md" matches no document`},
		{"bad pattern", nil, fstest.MapFS{"go.mod": {}, "README.md": readme},
			[]rule{{files: []string{"[a"}}}, `pattern "[a"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, tt.root, tt.rules, &stdout, &stderr)
			if code != exitFailure || !strings.Contains(stderr.String(), tt.want) || stdout.Len() != 0 {
				t.Errorf("exit code %d, stdout %q, stderr %q; want exit code %d and %q", code, stdout.String(), stderr.String(), exitFailure, tt.want)
			}
		})
	}
}

func TestSkippedFolders(t *testing.T) {
	broken := &fstest.MapFile{Data: []byte("[x](missing.md)\n")}
	root := fstest.MapFS{"README.md": {Data: []byte("[x](bin/tool)\n")}, "bin/tool": {}}
	for _, dir := range []string{".git", ".orch-out", ".claude/worktrees/a", "bin", "dist", "tools/x/testdata"} {
		root[dir+"/a.md"] = broken
	}
	root[".claude/agents/a.md"] = broken
	res, err := check(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A build output is not in the repository, so a link to it is broken even
	// where the file exists.
	want := []problem{
		{".claude/agents/a.md", 1, `broken link "missing.md": .claude/agents/missing.md does not exist`},
		{"README.md", 1, `broken link "bin/tool": bin/tool does not exist`},
	}
	if !slices.Equal(res.problems, want) {
		t.Errorf("got %+v, want %+v", res.problems, want)
	}
}
