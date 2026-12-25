package upstream

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The values stand in for secrets. Whatever prints an Env must not show them.
var secretEnv = Env{
	"GITHUB_TOKEN=github_pat_dummyA1",
	"PLAIN=visible-value",
	"WITH_EQUALS=a=b=c",
	"EMPTY=",
	"no-name-only-a-value",
	"=value-without-a-name",
}

var secretEnvValues = []string{
	"github_pat_dummyA1", "visible-value", "a=b=c", "b=c",
	"no-name-only-a-value", "value-without-a-name",
}

var secretEnvNames = []string{"GITHUB_TOKEN", "PLAIN", "WITH_EQUALS", "EMPTY", invalidEnvName, invalidEnvName}

func requireNoEnvValues(t *testing.T, what, text string) {
	t.Helper()
	for _, value := range secretEnvValues {
		if strings.Contains(text, value) {
			t.Errorf("%s shows the value %q: %s", what, value, text)
		}
	}
	for _, name := range []string{"GITHUB_TOKEN", "PLAIN", "WITH_EQUALS", "EMPTY"} {
		if !strings.Contains(text, name) {
			t.Errorf("%s does not show the name %q: %s", what, name, text)
		}
	}
}

func TestEnvFormatShowsNamesOnly(t *testing.T) {
	t.Parallel()
	spec := ExecSpec{Path: "/bin/example", Env: secretEnv, Port: 1}
	type wrapper struct {
		Env  Env
		Spec ExecSpec
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%10v"} {
		requireNoEnvValues(t, "fmt "+format, fmt.Sprintf(format, secretEnv))
		requireNoEnvValues(t, "fmt "+format+" of a spec", fmt.Sprintf(format, spec))
		requireNoEnvValues(t, "fmt "+format+" of a pointer to a spec", fmt.Sprintf(format, &spec))
		requireNoEnvValues(t, "fmt "+format+" of a nested value", fmt.Sprintf(format, wrapper{Env: secretEnv, Spec: spec}))
	}
	// Not covered, and not coverable with a slice type: a pointer to a spec
	// that is nested in another value, printed with a verb that pointers do
	// not have (%s, %q, %d). fmt reports the bad verb by printing the pointee
	// with all methods switched off, values included. See the comment on Env.
	requireNoEnvValues(t, "fmt.Sprint", fmt.Sprint(secretEnv))
	requireNoEnvValues(t, "fmt.Sprintln", fmt.Sprintln("env:", secretEnv))

	if got, want := fmt.Sprintf("%v", secretEnv), fmt.Sprintf("%v", secretEnvNames); got != want {
		t.Errorf("%%v = %s, want %s", got, want)
	}
	if got, want := fmt.Sprintf("%v", Env(nil)), "[]"; got != want {
		t.Errorf("%%v of a nil Env = %s, want %s", got, want)
	}
}

func TestEnvLogValueShowsNamesOnly(t *testing.T) {
	t.Parallel()
	spec := ExecSpec{Path: "/bin/example", Env: secretEnv, Port: 1}
	handlers := map[string]func(*bytes.Buffer) slog.Handler{
		"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
		"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
	}
	for name, newHandler := range handlers {
		var buf bytes.Buffer
		logger := slog.New(newHandler(&buf))
		logger.Info("env", "env", secretEnv)
		logger.Info("grouped", slog.Group("upstream", slog.Any("env", secretEnv)))
		logger.Info("spec", "spec", spec)
		logger.With("env", secretEnv).Info("with")
		requireNoEnvValues(t, "slog "+name, buf.String())
	}
}

func TestEnvMarshalJSONShowsNamesOnly(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(secretEnv)
	if err != nil {
		t.Fatal(err)
	}
	requireNoEnvValues(t, "json.Marshal", string(data))
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		t.Fatalf("not a JSON array of strings: %s", data)
	}
	if fmt.Sprint(names) != fmt.Sprint(secretEnvNames) {
		t.Errorf("json.Marshal = %s, want the names %q", data, secretEnvNames)
	}

	spec := ExecSpec{Path: "/bin/example", Env: secretEnv, Port: 1}
	data, err = json.Marshal(map[string]any{"spec": spec, "pointer": &spec, "env": secretEnv})
	if err != nil {
		t.Fatal(err)
	}
	requireNoEnvValues(t, "json.Marshal of a spec", string(data))

	if data, err := json.Marshal(Env(nil)); err != nil || string(data) != "[]" {
		t.Errorf("json.Marshal of a nil Env = %s, %v; want []", data, err)
	}
}

// Not parallel: the connections of other tests use ports of the same range
// for a moment, which would make "the port is free again" fail now and then.
func TestPickLoopbackPort(t *testing.T) {
	var lastErr error
	for range 3 { // other test processes of the same run can still get in the way
		port, err := PickLoopbackPort()
		if err != nil {
			t.Fatal(err)
		}
		if port < 1 || port > 65535 {
			t.Fatalf("port = %d", port)
		}
		// The port was released again.
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			_ = listener.Close()
			return
		}
		lastErr = err
	}
	t.Fatalf("cannot listen on a picked port: %v", lastErr)
}

func TestStageString(t *testing.T) {
	t.Parallel()
	// The numbers are part of the contract (docs/dev/design/m1-hub/ §2.2).
	want := map[Stage]string{
		1: "preflight", 2: "spawn", 3: "port", 4: "ready", 5: "exited", 6: "owner", 7: "record",
		0: "stage(0)", 8: "stage(8)",
	}
	for stage, name := range want {
		if got := stage.String(); got != name {
			t.Errorf("Stage(%d).String() = %q, want %q", int(stage), got, name)
		}
	}
	if StagePreflight != 1 || StageSpawn != 2 || StagePort != 3 || StageReady != 4 || StageExited != 5 || StageOwner != 6 || StageRecord != 7 {
		t.Error("the Stage constants do not have the values of the contract")
	}
}

func TestStartError(t *testing.T) {
	t.Parallel()
	cause := &ExitError{Code: 2}
	err := error(&StartError{Stage: StageExited, Err: cause})
	if got, want := err.Error(), "upstream exited before it was ready: process exited with code 2"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr != cause {
		t.Errorf("errors.As does not find the *ExitError in %v", err)
	}
	if errors.Is(err, ErrLeftBehind) {
		t.Errorf("a plain *StartError wraps ErrLeftBehind")
	}

	// What a failed cleanup returns: both are found.
	joined := errors.Join(err, fmt.Errorf("upstream process (pid 123): %w", ErrLeftBehind))
	var startErr *StartError
	if !errors.As(joined, &startErr) || startErr.Stage != StageExited {
		t.Errorf("errors.As does not find the *StartError in %v", joined)
	}
	if !errors.Is(joined, ErrLeftBehind) {
		t.Errorf("errors.Is does not find ErrLeftBehind in %v", joined)
	}

	for stage := StagePreflight; stage < StageRecord; stage++ {
		message := (&StartError{Stage: stage, Err: errors.New("cause")}).Error()
		if !strings.HasPrefix(message, "upstream ") || !strings.HasSuffix(message, ": cause") {
			t.Errorf("Error() of %v = %q", stage, message)
		}
		if bare := (&StartError{Stage: stage}).Error(); strings.Contains(bare, "nil") || strings.HasSuffix(bare, ": ") {
			t.Errorf("Error() of %v without a cause = %q", stage, bare)
		}
	}
}

// The cause of StageRecord comes from the caller's OnSpawn: its text stays
// out of the message, alone and joined with ErrLeftBehind, while errors.Is
// and errors.As still find it.
func TestStartErrorOfRecordHidesTheCause(t *testing.T) {
	t.Parallel()
	const secretText = "github_pat_dummyRecord /private/state/dir"
	cause := errors.New(secretText)
	const want = "upstream process could not be recorded"
	single := error(&StartError{Stage: StageRecord, Err: cause})
	joined := errors.Join(single, fmt.Errorf("upstream process (pid 123): %w", ErrLeftBehind))
	for _, err := range []error{single, joined} {
		message := err.Error()
		if !strings.HasPrefix(message, want) || strings.Contains(message, secretText) {
			t.Errorf("Error() = %q, want %q without the text of the cause", message, want)
		}
		if !errors.Is(err, cause) {
			t.Errorf("errors.Is does not find the cause in %v", err)
		}
		var startErr *StartError
		if !errors.As(err, &startErr) || startErr.Stage != StageRecord || !errors.Is(startErr.Err, cause) {
			t.Errorf("errors.As does not find the *StartError of StageRecord in %v", err)
		}
	}
	if got := single.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(joined, ErrLeftBehind) {
		t.Errorf("errors.Is does not find ErrLeftBehind in %v", joined)
	}
	if got := (&StartError{Stage: StageRecord}).Error(); got != want {
		t.Errorf("Error() without a cause = %q, want %q", got, want)
	}
}

func TestExitErrorMessage(t *testing.T) {
	t.Parallel()
	if got, want := (&ExitError{Code: 0}).Error(), "process exited with code 0"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := (&ExitError{Code: -1, Signal: "killed"}).Error(), "process terminated by signal: killed"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got := exitErrorFromState(nil); got.Code != -1 || got.Signal != "" {
		t.Errorf("exitErrorFromState(nil) = %+v, want code -1 and no signal", got)
	}
}

func TestOutputWriterKeepsReadingWhenTheSinkFails(t *testing.T) {
	t.Parallel()
	w := &outputWriter{w: failingWriter{}}
	if n, err := w.Write([]byte("abc")); n != 3 || err != nil {
		t.Errorf("Write = %d, %v; want 3, nil (an error would make os/exec close the pipe of the upstream)", n, err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("sink failed") }

func TestWaitReadyPrefersContextOverExit(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	exited := make(chan struct{})
	close(exited)
	target := "http://127.0.0.1:" + strconv.Itoa(pickPort(t)) + "/ready"
	outcome, err := waitReady(ctx, target, true, time.Minute, exited)
	if outcome != readyCanceled || !errors.Is(err, context.Canceled) {
		t.Errorf("waitReady = %v, %v; want readyCanceled and context.Canceled", outcome, err)
	}
}

func TestWaitReadyNoticesExit(t *testing.T) {
	t.Parallel()
	// Something answers on the port, but the process is gone: not ready (§5.1).
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	exited := make(chan struct{})
	time.AfterFunc(200*time.Millisecond, func() { close(exited) })

	began := time.Now()
	// Connections are accepted by the kernel but never answered, so each
	// attempt would take readyAttemptTimeout if the exit did not end it.
	outcome, err := waitReady(context.Background(), "http://"+listener.Addr().String()+"/ready", true, time.Minute, exited)
	if outcome != readyExited || err != nil {
		t.Errorf("waitReady = %v, %v; want readyExited", outcome, err)
	}
	if elapsed := time.Since(began); elapsed > readyAttemptTimeout {
		t.Errorf("waitReady took %v to notice the exit", elapsed)
	}
}

// What the other side sends instead of HTTP must not show up in the error:
// it is output of the child.
func TestWaitReadyErrorHasNoPeerBytes(t *testing.T) {
	t.Parallel()
	const garbage = "NOT-HTTP-github_pat_dummyA1"
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(garbage + " and more\r\n\r\n"))
			_ = conn.Close()
		}
	}()

	const readyPath = "/ready-path-from-the-config"
	outcome, err := waitReady(context.Background(), "http://"+listener.Addr().String()+readyPath, true, 300*time.Millisecond, make(chan struct{}))
	if outcome != readyTimedOut || err == nil {
		t.Fatalf("waitReady = %v, %v; want readyTimedOut and the error of the last attempt that ended in time", outcome, err)
	}
	for _, value := range []string{garbage, "NOT-HTTP", readyPath, listener.Addr().String()} {
		if strings.Contains(err.Error(), value) {
			t.Errorf("the error contains %q: %v", value, err)
		}
	}
}

func TestReadyFailureWording(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("Get %q: %w", "http://127.0.0.1:1/secret-path", context.DeadlineExceeded), "the readiness request timed out"},
		// A dial whose limit passes may return the deadline of the poller
		// before ctx has ended: still a timeout, not an invalid response.
		{&net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}, "the readiness request timed out"},
		{context.Canceled, "the readiness request was canceled"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, "the readiness request failed: " + syscall.ECONNREFUSED.Error()},
		{errors.New(`malformed HTTP response "secret"`), "the readiness request got no valid HTTP response"},
	}
	for _, tt := range tests {
		if got := readyFailure(tt.err).Error(); got != tt.want {
			t.Errorf("readyFailure(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

// A request that succeeds does not make a process ready that has exited: the
// answer came from somebody else on its port (§5.1). The request here itself
// reports the exit and then succeeds, so nothing but the check after a
// successful request can turn that into readyExited.
func TestWaitReadyChecksTheExitAfterASuccessfulRequest(t *testing.T) {
	t.Parallel()
	exited := make(chan struct{})
	attempts := 0
	attempt := func(context.Context, time.Duration) error {
		attempts++
		close(exited)
		return nil
	}
	outcome, err := waitReadyWith(context.Background(), attempt, time.Minute, exited)
	if outcome != readyExited || err != nil {
		t.Errorf("waitReadyWith = %v, %v; want readyExited (%v)", outcome, err, readyExited)
	}
	if attempts != 1 {
		t.Errorf("%d requests were sent, want 1", attempts)
	}
}

// The timeout ends the attempt in flight. That attempt says nothing about the
// upstream, so the error on readyTimedOut is that of the last attempt that
// ended in time: the cause (here a status) is not lost. Only without such an
// attempt is the error that of the cut one. An attempt that succeeds after the
// timeout still makes the upstream ready. The attempts are stand-ins, and an
// attempt that waits for its limit (the rest of the timeout) ends no earlier
// than the timeout, so whether it ends after the timeout does not depend on
// the speed of the machine; the earlier attempts return at once and must be
// over within the timeout (checked below). CI once lost the status this way
// (PR #32, run 46663876946).
func TestWaitReadyKeepsTheCauseWhenTheTimeoutCutsAnAttempt(t *testing.T) {
	t.Parallel()
	errStatus := errors.New("the readiness request was answered with status 401")
	errRefused := errors.New("the readiness request failed: connection refused")
	errCut := errors.New("the readiness request timed out")
	// answer returns its error at once; cut waits for its limit (the rest of
	// the timeout) and then reports the timeout, like a request in flight.
	answer := func(err error) func(context.Context, time.Duration) error {
		return func(context.Context, time.Duration) error { return err }
	}
	cut := func(ctx context.Context, limit time.Duration) error {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
		return errCut
	}
	// late succeeds when its limit (the rest of the timeout) has passed:
	// an answer that comes in after the timeout. It still counts as ready.
	late := func(ctx context.Context, limit time.Duration) error {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case <-timer.C:
			return nil
		case <-ctx.Done():
			return errCut
		}
	}

	tests := []struct {
		name        string
		attempts    []func(context.Context, time.Duration) error // the last one repeats
		wantOutcome readyOutcome
		want        error
	}{
		{"a status, then cut", []func(context.Context, time.Duration) error{answer(errStatus), cut}, readyTimedOut, errStatus},
		{"a status, then refused, then cut", []func(context.Context, time.Duration) error{answer(errStatus), answer(errRefused), cut}, readyTimedOut, errRefused},
		{"cut without an earlier attempt", []func(context.Context, time.Duration) error{cut}, readyTimedOut, errCut},
		// Only results that are not ready are dropped after the timeout.
		{"a status, then success after the timeout", []func(context.Context, time.Duration) error{answer(errStatus), late}, readyOK, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			const timeout = time.Second
			began := time.Now()
			calls := 0
			attempt := func(ctx context.Context, limit time.Duration) error {
				// Every attempt before the last one must be over before the
				// timeout, or the case does not test what it says.
				if calls < len(tt.attempts)-1 && time.Since(began) >= timeout {
					t.Errorf("attempt %d started after the timeout (machine too slow for this case)", calls+1)
				}
				f := tt.attempts[min(calls, len(tt.attempts)-1)]
				calls++
				return f(ctx, limit)
			}
			outcome, err := waitReadyWith(context.Background(), attempt, timeout, make(chan struct{}))
			if outcome != tt.wantOutcome || !errors.Is(err, tt.want) {
				t.Errorf("waitReadyWith = %v, %v; want %v and %v", outcome, err, tt.wantOutcome, tt.want)
			}
			if calls < len(tt.attempts) {
				t.Errorf("%d attempts, want at least %d (the last one ending after the timeout)", calls, len(tt.attempts))
			}
		})
	}
}

// writeProcStat makes <dir>/<pid>/stat the way Linux shows a process.
func writeProcStat(t *testing.T, dir string, pid int, state byte, pgrp int) {
	t.Helper()
	procDir := filepath.Join(dir, strconv.Itoa(pid))
	if err := os.Mkdir(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stat := fmt.Sprintf("%d (some (odd) name) %c 1 %d %d 0 -1 4194560 100", pid, state, pgrp, pgrp)
	if err := os.WriteFile(filepath.Join(procDir, "stat"), []byte(stat), 0o644); err != nil {
		t.Fatal(err)
	}
}

// linuxGroupEmpty decides, on Linux, whether a group that still answers
// signal 0 holds only zombies. Whenever it cannot tell, the answer must not
// be "nothing is left". The directory stands in for /proc, so this runs on
// macOS too.
func TestLinuxGroupEmpty(t *testing.T) {
	t.Parallel()
	const pgid = 4200

	// base has two processes of other groups and the entries of /proc that
	// are not processes.
	base := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		writeProcStat(t, dir, 1, 'S', 1)
		writeProcStat(t, dir, 77, 'Z', 76)
		if err := os.Mkdir(filepath.Join(dir, "self"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "uptime"), []byte("1 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	tests := []struct {
		name        string
		prepare     func(t *testing.T, dir string)
		wantRunning int
		wantZombies int
		wantOK      bool // of linuxGroupMembers
		wantEmpty   bool
	}{
		{
			// The group exists (it answered signal 0), yet /proc shows none
			// of it: hidden, or gone a moment ago. Not "empty".
			name:    "no member shows up",
			prepare: func(*testing.T, string) {},
			wantOK:  true,
		},
		{
			name: "only zombies",
			prepare: func(t *testing.T, dir string) {
				writeProcStat(t, dir, 4201, 'Z', pgid)
				writeProcStat(t, dir, 4202, 'X', pgid)
			},
			wantZombies: 2,
			wantOK:      true,
			wantEmpty:   true,
		},
		{
			name: "a running member among zombies",
			prepare: func(t *testing.T, dir string) {
				writeProcStat(t, dir, 4201, 'Z', pgid)
				writeProcStat(t, dir, 4202, 'S', pgid)
			},
			wantRunning: 1,
			wantZombies: 1,
			wantOK:      true,
		},
		{
			name: "a process that went away meanwhile is not counted",
			prepare: func(t *testing.T, dir string) {
				writeProcStat(t, dir, 4201, 'Z', pgid)
				// The directory is still listed, the stat file is gone.
				if err := os.Mkdir(filepath.Join(dir, "4300"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantZombies: 1,
			wantOK:      true,
			wantEmpty:   true,
		},
		{
			name: "a stat file that cannot be read may hide a member",
			prepare: func(t *testing.T, dir string) {
				writeProcStat(t, dir, 4201, 'Z', pgid)
				// Reading a directory fails with something other than "does
				// not exist", like a /proc that denies access does (and unlike
				// a mode of 000, this also fails for root).
				if err := os.MkdirAll(filepath.Join(dir, "4300", "stat"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantOK: false,
		},
		{
			name: "a stat file that cannot be parsed may hide a member",
			prepare: func(t *testing.T, dir string) {
				writeProcStat(t, dir, 4201, 'Z', pgid)
				if err := os.Mkdir(filepath.Join(dir, "4300"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "4300", "stat"), []byte("garbage"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := base(t)
			tt.prepare(t, dir)
			running, zombies, ok := linuxGroupMembers(dir, pgid)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && (running != tt.wantRunning || zombies != tt.wantZombies) {
				t.Errorf("running, zombies = %d, %d; want %d, %d", running, zombies, tt.wantRunning, tt.wantZombies)
			}
			if empty, answer := linuxGroupEmpty(dir, pgid); empty != tt.wantEmpty {
				t.Errorf("linuxGroupEmpty = %v (%s), want %v", empty, answer, tt.wantEmpty)
			}
		})
	}

	t.Run("a directory that cannot be listed", func(t *testing.T) {
		t.Parallel()
		if empty, answer := linuxGroupEmpty(filepath.Join(t.TempDir(), "missing"), pgid); empty {
			t.Errorf("linuxGroupEmpty = true (%s) for a directory that does not exist", answer)
		}
	})
}

func TestParseProcStat(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		data  string
		state byte
		pgrp  int
		ok    bool
	}{
		{"running", "4242 (upstream.test) S 1 4200 4200 0 -1 4194560 100", 'S', 4200, true},
		{"zombie", "4243 (upstream.test) Z 1 4200 4200 0 -1 4227084 0", 'Z', 4200, true},
		{"comm with spaces and parentheses", "77 (a) b (c) R) R 1 76 76 0", 'R', 76, true},
		{"no comm", "77 R 1 76", 0, 0, false},
		{"too short", "77 (x) R 1", 0, 0, false},
		{"group is not a number", "77 (x) R 1 abc 76", 0, 0, false},
		{"empty", "", 0, 0, false},
	}
	for _, tt := range tests {
		state, pgrp, ok := parseProcStat([]byte(tt.data))
		if state != tt.state || pgrp != tt.pgrp || ok != tt.ok {
			t.Errorf("%s: parseProcStat = %q, %d, %v; want %q, %d, %v", tt.name, state, pgrp, ok, tt.state, tt.pgrp, tt.ok)
		}
	}
}

// The readiness request must go to the same place as a forwarded request:
// the proxy of the hub puts the path of the configuration into URL.Path, so
// the request line carries URL.EscapedPath. The bytes are read from a raw
// listener, before any HTTP library could normalize them.
func TestReadyRequestLineMatchesTheProxy(t *testing.T) {
	t.Parallel()
	paths := []string{
		"/.well-known/oauth-protected-resource",
		"/a!b", "/a'b", "/a(b)", "/a*b", "/a[b]",
		"/a b",
		"/ä/日本",
		"/x!'()*[] é/y",
		"/x%zz", // config rejects "%"; here it is a plain character of the path
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = listener.Close() }()
			lines := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer func() { _ = conn.Close() }()
				line, err := bufio.NewReader(conn).ReadString('\n')
				if err != nil {
					lines <- "(no request line: " + err.Error() + ")"
					return
				}
				lines <- strings.TrimSuffix(line, "\r\n")
				_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			}()

			base := &url.URL{Scheme: "http", Host: listener.Addr().String()}
			outcome, err := waitReady(context.Background(), readyTarget(base, path), false, 10*time.Second, make(chan struct{}))
			if outcome != readyOK || err != nil {
				t.Fatalf("waitReady = %v, %v; want readyOK", outcome, err)
			}
			want := "GET " + (&url.URL{Path: path}).EscapedPath() + " HTTP/1.1"
			if got := <-lines; got != want {
				t.Errorf("request line = %q, want %q (what the proxy of the hub sends)", got, want)
			}
		})
	}
}
