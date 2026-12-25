package e2e

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
)

// errConfig is the error of BuildConfig: the template does not have the
// expected form, or the result does not read back as it must. It quotes
// nothing of the template or of the reference.
var errConfig = errors.New("the server definition for the E2E could not be built from the template")

// BuildConfig returns the server definition that the harness writes to the
// temporary root (docs/dev/design/m4-github-e2e/ §3.3): template (the bytes
// of the preset, preset.Example("github"), which P2b passes), with the value
// of its one entry in [secrets] replaced by ref, encoded as a TOML basic
// string. Every other line stays as it is in the template; only the value of
// that line changes (its trailing comment stays).
//
// The placeholder is not searched and replaced as a string: a reference may
// hold quotes and backslashes (secret.OpProvider.Check accepts them), which a
// text replacement would let break the TOML. Instead, the line of the entry
// is found in the template, its value is replaced, and the result is read
// back with config.Parse: the reference that it gives must be ref, byte for
// byte, and every other part of the definition must be what the template
// gives. Otherwise it fails. The template must parse, and its [secrets] must
// have exactly one entry.
func BuildConfig(template []byte, ref string) ([]byte, error) {
	base, err := config.Parse(template, "template")
	if err != nil || len(base.Secrets) != 1 {
		return nil, errConfig
	}
	var key string
	for k := range base.Secrets {
		key = k
	}

	lines := strings.SplitAfter(string(template), "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(stripComment(line)) == "[secrets]" {
			if start >= 0 {
				return nil, errConfig
			}
			start = i
		}
	}
	if start < 0 {
		return nil, errConfig
	}
	entry := -1
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "[") {
			break
		}
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if entry >= 0 {
			return nil, errConfig
		}
		entry = i
	}
	if entry < 0 {
		return nil, errConfig
	}
	line, err := replaceValue(lines[entry], key, ref)
	if err != nil {
		return nil, err
	}
	lines[entry] = line
	out := []byte(strings.Join(lines, ""))

	got, err := config.Parse(out, "generated")
	if err != nil || len(got.Secrets) != 1 || got.Secrets[key] != ref {
		return nil, errConfig
	}
	got.Secrets, base.Secrets = nil, nil
	if !reflect.DeepEqual(got, base) {
		return nil, errConfig
	}
	return out, nil
}

// replaceValue returns line, `<key> = "<value>"` with an optional comment
// after the value, with the value replaced by ref as a TOML basic string.
// The key may be bare or a basic string; it must be key. The old value must
// be a basic string.
func replaceValue(line, key, ref string) (string, error) {
	eq := strings.IndexByte(line, '=')
	if eq < 0 {
		return "", errConfig
	}
	k := strings.TrimSpace(line[:eq])
	if k != key && k != `"`+key+`"` {
		return "", errConfig
	}
	rest := line[eq+1:]
	lead := len(rest) - len(strings.TrimLeft(rest, " \t"))
	value := rest[lead:]
	if !strings.HasPrefix(value, `"`) || strings.HasPrefix(value, `"""`) {
		return "", errConfig
	}
	end := -1
	for i := 1; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == '"' {
			end = i
			break
		}
	}
	if end < 0 {
		return "", errConfig
	}
	return line[:eq+1] + rest[:lead] + tomlBasicString(ref) + value[end+1:], nil
}

// stripComment drops a comment from a line that holds no string (a table
// header).
func stripComment(line string) string {
	if i := strings.IndexByte(line, '#'); i >= 0 {
		return line[:i]
	}
	return line
}

// tomlBasicString encodes s as a TOML basic string: in double quotes, with
// the quote, the backslash and the control characters escaped.
func tomlBasicString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
