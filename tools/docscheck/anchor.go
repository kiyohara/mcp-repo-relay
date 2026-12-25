package main

import (
	"html"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// GitHub names the anchor of a heading after its rendered text: lower case,
// only word characters, "-" and spaces kept, and each space turned into "-".
// A heading with the same name as earlier ones gets "-1", "-2" and so on.
//
// GitHub does not document this in full. The rule here is the one of the table
// of contents filter that GitHub published (github.com/gjtorikian/html-pipeline,
// PUNCTUATION_REGEXP = /[^\p{Word}\- ]/u), and it was compared with the
// anchors in the HTML that GitHub renders; see testdata/github/headings.md.

// wordTables is \p{Word} of Ruby's regular expressions.
var wordTables = []*unicode.RangeTable{
	unicode.Letter, unicode.Mark, unicode.Nd, unicode.Nl, unicode.Pc, unicode.Other_Alphabetic,
}

func slug(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-', unicode.In(r, wordTables...):
			return r
		}
		return -1
	}, strings.ToLower(text))
}

// headingAnchors returns the names of the headings, in order.
func (d *document) headingAnchors() []string {
	seen := map[string]int{}
	var names []string
	for _, h := range d.headings {
		text := h.text
		if !h.html {
			text = plainText(text, d.definitions)
		}
		name := slug(strings.TrimSpace(text))
		n := seen[name]
		seen[name]++
		if n > 0 {
			name += "-" + strconv.Itoa(n)
		}
		names = append(names, name)
	}
	return names
}

// anchors returns every name that a "#name" link to the document can use.
func (d *document) anchors() map[string]bool {
	if d.names == nil {
		d.names = map[string]bool{}
		for _, name := range d.headingAnchors() {
			d.names[name] = true
		}
		for _, id := range d.ids {
			d.names[id] = true
		}
	}
	return d.names
}

// plainText returns the text of a heading as it is rendered: without the
// marks of links, images, emphasis with "_" and HTML. The other marks (such as
// "*" and "~~") are punctuation that slug drops anyway.
func plainText(s string, definitions map[string]bool) string {
	in := scanInline(s)
	drop := make([]bool, len(s))
	literal := make([]bool, len(s)) // inside a code span
	mark := func(set []bool, from, to int) {
		for i := from; i < to; i++ {
			set[i] = true
		}
	}
	for _, sp := range in.code {
		n := sp.ticks
		mark(drop, sp.start, sp.start+n)
		mark(literal, sp.start+n, sp.end-n)
		mark(drop, sp.end-n, sp.end)
	}
	for _, sp := range in.html {
		mark(drop, sp.start, sp.end)
	}
	for _, i := range in.escapes {
		drop[i] = true
		literal[i+1] = true
	}
	for _, l := range in.links {
		if l.reference && !definitions[normalizeLabel(l.label)] {
			continue // not a link: the brackets are text
		}
		if l.image {
			mark(drop, l.start-1, l.end) // with the "!"
			continue
		}
		drop[l.start] = true
		mark(drop, l.textEnd, l.end)
	}
	dropUnderscoreEmphasis(s, drop, literal)

	var out, run strings.Builder
	flush := func() {
		out.WriteString(html.UnescapeString(run.String()))
		run.Reset()
	}
	for i := range len(s) {
		switch {
		case drop[i]:
		case literal[i]:
			flush()
			out.WriteByte(s[i])
		case s[i] == '\n':
			run.WriteByte(' ')
		default:
			run.WriteByte(s[i])
		}
	}
	flush()
	return out.String()
}

// dropUnderscoreEmphasis marks the "_" that open or close emphasis. "_" is a
// word character, so one that is only a mark must not reach the anchor.
func dropUnderscoreEmphasis(s string, drop, literal []bool) {
	type opener struct{ start, n int }
	var open []opener
	for i := 0; i < len(s); {
		if s[i] != '_' || drop[i] || literal[i] {
			i++
			continue
		}
		n := 1
		for i+n < len(s) && s[i+n] == '_' && !drop[i+n] && !literal[i+n] {
			n++
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+n:])
		atStart, atEnd := i == 0, i+n == len(s)
		wordBefore := !atStart && (unicode.IsLetter(before) || unicode.IsNumber(before))
		wordAfter := !atEnd && (unicode.IsLetter(after) || unicode.IsNumber(after))
		canOpen := !atEnd && !unicode.IsSpace(after) && !wordBefore
		canClose := !atStart && !unicode.IsSpace(before) && !wordAfter
		if canClose && len(open) > 0 && open[len(open)-1].n == n {
			o := open[len(open)-1]
			open = open[:len(open)-1]
			for j := range n {
				drop[o.start+j] = true
				drop[i+j] = true
			}
		} else if canOpen {
			open = append(open, opener{i, n})
		}
		i += n
	}
}
