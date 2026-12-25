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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
//     the tests of StartDocker run through its shim.
//   - upstream-test-child: a child of this package's own, for what the fake
//     upstream does not do (report its environment, redirect, ignore SIGTERM,
//     never listen, exit on request, leave a grandchild behind).
//   - upstream-test-linger: the grandchild that upstream-test-child leaves
//     behind.
//   - owner-test-*: the roles of the tests of the owner check, in
//     owner_roles_test.go (Linux and macOS only), registered in
//     extraTestRoles.
//   - a docker that hangs: with testDockerHangEnv in its environment, the
//     test binary is a docker command whose subcommands named there never
//     finish (a daemon that does not answer), and which hands every other
//     subcommand to the fake docker. Its first argument is the subcommand,
//     so this role is chosen by the environment, not by a role argument.
const (
	testChildArg  = "upstream-test-child"
	testLingerArg = "upstream-test-linger"
)

// testDockerHangEnv lists the docker subcommands that hang, separated by
// commas ("stop,rm"); testDockerWitnessEnv is the directory of the witness
// lock files of the hanging commands ("docker-<subcommand>.lock").
const (
	testDockerHangEnv    = "UPSTREAM_TEST_DOCKER_HANG"
	testDockerWitnessEnv = "UPSTREAM_TEST_DOCKER_WITNESS"
)

// testDockerLeaveEnv names a docker subcommand that prints a line, leaves a
// member of its process group behind that keeps its stdout open (the
// upstream-test-linger role, witness "linger"), and exits with code 0.
// testDockerMemberEnv, set to "1", makes a hanging subcommand leave such a
// member too, before it takes its own witness. The member ends once the file
// <witness dir>/linger.stop exists (stopLeftMember), or when its lifetime
// runs out: no signal is sent to it, nor to the group, whose leader is
// reaped already.
const (
	testDockerLeaveEnv  = "UPSTREAM_TEST_DOCKER_LEAVE"
	testDockerMemberEnv = "UPSTREAM_TEST_DOCKER_MEMBER"
)

// testChildLifetime ends a child that a failed test left behind.
const testChildLifetime = 30 * time.Second

// exitTestChildLifetime is the exit code of a child whose lifetime ran out
// (the same as the fake upstream uses).
const exitTestChildLifetime = 3

func TestMain(m *testing.M) {
	fakeupstream.RunIfChild()
	fakedocker.RunIfChild()
	runIfTestChild()
	runIfHangingDocker()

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

// extraTestRoles are roles of the test binary that live in files with a
// build tag (the roles of the owner check, owner_roles_test.go), so that this
// file still builds for every system. They register themselves in init.
var extraTestRoles = map[string]func(args []string) int{}

func runIfTestChild() {
	if len(os.Args) < 2 {
		return
	}
	if role, ok := extraTestRoles[os.Args[1]]; ok {
		os.Exit(role(os.Args[2:]))
	}
	switch os.Args[1] {
	case testChildArg:
		os.Exit(testChildMain(os.Args[2:]))
	case testLingerArg:
		os.Exit(testLingerMain(os.Args[2:]))
	}
}

func runIfHangingDocker() {
	hang, hangSet := os.LookupEnv(testDockerHangEnv)
	leave, leaveSet := os.LookupEnv(testDockerLeaveEnv)
	if !hangSet && !leaveSet {
		return
	}
	args := os.Args[1:]
	switch {
	case len(args) == 0:
	case hangSet && slices.Contains(strings.Split(hang, ","), args[0]):
		os.Exit(hangingDockerMain(args[0]))
	case leaveSet && args[0] == leave:
		os.Exit(leavingDockerMain())
	}
	os.Exit(fakedocker.Main(args, os.Stdout, os.Stderr))
}

// leaveMember starts the upstream-test-linger role in this process group,
// with this stdout and stderr, and with the stop file
// <witness dir>/linger.stop (lingerStopPath); it is never waited for.
func leaveMember() error {
	dir := os.Getenv(testDockerWitnessEnv)
	if dir == "" {
		return fmt.Errorf("%s is not set", testDockerWitnessEnv)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	member := exec.Command(exe, testLingerArg, "-witness", dir, "-stop-file", lingerStopPath(dir))
	member.Env = []string{}
	member.Stdout = os.Stdout
	member.Stderr = os.Stderr
	return member.Start()
}

// leavingDockerMain is a docker subcommand that prints a line, leaves a
// member of its group that keeps stdout open, and exits with code 0.
func leavingDockerMain() int {
	if err := leaveMember(); err != nil {
		fmt.Fprintln(os.Stderr, "leaving docker:", err)
		return 1
	}
	fmt.Println("a-part-of-a-list")
	return 0
}

// hangingDockerMain is a docker subcommand that never finishes: it ignores
// SIGTERM, leaves a member of its group if testDockerMemberEnv asks for one,
// takes its witness lock and sleeps until its lifetime ends.
func hangingDockerMain(subcommand string) int {
	signal.Ignore(syscall.SIGTERM)
	if os.Getenv(testDockerMemberEnv) == "1" {
		if err := leaveMember(); err != nil {
			fmt.Fprintln(os.Stderr, "hanging docker:", err)
			return 1
		}
	}
	held, err := holdWitness(os.Getenv(testDockerWitnessEnv), "docker-"+subcommand)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hanging docker:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	time.Sleep(testChildLifetime)
	return exitTestChildLifetime
}

// holdWitness takes an exclusive lock on the file <dir>/<role>.lock and keeps
// it for the life of the process. A test can tell that the process is alive
// (the file is locked) or gone (it is not) without asking about the pid,
// which a zombie would still answer for: the system drops the lock when the
// process dies, before anybody reaps it. It is a file and not a listening
// port, because a port can be taken by another process, and a unix socket
// under t.TempDir() is too long a path on macOS.
//
// An empty dir means that nobody watches: nothing is locked.
func holdWitness(dir, role string) (*os.File, error) {
	if dir == "" {
		return nil, nil
	}
	file, err := os.OpenFile(witnessPath(dir, role), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	// Blocking: a test that is looking at the file right now holds the lock
	// for a moment.
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func witnessPath(dir, role string) string {
	return filepath.Join(dir, role+".lock")
}

// testChildMain is the upstream-test-child role. It takes its witness lock,
// prints "child pid=<pid>" on stdout, and then one line per request on
// stderr. With -port it serves:
//
//	GET /ready       200, or with -redirect a 302 to /target
//	GET /target      200
//	GET /stream      200 and a body that never ends
//	GET /env         its environment as a JSON array
//	GET /cwd         its working directory
//	GET /exit?code=N answers, then exits with code N
//	anything else    404
//
// With -stop-file it ends with status 0 once that file exists: a test ends
// the child that way, without a signal to a pid that another waiter may
// already have reaped.
func testChildMain(args []string) int {
	flags := flag.NewFlagSet(testChildArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port to serve on; 0 does not listen at all")
	ignoreTerm := flags.Bool("ignore-term", false, "ignore SIGTERM")
	redirect := flags.Bool("redirect", false, "answer /ready with a redirect to /target")
	linger := flags.Bool("linger", false, "start a grandchild that keeps stdout and stderr open")
	lingerIgnoreTerm := flags.Bool("linger-ignore-term", false, "the grandchild ignores SIGTERM")
	lingerSetsid := flags.Bool("linger-setsid", false, "the grandchild runs in a session of its own, outside the process group")
	witnessDir := flags.String("witness", "", "directory of the witness lock files")
	stopFile := flags.String("stop-file", "", "end with status 0 once this file exists (looked at every 20ms)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *ignoreTerm {
		signal.Ignore(syscall.SIGTERM)
	}

	held, err := holdWitness(*witnessDir, "child")
	if err != nil {
		fmt.Fprintln(os.Stderr, "child:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	fmt.Printf("child pid=%d\n", os.Getpid())

	if *linger {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, "child:", err)
			return 1
		}
		// Same stdout and stderr; never waited for. Same process group,
		// unless it is asked to leave it.
		grandchild := exec.Command(exe, testLingerArg,
			"-ignore-term="+strconv.FormatBool(*lingerIgnoreTerm), "-witness", *witnessDir)
		grandchild.Env = []string{}
		grandchild.SysProcAttr = &syscall.SysProcAttr{Setsid: *lingerSetsid}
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

	lifetime := time.After(testChildLifetime)
	var look <-chan time.Time
	if *stopFile != "" {
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		look = ticker.C
	}
	for {
		select {
		case <-lifetime:
			return exitTestChildLifetime
		case <-look:
			if _, err := os.Stat(*stopFile); err == nil {
				return 0
			}
		}
	}
}

// lingerStopPath is the stop file of the member that a docker of
// testDockerLeaveEnv or testDockerMemberEnv leaves in dir.
func lingerStopPath(dir string) string {
	return filepath.Join(dir, "linger.stop")
}

// testLingerMain is the upstream-test-linger role: a process that outlives
// its parent and keeps writing to the stdout it inherited. It takes its
// witness lock, prints "linger pid=<pid>", and then "tick" every 20ms. With
// -stop-file it ends with status 0 once that file exists (looked at with each
// tick); without it, only its lifetime or a signal ends it.
func testLingerMain(args []string) int {
	flags := flag.NewFlagSet(testLingerArg, flag.ContinueOnError)
	ignoreTerm := flags.Bool("ignore-term", false, "ignore SIGTERM")
	witnessDir := flags.String("witness", "", "directory of the witness lock files")
	stopFile := flags.String("stop-file", "", "end with status 0 once this file exists")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	// Once os/exec has closed the read end of the pipe, a write to stdout
	// would end a Go program with SIGPIPE. This one has to stay.
	signal.Ignore(syscall.SIGPIPE)
	if *ignoreTerm {
		signal.Ignore(syscall.SIGTERM)
	}

	held, err := holdWitness(*witnessDir, "linger")
	if err != nil {
		fmt.Fprintln(os.Stderr, "linger:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	fmt.Printf("linger pid=%d\n", os.Getpid())

	deadline := time.Now().Add(testChildLifetime)
	for time.Now().Before(deadline) {
		if *stopFile != "" {
			if _, err := os.Stat(*stopFile); err == nil {
				return 0
			}
		}
		_, _ = fmt.Println("tick")
		time.Sleep(20 * time.Millisecond)
	}
	return exitTestChildLifetime
}
