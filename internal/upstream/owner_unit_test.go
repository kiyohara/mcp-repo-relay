//go:build linux || darwin

package upstream

import (
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The unit tests of the owner check (docs/dev/design/m2-owner-check/ §8.2):
// listeners of the test process, looked for in the process group of the
// test process.

// listenMode is how a test listener binds.
type listenMode string

const (
	modeLoopback4 listenMode = "127.0.0.1"
	modeWild4     listenMode = "0.0.0.0"
	modeWild6     listenMode = "[::]"        // dual stack
	modeV6Only    listenMode = "[::] v6only" // IPV6_V6ONLY
)

// rawListen listens on port in the mode, with SO_REUSEADDR (as Go and most
// servers do) and, if reusePort is set, SO_REUSEPORT. Port 0 picks one.
func rawListen(mode listenMode, port int, reusePort bool) (net.Listener, error) {
	v6 := mode == modeWild6 || mode == modeV6Only
	family := syscall.AF_INET
	if v6 {
		family = syscall.AF_INET6
	}
	// As the net package does on macOS: under ForkLock, so that no process
	// started in between inherits the socket across exec.
	syscall.ForkLock.RLock()
	fd, err := syscall.Socket(family, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = syscall.Close(fd)
		}
	}()
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		return nil, err
	}
	if reusePort {
		if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, soReusePort, 1); err != nil {
			return nil, err
		}
	}
	var sa syscall.Sockaddr
	switch mode {
	case modeLoopback4:
		sa = &syscall.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}
	case modeWild4:
		sa = &syscall.SockaddrInet4{Port: port}
	default:
		only := 0
		if mode == modeV6Only {
			only = 1
		}
		if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_V6ONLY, only); err != nil {
			return nil, err
		}
		sa = &syscall.SockaddrInet6{Port: port}
	}
	if err := syscall.Bind(fd, sa); err != nil {
		return nil, err
	}
	if err := syscall.Listen(fd, 128); err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "listener")
	keep = true
	listener, err := net.FileListener(file)
	_ = file.Close()
	return listener, err
}

// mustListen is rawListen that fails the test on an error and closes the
// listener at the end of the test.
func mustListen(t *testing.T, mode listenMode, port int, reusePort bool) net.Listener {
	t.Helper()
	listener, err := rawListen(mode, port, reusePort)
	if err != nil {
		t.Fatalf("listen %s port %d reuseport=%v: %v", mode, port, reusePort, err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// setReusePort turns SO_REUSEPORT on for a listener that is already
// listening (G').
func setReusePort(t *testing.T, listener net.Listener) {
	t.Helper()
	if err := turnOnReusePort(listener); err != nil {
		t.Fatalf("set SO_REUSEPORT: %v", err)
	}
}

func turnOnReusePort(listener net.Listener) error {
	conn, ok := listener.(syscall.Conn)
	if !ok {
		return errors.New("the listener has no raw connection")
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var optErr error
	if err := raw.Control(func(fd uintptr) {
		optErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1)
	}); err != nil {
		return err
	}
	return optErr
}

// ownGroup is the process group of the test process, which the tests below
// look in for their own listeners.
//
// A test that looks in it is not parallel. Parallel tests start
// processes, and a process that was just forked is in this group and holds a
// copy of every fd of the test process (close-on-exec or not) until it calls
// exec or setsid. While it does, a listener that the test closed is still
// open and listening, in this group: the check is right to accept it, but a
// test that expects its listener to be gone would fail. The tests that are
// not parallel run before the parallel ones start (and, with -test.count,
// after those of the round before have ended), so no process is started
// while they run. The self-test of the hub has the same need
// (CheckOwnerSupport).
func ownGroup() int { return syscall.Getpgrp() }

func requireReason(t *testing.T, what string, got, want OwnerReason) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: reason = %q, want %q", what, got, want)
	}
}

// Not parallel: see ownGroup.
func TestOwnerSelf(t *testing.T) {
	if err := CheckOwnerSupport(); err != nil {
		t.Fatalf("CheckOwnerSupport: %v", err)
	}
}

func TestOwnerSelfErrorWording(t *testing.T) {
	t.Parallel()
	err := selfTestError(selfTestReuseNotSeen)
	want := "the owner check of the upstream's port does not work on this system (SO_REUSEPORT not detected); an exec upstream cannot be used here"
	if err.Error() != want {
		t.Fatalf("message = %q, want %q", err.Error(), want)
	}
}

func TestOwnerErrorWording(t *testing.T) {
	t.Parallel()
	err := &OwnerError{Reason: OwnerChanged, Port: 4242}
	if got, want := err.Error(), "the listener on 127.0.0.1:4242 is not the upstream's (changed)"; got != want {
		t.Fatalf("message = %q, want %q", got, want)
	}
	if !errors.Is(err, ErrNotVerified) {
		t.Fatal("OwnerError does not wrap ErrNotVerified")
	}
	atReady := &OwnerError{Reason: OwnerNoListener, Port: 4242, atReady: true}
	if got := atReady.Error(); !strings.HasPrefix(got, "the listener on 127.0.0.1:4242 is not the upstream's (no_listener); ") ||
		!strings.Contains(got, "exactly 127.0.0.1:${port}, without SO_REUSEPORT") || !strings.Contains(got, "--listen-host 127.0.0.1") {
		t.Fatalf("message at ready = %q", got)
	}
	start := &StartError{Stage: StageOwner, Err: atReady}
	if !strings.HasPrefix(start.Error(), "upstream port could not be verified: the listener on 127.0.0.1:4242") {
		t.Fatalf("StartError = %q", start.Error())
	}
}

// Not parallel: see ownGroup.
func TestOwnerFindRules(t *testing.T) {
	h := defaultOwnerHooks()
	pgid := ownGroup()

	plain := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(plain)
	id, reason := findListener(h, pgid, port, nil)
	requireReason(t, "plain 127.0.0.1", reason, "")
	requireReason(t, "recheck of plain 127.0.0.1", recheckListener(h, port, id), "")
	// The child must not be reaped.
	_, reason = findListener(h, pgid, port, func() bool { return false })
	requireReason(t, "plain 127.0.0.1 of a reaped child", reason, OwnerNoListener)

	reuse := mustListen(t, modeLoopback4, 0, true)
	_, reason = findListener(h, pgid, listenerPort(reuse), nil)
	requireReason(t, "127.0.0.1 with SO_REUSEPORT", reason, OwnerReusePort)

	wild4 := mustListen(t, modeWild4, 0, false)
	_, reason = findListener(h, pgid, listenerPort(wild4), nil)
	requireReason(t, "0.0.0.0", reason, OwnerNoListener)

	wild6 := mustListen(t, modeWild6, 0, false)
	_, reason = findListener(h, pgid, listenerPort(wild6), nil)
	requireReason(t, "[::]", reason, OwnerNoListener)

	free := pickPort(t)
	_, reason = findListener(h, pgid, free, nil)
	requireReason(t, "a free port", reason, OwnerNoListener)

	// Another group (the id of a group that cannot be ours) does not hold it.
	_, reason = findListener(h, pgid+1_000_000, port, nil)
	requireReason(t, "another group", reason, OwnerNoListener)
}

// TestOwnerLateReusePort is G': the listener turns SO_REUSEPORT on after it
// was found; another listener shares the port and closes again. The recheck
// refuses, also after the other one has gone.
//
// Not parallel: see ownGroup.
func TestOwnerLateReusePort(t *testing.T) {
	h := defaultOwnerHooks()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")

	setReusePort(t, child)
	other, err := rawListen(modeLoopback4, port, true)
	if err != nil {
		t.Fatalf("the other listener could not share the port: %v", err)
	}
	if reason := recheckListener(h, port, id); reason == "" {
		t.Fatal("recheck passed while another listener shares the port")
	}
	_ = other.Close()
	requireReason(t, "recheck after the other one closed", recheckListener(h, port, id), OwnerReusePort)
}

// acceptOne connects to the listener on port and accepts the connection. Both
// ends are closed at the end of the test.
func acceptOne(t *testing.T, listener net.Listener, port int) (client, server net.Conn) {
	t.Helper()
	client, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, err = listener.Accept()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return client, server
}

// timeWait closes a connection from the server's side first, so that the
// server's end (on the listener's port) is left in TIME_WAIT.
func timeWait(t *testing.T, client, server net.Conn) {
	t.Helper()
	_ = server.Close()
	_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("the client did not see the close: %v", err)
	}
	_ = client.Close()
}

// TestOwnerLateReusePortWithAConnection is G' while the child holds a
// connection that it accepted before it turned SO_REUSEPORT on. The accepted
// connection has the port too, without SO_REUSEPORT; a trial bind with
// SO_REUSEPORT alone failed on it (and the recheck passed) on Linux, while
// another listener of the same user, with SO_REUSEADDR as well, could share
// the port (§3.2.4).
//
// Not parallel: see ownGroup.
func TestOwnerLateReusePortWithAConnection(t *testing.T) {
	h := defaultOwnerHooks()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")
	acceptOne(t, child, port)

	setReusePort(t, child)
	requireReason(t, "recheck", recheckListener(h, port, id), OwnerReusePort)
	other, err := rawListen(modeLoopback4, port, true)
	if err != nil {
		t.Fatalf("the other listener could not share the port: %v", err)
	}
	_ = other.Close()
	requireReason(t, "recheck after the other one closed", recheckListener(h, port, id), OwnerReusePort)
}

// TestOwnerConnectionsHeld is the usual run: the child listens without
// SO_REUSEPORT and holds connections, some of them already closed (in
// TIME_WAIT on its port). The trial bind (with SO_REUSEADDR) is still
// refused, and the find and the recheck pass. Then the listener closes: the
// recheck refuses (Linux: no_listener, from the rows; macOS: changed, as the
// fd found at ready is no longer that listener), and the find gives
// no_listener.
//
// Not parallel: see ownGroup.
func TestOwnerConnectionsHeld(t *testing.T) {
	h := defaultOwnerHooks()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")
	for range 3 {
		acceptOne(t, child, port)
	}
	for range 2 {
		client, server := acceptOne(t, child, port)
		timeWait(t, client, server)
	}
	requireReason(t, "recheck", recheckListener(h, port, id), "")
	_, reason = findListener(h, ownGroup(), port, nil)
	requireReason(t, "find again", reason, "")

	_ = child.Close()
	afterClose := OwnerNoListener
	if runtime.GOOS == "darwin" {
		afterClose = OwnerChanged
	}
	requireReason(t, "recheck after the close", recheckListener(h, port, id), afterClose)
	_, reason = findListener(h, ownGroup(), port, nil)
	requireReason(t, "find after the close", reason, OwnerNoListener)
}

// TestOwnerGapA is gap A: the listener closes after it was found, and
// another one takes the port.
//
// Not parallel: see ownGroup.
func TestOwnerGapA(t *testing.T) {
	h := defaultOwnerHooks()
	child, err := rawListen(modeLoopback4, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	port := listenerPort(child)
	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")
	_ = child.Close()
	// On macOS the port is now and then busy for a moment after the close
	// (the tests of internal/hub saw the same; see TestRunTakenAfterReady
	// there), so try for a while.
	other, err := listenRetry(modeLoopback4, port, false, 2*time.Second)
	if err != nil {
		t.Fatalf("the other listener could not take the port: %v", err)
	}
	t.Cleanup(func() { _ = other.Close() })
	requireReason(t, "recheck", recheckListener(h, port, id), OwnerChanged)
}
