package config

import (
	"errors"
	"fmt"
	"strings"
)

// Template is a string whose placeholders have been checked. It holds the
// text as it was written in the file. It contains no resolved secret, but a
// config may have a secret written directly in a value (such a config passes
// validation), so do not put a Template in logs or errors.
//
// The placeholders are ${secrets.NAME} and ${port}. "$$" stands for one "$".
// A "$" that is followed by neither "{" nor "$" is an ordinary character.
type Template struct{ raw string }

// Refs returns the placeholders of the template, each one once, in the order
// in which they first appear. It returns nil if there are none.
func (t Template) Refs() []Ref {
	segs, _ := scanTemplate(t.raw)
	var refs []Ref
	seen := make(map[Ref]bool)
	for _, s := range segs {
		if s.isRef && !seen[s.ref] {
			seen[s.ref] = true
			refs = append(refs, s.ref)
		}
	}
	return refs
}

// Expand replaces every placeholder with the value that lookup returns for
// it. If lookup reports false (or is nil), Expand returns an error that wraps
// ErrUnresolved and names the placeholder. The result is not scanned again:
// a value that looks like a placeholder stays as it is.
func (t Template) Expand(lookup func(Ref) (value string, ok bool)) (string, error) {
	segs, issues := scanTemplate(t.raw)
	if len(issues) > 0 {
		// Parse never returns such a template.
		return "", errors.New("malformed placeholder")
	}
	var b strings.Builder
	for _, s := range segs {
		if !s.isRef {
			b.WriteString(s.lit)
			continue
		}
		var value string
		var ok bool
		if lookup != nil {
			value, ok = lookup(s.ref)
		}
		if !ok {
			return "", fmt.Errorf("%w %s", ErrUnresolved, placeholder(s.ref))
		}
		b.WriteString(value)
	}
	return b.String(), nil
}

// String returns the template as it was written, before expansion. It
// contains no resolved secret, but a config may have a secret written
// directly in a value (such a config passes validation), so do not put the
// result in logs or errors.
func (t Template) String() string { return t.raw }

// Ref is one placeholder: ${secrets.X} is Ref{NamespaceSecrets, "X"} and
// ${port} is RefPort.
type Ref struct{ Namespace, Name string }

// NamespaceSecrets is the namespace of the placeholders that refer to
// [secrets].
const NamespaceSecrets = "secrets"

var (
	// RefPort is ${port}: the port the upstream has to listen on. For exec
	// it is the port the hub picked, for docker it is upstream.port.
	RefPort = Ref{Name: "port"}
	// ErrUnresolved is wrapped by the error of Template.Expand when lookup
	// has no value for a placeholder.
	ErrUnresolved = errors.New("unresolved placeholder")
)

// placeholder returns r the way it is written in a template. The name of a
// reference in a valid template is a key of [secrets] or "port", not a
// value, so it can appear in messages.
func placeholder(r Ref) string {
	if r.Namespace == "" {
		return "${" + r.Name + "}"
	}
	return "${" + r.Namespace + "." + r.Name + "}"
}

// segment is a piece of a template: literal text or one placeholder.
type segment struct {
	lit   string
	ref   Ref
	isRef bool
}

// templateIssue is a syntax problem in a template.
type templateIssue int

const (
	issueUnclosed templateIssue = iota + 1 // "${" without "}"
	issueUnknown                           // "${...}" that is neither ${secrets.NAME} nor ${port}
)

// scanTemplate splits raw into segments. It keeps going after a problem, so
// that the caller sees all valid placeholders: an unknown placeholder is
// left out of the segments, and an unclosed "${" ends the scan.
func scanTemplate(raw string) ([]segment, []templateIssue) {
	var (
		segs   []segment
		issues []templateIssue
		lit    strings.Builder
	)
	flush := func() {
		if lit.Len() > 0 {
			segs = append(segs, segment{lit: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(raw); {
		if raw[i] != '$' || i+1 == len(raw) {
			lit.WriteByte(raw[i])
			i++
			continue
		}
		switch raw[i+1] {
		case '$':
			lit.WriteByte('$')
			i += 2
		case '{':
			end := strings.IndexByte(raw[i+2:], '}')
			if end < 0 {
				issues = append(issues, issueUnclosed)
				flush()
				return segs, issues
			}
			ref, ok := parseRef(raw[i+2 : i+2+end])
			if ok {
				flush()
				segs = append(segs, segment{ref: ref, isRef: true})
			} else {
				issues = append(issues, issueUnknown)
			}
			i += 2 + end + 1
		default:
			lit.WriteByte('$')
			i++
		}
	}
	flush()
	return segs, issues
}

// parseRef parses the text between "${" and "}".
func parseRef(s string) (Ref, bool) {
	if s == RefPort.Name {
		return RefPort, true
	}
	if name, ok := strings.CutPrefix(s, NamespaceSecrets+"."); ok && isName(name) {
		return Ref{Namespace: NamespaceSecrets, Name: name}, true
	}
	return Ref{}, false
}

// literals returns the fixed text of a template: everything except the
// placeholders.
func literals(segs []segment) string {
	var b strings.Builder
	for _, s := range segs {
		if !s.isRef {
			b.WriteString(s.lit)
		}
	}
	return b.String()
}

// isName reports whether s matches [A-Za-z_][A-Za-z0-9_]*, the form of the
// names in [secrets] and [inject.env].
func isName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_', 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z':
		case '0' <= c && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// errHeaderValue deliberately says nothing about the value.
var errHeaderValue = errors.New("header value contains a control character")

// CheckHeaderValue returns an error if v contains a byte that cannot be part
// of an HTTP header value: 0x00 to 0x1F, or 0x7F. The error does not contain
// v. The config package applies it to the fixed text of a header value; the
// hub applies it to the value after expansion.
func CheckHeaderValue(v string) error {
	for i := 0; i < len(v); i++ {
		if c := v[i]; c < 0x20 || c == 0x7f {
			return errHeaderValue
		}
	}
	return nil
}
