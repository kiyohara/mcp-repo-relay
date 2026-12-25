package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

// The test binary runs itself again in other roles, because tests must not
// call `go` at run time (spec §14.1):
//
//   - hub: the hub that a relay starts. The relay runs [os.Executable(),
//     "hub", ...] as in production, which is this test binary here, so the
//     first argument "hub" goes to Run with all the arguments, as main does
//     (docs/dev/design/m2-relay/ §12.2). It comes first: without it, the hub
//     would run the tests again, and start relays of its own.
//   - cli-test-hub: the hub process of the hub tests. It calls Run with the
//     rest of its arguments, exactly as main does, and exits with its result.
//     Nothing of the hub subcommand is repeated here (docs/dev/design/m1-hub/
//     §6.3).
//   - cli-test-relay: the relay process (relay mode). It calls Run with the
//     rest of its arguments and the process's stdin, stdout and stderr, as
//     main does. Only relaySignalGraceEnv and the limit on respawns
//     (relayRespawnWindowEnv, relayMaxRespawnsEnv) may change it before (see
//     relayRole).
//   - cli-test-upstream: an exec upstream for the hub, on a raw TCP listener
//     (see upstreamMain).
//   - cli-test-hub-reader: Run with "hub" and the rest of its arguments after
//     the first, which names a file that Run gets as stdin; the process's own
//     stdin is another (see hubReaderRole).
//   - cli-test-stoppable-upstream: the fake upstream of internal/testutil,
//     which also stops once the file of its first argument exists (see
//     stoppableUpstreamRole).
//   - cli-test-completing: completeDirs set to the directories of its first
//     argument, then the cli-test-hub or cli-test-relay role of its second,
//     with the rest (see completingRole). The tests of the completion of PATH
//     use it; every other role runs with no completeDirs.
//
// The hub and cli-test-hub roles go through hubRole, which has the two
// points of observation of docs/dev/design/m3-lifecycle/ §11.1, each turned on
// by a variable of the hub's environment: hubExitDirEnv (the exit code) and
// hubClockDirEnv (the clock gate); and a hold for the tests of §11.3
// (hubHoldDirEnv). A relay passes its environment to the hub
// it starts, so a test sets them in the environment of the relay role.
const (
	hubRoleArg               = "cli-test-hub"
	relayRoleArg             = "cli-test-relay"
	upstreamRoleArg          = "cli-test-upstream"
	hubReaderRoleArg         = "cli-test-hub-reader"
	stoppableUpstreamRoleArg = "cli-test-stoppable-upstream"
	completingRoleArg        = "cli-test-completing"
)

// The variables of the hub's environment that turn on the points of
// observation of hubRole (docs/dev/design/m3-lifecycle/ §11.1). Their values
// are directories of the test (below its t.TempDir()), which exist.
const (
	// hubExitDirEnv: the hub writes <dir>/<pid>.exit, the exit code of the
	// hub subcommand in decimal, as the last thing before the process ends.
	// The file is renamed into place: it is complete once it is there. A hub
	// killed by a signal writes nothing.
	hubExitDirEnv = "CLI_TEST_HUB_EXIT_DIR"
	// hubClockDirEnv: the idle watch of the hub runs on a clock of the test
	// (see gateClock), through the directory <dir>/<pid>, which the hub makes
	// before Run.
	hubClockDirEnv = "CLI_TEST_HUB_CLOCK_DIR"
	// hubHoldDirEnv: the hub holds at the log line of an exec upstream that
	// has just been started (see holdWriter), and writes that line to
	// <dir>/<pid>.held.
	hubHoldDirEnv = "CLI_TEST_HUB_HOLD_DIR"
)

// heldLogLine is what holdWriter waits for: the message of the line that
// internal/upstream (StartExec) writes right after cmd.Start, before it calls
// OnSpawn, in the same goroutine. The hold depends on that position of the
// line: if the line moves after OnSpawn, the hub records running before it
// holds, and the tests that use the hold fail (they do not pass wrongly).
const heldLogLine = `msg="upstream process started"`

// holdWriter is the stderr of a hub of hubHoldDirEnv. It passes every write
// on; the first write with heldLogLine is passed on, then copied to name
// (renamed into place), and then never returns: the goroutine that logs it,
// and every later log line of the hub, waits for good. The test ends the hub
// with SIGKILL. Nothing of the hub's code changes.
type holdWriter struct {
	w    io.Writer
	name string
}

func (h *holdWriter) Write(p []byte) (int, error) {
	n, err := h.w.Write(p)
	if strings.Contains(string(p), heldLogLine) {
		if werr := writeRenamed(h.name, p); werr != nil {
			fmt.Fprintln(h.w, "cli test hub: the held file could not be written")
		}
		select {}
	}
	return n, err
}

// hubRole runs the hub subcommand (args starts with "hub") as main does, with
// the points of observation of hubExitDirEnv and hubClockDirEnv, and the hold
// of hubHoldDirEnv, when the environment has them. Nothing else changes: without them, it is Run.
func hubRole(args []string) int {
	if dir := os.Getenv(hubClockDirEnv); dir != "" {
		if err := gateClock(filepath.Join(dir, strconv.Itoa(os.Getpid()))); err != nil {
			fmt.Fprintln(os.Stderr, "cli test hub: the clock gate could not be set up")
			return 64
		}
	}
	// The ready gate of hubReadyGateEnv (hub_ready_gate_test.go).
	if err := setReadyGate(); err != nil {
		fmt.Fprintln(os.Stderr, "cli test hub: the ready gate could not be set up")
		return 64
	}
	// The self-kill of hubKill9DirEnv (hub_self_kill_test.go).
	watchSelfKill()
	var stderr io.Writer = os.Stderr
	if dir := os.Getenv(hubHoldDirEnv); dir != "" {
		stderr = &holdWriter{w: os.Stderr, name: filepath.Join(dir, strconv.Itoa(os.Getpid())+".held")}
	}
	code := Run(context.Background(), args, os.Stdin, os.Stdout, stderr)
	if dir := os.Getenv(hubExitDirEnv); dir != "" {
		name := filepath.Join(dir, strconv.Itoa(os.Getpid())+".exit")
		if err := writeRenamed(name, []byte(strconv.Itoa(code))); err != nil {
			// A missing file shows in the test that waits for it.
			fmt.Fprintln(os.Stderr, "cli test hub: the exit file could not be written")
		}
	}
	return code
}

// gateClock sets hubClock and hubIdleTick to a clock that the test moves,
// through the directory gate (made here, 0700):
//
//   - The clock stands still: its wall-clock time is the time of the start,
//     and its monotonic reading 0, each plus the sum of the moves so far. It
//     never blocks (the Server reads it under its lock).
//   - The test writes gate/tick-1, gate/tick-2 and so on, in this order, each
//     renamed into place, holding a Go duration (see writeRenamed). For
//     each, the hub moves the clock by that duration, then sends one tick on
//     an unbuffered channel to the idle watch, then waits until the clock has
//     been read after the move, and only then writes gate/tick-<n>.taken and
//     looks for the next tick file.
//   - The clock is read in three places: by the watch for a tick (claimIdle),
//     only when no request is in flight and the hub is not stopping; at the
//     end of each request; and by Run once, for the base of the watch, right
//     before it logs `msg="hub is ready"`. Run serves health before that
//     read, so a health answer does not say that the read is done.
//   - So tick-<n>.taken says that the watch has decided on tick n at the
//     clock of tick n (no later move can reach that decision) only when the
//     test keeps to all of these:
//     1. It writes the first tick file only after the line
//     `msg="hub is ready"` is in the hub's log.
//     2. It writes the tick files one at a time: tick-<n+1> only after
//     tick-<n>.taken.
//     3. It writes a tick only when health says that nothing is in flight,
//     and sends no request, nor has one under way, until tick-<n>.taken is
//     there.
//     4. The watch is healthy: the hub is not stopping, and its watch has not
//     ended.
//   - A tick that ends the hub may get no tick-<n>.taken (the process may end
//     first). The test sees that end by <pid>.exit (hubExitDirEnv) and the
//     lock, not by the gate.
//
// The test learns the pid of the hub from its records or its health. The
// files are looked for every 10ms; no time decides anything.
func gateClock(gate string) error {
	if err := os.Mkdir(gate, 0o700); err != nil {
		return err
	}
	start := time.Now().Round(0)
	var moved atomic.Int64
	// read, when set, is closed by the first read of the clock after it was
	// set; the read does not wait for anything.
	var read atomic.Pointer[chan struct{}]
	hubClock = func() (time.Time, time.Duration) {
		d := time.Duration(moved.Load())
		if ch := read.Swap(nil); ch != nil {
			close(*ch)
		}
		return start.Add(d), d
	}
	tick := make(chan time.Time)
	hubIdleTick = tick
	go func() {
		for n := 1; ; n++ {
			name := filepath.Join(gate, "tick-"+strconv.Itoa(n))
			if !waitForFile(name, time.Hour) {
				return
			}
			data, err := os.ReadFile(name)
			if err != nil {
				fmt.Fprintln(os.Stderr, "cli test hub: a tick file could not be read")
				return
			}
			d, err := time.ParseDuration(strings.TrimSpace(string(data)))
			if err != nil || d < 0 {
				fmt.Fprintln(os.Stderr, "cli test hub: a tick file does not hold a duration")
				return
			}
			moved.Add(int64(d))
			// Set before the send: the watch may read the clock as soon as it
			// has taken the tick.
			readAfter := make(chan struct{})
			read.Store(&readAfter)
			tick <- start.Add(time.Duration(moved.Load()))
			<-readAfter
			_ = writeRenamed(name+".taken", nil)
		}
	}()
	return nil
}

// writeRenamed writes data to a new file next to name and renames it to name,
// so that a reader that sees name sees all of data.
func writeRenamed(name string, data []byte) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// completingRole is the cli-test-completing role: args[0] is the list of the
// directories for completeDirs, separated by ":" (empty: none), args[1] is
// hubRoleArg or relayRoleArg, and the rest are the arguments of that role.
// The directories are those of the test (below its t.TempDir()), never the
// ones of production (docs/dev/design/m3-lifecycle/ §8.3, §11.5).
func completingRole(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, completingRoleArg+": need the directories and a role")
		return 64
	}
	var dirs []string
	if args[0] != "" {
		dirs = strings.Split(args[0], ":")
	}
	switch args[1] {
	case hubRoleArg:
		completeDirs = dirs
		return Run(context.Background(), args[2:], os.Stdin, os.Stdout, os.Stderr)
	case relayRoleArg:
		completeDirs = dirs
		return relayRole(args[2:])
	}
	fmt.Fprintln(os.Stderr, completingRoleArg+": the role must be "+hubRoleArg+" or "+relayRoleArg)
	return 64
}

// stoppableUpstreamRole is the cli-test-stoppable-upstream role: the fake
// upstream (fakeupstream.Main with args[1:]), which sends SIGTERM to itself
// once the file args[0] exists, and so stops as on a SIGTERM of the hub. A
// test stops an upstream that its hub left behind this way, without a signal
// to a process id that may have been given to another process meanwhile
// (TestRelayKilledHub).
func stoppableUpstreamRole(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, stoppableUpstreamRoleArg+": no stop file")
		return 64
	}
	go func() {
		if waitForFile(args[0], time.Hour) {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}
	}()
	return fakeupstream.Main(args[1:], os.Stderr)
}

// hubReaderRole is the cli-test-hub-reader role: Run gets the file args[0] as
// its stdin, so that a hub subcommand that read the process's stdin instead
// would be seen (TestHubConfigStdinFromRun).
func hubReaderRole(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, hubReaderRoleArg+": no input file")
		return 64
	}
	input, err := os.Open(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, hubReaderRoleArg+": cannot open the input file")
		return 64
	}
	defer func() { _ = input.Close() }()
	return Run(context.Background(), append([]string{"hub"}, args[1:]...), input, os.Stdout, os.Stderr)
}

// upstreamReadyPath is the ready_path that the upstream role answers.
const upstreamReadyPath = "/ready"

// upstreamNoPath is what the upstream role writes to its -pathfile when its
// environment has no PATH.
const upstreamNoPath = "no PATH"

func TestMain(m *testing.M) {
	// First, in every role: no PATH that a test builds may be completed with
	// the directories of production, which on a developer's Mac hold the real
	// op, docker and git (D20; docs/dev/design/m3-lifecycle/ §8.3). Only the
	// completing role sets them again, to directories of its test.
	completeDirs = nil
	if len(os.Args) > 1 && os.Args[1] == "hub" {
		os.Exit(hubRole(os.Args[1:]))
	}
	// fake-upstream: the fake upstream of internal/testutil, an MCP server
	// for the flow of the completion criterion (TestHubFlow, and the relay
	// tests). fake-docker: the fake docker command (docs/dev/test-doubles/ §6).
	fakeupstream.RunIfChild()
	fakedocker.RunIfChild()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case hubRoleArg:
			os.Exit(hubRole(os.Args[2:]))
		case relayRoleArg:
			os.Exit(relayRole(os.Args[2:]))
		case upstreamRoleArg:
			os.Exit(upstreamMain(os.Args[2:]))
		case hubReaderRoleArg:
			os.Exit(hubReaderRole(os.Args[2:]))
		case stoppableUpstreamRoleArg:
			os.Exit(stoppableUpstreamRole(os.Args[2:]))
		case completingRoleArg:
			os.Exit(completingRole(os.Args[2:]))
		}
		// The test binary is run with flags only (-test.*). Anything else is
		// a role that nothing above took: running the tests in that child
		// would start more children of the same kind (docs/dev/test-doubles/,
		// T8), so it ends here at once.
		if !strings.HasPrefix(os.Args[1], "-") {
			fmt.Fprintln(os.Stderr, "cli test binary: the first argument is no known role; the tests are not run")
			os.Exit(64)
		}
	}

	// Nothing in the test process may write to the standard logger (the same
	// watch as in internal/hub and internal/upstream). The tests here never
	// reach the hub subcommand's log.SetOutput in this process: whatever
	// gets that far runs in the hub role.
	standardLog := &syncBuffer{}
	log.SetOutput(standardLog)
	code := m.Run()
	if written := standardLog.String(); written != "" {
		fmt.Fprintf(os.Stderr, "FAIL: %d bytes were written to the standard logger during the tests\n", len(written))
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// upstreamMain is the cli-test-upstream role: an upstream that listens on
// 127.0.0.1:<-port> with a raw TCP listener and answers every request on a
// connection in turn:
//
//   - GET upstreamReadyPath: 200, and the connection is closed.
//   - anything else: 200 with the body "{}" (Content-Length), and the
//     connection is kept. With -unsolicited, when the request carried an
//     Authorization header, it answers 200ms late, and then writes the start
//     of another response that repeats that header on the now idle
//     connection, which nobody asked for; or, if the hub has closed the
//     connection by then, reports msgHubClosedConn instead. net/http's
//     Transport in the hub quotes such bytes on the standard logger (D34).
//
// It writes nothing that it received to stderr. With -pidfile it writes its
// process id there once it listens, and with -addrfile its address
// (host:port), before the pid file. With -close-after FILE it closes its
// listener once FILE exists, writes "cli-test-upstream: closed", and lives on
// (the port is no longer its own; R3 of docs/dev/design/m2-owner-check/ §8.3).
// With -stop-file FILE it sends SIGTERM to itself once FILE exists, and so
// stops as on a SIGTERM of the hub: a test ends an upstream that its hub may
// have left behind this way, without a signal to a process id
// (TestRelayNotVerifiedHub). With -pathfile FILE it writes there, once it
// listens and before -addrfile, "PATH=" and the value of PATH that it got, or
// upstreamNoPath when it got none (the tests of the completion compare it, and
// show only whether it matches). With -stopped-file FILE it writes FILE as the
// last thing before it exits on SIGTERM or SIGINT: a test sees that end even
// when nobody reaps the process (signal 0 still finds a zombie; the dev
// container has no init). It exits 1 at once with -exit, 1 when it
// cannot listen, 0 on SIGTERM or SIGINT (after -slowstop), and 3 when
// -lifetime has passed.
func upstreamMain(args []string) int {
	flags := flag.NewFlagSet(upstreamRoleArg, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	port := flags.Int("port", 0, "loopback port to listen on")
	exit := flags.Bool("exit", false, "exit with code 1 at once, without listening")
	lifetime := flags.Duration("lifetime", time.Minute, "exit with code 3 after this time")
	slowStop := flags.Duration("slowstop", 0, "wait this long after SIGTERM before exiting")
	unsolicited := flags.Bool("unsolicited", false, "write unsolicited bytes after a response")
	pidFile := flags.String("pidfile", "", "write the process id to this file once listening")
	addrFile := flags.String("addrfile", "", "write the address to this file once listening, before -pidfile")
	closeAfter := flags.String("close-after", "", "close the listener once this file exists, and live on")
	stopFile := flags.String("stop-file", "", "stop as on SIGTERM once this file exists")
	stoppedFile := flags.String("stopped-file", "", "write this file last before exiting on SIGTERM or SIGINT")
	pathFile := flags.String("pathfile", "", "write the PATH that it got to this file once listening, before -addrfile")
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, upstreamRoleArg+": invalid flags")
		return 2
	}
	if *exit {
		fmt.Fprintln(os.Stderr, upstreamRoleArg+": exiting as asked")
		return 1
	}

	// Caught before listening: once the hub sees the port, it may stop us.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *stopFile != "" {
		go func() {
			if waitForFile(*stopFile, time.Hour) {
				_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			}
		}()
	}

	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		// "address already in use" is what the tests look for (startReady).
		fmt.Fprintf(os.Stderr, "%s: %v\n", upstreamRoleArg, err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "%s: listening on %s\n", upstreamRoleArg, listener.Addr())
	if *pathFile != "" {
		got := upstreamNoPath
		if value, ok := os.LookupEnv("PATH"); ok {
			got = "PATH=" + value
		}
		if err := os.WriteFile(*pathFile, []byte(got), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "%s: writing the path file failed: %v\n", upstreamRoleArg, err)
			return 1
		}
	}
	if *addrFile != "" {
		if err := os.WriteFile(*addrFile, []byte(listener.Addr().String()), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "%s: writing the address file failed: %v\n", upstreamRoleArg, err)
			return 1
		}
	}
	if *pidFile != "" {
		if err := os.WriteFile(*pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "%s: writing the pid file failed: %v\n", upstreamRoleArg, err)
			return 1
		}
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveUpstreamConn(conn, *unsolicited)
		}
	}()
	if *closeAfter != "" {
		go func() {
			if !waitForFile(*closeAfter, *lifetime) {
				return
			}
			_ = listener.Close()
			fmt.Fprintf(os.Stderr, "%s: closed\n", upstreamRoleArg)
		}()
	}

	timer := time.NewTimer(*lifetime)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		_ = listener.Close()
		time.Sleep(*slowStop)
		if *stoppedFile != "" {
			// Nothing on stderr: the hub that read it may be gone. A missing
			// file shows in the test that waits for it.
			_ = os.WriteFile(*stoppedFile, nil, 0o600)
		}
		return 0
	case <-timer.C:
		_ = listener.Close()
		return 3
	}
}

// serveUpstreamConn answers the requests on one connection (see upstreamMain).
func serveUpstreamConn(conn net.Conn, unsolicited bool) {
	defer func() { _ = conn.Close() }()
	reader := bufio.NewReader(conn)
	for {
		req, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		if req.URL.Path != upstreamReadyPath {
			// For the failure messages of the tests (it goes to the hub's
			// log); nothing of the request but its method and path.
			fmt.Fprintf(os.Stderr, "%s: %s %s\n", upstreamRoleArg, req.Method, req.URL.Path)
		}
		_, _ = io.Copy(io.Discard, req.Body)
		_ = req.Body.Close()
		if req.URL.Path == upstreamReadyPath {
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		auth := req.Header.Get("Authorization")
		extra := unsolicited && auth != ""
		if extra {
			// (a) After the hub's Transport has read a response, it keeps
			// the connection (and so reads what comes next) only if its
			// writeLoop has reported the request as written within 50ms
			// (net/http's maxWriteWaitBeforeConnReuse); otherwise it closes
			// the connection without a word. Answering late gives that
			// report time to arrive first.
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
			return
		}
		if extra {
			// Let the response reach the client first, so that the
			// connection is idle in the hub's Transport.
			time.Sleep(100 * time.Millisecond)
			// (b) If the hub closed the connection after all, the bytes
			// would go nowhere; say so, for the test to send again.
			if hubClosed(conn, reader) {
				fmt.Fprintf(os.Stderr, "%s: %s\n", upstreamRoleArg, msgHubClosedConn)
				return
			}
			if _, err := io.WriteString(conn, "HTTP/1.1 200 OK\r\nX-Echo-Authorization: "+auth+"\r\n\r\n"); err != nil {
				fmt.Fprintf(os.Stderr, "%s: writing the unsolicited bytes failed (%T)\n", upstreamRoleArg, err)
				return
			}
			fmt.Fprintf(os.Stderr, "%s: wrote the unsolicited bytes\n", upstreamRoleArg)
		}
	}
}

// msgHubClosedConn is what the upstream role reports when the hub had
// closed the connection before the unsolicited bytes (see TestHubLog).
const msgHubClosedConn = "the hub closed the connection before the unsolicited bytes"

// hubClosed reports whether the peer has closed conn: a short read that
// ends in an error other than a timeout. Bytes waiting to be read (none are
// expected) count as open.
func hubClosed(conn net.Conn, reader *bufio.Reader) bool {
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Millisecond))
	_, err := reader.Peek(1)
	_ = conn.SetReadDeadline(time.Time{})
	var netErr net.Error
	if err == nil || (errors.As(err, &netErr) && netErr.Timeout()) {
		return false
	}
	return true
}

// waitForFile reports whether path exists within limit, looking every 10ms.
func waitForFile(path string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// syncBuffer is a buffer that several goroutines may write to.
type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
