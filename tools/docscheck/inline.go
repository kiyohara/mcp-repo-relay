package main

import (
	"html"
	"regexp"
	"strings"
)

// inline is what a piece of Markdown text (a paragraph, a heading, a cell of a
// table) contains. The positions are byte offsets in the text.
type inline struct {
	code    []codeSpan
	html    []htmlSpan // tags, comments and <https://...> links
	escapes []int      // the "\" of an escaped character
	links   []inlineLink
}

type codeSpan struct{ start, end, ticks int }

type htmlSpan struct {
	start, end int
	comment    bool
}

// inlineLink is [text](dest), or [text][label] with reference set. For an
// image, start is the "[" after the "!".
type inlineLink struct {
	start, textEnd, end int
	image, reference    bool
	dest, label         string
}

const attribute = `[A-Za-z_:][A-Za-z0-9_:.-]*(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>` + "`" + `]+))?`

var (
	tag        = regexp.MustCompile(`^</?[A-Za-z][A-Za-z0-9-]*(?:\s+` + attribute + `)*\s*/?>`)
	autolink   = regexp.MustCompile(`^<[A-Za-z][A-Za-z0-9+.-]{1,31}:[^\s<>]*>`)
	labelAhead = regexp.MustCompile(`^\[((?:[^\[\]\\]|\\.)*)\]`)
	titleAhead = regexp.MustCompile(`^\s+(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\((?:[^()\\]|\\.)*\))`)
)

const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

func isEscape(s string, i int) bool {
	return s[i] == '\\' && i+1 < len(s) && strings.IndexByte(punctuation, s[i+1]) >= 0
}

// scanInline reads s from left to right, as CommonMark does: what starts first
// wins, so a "[" inside a code span opens no link.
func scanInline(s string) inline {
	var out inline
	var brackets []int
	for i := 0; i < len(s); {
		switch s[i] {
		case '\\':
			if isEscape(s, i) {
				out.escapes = append(out.escapes, i)
				i++
			}
			i++
		case '`':
			n := countByte(s[i:], '`')
			end := closingTicks(s, i+n, n)
			if end < 0 {
				i += n
				continue
			}
			out.code = append(out.code, codeSpan{i, end, n})
			i = end
		case '<':
			sp, ok := htmlAt(s, i)
			if !ok {
				i++
				continue
			}
			out.html = append(out.html, sp)
			i = sp.end
		case '[':
			brackets = append(brackets, i)
			i++
		case ']':
			if len(brackets) == 0 {
				i++
				continue
			}
			l := inlineLink{start: brackets[len(brackets)-1], textEnd: i}
			brackets = brackets[:len(brackets)-1]
			l.image = l.start > 0 && s[l.start-1] == '!'
			i++
			if dest, end, ok := destination(s, i); ok {
				l.dest, l.end = dest, end
				out.links = append(out.links, l)
				i = end
			} else if m := labelAhead.FindStringSubmatch(s[i:]); m != nil {
				l.reference, l.label, l.end = true, m[1], i+len(m[0])
				if strings.TrimSpace(l.label) == "" {
					l.label = s[l.start+1 : l.textEnd]
				}
				out.links = append(out.links, l)
				// The label is read again: in [a][b](c) without a definition
				// of b, [b](c) is a link.
			}
		default:
			i++
		}
	}
	return out
}

func countByte(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// closingTicks returns the end of the code span that n backticks opened, or -1.
func closingTicks(s string, from, n int) int {
	for i := from; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := countByte(s[i:], '`')
		i += run
		if run == n {
			return i
		}
	}
	return -1
}

func htmlAt(s string, i int) (htmlSpan, bool) {
	if strings.HasPrefix(s[i:], "<!--") {
		end := strings.Index(s[i:], "-->")
		if end < 0 {
			return htmlSpan{}, false
		}
		return htmlSpan{i, i + end + len("-->"), true}, true
	}
	for _, re := range []*regexp.Regexp{tag, autolink} {
		if m := re.FindString(s[i:]); m != "" {
			return htmlSpan{i, i + len(m), false}, true
		}
	}
	return htmlSpan{}, false
}

// destination reads "(dest "title")" at i.
func destination(s string, i int) (dest string, end int, ok bool) {
	if i >= len(s) || s[i] != '(' {
		return "", 0, false
	}
	i = skipSpace(s, i+1)
	raw, i := rawDestination(s, i)
	if i < 0 {
		return "", 0, false
	}
	if m := titleAhead.FindString(s[i:]); m != "" {
		i += len(m)
	}
	i = skipSpace(s, i)
	if i >= len(s) || s[i] != ')' {
		return "", 0, false
	}
	return unescape(raw), i + 1, true
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\n') {
		i++
	}
	return i
}

// rawDestination reads <dest>, or a destination without spaces and with
// balanced parentheses. The returned position is -1 when there is none.
func rawDestination(s string, i int) (string, int) {
	if i < len(s) && s[i] == '<' {
		for j := i + 1; j < len(s) && s[j] != '\n' && s[j] != '<'; j++ {
			if s[j] == '>' {
				return s[i+1 : j], j + 1
			}
			if isEscape(s, j) {
				j++
			}
		}
		return "", -1
	}
	start, depth := i, 0
	for i < len(s) && s[i] > ' ' {
		switch {
		case isEscape(s, i):
			i++
		case s[i] == '(':
			depth++
		case s[i] == ')':
			if depth == 0 {
				return s[start:i], i
			}
			depth--
		}
		i++
	}
	if depth != 0 {
		return "", -1
	}
	return s[start:i], i
}

// unescape removes the backslash escapes and resolves the HTML entities of a
// destination.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if isEscape(s, i) {
			i++
		}
		b.WriteByte(s[i])
	}
	return html.UnescapeString(b.String())
}

// normalizeLabel makes the labels of references comparable: they ignore case
// and the amount of white space.
func normalizeLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
