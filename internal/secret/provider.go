package secret

import (
	"context"
	"strings"
)

// The schemes and their prefixes in a reference.
const (
	opScheme  = "op"
	opPrefix  = "op://"
	envScheme = "env"
	envPrefix = "env:"
)

// SchemeOf returns the scheme of a reference: "op" for "op://...", "env" for
// "env:...", and "" for anything else.
func SchemeOf(ref string) string {
	switch {
	case strings.HasPrefix(ref, opPrefix):
		return opScheme
	case strings.HasPrefix(ref, envPrefix):
		return envScheme
	}
	return ""
}

// Provider resolves the references of one scheme. The implementations are the
// pointers *OpProvider and *EnvProvider.
type Provider interface {
	// Scheme returns the scheme this provider handles, as SchemeOf reports it.
	Scheme() string
	// Check looks at one reference without running anything. The op provider
	// checks the form; the env provider checks the form and that the variable
	// is set (KindNotSet). The error is an *Error with an empty Name.
	Check(ref string) error
	// Resolve resolves references, which must be distinct, in the given
	// order. It stops at the first failure and returns an *Error with an
	// empty Name.
	Resolve(ctx context.Context, refs []string) ([]Value, error)
}
