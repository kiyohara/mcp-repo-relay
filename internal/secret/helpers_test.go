package secret_test

import (
	"strings"
	"testing"
)

// Dummy secrets. They look like GitHub tokens, are far too short to be real
// ones, and start with github_pat_dummy (docs/dev/test-doubles/ §3).
const (
	dummyToken  = "github_pat_dummyB7"
	dummyToken2 = "github_pat_dummyQ4x"
)

// leakWindow is the length of the shortest piece of a dummy secret that must
// not show up anywhere (docs/dev/design/m1-hub/ §4.2).
const leakWindow = 8

// leaks reports whether text contains any piece of secret that is leakWindow
// bytes or longer.
func leaks(text, secret string) bool {
	for i := 0; i+leakWindow <= len(secret); i++ {
		if strings.Contains(text, secret[i:i+leakWindow]) {
			return true
		}
	}
	return false
}

// requireNoLeak fails the test when text holds a piece of one of the secrets.
// It does not print text: a failure message must not show the value either.
func requireNoLeak(t *testing.T, what, text string, secrets ...string) {
	t.Helper()
	for i, secret := range secrets {
		if leaks(text, secret) {
			t.Errorf("%s contains a piece of dummy secret #%d (%d bytes of output, not shown)", what, i+1, len(text))
		}
	}
}

func TestLeaksHelper(t *testing.T) {
	if !leaks("x "+dummyToken[3:11]+" y", dummyToken) {
		t.Error("leaks misses an 8 byte piece")
	}
	if leaks("x "+dummyToken[3:10]+" y", dummyToken) {
		t.Error("leaks reports a 7 byte piece")
	}
	if leaks("[REDACTED]", dummyToken) {
		t.Error("leaks reports the placeholder")
	}
}
