package upstream

import (
	"errors"
	"net"
	"syscall"
)

// The owner check (docs/dev/design/m2-owner-check/ §3, spec §10 D53): before
// the hub forwards anything to an exec upstream, it asks the system whether
// the listener on 127.0.0.1:<port> belongs to the process group of the child
// it started. At ready it finds that listener (findListener) and remembers
// it; for every new connection it checks that it is still the one, before
// and after the dial (recheckListener).
//
// Each system has its own findListener, recheckListener, listenReusePort,
// ownerHooks, listenerID and ownerCheckSupported: owner_linux.go (/proc and
// a trial bind), owner_darwin.go (libproc), owner_other.go (always fails).
//
//	findListener(h ownerHooks, pgid, port int, alive func() bool) (listenerID, OwnerReason)
//	recheckListener(h ownerHooks, port int, id listenerID) OwnerReason
//	listenerIDsUsable(a, b listenerID) bool // for the self-test
//
// An empty OwnerReason means that the check passed. alive, if not nil, is
// asked last: false means that the child has been reaped, after which its
// pid (the id of the group) can be given to somebody else, and the check
// fails.

// The words of a failed self-test (fixed; docs/dev/design/m2-owner-check/ §5.4).
const (
	selfTestOwnNotFound    = "own listener not found"
	selfTestReuseNotSeen   = "SO_REUSEPORT not detected"
	selfTestFreeAccepted   = "a free port was accepted"
	selfTestNotSupported   = "not supported on this system"
	selfTestMessagePrefix  = "the owner check of the upstream's port does not work on this system ("
	selfTestMessageSuffix  = "); an exec upstream cannot be used here"
	selfTestLoopbackListen = "127.0.0.1:0"
)

// selfTestError is the error of a failed self-test; what is one of the fixed
// words above.
func selfTestError(what string) error {
	return errors.New(selfTestMessagePrefix + what + selfTestMessageSuffix)
}

// checkOwnerSupport is CheckOwnerSupport with the hooks passed in. In the
// process group of this process, it checks that (a) a plain listener on
// 127.0.0.1 is found and passes the recheck, and that what the check
// remembers of it tells it from a second plain listener (listenerIDsUsable),
// (b) a listener with SO_REUSEPORT is refused for that reason, and (c) the
// port of the plain listener, once it is closed, is refused as having no
// listener.
//
// A listener that cannot be opened makes the self-test fail with the word of
// its step: the check cannot be shown to work.
func checkOwnerSupport(h ownerHooks) error {
	if !ownerCheckSupported {
		return selfTestError(selfTestNotSupported)
	}
	pgid := syscall.Getpgrp()

	plain, err := net.Listen("tcp4", selfTestLoopbackListen)
	if err != nil {
		return selfTestError(selfTestOwnNotFound)
	}
	plainPort := listenerPort(plain)
	first, err := selfTestFound(h, pgid, plainPort)
	if err != nil {
		_ = plain.Close()
		return err
	}
	second, err := net.Listen("tcp4", selfTestLoopbackListen)
	if err != nil {
		_ = plain.Close()
		return selfTestError(selfTestOwnNotFound)
	}
	other, err := selfTestFound(h, pgid, listenerPort(second))
	_ = second.Close()
	if err == nil && !listenerIDsUsable(first, other) {
		err = selfTestError(selfTestOwnNotFound)
	}
	if err != nil {
		_ = plain.Close()
		return err
	}

	reuse, err := listenReusePort()
	if err != nil {
		_ = plain.Close()
		return selfTestError(selfTestReuseNotSeen)
	}
	_, reason := findListener(h, pgid, listenerPort(reuse), nil)
	_ = reuse.Close()
	if reason != OwnerReusePort {
		_ = plain.Close()
		return selfTestError(selfTestReuseNotSeen)
	}

	if err := plain.Close(); err != nil {
		return selfTestError(selfTestFreeAccepted)
	}
	// The reason must be no_listener (§3.5): another one would mean that the
	// check cannot tell a closed port from a listener that is not ours. The
	// fixed word of this step covers both (§5.4).
	if _, reason := findListener(h, pgid, plainPort, nil); reason != OwnerNoListener {
		return selfTestError(selfTestFreeAccepted)
	}
	return nil
}

// selfTestFound is step (a) of the self-test for one listener: it is found,
// and passes the recheck.
func selfTestFound(h ownerHooks, pgid, port int) (listenerID, error) {
	id, reason := findListener(h, pgid, port, nil)
	if reason != "" {
		return listenerID{}, selfTestError(selfTestOwnNotFound)
	}
	if recheckListener(h, port, id) != "" {
		return listenerID{}, selfTestError(selfTestOwnNotFound)
	}
	return id, nil
}

// listenerPort returns the port of a TCP listener, or 0.
func listenerPort(l net.Listener) int {
	if addr, ok := l.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 0
}
