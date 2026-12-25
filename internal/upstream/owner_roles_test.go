//go:build linux || darwin

package upstream

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The roles of the test binary for the owner check (docs/dev/design/m2-owner-check/
// §8.3, §8.4). Each prints its lines on stdout, so that a test (or the role
// that started it) can wait for them.
//
//   - owner-test-child: the upstream. It listens on 127.0.0.1:<port> in the
//     ways the scenes need, and changes its listener on request.
//   - owner-test-joiner: a process that tries to join a process group
//     (setpgid) and then takes a port (scene J).
//   - owner-test-impostor: a process that takes a port in a given way (the
//     other user of §8.4).
//   - owner-test-hub: runs StartExec like the hub does, and catches SIGINT
//     and SIGHUP (the scene of the session and the terminal).
//   - owner-test-checker: runs StartExec and a request with the dummy token,
//     as a user that is not root (§8.4).
const (
	ownerChildArg    = "owner-test-child"
	ownerJoinerArg   = "owner-test-joiner"
	ownerImpostorArg = "owner-test-impostor"
	ownerHubArg      = "owner-test-hub"
	ownerCheckerArg  = "owner-test-checker"
)

// dummyToken is the token of the scenes. It is a dummy (CLAUDE.md): it must
// never reach anything but the child.
const dummyToken = "github_pat_dummy_owner_check"

func init() {
	extraTestRoles[ownerChildArg] = ownerChildMain
	extraTestRoles[ownerJoinerArg] = ownerJoinerMain
	extraTestRoles[ownerImpostorArg] = ownerImpostorMain
	extraTestRoles[ownerHubArg] = ownerHubMain
	extraTestRoles[ownerCheckerArg] = ownerCheckerMain
}

// say prints a line on stdout. The lines of a role are its protocol.
var sayMu sync.Mutex

func say(format string, args ...any) {
	sayMu.Lock()
	defer sayMu.Unlock()
	fmt.Printf(format+"\n", args...)
}

// hasToken reports whether the request carries the dummy token.
func hasToken(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "+dummyToken)
}

// waitForFile waits until path exists, or the lifetime of a test child runs
// out.
func waitForFile(path string) bool {
	deadline := time.Now().Add(testChildLifetime)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// listenRetry listens on 127.0.0.1:port, trying again for a while when the
// port is taken.
func listenRetry(mode listenMode, port int, reusePort bool, patience time.Duration) (net.Listener, error) {
	deadline := time.Now().Add(patience)
	for {
		listener, err := rawListen(mode, port, reusePort)
		if err == nil || !time.Now().Before(deadline) {
			return listener, err
		}
		time.Sleep(time.Millisecond)
	}
}

// ownerChildMain is the owner-test-child role. It takes the witness lock
// "child", prints "child pid=<pid>" and, with -report-session, "session
// sid=<sid> pgid=<pgid> tty=<opened|error>". It then listens on
// 127.0.0.1:<port> (after -wait-file exists, if given; with SO_REUSEPORT if
// -reuseport), prints "child listening", and serves:
//
//	GET  /ready      200
//	POST /close      closes the listener, prints "closed", answers; exits with
//	                 -exit-after-close
//	POST /reuseport  turns SO_REUSEPORT on for the listener
//	anything else    200 "child"; "child got token" if it carries the token
//
// A failed listen prints "child bind failed" and ends the child, or with
// -keep-on-bind-failure keeps it alive. With -descendant-joiner it does not
// listen at all: it starts a grandchild (owner-test-joiner) that leaves the
// group, joins it again and listens on the port (scene J, descendants).
func ownerChildMain(args []string) int {
	flags := flag.NewFlagSet(ownerChildArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port")
	witnessDir := flags.String("witness", "", "directory of the witness lock files")
	reusePort := flags.Bool("reuseport", false, "listen with SO_REUSEPORT")
	waitFile := flags.String("wait-file", "", "listen only after this file exists")
	keep := flags.Bool("keep-on-bind-failure", false, "stay alive when the listen fails")
	exitAfterClose := flags.Bool("exit-after-close", false, "exit after /close")
	linger := flags.Bool("linger", false, "start a grandchild that keeps stdout and stderr open")
	reportSession := flags.Bool("report-session", false, "report the session, the group and the terminal")
	descendantJoiner := flags.Bool("descendant-joiner", false, "a grandchild leaves the group, joins again and listens")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	held, err := holdWitness(*witnessDir, "child")
	if err != nil {
		fmt.Fprintln(os.Stderr, "child:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	say("child pid=%d", os.Getpid())

	if *reportSession {
		sid, err := getsid()
		if err != nil {
			sid = -1
		}
		tty := "error"
		if file, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			tty = "opened"
			_ = file.Close()
		}
		say("session sid=%d pgid=%d tty=%s", sid, syscall.Getpgrp(), tty)
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "child:", err)
		return 1
	}
	if *linger {
		grandchild := exec.Command(exe, testLingerArg, "-witness", *witnessDir)
		grandchild.Env = []string{}
		grandchild.Stdout = os.Stdout
		grandchild.Stderr = os.Stderr
		if err := grandchild.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "child:", err)
			return 1
		}
	}
	if *descendantJoiner {
		grandchild := exec.Command(exe, ownerJoinerArg, "-pgid", strconv.Itoa(os.Getpid()),
			"-leave-first", "-port", strconv.Itoa(*port), "-witness", *witnessDir)
		grandchild.Env = []string{}
		grandchild.Stdout = os.Stdout
		grandchild.Stderr = os.Stderr
		if err := grandchild.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "child:", err)
			return 1
		}
		time.Sleep(testChildLifetime)
		return exitTestChildLifetime
	}

	if *waitFile != "" && !waitForFile(*waitFile) {
		return exitTestChildLifetime
	}
	listener, err := rawListen(modeLoopback4, *port, *reusePort)
	if err != nil {
		say("child bind failed")
		fmt.Fprintln(os.Stderr, "child: listen:", err)
		if !*keep {
			return 1
		}
		time.Sleep(testChildLifetime)
		return exitTestChildLifetime
	}
	say("child listening")

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ready":
			fmt.Fprintln(w, "ready")
		case "/close":
			_ = listener.Close()
			say("closed")
			fmt.Fprintln(w, "closed")
			if *exitAfterClose {
				go func() {
					time.Sleep(20 * time.Millisecond)
					os.Exit(0)
				}()
			}
		case "/reuseport":
			if err := turnOnReusePort(listener); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			fmt.Fprintln(w, "reuseport")
		default:
			if hasToken(r) {
				say("child got token")
			}
			fmt.Fprintln(w, "child")
		}
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	time.Sleep(testChildLifetime)
	return exitTestChildLifetime
}

// ownerJoinerMain is the owner-test-joiner role. It takes the witness lock
// "joiner", leaves its group first with -leave-first (setpgid(0, 0)), then
// tries setpgid(0, -pgid) and prints "joiner setpgid=ok" or "joiner
// setpgid=<errno>". With -port it then listens on 127.0.0.1:<port> (trying
// for a while), prints "joiner bound" or "joiner bind failed", and answers
// every request with 200, printing "joiner got token" for the token.
func ownerJoinerMain(args []string) int {
	flags := flag.NewFlagSet(ownerJoinerArg, flag.ContinueOnError)
	pgid := flags.Int("pgid", 0, "process group to join")
	leaveFirst := flags.Bool("leave-first", false, "leave the group first (setpgid(0, 0))")
	port := flags.Int("port", 0, "loopback port; 0 does not listen")
	witnessDir := flags.String("witness", "", "directory of the witness lock files")
	viaSession := flags.Bool("via-session", false, "start the joiner as a child of this process (a session leader) and wait")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *viaSession {
		exe, err := os.Executable()
		if err != nil {
			return 1
		}
		inner := exec.Command(exe, ownerJoinerArg, "-pgid", strconv.Itoa(*pgid), "-port", strconv.Itoa(*port), "-witness", *witnessDir)
		inner.Env = []string{}
		inner.Stdout = os.Stdout
		inner.Stderr = os.Stderr
		if err := inner.Run(); err != nil {
			return 1
		}
		return 0
	}
	held, err := holdWitness(*witnessDir, "joiner")
	if err != nil {
		fmt.Fprintln(os.Stderr, "joiner:", err)
		return 1
	}
	defer func() { _ = held.Close() }()
	if *leaveFirst {
		if err := syscall.Setpgid(0, 0); err != nil {
			say("joiner leave=%s", errnoName(err))
		}
	}
	if err := syscall.Setpgid(0, *pgid); err != nil {
		say("joiner setpgid=%s", errnoName(err))
	} else {
		say("joiner setpgid=ok")
	}
	if *port == 0 {
		time.Sleep(testChildLifetime)
		return exitTestChildLifetime
	}
	listener, err := listenRetry(modeLoopback4, *port, false, 5*time.Second)
	if err != nil {
		say("joiner bind failed")
		time.Sleep(testChildLifetime)
		return exitTestChildLifetime
	}
	say("joiner bound")
	serveImpostor(listener, http.StatusOK, "joiner")
	time.Sleep(testChildLifetime)
	return exitTestChildLifetime
}

// serveImpostor answers every request on listener with status, printing
// "<name> got token" for a request with the token and "<name> accepted" for
// every connection.
func serveImpostor(listener net.Listener, status int, name string) {
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hasToken(r) {
				say("%s got token", name)
			}
			w.WriteHeader(status)
			fmt.Fprintln(w, name)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				say("%s accepted", name)
			}
		},
	}
	go func() { _ = server.Serve(listener) }()
}

// errnoName is the name of the errno in err ("EPERM"), or "error".
func errnoName(err error) string {
	var errno syscall.Errno
	switch {
	case errors.As(err, &errno) && errno == syscall.EPERM:
		return "EPERM"
	case errors.As(err, &errno) && errno == syscall.EADDRINUSE:
		return "EADDRINUSE"
	case errors.As(err, &errno):
		return "errno" + strconv.Itoa(int(errno))
	}
	return "error"
}

// ownerImpostorMain is the owner-test-impostor role: it listens on the port in
// -mode (with SO_REUSEPORT if -reuseport), prints "impostor uid=<uid>
// bound" or "impostor uid=<uid> bind=<errno>", and answers every request
// with -status.
func ownerImpostorMain(args []string) int {
	flags := flag.NewFlagSet(ownerImpostorArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port")
	mode := flags.String("mode", string(modeLoopback4), "how to bind")
	reusePort := flags.Bool("reuseport", false, "with SO_REUSEPORT")
	status := flags.Int("status", http.StatusOK, "status of every answer")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	listener, err := rawListen(listenMode(*mode), *port, *reusePort)
	if err != nil {
		say("impostor uid=%d bind=%s", os.Getuid(), errnoName(err))
		time.Sleep(testChildLifetime)
		return exitTestChildLifetime
	}
	say("impostor uid=%d bound", os.Getuid())
	serveImpostor(listener, *status, "impostor")
	time.Sleep(testChildLifetime)
	return exitTestChildLifetime
}

// ownerHubMain is the owner-test-hub role: like the hub, it starts the child
// (owner-test-child with the arguments after the flags) with StartExec and
// catches SIGINT and SIGHUP, printing "hub got <signal>" for each. It prints
// "hub ready" once the child is ready, and stops the child when a line
// "stop" comes on stdin, printing "hub stopped err=<nil or the error>".
func ownerHubMain(args []string) int {
	flags := flag.NewFlagSet(ownerHubArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port of the child")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		for sig := range signals {
			say("hub got %s", sig)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		say("hub error")
		return 1
	}
	spec := ExecSpec{Path: exe, Args: append([]string{ownerChildArg, "-port", strconv.Itoa(*port)}, flags.Args()...), Env: Env{}, Port: *port}
	up, err := StartExec(context.Background(), spec, Options{ReadyPath: "/ready", ReadyTimeout: 20 * time.Second, StopGrace: 5 * time.Second, Output: os.Stdout})
	if err != nil {
		say("hub start failed")
		fmt.Fprintln(os.Stderr, "hub:", err)
		return 1
	}
	say("hub ready")
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		if lines.Text() == "stop" {
			break
		}
	}
	say("hub stopped err=%v", up.Stop(context.Background()))
	return 0
}

// ownerCheckerMain is the owner-test-checker role: it starts owner-test-child
// on -port with StartExec (the child stays alive when its listen fails) and
// prints "checker start=ok" or "checker start=<stage> reason=<reason>". After
// a start that worked, it sends one request with the dummy token through
// Dial and prints "checker answer=<body>" or "checker request failed", then
// stops the child.
func ownerCheckerMain(args []string) int {
	flags := flag.NewFlagSet(ownerCheckerArg, flag.ContinueOnError)
	port := flags.Int("port", 0, "loopback port of the child")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		say("checker error")
		return 1
	}
	spec := ExecSpec{Path: exe, Args: []string{ownerChildArg, "-port", strconv.Itoa(*port), "-keep-on-bind-failure"}, Env: Env{}, Port: *port}
	up, err := StartExec(context.Background(), spec, Options{ReadyPath: "/ready", ReadyTimeout: 10 * time.Second, StopGrace: 5 * time.Second, Output: os.Stderr})
	if err != nil {
		var startErr *StartError
		var ownerErr *OwnerError
		switch {
		case errors.As(err, &startErr) && errors.As(err, &ownerErr):
			say("checker start=%s reason=%s", startErr.Stage, ownerErr.Reason)
		case errors.As(err, &startErr):
			say("checker start=%s", startErr.Stage)
		default:
			say("checker start=error")
		}
		return 0
	}
	say("checker start=ok")
	defer func() { _ = up.Stop(context.Background()) }()
	status, body, err := requestThrough(up)
	if err != nil {
		say("checker request failed")
		return 0
	}
	say("checker answer=%d %s", status, strings.TrimSpace(body))
	return 0
}
