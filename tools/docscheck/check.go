package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// skipped are the paths that are not part of the repository's content. git is
// not asked which files are tracked, because it does not work in the dev
// container of a git worktree: there .git is a file that points outside the
// mounted folder.
var skipped = map[string]bool{
	".git":              true,
	".op":               true,
	".orch-out":         true, // local notes of the agents
	".claude/worktrees": true,
	"bin":               true,
	"dist":              true,
}

type problem struct {
	path    string
	line    int
	message string
}

type result struct {
	problems  []problem
	documents int
	links     int // relative links
	anchors   int // relative links with an anchor
}

type checker struct {
	root   fs.FS
	isDir  map[string]bool // every path of the repository; true for a folder
	parsed map[string]*document
	sizes  map[string]int
}

func check(root fs.FS, rules []rule) (*result, error) {
	c := &checker{root: root, isDir: map[string]bool{}, parsed: map[string]*document{}, sizes: map[string]int{}}
	documents, err := c.walk()
	if err != nil {
		return nil, err
	}
	if len(documents) == 0 {
		return nil, errors.New("found no Markdown documents")
	}

	res := &result{documents: len(documents)}
	for _, name := range documents {
		doc, err := c.parse(name)
		if err != nil {
			return nil, err
		}
		if err := c.checkLinks(name, doc, res); err != nil {
			return nil, err
		}
		for _, r := range rules {
			ok, err := r.matches(name)
			if err != nil {
				return nil, err
			}
			if ok {
				res.problems = append(res.problems, r.apply(name, c.sizes[name], doc)...)
			}
		}
	}
	for _, r := range rules {
		for _, pattern := range slices.Concat(r.files, r.except) {
			if !slices.ContainsFunc(documents, func(name string) bool {
				ok, _ := matchPattern(pattern, name) // a bad pattern failed above
				return ok
			}) {
				return nil, fmt.Errorf("rules: pattern %q matches no document", pattern)
			}
		}
	}
	slices.SortStableFunc(res.problems, func(a, b problem) int {
		if n := strings.Compare(a.path, b.path); n != 0 {
			return n
		}
		return a.line - b.line
	})
	return res, nil
}

// walk records every path and returns the documents to check. The names come
// from reading the folders, so a link with the wrong case is found on a Mac
// too, where opening the file would work.
func (c *checker) walk() ([]string, error) {
	var documents []string
	err := fs.WalkDir(c.root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skipped[name] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		c.isDir[name] = d.IsDir()
		// The Markdown files in testdata have broken links on purpose.
		inTestdata := slices.Contains(strings.Split(name, "/"), "testdata")
		if d.Type().IsRegular() && path.Ext(name) == ".md" && !inTestdata {
			documents = append(documents, name)
		}
		return nil
	})
	return documents, err
}

func (c *checker) parse(name string) (*document, error) {
	if doc, ok := c.parsed[name]; ok {
		return doc, nil
	}
	b, err := fs.ReadFile(c.root, name)
	if err != nil {
		return nil, err
	}
	c.sizes[name] = len(b)
	c.parsed[name] = parseDocument(string(b))
	return c.parsed[name], nil
}

func (c *checker) checkLinks(name string, doc *document, res *result) error {
	for _, l := range doc.links {
		t, message := resolve(name, l.dest)
		if t.external {
			continue
		}
		res.links++
		if t.fragment != "" {
			res.anchors++
		}
		if message == "" {
			var err error
			if message, err = c.checkTarget(t); err != nil {
				return err
			}
		}
		if message != "" {
			res.problems = append(res.problems, problem{name, l.line, fmt.Sprintf("broken link %q: %s", l.dest, message)})
		}
	}
	for _, r := range doc.undefinedReferences() {
		res.problems = append(res.problems, problem{name, r.line, fmt.Sprintf("broken link: no definition for the reference [%s]", r.label)})
	}
	return nil
}

// A target is where a link of a document leads.
type target struct {
	external bool
	path     string // from the root of the repository
	folder   bool   // written with a final "/"
	plain    bool   // the source view of a document ("?plain=1")
	fragment string
}

var scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// resolve returns the target of a link in the document from, or a message that
// says why it can have none.
func resolve(from, dest string) (target, string) {
	switch s := strings.ToLower(scheme.FindString(dest)); {
	case s == "http:", s == "https:", s == "mailto:", strings.HasPrefix(dest, "//"):
		return target{external: true}, ""
	case s != "":
		return target{}, fmt.Sprintf("the scheme %q is not allowed", s)
	case dest == "":
		return target{}, "the link is empty"
	}

	rest, fragment, _ := strings.Cut(dest, "#")
	rest, query, _ := strings.Cut(rest, "?")
	file, err := url.PathUnescape(rest)
	if err != nil {
		return target{}, "the percent-encoding is not valid"
	}
	if fragment, err = url.PathUnescape(fragment); err != nil {
		return target{}, "the percent-encoding is not valid"
	}
	t := target{fragment: fragment, folder: strings.HasSuffix(file, "/"), plain: query == "plain=1"}
	switch {
	case file == "":
		t.path = from
	case strings.HasPrefix(file, "/"): // GitHub: from the root of the repository
		t.path = path.Clean(strings.TrimLeft(file, "/"))
	default:
		t.path = path.Join(path.Dir(from), file)
	}
	if t.path == ".." || strings.HasPrefix(t.path, "../") {
		return t, "it leads out of the repository"
	}
	return t, ""
}

// lineFragment is the fragment of a line, or of a range of lines, in the
// source view of GitHub.
var lineFragment = regexp.MustCompile(`^L[0-9]+(C[0-9]+)?(-L[0-9]+(C[0-9]+)?)?$`)

func (c *checker) checkTarget(t target) (string, error) {
	folder, exists := c.isDir[t.path]
	switch {
	case !exists:
		return t.path + " does not exist", nil
	case t.folder && !folder:
		return t.path + " is not a folder", nil
	case t.fragment == "":
		return "", nil
	}

	name := t.path
	if folder { // GitHub shows the README below the list of files
		name = path.Join(name, "README.md")
		if _, ok := c.isDir[name]; !ok {
			return t.path + " has no README.md that could have the anchor", nil
		}
	}
	if path.Ext(name) != ".md" || t.plain {
		if !lineFragment.MatchString(t.fragment) {
			return fmt.Sprintf("%s can only have an anchor to lines, such as #L10", name), nil
		}
		return "", nil
	}
	doc, err := c.parse(name)
	if err != nil {
		return "", err
	}
	if !doc.anchors()[t.fragment] {
		return fmt.Sprintf("%s has no heading or <a id> for #%s", name, t.fragment), nil
	}
	return "", nil
}
