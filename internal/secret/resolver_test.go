package secret_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// joined returns the *secret.Error values of an error made by errors.Join.
func joined(t *testing.T, err error) []*secret.Error {
	t.Helper()
	if err == nil {
		return nil
	}
	multi, ok := err.(interface{ Unwrap() []error }) //nolint:errorlint // the error itself must be the joined one
	if !ok {
		t.Fatalf("the error is a %T, want one made by errors.Join: %v", err, err)
	}
	var out []*secret.Error
	for _, one := range multi.Unwrap() {
		e, ok := one.(*secret.Error) //nolint:errorlint // each element itself must be an *Error
		if !ok {
			t.Fatalf("an element is a %T, want *secret.Error: %v", one, one)
		}
		out = append(out, e)
	}
	return out
}

func TestResolverCheckReturnsEveryProblem(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	env := &secret.EnvProvider{Env: []string{"SET=" + dummyToken}}
	// With a provider that could run the mock: the call log at the end shows
	// that Check ran nothing. (Check without a path is in the next test.)
	r := secret.NewResolver(env, mockProvider(t, m))

	named := map[string]string{
		"a_short_op":  "op://Vault/Item",
		"b_good_op":   refToken,
		"c_no_scheme": "plain text",
		"d_unset_env": "env:UNSET",
		"e_bad_env":   "env:1X",
		"f_good_env":  "env:SET",
		"g_empty":     "",
		"h_file":      "file:///etc/passwd",
	}
	err := r.Check(named)
	got := joined(t, err)
	want := []struct {
		name string
		kind secret.Kind
	}{
		{"a_short_op", secret.KindInvalidRef},
		{"c_no_scheme", secret.KindUnsupportedScheme},
		{"d_unset_env", secret.KindNotSet},
		{"e_bad_env", secret.KindInvalidRef},
		{"g_empty", secret.KindUnsupportedScheme},
		{"h_file", secret.KindUnsupportedScheme},
	}
	if len(got) != len(want) {
		t.Fatalf("Check reports %d problems, want %d: %v", len(got), len(want), err)
	}
	for i, w := range want {
		if got[i].Name != w.name || got[i].Kind != w.kind || got[i].Ref != named[w.name] {
			t.Errorf("problem #%d = {Name: %q, Kind: %v, Ref: %q}, want {%q, %v, %q}",
				i, got[i].Name, got[i].Kind, got[i].Ref, w.name, w.kind, named[w.name])
		}
	}
	// errors.As finds the first one.
	if e := asError(t, err); e.Name != "a_short_op" {
		t.Errorf("errors.As finds the problem of %q first", e.Name)
	}
	requireNoLeak(t, "the error of Check", err.Error(), dummyToken)
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("Check ran op %d times", len(calls))
	}
}

func TestResolverCheckWithoutProblems(t *testing.T) {
	// As the hub registers the op provider before it has looked up op:
	// without a path.
	r := secret.NewResolver(&secret.EnvProvider{Env: []string{"SET=x"}}, &secret.OpProvider{})
	for name, named := range map[string]map[string]string{
		"nil":   nil,
		"empty": {},
		"good":  {"a": refToken, "b": "env:SET", "c": refToken},
	} {
		if err := r.Check(named); err != nil {
			t.Errorf("Check(%s) = %v, want nil", name, err)
		}
	}
}

func TestResolverCheckWithoutProviderForScheme(t *testing.T) {
	onlyEnv := secret.NewResolver(&secret.EnvProvider{Env: []string{"SET=x"}})
	got := joined(t, onlyEnv.Check(map[string]string{"tok": refToken, "var": "env:SET"}))
	if len(got) != 1 || got[0].Kind != secret.KindUnsupportedScheme || got[0].Name != "tok" {
		t.Errorf("Check without an op provider reports %v", got)
	}

	for name, r := range map[string]*secret.Resolver{
		"no providers":   secret.NewResolver(),
		"nil provider":   secret.NewResolver(nil),
		"zero Resolver":  {},
		"other provider": secret.NewResolver(&scriptedProvider{scheme: "vault"}),
	} {
		got := joined(t, r.Check(map[string]string{"tok": refToken, "var": "env:SET"}))
		if len(got) != 2 || got[0].Kind != secret.KindUnsupportedScheme || got[1].Kind != secret.KindUnsupportedScheme {
			t.Errorf("%s: Check reports %v", name, got)
		}
	}
}

// A secret pasted where a reference belongs must not come back in the error
// text (the config rejects it earlier; this is the second line of defence).
// These are the malformed cases; a token after "env:" that is well-formed is
// in TestEnvReferenceIsNotRepeated.
func TestResolverDoesNotRepeatRejectedReferences(t *testing.T) {
	m := opmock.New(t)
	r := secret.NewResolver(&secret.EnvProvider{}, mockProvider(t, m))
	for name, ref := range map[string]string{
		"bare":         dummyToken,
		"after op://":  "op://" + dummyToken,
		"after env:":   "env:" + dummyToken + "-",
		"in a section": "op://Vault/Item/a/b/" + dummyToken,
	} {
		named := map[string]string{"tok": ref}
		err := r.Check(named)
		if err == nil {
			t.Fatalf("%s: Check accepts the reference", name)
		}
		requireNoLeak(t, "the error of Check ("+name+")", err.Error(), dummyToken)

		values, err := r.Resolve(context.Background(), named)
		if err == nil || values != nil {
			t.Fatalf("%s: Resolve accepts the reference", name)
		}
		requireNoLeak(t, "the error of Resolve ("+name+")", err.Error(), dummyToken)
	}
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("op was run %d times for rejected references", len(calls))
	}
}

func TestResolverResolve(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret(refOther, dummyToken2)
	env := &secret.EnvProvider{Env: []string{"A=value of A", "B=value of B"}}
	r := secret.NewResolver(env, mockProvider(t, m))

	named := map[string]string{
		"z_env":      "env:A",
		"m_op":       refToken,
		"a_op":       refOther,
		"b_op_again": refToken,
		"a_env":      "env:B",
		"c_op_again": refOther,
	}
	values, err := r.Resolve(context.Background(), named)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := map[string]string{
		"z_env":      "value of A",
		"m_op":       dummyToken,
		"a_op":       dummyToken2,
		"b_op_again": dummyToken,
		"a_env":      "value of B",
		"c_op_again": dummyToken2,
	}
	if len(values) != len(want) {
		t.Fatalf("got %d values, want %d", len(values), len(want))
	}
	for name, value := range want {
		if values[name].Reveal() != value {
			t.Errorf("the value of %q is not the one of its reference", name)
		}
	}
	requireNoLeak(t, "the result printed", fmt.Sprintf("%v %+v %#v", values, values, values), dummyToken, dummyToken2)

	// In the order of the names, each reference once.
	if calls := m.ReadCalls(); !slices.Equal(calls, []string{refOther, refToken}) {
		t.Errorf("op read was called for %q, want each reference once in the order of the names", calls)
	}
}

func TestResolverResolveNothing(t *testing.T) {
	// The op provider has no path; with nothing to resolve it is not used.
	r := secret.NewResolver(&secret.EnvProvider{}, &secret.OpProvider{})
	for _, named := range []map[string]string{nil, {}} {
		values, err := r.Resolve(context.Background(), named)
		if err != nil || values == nil || len(values) != 0 {
			t.Errorf("Resolve(%v) = %v, %v; want an empty map and nil", named, values, err)
		}
	}
	// Only env references: op stays untouched as well.
	r = secret.NewResolver(&secret.EnvProvider{Env: []string{"A=x"}}, &secret.OpProvider{})
	values, err := r.Resolve(context.Background(), map[string]string{"a": "env:A"})
	if err != nil || len(values) != 1 || values["a"].Reveal() != "x" {
		t.Errorf("Resolve with env references only: %d values, %v", len(values), err)
	}
}

// scriptedProvider records the order of the calls to Resolve.
type scriptedProvider struct {
	scheme   string
	log      *[]string
	failAt   string // reference that fails
	failWith error
	short    bool // return one value too few
}

func (p *scriptedProvider) Scheme() string { return p.scheme }

func (p *scriptedProvider) Check(string) error { return nil }

func (p *scriptedProvider) Resolve(_ context.Context, refs []string) ([]secret.Value, error) {
	var values []secret.Value
	for _, ref := range refs {
		if p.log != nil {
			*p.log = append(*p.log, ref)
		}
		if ref == p.failAt {
			return nil, p.failWith
		}
		values = append(values, secret.NewValue("value of "+ref))
	}
	if p.short && len(values) > 0 {
		values = values[1:]
	}
	return values, nil
}

func TestResolverFollowsTheOrderOfProviders(t *testing.T) {
	named := map[string]string{
		"a": "op://V/I/a",
		"b": "env:B",
		"c": "op://V/I/c",
		"d": "env:D",
	}
	var log []string
	env := &scriptedProvider{scheme: "env", log: &log}
	op := &scriptedProvider{scheme: "op", log: &log}

	// As the hub does it: env first, so that it is settled before op asks
	// for approval.
	if _, err := secret.NewResolver(env, op).Resolve(context.Background(), named); err != nil {
		t.Fatal(err)
	}
	if want := []string{"env:B", "env:D", "op://V/I/a", "op://V/I/c"}; !slices.Equal(log, want) {
		t.Errorf("order with (env, op) = %q, want %q", log, want)
	}

	log = nil
	if _, err := secret.NewResolver(op, env).Resolve(context.Background(), named); err != nil {
		t.Fatal(err)
	}
	if want := []string{"op://V/I/a", "op://V/I/c", "env:B", "env:D"}; !slices.Equal(log, want) {
		t.Errorf("order with (op, env) = %q, want %q", log, want)
	}

	// Two providers of one scheme: the first is used.
	log = nil
	var unused []string
	second := &scriptedProvider{scheme: "op", log: &unused}
	if _, err := secret.NewResolver(op, second).Resolve(context.Background(), map[string]string{"a": "op://V/I/a"}); err != nil {
		t.Fatal(err)
	}
	if len(log) != 1 || len(unused) != 0 {
		t.Errorf("the first provider resolved %d and the second %d references, want 1 and 0", len(log), len(unused))
	}
}

func TestResolverResolveStopsAtFirstFailure(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret(refThird, dummyToken2)
	// refOther is not registered.
	env := &secret.EnvProvider{Env: []string{"A=" + dummyToken2}}
	r := secret.NewResolver(env, mockProvider(t, m))

	values, err := r.Resolve(context.Background(), map[string]string{
		"a_env":   "env:A",
		"b_first": refToken,
		"c_fails": refOther,
		"d_same":  refOther,
		"e_never": refThird,
	})
	if values != nil {
		t.Errorf("got %d values with an error", len(values))
	}
	e := requireKind(t, err, secret.KindFailed)
	if e.Name != "c_fails" || e.Ref != refOther || e.ExitCode != opmock.ExitOpError {
		t.Errorf("Name = %q, Ref = %q, ExitCode = %d; want the first name of the failing reference", e.Name, e.Ref, e.ExitCode)
	}
	requireErrorNoLeak(t, err, dummyToken, dummyToken2)
	if calls := m.ReadCalls(); !slices.Equal(calls, []string{refToken, refOther}) {
		t.Errorf("op read was called for %q, want it to stop after the failure", calls)
	}
}

// Whatever needs no approval is reported before op runs, whatever the order
// of the providers.
func TestResolverResolveChecksEverythingBeforeItRunsOp(t *testing.T) {
	problems := map[string]struct {
		named map[string]string
		kind  secret.Kind
		name  string
	}{
		"unset variable":     {map[string]string{"a_op": refToken, "z_env": "env:UNSET"}, secret.KindNotSet, "z_env"},
		"malformed variable": {map[string]string{"a_op": refToken, "z_env": "env:1X"}, secret.KindInvalidRef, "z_env"},
		"malformed op":       {map[string]string{"a_op": refToken, "z_op": "op://Vault"}, secret.KindInvalidRef, "z_op"},
		"no scheme":          {map[string]string{"a_op": refToken, "z_plain": "plain"}, secret.KindUnsupportedScheme, "z_plain"},
	}
	for name, tt := range problems {
		for _, order := range []string{"env first", "op first"} {
			m := opmock.New(t)
			m.SetSecret(refToken, dummyToken)
			env := &secret.EnvProvider{Env: []string{"SET=x"}}
			op := mockProvider(t, m)
			r := secret.NewResolver(env, op)
			if order == "op first" {
				r = secret.NewResolver(op, env)
			}

			values, err := r.Resolve(context.Background(), tt.named)
			if values != nil {
				t.Errorf("%s, %s: got values with an error", name, order)
			}
			e := requireKind(t, err, tt.kind)
			if e.Name != tt.name {
				t.Errorf("%s, %s: Name = %q, want %q", name, order, e.Name, tt.name)
			}
			if calls := m.Calls(); len(calls) != 0 {
				t.Errorf("%s, %s: op was run %d times before the problem was reported", name, order, len(calls))
			}
		}
	}
}

func TestResolverResolveCanceled(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	r := secret.NewResolver(&secret.EnvProvider{Env: []string{"A=x"}}, mockProvider(t, m))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := r.Resolve(ctx, map[string]string{"b_op": refToken})
	e := requireKind(t, err, secret.KindCanceled)
	if e.Name != "b_op" || !errors.Is(err, context.Canceled) {
		t.Errorf("Name = %q, errors.Is(context.Canceled) = %v", e.Name, errors.Is(err, context.Canceled))
	}
	_, err = r.Resolve(ctx, map[string]string{"a_env": "env:A", "b_op": refToken})
	if e := requireKind(t, err, secret.KindCanceled); e.Name != "a_env" {
		t.Errorf("Name = %q, want the first reference in resolution order", e.Name)
	}
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("op was run %d times with a canceled context", len(calls))
	}
}

func TestResolverWithMisbehavingProvider(t *testing.T) {
	named := map[string]string{"a": "op://V/I/a", "b": "op://V/I/b"}
	plain := errors.New("not a secret.Error")

	r := secret.NewResolver(&scriptedProvider{scheme: "op", failAt: "op://V/I/b", failWith: plain})
	_, err := r.Resolve(context.Background(), named)
	if e := requireKind(t, err, secret.KindFailed); !errors.Is(err, plain) || e.ExitCode != 0 {
		t.Errorf("a plain error of a provider is not wrapped as it is: %v", err)
	}

	wrapped := fmt.Errorf("context: %w", &secret.Error{Kind: secret.KindNotSet, Ref: "op://V/I/b"})
	r = secret.NewResolver(&scriptedProvider{scheme: "op", failAt: "op://V/I/b", failWith: wrapped})
	_, err = r.Resolve(context.Background(), named)
	if e := requireKind(t, err, secret.KindNotSet); e.Name != "b" {
		t.Errorf("Name = %q, want the name of the failing reference", e.Name)
	}

	r = secret.NewResolver(&scriptedProvider{scheme: "op", short: true})
	values, err := r.Resolve(context.Background(), named)
	if values != nil {
		t.Error("got values from a provider that returned too few")
	}
	requireKind(t, err, secret.KindInvalidValue)
}
