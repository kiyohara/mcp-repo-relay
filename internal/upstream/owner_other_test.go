//go:build !linux && !darwin

package upstream

import (
	"errors"
	"strings"
	"testing"
)

// TestOwnerUnsupported: on a system other than Linux and macOS, the owner
// check always fails. This file only runs there; it is built by hand with
// GOOS=freebsd go vet in the dev container (docs/dev/design/m2-owner-check/
// §9.1; CI does not build it).
func TestOwnerUnsupported(t *testing.T) {
	err := CheckOwnerSupport()
	if err == nil || !strings.Contains(err.Error(), "(not supported on this system)") {
		t.Fatalf("CheckOwnerSupport = %v, want the failure for an unsupported system", err)
	}
	if _, reason := findListener(defaultOwnerHooks(), 1, 1, nil); reason != OwnerUnreadable {
		t.Fatalf("findListener reason = %q, want %q", reason, OwnerUnreadable)
	}
	if reason := recheckListener(defaultOwnerHooks(), 1, listenerID{}); reason != OwnerUnreadable {
		t.Fatalf("recheckListener reason = %q, want %q", reason, OwnerUnreadable)
	}
	if !errors.Is(&OwnerError{Reason: OwnerUnreadable}, ErrNotVerified) {
		t.Fatal("OwnerError does not wrap ErrNotVerified")
	}
}
