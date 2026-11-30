package secret

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Resolver checks and resolves named references with the providers it was
// given.
type Resolver struct{ providers []Provider }

// NewResolver returns a Resolver that uses providers in the given order. When
// two providers have the same scheme, the first one is used.
func NewResolver(providers ...Provider) *Resolver {
	r := &Resolver{}
	for _, p := range providers {
		if p != nil {
			r.providers = append(r.providers, p)
		}
	}
	return r
}

// providerIndex returns the index of the provider for scheme, or -1.
func (r *Resolver) providerIndex(scheme string) int {
	if scheme == "" {
		return -1
	}
	for i, p := range r.providers {
		if p.Scheme() == scheme {
			return i
		}
	}
	return -1
}

// check looks at one named reference without running anything.
func (r *Resolver) check(name, ref string) *Error {
	i := r.providerIndex(SchemeOf(ref))
	if i < 0 {
		return &Error{Kind: KindUnsupportedScheme, Name: name, Ref: ref}
	}
	if err := r.providers[i].Check(ref); err != nil {
		return withName(err, name, ref, KindInvalidRef)
	}
	return nil
}

// Check looks at every reference of named (name → reference) and returns all
// problems at once, in the order of the names, joined with errors.Join. Each
// one is an *Error with Name set. It runs nothing.
func (r *Resolver) Check(named map[string]string) error {
	var problems []error
	for _, name := range sortedNames(named) {
		if err := r.check(name, named[name]); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// Resolve resolves named (name → reference) and returns name → value. It goes
// through the providers in the order they were given to NewResolver, and
// through the references of each provider in the order of their names. A
// reference that several names share is resolved once.
//
// Before any provider resolves anything, every reference is checked as in
// Check, so that a mistake that needs no approval is reported first. Resolve
// stops at the first failure and returns it as an *Error with Name set (for a
// shared reference, the first of its names).
func (r *Resolver) Resolve(ctx context.Context, named map[string]string) (map[string]Value, error) {
	names := sortedNames(named)
	refsOf := make([][]string, len(r.providers))
	firstName := make(map[string]string, len(names))
	for _, name := range names {
		ref := named[name]
		if err := r.check(name, ref); err != nil {
			return nil, err
		}
		if _, seen := firstName[ref]; seen {
			continue
		}
		firstName[ref] = name
		i := r.providerIndex(SchemeOf(ref))
		refsOf[i] = append(refsOf[i], ref)
	}

	resolved := make(map[string]Value, len(firstName))
	for i, p := range r.providers {
		refs := refsOf[i]
		if len(refs) == 0 {
			continue
		}
		values, err := p.Resolve(ctx, refs)
		if err != nil {
			var e *Error
			if errors.As(err, &e) && e != nil {
				return nil, withName(e, firstName[e.Ref], e.Ref, KindFailed)
			}
			return nil, &Error{Kind: KindFailed, Err: err}
		}
		if len(values) != len(refs) {
			return nil, &Error{
				Kind: KindInvalidValue,
				Name: firstName[refs[0]],
				Ref:  refs[0],
				Err:  fmt.Errorf("the %s provider returned %d values for %d references", p.Scheme(), len(values), len(refs)),
			}
		}
		for j, ref := range refs {
			resolved[ref] = values[j]
		}
	}

	out := make(map[string]Value, len(names))
	for _, name := range names {
		out[name] = resolved[named[name]]
	}
	return out, nil
}

func sortedNames(named map[string]string) []string {
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
