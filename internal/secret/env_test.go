package secret_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

func TestEnvCheck(t *testing.T) {
	// The process environment must not matter: only Env is read.
	t.Setenv("SECRET_TEST_PROCESS_ONLY", dummyToken)
	p := &secret.EnvProvider{Env: []string{
		"SET=" + dummyToken,
		"_UNDER_1=x",
		"EMPTY=",
		"TWICE=first",
		"TWICE=" + dummyToken2,
		"EMPTIED=" + dummyToken,
		"EMPTIED=",
		"WITH_EQUALS=a=b",
		"SETX=longer name with the same start",
		"malformed entry",
	}}
	if p.Scheme() != "env" {
		t.Errorf("Scheme = %q", p.Scheme())
	}

	for _, ref := range []string{"env:SET", "env:_UNDER_1", "env:TWICE", "env:WITH_EQUALS", "env:SETX"} {
		if err := p.Check(ref); err != nil {
			t.Errorf("Check(%q) = %v, want nil", ref, err)
		}
	}
	for ref, want := range map[string]secret.Kind{
		"env:UNSET":                    secret.KindNotSet,
		"env:EMPTY":                    secret.KindNotSet,
		"env:EMPTIED":                  secret.KindNotSet, // the last entry counts
		"env:SE":                       secret.KindNotSet, // not a prefix match
		"env:set":                      secret.KindNotSet, // names are case-sensitive
		"env:SECRET_TEST_PROCESS_ONLY": secret.KindNotSet,
		"env:PATH":                     secret.KindNotSet,
		"env:malformed":                secret.KindNotSet,
		"env:":                         secret.KindInvalidRef,
		"env:1SET":                     secret.KindInvalidRef,
		"env:SET ":                     secret.KindInvalidRef,
		"env: SET":                     secret.KindInvalidRef,
		"env:SE-T":                     secret.KindInvalidRef,
		"env:SET=x":                    secret.KindInvalidRef,
		"env:SET\n":                    secret.KindInvalidRef,
		"env:名前":                       secret.KindInvalidRef,
		"ENV:SET":                      secret.KindInvalidRef,
		"SET":                          secret.KindInvalidRef,
		"op://Vault/Item/field":        secret.KindInvalidRef,
		"":                             secret.KindInvalidRef,
	} {
		err := p.Check(ref)
		e := requireKind(t, err, want)
		if e.Ref != ref || e.Name != "" {
			t.Errorf("Check(%q): Ref = %q, Name = %q", ref, e.Ref, e.Name)
		}
		requireErrorNoLeak(t, err, dummyToken, dummyToken2)
	}

	// A nil environment is an empty one.
	requireKind(t, (&secret.EnvProvider{}).Check("env:SET"), secret.KindNotSet)
}

// A token pasted after "env:" is a well-formed reference: the form of a
// GitHub token is also the form of a variable name. No message repeats the
// name of the variable, so the token does not get into errors and logs. The
// name of the secret says which entry of the config is meant.
func TestEnvReferenceIsNotRepeated(t *testing.T) {
	ref := "env:" + dummyToken
	if err := (&secret.EnvProvider{Env: []string{dummyToken + "=x"}}).Check(ref); err != nil {
		t.Fatalf("the reference of this test is not well-formed: Kind %v", asError(t, err).Kind)
	}
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	unset := &secret.EnvProvider{Env: []string{"OTHER=x"}}
	set := &secret.EnvProvider{Env: []string{dummyToken + "=x"}}
	named := map[string]string{"tok": ref}

	type result struct {
		err  error
		kind secret.Kind
	}
	results := map[string]result{}
	results["EnvProvider.Check"] = result{unset.Check(ref), secret.KindNotSet}
	_, err := unset.Resolve(ctx, []string{ref})
	results["EnvProvider.Resolve"] = result{err, secret.KindNotSet}
	_, err = set.Resolve(canceled, []string{ref})
	results["EnvProvider.Resolve, canceled"] = result{err, secret.KindCanceled}
	results["Resolver.Check"] = result{secret.NewResolver(unset).Check(named), secret.KindNotSet}
	_, err = secret.NewResolver(unset).Resolve(ctx, named)
	results["Resolver.Resolve"] = result{err, secret.KindNotSet}
	_, err = secret.NewResolver(set).Resolve(canceled, named)
	results["Resolver.Resolve, canceled"] = result{err, secret.KindCanceled}

	for name, r := range results {
		if e := asError(t, r.err); e.Kind != r.kind {
			t.Errorf("%s: Kind = %v, want %v", name, e.Kind, r.kind)
			continue
		}
		wrapped := fmt.Errorf("resolving secrets: %w", errors.Join(r.err))
		for _, verb := range []string{"%v", "%+v", "%s", "%q"} {
			requireNoLeak(t, name+" with "+verb, fmt.Sprintf(verb, r.err), dummyToken)
			requireNoLeak(t, name+", wrapped, with "+verb, fmt.Sprintf(verb, wrapped), dummyToken)
		}
		requireNoLeak(t, name+" Error()", r.err.Error(), dummyToken)

		var text, structured bytes.Buffer
		for _, logger := range []*slog.Logger{
			slog.New(slog.NewTextHandler(&text, nil)),
			slog.New(slog.NewJSONHandler(&structured, nil)),
		} {
			logger.Error("failed", "error", r.err, "wrapped", wrapped)
			logger.Error(r.err.Error())
		}
		requireNoLeak(t, name+" in the text log", text.String(), dummyToken)
		requireNoLeak(t, name+" in the JSON log", structured.String(), dummyToken)
		if text.Len() == 0 || structured.Len() == 0 {
			t.Errorf("%s: nothing was logged", name)
		}
	}
}

func TestEnvResolve(t *testing.T) {
	t.Setenv("SECRET_TEST_PROCESS_ONLY", dummyToken)
	p := &secret.EnvProvider{Env: []string{
		"A=" + dummyToken,
		"B=first",
		"B=" + dummyToken2,
		"C=a=b",
	}}
	ctx := context.Background()

	values, err := p.Resolve(ctx, []string{"env:C", "env:A", "env:B"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(values) != 3 || values[0].Reveal() != "a=b" || values[1].Reveal() != dummyToken || values[2].Reveal() != dummyToken2 {
		t.Error("the values are not the ones of the references, in the order of the references")
	}

	values, err = p.Resolve(ctx, nil)
	if err != nil || len(values) != 0 {
		t.Errorf("Resolve(nil) = %d values, %v", len(values), err)
	}

	for ref, want := range map[string]secret.Kind{
		"env:UNSET":                    secret.KindNotSet,
		"env:SECRET_TEST_PROCESS_ONLY": secret.KindNotSet,
		"env:1A":                       secret.KindInvalidRef,
	} {
		values, err := p.Resolve(ctx, []string{"env:A", ref, "env:B"})
		if values != nil {
			t.Errorf("%s: got %d values with an error", ref, len(values))
		}
		e := requireKind(t, err, want)
		if e.Ref != ref {
			t.Errorf("Ref = %q, want %q", e.Ref, ref)
		}
		requireErrorNoLeak(t, err, dummyToken, dummyToken2)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = p.Resolve(canceled, []string{"env:A"})
	requireKind(t, err, secret.KindCanceled)
}
