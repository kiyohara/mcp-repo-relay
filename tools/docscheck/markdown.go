package main

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// This is the part of GitHub Flavored Markdown that decides what is a heading,
// what is a link and what is code: blocks (with nested lists and quotes), then
// the text inside them (inline.go). It follows the algorithm of the CommonMark
// specification. The standard library has no Markdown parser, and a search for
// "](" alone would report the examples in code.

type document struct {
	headings    []heading
	ids         []string // <a id> and <a name>
	links       []link
	references  []reference
	definitions map[string]bool // normalized labels of [label]: dest
	texts       []text
	names       map[string]bool // cache of anchors
}

type heading struct {
	text string
	html bool // <h1>...</h1>: text has no Markdown
}

// link is one destination: of [text](dest), of an image, of a [label]: dest
// definition, or of <a href> and <img src>.
type link struct {
	line int
	dest string
}

// reference is a use of [text][label].
type reference struct {
	line  int
	label string
}

// text is text with the code and the HTML comments blanked. It can have
// several lines; line is the number of the first.
type text struct {
	line int
	text string
}

func (d *document) undefinedReferences() []reference {
	var out []reference
	for _, r := range d.references {
		if !d.definitions[normalizeLabel(r.label)] {
			out = append(out, r)
		}
	}
	return out
}

// A container is a block quote, or a list item whose content starts width
// columns to the right of the text around it.
type container struct {
	quote bool
	width int
}

// content returns what follows the mark of the quote or the indentation of the
// item. ok is false when the line does not belong to c.
func (c container) content(line string) (rest string, ok bool) {
	ind := indentation(line)
	switch {
	case c.quote:
		if ind > 3 || ind == len(line) || line[ind] != '>' {
			return "", false
		}
		return strings.TrimPrefix(line[ind+1:], " "), true
	case isBlank(line):
		return "", true
	case ind < c.width:
		return "", false
	}
	return line[c.width:], true
}

type leafKind int

const (
	leafNone leafKind = iota
	leafParagraph
	leafTable
	leafFence
	leafHTML // up to a blank line, or up to htmlEnd
)

type parser struct {
	doc        *document
	containers []container

	leaf  leafKind
	start int      // line number of lines[0]
	lines []string // of a paragraph, or of HTML

	fence   string         // the opening run of a fence
	htmlEnd *regexp.Regexp // nil: a blank line ends the HTML block
}

func parseDocument(src string) *document {
	p := &parser{doc: &document{definitions: map[string]bool{}}}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	n := frontMatter(lines)
	for ; n < len(lines); n++ {
		p.line(n+1, expandTabs(lines[n]))
	}
	p.closeTo(0)
	return p.doc
}

// frontMatter returns the number of lines of the YAML block at the top.
func frontMatter(lines []string) int {
	if strings.TrimRight(lines[0], " ") != "---" {
		return 0
	}
	for i, l := range lines[1:] {
		if strings.TrimRight(l, " ") == "---" {
			return i + 2
		}
	}
	return 0
}

func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	column := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - column%4
			b.WriteString(strings.Repeat(" ", n))
			column += n
			continue
		}
		b.WriteRune(r)
		column++
	}
	return b.String()
}

var (
	atxHeading = regexp.MustCompile(`^(#{1,6})(?: +(.*?))??(?: +#+)? *$`)
	setext     = regexp.MustCompile(`^(?:=+|-+) *$`)
	rulerLine  = regexp.MustCompile(`^(?:(?:\* *){3,}|(?:- *){3,}|(?:_ *){3,})$`)
	fenceOpen  = regexp.MustCompile("^(`{3,})[^`]*$|^(~{3,})")
	listMarker = regexp.MustCompile(`^(?:[-+*]|([0-9]{1,9})[.)])( +|$)`)
	delimiter  = regexp.MustCompile(`^\|? *:?-+:? *(?:\| *:?-+:? *)*\|? *$`)
	definition = regexp.MustCompile(`^ {0,3}\[((?:[^\[\]\\]|\\.)+)\]:[ \n]*(<[^<>\n]*>|[^\s<]\S*)` +
		`(?:[ \n]+(?:"[^"]*"|'[^']*'|\([^()]*\)))? *(?:\n|$)`)

	htmlBlock = regexp.MustCompile(`(?i)^</?(?:address|article|aside|base|basefont|blockquote|body|caption|` +
		`center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|` +
		`frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|nav|noframes|ol|` +
		`optgroup|option|p|param|search|section|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)` +
		`(?:\s|/?>|$)`)
	htmlCode    = regexp.MustCompile(`(?i)^<(?:pre|script|style|textarea)(?:\s|>|$)`)
	htmlCodeEnd = regexp.MustCompile(`(?i)</(?:pre|script|style|textarea)>`)
	commentEnd  = regexp.MustCompile(`-->`)
	htmlHeading = regexp.MustCompile(`(?is)<h[1-6](?:\s[^>]*)?>(.*?)</h[1-6]\s*>`)
	anyTag      = regexp.MustCompile(`<[^>]*>`)
	attributes  = regexp.MustCompile(`([A-Za-z_:][A-Za-z0-9_:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	tagName     = regexp.MustCompile(`^<([A-Za-z][A-Za-z0-9-]*)`)
)

func indentation(s string) int { return countByte(s, ' ') }

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

func (p *parser) line(n int, rest string) {
	matched := 0
	for _, c := range p.containers {
		inside, ok := c.content(rest)
		if !ok {
			break
		}
		rest = inside
		matched++
	}
	all := matched == len(p.containers)

	switch {
	case p.leaf == leafFence && all:
		s := strings.TrimSpace(rest)
		if indentation(rest) < 4 && len(s) >= len(p.fence) && strings.Trim(s, p.fence[:1]) == "" {
			p.leaf = leafNone
		}
		return
	case p.leaf == leafHTML && p.htmlEnd != nil && all:
		p.lines = append(p.lines, rest)
		if p.htmlEnd.MatchString(rest) {
			p.closeTo(matched)
		}
		return
	case p.leaf == leafFence, p.leaf == leafHTML && !all:
		p.closeTo(matched)
	}

	// New blocks. A line can open several: "> - ## heading".
	paragraph := p.leaf == leafParagraph
	for !isBlank(rest) && p.leaf != leafHTML {
		ind := indentation(rest)
		if ind >= 4 {
			if paragraph {
				break // code cannot interrupt a paragraph
			}
			p.closeTo(matched)
			return // an indented code block
		}
		s := rest[ind:]
		if s[0] == '>' {
			p.closeTo(matched)
			p.containers = append(p.containers, container{quote: true})
			rest = strings.TrimPrefix(s[1:], " ")
			matched, all, paragraph = matched+1, true, false
			continue
		}
		if m := atxHeading.FindStringSubmatch(s); m != nil {
			p.closeTo(matched)
			p.heading(n, m[2])
			return
		}
		if m := fenceOpen.FindStringSubmatch(s); m != nil {
			p.closeTo(matched)
			p.leaf, p.fence = leafFence, m[1]+m[2]
			return
		}
		if end, ok := htmlStart(s, paragraph); ok {
			p.closeTo(matched)
			p.leaf, p.htmlEnd, p.start, p.lines = leafHTML, end, n, []string{s}
			if end != nil && end.MatchString(s) {
				p.closeTo(matched)
			}
			return
		}
		if paragraph && all && setext.MatchString(s) {
			first, content := p.start, strings.Join(p.lines, "\n")
			p.leaf, p.lines = leafNone, nil
			p.heading(first, content)
			return
		}
		if rulerLine.MatchString(s) {
			p.closeTo(matched)
			return
		}
		m := listMarker.FindStringSubmatch(s)
		if m == nil {
			break
		}
		empty := isBlank(s[len(m[0]):])
		if paragraph && all {
			if number, err := strconv.Atoi(m[1]); empty || (err == nil && number != 1) {
				break // such an item cannot interrupt a paragraph
			}
		}
		p.closeTo(matched)
		marker, spaces := len(m[0])-len(m[2]), len(m[2])
		if empty || spaces > 4 {
			spaces = 1
		}
		p.containers = append(p.containers, container{width: ind + marker + spaces})
		if empty {
			return
		}
		rest = s[marker+spaces:]
		matched, all, paragraph = matched+1, true, false
	}

	if isBlank(rest) {
		p.closeTo(matched)
		return
	}
	switch {
	case paragraph:
		// Also when !all: a paragraph goes on without the marks of its quote or
		// the indentation of its item.
		if last := len(p.lines) - 1; all && isTable(p.lines[last], rest) {
			header := p.lines[last]
			p.lines = p.lines[:last]
			p.closeTo(matched)
			p.leaf = leafTable
			p.row(n-1, header)
			return
		}
		p.lines = append(p.lines, rest)
	case p.leaf == leafTable && all:
		p.row(n, rest)
	case p.leaf == leafHTML:
		p.lines = append(p.lines, rest)
	default:
		p.closeTo(matched)
		p.leaf, p.start, p.lines = leafParagraph, n, []string{rest}
	}
}

// htmlStart reports whether s starts an HTML block, and what ends it.
func htmlStart(s string, paragraph bool) (end *regexp.Regexp, ok bool) {
	switch {
	case s[0] != '<':
		return nil, false
	case htmlCode.MatchString(s):
		return htmlCodeEnd, true
	case strings.HasPrefix(s, "<!--"):
		return commentEnd, true
	case htmlBlock.MatchString(s):
		return nil, true
	}
	m := tag.FindString(s) // any other tag, alone on its line
	return nil, m != "" && !paragraph && isBlank(s[len(m):])
}

// closeTo ends the open leaf and the containers after the first n.
func (p *parser) closeTo(n int) {
	leaf, lines := p.leaf, p.lines
	p.leaf, p.lines = leafNone, nil
	p.containers = p.containers[:n]
	if len(lines) == 0 {
		return
	}
	switch s := strings.Join(lines, "\n"); leaf {
	case leafParagraph:
		p.paragraph(p.start, s)
	case leafHTML:
		if !htmlCode.MatchString(s) {
			p.html(p.start, s)
		}
	}
}

func (p *parser) paragraph(n int, s string) {
	for {
		m := definition.FindStringSubmatch(s)
		if m == nil || strings.HasPrefix(m[1], "^") { // [^1]: is a footnote
			break
		}
		p.doc.definitions[normalizeLabel(m[1])] = true
		dest := strings.TrimSuffix(strings.TrimPrefix(m[2], "<"), ">")
		p.doc.links = append(p.doc.links, link{n, unescape(dest)})
		n += strings.Count(m[0], "\n")
		s = s[len(m[0]):]
	}
	if s != "" {
		p.inline(n, s)
	}
}

func (p *parser) heading(n int, s string) {
	p.doc.headings = append(p.doc.headings, heading{text: s})
	p.inline(n, s)
}

// row reads the cells of a table one by one: a backtick in one cell does not
// reach the next.
func (p *parser) row(n int, s string) {
	for _, cell := range cells(s) {
		p.inline(n, cell)
	}
}

// cells splits a row at each "|" without a backslash, in code spans too.
func cells(s string) []string {
	const escaped = "\x00"
	s = strings.ReplaceAll(strings.TrimSpace(s), `\|`, escaped)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "|"), "|")
	out := strings.Split(s, "|")
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], escaped, "|")
	}
	return out
}

func isTable(header, line string) bool {
	line = strings.TrimSpace(line)
	return strings.Contains(line, "|") && delimiter.MatchString(line) && len(cells(header)) == len(cells(line))
}

// inline records what the text s, which starts on line n, contains.
func (p *parser) inline(n int, s string) {
	in := scanInline(s)
	lineAt := func(i int) int { return n + strings.Count(s[:i], "\n") }
	for _, l := range in.links {
		switch {
		case !l.reference:
			p.doc.links = append(p.doc.links, link{lineAt(l.textEnd), l.dest})
		case strings.HasPrefix(l.label, "^"): // a footnote
		case l.end < len(s) && s[l.end] == '(': // [a][b](c)
		default:
			p.doc.references = append(p.doc.references, reference{lineAt(l.textEnd), l.label})
		}
	}
	p.tags(n, s, in.html)

	visible := []byte(s)
	for _, sp := range in.code {
		blank(visible, sp.start, sp.end)
	}
	for _, sp := range in.html {
		if sp.comment {
			blank(visible, sp.start, sp.end)
		}
	}
	p.doc.texts = append(p.doc.texts, text{n, string(visible)})
}

// html records what an HTML block contains. There is no Markdown in it.
func (p *parser) html(n int, s string) {
	visible := []byte(s)
	var spans []htmlSpan
	for i := 0; i < len(s); {
		sp, ok := htmlSpan{}, false
		if s[i] == '<' {
			sp, ok = htmlAt(s, i)
		}
		if !ok {
			i++
			continue
		}
		spans = append(spans, sp)
		if sp.comment {
			blank(visible, sp.start, sp.end)
		}
		i = sp.end
	}
	p.tags(n, s, spans)
	for _, m := range htmlHeading.FindAllSubmatch(visible, -1) {
		content := html.UnescapeString(anyTag.ReplaceAllString(string(m[1]), ""))
		p.doc.headings = append(p.doc.headings, heading{text: strings.ReplaceAll(content, "\n", " "), html: true})
	}
	p.doc.texts = append(p.doc.texts, text{n, string(visible)})
}

// tags records the links and the names in HTML tags.
func (p *parser) tags(n int, s string, spans []htmlSpan) {
	for _, sp := range spans {
		m := tagName.FindStringSubmatch(s[sp.start:sp.end])
		if sp.comment || m == nil {
			continue
		}
		name := strings.ToLower(m[1])
		if name != "a" && name != "img" {
			continue
		}
		line := n + strings.Count(s[:sp.start], "\n")
		for _, a := range attributes.FindAllStringSubmatch(s[sp.start+len(m[0]):sp.end], -1) {
			value := html.UnescapeString(a[2] + a[3] + a[4])
			switch key := strings.ToLower(a[1]); {
			case name == "a" && key == "href", name == "img" && key == "src":
				p.doc.links = append(p.doc.links, link{line, value})
			case name == "a" && (key == "id" || key == "name"):
				p.doc.ids = append(p.doc.ids, value)
			}
		}
	}
}

func blank(b []byte, from, to int) {
	for i := from; i < to; i++ {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
}
