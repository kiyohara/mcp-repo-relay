package main

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// A rule sets what the documents that match one of its patterns must keep.
// Every rule that matches a document applies to it. Links and anchors are
// checked in all documents, with or without a rule.
type rule struct {
	// files are paths from the root of the repository. "*" stays within one
	// folder ("docs/*.md"); a final "/**" means everything below the folder
	// ("docs/dev/**"). A pattern that matches no document is a problem, so that
	// a rule does not stop working when files move.
	files []string

	// except are documents that files matches, but that the rule leaves out. A
	// pattern that matches no document is a problem here too.
	except []string

	// maxBytes is the largest size of the file. 0 means no limit.
	maxBytes int

	// noDecisionNumbers forbids the numbers of design decisions, such as D12.
	noDecisionNumbers bool

	// noSectionSigns forbids "§", the way the internal documents point at the
	// sections of the specification.
	noSectionSigns bool

	// noLinksInto is a folder, from the root of the repository, that the
	// document must not link to: neither to the folder nor to anything below
	// it. Empty means no such folder.
	noLinksInto string
}

// forPeople are the documents for people.
var forPeople = []string{"README.md", "README.ja.md", "SECURITY.md", "CHANGELOG.md", "docs/*.md"}

// rules is the configuration of docscheck.
//
// The documents are in two groups: those for people, and those for agents and
// developers (spec §10 D134).
var rules = []rule{
	// Documents for people. They must read well without knowing the internal
	// numbering, and stay short.
	{
		files:             forPeople,
		maxBytes:          20 * 1024,
		noDecisionNumbers: true,
		noSectionSigns:    true,
	},
	// They do not send people to the specification and the records either. The
	// one way in is the last line of docs/README.md.
	{
		files:       forPeople,
		except:      []string{"docs/README.md"},
		noLinksInto: "docs/dev",
	},
	// The specification and the records. One file must fit in one read.
	{
		files:    []string{"docs/dev/**"},
		maxBytes: 60 * 1024,
	},
}

var decisionNumber = regexp.MustCompile(`\bD[0-9]{1,3}\b`)

func matchPattern(pattern, name string) (bool, error) {
	if dir, ok := strings.CutSuffix(pattern, "/**"); ok {
		return strings.HasPrefix(name, dir+"/"), nil
	}
	return path.Match(pattern, name)
}

func matchAny(patterns []string, name string) (bool, error) {
	for _, pattern := range patterns {
		ok, err := matchPattern(pattern, name)
		if err != nil {
			return false, fmt.Errorf("rules: pattern %q: %w", pattern, err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (r rule) matches(name string) (bool, error) {
	excepted, err := matchAny(r.except, name)
	if err != nil || excepted {
		return false, err
	}
	return matchAny(r.files, name)
}

// apply returns the problems of one document under r.
func (r rule) apply(name string, size int, doc *document) []problem {
	var out []problem
	if r.maxBytes > 0 && size > r.maxBytes {
		out = append(out, problem{name, 1, fmt.Sprintf("the file has %d bytes; the limit for it is %d", size, r.maxBytes)})
	}
	for _, t := range doc.texts {
		for i, line := range strings.Split(t.text, "\n") {
			if r.noDecisionNumbers {
				for _, m := range decisionNumber.FindAllString(line, -1) {
					out = append(out, problem{name, t.line + i, fmt.Sprintf("internal decision number %s in a document for people", m)})
				}
			}
			if r.noSectionSigns {
				for range strings.Count(line, "§") {
					out = append(out, problem{name, t.line + i, `internal section reference ("§") in a document for people`})
				}
			}
		}
	}
	if r.noLinksInto != "" {
		for _, l := range doc.links {
			t, message := resolve(name, l.dest)
			if t.external || message != "" { // checkLinks reports the message
				continue
			}
			if t.path == r.noLinksInto || strings.HasPrefix(t.path, r.noLinksInto+"/") {
				out = append(out, problem{name, l.line, fmt.Sprintf("link %q into %s in a document for people", l.dest, r.noLinksInto)})
			}
		}
	}
	return out
}
