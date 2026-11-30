package config

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Kind is how the hub starts the upstream MCP server.
type Kind string

// The values of upstream.kind.
const (
	// KindDocker runs the upstream as a container (docker run).
	KindDocker Kind = "docker"
	// KindExec runs the upstream as a child process.
	KindExec Kind = "exec"
)

// Defaults for keys that may be omitted.
const (
	defaultPath         = "/mcp"
	defaultReadyTimeout = 30 * time.Second
	defaultIdleTimeout  = 30 * time.Minute
)

// Load reads the file at path and parses it with Parse, using path as the
// source name. If the file cannot be read, the error wraps the error of the os
// package and is not an *Error.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read server definition: %w", err)
	}
	return Parse(data, path)
}

// Parse parses and validates a server definition. source is the file name
// used in messages.
//
// If the definition is not valid, the error is an *Error that lists every
// problem found (a TOML syntax error is reported alone, because nothing else
// can be checked then). No message contains a value from data.
func Parse(data []byte, source string) (*Config, error) {
	var doc map[string]any
	// Decoding into an untyped map keeps type mismatches out of the parser,
	// so the only errors it can return are syntax errors.
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, &Error{Source: source, Problems: []Problem{syntaxProblem(err)}}
	}
	v := newValidator()
	cfg := v.config(doc)
	if len(v.problems) > 0 {
		return nil, &Error{Source: source, Problems: sortProblems(v.problems)}
	}
	return cfg, nil
}

// syntaxProblem turns an error of the TOML parser into a Problem. It takes
// the line number and nothing else: the text of the parser can contain the
// beginning, or all, of an unquoted value.
func syntaxProblem(err error) Problem {
	p := Problem{Message: msgSyntax}
	var pe toml.ParseError
	if errors.As(err, &pe) && pe.Position.Line > 0 {
		p.Line = pe.Position.Line
	}
	return p
}

// Config is a validated server definition.
//
// Args, Headers and Env are nil when the definition has none. Secrets is
// never nil.
type Config struct {
	// Upstream is the [upstream] table.
	Upstream Upstream
	// Secrets maps the names in [secrets] to their references. Each reference
	// starts with "op://" or "env:"; nothing more is checked here.
	Secrets map[string]string
	// Headers is [inject.headers], sorted by the canonical form of the name
	// (http.CanonicalHeaderKey). Name is kept as written.
	Headers []Pair
	// Env is [inject.env], sorted by name.
	Env []Pair
	// Lifecycle is the [lifecycle] table.
	Lifecycle Lifecycle
}

// Upstream is the [upstream] table.
type Upstream struct {
	// Kind is "docker" or "exec".
	Kind Kind
	// Image is the container image (docker only).
	Image string
	// Command is the executable: a name without "/" that is looked up in
	// PATH, or an absolute path (exec only).
	Command string
	// Args are the arguments of the upstream. They can use ${port} and never
	// refer to secrets.
	Args []Template
	// Port is the port the upstream listens on inside the container (docker
	// only).
	Port int
	// Path is the MCP endpoint of the upstream. The default is "/mcp".
	Path string
	// ReadyPath is the path of the readiness check. If it is empty, the hub
	// uses Path and accepts any HTTP status.
	ReadyPath string
	// ReadyTimeout is how long the hub waits for the upstream to become
	// ready. The default is 30s.
	ReadyTimeout time.Duration
}

// Lifecycle is the [lifecycle] table.
type Lifecycle struct {
	// IdleTimeout is how long the hub stays up without requests. The default
	// is 30m.
	IdleTimeout time.Duration
}

// Pair is one entry of [inject.headers] or [inject.env].
type Pair struct {
	// Name is the header or variable name, as written.
	Name string
	// Value is the value, with its placeholders not yet expanded.
	Value Template
}

// Error lists the problems of one server definition.
type Error struct {
	// Source is the file name that was passed to Parse or Load.
	Source string
	// Problems is never empty. A syntax error is the only problem. Other
	// problems are sorted by Key and then by Message, both in byte order.
	Problems []Problem
}

// Error returns one line per problem: "<source>: <key>: <message>" or, for a
// syntax error, "<source>:<line>: <message>" ("<source>: <message>" if the
// line is not known).
func (e *Error) Error() string {
	if len(e.Problems) == 0 {
		return e.Source + ": invalid server definition"
	}
	var b strings.Builder
	for i, p := range e.Problems {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(e.Source)
		switch {
		case p.Key != "":
			b.WriteString(": ")
			b.WriteString(p.Key)
		case p.Line > 0:
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(p.Line))
		}
		b.WriteString(": ")
		b.WriteString(p.Message)
	}
	return b.String()
}

// Problem is one thing that is wrong in a server definition.
type Problem struct {
	// Key is the dotted key, such as "upstream.image" or
	// "inject.headers.Authorization". An element of upstream.args is
	// "upstream.args[0]". A part that is not a bare TOML key is quoted and
	// escaped, as in `inject.headers."X Bad"`. It is empty for a syntax
	// error.
	Key string
	// Line is the line of a syntax error, or 0 if it is not known. It is 0
	// for every other problem.
	Line int
	// Message says what is wrong. It never contains a value from the file or
	// the text of the TOML parser.
	Message string
}

// sortProblems sorts by Key and then by Message, and drops exact duplicates
// (two placeholders in one value can have the same problem).
func sortProblems(ps []Problem) []Problem {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Key != ps[j].Key {
			return ps[i].Key < ps[j].Key
		}
		return ps[i].Message < ps[j].Message
	})
	out := ps[:0]
	for i, p := range ps {
		if i > 0 && p == ps[i-1] {
			continue
		}
		out = append(out, p)
	}
	return out
}
