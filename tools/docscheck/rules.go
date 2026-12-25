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

	// maxBytes is the largest size of the file. 0 means no limit.
	maxBytes int

	// noDecisionNumbers forbids the numbers of design decisions, such as D12.
	noDecisionNumbers bool

	// noSectionSigns forbids "§", the way the internal documents point at the
	// sections of the specification.
	noSectionSigns bool
}

// rules is the configuration of docscheck.
//
// The documents are being reorganized. Later pull requests extend this table:
// README.ja.md and docs/*.md join the documents for people, noSectionSigns is
// turned on for them (the last section of README.md still has one "§"), and
// docs/dev/** gets a rule of its own with only a size limit of about 60 KB.
var rules = []rule{
	// Documents for people. They must read well without knowing the internal
	// numbering, and stay short.
	{
		files:             []string{"README.md"},
		maxBytes:          20 * 1024,
		noDecisionNumbers: true,
	},
}

var decisionNumber = regexp.MustCompile(`\bD[0-9]{1,3}\b`)

func matchPattern(pattern, name string) (bool, error) {
	if dir, ok := strings.CutSuffix(pattern, "/**"); ok {
		return strings.HasPrefix(name, dir+"/"), nil
	}
	return path.Match(pattern, name)
}

func (r rule) matches(name string) (bool, error) {
	for _, pattern := range r.files {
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
	return out
}
