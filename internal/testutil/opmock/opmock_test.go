package opmock_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// The tests below pin down what the mock does. Where that mirrors the real
// 1Password CLI, it is an ASSUMPTION that has not been compared with a real
// `op` yet (docs/dev/manual-test/ lists the checks):
//
//   - success: the value and a newline on stdout, nothing on stderr, exit 0
//   - failure: nothing on stdout, one line
//     "[ERROR] YYYY/MM/DD HH:MM:SS <message>" on stderr, exit 1
//   - the messages in opmock.Msg*

// Dummy values look like GitHub tokens but are far too short to be real ones.
const (
	refToken   = "op://Vault/Item/token"
	dummyToken = "github_pat_dummyA1"
)

// baseEnv is deliberately narrow: it has no directory that could hold a real
// `op` (Homebrew installs it in /opt/homebrew/bin or /usr/local/bin).
var baseEnv = []string{"PATH=/usr/bin:/bin"}

var errorLine = regexp.MustCompile(`^\[ERROR\] \d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} (.*)\n$`)

type result struct {
	stdout, stderr string
	code           int
}

// run executes the mock by absolute path and returns its output.
func run(t *testing.T, env []string, m *opmock.Mock, args ...string) result {
	t.Helper()
	cmd := exec.Command(m.Path(), args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatalf("run %q: %v", args, err)
	}
	return result{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

// wantOpError checks the assumed failure format of the real CLI.
func wantOpError(t *testing.T, got result, wantMsg string) {
	t.Helper()
	if got.code != opmock.ExitOpError {
		t.Errorf("exit code = %d, want %d", got.code, opmock.ExitOpError)
	}
	if got.stdout != "" {
		t.Errorf("stdout = %q, want empty", got.stdout)
	}
	match := errorLine.FindStringSubmatch(got.stderr)
	if match == nil {
		t.Fatalf("stderr = %q, want one line matching %s", got.stderr, errorLine)
	}
	if match[1] != wantMsg {
		t.Errorf("message = %q, want %q", match[1], wantMsg)
	}
}

func wantMisuse(t *testing.T, got result) {
	t.Helper()
	if got.code != opmock.ExitMockMisuse {
		t.Errorf("exit code = %d, want %d", got.code, opmock.ExitMockMisuse)
	}
	if got.stdout != "" {
		t.Errorf("stdout = %q, want empty", got.stdout)
	}
	if !strings.HasPrefix(got.stderr, "op mock: ") {
		t.Errorf("stderr = %q, want prefix %q", got.stderr, "op mock: ")
	}
}

func TestReadFromFixtures(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret("op://Vault/Other/token", "github_pat_dummyB2")

	got := run(t, m.Env(baseEnv), m, "read", refToken)
	if want := (result{stdout: dummyToken + "\n"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	for _, flag := range []string{"-n", "--no-newline"} {
		got = run(t, m.Env(baseEnv), m, "read", flag, refToken)
		if want := (result{stdout: dummyToken}); got != want {
			t.Errorf("%s: got %+v, want %+v", flag, got, want)
		}
	}
}

func TestSetSecretReplaces(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, "github_pat_dummyOld")
	m.SetSecret(refToken, dummyToken)
	if got := run(t, m.Env(baseEnv), m, "read", refToken); got.stdout != dummyToken+"\n" {
		t.Errorf("stdout = %q, want the value set last", got.stdout)
	}
}

func TestFixturesFileFormat(t *testing.T) {
	m := opmock.New(t)
	fixtures := filepath.Join(t.TempDir(), "fixtures.env")
	content := strings.Join([]string{
		"# comment lines and empty lines are ignored",
		"",
		"op://Vault/Item/with-equals=a=b c",
		"op://Vault/Item/otp?attribute=otp=123456",
		"op://Vault/Item/empty=",
		"op://Vault/Item/first=github_pat_dummyFirst",
		"op://Vault/Item/first=github_pat_dummySecond",
		"op://Vault/Item/last=no trailing newline",
	}, "\n")
	if err := os.WriteFile(fixtures, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := append(m.Env(baseEnv), "OP_MOCK_FIXTURES="+fixtures)

	for ref, want := range map[string]string{
		"op://Vault/Item/with-equals":       "a=b c",
		"op://Vault/Item/otp?attribute=otp": "123456",
		"op://Vault/Item/empty":             "",
		"op://Vault/Item/first":             "github_pat_dummyFirst",
		"op://Vault/Item/last":              "no trailing newline",
	} {
		got := run(t, env, m, "read", ref)
		if wantResult := (result{stdout: want + "\n"}); got != wantResult {
			t.Errorf("%s: got %+v, want %+v", ref, got, wantResult)
		}
	}

	// A reference that is only a prefix of an entry does not match.
	wantOpError(t, run(t, env, m, "read", "op://Vault/Item/with"), opmock.MsgNotFound("op://Vault/Item/with"))
}

func TestReadFromEnvironment(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, "github_pat_dummyFile")
	env := append(m.Env(baseEnv),
		// "/" becomes "__", every other character outside [A-Za-z0-9_] becomes "_".
		"OP_MOCK_VALUE__Vault__Item__token="+dummyToken,
		"OP_MOCK_VALUE__My_Vault__item_1__field_x=github_pat_dummyC3",
		"OP_MOCK_VALUE__Vault__Item__empty=",
	)

	for ref, want := range map[string]string{
		refToken:                       dummyToken, // wins over the fixtures file
		"op://My Vault/item-1/field.x": "github_pat_dummyC3",
		"op://Vault/Item/empty":        "",
	} {
		got := run(t, env, m, "read", ref)
		if wantResult := (result{stdout: want + "\n"}); got != wantResult {
			t.Errorf("%s: got %+v, want %+v", ref, got, wantResult)
		}
	}
}

// The way the hub will reach the mock: by name, through PATH.
func TestResolvesThroughPATH(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	env := m.Env(baseEnv)

	sh := func(script string, args ...string) string {
		t.Helper()
		cmd := exec.Command("/bin/sh", append([]string{"-c", script, "sh"}, args...)...)
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("sh -c %q: %v", script, err)
		}
		return string(out)
	}

	// Make sure the name leads to the mock before running it by name: first
	// without running anything, then as the shell sees it.
	m.RequireFirstInPath(t, pathOf(env))
	if got := strings.TrimSpace(sh("command -v op")); got != m.Path() {
		t.Fatalf("`op` resolves to %q, want %q", got, m.Path())
	}
	if got := sh(`op read "$1"`, refToken); got != dummyToken+"\n" {
		t.Errorf("stdout = %q, want %q", got, dummyToken+"\n")
	}
	if got := sh("op --version"); !regexp.MustCompile(`^\d+\.\d+\.\d+\n$`).MatchString(got) {
		t.Errorf("op --version = %q, want a bare version number", got)
	}
}

// pathOf returns the value of PATH in env.
func pathOf(env []string) string {
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			return value
		}
	}
	return ""
}

// Resolve tells which `op` a PATH leads to without running it. This is how a
// test notices that a real CLI would be found before the mock.
func TestResolve(t *testing.T) {
	m := opmock.New(t)
	empty, notExecutable, other := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(notExecutable, "op"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stands in for a real CLI that is installed on the machine.
	otherOp := filepath.Join(other, "op")
	if err := os.WriteFile(otherOp, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(empty, "op"), 0o755); err != nil { // a directory is not a command
		t.Fatal(err)
	}
	join := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }

	tests := []struct {
		name     string
		pathList string
		want     string
	}{
		{"mock first", join(m.BinDir(), other), m.Path()},
		{"mock after directories without a usable op", join(empty, notExecutable, m.BinDir(), other), m.Path()},
		// The dangerous order: something else is found before the mock.
		{"other first", join(other, m.BinDir()), otherOp},
		{"no op at all", join(empty, notExecutable), ""},
		{"empty PATH", "", ""},
	}
	for _, tt := range tests {
		got, ok := opmock.Resolve(tt.pathList)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: Resolve = %q, %v, want %q", tt.name, got, ok, tt.want)
		}
	}
	// What Env returns always leads to the mock, whatever the base holds.
	m.RequireFirstInPath(t, pathOf(m.Env([]string{"PATH=" + join(other, "/usr/bin", "/bin")})))
}

func TestNotFound(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	ref := "op://Vault/Missing/token"
	wantOpError(t, run(t, m.Env(baseEnv), m, "read", ref), opmock.MsgNotFound(ref))
	if got, want := opmock.MsgNotFound(ref), `could not read secret 'op://Vault/Missing/token': "Missing" isn't an item in the "Vault" vault`; got != want {
		t.Errorf("MsgNotFound = %q, want %q", got, want)
	}
}

func TestInvalidReference(t *testing.T) {
	m := opmock.New(t)
	// An invalid reference fails before the approval dialog would appear.
	m.SetDelay(30 * time.Second)
	for _, ref := range []string{"Vault/Item/token", "op://Vault/Item", "op://Vault//token"} {
		start := time.Now()
		wantOpError(t, run(t, m.Env(baseEnv), m, "read", ref), opmock.MsgInvalidReference(ref))
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Errorf("%s: took %v, want no delay", ref, elapsed)
		}
	}
}

func TestFail(t *testing.T) {
	for kind, wantMsg := range map[opmock.FailKind]string{
		opmock.FailDenied:   opmock.MsgDenied,
		opmock.FailTimeout:  opmock.MsgTimeout,
		opmock.FailNotFound: opmock.MsgNotFound(refToken),
		opmock.FailLocked:   opmock.MsgLocked,
	} {
		t.Run(string(kind), func(t *testing.T) {
			m := opmock.New(t)
			// The value exists: the failure comes from OP_MOCK_FAIL alone.
			m.SetSecret(refToken, dummyToken)
			m.SetFail(kind)
			got := run(t, m.Env(baseEnv), m, "read", refToken)
			wantOpError(t, got, wantMsg)
			if strings.Contains(got.stderr, dummyToken) {
				t.Error("stderr contains the secret value")
			}

			m.SetFail(opmock.FailNone)
			if got := run(t, m.Env(baseEnv), m, "read", refToken); got.code != 0 {
				t.Errorf("after FailNone: exit code = %d, want 0", got.code)
			}
		})
	}
}

func TestDelay(t *testing.T) {
	const delay = 400 * time.Millisecond
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetDelay(delay)

	start := time.Now()
	got := run(t, m.Env(baseEnv), m, "read", refToken)
	if elapsed := time.Since(start); elapsed < delay {
		t.Errorf("took %v, want at least %v", elapsed, delay)
	}
	if want := (result{stdout: dummyToken + "\n"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	// The delay comes first, then the failure: a dialog that times out.
	m.SetFail(opmock.FailTimeout)
	start = time.Now()
	got = run(t, m.Env(baseEnv), m, "read", refToken)
	if elapsed := time.Since(start); elapsed < delay {
		t.Errorf("with failure: took %v, want at least %v", elapsed, delay)
	}
	wantOpError(t, got, opmock.MsgTimeout)
}

// procLimit bounds every wait for a started `op`: far longer than the mock
// needs, so that only a broken mock meets it.
const procLimit = 30 * time.Second

// proc is an `op` started by a test, with its output in buffers (pipes, as a
// caller that captures the output has). One goroutine, started with the
// process, is the only one that waits for it; the cleanup kills the process
// and waits until that goroutine has reaped it.
type proc struct {
	cmd            *exec.Cmd
	stdout, stderr bytes.Buffer
	done           chan struct{}
	err            error
}

func startOp(t *testing.T, m *opmock.Mock, env []string, args ...string) *proc {
	t.Helper()
	p := &proc{done: make(chan struct{})}
	p.cmd = exec.Command(m.Path(), args...)
	p.cmd.Env = env
	p.cmd.Stdout, p.cmd.Stderr = &p.stdout, &p.stderr
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.err = p.cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(procLimit):
			t.Errorf("op %q was not reaped within %s of SIGKILL", args, procLimit)
		}
	})
	return p
}

// wait waits at most procLimit for the end and returns the output.
func (p *proc) wait(t *testing.T) result {
	t.Helper()
	select {
	case <-p.done:
		return result{p.stdout.String(), p.stderr.String(), p.cmd.ProcessState.ExitCode()}
	case <-time.After(procLimit):
		t.Fatalf("op did not end within %s", procLimit)
		return result{}
	}
}

// ended reports, without waiting, whether the process has ended.
func (p *proc) ended() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// requireSignaled waits at most procLimit and checks that the process died
// from sig.
func (p *proc) requireSignaled(t *testing.T, sig syscall.Signal) {
	t.Helper()
	got := p.wait(t)
	var exitErr *exec.ExitError
	if !errors.As(p.err, &exitErr) {
		t.Fatalf("Wait error = %v, want *exec.ExitError; %+v", p.err, got)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != sig {
		t.Errorf("process state = %v, want death by signal %v", exitErr.ProcessState, sig)
	}
	if got.stdout != "" {
		t.Errorf("stdout = %q, want empty", got.stdout)
	}
}

// gateEnv returns m.Env(baseEnv) with the variable name set to value.
func gateEnv(t *testing.T, m *opmock.Mock, name, value string) []string {
	t.Helper()
	env := m.Env(baseEnv)
	for i, kv := range env {
		if strings.HasPrefix(kv, name+"=") {
			env[i] = name + "=" + value
			return env
		}
	}
	t.Fatalf("Env() has no %s: %v", name, env)
	return nil
}

// readArgs are the two forms of `op read` that the gate tests run: the plain
// one and the one the `op` provider uses (internal/secret).
var readArgs = []struct {
	name    string
	args    []string
	newline string
}{
	{name: "plain", args: []string{"read", refToken}, newline: "\n"},
	{name: "no-newline", args: []string{"read", "--no-newline", refToken}},
}

// waitHeld waits until n calls of `op read` have been held at the gate.
func waitHeld(t *testing.T, m *opmock.Mock, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for m.GateWaits() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d calls were held at the gate", m.GateWaits(), n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestGate: `op read` is held at the gate (the record of GateWaits) and
// answers only after the test opens it. A mock that ignored the gate fails
// at waitHeld.
func TestGate(t *testing.T) {
	for _, ra := range readArgs {
		t.Run(ra.name, func(t *testing.T) {
			m := opmock.New(t)
			m.SetSecret(refToken, dummyToken)
			m.SetGate()
			env := m.Env(baseEnv)
			if !slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "OP_MOCK_GATE=") }) ||
				!slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "OP_MOCK_GATE_LOG=") }) ||
				!slices.Contains(env, "OP_MOCK_GATE_LIMIT=120") {
				t.Fatalf("Env() has no gate: %v", env)
			}
			if n := m.GateWaits(); n != 0 {
				t.Fatalf("GateWaits() = %d before any call, want 0", n)
			}
			p := startOp(t, m, env, ra.args...)
			waitHeld(t, m, 1)
			if p.ended() {
				t.Fatalf("op read ended before the gate was opened: %+v", p.wait(t))
			}
			m.OpenGate()
			if got, want := p.wait(t), (result{stdout: dummyToken + ra.newline}); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}

			// Open stays open: the next call answers at once, without being held.
			if got := run(t, env, m, ra.args...); got.code != 0 || got.stdout != dummyToken+ra.newline {
				t.Errorf("after the gate was opened: %+v", got)
			}
			if n := m.GateWaits(); n != 1 {
				t.Errorf("GateWaits() = %d, want 1: the call after the opening was held", n)
			}
		})
	}
}

// TestGateConcurrent: several calls are held at the same gate, each with its
// own record, and all of them answer once the gate opens.
func TestGateConcurrent(t *testing.T) {
	const n = 5
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetGate()
	env := m.Env(baseEnv)
	procs := make([]*proc, n)
	for i := range procs {
		procs[i] = startOp(t, m, env, readArgs[i%len(readArgs)].args...)
	}
	waitHeld(t, m, n)
	for i, p := range procs {
		if p.ended() {
			t.Fatalf("call %d ended before the gate was opened: %+v", i, p.wait(t))
		}
	}
	m.OpenGate()
	for i, p := range procs {
		if got, want := p.wait(t), (result{stdout: dummyToken + readArgs[i%len(readArgs)].newline}); got != want {
			t.Errorf("call %d: got %+v, want %+v", i, got, want)
		}
	}
	if got := m.GateWaits(); got != n {
		t.Errorf("GateWaits() = %d, want %d", got, n)
	}
	if got := len(m.ReadCalls()); got != n {
		t.Errorf("recorded %d calls, want %d", got, n)
	}
}

// TestGateFail: the failure of SetFail comes after the gate, as after a
// dialog that the user dismissed.
func TestGateFail(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetGate()
	m.SetFail(opmock.FailDenied)
	p := startOp(t, m, m.Env(baseEnv), "read", "--no-newline", refToken)
	waitHeld(t, m, 1)
	m.OpenGate()
	wantOpError(t, p.wait(t), opmock.MsgDenied)
}

// TestGateLimit: a gate that is never opened ends `op read` as a misuse of
// the mock once the limit has passed (here 1 second).
func TestGateLimit(t *testing.T) {
	for _, ra := range readArgs {
		t.Run(ra.name, func(t *testing.T) {
			m := opmock.New(t)
			m.SetSecret(refToken, dummyToken)
			m.SetGate()
			start := time.Now()
			got := startOp(t, m, gateEnv(t, m, "OP_MOCK_GATE_LIMIT", "1"), ra.args...).wait(t)
			if elapsed := time.Since(start); elapsed < time.Second {
				t.Errorf("gave up after %v, before the limit of 1s", elapsed)
			}
			wantMisuse(t, got)
			if !strings.Contains(got.stderr, "the gate did not open within 1 seconds") {
				t.Errorf("stderr = %q, want the limit of the gate", got.stderr)
			}
			if n := m.GateWaits(); n != 1 {
				t.Errorf("GateWaits() = %d, want 1", n)
			}
		})
	}
}

// TestGateDirGone: when the directory of the gate is removed (the end of the
// test removes its temporary directory right after the cleanup opens the
// gate), `op read` ends as a misuse of the mock instead of waiting for the
// limit; with SetFail too, before it fails like `op`. A mock that answered
// or failed without waiting would end with 0 or 1.
func TestGateDirGone(t *testing.T) {
	for _, ra := range readArgs {
		for _, fail := range []opmock.FailKind{opmock.FailNone, opmock.FailDenied} {
			t.Run(ra.name+"/"+cmp.Or(string(fail), "succeed"), func(t *testing.T) {
				m := opmock.New(t)
				m.SetSecret(refToken, dummyToken)
				m.SetGate()
				m.SetFail(fail)
				dir := filepath.Join(t.TempDir(), "gate")
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				p := startOp(t, m, gateEnv(t, m, "OP_MOCK_GATE", filepath.Join(dir, "op-gate")), ra.args...)
				waitHeld(t, m, 1)
				if err := os.Remove(dir); err != nil {
					t.Fatal(err)
				}
				got := p.wait(t)
				wantMisuse(t, got)
				if !strings.Contains(got.stderr, "the directory of the gate is gone") {
					t.Errorf("stderr = %q, want the directory of the gate", got.stderr)
				}
			})
		}
	}
}

// TestGateLogUnwritable: a record that cannot be written is a misuse of the
// mock, reported by the mock alone (not by the shell first).
func TestGateLogUnwritable(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetGate()
	missing := filepath.Join(t.TempDir(), "missing", "op-gate.log")
	got := startOp(t, m, gateEnv(t, m, "OP_MOCK_GATE_LOG", missing), "read", refToken).wait(t)
	wantMisuse(t, got)
	if want := "op mock: cannot append to OP_MOCK_GATE_LOG: " + missing + "\n"; got.stderr != want {
		t.Errorf("stderr = %q, want %q", got.stderr, want)
	}
}

// TestTerminatedAtGate: SIGTERM ends a mock that waits at the gate at once,
// by the signal, with no leftover holding its output pipes.
func TestTerminatedAtGate(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetGate()
	p := startOp(t, m, m.Env(baseEnv), "read", refToken)
	waitHeld(t, m, 1)
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	p.requireSignaled(t, syscall.SIGTERM)
}

// TestSleepFails: a `sleep` that fails is a misuse of the mock, not a wait
// that ends at once. testdata/badsleep/sleep exits 3.
func TestSleepFails(t *testing.T) {
	bad, err := filepath.Abs(filepath.Join("testdata", "badsleep"))
	if err != nil {
		t.Fatal(err)
	}
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetDelay(time.Second)
	got := startOp(t, m, m.Env([]string{"PATH=" + bad + ":/usr/bin:/bin"}), "read", refToken).wait(t)
	wantMisuse(t, got)
	if !strings.Contains(got.stderr, "failed with exit status 3") {
		t.Errorf("stderr = %q, want the failure of sleep", got.stderr)
	}
}

// startWaiting starts an `op read` that waits for a long time and returns
// once the mock has recorded the call, which it does before waiting.
func startWaiting(ctx context.Context, t *testing.T, m *opmock.Mock) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	m.SetSecret(refToken, dummyToken)
	m.SetDelay(20 * time.Second)
	cmd := exec.CommandContext(ctx, m.Path(), "read", refToken)
	cmd.Env = m.Env(baseEnv)
	// Buffers make os/exec create pipes, as a caller that captures the output
	// does. Wait then returns only when every holder of the pipes is gone.
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	deadline := time.Now().Add(10 * time.Second)
	for len(m.Calls()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the call was not recorded while the mock was waiting")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cmd, &stdout
}

// waitSignaled waits for cmd and checks that it died from sig, quickly.
func waitSignaled(t *testing.T, cmd *exec.Cmd, sig syscall.Signal) {
	t.Helper()
	start := time.Now()
	err := cmd.Wait()
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("Wait took %v after the signal; a leftover process probably kept the output pipes open", elapsed)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("Wait error = %v, want *exec.ExitError", err)
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != sig {
		t.Errorf("process state = %v, want death by signal %v", exitErr.ProcessState, sig)
	}
}

// A hub that gives up on the approval kills `op`. With exec.CommandContext
// that is SIGKILL, which the script cannot handle; Wait must still return.
func TestKilledWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := opmock.New(t)
	cmd, stdout := startWaiting(ctx, t, m)
	cancel()
	waitSignaled(t, cmd, syscall.SIGKILL)
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestTerminatedWhileWaiting(t *testing.T) {
	m := opmock.New(t)
	cmd, stdout := startWaiting(context.Background(), t, m)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitSignaled(t, cmd, syscall.SIGTERM)
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}

func TestCallLog(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	if calls := m.Calls(); len(calls) != 0 {
		t.Fatalf("calls before any invocation = %q, want none", calls)
	}

	run(t, m.Env(baseEnv), m, "read", refToken)
	run(t, m.Env(baseEnv), m, "--version")
	run(t, m.Env(baseEnv), m, "read", "-n", "op://Vault/Missing/token") // fails: not found
	m.SetFail(opmock.FailDenied)
	run(t, m.Env(baseEnv), m, "read", refToken) // fails: denied
	run(t, m.Env(baseEnv), m, "inject")         // unsupported

	wantCalls := [][]string{
		{"read", refToken},
		{"--version"},
		{"read", "-n", "op://Vault/Missing/token"},
		{"read", refToken},
		{"inject"},
	}
	if got := m.Calls(); !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("Calls() = %q, want %q", got, wantCalls)
	}
	wantReads := []string{refToken, "op://Vault/Missing/token", refToken}
	if got := m.ReadCalls(); !reflect.DeepEqual(got, wantReads) {
		t.Errorf("ReadCalls() = %q, want %q", got, wantReads)
	}

	log, err := os.ReadFile(m.CallLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(log, []byte(dummyToken)) {
		t.Error("the call log contains the secret value")
	}
}

// Arguments with a tab, a line break, a backslash or a percent sign come back
// unchanged, one argument each.
func TestCallLogEscapesArguments(t *testing.T) {
	m := opmock.New(t)
	odd := "op://Vault/Item/a\tb\nc\rd\\e\\tf%g%09h%25"
	run(t, m.Env(baseEnv), m, "read", odd) // fails: not found, but is recorded
	run(t, m.Env(baseEnv), m, "read", refToken)

	want := [][]string{{"read", odd}, {"read", refToken}}
	if got := m.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("Calls() = %q, want %q", got, want)
	}
	log, err := os.ReadFile(m.CallLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(log, []byte("\n")); n != 2 {
		t.Errorf("the call log has %d lines, want 2:\n%s", n, log)
	}
}

func TestConcurrentCalls(t *testing.T) {
	const n = 20
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	env := m.Env(baseEnv)

	var wg sync.WaitGroup
	outputs := make([]string, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(m.Path(), "read", refToken)
			cmd.Env = env
			out, _ := cmd.Output()
			outputs[i] = string(out)
		}()
	}
	wg.Wait()

	for i, out := range outputs {
		if out != dummyToken+"\n" {
			t.Errorf("call %d: stdout = %q, want %q", i, out, dummyToken+"\n")
		}
	}
	if got := len(m.ReadCalls()); got != n {
		t.Errorf("recorded %d calls, want %d", got, n)
	}
}

// Mistakes in the test setup must not look like a failure of `op`.
func TestMisuse(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	env := m.Env(baseEnv)
	missing := filepath.Join(t.TempDir(), "missing.env")

	tests := []struct {
		name  string
		extra []string
		args  []string
	}{
		{name: "no command"},
		{name: "inject is not implemented", args: []string{"inject", "-i", "template"}},
		{name: "run is not implemented", args: []string{"run", "--env-file", "x.env", "--", "true"}},
		{name: "read without a reference", args: []string{"read"}},
		{name: "read with two references", args: []string{"read", refToken, refToken}},
		{name: "unsupported flag", args: []string{"read", "--out-file", "x", refToken}},
		{name: "invalid OP_MOCK_FAIL", extra: []string{"OP_MOCK_FAIL=bogus"}, args: []string{"read", refToken}},
		{name: "invalid OP_MOCK_DELAY", extra: []string{"OP_MOCK_DELAY=soon"}, args: []string{"read", refToken}},
		{name: "invalid OP_MOCK_GATE_LIMIT", extra: []string{"OP_MOCK_GATE_LIMIT=1.5"}, args: []string{"read", refToken}},
		{name: "zero OP_MOCK_GATE_LIMIT", extra: []string{"OP_MOCK_GATE_LIMIT=0"}, args: []string{"read", refToken}},
		{name: "octal OP_MOCK_GATE_LIMIT", extra: []string{"OP_MOCK_GATE_LIMIT=010"}, args: []string{"read", refToken}},
		{name: "too long OP_MOCK_GATE_LIMIT", extra: []string{"OP_MOCK_GATE_LIMIT=1000000"}, args: []string{"read", refToken}},
		{name: "overflowing OP_MOCK_GATE_LIMIT", extra: []string{"OP_MOCK_GATE_LIMIT=9223372036854775807"}, args: []string{"read", refToken}},
		{name: "unreadable fixtures", extra: []string{"OP_MOCK_FIXTURES=" + missing}, args: []string{"read", refToken}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantMisuse(t, run(t, append(env[:len(env):len(env)], tt.extra...), m, tt.args...))
		})
	}
}

func TestEnv(t *testing.T) {
	m := opmock.New(t)
	m.SetDelay(1500 * time.Millisecond)
	m.SetFail(opmock.FailLocked)
	env := m.Env([]string{
		"HOME=/home/someone",
		"PATH=/usr/bin:/bin",
		"OP_MOCK_FAIL=denied",
		"OP_MOCK_VALUE__Vault__Item__token=stale",
	})

	got := map[string]string{}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if _, dup := got[name]; dup {
			t.Errorf("%s appears twice", name)
		}
		got[name] = value
	}
	want := map[string]string{
		"HOME":             "/home/someone",
		"PATH":             m.BinDir() + ":/usr/bin:/bin",
		"OP_MOCK_FIXTURES": m.FixturesPath(),
		"OP_MOCK_CALL_LOG": m.CallLogPath(),
		"OP_MOCK_DELAY":    "1.500",
		"OP_MOCK_FAIL":     "locked",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}

	if !filepath.IsAbs(m.BinDir()) {
		t.Errorf("BinDir() = %q, want an absolute path", m.BinDir())
	}
}

func TestSetenv(t *testing.T) {
	t.Setenv("OP_MOCK_FAIL", "denied") // a stale setting of the test process
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.Setenv(t)

	// The PATH of the test process can hold a real CLI (on a developer's Mac
	// it does), so nothing is run before the resolved path is checked.
	m.RequireFirstInPath(t, os.Getenv("PATH"))
	path, err := exec.LookPath("op")
	if err != nil {
		t.Fatal(err)
	}
	if path != m.Path() {
		t.Fatalf("`op` resolves to %q, want %q", path, m.Path())
	}
	if _, ok := os.LookupEnv("OP_MOCK_FAIL"); ok {
		t.Error("OP_MOCK_FAIL is still set")
	}
	out, err := exec.Command(path, "read", refToken).Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != dummyToken+"\n" {
		t.Errorf("stdout = %q, want %q", out, dummyToken+"\n")
	}
}
