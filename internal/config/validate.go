package config

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Messages. None of them is built from a value of the file. Each follows
// "<source>: <key>: ".
const (
	msgSyntax = "invalid TOML syntax"

	msgUnknownKey    = "unknown key"
	msgTableRequired = "this table is required"

	msgKindRequired = `is required ("docker" or "exec")`
	msgKindUnknown  = `must be "docker" or "exec"`

	msgRequiredForDocker   = `is required when upstream.kind is "docker"`
	msgRequiredForExec     = `is required when upstream.kind is "exec"`
	msgNotAllowedForDocker = `is not allowed when upstream.kind is "docker"`
	msgNotAllowedForExec   = `is not allowed when upstream.kind is "exec"`

	msgEmpty           = "must not be empty"
	msgImageWhitespace = "must not contain whitespace"
	msgImageDash       = `must not start with "-"`
	msgCommandRelative = `must be a command name without "/" or an absolute path (relative paths are not supported)`
	msgPortRange       = "must be between 1 and 65535"
	msgPathSlash       = `must start with "/"`
	msgPathChars       = `must not contain "?", "#", whitespace or control characters`
	msgPathPercent     = `must not contain "%" (the path is used as written; percent-encoding is not supported)`
	msgNUL             = "must not contain a NUL character"
	msgDuration        = `must be a duration in quotes, such as "30s" or "5m"`
	msgReadyTimeout    = "must be between 1s and 5m"
	msgIdleTimeout     = "must be greater than zero"
	msgExecNeedsPort   = "an exec upstream needs ${port} here or in an [inject.env] value"

	msgName          = "name must match [A-Za-z_][A-Za-z0-9_]*"
	msgSecretRef     = `must be a secret reference that starts with "op://" or "env:" (do not write the secret itself)`
	msgSecretUnused  = "is not referenced by any value in [inject.headers] or [inject.env]"
	msgHeaderName    = "name must be a valid HTTP header name"
	msgHeaderReserve = "name is reserved for the client or the hub and cannot be injected"
	msgHeaderDup     = "name duplicates another header (header names are case-insensitive)"
	msgHeaderValue   = "value must not contain control characters"
	msgEnvDocker     = `this name is not allowed when upstream.kind is "docker" (PATH, HOME and DOCKER_* would also change the docker command itself)`
	msgEnvNUL        = "value must not contain a NUL character"

	msgTmplUnclosed  = `has an unclosed "${" (write "$$" for a literal "$")`
	msgTmplUnknown   = `has an unknown placeholder (only ${secrets.NAME} and ${port} exist; write "$$" for a literal "$")`
	msgTmplNoSecrets = "must not use ${secrets.NAME} (secrets must not appear in command-line arguments; use [inject.headers] or [inject.env])"
	msgTmplNoPort    = "must not use ${port} (header values can only use ${secrets.NAME})"
	msgTmplUndefined = "uses a secret that is not defined in [secrets]"
)

// reservedHeaders cannot be injected: the client or the hub decides them
// (docs/dev/design/m1-hub/ §3.1, §6.2). Lower case.
var reservedHeaders = map[string]bool{
	"host":              true,
	"content-length":    true,
	"content-type":      true,
	"content-encoding":  true,
	"accept":            true,
	"accept-encoding":   true,
	"expect":            true,
	"last-event-id":     true,
	"connection":        true,
	"transfer-encoding": true,
	"upgrade":           true,
	"te":                true,
	"trailer":           true,
	"keep-alive":        true,
	"x-relay-error":     true,
}

// reservedHeaderPrefixes are reserved as a whole. Lower case.
var reservedHeaderPrefixes = []string{"proxy-", "mcp-"}

// presence says what a lookup in a table found.
type presence int

const (
	absent  presence = iota // the key is not there
	invalid                 // the key is there with the wrong type (a problem was recorded)
	valid
)

// place says which placeholders a value may use.
type place struct{ secrets, port bool }

type validator struct {
	problems []Problem
	kind     Kind            // "" until upstream.kind is known to be valid
	defined  map[string]bool // names in [secrets] that have the form of a name
	used     map[string]bool // secrets referenced from [inject.headers] or [inject.env]
	portUsed bool            // ${port} appears in upstream.args or [inject.env]
}

func newValidator() *validator {
	return &validator{defined: make(map[string]bool), used: make(map[string]bool)}
}

func (v *validator) add(key, message string) {
	v.problems = append(v.problems, Problem{Key: key, Message: message})
}

// config walks the decoded document. The returned Config is only meaningful
// if no problem was recorded.
func (v *validator) config(doc map[string]any) *Config {
	v.unknownKeys(doc, "", "upstream", "secrets", "inject", "lifecycle")

	cfg := &Config{
		Upstream:  Upstream{Path: defaultPath, ReadyTimeout: defaultReadyTimeout},
		Secrets:   make(map[string]string),
		Lifecycle: Lifecycle{IdleTimeout: defaultIdleTimeout},
	}

	// [secrets] comes first: the placeholders are checked against its names.
	if tbl, st := v.tableAt(doc, "", "secrets"); st == valid {
		cfg.Secrets = v.secrets(tbl)
	}

	switch tbl, st := v.tableAt(doc, "", "upstream"); st {
	case absent:
		v.add("upstream", msgTableRequired)
	case valid:
		cfg.Upstream = v.upstream(tbl)
	}

	if tbl, st := v.tableAt(doc, "", "inject"); st == valid {
		v.unknownKeys(tbl, "inject", "headers", "env")
		if headers, st := v.tableAt(tbl, "inject", "headers"); st == valid {
			cfg.Headers = v.headers(headers)
		}
		if env, st := v.tableAt(tbl, "inject", "env"); st == valid {
			cfg.Env = v.env(env)
		}
	}

	if tbl, st := v.tableAt(doc, "", "lifecycle"); st == valid {
		v.unknownKeys(tbl, "lifecycle", "idle_timeout")
		if d, st := v.durationAt(tbl, "lifecycle", "idle_timeout"); st == valid {
			if d <= 0 {
				v.add("lifecycle.idle_timeout", msgIdleTimeout)
			}
			cfg.Lifecycle.IdleTimeout = d
		}
	}

	// An exec upstream learns its port only through ${port}.
	if v.kind == KindExec && !v.portUsed {
		v.add("upstream.args", msgExecNeedsPort)
	}
	for name := range v.defined {
		if !v.used[name] {
			v.add(joinKey("secrets", name), msgSecretUnused)
		}
	}
	return cfg
}

func (v *validator) upstream(tbl map[string]any) Upstream {
	const p = "upstream"
	v.unknownKeys(tbl, p, "kind", "image", "command", "args", "port", "path", "ready_path", "ready_timeout")
	u := Upstream{Path: defaultPath, ReadyTimeout: defaultReadyTimeout}

	switch kind, st := v.stringAt(tbl, p, "kind"); {
	case st == absent:
		v.add("upstream.kind", msgKindRequired)
	case st == valid && (Kind(kind) == KindDocker || Kind(kind) == KindExec):
		u.Kind = Kind(kind)
		v.kind = u.Kind
	case st == valid:
		v.add("upstream.kind", msgKindUnknown)
	}

	// Keys that belong to one kind. If the kind is not known, only the form
	// of the values is checked.
	image, imageSt := v.stringAt(tbl, p, "image")
	switch {
	case u.Kind == KindExec && imageSt != absent:
		v.add("upstream.image", msgNotAllowedForExec)
	case u.Kind == KindDocker && imageSt == absent:
		v.add("upstream.image", msgRequiredForDocker)
	case imageSt == valid:
		if image == "" {
			v.add("upstream.image", msgEmpty)
		}
		if strings.ContainsFunc(image, unicode.IsSpace) {
			v.add("upstream.image", msgImageWhitespace)
		}
		if strings.HasPrefix(image, "-") {
			v.add("upstream.image", msgImageDash)
		}
		// A NUL cannot be part of a command-line argument: docker would
		// fail to start. Say so now, before any secret is resolved.
		if hasNUL(image) {
			v.add("upstream.image", msgNUL)
		}
		u.Image = image
	}

	port, portSt := v.intAt(tbl, p, "port")
	switch {
	case u.Kind == KindExec && portSt != absent:
		v.add("upstream.port", msgNotAllowedForExec)
	case u.Kind == KindDocker && portSt == absent:
		v.add("upstream.port", msgRequiredForDocker)
	case portSt == valid:
		if port < 1 || port > math.MaxUint16 {
			v.add("upstream.port", msgPortRange)
		} else {
			u.Port = int(port)
		}
	}

	command, commandSt := v.stringAt(tbl, p, "command")
	switch {
	case u.Kind == KindDocker && commandSt != absent:
		v.add("upstream.command", msgNotAllowedForDocker)
	case u.Kind == KindExec && commandSt == absent:
		v.add("upstream.command", msgRequiredForExec)
	case commandSt == valid:
		switch {
		case command == "":
			v.add("upstream.command", msgEmpty)
		case strings.Contains(command, "/") && !strings.HasPrefix(command, "/"):
			v.add("upstream.command", msgCommandRelative)
		}
		// Not a case of the switch: a relative path with a NUL has both
		// problems.
		if hasNUL(command) {
			v.add("upstream.command", msgNUL)
		}
		u.Command = command
	}

	if raw, ok := tbl["args"]; ok {
		// Written as [[upstream.args]] (an array of tables), the value has a
		// type of its own. Treat it like an array written in brackets, so
		// that each element is reported. (An array of inline tables,
		// args = [{ ... }], already is a []any.)
		if tables, ok := raw.([]map[string]any); ok {
			list := make([]any, len(tables))
			for i, tbl := range tables {
				list[i] = tbl
			}
			raw = list
		}
		if list, ok := raw.([]any); !ok {
			v.add("upstream.args", typeMessage("an array of strings", raw))
		} else {
			for i, elem := range list {
				key := "upstream.args[" + strconv.Itoa(i) + "]"
				s, ok := elem.(string)
				if !ok {
					v.add(key, typeMessage("a string", elem))
					continue
				}
				tmpl, fixed := v.template(key, s, place{port: true})
				if hasNUL(fixed) {
					v.add(key, msgNUL)
				}
				u.Args = append(u.Args, tmpl)
			}
		}
	}

	if path, st := v.stringAt(tbl, p, "path"); st == valid {
		v.checkPath("upstream.path", path)
		u.Path = path
	}
	if path, st := v.stringAt(tbl, p, "ready_path"); st == valid {
		v.checkPath("upstream.ready_path", path)
		u.ReadyPath = path
	}
	if d, st := v.durationAt(tbl, p, "ready_timeout"); st == valid {
		if d < time.Second || d > 5*time.Minute {
			v.add("upstream.ready_timeout", msgReadyTimeout)
		}
		u.ReadyTimeout = d
	}
	return u
}

func (v *validator) checkPath(key, path string) {
	if !strings.HasPrefix(path, "/") {
		v.add(key, msgPathSlash)
	}
	bad := func(r rune) bool {
		return r == '?' || r == '#' || unicode.IsSpace(r) || unicode.IsControl(r)
	}
	if strings.ContainsFunc(path, bad) {
		v.add(key, msgPathChars)
	}
	// The hub puts the path into URL.Path, which escapes "%" as "%25"; the
	// readiness check parses it as part of a URL, which decodes "%XX". With a
	// "%", the two could reach different paths, so v1 does not allow it.
	if strings.Contains(path, "%") {
		v.add(key, msgPathPercent)
	}
}

// hasNUL reports whether s contains a NUL byte, which no command-line
// argument can hold.
func hasNUL(s string) bool { return strings.IndexByte(s, 0) >= 0 }

func (v *validator) secrets(tbl map[string]any) map[string]string {
	out := make(map[string]string, len(tbl))
	for name, raw := range tbl {
		key := joinKey("secrets", name)
		nameOK := isName(name)
		if nameOK {
			v.defined[name] = true
		} else {
			v.add(key, msgName)
		}
		ref, ok := raw.(string)
		switch {
		case !ok:
			v.add(key, typeMessage("a string", raw))
		case !strings.HasPrefix(ref, "op://") && !strings.HasPrefix(ref, "env:"):
			v.add(key, msgSecretRef)
		case nameOK:
			out[name] = ref
		}
	}
	return out
}

func (v *validator) headers(tbl map[string]any) []Pair {
	var pairs []Pair
	byLower := make(map[string][]string)
	for name, raw := range tbl {
		key := joinKey("inject.headers", name)
		switch {
		case !isHeaderName(name):
			v.add(key, msgHeaderName)
		case isReservedHeader(name):
			v.add(key, msgHeaderReserve)
		default:
			lower := strings.ToLower(name)
			byLower[lower] = append(byLower[lower], name)
		}
		s, ok := raw.(string)
		if !ok {
			v.add(key, typeMessage("a string", raw))
			continue
		}
		tmpl, fixed := v.template(key, s, place{secrets: true})
		if CheckHeaderValue(fixed) != nil {
			v.add(key, msgHeaderValue)
		}
		pairs = append(pairs, Pair{Name: name, Value: tmpl})
	}
	for _, names := range byLower {
		if len(names) > 1 {
			for _, name := range names {
				v.add(joinKey("inject.headers", name), msgHeaderDup)
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		ci, cj := http.CanonicalHeaderKey(pairs[i].Name), http.CanonicalHeaderKey(pairs[j].Name)
		if ci != cj {
			return ci < cj
		}
		return pairs[i].Name < pairs[j].Name
	})
	return pairs
}

func (v *validator) env(tbl map[string]any) []Pair {
	var pairs []Pair
	for name, raw := range tbl {
		key := joinKey("inject.env", name)
		switch {
		case !isName(name):
			v.add(key, msgName)
		case v.kind == KindDocker && isDockerCLIEnv(name):
			v.add(key, msgEnvDocker)
		}
		s, ok := raw.(string)
		if !ok {
			v.add(key, typeMessage("a string", raw))
			continue
		}
		tmpl, fixed := v.template(key, s, place{secrets: true, port: true})
		if strings.IndexByte(fixed, 0) >= 0 {
			v.add(key, msgEnvNUL)
		}
		pairs = append(pairs, Pair{Name: name, Value: tmpl})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Name < pairs[j].Name })
	return pairs
}

// isDockerCLIEnv reports whether name would also change the docker command:
// [inject.env] is laid over the environment of `docker run` so that the
// values can be passed with -e NAME (docs/dev/design/m1-hub/ §5.2).
func isDockerCLIEnv(name string) bool {
	return name == "PATH" || name == "HOME" || strings.HasPrefix(name, "DOCKER_")
}

// template checks the placeholders of one value. It returns the template and
// its fixed text (the value without the placeholders).
func (v *validator) template(key, raw string, pl place) (Template, string) {
	segs, issues := scanTemplate(raw)
	for _, issue := range issues {
		switch issue {
		case issueUnclosed:
			v.add(key, msgTmplUnclosed)
		case issueUnknown:
			v.add(key, msgTmplUnknown)
		}
	}
	for _, s := range segs {
		switch {
		case !s.isRef:
		case s.ref == RefPort:
			if pl.port {
				v.portUsed = true
			} else {
				v.add(key, msgTmplNoPort)
			}
		case !pl.secrets:
			v.add(key, msgTmplNoSecrets)
		case !v.defined[s.ref.Name]:
			v.add(key, msgTmplUndefined)
		default:
			v.used[s.ref.Name] = true
		}
	}
	return Template{raw: raw}, literals(segs)
}

// unknownKeys records every key of tbl that is not in known.
func (v *validator) unknownKeys(tbl map[string]any, parent string, known ...string) {
	for name := range tbl {
		found := false
		for _, k := range known {
			if name == k {
				found = true
				break
			}
		}
		if !found {
			v.add(joinKey(parent, name), msgUnknownKey)
		}
	}
}

func (v *validator) tableAt(tbl map[string]any, parent, name string) (map[string]any, presence) {
	raw, ok := tbl[name]
	if !ok {
		return nil, absent
	}
	sub, ok := raw.(map[string]any)
	if !ok {
		v.add(joinKey(parent, name), typeMessage("a table", raw))
		return nil, invalid
	}
	return sub, valid
}

func (v *validator) stringAt(tbl map[string]any, parent, name string) (string, presence) {
	raw, ok := tbl[name]
	if !ok {
		return "", absent
	}
	s, ok := raw.(string)
	if !ok {
		v.add(joinKey(parent, name), typeMessage("a string", raw))
		return "", invalid
	}
	return s, valid
}

func (v *validator) intAt(tbl map[string]any, parent, name string) (int64, presence) {
	raw, ok := tbl[name]
	if !ok {
		return 0, absent
	}
	n, ok := raw.(int64)
	if !ok {
		v.add(joinKey(parent, name), typeMessage("an integer", raw))
		return 0, invalid
	}
	return n, valid
}

// durationAt reads a duration in the form of time.ParseDuration. A value of
// another type gets the same message as a string that is not a duration (the
// hint to add quotes alone would lead to "30", which is not one either).
func (v *validator) durationAt(tbl map[string]any, parent, name string) (time.Duration, presence) {
	raw, ok := tbl[name]
	if !ok {
		return 0, absent
	}
	s, ok := raw.(string)
	if !ok {
		v.add(joinKey(parent, name), msgDuration)
		return 0, invalid
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		// The error of time.ParseDuration quotes its input: do not wrap it.
		v.add(joinKey(parent, name), msgDuration)
		return 0, invalid
	}
	return d, valid
}

// typeMessage says which type was expected and which was found, without the
// value.
func typeMessage(want string, got any) string {
	var found string
	switch got.(type) {
	case string:
		found = "a string"
	case bool:
		found = "a boolean"
	case int64:
		found = "an integer"
	case float64:
		found = "a float"
	case time.Time:
		found = "a date or time"
	case map[string]any:
		found = "a table"
	case []any, []map[string]any:
		found = "an array"
	default:
		found = "a value of another type"
	}
	msg := "must be " + want + ", not " + found
	if want == "a string" {
		switch got.(type) {
		case bool:
			msg += ` (write "true" or "false" in quotes)`
		case int64, float64, time.Time:
			msg += " (put the value in quotes)"
		}
	}
	return msg
}

// joinKey appends one key to a dotted key. A part that is not a bare TOML
// key is quoted and escaped: a quoted key can hold any character, including
// a newline, and every problem has to stay on one line.
func joinKey(parent, name string) string {
	if !isBareKey(name) {
		name = strconv.Quote(name)
	}
	if parent == "" {
		return name
	}
	return parent + "." + name
}

func isBareKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_', c == '-', 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		default:
			return false
		}
	}
	return true
}

// isHeaderName reports whether s is an HTTP token (RFC 9110 §5.6.2).
func isHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isReservedHeader(name string) bool {
	lower := strings.ToLower(name)
	if reservedHeaders[lower] {
		return true
	}
	for _, prefix := range reservedHeaderPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}
