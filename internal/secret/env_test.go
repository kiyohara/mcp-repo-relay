package secret_test

import (
	"context"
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
