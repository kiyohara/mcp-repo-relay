//go:build !linux && !darwin

package upstream

import (
	"errors"
	"net"
)

// The owner check is implemented for Linux and macOS only. Here it always
// fails: an exec upstream cannot be used (fail-closed).

// ownerCheckSupported: the owner check works on this system.
const ownerCheckSupported = false

// ownerHooks are the points where the tests replace the system (none here).
type ownerHooks struct{}

func defaultOwnerHooks() ownerHooks { return ownerHooks{} }

// listenerID is the listener that was found (never, here).
type listenerID struct{}

func findListener(ownerHooks, int, int, func() bool) (listenerID, OwnerReason) {
	return listenerID{}, OwnerUnreadable
}

func recheckListener(ownerHooks, int, listenerID) OwnerReason { return OwnerUnreadable }

func listenerIDsUsable(listenerID, listenerID) bool { return false }

func listenReusePort() (net.Listener, error) {
	return nil, errors.New("SO_REUSEPORT is not supported here")
}
