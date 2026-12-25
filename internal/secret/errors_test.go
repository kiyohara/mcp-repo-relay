package secret_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

func TestKindString(t *testing.T) {
	want := map[secret.Kind]string{
		secret.KindInvalidRef:        "invalid reference",
		secret.KindUnsupportedScheme: "unsupported scheme",
		secret.KindUnavailable:       "unavailable",
		secret.KindTimeout:           "timeout",
		secret.KindCanceled:          "canceled",
		secret.KindFailed:            "failed",
		secret.KindNotSet:            "not set",
		secret.KindInvalidValue:      "invalid value",
		secret.Kind(0):               "Kind(0)",
		secret.Kind(99):              "Kind(99)",
	}
	for kind, s := range want {
		if got := kind.String(); got != s {
			t.Errorf("Kind(%d).String() = %q, want %q", int(kind), got, s)
		}
	}
	// The values are part of the contract (docs/dev/design/m1-hub/ §2.2).
	if secret.KindInvalidRef != 1 || secret.KindInvalidValue != 8 {
		t.Error("the Kind constants do not run from 1 to 8")
	}
}

func TestErrorMessage(t *testing.T) {
	const ref = "op://Vault/Item/token"
	inner := errors.New("inner cause")
	tests := []struct {
		name string
		err  *secret.Error
		want string
	}{
		{"invalid reference", &secret.Error{Kind: secret.KindInvalidRef, Name: "tok", Ref: "op://x", Err: inner},
			`secret "tok": invalid secret reference: inner cause`},
		{"unsupported scheme", &secret.Error{Kind: secret.KindUnsupportedScheme, Name: "tok", Ref: "whatever"},
			`secret "tok": secret reference has no supported scheme`},
		{"unavailable", &secret.Error{Kind: secret.KindUnavailable, Name: "tok", Ref: ref, Err: inner},
			`secret "tok": cannot start the command that reads "op://Vault/Item/token": inner cause`},
		{"timeout", &secret.Error{Kind: secret.KindTimeout, Name: "tok", Ref: ref, Err: context.DeadlineExceeded},
			`secret "tok": timed out reading "op://Vault/Item/token": context deadline exceeded`},
		{"canceled", &secret.Error{Kind: secret.KindCanceled, Name: "tok", Ref: ref, Err: context.Canceled},
			`secret "tok": canceled while reading "op://Vault/Item/token": context canceled`},
		{"failed", &secret.Error{Kind: secret.KindFailed, Name: "tok", Ref: ref, ExitCode: 1, Detail: "what op said", Err: inner},
			`secret "tok": reading "op://Vault/Item/token" failed: inner cause`},
		// The name of an environment variable is never printed
		// (TestEnvReferenceIsNotRepeated).
		{"not set", &secret.Error{Kind: secret.KindNotSet, Name: "tok", Ref: "env:TOKEN"},
			`secret "tok": the environment variable is not set or is empty`},
		{"canceled, env", &secret.Error{Kind: secret.KindCanceled, Name: "tok", Ref: "env:TOKEN", Err: context.Canceled},
			`secret "tok": canceled while reading the environment variable: context canceled`},
		{"timeout, env", &secret.Error{Kind: secret.KindTimeout, Name: "tok", Ref: "env:TOKEN", Err: context.DeadlineExceeded},
			`secret "tok": timed out reading the environment variable: context deadline exceeded`},
		{"invalid value", &secret.Error{Kind: secret.KindInvalidValue, Name: "tok", Ref: ref, Err: inner},
			`secret "tok": reading "op://Vault/Item/token" returned an unusable value: inner cause`},
		{"without a name", &secret.Error{Kind: secret.KindNotSet, Ref: "env:TOKEN"},
			`the environment variable is not set or is empty`},
		{"failed, no reference", &secret.Error{Kind: secret.KindFailed, Err: inner},
			`reading the secret failed: inner cause`},
		{"control characters in the reference", &secret.Error{Kind: secret.KindFailed, Ref: "op://a/b/c\x1b[2J\n"},
			`reading "op://a/b/c\x1b[2J\n" failed`},
		{"unknown kind", &secret.Error{Name: "tok", Ref: ref},
			`secret "tok": secret error (Kind(0))`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.err.Error()
			if got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
			// docs/dev/design/m1-hub/ §9.2: lower case first, no period at the end.
			if strings.HasSuffix(got, ".") || got[:1] != strings.ToLower(got[:1]) {
				t.Errorf("Error() = %q does not follow the form of error messages", got)
			}
			if tt.err.Detail != "" && strings.Contains(got, tt.err.Detail) {
				t.Errorf("Error() = %q contains Detail", got)
			}
			if tt.err.Err != nil && !errors.Is(tt.err, tt.err.Err) {
				t.Error("errors.Is does not find Err")
			}
		})
	}
}

// What stands where a reference should be can be anything, also a pasted
// secret. The message of the two kinds that reject it does not repeat it.
func TestErrorMessageDoesNotRepeatRejectedReference(t *testing.T) {
	for _, kind := range []secret.Kind{secret.KindInvalidRef, secret.KindUnsupportedScheme} {
		e := &secret.Error{Kind: kind, Name: "tok", Ref: dummyToken}
		requireNoLeak(t, kind.String(), e.Error(), dummyToken)
	}
}

func TestErrorNil(t *testing.T) {
	var e *secret.Error
	if e.Error() == "" {
		t.Error("Error() of a nil *Error is empty")
	}
	if e.Unwrap() != nil {
		t.Error("Unwrap() of a nil *Error is not nil")
	}
	if (&secret.Error{Kind: secret.KindNotSet}).Unwrap() != nil {
		t.Error("Unwrap() without Err is not nil")
	}
}
