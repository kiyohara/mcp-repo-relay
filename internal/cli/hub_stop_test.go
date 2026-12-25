package cli

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// Tests of the stop request of a hub (docs/dev/design/m3-lifecycle/ §3.2,
// §6.1, §11.2 for P10): the one "stopping" state that the signals and
// RequestStop share, and which hub processes take POST /_relay/stop.
//
// The tests of bound hubs are not parallel, for the reason in
// hub_records_test.go (a hub.lock is held open while hubs are started).

// ---- the shared state, in this process ----

// stopWatch is watchStops on a channel of the test, with its log.
type stopWatch struct {
	ctx         context.Context
	requestStop func()
	signals     chan os.Signal
	log         *syncBuffer
}

func newStopWatch(t *testing.T) *stopWatch {
	t.Helper()
	w := &stopWatch{signals: make(chan os.Signal), log: &syncBuffer{}}
	var stop func()
	w.ctx, w.requestStop, stop = watchStops(context.Background(), slog.New(slog.NewTextHandler(w.log, nil)), w.signals)
	t.Cleanup(stop)
	return w
}

// send hands sig to the watch; the channel is unbuffered, so the watch has
// taken it when send returns.
func (w *stopWatch) send(t *testing.T, sig os.Signal) {
	t.Helper()
	select {
	case w.signals <- sig:
	case <-time.After(hubWait):
		t.Fatal("the watch did not take the signal")
	}
}

// waitLog waits until the log has msg (the watch logs after it has taken
// the signal).
func (w *stopWatch) waitLog(t *testing.T, msg string) {
	t.Helper()
	deadline := time.Now().Add(hubWait)
	for !strings.Contains(w.log.String(), msg) {
		if time.Now().After(deadline) {
			t.Fatalf("the log has no %q: %q", msg, w.log.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *stopWatch) count(msg string) int { return strings.Count(w.log.String(), `msg="`+msg+`"`) }

// TestWatchStops: whichever of a signal and a stop request comes first
// cancels; what comes later does nothing more. A signal after a request is
// warned about as one after a signal (D44); a request after a signal, or
// after a request, writes nothing (§3.2).
func TestWatchStops(t *testing.T) {
	t.Parallel()
	t.Run("signal first", func(t *testing.T) {
		t.Parallel()
		w := newStopWatch(t)
		w.send(t, syscall.SIGTERM)
		w.waitLog(t, msgStopping)
		if w.ctx.Err() == nil {
			t.Fatal("the signal did not cancel")
		}
		before := w.log.String()
		w.requestStop()
		w.requestStop()
		// The watch is idle again (it logged the signal), and requestStop
		// runs in this goroutine: what it writes is there now.
		if got := w.log.String(); got != before {
			t.Errorf("the stop requests after the signal wrote %q", strings.TrimPrefix(got, before))
		}
		if n := w.count(msgStopping); n != 1 {
			t.Errorf("the log has %q %d times, want once", msgStopping, n)
		}
	})
	t.Run("request first", func(t *testing.T) {
		t.Parallel()
		w := newStopWatch(t)
		w.requestStop()
		if w.ctx.Err() == nil {
			t.Fatal("the stop request did not cancel")
		}
		if got := w.log.String(); got != "" {
			t.Errorf("the stop request wrote %q", got)
		}
		w.requestStop()
		if got := w.log.String(); got != "" {
			t.Errorf("a second stop request wrote %q", got)
		}
		w.send(t, syscall.SIGINT)
		w.waitLog(t, msgAlreadyStopping)
		if n := w.count(msgStopping); n != 0 {
			t.Errorf("the log has %q %d times after a request, want none", msgStopping, n)
		}
		if !strings.Contains(w.log.String(), "level=WARN") || !strings.Contains(w.log.String(), "signal=interrupt") {
			t.Errorf("the line of the signal after the request is not the warning of D44: %q", w.log.String())
		}
	})
}

// ---- hub processes ----

// stopResponse is the answer of a hub to POST /_relay/stop.
type stopResponse struct {
	status int
	code   string // X-Relay-Error
	answer hub.StopAnswer
}

// postStop sends POST /_relay/stop with key to the hub on sock.
func postStop(t *testing.T, sock, key string) stopResponse {
	t.Helper()
	client := unixClient(sock)
	defer client.CloseIdleConnections()
	resp, err := client.Post("http://hub"+hub.StopPath, "application/json", strings.NewReader(`{"key":"`+key+`"}`))
	if err != nil {
		t.Fatalf("POST %s: %v", hub.StopPath, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	r := stopResponse{status: resp.StatusCode, code: resp.Header.Get(hub.RelayErrorHeader)}
	if r.status == http.StatusAccepted {
		if err := json.Unmarshal(body, &r.answer); err != nil {
			t.Fatalf("the body of the 202 is not JSON: %v", err)
		}
	}
	return r
}

// requireStopAccepted checks a 202 of the hub p.
func requireStopAccepted(t *testing.T, r stopResponse, p *hubProcess) {
	t.Helper()
	if r.status != http.StatusAccepted || r.code != "" || r.answer.Status != "stopping" || r.answer.PID != p.cmd.Process.Pid {
		t.Fatalf("POST %s: %+v; want 202 stopping with the pid %d; stderr:\n%s", hub.StopPath, r, p.cmd.Process.Pid, p.stderr.String())
	}
}

// requireHealthOK checks that the hub on sock answers health with 200 ok.
func requireHealthOK(t *testing.T, sock string) {
	t.Helper()
	client := unixClient(sock)
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		t.Fatalf("GET %s: %v", hub.HealthPath, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var health hub.Health
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil || resp.StatusCode != http.StatusOK || health.Status != hub.HealthOK {
		t.Fatalf("health: %d %q (%v), want 200 ok", resp.StatusCode, health.Status, err)
	}
}

// newOwnSocketHub is a bound hub (newBoundHub) whose --socket is the socket
// of its state directory, <dir>/hub.sock: the state home is short enough for
// it (shortDir). The upstream writes stopped once it has ended on the hub's
// stop, plus upstreamArgs.
func newOwnSocketHub(t *testing.T, upstreamArgs string) (b *boundHub, stopped string) {
	t.Helper()
	stopped = filepath.Join(t.TempDir(), "stopped")
	b = newBoundHub(t, `, "-stopped-file", `+strconv.Quote(stopped)+upstreamArgs, shortDir(t, "h", stateHomeExtra))
	path, ok, err := b.dir.BoundSocketPath(hub.SocketPathLimit())
	if err != nil || !ok || path != filepath.Join(b.dir.Path, "hub.sock") {
		t.Fatalf("BoundSocketPath = %q, %v, %v; want hub.sock of the state directory", path, ok, err)
	}
	b.sock = path
	return b, stopped
}

// requireStoppedClean checks the end of a bound hub that stopped as on a
// cancel: exit code 0, the upstream ended by the hub's stop (its stopped
// file; no signal to its pid), the socket gone, the records say none, and
// nothing on stdout or of the token.
func requireStoppedClean(t *testing.T, b *boundHub, p *hubProcess, stopped string) {
	t.Helper()
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	if _, err := os.Stat(stopped); err != nil {
		t.Errorf("the upstream did not end on the hub's stop: %v", err)
	}
	requireNoSocket(t, b.sock)
	if m := readMeta(t, b.dir); m.Upstream.State != state.UpstreamNone || m.HubPID != p.cmd.Process.Pid {
		t.Errorf("meta.json after the stop: hub pid %d, upstream %+v; want %d and none", m.HubPID, m.Upstream, p.cmd.Process.Pid)
	}
	if !strings.Contains(p.stderr.String(), `msg="stopping the hub"`) {
		t.Errorf("the hub did not log the stop by the caller; stderr:\n%s", p.stderr.String())
	}
	p.requireClean()
}

// TestHubStopRequest: a hub bound to its state directory, on that
// directory's socket, takes POST /_relay/stop with its key: 202 with its pid,
// and it stops as on the first signal, with exit code 0 (Y1, U2). No signal
// line: the request is no signal.
func TestHubStopRequest(t *testing.T) {
	b, stopped := newOwnSocketHub(t, "")
	p := b.startBound()
	requireHealthOK(t, b.sock)
	if r := postStop(t, b.sock, "0123456789abcdef"); r.status != http.StatusConflict || r.code != hub.CodeKeyMismatch {
		t.Fatalf("POST %s with another key: %+v; want 409 %s", hub.StopPath, r, hub.CodeKeyMismatch)
	}
	requireHealthOK(t, b.sock)
	requireStopAccepted(t, postStop(t, b.sock, b.key), p)
	requireStoppedClean(t, b, p, stopped)
	for _, msg := range []string{msgStopping, msgAlreadyStopping} {
		if strings.Contains(p.stderr.String(), msg) {
			t.Errorf("the hub logged %q without a signal", msg)
		}
	}
}

// TestHubStopFallbackSocket: the same through the fallback socket that a
// relay records when <dir>/hub.sock is too long (D75): the hub finds it with
// BoundSocketPath, which reads the record and not TMPDIR.
func TestHubStopFallbackSocket(t *testing.T) {
	limit := hub.SocketPathLimit()
	base := t.TempDir()
	// A state home under which <dir>/hub.sock does not fit.
	home := filepath.Join(base, strings.Repeat("d", max(1, limit-len(base)-stateHomeExtra+1)))
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	stopped := filepath.Join(t.TempDir(), "stopped")
	b := newBoundHub(t, `, "-stopped-file", `+strconv.Quote(stopped), home)
	if len(filepath.Join(b.dir.Path, "hub.sock")) <= limit {
		t.Fatal("hub.sock of the state directory fits; the test needs one that does not")
	}
	path, err := b.dir.ChooseFallbackSocket([]string{"TMPDIR=" + shortDir(t, "t", tmpDirExtra)}, limit)
	if err != nil {
		t.Fatal(err)
	}
	b.sock = path
	p := b.startBound()
	requireStopAccepted(t, postStop(t, b.sock, b.key), p)
	requireStoppedClean(t, b, p, stopped)
}

// TestHubStopOtherSocket: a hub bound to its state directory, but listening
// on another socket than that directory's, writes its records but answers
// /_relay/stop with 404, as an unknown path, and goes on (§5.2, §6.1).
func TestHubStopOtherSocket(t *testing.T) {
	stopped := filepath.Join(t.TempDir(), "stopped")
	// A short state home: the state directory has a socket of its own
	// (<dir>/hub.sock), which the hub is not given.
	b := newBoundHub(t, `, "-stopped-file", `+strconv.Quote(stopped), shortDir(t, "h", stateHomeExtra))
	own, ok, err := b.dir.BoundSocketPath(hub.SocketPathLimit())
	if err != nil || !ok {
		t.Fatalf("BoundSocketPath = %q, %v, %v; want the socket of the state directory", own, ok, err)
	}
	if own == b.sock {
		t.Fatal("the hub's socket is the state directory's; the test needs another")
	}
	p := b.startBound()
	if r := postStop(t, b.sock, b.key); r.status != http.StatusNotFound || r.code != hub.CodeNotFound {
		t.Fatalf("POST %s: %+v; want 404 %s", hub.StopPath, r, hub.CodeNotFound)
	}
	requireHealthOK(t, b.sock)
	if m := readMeta(t, b.dir); m.HubPID != p.cmd.Process.Pid || m.Upstream.State != state.UpstreamRunning {
		t.Errorf("meta.json: hub pid %d, upstream %+v; want %d and running", m.HubPID, m.Upstream, p.cmd.Process.Pid)
	}
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
}

// TestHubStopUnbound: a hub without --state-dir (in the foreground, or
// started with --lock-fd only) answers /_relay/stop with 404, also with its
// key.
func TestHubStopUnbound(t *testing.T) {
	t.Parallel()
	s := newHubSetup(t, "")
	s.hubArgs = []string{"--key", "ab12cd34ef567890"}
	p := s.startReady()
	if r := postStop(t, s.sock, "ab12cd34ef567890"); r.status != http.StatusNotFound || r.code != hub.CodeNotFound {
		t.Fatalf("POST %s: %+v; want 404 %s", hub.StopPath, r, hub.CodeNotFound)
	}
	requireHealthOK(t, s.sock)
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
}

// TestHubStopLockOnly: a hub that has the relay's flags but --state-dir
// (--config-stdin, --key and --lock-fd with the hub.lock of its state
// directory), and listens on that directory's socket, is not bound: it
// answers /_relay/stop with 404, also with its key, and goes on (§6.1). Not
// parallel: it holds a hub.lock open while the hub starts, as the tests of
// bound hubs do.
func TestHubStopLockOnly(t *testing.T) {
	b, _ := newOwnSocketHub(t, "")
	lock := lockOf(t, b.dir)
	b.stdin = b.content
	b.extraFiles = []*os.File{lock.File()}
	b.hubArgs = []string{"--config-stdin", "--config-sha256", sha256Hex(b.content), "--key", b.key, "--lock-fd", "3"}
	p := b.startReady()
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if r := postStop(t, b.sock, b.key); r.status != http.StatusNotFound || r.code != hub.CodeNotFound {
		t.Fatalf("POST %s: %+v; want 404 %s", hub.StopPath, r, hub.CodeNotFound)
	}
	requireHealthOK(t, b.sock)
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
	requireNoRecords(t, b.dir)
}

// TestHubStopThenSignal: a signal after an accepted stop request is warned
// about as a second signal (D44), and the hub still ends with 0. Both come
// while the hub holds at the ready gate (startReadyGated): Serve has started,
// and Run has not begun to stop, so the hub is there for the signal however
// slow the machine is.
func TestHubStopThenSignal(t *testing.T) {
	b, stopped := newOwnSocketHub(t, "")
	p, release := startReadyGated(t, b)
	requireStopAccepted(t, postStop(t, b.sock, b.key), p)
	p.signal(syscall.SIGINT)
	if !p.waitStderr(msgAlreadyStopping, hubWait) {
		t.Fatalf("the hub did not log %q; stderr:\n%s", msgAlreadyStopping, p.stderr.String())
	}
	release()
	requireStoppedClean(t, b, p, stopped)
	if strings.Contains(p.stderr.String(), msgStopping) {
		t.Errorf("the hub logged %q for a signal after the stop request", msgStopping)
	}
}

// TestHubSignalThenStop: a stop request after a signal gets 202 and changes
// nothing: no more lines, exit code 0. Both come while the hub holds at the
// ready gate (startReadyGated): Run has not drained the Server, so the
// handler does call RequestStop, and it is the shared "stopping" state of the
// cli that makes it do nothing (§3.2).
func TestHubSignalThenStop(t *testing.T) {
	b, stopped := newOwnSocketHub(t, "")
	p, release := startReadyGated(t, b)
	p.signal(syscall.SIGINT)
	if !p.waitStderr(msgStopping, hubWait) {
		t.Fatalf("the hub did not log %q; stderr:\n%s", msgStopping, p.stderr.String())
	}
	requireStopAccepted(t, postStop(t, b.sock, b.key), p)
	release()
	requireStoppedClean(t, b, p, stopped)
	if n := strings.Count(p.stderr.String(), msgStopping); n != 1 {
		t.Errorf("the hub logged %q %d times, want once", msgStopping, n)
	}
	if strings.Contains(p.stderr.String(), msgAlreadyStopping) {
		t.Errorf("the hub logged %q for a stop request", msgAlreadyStopping)
	}
}
