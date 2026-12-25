package config

import (
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// dummyToken is the made-up token of the fixtures (docs/dev/test-doubles/ §3).
const dummyToken = "github_pat_dummyA1"

// Messages that are built from the expected and the found type.
const (
	msgStringNotBool    = `must be a string, not a boolean (write "true" or "false" in quotes)`
	msgStringNotInteger = "must be a string, not an integer (put the value in quotes)"
	msgStringNotFloat   = "must be a string, not a float (put the value in quotes)"
	msgStringNotDate    = "must be a string, not a date or time (put the value in quotes)"
	msgStringNotArray   = "must be a string, not an array"
	msgStringNotTable   = "must be a string, not a table"
)

// invalidFixtures lists, for every file in testdata/invalid, the problems in
// the order in which Parse has to report them: by key, then by message, both
// in byte order. The files cover the rows of docs/dev/design/m1-hub/ §3.1.
var invalidFixtures = []struct {
	file string
	want []Problem
}{
	// Unknown keys and tables.
	{"unknown-keys.toml", []Problem{
		{Key: "inject.cookies", Message: msgUnknownKey},
		{Key: "inject.header", Message: msgUnknownKey},
		{Key: "lifecycle.idle", Message: msgUnknownKey},
		{Key: "server", Message: msgUnknownKey},
		{Key: "title", Message: msgUnknownKey},
		{Key: "upstream.Image", Message: msgUnknownKey},
		{Key: "upstream.docker_args", Message: msgUnknownKey},
		{Key: "upstream.extra", Message: msgUnknownKey},
	}},
	// Strict types.
	{"wrong-types.toml", []Problem{
		{Key: "inject.env.DEBUG", Message: msgStringNotBool},
		{Key: "inject.env.LEVEL", Message: msgStringNotArray},
		{Key: "inject.env.NESTED", Message: msgStringNotTable},
		{Key: "inject.headers.X-MCP-Readonly", Message: msgStringNotBool},
		{Key: "inject.headers.X-Number", Message: msgStringNotInteger},
		{Key: "lifecycle.idle_timeout", Message: msgDuration},
		{Key: "secrets.A_TOKEN", Message: msgSecretUnused},
		{Key: "secrets.A_TOKEN", Message: msgStringNotDate},
		{Key: "upstream.args", Message: "must be an array of strings, not a string"},
		{Key: "upstream.image", Message: msgStringNotInteger},
		{Key: "upstream.path", Message: msgStringNotFloat},
		{Key: "upstream.port", Message: "must be an integer, not a string"},
		{Key: "upstream.ready_path", Message: msgStringNotBool},
		{Key: "upstream.ready_timeout", Message: msgDuration},
	}},
	{"wrong-table-types.toml", []Problem{
		{Key: "inject.env", Message: "must be a table, not an integer"},
		{Key: "inject.headers", Message: "must be a table, not a string"},
		{Key: "lifecycle", Message: "must be a table, not a string"},
		{Key: "secrets", Message: "must be a table, not an array"},
		{Key: "upstream", Message: "must be a table, not a string"},
	}},

	// upstream.kind, and the keys that belong to one kind.
	{"no-upstream.toml", []Problem{
		{Key: "upstream", Message: msgTableRequired},
	}},
	{"kind-missing.toml", []Problem{
		{Key: "upstream.kind", Message: msgKindRequired},
	}},
	{"kind-unknown.toml", []Problem{
		{Key: "upstream.image", Message: msgImageWhitespace},
		{Key: "upstream.image", Message: msgImageDash},
		{Key: "upstream.kind", Message: msgKindUnknown},
	}},
	{"docker-required.toml", []Problem{
		{Key: "upstream.command", Message: msgNotAllowedForDocker},
		{Key: "upstream.image", Message: msgRequiredForDocker},
		{Key: "upstream.port", Message: msgRequiredForDocker},
	}},
	{"exec-required.toml", []Problem{
		{Key: "upstream.command", Message: msgRequiredForExec},
		{Key: "upstream.image", Message: msgNotAllowedForExec},
		{Key: "upstream.port", Message: msgNotAllowedForExec},
	}},

	// upstream.image, upstream.port, upstream.command.
	{"docker-image-whitespace.toml", []Problem{{Key: "upstream.image", Message: msgImageWhitespace}}},
	{"docker-image-dash.toml", []Problem{{Key: "upstream.image", Message: msgImageDash}}},
	{"docker-image-empty.toml", []Problem{{Key: "upstream.image", Message: msgEmpty}}},
	{"docker-port-zero.toml", []Problem{{Key: "upstream.port", Message: msgPortRange}}},
	{"docker-port-too-large.toml", []Problem{{Key: "upstream.port", Message: msgPortRange}}},
	{"exec-command-relative.toml", []Problem{{Key: "upstream.command", Message: msgCommandRelative}}},

	// upstream.args and ${port}.
	{"exec-no-port.toml", []Problem{{Key: "upstream.args", Message: msgExecNeedsPort}}},
	{"args-placeholders.toml", []Problem{
		{Key: "upstream.args[1]", Message: msgTmplNoSecrets},
		{Key: "upstream.args[2]", Message: msgStringNotInteger},
		{Key: "upstream.args[3]", Message: msgTmplUnknown},
		{Key: "upstream.args[4]", Message: msgTmplUnclosed},
		{Key: "upstream.args[5]", Message: msgTmplNoSecrets},
	}},

	// upstream.path, upstream.ready_path, the durations.
	{"path.toml", []Problem{
		{Key: "upstream.path", Message: msgPathSlash},
		{Key: "upstream.ready_path", Message: msgPathChars},
	}},
	{"ready-timeout-not-duration.toml", []Problem{{Key: "upstream.ready_timeout", Message: msgDuration}}},
	{"ready-timeout-range.toml", []Problem{{Key: "upstream.ready_timeout", Message: msgReadyTimeout}}},
	{"idle-timeout.toml", []Problem{{Key: "lifecycle.idle_timeout", Message: msgIdleTimeout}}},

	// [secrets].
	{"secrets.toml", []Problem{
		{Key: `secrets.""`, Message: msgName},
		{Key: `secrets."with space"`, Message: msgName},
		{Key: "secrets.1ST", Message: msgName},
		{Key: "secrets.EMPTY", Message: msgSecretRef},
		{Key: "secrets.ENV_SPACE", Message: msgSecretRef},
		{Key: "secrets.GITHUB_TOKEN", Message: msgSecretRef},
		{Key: "secrets.OP_UPPER", Message: msgSecretRef},
		{Key: "secrets.UNUSED", Message: msgSecretUnused},
		{Key: "secrets.WITH-DASH", Message: msgName},
	}},

	// [inject.headers].
	{"headers-names.toml", []Problem{
		{Key: `inject.headers.""`, Message: msgHeaderName},
		{Key: `inject.headers."X Space"`, Message: msgHeaderName},
		{Key: `inject.headers."X-Line\nTwo"`, Message: msgHeaderName},
		{Key: `inject.headers."X-Ünï"`, Message: msgHeaderName},
		{Key: `inject.headers."X:Colon"`, Message: msgHeaderName},
		{Key: "inject.headers.X-DUP", Message: msgHeaderDup},
		{Key: "inject.headers.X-Dup", Message: msgHeaderDup},
		{Key: "inject.headers.x-dup", Message: msgHeaderDup},
	}},
	{"headers-reserved.toml", reservedProblems(
		"Host", "content-length", "Content-Type", "CONTENT-ENCODING", "Accept", "accept-encoding",
		"Expect", "Last-Event-ID", "Connection", "Transfer-Encoding", "Upgrade", "te", "Trailer",
		"Keep-Alive", "Proxy-Authorization", "proxy-anything", "Mcp-Session-Id", "MCP-Protocol-Version",
		"mcp-method", "X-Relay-Error",
	)},
	{"headers-values.toml", []Problem{
		{Key: "inject.headers.X-Bad-Name", Message: msgTmplUnknown},
		{Key: "inject.headers.X-Del", Message: msgHeaderValue},
		{Key: "inject.headers.X-Empty", Message: msgTmplUnknown},
		{Key: "inject.headers.X-Lower-Name", Message: msgTmplUndefined},
		{Key: "inject.headers.X-Nested", Message: msgTmplUnknown},
		{Key: "inject.headers.X-Newline", Message: msgHeaderValue},
		{Key: "inject.headers.X-Nul", Message: msgHeaderValue},
		{Key: "inject.headers.X-Port", Message: msgTmplNoPort},
		{Key: "inject.headers.X-Raw-Token", Message: msgTmplUnknown},
		{Key: "inject.headers.X-Raw-Token", Message: msgTmplNoPort},
		{Key: "inject.headers.X-Tab", Message: msgHeaderValue},
		{Key: "inject.headers.X-Unclosed", Message: msgTmplUnclosed},
		{Key: "inject.headers.X-Undefined", Message: msgTmplUndefined},
		{Key: "inject.headers.X-Unknown", Message: msgTmplUnknown},
	}},

	// [inject.env].
	{"env-names.toml", []Problem{
		{Key: `inject.env.""`, Message: msgName},
		{Key: `inject.env."A=B"`, Message: msgName},
		{Key: `inject.env."NAME "`, Message: msgName},
		{Key: "inject.env.1ST", Message: msgName},
		{Key: "inject.env.WITH-DASH", Message: msgName},
	}},
	{"env-docker-names.toml", []Problem{
		{Key: "inject.env.DOCKER_", Message: msgEnvDocker},
		{Key: "inject.env.DOCKER_CONFIG", Message: msgEnvDocker},
		{Key: "inject.env.DOCKER_HOST", Message: msgEnvDocker},
		{Key: "inject.env.HOME", Message: msgEnvDocker},
		{Key: "inject.env.PATH", Message: msgEnvDocker},
	}},
	{"env-values.toml", []Problem{
		{Key: "inject.env.NUL", Message: msgEnvNUL},
		{Key: "inject.env.UNCLOSED", Message: msgTmplUnclosed},
		{Key: "inject.env.UNDEFINED", Message: msgTmplUndefined},
		{Key: "inject.env.UNKNOWN", Message: msgTmplUnknown},
	}},

	// A raw token in every kind of value (docs/dev/design/m1-hub/ §4.2, row A).
	{"raw-token.toml", []Problem{
		{Key: "inject.env.GITHUB_PERSONAL_ACCESS_TOKEN", Message: msgEnvNUL},
		{Key: "inject.env.PATH", Message: msgEnvDocker},
		{Key: "inject.headers.Authorization", Message: msgTmplUnknown},
		{Key: "inject.headers.X-Control", Message: msgHeaderValue},
		{Key: "inject.headers.X-Other", Message: msgTmplUndefined},
		{Key: "lifecycle.idle_timeout", Message: msgDuration},
		{Key: "secrets.GITHUB_TOKEN", Message: msgSecretUnused},
		{Key: "secrets.GITHUB_TOKEN", Message: msgSecretRef},
		{Key: "upstream.args[1]", Message: msgTmplNoSecrets},
		{Key: "upstream.args[2]", Message: msgTmplUnknown},
		{Key: "upstream.image", Message: msgImageWhitespace},
		{Key: "upstream.path", Message: msgPathSlash},
		{Key: "upstream.ready_path", Message: msgPathChars},
		{Key: "upstream.ready_timeout", Message: msgDuration},
	}},

	// Several problems at once (the exact text is in TestErrorText).
	{"many-problems.toml", []Problem{
		{Key: "colour", Message: msgUnknownKey},
		{Key: "inject.headers.Host", Message: msgTmplUnknown},
		{Key: "inject.headers.Host", Message: msgTmplNoPort},
		{Key: "inject.headers.Host", Message: msgHeaderReserve},
		{Key: "secrets.A_TOKEN", Message: msgSecretUnused},
		{Key: "secrets.B_TOKEN", Message: msgSecretUnused},
		{Key: "secrets.B_TOKEN", Message: msgSecretRef},
		{Key: "upstream.args", Message: msgExecNeedsPort},
		{Key: "upstream.command", Message: msgCommandRelative},
		{Key: "upstream.port", Message: msgNotAllowedForExec},
	}},
}

// reservedProblems returns the problem of each reserved header name, sorted
// by key.
func reservedProblems(names ...string) []Problem {
	var ps []Problem
	for _, name := range names {
		ps = append(ps, Problem{Key: "inject.headers." + name, Message: msgHeaderReserve})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Key < ps[j].Key })
	return ps
}

// problemsOf parses a definition and returns its problems (nil if it is
// valid). It also checks what holds for every error of Parse.
func problemsOf(t *testing.T, data []byte, source string) []Problem {
	t.Helper()
	cfg, err := Parse(data, source)
	if err == nil {
		if cfg == nil {
			t.Fatalf("Parse returned neither a Config nor an error")
		}
		return nil
	}
	if cfg != nil {
		t.Errorf("Parse returned a Config together with an error")
	}
	var cerr *Error
	if !errors.As(err, &cerr) {
		t.Fatalf("Parse = %v, want *Error", err)
	}
	if cerr.Source != source {
		t.Errorf("Source = %q, want %q", cerr.Source, source)
	}
	if len(cerr.Problems) == 0 {
		t.Fatalf("*Error has no problems")
	}
	// One line per problem, each starting with the source.
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != len(cerr.Problems) {
		t.Errorf("Error() has %d lines for %d problems:\n%s", len(lines), len(cerr.Problems), err)
	}
	for i, line := range lines {
		if i < len(cerr.Problems) {
			if want := source + ": " + cerr.Problems[i].Key + ": " + cerr.Problems[i].Message; line != want {
				t.Errorf("line %d of Error() = %q, want %q", i+1, line, want)
			}
		}
	}
	for _, p := range cerr.Problems {
		if p.Line != 0 {
			t.Errorf("problem %q has Line = %d, want 0 (only syntax errors have a line)", p.Key, p.Line)
		}
	}
	// A made-up token in the input must not come back, whatever the problem.
	if off, found := leakOffset(err.Error(), dummyToken, 8); found {
		t.Errorf("Error() contains 8 bytes of the dummy token (at offset %d of the token)", off)
	}
	return cerr.Problems
}

func TestInvalidFixtures(t *testing.T) {
	for _, c := range invalidFixtures {
		t.Run(c.file, func(t *testing.T) {
			got := problemsOf(t, readFixture(t, filepath.Join("invalid", c.file)), c.file)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("problems of %s:\n got: %s\nwant: %s", c.file, formatProblems(got), formatProblems(c.want))
			}
		})
	}
}

func formatProblems(ps []Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString("\n  " + p.Key + ": " + p.Message)
	}
	return b.String()
}

// Every file in testdata/invalid is in the table, and every file in
// testdata/valid parses.
func TestFixturesAreAllUsed(t *testing.T) {
	used := make(map[string]bool)
	for _, c := range invalidFixtures {
		used[c.file] = true
	}
	for _, name := range fixtureNames(t, "invalid") {
		if !used[name] {
			t.Errorf("testdata/invalid/%s is not in the test table", name)
		}
	}
	for _, name := range fixtureNames(t, "valid") {
		parseFixture(t, filepath.Join("valid", name))
	}
}

// The fixtures with a raw token do contain it: otherwise the leak check in
// problemsOf would pass without testing anything.
func TestRawTokenFixturesContainTheToken(t *testing.T) {
	for _, name := range []string{"raw-token.toml", "secrets.toml", "headers-values.toml"} {
		if !strings.Contains(string(readFixture(t, filepath.Join("invalid", name))), dummyToken) {
			t.Errorf("testdata/invalid/%s does not contain the dummy token", name)
		}
	}
}

// The text of Error for several problems, written out in full.
func TestErrorText(t *testing.T) {
	_, err := Parse(readFixture(t, "invalid/many-problems.toml"), "dir/many.toml")
	if err == nil {
		t.Fatalf("Parse succeeded")
	}
	want := strings.Join([]string{
		`dir/many.toml: colour: unknown key`,
		`dir/many.toml: inject.headers.Host: has an unknown placeholder (only ${secrets.NAME} and ${port} exist; write "$$" for a literal "$")`,
		`dir/many.toml: inject.headers.Host: must not use ${port} (header values can only use ${secrets.NAME})`,
		`dir/many.toml: inject.headers.Host: name is reserved for the client or the hub and cannot be injected`,
		`dir/many.toml: secrets.A_TOKEN: is not referenced by any value in [inject.headers] or [inject.env]`,
		`dir/many.toml: secrets.B_TOKEN: is not referenced by any value in [inject.headers] or [inject.env]`,
		`dir/many.toml: secrets.B_TOKEN: must be a secret reference that starts with "op://" or "env:" (do not write the secret itself)`,
		`dir/many.toml: upstream.args: an exec upstream needs ${port} here or in an [inject.env] value`,
		`dir/many.toml: upstream.command: must be a command name without "/" or an absolute path (relative paths are not supported)`,
		`dir/many.toml: upstream.port: is not allowed when upstream.kind is "exec"`,
	}, "\n")
	if got := err.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant:\n%s", got, want)
	}
}

// Parse never returns an *Error without problems, but Error must not panic or
// return an empty text for one that was built by hand.
func TestErrorTextWithoutProblems(t *testing.T) {
	if got, want := (&Error{Source: "a.toml"}).Error(), "a.toml: invalid server definition"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// Messages follow the rules of docs/dev/design/m1-hub/ §9.2: they start in
// lower case and do not end with a period.
func TestMessageStyle(t *testing.T) {
	seen := make(map[string]bool)
	for _, c := range invalidFixtures {
		for _, p := range c.want {
			if seen[p.Message] {
				continue
			}
			seen[p.Message] = true
			if first := p.Message[0]; first < 'a' || first > 'z' {
				t.Errorf("message %q does not start with a lower-case letter", p.Message)
			}
			if strings.HasSuffix(p.Message, ".") {
				t.Errorf("message %q ends with a period", p.Message)
			}
		}
	}
}

const (
	dockerHead = "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = 8082\n"
	execHead   = "[upstream]\nkind = \"exec\"\ncommand = \"server\"\nargs = [\"--port\", \"${port}\"]\n"
)

// Variants of the rules that the fixture files show once: boundaries, and
// inputs that must be accepted. want is nil for a valid definition.
func TestValidationVariants(t *testing.T) {
	one := func(key, message string) []Problem { return []Problem{{Key: key, Message: message}} }
	dockerWith := func(line string) string {
		return "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = 8082\n" + line + "\n"
	}
	dockerImage := func(literal string) string {
		return "[upstream]\nkind = \"docker\"\nport = 8082\nimage = " + literal + "\n"
	}
	dockerPort := func(literal string) string {
		return "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = " + literal + "\n"
	}
	execCommand := func(literal string) string {
		return "[upstream]\nkind = \"exec\"\nargs = [\"${port}\"]\ncommand = " + literal + "\n"
	}

	cases := []struct {
		name string
		doc  string
		want []Problem
	}{
		// The document as a whole.
		{"empty file", "", one("upstream", msgTableRequired)},
		{"UTF-8 byte order mark", "\xef\xbb\xbf" + dockerHead, nil},
		{"CRLF line ends", strings.ReplaceAll(dockerHead, "\n", "\r\n"), nil},
		{"dotted keys instead of tables", "upstream.kind = \"exec\"\nupstream.command = \"server\"\ninject.env.PORT = \"${port}\"\n", nil},
		{"array of tables", "[[upstream]]\nkind = \"docker\"\n", one("upstream", "must be a table, not an array")},
		{"inject is not a table", "inject = 1\n" + dockerHead, one("inject", "must be a table, not an integer")},
		{"kind is not a string", "[upstream]\nkind = 1\n", one("upstream.kind", msgStringNotInteger)},
		{"kind is empty", "[upstream]\nkind = \"\"\n", one("upstream.kind", msgKindUnknown)},
		{"kind in another case", "[upstream]\nkind = \"Docker\"\n", one("upstream.kind", msgKindUnknown)},

		// upstream.image: no whitespace of any kind, no leading "-".
		{"image with a tab", dockerImage(`"a\tb"`), one("upstream.image", msgImageWhitespace)},
		{"image with a newline", dockerImage(`"a\nb"`), one("upstream.image", msgImageWhitespace)},
		{"image with an ideographic space", dockerImage("\"a\u3000b\""), one("upstream.image", msgImageWhitespace)},
		{"image with a dash inside", dockerImage(`"registry.example.test:5000/a-b/c@sha256:00"`), nil},
		{"image with NUL", dockerImage(`"example.test/server:1\u0000"`), one("upstream.image", msgNUL)},
		{"image with NUL and a dash first", dockerImage(`"-a\u0000b"`), []Problem{
			{Key: "upstream.image", Message: msgNUL},
			{Key: "upstream.image", Message: msgImageDash},
		}},

		// upstream.port: 1 to 65535, an integer.
		{"port -1", dockerPort("-1"), one("upstream.port", msgPortRange)},
		{"port 1", dockerPort("1"), nil},
		{"port 65535", dockerPort("65535"), nil},
		{"port as a float", dockerPort("8082.0"), one("upstream.port", "must be an integer, not a float")},

		// upstream.command: a name without "/" or an absolute path.
		{"command name", execCommand(`"server"`), nil},
		{"command name with a dot", execCommand(`"server.sh"`), nil},
		{"command absolute", execCommand(`"/opt/x/bin/server"`), nil},
		{"command relative without dot", execCommand(`"bin/server"`), one("upstream.command", msgCommandRelative)},
		{"command relative to the parent", execCommand(`"../server"`), one("upstream.command", msgCommandRelative)},
		{"command empty", execCommand(`""`), one("upstream.command", msgEmpty)},
		{"command name with NUL", execCommand(`"ser\u0000ver"`), one("upstream.command", msgNUL)},
		{"command absolute with NUL", execCommand(`"/opt/x/bin/server\u0000"`), one("upstream.command", msgNUL)},
		{"command relative with NUL", execCommand(`"bin/ser\u0000ver"`), []Problem{
			{Key: "upstream.command", Message: msgCommandRelative},
			{Key: "upstream.command", Message: msgNUL},
		}},

		// upstream.path and upstream.ready_path.
		{"path is the root", dockerWith(`path = "/"`), nil},
		{"path with ordinary characters", dockerWith(`path = "/a/b-c_d.e~"`), nil},
		{"path with a percent-encoded space", dockerWith(`path = "/a%20b"`), one("upstream.path", msgPathPercent)},
		{"path with an encoded percent sign", dockerWith(`path = "/a%25"`), one("upstream.path", msgPathPercent)},
		{"path with a bare percent sign", dockerWith(`path = "/mcp%zz"`), one("upstream.path", msgPathPercent)},
		{"path with a percent sign and a query", dockerWith(`path = "/a%20?b"`), []Problem{
			{Key: "upstream.path", Message: msgPathPercent},
			{Key: "upstream.path", Message: msgPathChars},
		}},
		{"ready_path with a percent sign", dockerWith(`ready_path = "/.well-known/%6Fauth"`), one("upstream.ready_path", msgPathPercent)},
		{"path and ready_path without a percent sign", dockerWith("path = \"/mcp\"\nready_path = \"/.well-known/oauth-protected-resource\""), nil},
		{"path without ready_path", dockerWith(`path = "/v1/mcp"`), nil},
		{"ready_path without path", dockerWith(`ready_path = "/healthz"`), nil},
		{"path empty", dockerWith(`path = ""`), one("upstream.path", msgPathSlash)},
		{"path with a fragment", dockerWith(`path = "/a#b"`), one("upstream.path", msgPathChars)},
		{"path with a space", dockerWith(`path = "/a b"`), one("upstream.path", msgPathChars)},
		{"path with a tab", dockerWith(`path = "/a\tb"`), one("upstream.path", msgPathChars)},
		{"path with DEL", dockerWith(`path = "/a\u007Fb"`), one("upstream.path", msgPathChars)},
		{"path with NUL", dockerWith(`path = "/a\u0000b"`), one("upstream.path", msgPathChars)},
		{"path with both problems", dockerWith(`path = "mcp?x=1"`), []Problem{
			{Key: "upstream.path", Message: msgPathChars},
			{Key: "upstream.path", Message: msgPathSlash},
		}},
		{"ready_path empty", dockerWith(`ready_path = ""`), one("upstream.ready_path", msgPathSlash)},
		{"ready_path with a space", dockerWith(`ready_path = "/a b"`), one("upstream.ready_path", msgPathChars)},

		// upstream.ready_timeout: time.ParseDuration, 1s to 5m.
		{"ready_timeout 1s", dockerWith(`ready_timeout = "1s"`), nil},
		{"ready_timeout 5m", dockerWith(`ready_timeout = "5m"`), nil},
		{"ready_timeout 1m30s", dockerWith(`ready_timeout = "1m30s"`), nil},
		{"ready_timeout 999ms", dockerWith(`ready_timeout = "999ms"`), one("upstream.ready_timeout", msgReadyTimeout)},
		{"ready_timeout 5m0.001s", dockerWith(`ready_timeout = "5m0.001s"`), one("upstream.ready_timeout", msgReadyTimeout)},
		{"ready_timeout negative", dockerWith(`ready_timeout = "-30s"`), one("upstream.ready_timeout", msgReadyTimeout)},
		{"ready_timeout without a unit", dockerWith(`ready_timeout = "30"`), one("upstream.ready_timeout", msgDuration)},
		{"ready_timeout empty", dockerWith(`ready_timeout = ""`), one("upstream.ready_timeout", msgDuration)},

		// lifecycle.idle_timeout: greater than zero.
		{"idle_timeout 1ns", dockerHead + "[lifecycle]\nidle_timeout = \"1ns\"\n", nil},
		{"idle_timeout 720h", dockerHead + "[lifecycle]\nidle_timeout = \"720h\"\n", nil},
		{"idle_timeout negative", dockerHead + "[lifecycle]\nidle_timeout = \"-30m\"\n", one("lifecycle.idle_timeout", msgIdleTimeout)},
		{"idle_timeout not a duration", dockerHead + "[lifecycle]\nidle_timeout = \"never\"\n", one("lifecycle.idle_timeout", msgDuration)},

		// upstream.args: every element is a string.
		{"args empty", dockerWith(`args = []`), nil},
		{"args with ordinary values", dockerWith(`args = ["http", "--port=${port}", "a b", "$$x", ""]`), nil},
		{"args with NUL", dockerWith(`args = ["http", "--flag", "a\u0000b"]`), one("upstream.args[2]", msgNUL)},
		{"args with NUL next to ${port}", dockerWith(`args = ["--port=${port}\u0000"]`), one("upstream.args[0]", msgNUL)},
		// The dummy token checks that only the place is shown, not the value.
		{"args with NUL and a token", dockerWith(`args = ["http", "` + dummyToken + `\u0000"]`), one("upstream.args[1]", msgNUL)},
		{"args with NUL in two elements", dockerWith(`args = ["\u0000", "http", "\u0000"]`), []Problem{
			{Key: "upstream.args[0]", Message: msgNUL},
			{Key: "upstream.args[2]", Message: msgNUL},
		}},
		{"args with inline tables only", dockerWith(`args = [{ a = 1 }, { b = 2 }]`), []Problem{
			{Key: "upstream.args[0]", Message: msgStringNotTable},
			{Key: "upstream.args[1]", Message: msgStringNotTable},
		}},
		// [[upstream.args]] is decoded with another type than an array in
		// brackets; it is reported the same way.
		{"args as an array of tables", dockerHead + "[[upstream.args]]\na = 1\n[[upstream.args]]\nb = 2\n", []Problem{
			{Key: "upstream.args[0]", Message: msgStringNotTable},
			{Key: "upstream.args[1]", Message: msgStringNotTable},
		}},
		{"args with a nested array", dockerWith(`args = ["http", ["--port", "1"]]`), one("upstream.args[1]", msgStringNotArray)},
		{"args is a table", dockerHead + "[upstream.args]\na = 1\n", one("upstream.args", "must be an array of strings, not a table")},

		// ${port} of an exec upstream.
		{"exec: ${port} in a header does not count", "[upstream]\nkind = \"exec\"\ncommand = \"server\"\n[inject.headers]\n\"X-Port\" = \"${port}\"\n", []Problem{
			{Key: "inject.headers.X-Port", Message: msgTmplNoPort},
			{Key: "upstream.args", Message: msgExecNeedsPort},
		}},
		{"docker: ${port} is not needed", dockerHead + "args = [\"http\"]\n", nil},
		{"unknown kind: ${port} is not asked for", "[upstream]\nkind = \"podman\"\n", one("upstream.kind", msgKindUnknown)},

		// [secrets].
		{"secret used only in inject.env", dockerHead + "[secrets]\nA = \"env:A\"\n[inject.env]\nA = \"${secrets.A}\"\n", nil},
		{"secret used only in args", "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = 8082\nargs = [\"${secrets.A}\"]\n[secrets]\nA = \"env:A\"\n", []Problem{
			{Key: "secrets.A", Message: msgSecretUnused},
			{Key: "upstream.args[0]", Message: msgTmplNoSecrets},
		}},
		{"reference with only the prefix", dockerHead + "[secrets]\nA = \"op://\"\nB = \"env:\"\n[inject.env]\nA = \"${secrets.A}${secrets.B}\"\n", nil},
		{"secret names are case-sensitive", dockerHead + "[secrets]\nA = \"env:A\"\na = \"env:B\"\n[inject.env]\nX = \"${secrets.A}\"\n", one("secrets.a", msgSecretUnused)},

		// [inject.headers] and [inject.env].
		{"the same problem twice in one value is reported once", dockerHead + "[inject.headers]\n\"X-A\" = \"${a}${b}\"\n", one("inject.headers.X-A", msgTmplUnknown)},
		{"header value with bytes above 0x7F", dockerHead + "[inject.headers]\n\"X-A\" = \"caf\u00e9 \u65e5\u672c\"\n", nil},
		{"header value empty", dockerHead + "[inject.headers]\n\"X-A\" = \"\"\n", nil},
		{"env value with a tab and a newline", dockerHead + "[inject.env]\nA = \"a\\tb\\nc\"\n", nil},
		{"unknown kind: PATH in inject.env is not judged", "[upstream]\nkind = \"podman\"\n[inject.env]\nPATH = \"/usr/bin\"\n", one("upstream.kind", msgKindUnknown)},
		{"exec: ${port} in inject.env", "[upstream]\nkind = \"exec\"\ncommand = \"server\"\n[inject.env]\nPORT = \"${port}\"\n", nil},
		{"a lone $ and $$ are not placeholders", execHead + "[inject.env]\nA = \"$HOME $$ $$$ {port} $\"\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := problemsOf(t, []byte(c.doc), "v.toml")
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("problems:\n got: %s\nwant: %s", formatProblems(got), formatProblems(c.want))
			}
		})
	}
}

// This test records the behaviour as it is now; it does not say that the
// behaviour is the right one. Whether to change it is an open question.
//
// Only values are kept out of errors. A key is shown, so a token that was
// written on the left of "=" by mistake comes back in the error when the key
// has a problem. In [inject.headers] and [inject.env] a bare token has the
// form of a valid name, so it is accepted without any error.
func TestTokenWrittenAsKeyName(t *testing.T) {
	shown := []struct {
		name string
		doc  string
		want []Problem
	}{
		{
			"name of a secret",
			dockerHead + "[secrets]\n" + dummyToken + " = \"op://Vault/Item/token\"\n",
			[]Problem{{Key: "secrets." + dummyToken, Message: msgSecretUnused}},
		},
		{
			"name of a secret, name and value swapped",
			dockerHead + "[secrets]\n" + dummyToken + " = \"GITHUB_TOKEN\"\n",
			[]Problem{
				{Key: "secrets." + dummyToken, Message: msgSecretUnused},
				{Key: "secrets." + dummyToken, Message: msgSecretRef},
			},
		},
		{
			"unknown key at the top level",
			dummyToken + " = \"x\"\n" + dockerHead,
			[]Problem{{Key: dummyToken, Message: msgUnknownKey}},
		},
		{
			"unknown key in [upstream]",
			dockerHead + dummyToken + " = \"x\"\n",
			[]Problem{{Key: "upstream." + dummyToken, Message: msgUnknownKey}},
		},
		{
			"header name that is not a token, name and value swapped",
			dockerHead + "[inject.headers]\n\"Bearer " + dummyToken + "\" = \"Authorization\"\n",
			[]Problem{{Key: `inject.headers."Bearer ` + dummyToken + `"`, Message: msgHeaderName}},
		},
		{
			"environment variable name that is not a name",
			dockerHead + "[inject.env]\n\"" + dummyToken + " \" = \"x\"\n",
			[]Problem{{Key: `inject.env."` + dummyToken + ` "`, Message: msgName}},
		},
	}
	for _, c := range shown {
		t.Run(c.name, func(t *testing.T) {
			// problemsOf is not used here: it fails when the token is in the error.
			_, err := Parse([]byte(c.doc), "v.toml")
			var cerr *Error
			if !errors.As(err, &cerr) {
				t.Fatalf("Parse = %v, want *Error", err)
			}
			if !reflect.DeepEqual(cerr.Problems, c.want) {
				t.Errorf("problems:\n got: %s\nwant: %s", formatProblems(cerr.Problems), formatProblems(c.want))
			}
			if !strings.Contains(err.Error(), dummyToken) {
				t.Errorf("Error() does not show the key any more; update this test and the notes on key names")
			}
		})
	}

	accepted := []struct {
		name string
		doc  string
	}{
		{"bare header name", dockerHead + "[inject.headers]\n" + dummyToken + " = \"x\"\n"},
		{"bare environment variable name", dockerHead + "[inject.env]\n" + dummyToken + " = \"x\"\n"},
	}
	for _, c := range accepted {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Parse([]byte(c.doc), "v.toml")
			if err != nil {
				t.Fatalf("Parse does not accept the name any more; update this test and the notes on key names")
			}
			names := pairs(cfg.Headers)
			names = append(names, pairs(cfg.Env)...)
			if want := []string{dummyToken + "=x"}; !reflect.DeepEqual(names, want) {
				t.Errorf("the Config has %d entries, want the one with the token as its name", len(names))
			}
		})
	}
}

// Each reserved header name is refused in any case, and so is every name
// with a reserved prefix (docs/dev/design/m1-hub/ §3.1).
func TestReservedHeaderNames(t *testing.T) {
	reserved := []string{
		"Host", "Content-Length", "Content-Type", "Content-Encoding", "Accept", "Accept-Encoding",
		"Expect", "Last-Event-ID", "Connection", "Transfer-Encoding", "Upgrade", "TE", "Trailer",
		"Keep-Alive", "X-Relay-Error",
		"Proxy-Authorization", "Proxy-Connection", "Proxy-", "Mcp-Session-Id", "Mcp-Method", "Mcp-",
	}
	for _, name := range reserved {
		for _, written := range []string{name, strings.ToLower(name), strings.ToUpper(name)} {
			doc := dockerHead + "[inject.headers]\n\"" + written + "\" = \"a\"\n"
			got := problemsOf(t, []byte(doc), "v.toml")
			want := []Problem{{Key: "inject.headers." + written, Message: msgHeaderReserve}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("header %q:\n got: %s\nwant: %s", written, formatProblems(got), formatProblems(want))
			}
		}
	}
	for _, name := range []string{"Authorization", "X-MCP-Tools", "X-MCP-Readonly", "Proxy", "Mcp", "TEA", "X-Host", "Accept-Language", "Cookie", "User-Agent"} {
		doc := dockerHead + "[inject.headers]\n\"" + name + "\" = \"a\"\n"
		if got := problemsOf(t, []byte(doc), "v.toml"); got != nil {
			t.Errorf("header %q is refused: %s", name, formatProblems(got))
		}
	}
}

// Which placeholder may be used where (the table of docs/dev/design/m1-hub/ §3.1).
func TestPlaceholderPlaces(t *testing.T) {
	const secrets = "[secrets]\nA = \"env:A\"\n"
	// keep uses the secret in a place where it is allowed, so that it is
	// never reported as unused.
	const keep = "KEEP = \"${secrets.A}\"\n"
	cases := []struct {
		name string
		doc  string
		want []Problem
	}{
		{"header with a secret", dockerHead + secrets + "[inject.headers]\n\"X-A\" = \"${secrets.A}\"\n", nil},
		{"header with the port", dockerHead + secrets + "[inject.headers]\n\"X-A\" = \"${port}\"\n[inject.env]\n" + keep,
			[]Problem{{Key: "inject.headers.X-A", Message: msgTmplNoPort}}},
		{"env with a secret", dockerHead + secrets + "[inject.env]\nX = \"${secrets.A}\"\n", nil},
		{"env with the port", dockerHead + secrets + "[inject.env]\nX = \"${port}\"\n" + keep, nil},
		{"args with a secret", "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = 8082\nargs = [\"${secrets.A}\"]\n" + secrets + "[inject.env]\n" + keep,
			[]Problem{{Key: "upstream.args[0]", Message: msgTmplNoSecrets}}},
		{"args with the port", "[upstream]\nkind = \"docker\"\nimage = \"example.test/server:1\"\nport = 8082\nargs = [\"${port}\"]\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := problemsOf(t, []byte(c.doc), "v.toml")
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("problems:\n got: %s\nwant: %s", formatProblems(got), formatProblems(c.want))
			}
		})
	}
}

// A key can hold any character. Whatever it is, a problem stays on one line.
func TestKeysAreEscaped(t *testing.T) {
	doc := "\"a\\nb\" = 1\n\"tab\\there\" = 1\n\"dotted.key\" = 1\n\"quote\\\"d\" = 1\n" + dockerHead
	got := problemsOf(t, []byte(doc), "v.toml")
	want := []Problem{
		{Key: `"a\nb"`, Message: msgUnknownKey},
		{Key: `"dotted.key"`, Message: msgUnknownKey},
		{Key: `"quote\"d"`, Message: msgUnknownKey},
		{Key: `"tab\there"`, Message: msgUnknownKey},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got: %s\nwant: %s", formatProblems(got), formatProblems(want))
	}
}
