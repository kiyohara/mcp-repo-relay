package e2e

import (
	"bufio"
	"bytes"
	"errors"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The gate of docs/design/m4-github-e2e.md §3.2 (J3 = G2): the E2E is
// compiled only with the e2e build tag, so that no ordinary run (`go test`,
// check, CI, scripts/test-darwin.sh) can reach the real op, Docker or the E2E
// repository. This test reads the .go files of the repository, without the
// go command, and checks:
//
//  1. a file whose build constraint names the e2e tag is in internal/e2e;
//  2. every *_e2e_test.go in internal/e2e cannot be built without the e2e
//     tag;
//  3. no file of internal/e2e that can be built without the e2e tag (tests
//     included) imports os/exec.
//
// It shows file names, build tags and direct imports only. A call through
// another package (a function that starts a process) is not seen; the files
// without the tag call only functions that start nothing, by rule, and the
// review looks at it (§3.2).

const (
	e2eTag = "e2e"
	e2eDir = "internal/e2e"
)

// gateFile is what the check reads of one .go file.
type gateFile struct {
	rel     string // slash-separated, relative to the root
	expr    constraint.Expr
	imports []string
}

// gateViolations checks the tree at root and returns the violations, one
// line each, and the number of files it read.
func gateViolations(root string) ([]string, int, error) {
	var files []gateFile
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "bin" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		f, err := readGateFile(path)
		if err != nil {
			return err
		}
		f.rel = filepath.ToSlash(rel)
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	var out []string
	for _, f := range files {
		inDir := strings.HasPrefix(f.rel, e2eDir+"/")
		if mentionsTag(f.expr, e2eTag) && !inDir {
			out = append(out, f.rel+": has the e2e build tag outside "+e2eDir)
		}
		if !inDir {
			continue
		}
		required := requiresTag(f.expr, e2eTag)
		if strings.HasSuffix(f.rel, "_e2e_test.go") && !required {
			out = append(out, f.rel+": can be built without the e2e build tag")
		}
		if !required && slices.Contains(f.imports, "os/exec") {
			out = append(out, f.rel+": imports os/exec and can be built without the e2e build tag")
		}
	}
	return out, len(files), nil
}

// readGateFile reads the build constraint and the imports of the file at
// path.
func readGateFile(path string) (gateFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return gateFile{}, err
	}
	var f gateFile
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "//") {
			break // the constraints are before the package clause
		}
		if constraint.IsGoBuild(line) || constraint.IsPlusBuild(line) {
			e, err := constraint.Parse(line)
			if err != nil {
				return gateFile{}, err
			}
			if f.expr == nil {
				f.expr = e
			} else {
				f.expr = &constraint.AndExpr{X: f.expr, Y: e}
			}
		}
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ImportsOnly)
	if err != nil {
		return gateFile{}, err
	}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return gateFile{}, err
		}
		f.imports = append(f.imports, p)
	}
	return f, nil
}

// mentionsTag reports whether e names tag.
func mentionsTag(e constraint.Expr, tag string) bool {
	return slices.Contains(tagsOf(e), tag)
}

// tagsOf returns the tags of e, each once.
func tagsOf(e constraint.Expr) []string {
	var out []string
	var walk func(constraint.Expr)
	walk = func(e constraint.Expr) {
		switch x := e.(type) {
		case *constraint.TagExpr:
			if !slices.Contains(out, x.Tag) {
				out = append(out, x.Tag)
			}
		case *constraint.NotExpr:
			walk(x.X)
		case *constraint.AndExpr:
			walk(x.X)
			walk(x.Y)
		case *constraint.OrExpr:
			walk(x.X)
			walk(x.Y)
		}
	}
	if e != nil {
		walk(e)
	}
	return out
}

// requiresTag reports whether a file with the constraint e can be built only
// with tag: e is false for every assignment of its other tags when tag is
// false. A file without a constraint does not require it. A constraint with
// too many tags to try is taken as not requiring it (the stricter answer for
// the checks 2 and 3).
func requiresTag(e constraint.Expr, tag string) bool {
	if e == nil {
		return false
	}
	var others []string
	for _, t := range tagsOf(e) {
		if t != tag {
			others = append(others, t)
		}
	}
	if len(others) > 12 {
		return false
	}
	for mask := 0; mask < 1<<len(others); mask++ {
		if e.Eval(func(t string) bool {
			if t == tag {
				return false
			}
			return mask&(1<<slices.Index(others, t)) != 0
		}) {
			return false
		}
	}
	return true
}

// repoRoot returns the root of the repository: the first folder above the
// working directory (the folder of this package) with go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the working directory")
		}
		dir = parent
	}
}

// TestGate checks the repository.
func TestGate(t *testing.T) {
	root := repoRoot(t)
	violations, n, err := gateViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
	// The check read the tree: at least this file and the files of the
	// package without the tag.
	if n < 10 {
		t.Errorf("read %d .go files, want the files of the repository", n)
	}
	files, err := filepath.Glob(filepath.Join(root, e2eDir, "*.go"))
	if err != nil || !slices.Contains(files, filepath.Join(root, e2eDir, "gate_test.go")) {
		t.Errorf("the files of %s were not found (%v)", e2eDir, err)
	}
}

// TestGateDetects checks the check itself on made-up trees: there is no
// file with the e2e tag yet (P2b adds them), so without these cases a check
// that sees nothing would pass.
func TestGateDetects(t *testing.T) {
	const (
		plain     = "package x\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n"
		tagged    = "//go:build e2e\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"
		untagExec = "package x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"
	)
	clean := map[string]string{
		"go.mod":                          "module example.com/x\n",
		"internal/e2e/core.go":            plain,
		"internal/e2e/core_test.go":       plain,
		"internal/e2e/run_e2e_test.go":    tagged,
		"internal/e2e/start_e2e.go":       tagged,
		"internal/e2e/both_e2e_test.go":   "//go:build e2e && darwin\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
		"internal/other/x.go":             plain,
		"internal/other/testdata/skip.go": tagged, // testdata is not Go code of the module
	}
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"clean", nil, ""},
		{"tag outside", map[string]string{"internal/other/y_test.go": tagged}, "internal/other/y_test.go: has the e2e build tag outside"},
		{"negated tag outside", map[string]string{"internal/other/z.go": "//go:build !e2e\n\npackage x\n"}, "internal/other/z.go: has the e2e build tag outside"},
		{"old syntax outside", map[string]string{"cmd/a.go": "// +build e2e\n\npackage x\n"}, "cmd/a.go: has the e2e build tag outside"},
		{"e2e test without tag", map[string]string{"internal/e2e/run2_e2e_test.go": plain}, "internal/e2e/run2_e2e_test.go: can be built without"},
		{"e2e test with an or", map[string]string{"internal/e2e/run3_e2e_test.go": "//go:build e2e || linux\n\npackage x\n"}, "internal/e2e/run3_e2e_test.go: can be built without"},
		{"e2e test with the tag negated", map[string]string{"internal/e2e/run4_e2e_test.go": "//go:build !e2e\n\npackage x\n"}, "internal/e2e/run4_e2e_test.go: can be built without"},
		{"os/exec without tag", map[string]string{"internal/e2e/bad.go": untagExec}, "internal/e2e/bad.go: imports os/exec"},
		{"os/exec in a test without tag", map[string]string{"internal/e2e/bad_test.go": untagExec}, "internal/e2e/bad_test.go: imports os/exec"},
		{"os/exec in a subfolder", map[string]string{"internal/e2e/sub/bad.go": untagExec}, "internal/e2e/sub/bad.go: imports os/exec"},
		{"os/exec under another tag", map[string]string{"internal/e2e/linux.go": "//go:build linux\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"}, "internal/e2e/linux.go: imports os/exec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, files := range []map[string]string{clean, tt.files} {
				for rel, content := range files {
					p := filepath.Join(root, filepath.FromSlash(rel))
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			got, _, err := gateViolations(root)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("violations = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], tt.want) {
				t.Errorf("violations = %q, want one that starts with %q", got, tt.want)
			}
		})
	}
}
