package relay

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// hubRoleArg is the first argument of the hub role of this package's tests.
const hubRoleArg = "relay-test-hub"

// Files in the directory of -role-dir.
const (
	// roleStartsFile gets one JSON line (roleStart) per start of the role.
	roleStartsFile = "starts"
	// roleTermPrefix + pid is created when the role gets SIGTERM.
	roleTermPrefix = "sigterm-"
)

// roleLifetime bounds the life of a role that nobody stops.
const roleLifetime = 10 * time.Minute

// roleStart is what the role records when it starts, before it waits for
// anything.
type roleStart struct {
	PID int `json:"pid"`
	// Pgrp is the process group of the role: its own pid when it was
	// started with Setsid.
	Pgrp int `json:"pgrp"`
	// LockHeld: flock(LOCK_EX|LOCK_NB) on fd 3 succeeded, which it does
	// for the description that holds the lock (and for a file without a
	// lock). LockSame: fd 3 is the file at -role-lock (device and inode).
	LockHeld bool `json:"lockHeld"`
	LockSame bool `json:"lockSame"`
	// ConfigSHA256 is the SHA-256 of what came on stdin ("" with
	// -role-no-stdin).
	ConfigSHA256 string   `json:"configSHA256"`
	Args         []string `json:"args"`
	Dir          string   `json:"dir"`
	Env          []string `json:"env"`
}

// hubRoleMain is the hub of this package's tests. The relay starts it as
// HubCommand plus the flags of the hub, so it accepts both its own flags
// (-role-*, set in HubCommand) and the hub's.
//
// It closes its stdin without reading it (with -role-close-stdin), records
// its start (roleStart) in <-role-dir>/starts, waits until the
// file -role-after exists (if given), copies the file -role-log to stderr
// (hub.log), leaves a socket that nobody listens on at --socket (with
// -role-leave-socket), and then, by -role-mode:
//
//   - ready: listens on --socket and answers the health with status ok and
//     --key (503 "stopping" with -role-503), until SIGTERM (exit 0) or the
//     end of its life (exit 3).
//   - exit: exits with -role-exit.
//   - signal: kills itself with SIGKILL.
//   - hang: never becomes ready; with -role-503 it listens and answers 503.
//
// SIGTERM, at any time, creates <-role-dir>/sigterm-<pid> and ends the role
// with -role-exit (0 in mode ready), unless -role-ignore-term.
func hubRoleMain(args []string) int {
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)

	flags := flag.NewFlagSet(hubRoleArg, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	roleDir := flags.String("role-dir", "", "directory of the records")
	mode := flags.String("role-mode", "ready", "ready, exit, signal or hang")
	exitCode := flags.Int("role-exit", 0, "exit code")
	after := flags.String("role-after", "", "wait until this file exists")
	logFrom := flags.String("role-log", "", "copy this file to stderr")
	answer503 := flags.Bool("role-503", false, "answer the health with 503")
	ignoreTerm := flags.Bool("role-ignore-term", false, "live on after SIGTERM")
	noStdin := flags.Bool("role-no-stdin", false, "do not read stdin")
	lockPath := flags.String("role-lock", "", "the lock file that fd 3 should be")
	leaveSocket := flags.Bool("role-leave-socket", false, "leave a dead socket at --socket before acting")
	closeStdin := flags.Bool("role-close-stdin", false, "close stdin at once, without reading it")

	_ = flags.String("config", "", "")
	configStdin := flags.Bool("config-stdin", false, "")
	_ = flags.String("config-sha256", "", "")
	name := flags.String("name", "", "")
	key := flags.String("key", "", "")
	socket := flags.String("socket", "", "")
	lockFD := flags.Int("lock-fd", -1, "")
	// The state directory of an M3 hub (docs/dev/design/m3-lifecycle/ §5.2).
	// The role writes no records; the tests read the flag in Args.
	_ = flags.String("state-dir", "", "")
	if err := flags.Parse(args); err != nil || *roleDir == "" {
		fmt.Fprintln(os.Stderr, "relay-test-hub: invalid flags")
		return 2
	}

	if *closeStdin {
		_ = os.Stdin.Close()
	}
	rec := roleStart{PID: os.Getpid(), Pgrp: syscall.Getpgrp(), Args: args, Env: os.Environ()}
	rec.Dir, _ = os.Getwd()
	if *configStdin && !*noStdin && !*closeStdin {
		data, _ := io.ReadAll(os.Stdin)
		sum := sha256.Sum256(data)
		rec.ConfigSHA256 = hex.EncodeToString(sum[:])
	}
	if *lockFD >= 0 {
		// No *os.File: its finalizer could close the descriptor.
		rec.LockHeld = syscall.Flock(*lockFD, syscall.LOCK_EX|syscall.LOCK_NB) == nil
		var fdStat, pathStat syscall.Stat_t
		if syscall.Fstat(*lockFD, &fdStat) == nil && syscall.Stat(*lockPath, &pathStat) == nil {
			rec.LockSame = fdStat.Dev == pathStat.Dev && fdStat.Ino == pathStat.Ino
		}
	}
	line, _ := json.Marshal(rec)
	if err := appendFile(filepath.Join(*roleDir, roleStartsFile), append(line, '\n')); err != nil {
		fmt.Fprintln(os.Stderr, "relay-test-hub: cannot record the start")
		return 2
	}

	onTerm := func() (int, bool) {
		_ = os.WriteFile(filepath.Join(*roleDir, fmt.Sprintf("%s%d", roleTermPrefix, os.Getpid())), nil, 0o600)
		return *exitCode, !*ignoreTerm
	}
	deadline := time.After(roleLifetime)

	if *after != "" {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
	wait:
		for {
			if _, err := os.Stat(*after); err == nil {
				break wait
			}
			select {
			case <-term:
				if code, end := onTerm(); end {
					return code
				}
			case <-deadline:
				return 3
			case <-tick.C:
			}
		}
	}
	if *logFrom != "" {
		if data, err := os.ReadFile(*logFrom); err == nil {
			_, _ = os.Stderr.Write(data)
		}
	}
	if *leaveSocket {
		// A socket file that nobody listens on, as a hub that died leaves.
		l, err := net.Listen("unix", *socket)
		if err != nil {
			fmt.Fprintln(os.Stderr, "relay-test-hub: cannot listen")
			return 2
		}
		l.(*net.UnixListener).SetUnlinkOnClose(false)
		_ = l.Close()
	}

	switch *mode {
	case "exit":
		return *exitCode
	case "signal":
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	case "ready", "hang":
	default:
		fmt.Fprintln(os.Stderr, "relay-test-hub: unknown mode")
		return 2
	}

	if *mode == "ready" || *answer503 {
		listener, err := net.Listen("unix", *socket)
		if err != nil {
			fmt.Fprintln(os.Stderr, "relay-test-hub: cannot listen")
			return 2
		}
		defer func() { _ = listener.Close() }()
		status := http.StatusOK
		health := hub.Health{Status: hub.HealthOK, Name: *name, PID: os.Getpid(), Key: *key}
		if *answer503 || *mode == "hang" {
			status, health.Status = http.StatusServiceUnavailable, hub.HealthStopping
		}
		server := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(health)
			}),
			ReadHeaderTimeout: 10 * time.Second,
			ErrorLog:          log.New(io.Discard, "", 0),
		}
		go func() { _ = server.Serve(listener) }()
		if *mode == "ready" {
			fmt.Fprintf(os.Stderr, "time=%s level=INFO msg=\"hub is ready\"\n", time.Now().Format(time.RFC3339))
		}
	}
	for {
		select {
		case <-term:
			if code, end := onTerm(); end {
				return code
			}
		case <-deadline:
			return 3
		}
	}
}

// appendFile appends data to the file at path in one write.
func appendFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
