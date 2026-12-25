package hub

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

// The test binary runs itself again in other roles, because tests must not
// call `go` at run time (spec §14.1):
//
//   - fake-upstream: the fake upstream (docs/dev/test-doubles/ §2.2).
//   - fake-docker: the fake docker command (docs/dev/test-doubles/ §6), which
//     runs the fake upstream as its container.
//   - hub-test-child: an exec upstream of this package's own, for what the
//     fake upstream does not do (see testChildMain).
const testChildArg = "hub-test-child"

// testEnvPath is the path on which hub-test-child reports its environment.
const testEnvPath = "/_test/env"

func TestMain(m *testing.M) {
	fakeupstream.RunIfChild()
	fakedocker.RunIfChild()
	if len(os.Args) > 1 && os.Args[1] == testChildArg {
		os.Exit(testChildMain(os.Args[2:], os.Stderr))
	}

	// Nothing in this package may write to the standard logger: net/http
	// does so on its own in some corners, quoting bytes of the other side
	// (see Server). The hub must not let such text reach its stderr, and it
	// must not use slog.Default(), which writes there too.
	standardLog := &logBuffer{}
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

// testChildMain is the hub-test-child role: an upstream that serves the fake
// upstream's handler on 127.0.0.1:<-port>, and in addition answers
// testEnvPath (any method, no authentication) with its environment as a JSON
// array. Arguments after the flags are accepted and ignored, without being
// printed. It writes one line to stderr when it listens, and exits 0 on
// SIGTERM, 1 when it cannot listen or -exit is given (before listening), and
// 3 when -lifetime has passed. -listen-after FILE waits until FILE exists
// before listening (the child is alive but does not hold its port yet), and
// exits 1 when it does not appear in time. -close-after FILE closes the
// listener and every connection once FILE exists, writes "hub-test-child:
// closed" on stderr, and lives on until SIGTERM (R3 of
// docs/dev/design/m2-owner-check/ §8.3: the port is no longer the child's,
// the child is still there). -echo-env NAME prints the
// value of NAME on stderr, at the start and at the end (see the code for the
// exact form).
//
// FAKE_UPSTREAM_EXPECT_AUTHORIZATION sets the expected Authorization, as for
// the fake upstream.
func testChildMain(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet(testChildArg, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	port := flags.Int("port", 0, "loopback port to listen on")
	lifetime := flags.Duration("lifetime", time.Minute, "exit with code 3 after this time")
	exit := flags.Bool("exit", false, "exit with code 1 at once, without listening")
	listenAfter := flags.String("listen-after", "", "wait until this file exists before listening")
	echoEnv := flags.String("echo-env", "", "print the value of this variable on stderr")
	closeAfter := flags.String("close-after", "", "close the listener and the connections once this file exists, and live on")
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(stderr, "hub-test-child: invalid flags")
		return 2
	}
	if *echoEnv != "" {
		// One line whose value is cut over two writes now, and, on SIGTERM,
		// one without a line break at the end (it stays unfinished until the
		// hub closes its writer).
		value := os.Getenv(*echoEnv)
		half := len(value) / 2
		fmt.Fprint(stderr, "tok="+value[:half])
		fmt.Fprint(stderr, value[half:]+"\n")
		defer fmt.Fprint(stderr, "split="+value)
	}
	if *exit {
		fmt.Fprintln(stderr, "hub-test-child: exiting as asked")
		return 1
	}

	if *listenAfter != "" && !waitForFile(*listenAfter, 30*time.Second) {
		fmt.Fprintln(stderr, "hub-test-child: the file to listen after did not appear")
		return 1
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		// "address already in use" is what the tests look for when a port
		// was taken (see startReady).
		fmt.Fprintf(stderr, "hub-test-child: %v\n", err)
		return 1
	}
	fmt.Fprintf(stderr, "hub-test-child: listening on %s\n", listener.Addr())

	upstream := fakeupstream.NewHandler(fakeupstream.Options{
		ExpectedAuthorization: os.Getenv(fakeupstream.EnvExpectedAuthorization),
	})
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == testEnvPath {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(os.Environ())
				return
			}
			upstream.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	go func() { _ = server.Serve(listener) }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *closeAfter != "" {
		go func() {
			if !waitForFile(*closeAfter, *lifetime) {
				return
			}
			// Close closes the listener and every connection, idle or not.
			_ = server.Close()
			fmt.Fprintln(stderr, "hub-test-child: closed")
		}()
	}
	timer := time.NewTimer(*lifetime)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		_ = server.Close()
		return 0
	case <-timer.C:
		_ = server.Close()
		return 3
	}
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
