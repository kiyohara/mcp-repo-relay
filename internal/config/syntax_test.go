package config

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// neutralSource is the source name of the leak tests. The whole error text
// is searched for parts of the values, so the name must not look like one.
const neutralSource = "x.toml"

// leakOffset reports whether text contains any n consecutive bytes of value,
// and where in value they start. The tests print the offset, not the bytes.
func leakOffset(text, value string, n int) (int, bool) {
	for i := 0; i+n <= len(value); i++ {
		if strings.Contains(text, value[i:i+n]) {
			return i, true
		}
	}
	return 0, false
}

// syntaxCase is one kind of broken input of docs/dev/design/m1-hub/ §3. The
// values are made up: none has the form and length of a real token.
type syntaxCase struct {
	name   string
	file   string // below testdata/syntax; empty if data is set
	data   []byte // inputs that cannot be kept as text files
	line   int
	values []string // what a parser message could repeat
}

var syntaxCases = []syntaxCase{
	{name: "unquoted letters and digits", file: "unquoted-alnum.toml", line: 8, values: []string{"QwErTyUiOpAsDfGh123456"}},
	{name: "unquoted token", file: "unquoted-token.toml", line: 8, values: []string{"github_pat_dummyA1"}},
	{name: "unquoted hex digits", file: "unquoted-hex.toml", line: 8, values: []string{"f01e2d3c4b5a69788796a5b4c3d2e1f0"}},
	{name: "unquoted, digit first", file: "unquoted-digit-first.toml", line: 8, values: []string{"9zYxWvUtSrQpOnMl"}},
	{name: "unquoted digits", file: "unquoted-digits.toml", line: 8, values: []string{"123456789012345678901234567890"}},
	{name: "unquoted date", file: "unquoted-date.toml", line: 8, values: []string{"2026-13-45"}},
	{name: "unquoted base64", file: "unquoted-base64.toml", line: 8, values: []string{"QUJDREVG+R0hJSktM/TU5PUFE="}},
	{name: "characters after true", file: "bool-suffix.toml", line: 8, values: []string{"trueXKCD9"}},
	{name: "bare value in an array", file: "bare-in-array.toml", line: 8, values: []string{"QwErTyUiOpAs"}},
	{name: "bare value in an inline table", file: "bare-in-inline-table.toml", line: 8, values: []string{"QwErTyUiOpAs"}},
	{name: "unclosed basic string", file: "unclosed-basic.toml", line: 8, values: []string{"github_pat_dummyA1"}},
	{name: "unclosed literal string", file: "unclosed-literal.toml", line: 8, values: []string{"github_pat_dummyA1"}},
	// The parser reports the last line of the file (9), not the line where the string starts (8).
	{name: "unclosed multi-line basic string", file: "unclosed-multiline-basic.toml", line: 9, values: []string{"github_pat_dummyA1"}},
	{name: "unclosed multi-line literal string", file: "unclosed-multiline-literal.toml", line: 9, values: []string{"github_pat_dummyA1"}},
	{name: "characters after a string", file: "garbage-after-string.toml", line: 8, values: []string{"QwErTyUiOpAs", "env:API"}},
	{name: "duplicate key", file: "duplicate-key.toml", line: 9, values: []string{"QwErTyUiOpAs", "ZxCvBnMkLjHg"}},
	{name: "duplicate table", file: "duplicate-table.toml", line: 10, values: []string{"QwErTyUiOpAs", "ZxCvBnMkLjHg"}},
	{name: "line without =", file: "no-equals.toml", line: 8, values: []string{"github_pat_dummyA1"}},
	{name: "line with a bare word only", file: "key-only.toml", line: 8, values: []string{"github_pat_dummyA1"}},

	// These are written here as bytes: a text file cannot hold them in a
	// form that survives editors and reviews.
	{
		name:   "NUL in a string",
		data:   []byte("[secrets]\nAPI_TOKEN = \"QwErTy\x00UiOpAs\"\n"),
		line:   2,
		values: []string{"QwErTy", "UiOpAs"},
	},
	{
		name:   "invalid UTF-8 in a string",
		data:   []byte("[secrets]\nAPI_TOKEN = \"QwErTy\xff\xfeUiOpAs\"\n"),
		line:   2,
		values: []string{"QwErTy", "UiOpAs"},
	},
	{
		name:   "UTF-16 (little endian) with a byte order mark",
		data:   append([]byte{0xff, 0xfe}, utf16le("[secrets]\nAPI_TOKEN = \"QwErTyUiOpAs\"\n")...),
		line:   1,
		values: []string{"QwErTyUiOpAs", string(utf16le("QwErTyUiOpAs"))},
	},
	{
		name:   "UTF-16 (big endian) with a byte order mark",
		data:   append([]byte{0xfe, 0xff}, utf16be("[secrets]\nAPI_TOKEN = \"QwErTyUiOpAs\"\n")...),
		line:   1,
		values: []string{"QwErTyUiOpAs", string(utf16be("QwErTyUiOpAs"))},
	},
}

// utf16le and utf16be encode ASCII text as UTF-16.
func utf16le(s string) []byte {
	out := make([]byte, 0, 2*len(s))
	for i := 0; i < len(s); i++ {
		out = append(out, s[i], 0)
	}
	return out
}

func utf16be(s string) []byte {
	out := make([]byte, 0, 2*len(s))
	for i := 0; i < len(s); i++ {
		out = append(out, 0, s[i])
	}
	return out
}

func (c syntaxCase) input(t *testing.T) []byte {
	t.Helper()
	if c.file == "" {
		return c.data
	}
	return readFixture(t, filepath.Join("syntax", c.file))
}

// A syntax error is reported as one problem with the line number and a fixed
// text. Nothing of the file, and nothing of the parser's own message, may
// appear in it (docs/dev/design/m1-hub/ §3).
func TestSyntaxErrorsShowOnlyTheLine(t *testing.T) {
	for _, c := range syntaxCases {
		t.Run(c.name, func(t *testing.T) {
			data := c.input(t)
			// The fixture has to contain what the test looks for. In the
			// UTF-16 inputs the plain text is not there, only its encoding.
			for i, value := range c.values {
				if !strings.Contains(string(data), value) && !strings.Contains(string(data), string(utf16le(value))) && !strings.Contains(string(data), string(utf16be(value))) {
					t.Fatalf("the input does not contain value #%d of the test table", i)
				}
			}

			cfg, err := Parse(data, neutralSource)
			if cfg != nil {
				t.Errorf("Parse returned a Config together with an error")
			}
			var cerr *Error
			if !errors.As(err, &cerr) {
				t.Fatalf("Parse = %v, want *Error", err)
			}
			if cerr.Source != neutralSource {
				t.Errorf("Source = %q, want %q", cerr.Source, neutralSource)
			}
			// The error of the parser must not be reachable from the *Error:
			// a caller that unwraps it could print the parser's own message.
			if inner := errors.Unwrap(err); inner != nil {
				t.Errorf("errors.Unwrap(err) = %T, want nil", inner)
			}
			var pe toml.ParseError
			var pep *toml.ParseError
			if errors.As(err, &pe) || errors.As(err, &pep) {
				t.Errorf("errors.As finds the error of the parser in the *Error")
			}
			want := []Problem{{Line: c.line, Message: "invalid TOML syntax"}}
			if len(cerr.Problems) != 1 || cerr.Problems[0] != want[0] {
				t.Fatalf("Problems = %+v, want %+v", cerr.Problems, want)
			}
			text := err.Error()
			if wantText := neutralSource + ":" + strconv.Itoa(c.line) + ": invalid TOML syntax"; text != wantText {
				t.Errorf("Error() = %q, want %q", text, wantText)
			}
			for i, value := range c.values {
				if off, found := leakOffset(text, value, 4); found {
					t.Errorf("Error() contains 4 bytes of value #%d (at offset %d of the value)", i, off)
				}
			}
		})
	}
}

// The hazard is real: for some of the inputs above, the message of the
// parser itself contains a part of the value. This also shows that
// leakOffset finds such a part.
func TestParserMessagesCanContainValues(t *testing.T) {
	leaking := 0
	for _, c := range syntaxCases {
		var doc map[string]any
		_, err := toml.Decode(string(c.input(t)), &doc)
		if err == nil {
			t.Errorf("%s: the parser accepted the input", c.name)
			continue
		}
		var pe toml.ParseError
		if !errors.As(err, &pe) {
			t.Errorf("%s: the parser returned %T, want toml.ParseError", c.name, err)
			continue
		}
		for _, value := range c.values {
			if _, found := leakOffset(pe.Error(), value, 4); found {
				leaking++
				break
			}
		}
	}
	t.Logf("the parser's own message contains a part of the value for %d of %d inputs", leaking, len(syntaxCases))
	if leaking == 0 {
		t.Errorf("no parser message contains a part of a value; the leak tests may no longer test anything")
	}
}

// An error that is not a toml.ParseError is reported the same way, without a
// line and without its text.
func TestSyntaxProblemWithoutLine(t *testing.T) {
	for name, err := range map[string]error{
		"another error":             errors.New("unexpected: github_pat_dummyA1"),
		"ParseError without a line": toml.ParseError{Message: "github_pat_dummyA1"},
	} {
		t.Run(name, func(t *testing.T) {
			p := syntaxProblem(err)
			if want := (Problem{Message: "invalid TOML syntax"}); p != want {
				t.Errorf("syntaxProblem = %+v, want %+v", p, want)
			}
			cerr := &Error{Source: "dir/server.toml", Problems: []Problem{p}}
			if got, want := cerr.Error(), "dir/server.toml: invalid TOML syntax"; got != want {
				t.Errorf("Error() = %q, want %q", got, want)
			}
		})
	}
}

// Every file in testdata/syntax belongs to a case of the table.
func TestSyntaxFixturesAreAllUsed(t *testing.T) {
	used := make(map[string]bool)
	for _, c := range syntaxCases {
		if c.file != "" {
			used[c.file] = true
		}
	}
	for _, name := range fixtureNames(t, "syntax") {
		if !used[name] {
			t.Errorf("testdata/syntax/%s is not in the test table", name)
		}
	}
}

// fixtureNames lists the .toml files of a folder below testdata.
func fixtureNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join("testdata", dir))
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}
