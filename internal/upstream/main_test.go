package upstream

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

// The test binary runs itself again in other roles, because tests must not
// call `go` at run time (README §14.1):
//
//   - fake-upstream: the fake upstream (docs/test-doubles.md §2.2).
//   - upstream-test-child: a child of this package's own, for what the fake
//     upstream does not do (report its environment, redirect, ignore SIGTERM,
//     never listen, exit on request, leave a grandchild behind).
//   - upstream-test-linger: the grandchild that upstream-test-child leaves
//     behind.
const (
	testChildArg  = "upstream-test-child"
	testLingerArg = "upstream-test-linger"
)

// testChildLifetime ends a child that a failed test left behind.
const testChildLifetime = 30 * time.Second

// exitTestChildLifetime is the exit code of a child whose lifetime ran out
// (the same as the fake upstream uses).
const exitTestChildLifetime = 3

func TestMain(m *testing.M) {
	fakeupstream.RunIfChild()
	runIfTestChild()

	// Nothing in this package may write to the standard logger: net/http does
	// so on its own in some corners, quoting bytes of the other side, and in
	// the hub that would be output of the upstream that nobody redacts.
	var standardLog recorder
	log.SetOutput(&standardLog)
	code := m.Run()
	if written := standardLog.String(); written != "" {
		fmt.Fprintf(os.Stderr, "FAIL: the standard logger was written to during the tests:\n%s", written)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func runIfTestChild() {
	if len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case testChildArg:
		os.Exit(testChildMain(os.Args[2:]))
	case testLingerArg:
		os.Exit(testLingerMain(os.Args[2:]))
	}
}

// witness opens a listener that nothing accepts from. A test can tell that
// the process is alive (connecting works) or gone (connecting is refused)
// without asking about the pid, which a zombie would still answer for.
func witness() (net.Listener, int, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, 0, err
	}
	return listener, listener.Addr().(*net.TCPAddr).Port, nil
}

// testChildMain is the upstream-test-child role. It prints
// "child pid=<pid> witness=<port>" on stdout first, and one line per request
// on stderr. With -port it serves:
//
//	GET /ready       200, or with -redirect a 302 to /target
//	GET /target      200
//	GET /stream      200 and a body that never ends
//	GET /env         its environment as a JSON array
//	GET /cwd         its working directory
//	GET /exit?code=N answers, then exits with code N
//	anything else    404
func testChildMain(args []string) int {
	flags := flag.NewFlagSet(testChildArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port to serve on; 0 does not listen at all")
	ignoreTerm := flags.Bool("ignore-term", false, "ignore SIGTERM")
	redirect := flags.Bool("redirect", false, "answer /ready with a redirect to /target")
	linger := flags.Bool("linger", false, "start a grandchild that keeps stdout and stderr open")
	lingerIgnoreTerm := flags.Bool("linger-ignore-term", false, "the grandchild ignores SIGTERM")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *ignoreTerm {
		signal.Ignore(syscall.SIGTERM)
	}

	held, witnessPort, err := witness()
	if err != nil {
		fmt.Fprintln(os.Stderr, "child:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	fmt.Printf("child pid=%d witness=%d\n", os.Getpid(), witnessPort)

	if *linger {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "child:", err)
			return 1
		}
		// Same process group, same stdout and stderr; never waited for.
		grandchild := exec.Command(exe, testLingerArg, "-ignore-term="+strconv.FormatBool(*lingerIgnoreTerm))
		grandchild.Env = []string{}
		grandchild.Stdout = os.Stdout
		grandchild.Stderr = os.Stderr
		if err := grandchild.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "child:", err)
			return 1
		}
	}

	if *port != 0 {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(os.Stderr, "request %s %s\n", r.Method, r.URL.Path)
			switch r.URL.Path {
			case "/ready":
				if *redirect {
					http.Redirect(w, r, "/target", http.StatusFound)
					return
				}
				fmt.Fprintln(w, "ready")
			case "/target":
				fmt.Fprintln(w, "target")
			case "/stream":
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				<-r.Context().Done()
			case "/env":
				_ = json.NewEncoder(w).Encode(os.Environ())
			case "/cwd":
				dir, err := os.Getwd()
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				fmt.Fprint(w, dir)
			case "/exit":
				code, err := strconv.Atoi(r.URL.Query().Get("code"))
				if err != nil {
					http.Error(w, "bad code", http.StatusBadRequest)
					return
				}
				fmt.Fprintln(w, "exiting")
				go func() {
					time.Sleep(50 * time.Millisecond)
					os.Exit(code)
				}()
			default:
				http.NotFound(w, r)
			}
		})
		server := &http.Server{
			Addr:              net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)),
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			fmt.Fprintln(os.Stderr, "child:", server.ListenAndServe())
			os.Exit(1)
		}()
	}

	time.Sleep(testChildLifetime)
	return exitTestChildLifetime
}

// testLingerMain is the upstream-test-linger role: a process that outlives
// its parent and keeps writing to the stdout it inherited. It prints
// "linger pid=<pid> witness=<port>" first and then "tick" every 20ms.
func testLingerMain(args []string) int {
	flags := flag.NewFlagSet(testLingerArg, flag.ContinueOnError)
	ignoreTerm := flags.Bool("ignore-term", false, "ignore SIGTERM")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	// Once os/exec has closed the read end of the pipe, a write to stdout
	// would end a Go program with SIGPIPE. This one has to stay.
	signal.Ignore(syscall.SIGPIPE)
	if *ignoreTerm {
		signal.Ignore(syscall.SIGTERM)
	}

	held, witnessPort, err := witness()
	if err != nil {
		fmt.Fprintln(os.Stderr, "linger:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	fmt.Printf("linger pid=%d witness=%d\n", os.Getpid(), witnessPort)

	deadline := time.Now().Add(testChildLifetime)
	for time.Now().Before(deadline) {
		_, _ = fmt.Println("tick")
		time.Sleep(20 * time.Millisecond)
	}
	return exitTestChildLifetime
}
