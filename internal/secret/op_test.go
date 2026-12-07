package secret_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// The tests in this file are the only place in the repository's unit tests
// that runs an `op`-like executable. Two rules keep them away from the real
// 1Password CLI, which is installed on the developer's Mac:
//
//   - OpProvider gets an absolute path (the op mock or testdata/bin/fake-op)
//     and never a name. mockProvider and fakeProvider are the only places
//     that build one.
//   - The environment of the child is a short list, never os.Environ(). For
//     the mock, the PATH in it is checked with RequireFirstInPath before
//     anything runs: even a child that ran `op` by name would get the mock.

// narrowPath has no directory that could hold a real `op` (Homebrew installs
// it in /opt/homebrew/bin or /usr/local/bin).
const narrowPath = "/usr/bin:/bin"

const (
	refToken = "op://Vault/Item/token"
	refOther = "op://Vault/Other/token"
	refThird = "op://Vault/Item/section/third"
	// slow is longer than any test waits; a test that kills `op` in time never
	// sees it pass.
	slow = time.Minute
	// soon bounds how long a test waits for something that should happen at
	// once. Only a hang meets it. It is shorter than slow and than
	// opmock.GateLimit: an op held at a closed gate ends within soon only
	// when something stops it, not by the end of a kill grace of slow or by
	// giving up at the gate.
	soon = 15 * time.Second
)

// expiringCtx is a context whose deadline the test makes pass, at a moment
// it chooses (expire): from then on, Done is closed and Err is
// context.DeadlineExceeded, as for a context.WithDeadline whose deadline has
// passed. A real deadline cannot be started at the moment op read is held at
// the gate. The provider looks only at Err and Done (op.go), never at
// Deadline, which reports none, or at Value.
type expiringCtx struct {
	done chan struct{}
	once sync.Once
	mu   sync.Mutex
	err  error
}

func newExpiringCtx() *expiringCtx { return &expiringCtx{done: make(chan struct{})} }

func (c *expiringCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *expiringCtx) Done() <-chan struct{}       { return c.done }
func (c *expiringCtx) Value(any) any               { return nil }

func (c *expiringCtx) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// expire makes the deadline pass. Err is set before Done is closed.
func (c *expiringCtx) expire() {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = context.DeadlineExceeded
		c.mu.Unlock()
		close(c.done)
	})
}

// resolving is a Resolve that runs in the background while the op mock holds
// op read at its gate.
type resolving struct {
	done     chan resolveResult
	returned bool // the test goroutine has received from done
}

type resolveResult struct {
	values []secret.Value
	err    error
}

// startResolve runs resolve in the background with a context that ends when
// ctx ends or at the cleanup. Call SetGate on m before mockProvider. The
// cleanup ends that context and opens the gate of m (the one SetGate
// registers runs after it), so that a Resolve that waits for either goes
// on, and then waits at most soon until resolve has returned: a test that
// failed leaves no op mock and no Resolve behind.
func startResolve(ctx context.Context, t *testing.T, m *opmock.Mock, resolve func(context.Context) ([]secret.Value, error)) *resolving {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	r := &resolving{done: make(chan resolveResult, 1)}
	go func() {
		values, err := resolve(ctx)
		r.done <- resolveResult{values: values, err: err}
	}()
	t.Cleanup(func() {
		cancel()
		if r.returned {
			return
		}
		m.OpenGate()
		select {
		case <-r.done:
		case <-time.After(soon):
			t.Errorf("Resolve did not return within %v of the opening of the gate", soon)
		}
	})
	return r
}

// waitHeld waits until op read is held at the gate of m. Resolve must not
// return before. Each round reads GateWaits first and looks for a result
// after, so a result that came between the start of the wait at the gate
// and the round that sees it is not missed.
func (r *resolving) waitHeld(t *testing.T, m *opmock.Mock) {
	t.Helper()
	deadline := time.Now().Add(soon)
	for {
		held := m.GateWaits() > 0
		select {
		case res := <-r.done:
			r.returned = true
			t.Fatalf("Resolve returned before the test saw op read held at the gate (held: %v): %v", held, res.err)
		default:
		}
		if held {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("op read was not held at the gate within %v", soon)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// wait returns what Resolve returned. The gate stays closed: when Resolve
// returns, something stopped op.
func (r *resolving) wait(t *testing.T) resolveResult {
	t.Helper()
	select {
	case res := <-r.done:
		r.returned = true
		return res
	case <-time.After(soon):
		t.Fatalf("Resolve did not return within %v; op was not stopped", soon)
		return resolveResult{}
	}
}

// mockProvider returns an OpProvider that runs the op mock by its absolute
// path. Call SetDelay, SetGate and SetFail on m before it.
func mockProvider(t *testing.T, m *opmock.Mock) *secret.OpProvider {
	t.Helper()
	env := m.Env([]string{"PATH=" + narrowPath})
	requireMockFirst(t, m, env)
	return &secret.OpProvider{Path: m.Path(), Env: env}
}

// requireMockFirst stops the test unless `op` resolves to the mock under the
// PATH of env. It runs nothing.
func requireMockFirst(t *testing.T, m *opmock.Mock, env []string) {
	t.Helper()
	if !filepath.IsAbs(m.Path()) {
		t.Fatalf("the path of the op mock is not absolute: %s", m.Path())
	}
	path, found := "", false
	for _, kv := range env {
		if value, ok := strings.CutPrefix(kv, "PATH="); ok {
			path, found = value, true
		}
	}
	if !found {
		t.Fatal("the environment for the op mock has no PATH")
	}
	m.RequireFirstInPath(t, path)
}

// fakeProvider returns an OpProvider that runs testdata/bin/fake-op by its
// absolute path with exactly env.
func fakeProvider(t *testing.T, env ...string) *secret.OpProvider {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "bin", "fake-op"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("%s is not executable (it must be committed with mode 100755)", path)
	}
	if filepath.Base(path) == "op" {
		t.Fatal("the stand-in must not be called op")
	}
	return &secret.OpProvider{Path: path, Env: env}
}

// asError returns err as *secret.Error or stops the test.
func asError(t *testing.T, err error) *secret.Error {
	t.Helper()
	if err == nil {
		t.Fatal("got no error")
	}
	var e *secret.Error
	if !errors.As(err, &e) {
		t.Fatalf("the error is a %T, want *secret.Error: %v", err, err)
	}
	return e
}

// requireKind checks the kind and the fields that only some kinds use. It
// returns a copy of the fields (not an error, so a caller may ignore it).
func requireKind(t *testing.T, err error, want secret.Kind) secret.Error {
	t.Helper()
	e := asError(t, err)
	if e.Kind != want {
		t.Fatalf("Kind = %v, want %v (error: %v)", e.Kind, want, err)
	}
	if want != secret.KindFailed && (e.ExitCode != 0 || e.Detail != "") {
		t.Errorf("ExitCode = %d and Detail has %d bytes; both are for KindFailed only", e.ExitCode, len(e.Detail))
	}
	return *e
}

// requireErrorNoLeak checks every way the error can end up in a log.
func requireErrorNoLeak(t *testing.T, err error, secrets ...string) {
	t.Helper()
	e := asError(t, err)
	requireNoLeak(t, "Error()", err.Error(), secrets...)
	requireNoLeak(t, "Detail", e.Detail, secrets...)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		requireNoLeak(t, "the error with "+verb, fmt.Sprintf(verb, err), secrets...)
		requireNoLeak(t, "the Error struct with "+verb, fmt.Sprintf(verb, *e), secrets...)
	}
	if e.Err != nil {
		requireNoLeak(t, "Err", fmt.Sprintf("%v %+v %#v", e.Err, e.Err, e.Err), secrets...)
	}
}

func TestSchemeOf(t *testing.T) {
	for ref, want := range map[string]string{
		"op://Vault/Item/field": "op",
		"op://":                 "op",
		"env:NAME":              "env",
		"env:":                  "env",
		"":                      "",
		"op:/Vault/Item/field":  "",
		"OP://Vault/Item/field": "",
		"ENV:NAME":              "",
		" op://Vault/Item/f":    "",
		"env":                   "",
		"file:///etc/passwd":    "",
		"plain text":            "",
	} {
		if got := secret.SchemeOf(ref); got != want {
			t.Errorf("SchemeOf(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestOpCheck(t *testing.T) {
	p := &secret.OpProvider{} // Check needs no Path
	if p.Scheme() != "op" {
		t.Errorf("Scheme = %q", p.Scheme())
	}
	valid := []string{
		"op://Vault/Item/field",
		"op://Vault/Item/section/field",
		"op://My Vault/item-1/field.x",
		"op://Vault/Item/otp?attribute=otp",
		"op://保管庫/項目/欄",
		"op://v/i/f",
	}
	for _, ref := range valid {
		if err := p.Check(ref); err != nil {
			t.Errorf("Check(%q) = %v, want nil", ref, err)
		}
	}
	invalid := []string{
		"",
		"op://",
		"op://Vault",
		"op://Vault/Item",
		"op://Vault/Item/",
		"op://Vault//field",
		"op:///Item/field",
		"op://Vault/Item/section/field/extra",
		"op://Vault/Item/section/field/",
		"op://Vault/Item/fie\nld",
		"op://Vault/Item/fie\x00ld",
		"op://Vault/Item/fie\x1bld",
		"op://Vault/Item/fie\x7fld",
		"op://Vault/Item/fie\u0085ld",
		"op:/Vault/Item/field",
		"OP://Vault/Item/field",
		" op://Vault/Item/field",
		"env:NAME",
		"--help",
		"Vault/Item/field",
	}
	for _, ref := range invalid {
		e := requireKind(t, p.Check(ref), secret.KindInvalidRef)
		if e.Ref != ref || e.Name != "" {
			t.Errorf("Check(%q): Ref = %q, Name = %q", ref, e.Ref, e.Name)
		}
	}
}

func TestOpResolve(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret(refOther, dummyToken2)
	m.SetSecret(refThird, "a value with spaces = and signs")
	p := mockProvider(t, m)

	values, err := p.Resolve(context.Background(), []string{refOther, refToken, refThird})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(values) != 3 {
		t.Fatalf("got %d values, want 3", len(values))
	}
	// Compared without printing: a failure message must not show a value.
	if values[0].Reveal() != dummyToken2 || values[1].Reveal() != dummyToken || values[2].Reveal() != "a value with spaces = and signs" {
		t.Error("the values are not the ones of the references, in the order of the references")
	}
	requireNoLeak(t, "the values printed", fmt.Sprintf("%v %+v %#v %s", values, values, values, values), dummyToken, dummyToken2)

	want := [][]string{
		{"read", "--no-newline", refOther},
		{"read", "--no-newline", refToken},
		{"read", "--no-newline", refThird},
	}
	if got := m.Calls(); !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("op was called with %q, want %q", got, want)
	}
}

func TestOpResolveNothing(t *testing.T) {
	m := opmock.New(t)
	p := mockProvider(t, m)
	for _, refs := range [][]string{nil, {}} {
		values, err := p.Resolve(context.Background(), refs)
		if err != nil || len(values) != 0 {
			t.Errorf("Resolve(%v) = %d values, %v; want none and nil", refs, len(values), err)
		}
	}
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("op was called %d times, want 0", len(calls))
	}
}

func TestOpResolveWaitsForApproval(t *testing.T) {
	t.Parallel()
	const delay = 400 * time.Millisecond
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetDelay(delay)
	p := mockProvider(t, m)

	start := time.Now()
	values, err := p.Resolve(context.Background(), []string{refToken})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if elapsed := time.Since(start); elapsed < delay {
		t.Errorf("Resolve returned after %v, before the delay of %v", elapsed, delay)
	}
	if len(values) != 1 || values[0].Reveal() != dummyToken {
		t.Error("the value is not the one of the reference")
	}
}

// The mock fails the way the real CLI is assumed to fail: exit code 1 and one
// line on stderr. The provider classifies by the exit code alone.
func TestOpResolveFailures(t *testing.T) {
	tests := []struct {
		fail   opmock.FailKind
		detail string
	}{
		{opmock.FailDenied, opmock.MsgDenied},
		{opmock.FailTimeout, opmock.MsgTimeout}, // the approval timing out is a failure of op, not KindTimeout
		{opmock.FailNotFound, opmock.MsgNotFound(refToken)},
		{opmock.FailLocked, opmock.MsgLocked},
	}
	for _, tt := range tests {
		t.Run(string(tt.fail), func(t *testing.T) {
			m := opmock.New(t)
			m.SetSecret(refToken, dummyToken) // registered, so the mock could print it
			m.SetFail(tt.fail)
			p := mockProvider(t, m)

			values, err := p.Resolve(context.Background(), []string{refToken})
			if values != nil {
				t.Errorf("got %d values with an error", len(values))
			}
			e := requireKind(t, err, secret.KindFailed)
			// Exit code 64 here would mean that the test uses the mock wrongly.
			if e.ExitCode != opmock.ExitOpError {
				t.Errorf("ExitCode = %d, want %d", e.ExitCode, opmock.ExitOpError)
			}
			if !strings.Contains(e.Detail, tt.detail) {
				t.Errorf("Detail = %q, want it to contain %q", e.Detail, tt.detail)
			}
			if e.Ref != refToken || e.Name != "" {
				t.Errorf("Ref = %q, Name = %q; want the reference and no name", e.Ref, e.Name)
			}
			if strings.Contains(err.Error(), tt.detail) {
				t.Errorf("Error() repeats the output of op: %q", err.Error())
			}
			if !strings.Contains(err.Error(), refToken) {
				t.Errorf("Error() = %q, want it to name the reference", err.Error())
			}
			requireErrorNoLeak(t, err, dummyToken)
			if calls := m.ReadCalls(); !slices.Equal(calls, []string{refToken}) {
				t.Errorf("op read was called for %q", calls)
			}
		})
	}
}

func TestOpResolveStopsAtFirstFailure(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret(refThird, dummyToken2)
	// refOther is not registered: the mock answers like a missing item.
	p := mockProvider(t, m)

	values, err := p.Resolve(context.Background(), []string{refToken, refOther, refThird})
	if values != nil {
		t.Errorf("got %d values with an error", len(values))
	}
	e := requireKind(t, err, secret.KindFailed)
	if e.Ref != refOther || e.ExitCode != opmock.ExitOpError {
		t.Errorf("Ref = %q, ExitCode = %d; want the failing reference and %d", e.Ref, e.ExitCode, opmock.ExitOpError)
	}
	if !strings.Contains(e.Detail, opmock.MsgNotFound(refOther)) {
		t.Errorf("Detail = %q", e.Detail)
	}
	// The first reference was resolved before the failure; its value must not
	// travel with the error.
	requireErrorNoLeak(t, err, dummyToken, dummyToken2)
	if calls := m.ReadCalls(); !slices.Equal(calls, []string{refToken, refOther}) {
		t.Errorf("op read was called for %q, want it to stop after the failure", calls)
	}
}

func TestOpResolveChecksAllReferencesFirst(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	p := mockProvider(t, m)

	for _, bad := range []string{"op://Vault/Item", "--help", "env:NAME", "op://Vault/Item/fie\nld"} {
		_, err := p.Resolve(context.Background(), []string{refToken, bad})
		e := requireKind(t, err, secret.KindInvalidRef)
		if e.Ref != bad {
			t.Errorf("Ref = %q, want %q", e.Ref, bad)
		}
	}
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("op was called %d times before the references were checked", len(calls))
	}
}

// TestOpResolveDeadline: the deadline passes once op read is held at the
// gate of the op mock, which stays closed. Resolve stops op and returns.
func TestOpResolveDeadline(t *testing.T) {
	t.Parallel()
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetSecret(refOther, dummyToken2)
	m.SetGate()
	p := mockProvider(t, m)
	// Long, so that only SIGTERM can explain a return within soon.
	p.KillGrace = slow

	ctx := newExpiringCtx()
	r := startResolve(ctx, t, m, func(ctx context.Context) ([]secret.Value, error) {
		return p.Resolve(ctx, []string{refToken, refOther})
	})
	r.waitHeld(t, m)
	ctx.expire()
	res := r.wait(t)

	if res.values != nil {
		t.Errorf("got %d values with an error", len(res.values))
	}
	got := requireKind(t, res.err, secret.KindTimeout)
	if !errors.Is(res.err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(err, context.DeadlineExceeded) is false: %v", res.err)
	}
	if got.Ref != refToken {
		t.Errorf("Ref = %q, want the reference that was being read", got.Ref)
	}
	requireErrorNoLeak(t, res.err, dummyToken, dummyToken2)
	if n := m.GateWaits(); n != 1 {
		t.Errorf("op read was held at the gate %d times, want 1", n)
	}
	if calls := m.ReadCalls(); !slices.Equal(calls, []string{refToken}) {
		t.Errorf("op read was called for %q, want only the first reference", calls)
	}
}

// An op that ignores SIGTERM and answers after the deadline, within the kill
// grace: the answer is not used and does not show up anywhere.
func TestOpResolveDiscardsLateAnswer(t *testing.T) {
	t.Parallel()
	p := fakeProvider(t, "FAKE_OP_MODE=late", "FAKE_OP_SLEEP=0.6", "FAKE_OP_STDOUT="+dummyToken)
	p.KillGrace = slow

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	values, err := p.Resolve(ctx, []string{refToken})
	if values != nil {
		t.Error("got a value after the deadline")
	}
	requireKind(t, err, secret.KindTimeout)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(err, context.DeadlineExceeded) is false: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= soon {
		t.Errorf("Resolve returned after %v", elapsed)
	}
	requireErrorNoLeak(t, err, dummyToken)
}

// TestOpResolveCancel: the context is canceled once op read is held at the
// gate of the op mock, which stays closed. Resolve stops op and returns.
func TestOpResolveCancel(t *testing.T) {
	t.Parallel()
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	m.SetGate()
	p := mockProvider(t, m)
	// Long, so that only SIGTERM can explain a return within soon.
	p.KillGrace = slow

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startResolve(ctx, t, m, func(ctx context.Context) ([]secret.Value, error) {
		return p.Resolve(ctx, []string{refToken, refOther})
	})
	r.waitHeld(t, m)
	cancel()
	res := r.wait(t)

	if res.values != nil {
		t.Errorf("got %d values with an error", len(res.values))
	}
	requireKind(t, res.err, secret.KindCanceled)
	if !errors.Is(res.err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) is false: %v", res.err)
	}
	requireErrorNoLeak(t, res.err, dummyToken)
	if n := m.GateWaits(); n != 1 {
		t.Errorf("op read was held at the gate %d times, want 1", n)
	}
	if calls := m.ReadCalls(); !slices.Equal(calls, []string{refToken}) {
		t.Errorf("op read was called for %q, want only the first reference", calls)
	}
}

func TestOpResolveWithDoneContext(t *testing.T) {
	m := opmock.New(t)
	m.SetSecret(refToken, dummyToken)
	p := mockProvider(t, m)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.Resolve(canceled, []string{refToken})
	requireKind(t, err, secret.KindCanceled)

	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = p.Resolve(expired, []string{refToken})
	requireKind(t, err, secret.KindTimeout)

	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("op was called %d times with a context that was already done", len(calls))
	}
}

// With Env nil, os/exec would hand the environment of this process to op. The
// test process is given everything the mock needs to succeed; the mock must
// not see any of it.
func TestOpResolveNilEnvIsEmpty(t *testing.T) {
	m := opmock.New(t)
	m.Setenv(t)
	m.RequireFirstInPath(t, os.Getenv("PATH"))
	t.Setenv("OP_MOCK_VALUE__Vault__Item__token", dummyToken)

	inherit := &secret.OpProvider{Path: m.Path()}
	for name, p := range map[string]*secret.OpProvider{
		"nil":   inherit,
		"empty": {Path: m.Path(), Env: []string{}},
	} {
		values, err := p.Resolve(context.Background(), []string{refToken})
		if values != nil {
			t.Errorf("Env %s: got a value; op saw the environment of the test process", name)
		}
		e := requireKind(t, err, secret.KindFailed) // the mock does not know the reference
		if e.ExitCode != opmock.ExitOpError {
			t.Errorf("Env %s: ExitCode = %d, want %d", name, e.ExitCode, opmock.ExitOpError)
		}
		requireErrorNoLeak(t, err, dummyToken)
	}
	if calls := m.Calls(); len(calls) != 0 {
		t.Errorf("the call log has %d entries; op saw OP_MOCK_CALL_LOG of the test process", len(calls))
	}

	// The same variables, passed on purpose, do make the mock succeed: the
	// check above fails if the environment leaks through.
	explicit := &secret.OpProvider{Path: m.Path(), Env: []string{
		"PATH=" + m.BinDir() + ":" + narrowPath,
		"OP_MOCK_VALUE__Vault__Item__token=" + dummyToken,
		"OP_MOCK_CALL_LOG=" + m.CallLogPath(),
	}}
	requireMockFirst(t, m, explicit.Env)
	values, err := explicit.Resolve(context.Background(), []string{refToken})
	if err != nil || len(values) != 1 || values[0].Reveal() != dummyToken {
		t.Errorf("with the variables passed explicitly: %d values, %v", len(values), err)
	}
	if calls := m.ReadCalls(); len(calls) != 1 {
		t.Errorf("the call log has %d entries, want 1", len(calls))
	}
}

func TestOpResolvePassesExactlyEnv(t *testing.T) {
	t.Setenv("SECRET_TEST_PARENT_ONLY", "from-the-test-process")
	p := fakeProvider(t, "FAKE_OP_MODE=env", "SECRET_TEST_CHILD_ONLY=from-env")

	values, err := p.Resolve(context.Background(), []string{refToken})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	// The output is the environment of the child. It is not printed: if the
	// test fails, it is the environment of the developer.
	got := make(map[string]bool)
	for _, line := range strings.Split(values[0].Reveal(), "\n") {
		name, _, _ := strings.Cut(line, "=")
		got[name] = true
	}
	if !got["SECRET_TEST_CHILD_ONLY"] || !got["FAKE_OP_MODE"] {
		t.Error("the child did not get the variables of Env")
	}
	for _, name := range []string{"SECRET_TEST_PARENT_ONLY", "HOME", "USER", "TMPDIR", "GOCACHE", "OP_MOCK_FIXTURES"} {
		if got[name] {
			t.Errorf("the child got %s, which is not in Env", name)
		}
	}
}

func TestOpResolveUnavailable(t *testing.T) {
	dir := t.TempDir()
	notExecutable := filepath.Join(dir, "plain-file")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\nexit 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A relative path to a stand-in that exists and would answer: if the
	// provider started anything that is not an absolute path, this one would
	// succeed. It is deliberately not the name `op`, which a broken provider
	// could resolve to the real CLI.
	relative := filepath.Join("testdata", "bin", "fake-op")
	if _, err := os.Stat(relative); err != nil {
		t.Fatal(err)
	}
	env := []string{"FAKE_OP_MODE=emit", "FAKE_OP_STDOUT=answered"}

	for name, path := range map[string]string{
		"empty":            "",
		"relative":         relative,
		"relative, dotted": "./" + relative,
		"bare name":        "fake-op",
		"missing":          filepath.Join(dir, "missing", "fake-op"),
		"a directory":      dir,
		"not executable":   notExecutable,
	} {
		p := &secret.OpProvider{Path: path, Env: env}
		values, err := p.Resolve(context.Background(), []string{refToken})
		if values != nil {
			t.Errorf("%s: got a value", name)
		}
		e := requireKind(t, err, secret.KindUnavailable)
		if e.Ref != refToken {
			t.Errorf("%s: Ref = %q", name, e.Ref)
		}
	}

	// Control: the same stand-in by its absolute path does answer.
	values, err := fakeProvider(t, env...).Resolve(context.Background(), []string{refToken})
	if err != nil || len(values) != 1 || values[0].Reveal() != "answered" {
		t.Errorf("the stand-in by absolute path: %d values, %v", len(values), err)
	}
}

func TestOpResolveValueShape(t *testing.T) {
	ctx := context.Background()
	refs := []string{refToken}

	t.Run("stdout is the value as it is", func(t *testing.T) {
		const out = "  line one\nline two \n\n"
		values, err := fakeProvider(t, "FAKE_OP_MODE=emit", "FAKE_OP_STDOUT="+out).Resolve(ctx, refs)
		if err != nil || len(values) != 1 || values[0].Reveal() != out {
			t.Errorf("%d values, %v; want stdout unchanged", len(values), err)
		}
	})

	t.Run("stderr with exit code 0 is ignored", func(t *testing.T) {
		values, err := fakeProvider(t, "FAKE_OP_MODE=emit", "FAKE_OP_STDOUT="+dummyToken, "FAKE_OP_STDERR=warning: something\n").Resolve(ctx, refs)
		if err != nil || len(values) != 1 || values[0].Reveal() != dummyToken {
			t.Errorf("%d values, %v", len(values), err)
		}
	})

	t.Run("empty stdout", func(t *testing.T) {
		_, err := fakeProvider(t, "FAKE_OP_MODE=emit", "FAKE_OP_STDERR=not an error\n").Resolve(ctx, refs)
		requireKind(t, err, secret.KindInvalidValue)
	})

	t.Run("empty value from the mock", func(t *testing.T) {
		m := opmock.New(t)
		m.SetSecret(refToken, "")
		_, err := mockProvider(t, m).Resolve(ctx, refs)
		requireKind(t, err, secret.KindInvalidValue)
	})

	t.Run("64 KiB is accepted", func(t *testing.T) {
		values, err := fakeProvider(t, "FAKE_OP_MODE=fill", "FAKE_OP_BYTES=65536").Resolve(ctx, refs)
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if got := values[0].Reveal(); len(got) != 65536 || strings.Trim(got, "x") != "" {
			t.Errorf("the value has %d bytes, want 65536 of x", len(got))
		}
	})

	t.Run("more than 64 KiB is rejected", func(t *testing.T) {
		for _, size := range []string{"65537", "1000000"} {
			values, err := fakeProvider(t, "FAKE_OP_MODE=fill", "FAKE_OP_BYTES="+size).Resolve(ctx, refs)
			if values != nil {
				t.Errorf("%s bytes: got a value", size)
			}
			requireKind(t, err, secret.KindInvalidValue)
		}
	})
}

// A failing op must not get its stdout into the error, whatever it printed.
func TestOpResolveFailureKeepsStdoutOut(t *testing.T) {
	p := fakeProvider(t,
		"FAKE_OP_MODE=emit",
		"FAKE_OP_STDOUT="+dummyToken,
		"FAKE_OP_STDERR=first line\nthe last line\n",
		"FAKE_OP_EXIT=3",
	)
	values, err := p.Resolve(context.Background(), []string{refToken})
	if values != nil {
		t.Error("got a value from a failing op")
	}
	e := requireKind(t, err, secret.KindFailed)
	if e.ExitCode != 3 || e.Detail != "the last line" {
		t.Errorf("ExitCode = %d, Detail = %q; want 3 and the last line of stderr", e.ExitCode, e.Detail)
	}
	requireErrorNoLeak(t, err, dummyToken)
}

func TestOpDetail(t *testing.T) {
	long := strings.Repeat("é", 400)
	tests := []struct {
		name   string
		stderr string
		want   string
	}{
		{"last line", "one\ntwo\nthree\n", "three"},
		{"no line break at the end", "one\ntwo", "two"},
		{"empty lines at the end", "one\nreal\n\n   \n\t\n", "real"},
		{"control characters", "\x1b[31m[ERROR]\x1b[0m bad\tthing\r\n", "[31m[ERROR] [0m bad thing"},
		{"cut to 300 characters", "short\n" + long + "\n", strings.Repeat("é", 300)},
		{"only the end of a long stderr is kept", strings.Repeat("x", 10000) + "\nthe end\n", "the end"},
		{"nothing", "", ""},
		{"blank", " \n\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := fakeProvider(t, "FAKE_OP_MODE=emit", "FAKE_OP_STDERR="+tt.stderr, "FAKE_OP_EXIT=1")
			_, err := p.Resolve(context.Background(), []string{refToken})
			e := requireKind(t, err, secret.KindFailed)
			if e.Detail != tt.want {
				t.Errorf("Detail = %q, want %q", e.Detail, tt.want)
			}
			if e.ExitCode != 1 {
				t.Errorf("ExitCode = %d, want 1", e.ExitCode)
			}
		})
	}
}
