package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Tests of the records of a hub that a relay bound to its state directory
// (docs/dev/design/m3-lifecycle/ §5.2 to §5.6, §11.3 for P5a): the binding,
// meta.json and leftovers, the warning of §5.4, and Y10. The hubs run as hub
// processes (the cli-test-hub role), as in hub_relay_test.go, with the flags
// that the relay gives them.
//
// Not in parallel: these tests hold a hub.lock open while they start hubs,
// and a child that a parallel test forks would hold a copy of it until it
// calls exec (see TestHubLockFD).

// stateMarker is in the path of the state home of the tests that look for
// it: the errors of internal/state name paths, and neither the hub's log nor
// its errors may have them (the orchestrator's rule for P5a; §10.2).
const stateMarker = "q7StateHomeMarker"

// ---- the order of step 1 of §5.2 (hubRecords.start) ----

// recordCalls is a recordDir that records the calls, and answers with its
// fields.
type recordCalls struct {
	calls []string

	meta      *state.Meta // ReadMeta
	metaErr   error
	leftovers []*state.Leftovers // ReadLeftovers, one per call (the last one again)
	leftErr   error              // the first ReadLeftovers
	leftErr2  error              // the second ReadLeftovers (after WriteMeta)
	setAside  error
	carryOver error
	writeMeta error
}

func (r *recordCalls) ReadMeta() (*state.Meta, error) {
	r.calls = append(r.calls, "ReadMeta")
	return r.meta, r.metaErr
}

func (r *recordCalls) ReadLeftovers() (*state.Leftovers, error) {
	n := slices.Index(r.calls, "ReadLeftovers")
	r.calls = append(r.calls, "ReadLeftovers")
	if n < 0 && r.leftErr != nil {
		return nil, r.leftErr
	}
	if n >= 0 && r.leftErr2 != nil {
		return nil, r.leftErr2
	}
	if len(r.leftovers) == 0 {
		return nil, nil
	}
	l := r.leftovers[0]
	if len(r.leftovers) > 1 {
		r.leftovers = r.leftovers[1:]
	}
	return l, nil
}

func (r *recordCalls) SetAside(name string) error {
	r.calls = append(r.calls, "SetAside "+name)
	return r.setAside
}

func (r *recordCalls) CarryOver(prev *state.Meta) error {
	what := "CarryOver nil"
	if prev != nil {
		what = "CarryOver " + strconv.Itoa(prev.HubPID)
	}
	r.calls = append(r.calls, what)
	return r.carryOver
}

func (r *recordCalls) WriteMeta(m *state.Meta) error {
	r.calls = append(r.calls, "WriteMeta "+string(m.Upstream.State))
	return r.writeMeta
}

func TestHubRecordsStart(t *testing.T) {
	prev := &state.Meta{HubPID: 77, Upstream: state.MetaUpstream{State: state.UpstreamRunning, PID: 78}}
	errTest := errors.New("test: " + stateMarker)
	tests := []struct {
		name  string
		dir   recordCalls
		calls []string
		err   error  // nil, or the fixed error
		warn  string // the warning, as "msg|attrs"; "" for none
	}{
		{
			name:  "first start",
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver nil", "WriteMeta none", "ReadLeftovers"},
		},
		{
			name:  "carried over",
			dir:   recordCalls{meta: prev, leftovers: []*state.Leftovers{nil, {Entries: make([]state.Leftover, 1)}}},
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver 77", "WriteMeta none", "ReadLeftovers"},
			warn:  earlierUpstreamWarning + "|entries=1 dropped=0",
		},
		{
			name:  "dropped only",
			dir:   recordCalls{leftovers: []*state.Leftovers{{Dropped: 3}}},
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver nil", "WriteMeta none", "ReadLeftovers"},
			warn:  earlierUpstreamWarning + "|entries=0 dropped=3",
		},
		{
			// The earlier meta.json stays as it was: the next hub carries it
			// over (§5.3). Written first, it would be lost.
			name:  "carry over fails",
			dir:   recordCalls{meta: prev, carryOver: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver 77"},
			err:   errCarryOver,
		},
		{
			name:  "meta.json not valid",
			dir:   recordCalls{meta: nil, metaErr: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "SetAside meta.json", "CarryOver nil", "WriteMeta none", "ReadLeftovers"},
			warn:  msgRecordSetAside + "|record=meta.json",
		},
		{
			name:  "leftovers not valid",
			dir:   recordCalls{meta: prev, leftErr: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "SetAside leftovers", "CarryOver 77", "WriteMeta none", "ReadLeftovers"},
			warn:  msgRecordSetAside + "|record=leftovers",
		},
		{
			name:  "set aside fails",
			dir:   recordCalls{metaErr: errTest, setAside: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "SetAside meta.json"},
			err:   errSetAside,
		},
		{
			name:  "write fails",
			dir:   recordCalls{writeMeta: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver nil", "WriteMeta none"},
			err:   errWriteMeta,
		},
		{
			// Only the read after WriteMeta fails: 1, and nothing is set
			// aside then (the record was just written).
			name:  "reread fails",
			dir:   recordCalls{meta: prev, leftErr2: errTest},
			calls: []string{"ReadMeta", "ReadLeftovers", "CarryOver 77", "WriteMeta none", "ReadLeftovers"},
			err:   errReadLeftovers,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{
				// Only msg and the attributes, to compare.
				ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
					if a.Key == slog.TimeKey || a.Key == slog.LevelKey {
						return slog.Attr{}
					}
					return a
				},
			}))
			r := &hubRecords{dir: &tt.dir, meta: state.Meta{Upstream: state.MetaUpstream{State: state.UpstreamNone}}}
			err := r.start(logger)
			if !errors.Is(err, tt.err) || (tt.err == nil) != (err == nil) {
				t.Errorf("start = %v, want %v", err, tt.err)
			}
			if err != nil && strings.Contains(err.Error(), stateMarker) {
				t.Errorf("the error %q has the text of the error of the state directory", err)
			}
			if !slices.Equal(tt.dir.calls, tt.calls) {
				t.Errorf("calls %q\nwant  %q", tt.dir.calls, tt.calls)
			}
			want := ""
			if tt.warn != "" {
				// msg quoted as the text handler writes it, then the
				// attributes.
				msg, attrs, _ := strings.Cut(tt.warn, "|")
				want = "msg=" + strconv.Quote(msg) + " " + attrs + "\n"
			}
			if got := log.String(); got != want {
				t.Errorf("log %q, want %q", got, want)
			}
		})
	}
}

// onUpstream writes meta.json with the state, and the same HubPID and
// Started every time; an error of the write is the fixed one.
func TestHubRecordsOnUpstream(t *testing.T) {
	dir := &recordCalls{}
	started := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	r := &hubRecords{dir: dir, meta: state.Meta{HubPID: 50, Started: started}}
	if err := r.onUpstream(hub.UpstreamRecord{State: "pending", Container: "c"}); err != nil {
		t.Fatal(err)
	}
	if err := r.onUpstream(hub.UpstreamRecord{State: "running", PID: 51, Container: "c"}); err != nil {
		t.Fatal(err)
	}
	if r.meta.HubPID != 50 || !r.meta.Started.Equal(started) || r.meta.Upstream != (state.MetaUpstream{State: state.UpstreamRunning, PID: 51, Container: "c"}) {
		t.Errorf("meta = %+v", r.meta)
	}
	dir.writeMeta = errors.New("test: " + stateMarker)
	err := r.onUpstream(hub.UpstreamRecord{State: "none"})
	if err != errWriteMeta { //nolint:errorlint // the fixed error itself, wrapping nothing
		t.Errorf("onUpstream = %v, want %v", err, errWriteMeta)
	}
	if want := []string{"WriteMeta pending", "WriteMeta running", "WriteMeta none"}; !slices.Equal(dir.calls, want) {
		t.Errorf("calls %q, want %q", dir.calls, want)
	}
}

// ---- hub processes bound to a state directory ----

// boundHub is a hub process with the flags that the relay gives it:
// --config-stdin with the definition, --key, --lock-fd 3 and --state-dir.
type boundHub struct {
	*hubSetup
	home    string     // the state home
	dir     *state.Dir // the state directory of key
	root    string     // the working directory of the hub, resolved
	content []byte     // the definition
	key     string     // state.Key(root, "srv", content)
}

// newBoundHub prepares a hub process whose state home is home (made here),
// with the state directory of its key.
func newBoundHub(t *testing.T, upstreamArgs, home string) *boundHub {
	t.Helper()
	s := newHubSetup(t, upstreamArgs)
	content, err := os.ReadFile(s.config)
	if err != nil {
		t.Fatal(err)
	}
	root, err := state.ResolveRoot(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	b := &boundHub{hubSetup: s, home: home, root: root, content: content, key: state.Key(root, "srv", content)}
	if b.dir, err = state.Open(home, b.key); err != nil {
		t.Fatal(err)
	}
	return b
}

// lock takes hub.lock of dir, as the relay does. The test closes it once the
// hub has its own copy.
func lockOf(t *testing.T, dir *state.Dir) *state.Lock {
	t.Helper()
	lock, ok, err := dir.TryLock()
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v; want the lock", ok, err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	return lock
}

// setConfig replaces the definition with text, as newBoundHub would have
// written it: the key, and the state directory of that key, follow it.
func (b *boundHub) setConfig(text string) {
	b.t.Helper()
	b.writeConfig(strings.ReplaceAll(text, "@EXE@", strconv.Quote(b.exe)))
	content, err := os.ReadFile(b.config)
	if err != nil {
		b.t.Fatal(err)
	}
	b.content, b.key = content, state.Key(b.root, "srv", content)
	if b.dir, err = state.Open(b.home, b.key); err != nil {
		b.t.Fatal(err)
	}
}

// flags gives the hub the flags of the relay, with lock as descriptor 3,
// stateDir as --state-dir and key as --key.
func (b *boundHub) flags(lock *os.File, stateDir, key string) {
	b.stdin = b.content
	b.extraFiles = []*os.File{lock}
	b.hubArgs = []string{"--config-stdin", "--config-sha256", sha256Hex(b.content), "--key", key, "--lock-fd", "3", "--state-dir", stateDir}
}

// startBound starts the hub bound to b.dir, waits until it is ready, and
// closes the test's copy of the lock (the relay closes its own then).
func (b *boundHub) startBound() *hubProcess {
	b.t.Helper()
	lock := lockOf(b.t, b.dir)
	b.flags(lock.File(), b.dir.Path, b.key)
	p := b.startReady()
	if err := lock.Close(); err != nil {
		b.t.Fatal(err)
	}
	return p
}

// endBound starts the hub bound to b.dir and waits for its end, which the
// definition makes come by itself; it returns the exit code.
func (b *boundHub) endBound() (*hubProcess, int) {
	b.t.Helper()
	lock := lockOf(b.t, b.dir)
	b.flags(lock.File(), b.dir.Path, b.key)
	p := b.start()
	code := p.wait()
	_ = lock.Close()
	return p, code
}

// unreapedHub is a hub process that nobody waits for until the test kills it
// (reapKilled). Its done is closed once it has been reaped.
type unreapedHub struct {
	*hubProcess
	reapOnce sync.Once
	// reaping is set before the one Wait starts: from then on the pid may be
	// reaped at any moment, and no signal is sent to it (as opsProc).
	reaping atomic.Bool
}

// startUnreaped starts a hub process as hubSetup.start does, but nobody
// waits for it: the test that kills it reaps it (reapKilled) after the
// signal, so that the signal reaches this process and its end says why it
// ended. A process that nobody has started to reap when the test ends is
// killed, and only then reaped; one that is being reaped already gets no
// signal, and is waited for a while.
func (b *boundHub) startUnreaped() *unreapedHub {
	b.t.Helper()
	args := append([]string{hubRoleArg, "hub", "--config", b.config, "--socket", b.sock}, b.hubArgs...)
	cmd := exec.Command(b.exe, args...)
	cmd.Env = b.environ
	if cmd.Env == nil {
		cmd.Env = b.env()
	}
	cmd.Dir = b.hubSetup.dir
	if b.stdin != nil {
		cmd.Stdin = bytes.NewReader(b.stdin)
	}
	cmd.ExtraFiles = b.extraFiles
	p := &unreapedHub{
		hubProcess: &hubProcess{t: b.t, cmd: cmd, sock: b.sock, stdout: &syncBuffer{}, stderr: &syncBuffer{}, done: make(chan struct{})},
	}
	// Registered first, so it runs once the hub has been reaped and its
	// stderr is complete (as in hubSetup.start).
	b.t.Cleanup(func() { raceexit.RequireNoReport(b.t, "stderr of the hub process", p.stderr.String()) })
	cmd.Stdout, cmd.Stderr = p.stdout, p.stderr
	if err := cmd.Start(); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() {
		// The cleanup runs after the test: nothing else calls reap now.
		if !p.reaping.Load() {
			// Nobody has started to reap it: the pid is still this
			// process's (a zombie at worst), so the signal cannot reach
			// another one.
			_ = cmd.Process.Kill()
		}
		p.reap()
		select {
		case <-p.done:
		case <-time.After(hubWait):
			b.t.Errorf("the hub %d was not reaped in %s", cmd.Process.Pid, hubWait)
		}
	})
	return p
}

// startReadyUnreaped is startUnreaped until the hub serves health. As
// startReady, it starts the hub again when the upstream could not bind the
// port that the hub picked (§5.1); such a hub ends by itself, and is reaped
// here.
func (b *boundHub) startReadyUnreaped() *unreapedHub {
	b.t.Helper()
	for attempt := 1; ; attempt++ {
		p := b.startUnreaped()
		client := unixClient(p.sock)
		deadline := time.Now().Add(readyWait)
		for time.Now().Before(deadline) {
			if resp, err := client.Get("http://hub/_relay/health"); err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					client.CloseIdleConnections()
					return p
				}
			}
			if strings.Contains(p.stderr.String(), errorPrefix) {
				break // the hub ends by itself
			}
			time.Sleep(50 * time.Millisecond)
		}
		client.CloseIdleConnections()
		p.reap()
		code := p.wait()
		if attempt < portAttempts && code == ExitStartFailed && strings.Contains(p.stderr.String(), "address already in use") {
			b.t.Logf("the port of the upstream was taken; starting the hub again")
			continue
		}
		b.t.Fatalf("the hub ended with %d before it was ready; stderr:\n%s", code, p.stderr.String())
	}
}

// reap starts the one Wait of the process; later calls do nothing.
func (p *unreapedHub) reap() {
	p.reapOnce.Do(func() {
		p.reaping.Store(true)
		go func() {
			_ = p.cmd.Wait()
			close(p.done)
		}()
	})
}

// reapKilled sends SIGKILL to p, and only then waits for it, within hubWait;
// it checks that SIGKILL is what ended it.
func reapKilled(t *testing.T, p *unreapedHub) {
	t.Helper()
	p.signal(syscall.SIGKILL)
	p.reap()
	select {
	case <-p.done:
	case <-time.After(hubWait):
		t.Fatalf("the hub did not end in %s after SIGKILL", hubWait)
	}
	ws, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("the hub ended with %v, want by SIGKILL", p.cmd.ProcessState)
	}
}

// readMeta returns meta.json of dir; it must be there and valid.
func readMeta(t *testing.T, dir *state.Dir) *state.Meta {
	t.Helper()
	m, err := dir.ReadMeta()
	if err != nil || m == nil {
		t.Fatalf("ReadMeta = %+v, %v; want a record", m, err)
	}
	return m
}

// readLeftovers returns leftovers of dir, nil without one.
func readLeftovers(t *testing.T, dir *state.Dir) *state.Leftovers {
	t.Helper()
	l, err := dir.ReadLeftovers()
	if err != nil {
		t.Fatalf("ReadLeftovers: %v", err)
	}
	return l
}

// requireNoRecords fails if dir has meta.json or leftovers.
func requireNoRecords(t *testing.T, dir *state.Dir) {
	t.Helper()
	for _, name := range []string{state.MetaName, state.LeftoversName} {
		if _, err := os.Lstat(filepath.Join(dir.Path, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is there (Lstat: %v), want no record", name, err)
		}
	}
}

// earlierUpstreamWarning is the text of the warning of §5.4, as the memo
// gives it. It is written here, not taken from the cli's constant, so that a
// change of that constant shows.
const earlierUpstreamWarning = "an earlier hub may have left its upstream running; see doctor"

// warnLines returns the lines of stderr with the warning of §5.4.
func warnLines(stderr string) []string {
	var lines []string
	for line := range strings.Lines(stderr) {
		if strings.Contains(line, `msg="`+earlierUpstreamWarning+`"`) {
			lines = append(lines, line)
		}
	}
	return lines
}

// requireWarn checks that stderr has the warning of §5.4 once, at level
// WARN, with only the numbers entries and dropped: after its time field, the
// whole line is that. It returns the line.
func requireWarn(t *testing.T, stderr string, entries, dropped int) string {
	t.Helper()
	lines := warnLines(stderr)
	want := fmt.Sprintf(`level=WARN msg=%q entries=%d dropped=%d`+"\n", earlierUpstreamWarning, entries, dropped)
	if len(lines) != 1 {
		t.Fatalf("the warnings of an earlier hub are %q, want one line %q after its time", lines, want)
	}
	stamp, rest, _ := strings.Cut(lines[0], " ")
	if !strings.HasPrefix(stamp, "time=") || len(stamp) == len("time=") || rest != want {
		t.Fatalf("the warnings of an earlier hub are %q, want one line %q after its time", lines, want)
	}
	return lines[0]
}

// earlierMeta writes meta.json of dir as an earlier hub of pid hubPID would
// have left it, with upstream u.
func earlierMeta(t *testing.T, b *boundHub, hubPID int, started time.Time, u state.MetaUpstream) *state.Meta {
	t.Helper()
	m := &state.Meta{Version: 1, Root: b.root, Name: "srv", Kind: "exec", HubPID: hubPID, Started: started, Upstream: u}
	if err := b.dir.WriteMeta(m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestHubStateDirUsage: --state-dir only with --lock-fd, --key and
// --config-stdin; otherwise a usage error, and nothing is started or written.
func TestHubStateDirUsage(t *testing.T) {
	for _, tt := range []struct {
		name string
		drop string // the flag left out
	}{
		{"without --lock-fd", "--lock-fd"},
		{"without --key", "--key"},
		{"without --config-stdin", "--config-stdin"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "upstream.pid")
			b := newBoundHub(t, `, "-pidfile", `+strconv.Quote(pidFile), t.TempDir())
			lock := lockOf(t, b.dir)
			b.flags(lock.File(), b.dir.Path, b.key)
			args := b.hubArgs
			switch tt.drop {
			case "--lock-fd":
				args = slices.Delete(slices.Clone(args), 5, 7)
			case "--key":
				args = slices.Delete(slices.Clone(args), 3, 5)
			case "--config-stdin":
				args = slices.Delete(slices.Clone(args), 0, 3)
				b.stdin = nil
			}
			b.hubArgs = args
			p := b.start()
			if code := p.wait(); code != ExitError {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitError, p.stderr.String())
			}
			want := errorPrefix + "hub: --state-dir is used only with --lock-fd, --key and --config-stdin\n"
			if got := p.stderr.String(); !strings.HasPrefix(got, want) || !strings.Contains(got, "Usage:") {
				t.Errorf("stderr = %q, want %q and the usage", got, want)
			}
			p.requireClean()
			requireNothingStarted(t, b.sock, pidFile)
			requireNoRecords(t, b.dir)
		})
	}
}

// TestHubRecords: a hub bound to its state directory writes meta.json:
// none, then running with the upstream's pid once it is ready, and none
// again after a stop that confirmed the end. A hub with --lock-fd only (as
// an M2 relay starts it) writes nothing.
func TestHubRecords(t *testing.T) {
	t.Run("bound", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "upstream.pid")
		b := newBoundHub(t, `, "-pidfile", `+strconv.Quote(pidFile), t.TempDir())
		before := time.Now()
		p := b.startBound()
		pid := readPID(t, pidFile)
		m := readMeta(t, b.dir)
		want := state.Meta{
			Version: 1, Key: b.key, Root: b.root, Name: "srv", Kind: "exec",
			HubPID: p.cmd.Process.Pid, Started: m.Started,
			Upstream: state.MetaUpstream{State: state.UpstreamRunning, PID: pid},
		}
		if *m != want {
			t.Errorf("meta.json = %+v\nwant %+v", *m, want)
		}
		// Started is the hub's own time.Now() in UTC. The test does not order
		// it against its own clock (a clock that steps back would fail that);
		// it only rules out a zero or made-up time. That it never changes is
		// checked below, after the stop.
		if d := m.Started.Sub(before); m.Started.IsZero() || m.Started.Location() != time.UTC || d < -time.Hour || d > time.Hour {
			t.Errorf("started = %v, want a time in UTC near the start of the test (%v)", m.Started, before)
		}
		p.signal(syscall.SIGTERM)
		if code := p.wait(); code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
		}
		want.Upstream = state.MetaUpstream{State: state.UpstreamNone}
		if got := readMeta(t, b.dir); *got != want {
			t.Errorf("meta.json after the stop = %+v\nwant %+v", *got, want)
		}
		if l := readLeftovers(t, b.dir); l != nil {
			t.Errorf("leftovers = %+v, want none", l)
		}
		if lines := warnLines(p.stderr.String()); len(lines) != 0 {
			t.Errorf("a first hub warned of an earlier one: %q", lines)
		}
		p.requireClean()
	})
	t.Run("lock only", func(t *testing.T) {
		b := newBoundHub(t, "", t.TempDir())
		lock := lockOf(t, b.dir)
		b.extraFiles = []*os.File{lock.File()}
		b.hubArgs = []string{"--lock-fd", "3", "--key", b.key}
		p := b.startReady()
		p.signal(syscall.SIGTERM)
		if code := p.wait(); code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
		}
		requireNoRecords(t, b.dir)
	})
	t.Run("config elsewhere", func(t *testing.T) {
		// The definition is not in the working directory: the root of the
		// key is the working directory's (§5.2), not the folder of --config.
		b := newBoundHub(t, "", t.TempDir())
		elsewhere := filepath.Join(t.TempDir(), filepath.Base(b.config))
		if err := os.Rename(b.config, elsewhere); err != nil {
			t.Fatal(err)
		}
		b.config = elsewhere
		if other, err := state.ResolveRoot(filepath.Dir(elsewhere)); err != nil || state.Key(other, "srv", b.content) == b.key {
			t.Fatalf("the folder of the definition gives the same key (%v); the test proves nothing", err)
		}
		p := b.startBound()
		if m := readMeta(t, b.dir); m.Root != b.root || m.HubPID != p.cmd.Process.Pid {
			t.Errorf("meta.json = %+v, want this hub's with the root %s", m, b.root)
		}
		p.signal(syscall.SIGTERM)
		if code := p.wait(); code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
		}
		p.requireClean()
	})
}

// TestHubBindingMismatch: a hub whose --state-dir, --lock-fd and --key do not
// belong together, or whose working directory and definition give another
// key, writes no record, starts nothing and ends with ExitError (§5.2, fail
// closed).
func TestHubBindingMismatch(t *testing.T) {
	tests := []struct {
		name string
		// setup returns the lock to hand over, --state-dir and --key.
		setup func(t *testing.T, b *boundHub) (*os.File, string, string)
		want  error
	}{
		{
			// The lock of another state directory, while the hub.lock of
			// this one exists.
			name: "lock",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				if err := lockOf(t, b.dir).Close(); err != nil {
					t.Fatal(err)
				}
				other, err := state.Open(t.TempDir(), b.key)
				if err != nil {
					t.Fatal(err)
				}
				return lockOf(t, other).File(), b.dir.Path, b.key
			},
			want: errLockMismatch,
		},
		{
			// hub.lock itself, but not a regular file (one that ProbeLock
			// calls invalid): a directory, which flock takes too.
			name: "lock type",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				if err := os.Mkdir(b.dir.LockPath(), 0o700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Open(b.dir.LockPath())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = f.Close() })
				return f, b.dir.Path, b.key
			},
			want: errLockInvalid,
		},
		{
			// hub.lock itself, a regular file, but of another user (the
			// same form as ProbeLock's test in internal/state).
			name: "other owner",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				if os.Geteuid() != 0 {
					t.Skip("needs root to give a file to another user (the dev container runs the tests as root; the Mac and CI do not)")
				}
				lock := lockOf(t, b.dir)
				if err := os.Chown(b.dir.LockPath(), 12345, -1); err != nil {
					t.Fatal(err)
				}
				return lock.File(), b.dir.Path, b.key
			},
			want: errLockInvalid,
		},
		{
			// The directory of another key, with its own lock.
			name: "directory name",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				other, err := state.Open(b.home, "0123456789abcdef")
				if err != nil {
					t.Fatal(err)
				}
				return lockOf(t, other).File(), other.Path, b.key
			},
			want: errStateDirForm,
		},
		{
			// A key, and its directory and lock, that the definition and
			// --name do not give.
			name: "key",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				key := state.Key(b.root, "other", b.content)
				other, err := state.Open(b.home, key)
				if err != nil {
					t.Fatal(err)
				}
				return lockOf(t, other).File(), other.Path, key
			},
			want: errKeyMismatch,
		},
		{
			// The key of the definition in another directory: the hub
			// computes it again from its own working directory (§5.2).
			name: "working directory",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				otherRoot, err := state.ResolveRoot(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				key := state.Key(otherRoot, "srv", b.content)
				other, err := state.Open(b.home, key)
				if err != nil {
					t.Fatal(err)
				}
				return lockOf(t, other).File(), other.Path, key
			},
			want: errKeyMismatch,
		},
		{
			name: "missing directory",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				return lockOf(t, b.dir).File(), filepath.Join(t.TempDir(), "mcp-repo-relay", b.key), b.key
			},
			want: errStateDirMissing,
		},
		{
			name: "not clean",
			setup: func(t *testing.T, b *boundHub) (*os.File, string, string) {
				return lockOf(t, b.dir).File(), b.dir.Path + "/", b.key
			},
			want: errStateDirForm,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "upstream.pid")
			b := newBoundHub(t, `, "-pidfile", `+strconv.Quote(pidFile), t.TempDir())
			lock, stateDir, key := tt.setup(t, b)
			b.flags(lock, stateDir, key)
			p := b.start()
			if code := p.wait(); code != ExitError {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitError, p.stderr.String())
			}
			if got, want := p.stderr.String(), errorPrefix+"hub: "+tt.want.Error()+"\n"; got != want {
				t.Errorf("stderr = %q, want %q", got, want)
			}
			p.requireClean()
			requireNothingStarted(t, b.sock, pidFile)
			requireNoRecords(t, b.dir)
			entries, err := os.ReadDir(filepath.Dir(b.dir.Path))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				for _, name := range []string{state.MetaName, state.LeftoversName} {
					if _, err := os.Lstat(filepath.Join(filepath.Dir(b.dir.Path), e.Name(), name)); err == nil {
						t.Errorf("%s/%s was written", e.Name(), name)
					}
				}
			}
		})
	}
}

// TestHubCarriesOver: the upstream of the earlier hub's meta.json, running
// (as after a kill -9) or pending (an exec hub that ended between the record
// of pending and that of running, §11.3), goes to leftovers, and the hub
// warns with the numbers once.
func TestHubCarriesOver(t *testing.T) {
	started := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	for _, u := range []state.MetaUpstream{
		{State: state.UpstreamRunning, PID: 4242},
		{State: state.UpstreamPending},
	} {
		t.Run(string(u.State), func(t *testing.T) {
			b := newBoundHub(t, "", t.TempDir())
			earlierMeta(t, b, 4241, started, u)
			p := b.startBound()
			want := state.Leftover{HubPID: 4241, Started: started, Name: "srv", Kind: "exec", Upstream: u}
			l := readLeftovers(t, b.dir)
			if l == nil || len(l.Entries) != 1 || l.Entries[0] != want || l.Dropped != 0 {
				t.Errorf("leftovers = %+v, want the one entry %+v", l, want)
			}
			if m := readMeta(t, b.dir); m.HubPID != p.cmd.Process.Pid {
				t.Errorf("meta.json is of hub %d, want this hub %d", m.HubPID, p.cmd.Process.Pid)
			}
			p.signal(syscall.SIGTERM)
			if code := p.wait(); code != ExitOK {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
			}
			// The line has the numbers only: no pid, no container, no path.
			if line := requireWarn(t, p.stderr.String(), 1, 0); strings.Contains(line, "4242") || strings.Contains(line, "4241") || strings.Contains(line, b.home) {
				t.Errorf("the warning %q has more than the numbers", line)
			}
			p.requireClean()
		})
	}
}

// heldConfig is a definition whose exec upstream is the fake upstream of
// internal/testutil with -hold-lock holdDir: the test sees whether it runs,
// and ends it, without a signal to its pid.
func heldConfig(holdDir string) string {
	return `
[upstream]
kind = "exec"
command = @EXE@
args = ["` + fakeupstream.ChildArg + `", "http", "--listen-host", "127.0.0.1", "--port", "${port}", "` + fakeupstream.HoldLockFlag + `", ` + strconv.Quote(holdDir) + `]
ready_path = "/.well-known/oauth-protected-resource"
ready_timeout = "20s"

[inject.env]
` + fakeupstream.EnvMaxLifetime + ` = "5m"
` + raceexit.Name + ` = "` + raceexit.Value + `"
`
}

// holdsLockWithin waits within hubWait until the fake upstream pid of
// holdDir holds its lock (runs) or not, as want says. Not holding it is seen
// only by taking the lock: a lock file that is not there yet is neither.
func holdsLockWithin(holdDir string, pid int, want bool) error {
	deadline := time.Now().Add(hubWait)
	for {
		holds, err := fakeupstream.HoldsLock(holdDir, pid)
		switch {
		case err == nil && holds == want:
			return nil
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		}
		if time.Now().After(deadline) {
			seen := "holds its lock: " + strconv.FormatBool(holds)
			if err != nil {
				seen = "has no lock file"
			}
			return fmt.Errorf("the upstream %d %s after %s; want it to hold its lock: %v", pid, seen, hubWait, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitHoldsLock is holdsLockWithin, and fails the test when it fails.
func waitHoldsLock(t *testing.T, holdDir string, pid int, want bool) {
	t.Helper()
	if err := holdsLockWithin(holdDir, pid, want); err != nil {
		t.Fatal(err)
	}
}

// stopHoldLock ends the fake upstreams of holdDir, for a cleanup that runs
// after the hubs have been killed: it makes the stop file, and waits until
// the lock of every one of them (those of the lock files there, and the pids
// of known) can be taken. Every failure is reported.
func stopHoldLock(t *testing.T, holdDir string, known ...int) {
	t.Helper()
	if err := fakeupstream.RequestStop(holdDir); err != nil {
		t.Errorf("the stop file of the fake upstreams could not be made: %v", err)
		return
	}
	pids := slices.Clone(known)
	locks, err := filepath.Glob(filepath.Join(holdDir, "*.lock"))
	if err != nil {
		t.Errorf("looking for the locks of the fake upstreams: %v", err)
	}
	for _, name := range locks {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(name), ".lock"))
		if err != nil {
			t.Errorf("%s is not the lock of a fake upstream", filepath.Base(name))
			continue
		}
		if !slices.Contains(pids, pid) {
			pids = append(pids, pid)
		}
	}
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		if err := holdsLockWithin(holdDir, pid, false); err != nil {
			t.Errorf("a fake upstream did not stop on the stop file: %v", err)
		}
	}
}

// pidInLine is the pid attribute of a log line of the hub.
var pidInLine = regexp.MustCompile(` pid=([0-9]+)( |$)`)

// TestHubHeldPending (§11.3, exec left pending): a hub that ends after it
// has started its exec upstream, and before it has recorded its pid, leaves
// meta.json pending with no pid. The next hub carries that over to leftovers
// and warns; neither touches the upstream that was left (O-1), which the test
// ends with the stop file of -hold-lock.
//
// The hub is held at the log line "upstream process started"
// (hubHoldDirEnv, holdWriter): internal/upstream writes it after cmd.Start
// and before OnSpawn, in the goroutine that calls OnSpawn. The test depends
// on that position. Nothing of the product code changes for the hold.
func TestHubHeldPending(t *testing.T) {
	holdDir, heldDir := t.TempDir(), t.TempDir()
	// Registered before the hubs are started: it runs after their cleanups
	// have killed them, and before holdDir is removed, also when a check
	// below fails, before or after the pid of the upstream is known.
	var upstreamPID int
	t.Cleanup(func() { stopHoldLock(t, holdDir, upstreamPID) })
	b := newBoundHub(t, "", t.TempDir())
	b.setConfig(heldConfig(holdDir))
	b.environ = append(b.env(), hubHoldDirEnv+"="+heldDir)
	lock := lockOf(t, b.dir)
	b.flags(lock.File(), b.dir.Path, b.key)
	p := b.startUnreaped()
	held := filepath.Join(heldDir, strconv.Itoa(p.cmd.Process.Pid)+".held")
	if !waitForFile(held, hubWait) {
		t.Fatalf("the hub did not get to the start of its upstream; stderr:\n%s", p.stderr.String())
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	line, err := os.ReadFile(held)
	if err != nil {
		t.Fatal(err)
	}
	match := pidInLine.FindStringSubmatch(string(line))
	if match == nil {
		t.Fatalf("the held line %q has no pid", line)
	}
	if upstreamPID, err = strconv.Atoi(match[1]); err != nil || upstreamPID <= 1 {
		t.Fatalf("the held line %q has no valid pid", line)
	}

	// What the hub has written by now: pending, with no pid.
	m := readMeta(t, b.dir)
	if m.Upstream != (state.MetaUpstream{State: state.UpstreamPending}) || m.HubPID != p.cmd.Process.Pid {
		t.Fatalf("meta.json while the hub is held = %+v, want hub %d with the upstream pending and no pid", m, p.cmd.Process.Pid)
	}
	if l, ok, err := b.dir.TryLock(); err != nil || ok {
		closeLock(l)
		t.Fatalf("TryLock while the hub is held = %v, %v; want the lock held by the hub", ok, err)
	}
	// The upstream was started: it takes its lock before it listens.
	waitHoldsLock(t, holdDir, upstreamPID, true)

	reapKilled(t, p)
	if got := readMeta(t, b.dir); *got != *m {
		t.Fatalf("meta.json after the kill = %+v, want it as it was (%+v)", got, m)
	}

	b.environ = nil
	b.sock = testSocketPath(t)
	next := b.startBound()
	l := readLeftovers(t, b.dir)
	want := state.Leftover{HubPID: m.HubPID, Started: m.Started, Name: "srv", Kind: "exec", Upstream: state.MetaUpstream{State: state.UpstreamPending}}
	if l == nil || len(l.Entries) != 1 || l.Entries[0] != want || l.Dropped != 0 {
		t.Errorf("leftovers = %+v, want the one entry %+v", l, want)
	}
	next.signal(syscall.SIGTERM)
	if code := next.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, next.stderr.String())
	}
	requireWarn(t, next.stderr.String(), 1, 0)
	next.requireClean()

	// The upstream that was left still runs, and ends on the stop file.
	waitHoldsLock(t, holdDir, upstreamPID, true)
	if err := fakeupstream.RequestStop(holdDir); err != nil {
		t.Fatal(err)
	}
	waitHoldsLock(t, holdDir, upstreamPID, false)
}

// TestHubCarriesOverNinth: the ninth entry drops the oldest and counts it;
// the warning has both numbers.
func TestHubCarriesOverNinth(t *testing.T) {
	b := newBoundHub(t, "", t.TempDir())
	started := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	for i := range state.MaxLeftovers {
		// As eight earlier hubs, each carried over by the next.
		prev := &state.Meta{Version: 1, Key: b.key, Root: b.root, Name: "srv", Kind: "exec", HubPID: 100 + i, Started: started,
			Upstream: state.MetaUpstream{State: state.UpstreamRunning, PID: 200 + i}}
		if err := b.dir.CarryOver(prev); err != nil {
			t.Fatal(err)
		}
	}
	earlierMeta(t, b, 108, started, state.MetaUpstream{State: state.UpstreamRunning, PID: 208})
	p := b.startBound()
	l := readLeftovers(t, b.dir)
	if l == nil || len(l.Entries) != state.MaxLeftovers || l.Dropped != 1 || l.Entries[0].HubPID != 101 || l.Entries[state.MaxLeftovers-1].HubPID != 108 {
		t.Errorf("leftovers = %+v, want hubs 101 to 108 and 1 dropped", l)
	}
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	requireWarn(t, p.stderr.String(), state.MaxLeftovers, 1)
}

// TestHubFailedStartLeavesNone: a start that fails and is cleaned up ends
// with none (§5.2, 4 (a)), so the next hub has nothing to carry over:
// leftovers does not grow with every failed start.
func TestHubFailedStartLeavesNone(t *testing.T) {
	b := newBoundHub(t, `, "-exit"`, t.TempDir())
	for i := range 2 {
		p, code := b.endBound()
		if code != ExitStartFailed {
			t.Fatalf("start %d: exit code = %d, want %d; stderr:\n%s", i+1, code, ExitStartFailed, p.stderr.String())
		}
		if m := readMeta(t, b.dir); m.Upstream.State != state.UpstreamNone || m.HubPID != p.cmd.Process.Pid {
			t.Errorf("start %d: meta.json = %+v, want this hub's with none", i+1, m)
		}
		if l := readLeftovers(t, b.dir); l != nil {
			t.Errorf("start %d: leftovers = %+v, want none", i+1, l)
		}
		if lines := warnLines(p.stderr.String()); len(lines) != 0 {
			t.Errorf("start %d: warned of an earlier hub: %q", i+1, lines)
		}
		p.requireClean()
	}
}

// TestHubKilledLeavesRunning: a hub killed with SIGKILL leaves meta.json with
// its upstream running; the next hub carries it over and warns. Nothing is
// done to the upstream that was left, which the test stops with its stop
// file (no signal to a pid).
func TestHubKilledLeavesRunning(t *testing.T) {
	// The upstream of the next hub has the same arguments (the definition
	// makes the key): it writes the same files, and stops on the same stop
	// file.
	files := t.TempDir()
	pidFile := filepath.Join(files, "upstream.pid")
	addrFile := filepath.Join(files, "upstream.addr")
	stopFile := filepath.Join(files, "stop")
	stoppedFile := filepath.Join(files, "stopped")
	b := newBoundHub(t, `, "-pidfile", `+strconv.Quote(pidFile)+`, "-addrfile", `+strconv.Quote(addrFile)+`, "-stop-file", `+strconv.Quote(stopFile)+`, "-stopped-file", `+strconv.Quote(stoppedFile)+`, "-lifetime", "120s"`, t.TempDir())
	lock := lockOf(t, b.dir)
	b.flags(lock.File(), b.dir.Path, b.key)
	p := b.startReadyUnreaped()
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	pid := readPID(t, pidFile)
	// Read before anything else writes it (the upstream writes it before the
	// pid).
	addr, err := os.ReadFile(addrFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Stops the upstream if the test did not get that far.
		_ = os.WriteFile(stopFile, nil, 0o600)
	})
	// The hub holds the lock: the SIGKILL goes to the hub of this state
	// directory, a child of the test that nobody has reaped yet.
	if l, ok, err := b.dir.TryLock(); err != nil || ok {
		closeLock(l)
		t.Fatalf("TryLock while the hub runs = %v, %v; want the lock held by the hub", ok, err)
	}
	reapKilled(t, p)
	m := readMeta(t, b.dir)
	if m.Upstream != (state.MetaUpstream{State: state.UpstreamRunning, PID: pid}) || m.HubPID != p.cmd.Process.Pid {
		t.Errorf("meta.json after the kill = %+v, want hub %d with the upstream %d running", m, p.cmd.Process.Pid, pid)
	}

	b.sock = testSocketPath(t)
	next := b.startBound()
	l := readLeftovers(t, b.dir)
	want := state.Leftover{HubPID: m.HubPID, Started: m.Started, Name: "srv", Kind: "exec", Upstream: m.Upstream}
	if l == nil || len(l.Entries) != 1 || l.Entries[0] != want {
		t.Errorf("leftovers = %+v, want the one entry %+v", l, want)
	}
	next.signal(syscall.SIGTERM)
	if code := next.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, next.stderr.String())
	}
	requireWarn(t, next.stderr.String(), 1, 0)
	// The upstream that was left still answers (this says nothing about
	// signals; the hub has no code that would send one).
	if err := upstreamAnswers(string(addr)); err != nil {
		t.Errorf("the upstream that was left does not answer after the next hub (%v)", err)
	}
	// The next hub's upstream wrote the stopped file when that hub stopped
	// it; from here on only the one that was left can write it.
	if err := os.Remove(stoppedFile); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stopFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !waitForFile(stoppedFile, hubWait) {
		t.Error("the upstream that was left did not stop on its stop file")
	}
}

// TestHubSetsAsideRecords (Y10): a record that is not valid is renamed to
// <name>.rejected, with a warning, and the hub starts; a second one replaces
// the first .rejected. When the rename cannot be done (a directory at the
// destination), the hub ends with ExitError and starts nothing. No line of
// the hub has the text of the error of the state directory, whose path has a
// marker (§10.2).
func TestHubSetsAsideRecords(t *testing.T) {
	for _, name := range []string{state.MetaName, state.LeftoversName} {
		t.Run(name, func(t *testing.T) {
			b := newBoundHub(t, "", filepath.Join(t.TempDir(), stateMarker))
			path := filepath.Join(b.dir.Path, name)
			for i, content := range []string{"not a record 1", "not a record 2"} {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
				// The positive control: the error of internal/state names the
				// path, with the marker.
				var err error
				if name == state.MetaName {
					_, err = b.dir.ReadMeta()
				} else {
					_, err = b.dir.ReadLeftovers()
				}
				if err == nil || !strings.Contains(err.Error(), stateMarker) {
					t.Fatalf("the error of reading the record %v does not have the marker; the test proves nothing", err)
				}
				b.sock = testSocketPath(t)
				p := b.startBound()
				p.signal(syscall.SIGTERM)
				if code := p.wait(); code != ExitOK {
					t.Fatalf("start %d: exit code = %d, want %d; stderr:\n%s", i+1, code, ExitOK, p.stderr.String())
				}
				rejected, err := os.ReadFile(path + ".rejected")
				if err != nil || string(rejected) != content {
					t.Errorf("start %d: %s.rejected = %q, %v; want %q", i+1, name, rejected, err, content)
				}
				want := fmt.Sprintf(" level=WARN msg=%q record=%s\n", msgRecordSetAside, name)
				if n := strings.Count(p.stderr.String(), want); n != 1 {
					t.Errorf("start %d: the warning %q appears %d times; stderr:\n%s", i+1, want, n, p.stderr.String())
				}
				if strings.Contains(p.stderr.String(), stateMarker) {
					t.Errorf("start %d: stderr has the path of the state directory:\n%s", i+1, p.stderr.String())
				}
				if m := readMeta(t, b.dir); m.HubPID != p.cmd.Process.Pid {
					t.Errorf("start %d: meta.json = %+v, want this hub's", i+1, m)
				}
				p.requireClean()
			}
		})
	}
	t.Run("rename fails", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "upstream.pid")
		b := newBoundHub(t, `, "-pidfile", `+strconv.Quote(pidFile), filepath.Join(t.TempDir(), stateMarker))
		path := filepath.Join(b.dir.Path, state.MetaName)
		if err := os.WriteFile(path, []byte("not a record"), 0o600); err != nil {
			t.Fatal(err)
		}
		// A directory is not replaced (SetAside), also for root.
		if err := os.Mkdir(path+".rejected", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := b.dir.SetAside(state.MetaName); err == nil || !strings.Contains(err.Error(), stateMarker) {
			t.Fatalf("SetAside = %v, want an error with the marker; the test proves nothing", err)
		}
		p, code := b.endBound()
		if code != ExitError {
			t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitError, p.stderr.String())
		}
		if got, want := p.stderr.String(), errorPrefix+"hub: "+errSetAside.Error()+"\n"; got != want {
			t.Errorf("stderr = %q, want %q", got, want)
		}
		p.requireClean()
		requireNothingStarted(t, b.sock, pidFile)
		if data, err := os.ReadFile(path); err != nil || string(data) != "not a record" {
			t.Errorf("meta.json = %q, %v; want it as it was", data, err)
		}
	})
}
