package e2e

import (
	"bytes"
	"errors"
	"go/build"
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

// The gate of docs/dev/design/m4-github-e2e/ §3.2 (J3 = G2): the E2E is
// compiled only with the e2e build tag, so that no ordinary run (`go test`,
// check, CI, scripts/test-darwin.sh) can reach the real op, Docker or the E2E
// repository. This test reads the .go files of the repository, without the
// go command, and checks:
//
//  1. a file whose build constraint names the e2e tag is in internal/e2e;
//  2. every *_e2e_test.go in internal/e2e names the e2e tag in its
//     constraint and cannot be built without it;
//  3. no file of internal/e2e that can be built without the e2e tag (tests
//     included) imports os/exec;
//  4. no file has two //go:build lines (go/build refuses it).
//
// The constraint of a file is read as go/build reads it (buildConstraint):
// a //go:build line in the header, before the first text that is not a
// comment, wins over the // +build lines; a // +build line counts only when
// a blank line follows it before the package clause. TestGateMatchesGoBuild
// checks this reader against go/build on made-up files.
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
	// twoGoBuild is set when the header has two //go:build lines.
	twoGoBuild bool
}

// errTwoGoBuild is the error of buildConstraint for a header with two
// //go:build lines.
var errTwoGoBuild = errors.New("more than one //go:build line")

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
		if f.twoGoBuild {
			out = append(out, f.rel+": has more than one //go:build line")
			continue
		}
		inDir := strings.HasPrefix(f.rel, e2eDir+"/")
		if mentionsTag(f.expr, e2eTag) && !inDir {
			out = append(out, f.rel+": has the e2e build tag outside "+e2eDir)
		}
		if !inDir {
			continue
		}
		required := requiresTag(f.expr, e2eTag)
		if strings.HasSuffix(f.rel, "_e2e_test.go") && (!required || !mentionsTag(f.expr, e2eTag)) {
			out = append(out, f.rel+": does not name and require the e2e build tag")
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
	f.expr, err = buildConstraint(data)
	if errors.Is(err, errTwoGoBuild) {
		f.twoGoBuild = true
	} else if err != nil {
		return gateFile{}, err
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

// buildConstraint returns the build constraint of the Go file data (nil for
// none), read the way go/build reads it (parseFileHeader and shouldBuild in
// go/build/build.go): the header is the run of blank lines and comments
// before the first other text; a //go:build line anywhere in it is the
// constraint, and then the // +build lines are ignored; otherwise the
// // +build lines before the last blank line of the header are ANDed.
func buildConstraint(data []byte) (constraint.Expr, error) {
	// go/build ignores a leading UTF-8 byte order mark (readGoInfo).
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	end := 0
	ended := false
	inStar := false
	goBuild := ""
	p := data
Lines:
	for len(p) > 0 {
		line := p
		if i := bytes.IndexByte(line, '\n'); i >= 0 {
			line, p = line[:i], p[i+1:]
		} else {
			p = p[len(p):]
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 && !ended {
			end = len(data) - len(p)
			continue
		}
		if !bytes.HasPrefix(line, []byte("//")) {
			ended = true
		}
		if !inStar && constraint.IsGoBuild(string(line)) {
			if goBuild != "" {
				return nil, errTwoGoBuild
			}
			goBuild = string(line)
		}
		for len(line) > 0 {
			if inStar {
				if i := bytes.Index(line, []byte("*/")); i >= 0 {
					inStar = false
					line = bytes.TrimSpace(line[i+2:])
					continue
				}
				continue Lines
			}
			if bytes.HasPrefix(line, []byte("//")) {
				continue Lines
			}
			if bytes.HasPrefix(line, []byte("/*")) {
				inStar = true
				line = bytes.TrimSpace(line[2:])
				continue
			}
			break Lines
		}
	}
	if goBuild != "" {
		return constraint.Parse(goBuild)
	}
	var expr constraint.Expr
	for _, line := range strings.Split(string(data[:end]), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "//") || !constraint.IsPlusBuild(line) {
			continue
		}
		e, err := constraint.Parse(line)
		if err != nil {
			return nil, err
		}
		if expr == nil {
			expr = e
		} else {
			expr = &constraint.AndExpr{X: expr, Y: e}
		}
	}
	return expr, nil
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
	// The harness is a package below e2eDir: the check reads its files (the
	// walk goes into the folders below; TestGateDetects plants files there),
	// and its files with the tag are there.
	tagged, err := filepath.Glob(filepath.Join(root, e2eDir, "harness", "*_e2e_test.go"))
	if err != nil || len(tagged) == 0 {
		t.Errorf("the files with the e2e tag of %s/harness were not found (%v)", e2eDir, err)
	}
	// Both files of the harness that start processes are there: a run
	// without one of them would not build, or would not run (Q9).
	for _, name := range []string{"run_e2e_test.go", "proc_e2e_test.go"} {
		if !slices.Contains(tagged, filepath.Join(root, e2eDir, "harness", name)) {
			t.Errorf("%s/harness/%s was not found", e2eDir, name)
		}
	}
	for _, p := range tagged {
		f, err := readGateFile(p)
		if err != nil || !requiresTag(f.expr, e2eTag) {
			t.Errorf("%s: does not require the e2e build tag (%v)", p, err)
			continue
		}
		// The tag is not enough to build it nowhere: with e2e, the file
		// builds on the targets that run the E2E and its checks.
		for _, target := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}} {
			if !buildsWith(f.expr, e2eTag, target[0], target[1]) {
				t.Errorf("%s: does not build with the e2e tag on %s/%s", p, target[0], target[1])
			}
		}
	}
}

// TestBuildsWith: a constraint that the e2e tag cannot satisfy on a target is
// caught (Q9).
func TestBuildsWith(t *testing.T) {
	for line, want := range map[string]bool{
		"//go:build e2e":                      true,
		"//go:build e2e && (darwin || linux)": true,
		"//go:build e2e && unix":              true,
		"//go:build e2e && windows":           false,
		"//go:build e2e && ignore":            false,
		"//go:build e2e && !e2e":              false,
		"//go:build e2e && cgo":               false,
		"//go:build e2e && go1.26":            true,
		"//go:build e2e && go1.999":           false,
		"//go:build e2e && !go1.26":           false,
	} {
		e, err := constraint.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		if got := buildsWith(e, e2eTag, "darwin", "arm64"); got != want {
			t.Errorf("buildsWith(%s) = %t, want %t", line, got, want)
		}
	}
}

// buildsWith reports whether a file with the constraint e builds with tag on
// goos/goarch, with the tags that the go command sets there (unix, gc, and
// the release tags of the Go that built this test, go1.1 up to its own).
func buildsWith(e constraint.Expr, tag, goos, goarch string) bool {
	if e == nil {
		return true
	}
	return e.Eval(func(t string) bool {
		return t == tag || t == goos || t == goarch || t == "unix" || t == "gc" || slices.Contains(build.Default.ReleaseTags, t)
	})
}

// gateCases are made-up files for TestGateDetects and
// TestGateMatchesGoBuild.
const (
	plain     = "package x\n\nimport \"fmt\"\n\nvar _ = fmt.Sprint\n"
	tagged    = "//go:build e2e\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"
	untagExec = "package x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"
)

// gateCases are the files that the cases plant, by name.
var gateCases = []struct {
	name  string
	files map[string]string
	want  string
}{
	{"clean", nil, ""},
	{"tag outside", map[string]string{"internal/other/y_test.go": tagged}, "internal/other/y_test.go: has the e2e build tag outside"},
	{"negated tag outside", map[string]string{"internal/other/z.go": "//go:build !e2e\n\npackage x\n"}, "internal/other/z.go: has the e2e build tag outside"},
	{"old syntax outside", map[string]string{"cmd/a.go": "// +build e2e\n\npackage x\n"}, "cmd/a.go: has the e2e build tag outside"},
	{"e2e test without tag", map[string]string{"internal/e2e/run2_e2e_test.go": plain}, "internal/e2e/run2_e2e_test.go: does not name"},
	{"e2e test with an or", map[string]string{"internal/e2e/run3_e2e_test.go": "//go:build e2e || linux\n\npackage x\n"}, "internal/e2e/run3_e2e_test.go: does not name"},
	{"e2e test with the tag negated", map[string]string{"internal/e2e/run4_e2e_test.go": "//go:build !e2e\n\npackage x\n"}, "internal/e2e/run4_e2e_test.go: does not name"},
	{"e2e test that never builds, without the tag", map[string]string{"internal/e2e/run5_e2e_test.go": "//go:build linux && !linux\n\npackage x\n"}, "internal/e2e/run5_e2e_test.go: does not name"},
	{"old syntax without the blank line", map[string]string{"internal/e2e/run6_e2e_test.go": "// +build e2e\npackage x\n"}, "internal/e2e/run6_e2e_test.go: does not name"},
	{"new syntax wins over the old", map[string]string{"internal/e2e/run7_e2e_test.go": "//go:build linux\n// +build e2e\n\npackage x\n"}, "internal/e2e/run7_e2e_test.go: does not name"},
	{"tag after the package clause", map[string]string{"internal/e2e/run8_e2e_test.go": "package x\n\n//go:build e2e\n"}, "internal/e2e/run8_e2e_test.go: does not name"},
	{"two go:build lines", map[string]string{"internal/e2e/run9_e2e_test.go": "//go:build e2e\n//go:build e2e\n\npackage x\n"}, "internal/e2e/run9_e2e_test.go: has more than one"},
	{"tag after a block comment", map[string]string{"internal/e2e/runa_e2e_test.go": "/* notice */\n//go:build e2e\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"}, ""},
	{"new syntax over a negated old one", map[string]string{"internal/e2e/runb_e2e_test.go": "//go:build e2e\n// +build !e2e\n\npackage x\n"}, ""},
	{"tag after a byte order mark", map[string]string{"internal/e2e/runc_e2e_test.go": "\xef\xbb\xbf//go:build e2e\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"}, ""},
	{"tag after a byte order mark outside", map[string]string{"internal/other/w.go": "\xef\xbb\xbf//go:build e2e\n\npackage x\n"}, "internal/other/w.go: has the e2e build tag outside"},
	{"os/exec without tag", map[string]string{"internal/e2e/bad.go": untagExec}, "internal/e2e/bad.go: imports os/exec"},
	{"os/exec in a test without tag", map[string]string{"internal/e2e/bad_test.go": untagExec}, "internal/e2e/bad_test.go: imports os/exec"},
	{"os/exec in a subfolder", map[string]string{"internal/e2e/sub/bad.go": untagExec}, "internal/e2e/sub/bad.go: imports os/exec"},
	{"os/exec in a test of a subfolder", map[string]string{"internal/e2e/harness/bad_test.go": untagExec}, "internal/e2e/harness/bad_test.go: imports os/exec"},
	{"e2e test without tag in a subfolder", map[string]string{"internal/e2e/harness/x_e2e_test.go": plain}, "internal/e2e/harness/x_e2e_test.go: does not name"},
	{"os/exec under another tag", map[string]string{"internal/e2e/linux.go": "//go:build linux\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"}, "internal/e2e/linux.go: imports os/exec"},
	{"os/exec with the old tag after the package doc", map[string]string{"internal/e2e/doc.go": "// Package x.\n// +build e2e\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n"}, "internal/e2e/doc.go: imports os/exec"},
}

// gateClean are the files of every case.
var gateClean = map[string]string{
	"go.mod":                          "module example.com/x\n",
	"internal/e2e/core.go":            plain,
	"internal/e2e/core_test.go":       plain,
	"internal/e2e/run_e2e_test.go":    tagged,
	"internal/e2e/start_e2e.go":       tagged,
	"internal/e2e/both_e2e_test.go":   "//go:build e2e && darwin\n\npackage x\n\nimport \"os/exec\"\n\nvar _ = exec.Command\n",
	"internal/other/x.go":             plain,
	"internal/other/testdata/skip.go": tagged, // testdata is not Go code of the module
}

// plant writes the files of the maps below root.
func plant(t *testing.T, root string, maps ...map[string]string) {
	t.Helper()
	for _, files := range maps {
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
}

// TestGateDetects checks the check itself on made-up trees: there is no
// file with the e2e tag yet (P2b adds them), so without these cases a check
// that sees nothing would pass.
func TestGateDetects(t *testing.T) {
	for _, tt := range gateCases {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			plant(t, root, gateClean, tt.files)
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

// TestGateMatchesGoBuild checks buildConstraint against go/build: for every
// made-up file, with and without the e2e tag, on linux and darwin, the
// constraint that the reader returns says what go/build's MatchFile says.
func TestGateMatchesGoBuild(t *testing.T) {
	root := t.TempDir()
	all := []map[string]string{gateClean}
	for _, tt := range gateCases {
		all = append(all, tt.files)
	}
	plant(t, root, all...)
	n := 0
	for _, files := range all {
		for rel := range files {
			if !strings.HasSuffix(rel, ".go") {
				continue
			}
			path := filepath.Join(root, filepath.FromSlash(rel))
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			expr, err := buildConstraint(data)
			for _, goos := range []string{"linux", "darwin"} {
				for _, tags := range [][]string{nil, {e2eTag}} {
					ctxt := build.Default
					ctxt.GOOS, ctxt.GOARCH, ctxt.BuildTags, ctxt.CgoEnabled = goos, "amd64", tags, false
					want, merr := ctxt.MatchFile(filepath.Dir(path), filepath.Base(path))
					if (err != nil) != (merr != nil) {
						t.Errorf("%s: reader error %v, go/build error %v", rel, err, merr)
						continue
					}
					if err != nil {
						continue
					}
					got := expr == nil || expr.Eval(func(tag string) bool {
						return tag == goos || tag == "amd64" || tag == "gc" || tag == "unix" || slices.Contains(tags, tag) || strings.HasPrefix(tag, "go1.")
					})
					if got != want {
						t.Errorf("%s on %s with %v: reader says %v, go/build says %v", rel, goos, tags, got, want)
					}
					n++
				}
			}
		}
	}
	if n < 40 {
		t.Errorf("compared %d cases, want every made-up file", n)
	}
}
