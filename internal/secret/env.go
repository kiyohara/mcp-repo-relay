package secret

import (
	"context"
	"errors"
	"strings"
)

// errEnvRefForm describes the form of an env: reference. It does not repeat
// the reference.
var errEnvRefForm = errors.New("want env:<NAME>, where NAME matches [A-Za-z_][A-Za-z0-9_]*")

// EnvProvider resolves env:<NAME> references from Env, a list of "NAME=value"
// entries. It never reads the environment of its own process. When a name
// occurs more than once, the last entry counts (as in os/exec).
type EnvProvider struct{ Env []string }

// Scheme returns "env".
func (p *EnvProvider) Scheme() string { return envScheme }

// Check reports KindInvalidRef for a malformed reference and KindNotSet for a
// variable that is unset or empty. It runs nothing.
func (p *EnvProvider) Check(ref string) error {
	if _, err := p.lookup(ref); err != nil {
		return err
	}
	return nil
}

// Resolve returns the values of refs in order and stops at the first failure.
func (p *EnvProvider) Resolve(ctx context.Context, refs []string) ([]Value, error) {
	values := make([]Value, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, contextError(ref, err)
		}
		value, err := p.lookup(ref)
		if err != nil {
			return nil, err
		}
		values = append(values, NewValue(value))
	}
	return values, nil
}

func (p *EnvProvider) lookup(ref string) (string, *Error) {
	name, ok := strings.CutPrefix(ref, envPrefix)
	if !ok || !validEnvName(name) {
		return "", &Error{Kind: KindInvalidRef, Ref: ref, Err: errEnvRefForm}
	}
	prefix := name + "="
	for i := len(p.Env) - 1; i >= 0; i-- {
		if value, found := strings.CutPrefix(p.Env[i], prefix); found {
			if value == "" {
				break
			}
			return value, nil
		}
	}
	return "", &Error{Kind: KindNotSet, Ref: ref}
}

// validEnvName reports whether name matches [A-Za-z_][A-Za-z0-9_]*.
func validEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '_', 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z':
		case '0' <= c && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}
