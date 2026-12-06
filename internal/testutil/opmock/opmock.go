// Package opmock sets up the mock of the 1Password CLI for tests (README §14.3).
//
// The mock itself is the bash script testdata/bin/op next to this file. Tests
// put its directory at the front of PATH, so the code under test runs its real
// `op` provider against the script and never reaches 1Password:
//
//	m := opmock.New(t)
//	m.SetSecret("op://Vault/Item/token", "github_pat_dummy")
//	cmd := exec.Command(hubBinary, args...)
//	// A narrow base: not os.Environ(), whose PATH can hold the real CLI.
//	cmd.Env = m.Env([]string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()})
//	...
//	if got := len(m.ReadCalls()); got != 1 { ... }
//
// The mock only works while its directory comes before any real `op` in the
// PATH that the code under test finally uses. On a developer's Mac the real
// CLI is installed (Homebrew puts it in /opt/homebrew/bin), so a test must
// make sure that `op` resolves to the mock before anything runs it by name:
// see [Mock.RequireFirstInPath] and [Resolve] (README §14.1).
//
// The script is used from the repository checkout instead of being embedded
// and copied: writing an executable and running it right away can fail with
// ETXTBSY when another goroutine forks in between. [New] finds the checkout by
// walking up from the working directory, which `go test` and
// scripts/test-darwin.sh set to the package directory. Call [New] before
// changing the working directory.
//
// Only fake values belong in the fixtures. A real secret such as the E2E token
// is never handed to the mock; the E2E tests read it with the real CLI
// (README §10, D19).
//
// The output format and exit codes of the real `op` are assumptions until they
// are compared with the real CLI (docs/manual-test.md). docs/test-doubles.md
// describes the mock and the reasons behind its design.
package opmock

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scriptRel is the path of the mock, relative to the repository root.
const scriptRel = "internal/testutil/opmock/testdata/bin/op"

// Exit codes of the mock.
const (
	// ExitOpError is the exit code of every simulated `op` failure
	// (assumption: the real CLI exits 1 for every error).
	ExitOpError = 1
	// ExitMockMisuse is the exit code for mistakes in the test setup, such as
	// an unsupported command or an invalid OP_MOCK_* value. The message on
	// stderr then starts with "op mock:".
	ExitMockMisuse = 64
)

// FailKind selects a failure for `op read` (the OP_MOCK_FAIL variable).
type FailKind string

// Failures the mock can simulate.
const (
	// FailNone lets `op read` succeed.
	FailNone FailKind = ""
	// FailDenied is the user dismissing the approval dialog.
	FailDenied FailKind = "denied"
	// FailTimeout is the approval dialog timing out.
	FailTimeout FailKind = "timeout"
	// FailNotFound is a reference to an item that does not exist.
	FailNotFound FailKind = "not_found"
	// FailLocked is the 1Password app being locked or unreachable.
	FailLocked FailKind = "locked"
)

// Messages the mock prints on stderr after "[ERROR] YYYY/MM/DD HH:MM:SS ".
// They are assumptions about the real CLI and must match testdata/bin/op.
const (
	MsgDenied  = "authorization prompt dismissed, please try again"
	MsgTimeout = "authorization timeout"
	MsgLocked  = "connecting to desktop app: read: connection reset, make sure the CLI is correctly installed and Settings > Developer > Integrate with 1Password CLI is enabled in the 1Password app"
)

// MsgNotFound returns the message for a reference whose item does not exist.
// ref must have the form op://VAULT/ITEM/FIELD.
func MsgNotFound(ref string) string {
	parts := strings.SplitN(strings.TrimPrefix(ref, "op://"), "/", 3)
	vault, item := parts[0], ""
	if len(parts) > 1 {
		item = parts[1]
	}
	return fmt.Sprintf("could not read secret '%s': %q isn't an item in the %q vault", ref, item, vault)
}

// MsgInvalidReference returns the message for a malformed reference.
func MsgInvalidReference(ref string) string {
	return fmt.Sprintf("could not read secret '%s': invalid secret reference '%s': secret references should match op://<vault>/<item>[/<section>]/<field>", ref, ref)
}

// Mock is one configuration of the op mock: a fixtures file, a call log and
// the failure settings. Each test should create its own with [New].
//
// SetDelay, SetGate and SetFail affect environments built afterwards with Env
// or Setenv. SetSecret and OpenGate take effect immediately, because the
// script looks at the files on every call. A Mock is not safe for concurrent
// use, but the processes it configures may call the script concurrently.
type Mock struct {
	t        testing.TB
	binDir   string
	dir      string
	fixtures string
	callLog  string
	delay    time.Duration
	gate     string
	gateLog  string
	fail     FailKind
}

// GateLimit is how long `op read` waits at a closed gate (see
// [Mock.SetGate]) before it gives up with [ExitMockMisuse]: far longer than a
// test waits for anything, so that only a test that failed or forgot to open
// the gate meets it, and no waiting mock outlives such a test by much.
const GateLimit = 2 * time.Minute

// New locates the mock script and creates an empty fixtures file and call log
// under t.TempDir().
func New(t testing.TB) *Mock {
	t.Helper()
	binDir, err := findBinDir()
	if err != nil {
		t.Fatalf("opmock: %v", err)
	}
	dir := t.TempDir()
	m := &Mock{
		t:        t,
		binDir:   binDir,
		dir:      dir,
		fixtures: filepath.Join(dir, "op-fixtures.env"),
		callLog:  filepath.Join(dir, "op-calls.log"),
	}
	for _, p := range []string{m.fixtures, m.callLog} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatalf("opmock: %v", err)
		}
	}
	return m
}

// findBinDir walks up from the working directory to the repository root and
// returns the absolute path of the directory that holds the script.
func findBinDir() (string, error) {
	start, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		script := filepath.Join(dir, filepath.FromSlash(scriptRel))
		info, err := os.Stat(script)
		switch {
		case err == nil:
			if info.Mode().Perm()&0o111 == 0 {
				return "", fmt.Errorf("%s is not executable (it must be committed with mode 100755)", script)
			}
			return filepath.Dir(script), nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", fmt.Errorf("%s not found above %s; tests must run with the package directory as the working directory", scriptRel, start)
		}
	}
}

// BinDir returns the directory to put at the front of PATH.
func (m *Mock) BinDir() string { return m.binDir }

// Path returns the absolute path of the mock script. Use it to run the mock
// directly: exec.Command("op") resolves the name with the PATH of the test
// process, which on a developer machine can lead to the real CLI.
func (m *Mock) Path() string { return filepath.Join(m.binDir, "op") }

// FixturesPath returns the fixtures file (OP_MOCK_FIXTURES).
func (m *Mock) FixturesPath() string { return m.fixtures }

// CallLogPath returns the call log (OP_MOCK_CALL_LOG).
func (m *Mock) CallLogPath() string { return m.callLog }

// SetSecret makes ref resolve to value. A later call for the same ref replaces
// the earlier one. Values cannot contain line breaks.
func (m *Mock) SetSecret(ref, value string) {
	m.t.Helper()
	if !strings.HasPrefix(ref, "op://") || strings.ContainsAny(ref+value, "\r\n") {
		m.t.Fatalf("opmock: SetSecret needs an op:// reference and a value without line breaks (ref %q)", ref)
	}
	old, err := os.ReadFile(m.fixtures)
	if err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
	// The script takes the first matching line, so the new entry goes first.
	// The file is replaced by rename so that a concurrent `op read` never
	// sees a partial file.
	tmp := m.fixtures + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(ref+"="+value+"\n"), old...), 0o600); err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
	if err := os.Rename(tmp, m.fixtures); err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
}

// SetDelay makes `op read` wait before it answers, like a pending approval
// dialog. Zero removes the delay.
func (m *Mock) SetDelay(d time.Duration) {
	m.t.Helper()
	if d < 0 {
		m.t.Fatalf("opmock: negative delay %v", d)
	}
	m.delay = d
}

// SetFail makes `op read` fail in the given way. FailNone removes the failure.
func (m *Mock) SetFail(kind FailKind) { m.fail = kind }

// SetGate makes `op read` wait at a closed gate, like an approval dialog that
// the user has not answered yet, until the test calls [Mock.OpenGate]; then
// it answers (or fails as SetFail says). A test sees that `op read` is held
// at the gate with [Mock.GateWaits], and decides when the approval comes
// instead of relying on a delay. The gate is opened at the end of the test
// too; a mock that finds the directory of the gate removed (with the test's
// temporary directory) or that waits longer than [GateLimit] gives up with
// [ExitMockMisuse]. After a delay set with SetDelay, if any. A gate once
// opened stays open.
func (m *Mock) SetGate() {
	m.gate = filepath.Join(m.dir, "op-gate")
	m.gateLog = filepath.Join(m.dir, "op-gate.log")
	m.t.Cleanup(m.OpenGate)
}

// GateWaits returns how many `op read` calls so far found the gate of
// [Mock.SetGate] closed and began to wait there. The mock records this from
// inside its wait, so a count of n means n calls were held (and may still
// be); [Mock.ReadCalls] only says that `op read` was called.
func (m *Mock) GateWaits() int {
	m.t.Helper()
	if m.gateLog == "" {
		m.t.Fatalf("opmock: GateWaits without SetGate")
	}
	data, err := os.ReadFile(m.gateLog)
	if errors.Is(err, fs.ErrNotExist) {
		return 0
	}
	if err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
	n := 0
	for line := range strings.Lines(string(data)) {
		if line != "held\n" {
			m.t.Fatalf("opmock: malformed gate log line %q", line)
		}
		n++
	}
	return n
}

// OpenGate opens the gate of [Mock.SetGate]: every `op read` that waits
// there, and every later one, goes on. It may be called more than once.
func (m *Mock) OpenGate() {
	if m.gate == "" {
		m.t.Errorf("opmock: OpenGate without SetGate")
		return
	}
	if err := os.WriteFile(m.gate, nil, 0o600); err != nil {
		m.t.Errorf("opmock: %v", err)
	}
}

// vars returns the OP_MOCK_* variables for the current settings.
func (m *Mock) vars() map[string]string {
	vars := map[string]string{
		"OP_MOCK_FIXTURES": m.fixtures,
		"OP_MOCK_CALL_LOG": m.callLog,
	}
	if m.delay > 0 {
		vars["OP_MOCK_DELAY"] = strconv.FormatFloat(m.delay.Seconds(), 'f', 3, 64)
	}
	if m.gate != "" {
		vars["OP_MOCK_GATE"] = m.gate
		vars["OP_MOCK_GATE_LOG"] = m.gateLog
		vars["OP_MOCK_GATE_LIMIT"] = strconv.Itoa(int(GateLimit / time.Second))
	}
	if m.fail != FailNone {
		vars["OP_MOCK_FAIL"] = string(m.fail)
	}
	return vars
}

// Env returns a copy of base (for example os.Environ()) for a child process:
// PATH starts with the mock's directory, OP_MOCK_* variables already in base
// are dropped, and the ones for the current settings are added.
func (m *Mock) Env(base []string) []string {
	env := make([]string, 0, len(base)+5)
	path := ""
	for _, kv := range base {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case name == "PATH":
			path = value
		case strings.HasPrefix(name, "OP_MOCK_"):
		default:
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+m.prependPath(path))
	for name, value := range m.vars() {
		env = append(env, name+"="+value)
	}
	return env
}

// Setenv applies the same settings to the test process itself with t.Setenv,
// for tests that run the `op` provider in-process. Like t.Setenv it cannot be
// used in parallel tests. OP_MOCK_VALUE__* variables of the test process are
// left alone.
func (m *Mock) Setenv(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", m.prependPath(os.Getenv("PATH")))
	for _, name := range []string{"OP_MOCK_FIXTURES", "OP_MOCK_CALL_LOG", "OP_MOCK_DELAY", "OP_MOCK_GATE", "OP_MOCK_GATE_LOG", "OP_MOCK_GATE_LIMIT", "OP_MOCK_FAIL"} {
		// Registers the restore of the original value, then clears it.
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("opmock: %v", err)
		}
	}
	for name, value := range m.vars() {
		t.Setenv(name, value)
	}
}

func (m *Mock) prependPath(path string) string {
	if path == "" {
		return m.binDir
	}
	return m.binDir + string(os.PathListSeparator) + path
}

// Resolve returns the file that the name `op` resolves to under pathList, the
// value of a PATH variable. It looks at the entries in order, like a shell
// does, and never runs anything. ok is false when no entry has an executable
// `op`.
//
// Use it to check a PATH that the code under test computed (for example after
// the hub has added its extra directories) without executing `op`.
func Resolve(pathList string) (path string, ok bool) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, "op")
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return candidate, true
		}
	}
	return "", false
}

// RequireFirstInPath fails the test unless `op` resolves to this mock under
// pathList, the value of a PATH variable. Call it before the code under test
// runs `op` by name.
func (m *Mock) RequireFirstInPath(t testing.TB, pathList string) {
	t.Helper()
	got, ok := Resolve(pathList)
	if !ok {
		t.Fatalf("opmock: `op` is not in PATH (%s)", pathList)
	}
	if got != m.Path() {
		t.Fatalf("opmock: `op` resolves to %s, not to the mock %s; stopping because that may be the real 1Password CLI", got, m.Path())
	}
}

// callLogUnescaper reverses the escaping the script applies to arguments.
var callLogUnescaper = strings.NewReplacer("%25", "%", "%09", "\t", "%0A", "\n", "%0D", "\r")

// Calls returns the arguments of every invocation so far, in order, without
// the program name. The mock records a call before it waits or fails.
func (m *Mock) Calls() [][]string {
	m.t.Helper()
	f, err := os.Open(m.callLog)
	if err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
	defer func() { _ = f.Close() }()

	var calls [][]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), "\t")
		if fields[0] != "op" {
			m.t.Fatalf("opmock: malformed call log line %q", sc.Text())
		}
		args := fields[1:]
		for i, arg := range args {
			args[i] = callLogUnescaper.Replace(arg)
		}
		calls = append(calls, args)
	}
	if err := sc.Err(); err != nil {
		m.t.Fatalf("opmock: %v", err)
	}
	return calls
}

// ReadCalls returns the references of the `op read` invocations so far, in
// order. Its length is the number of times a secret was requested, which is
// what "a second session must not call op" tests count.
func (m *Mock) ReadCalls() []string {
	m.t.Helper()
	var refs []string
	for _, args := range m.Calls() {
		if len(args) == 0 || args[0] != "read" {
			continue
		}
		for _, arg := range args[1:] {
			if !strings.HasPrefix(arg, "-") {
				refs = append(refs, arg)
			}
		}
	}
	return refs
}
