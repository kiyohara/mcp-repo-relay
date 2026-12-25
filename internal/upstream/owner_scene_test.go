//go:build linux || darwin

package upstream

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// The scenes of the owner check (docs/dev/design/m2-owner-check/ §8.3, §7.4):
// StartExec starts owner-test-child (owner_roles_test.go) in a session of its
// own, as in the product, and requests with the dummy token go through
// Upstream.Dial. The other side ("impostor") is a listener of the test
// process, or a process of the test binary. Each scene checks that the check
// refused (and when), and that the token reached nobody but the child.

// ownerSpec is a spec for owner-test-child on a port of its own.
func (h *harness) ownerSpec(flags ...string) ExecSpec {
	h.t.Helper()
	port := pickPort(h.t)
	args := append([]string{ownerChildArg, "-witness", h.dir, "-port", strconv.Itoa(port)}, flags...)
	return ExecSpec{Path: h.exe, Args: args, Env: Env{raceexit.Entry}, Port: port}
}

// waitText waits until the output of the children contains text.
func (h *harness) waitText(text string) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(h.text(), text) {
		if time.Now().After(deadline) {
			h.t.Fatalf("the children did not print %q", text)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// childTokens counts the requests with the token that reached the child.
func (h *harness) childTokens() int { return strings.Count(h.text(), "child got token") }

// requireOwnerLog checks that the failed check was logged once, with when.
func (h *harness) requireOwnerLog(when string) {
	h.t.Helper()
	logs := h.logs.String()
	const message = "the listener on the upstream's port could not be verified; stopping the upstream"
	if n := strings.Count(logs, message); n != 1 {
		h.t.Fatalf("the failed check was logged %d times, want 1", n)
	}
	if !strings.Contains(logs, "when="+when) {
		h.t.Fatalf("the failed check was not logged with when=%s", when)
	}
	if strings.Contains(logs, dummyToken) {
		h.t.Fatal("the log carries the dummy token")
	}
}

// impostor is a listener of the test process on the port of the child. It
// counts the connections it accepted and the requests with the token.
type impostor struct {
	listener net.Listener
	server   *http.Server
	accepted atomic.Int64
	tokens   atomic.Int64
}

// startImpostor listens on 127.0.0.1:port (trying for a while, the child may
// just have closed it) and answers every request with status.
func startImpostor(t *testing.T, port int, reusePort bool, status int) *impostor {
	t.Helper()
	listener, err := listenRetry(modeLoopback4, port, reusePort, 2*time.Second)
	if err != nil {
		t.Fatalf("the impostor could not take port %d: %v", port, err)
	}
	imp := serveAsImpostor(listener, status)
	t.Cleanup(imp.Close)
	return imp
}

func serveAsImpostor(listener net.Listener, status int) *impostor {
	imp := &impostor{listener: listener}
	imp.server = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hasToken(r) {
				imp.tokens.Add(1)
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "impostor")
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				imp.accepted.Add(1)
			}
		},
	}
	go func() { _ = imp.server.Serve(listener) }()
	return imp
}

// Close stops the impostor. The listener is closed here, before Close
// returns: Server.Close closes only the listeners that Serve has got to, and
// Serve runs in a goroutine of its own that may not have started yet (it
// would then close the listener later, at a time nobody chose).
func (i *impostor) Close() {
	_ = i.server.Close()
	_ = i.listener.Close()
}

// requestThrough sends one GET with the dummy token to the upstream, over a
// new connection from Dial, and returns status and body.
func requestThrough(up Upstream) (int, string, error) {
	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return up.Dial(ctx)
			},
		},
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, up.URL().String()+"/call", nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+dummyToken)
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

// postDirect sends a POST to the child itself, past the owner check (for the
// control endpoints of owner-test-child).
func postDirect(t *testing.T, up Upstream, path string) {
	t.Helper()
	if err := postTo(up.URL().String() + path); err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
}

func postTo(url string) error {
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("status " + strconv.Itoa(resp.StatusCode))
	}
	return nil
}

// requireRefused checks that a request through Dial failed because of the
// owner check, and that Dial now fails at once.
func requireRefused(t *testing.T, up Upstream) *OwnerError {
	t.Helper()
	status, body, err := requestThrough(up)
	if err == nil {
		t.Fatalf("the request went through: %d %q", status, body)
	}
	if !errors.Is(err, ErrNotVerified) {
		t.Fatalf("request error = %v, want one that wraps ErrNotVerified", err)
	}
	conn, err := up.Dial(context.Background())
	if err == nil {
		_ = conn.Close()
		t.Fatal("Dial after a failed check succeeded")
	}
	var ownerErr *OwnerError
	if !errors.As(err, &ownerErr) {
		t.Fatalf("Dial error = %v (%T), want an *OwnerError", err, err)
	}
	return ownerErr
}

// requireStartOwner checks that the start failed with StageOwner and one of
// the reasons, and that nothing is left.
func requireStartOwner(t *testing.T, h *harness, up Upstream, err error, reasons ...OwnerReason) {
	t.Helper()
	if err == nil {
		h.stopAtCleanup(up)
		t.Fatal("StartExec succeeded")
	}
	cause := requireStartError(t, err, StageOwner)
	var ownerErr *OwnerError
	if !errors.As(cause, &ownerErr) || !errors.Is(err, ErrNotVerified) {
		t.Fatalf("cause = %v (%T), want an *OwnerError", cause, cause)
	}
	ok := false
	for _, reason := range reasons {
		ok = ok || ownerErr.Reason == reason
	}
	if !ok {
		t.Fatalf("reason = %q, want one of %q", ownerErr.Reason, reasons)
	}
	if !strings.Contains(err.Error(), "--listen-host 127.0.0.1") {
		t.Fatalf("the error at ready has no hint: %v", err)
	}
	h.requireOwnerLog("ready")
	h.requireAnnouncedGone()
}

// startDirect is startExec without the retry of the harness: in these
// scenes the port is taken on purpose.
func (h *harness) startDirect(s ExecSpec, o Options, hooks execHooks) (Upstream, error) {
	return startExec(context.Background(), s, o, hooks)
}

// S1: the impostor takes the port before the child starts. The child stays
// alive after its listen fails, so that the start gets to the check.
func TestOwnerSceneS1(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec("-keep-on-bind-failure")
	imp := startImpostor(t, spec.Port, false, http.StatusOK)
	up, err := h.startDirect(spec, h.opts(), defaultExecHooks)
	requireStartOwner(t, h, up, err, OwnerNoListener, OwnerOther)
	if imp.tokens.Load() != 0 {
		t.Fatal("the token reached the impostor")
	}
}

// S4: as S1, the impostor answers 404 and any status counts as ready.
func TestOwnerSceneS4(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec("-keep-on-bind-failure")
	imp := startImpostor(t, spec.Port, false, http.StatusNotFound)
	opts := h.opts()
	opts.ReadyAnyStatus = true
	up, err := h.startDirect(spec, opts, defaultExecHooks)
	requireStartOwner(t, h, up, err, OwnerNoListener, OwnerOther)
	if imp.tokens.Load() != 0 {
		t.Fatal("the token reached the impostor")
	}
}

// S2 and S3: the child has started but not listened yet when the impostor
// takes the port. In S2 the child stays alive after its listen fails (the
// check refuses); in S3 it exits (the start fails as StageExited, or as
// StageOwner if the check came first).
func TestOwnerSceneS2S3(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{true, false} {
		name := "S3 child exits"
		if keep {
			name = "S2 child stays"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			signal := filepath.Join(h.dir, "listen-now")
			flags := []string{"-wait-file", signal}
			if keep {
				flags = append(flags, "-keep-on-bind-failure")
			}
			spec := h.ownerSpec(flags...)
			type result struct {
				up  Upstream
				err error
			}
			done := make(chan result, 1)
			go func() {
				up, err := h.startDirect(spec, h.opts(), defaultExecHooks)
				done <- result{up, err}
			}()
			h.proc("child")
			imp := startImpostor(t, spec.Port, false, http.StatusOK)
			if err := os.WriteFile(signal, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			r := <-done
			if keep {
				requireStartOwner(t, h, r.up, r.err, OwnerNoListener, OwnerOther)
			} else {
				if r.err == nil {
					h.stopAtCleanup(r.up)
					t.Fatal("StartExec succeeded")
				}
				var startErr *StartError
				if !errors.As(r.err, &startErr) || (startErr.Stage != StageExited && startErr.Stage != StageOwner) {
					t.Fatalf("error = %v, want a *StartError of StageExited or StageOwner", r.err)
				}
				t.Logf("S3 ended with stage %s", startErr.Stage)
				h.requireAnnouncedGone()
			}
			if imp.tokens.Load() != 0 {
				t.Fatal("the token reached the impostor")
			}
		})
	}
}

// G: the child listens with SO_REUSEPORT from the start.
func TestOwnerSceneG(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec("-reuseport")
	up, err := h.startDirect(spec, h.opts(), defaultExecHooks)
	requireStartOwner(t, h, up, err, OwnerReusePort)
}

// TestOwnerSceneRuntime is R1 to R3: after a request that reached the child,
// the child closes its listener (R1: and exits; R2: and exits, a grandchild
// keeping its output open; R3: and stays alive), and the impostor takes the
// port. The next request is refused, the upstream stops the child, and Done
// closes.
func TestOwnerSceneRuntime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{"R1 exits", []string{"-exit-after-close"}},
		{"R2 exits, grandchild keeps the output", []string{"-exit-after-close", "-linger"}},
		{"R3 stays alive", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			spec := h.ownerSpec(tc.flags...)
			up := h.startSpec(&spec, h.opts())

			if status, body, err := requestThrough(up); err != nil || status != http.StatusOK || strings.TrimSpace(body) != "child" {
				t.Fatalf("first request: %d %q %v", status, body, err)
			}
			h.waitText("child got token")
			postDirect(t, up, "/close")
			h.waitText("closed")
			imp := startImpostor(t, spec.Port, false, http.StatusOK)

			ownerErr := requireRefused(t, up)
			if ownerErr.Reason != OwnerChanged && ownerErr.Reason != OwnerNoListener {
				t.Fatalf("reason = %q, want changed or no_listener", ownerErr.Reason)
			}
			h.requireOwnerLog("before_dial")
			waitDone(t, up)
			var exitErr *ExitError
			switch err := up.Err(); {
			case errors.Is(err, ErrNotVerified):
				t.Logf("Err: the latch came first: %v", err)
			case errors.As(err, &exitErr) && tc.flags != nil:
				t.Logf("Err: the exit came first: %v", err)
			default:
				t.Fatalf("Err() = %v, want an *OwnerError (or, if the child exits on its own, an *ExitError)", err)
			}
			if _, err := stopNow(t, up); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			requireGone(t, "the child", witnessPath(h.dir, "child"))
			requireGone(t, "the grandchild", witnessPath(h.dir, "linger"))
			if imp.tokens.Load() != 0 || h.childTokens() != 1 {
				t.Fatalf("tokens: impostor %d (want 0), child %d (want 1)", imp.tokens.Load(), h.childTokens())
			}
		})
	}
}

// TestOwnerSceneGLateHook is G' with the hooks: between the check before the
// dial and the dial, the child turns SO_REUSEPORT on and the impostor binds
// the port with SO_REUSEPORT too; it closes again before the check after
// the dial. That check refuses.
//
// The impostor must be gone, not closing, when the check after the dial
// reads the table. On Linux, /proc/self/net/tcp is a seq_file, read in
// parts. If the impostor closes in the middle of the read, the read may keep
// the impostor's row and miss the child's; the check then sees one listener
// that is not the child's, and refuses with "changed" instead. (A test that
// closed the impostor right after its row was read got "changed" every time;
// why the child's row is the one missed, from the order of the rows inside
// the kernel, has not been checked: see the note in
// docs/dev/design/m2-owner-check/ §3.2.2.) So impostor.Close closes the
// listener before it returns, and the test is not parallel: a process that a
// parallel test forks holds a copy of the listener until it calls exec, and
// the listener stays open until then (see ownGroup).
func TestOwnerSceneGLateHook(t *testing.T) {
	h := newHarness(t)
	spec := h.ownerSpec()
	var imp *impostor
	var once sync.Once
	var hookErr error
	hooks := defaultExecHooks
	hooks.beforeDial = func() {
		once.Do(func() {
			if err := postTo(loopbackURL(spec.Port).String() + "/reuseport"); err != nil {
				hookErr = err
				return
			}
			listener, err := rawListen(modeLoopback4, spec.Port, true)
			if err != nil {
				hookErr = err
				return
			}
			imp = serveAsImpostor(listener, http.StatusOK)
		})
	}
	hooks.afterDial = func() {
		if imp != nil {
			imp.Close()
		}
	}
	up, err := h.run(context.Background(), &spec, h.opts(), hooks)
	if err != nil {
		t.Fatalf("startExec: %v", err)
	}
	h.stopAtCleanup(up)

	ownerErr := requireRefused(t, up)
	if hookErr != nil || imp == nil {
		t.Fatalf("the hook could not set the scene: %v", hookErr)
	}
	if ownerErr.Reason != OwnerReusePort && ownerErr.Reason != OwnerOther {
		t.Fatalf("reason = %q, want reuse_port (or other_listener)", ownerErr.Reason)
	}
	h.requireOwnerLog("after_dial")
	waitDone(t, up)
	if !errors.Is(up.Err(), ErrNotVerified) {
		t.Fatalf("Err() = %v, want one that wraps ErrNotVerified", up.Err())
	}
	if imp.tokens.Load() != 0 || h.childTokens() != 0 {
		t.Fatalf("tokens: impostor %d, child %d; want 0 and 0", imp.tokens.Load(), h.childTokens())
	}
}

// TestOwnerSceneGLateRace is G' without hooks: the child turns SO_REUSEPORT
// on, and the impostor binds, accepts for a moment and closes, again and
// again, while requests go through Dial. The number of requests ends it.
// The first refused request latches, and the later ones are refused by the
// latch without a check: what races is the first request (the hook form,
// TestOwnerSceneGLateHook, makes each gap deterministic).
func TestOwnerSceneGLateRace(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec()
	up := h.startSpec(&spec, h.opts())
	postDirect(t, up, "/reuseport")

	var tokens, binds atomic.Int64
	stop := make(chan struct{})
	// The requests start only once the other listener has shared the port:
	// a run in which it never did would not have raced.
	firstBind := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			listener, err := rawListen(modeLoopback4, spec.Port, true)
			if err != nil {
				time.Sleep(100 * time.Microsecond)
				continue
			}
			binds.Add(1)
			once.Do(func() { close(firstBind) })
			imp := serveAsImpostor(listener, http.StatusOK)
			time.Sleep(300 * time.Microsecond)
			imp.Close()
			tokens.Add(imp.tokens.Load())
		}
	}()
	select {
	case <-firstBind:
	case <-time.After(10 * time.Second):
		close(stop)
		wg.Wait()
		t.Fatal("the other listener could not share the port: no race")
	}
	refused := 0
	for range 50 {
		if _, _, err := requestThrough(up); err != nil {
			if !errors.Is(err, ErrNotVerified) {
				t.Errorf("request error = %v, want one that wraps ErrNotVerified", err)
			}
			refused++
		}
	}
	close(stop)
	wg.Wait()
	t.Logf("G' race: requests 50, refused %d, impostor binds %d", refused, binds.Load())
	if refused != 50 {
		t.Fatalf("refused %d of 50 requests, want all", refused)
	}
	if tokens.Load() != 0 || h.childTokens() != 0 {
		t.Fatalf("tokens: impostor %d, child %d; want 0 and 0", tokens.Load(), h.childTokens())
	}
	waitDone(t, up)
	if !errors.Is(up.Err(), ErrNotVerified) {
		t.Fatalf("Err() = %v, want one that wraps ErrNotVerified", up.Err())
	}
}

// TestOwnerSceneGapA is gap A with the hooks: between the check before the
// dial and the dial, the child closes its listener and the impostor takes
// the port. The dial reaches the impostor; the check after it refuses.
func TestOwnerSceneGapA(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec()
	var imp *impostor
	var once sync.Once
	var hookErr error
	hooks := defaultExecHooks
	hooks.beforeDial = func() {
		once.Do(func() {
			if err := postTo(loopbackURL(spec.Port).String() + "/close"); err != nil {
				hookErr = err
				return
			}
			listener, err := listenRetry(modeLoopback4, spec.Port, false, 2*time.Second)
			if err != nil {
				hookErr = err
				return
			}
			imp = serveAsImpostor(listener, http.StatusOK)
		})
	}
	up, err := h.run(context.Background(), &spec, h.opts(), hooks)
	if err != nil {
		t.Fatalf("startExec: %v", err)
	}
	h.stopAtCleanup(up)
	t.Cleanup(func() {
		if imp != nil {
			imp.Close()
		}
	})

	ownerErr := requireRefused(t, up)
	if hookErr != nil || imp == nil {
		t.Fatalf("the hook could not set the scene: %v", hookErr)
	}
	requireReason(t, "gap A", ownerErr.Reason, OwnerChanged)
	h.requireOwnerLog("after_dial")
	waitDone(t, up)
	if !errors.Is(up.Err(), ErrNotVerified) {
		t.Fatalf("Err() = %v, want one that wraps ErrNotVerified", up.Err())
	}
	if imp.tokens.Load() != 0 || h.childTokens() != 0 {
		t.Fatalf("tokens: impostor %d, child %d; want 0 and 0", imp.tokens.Load(), h.childTokens())
	}
}

// joiner is an owner-test-joiner process started by the test.
type joiner struct {
	cmd *exec.Cmd
	out *recorder
}

// startJoiner starts owner-test-joiner, which tries to join the group pgid
// and then takes port. With setsid, a process of the test binary is started
// in a session of its own, and the joiner is its child: in that session, but
// not its leader (a leader could never change its group, whatever the group
// it wanted).
func startJoiner(t *testing.T, h *harness, pgid, port int, setsid bool) *joiner {
	t.Helper()
	j := &joiner{out: &recorder{}}
	args := []string{ownerJoinerArg, "-pgid", strconv.Itoa(pgid), "-port", strconv.Itoa(port), "-witness", h.dir}
	if setsid {
		args = append(args, "-via-session")
	}
	j.cmd = exec.Command(h.exe, args...)
	j.cmd.Env = []string{raceexit.Entry}
	j.cmd.Stdout = j.out
	j.cmd.Stderr = j.out
	j.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: setsid}
	if err := j.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if setsid {
			// The leader and the joiner are one group, the leader's.
			_ = syscall.Kill(-j.cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = j.cmd.Process.Kill()
		_ = j.cmd.Wait()
		requireGone(t, "the joiner", witnessPath(h.dir, "joiner"))
	})
	return j
}

func (j *joiner) waitLine(t *testing.T, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for line := range strings.Lines(j.out.String()) {
			if strings.HasPrefix(line, prefix) {
				return strings.TrimSpace(line)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the joiner did not print %q; output:\n%s", prefix, j.out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestOwnerSceneJ is J: a process of the session of the test (which is not
// a session leader, like the terminal of a hub in the foreground, or a
// child of the hub such as op), or of a session of its own, tries to join
// the group of the child, and takes the port before the child listens. The
// join fails (EPERM: the child is in a session of its own), and the check
// refuses.
func TestOwnerSceneJ(t *testing.T) {
	t.Parallel()
	for _, setsid := range []bool{false, true} {
		name := "same session"
		if setsid {
			name = "another session"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			signal := filepath.Join(h.dir, "listen-now")
			spec := h.ownerSpec("-wait-file", signal, "-keep-on-bind-failure")
			type result struct {
				up  Upstream
				err error
			}
			done := make(chan result, 1)
			go func() {
				up, err := h.startDirect(spec, h.opts(), defaultExecHooks)
				done <- result{up, err}
			}()
			child := h.proc("child")
			j := startJoiner(t, h, child.pid, spec.Port, setsid)
			if got := j.waitLine(t, "joiner setpgid="); got != "joiner setpgid=EPERM" {
				t.Fatalf("the joiner: %q, want EPERM", got)
			}
			if got := j.waitLine(t, "joiner b"); got != "joiner bound" {
				t.Fatalf("the joiner: %q, want bound", got)
			}
			if err := os.WriteFile(signal, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			r := <-done
			requireStartOwner(t, h, r.up, r.err, OwnerNoListener, OwnerOther)
			if strings.Contains(j.out.String(), "joiner got token") {
				t.Fatal("the token reached the joiner")
			}
		})
	}
}

// TestOwnerSceneJDescendant records what stays outside the guard: a
// descendant of the child (in the session of the child) can leave the group,
// join it again, and listen on the port in place of the child. The check
// passes and the token reaches it.
func TestOwnerSceneJDescendant(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	spec := h.ownerSpec("-descendant-joiner")
	up := h.startSpec(&spec, h.opts())
	h.waitText("joiner setpgid=ok")
	h.waitText("joiner bound")
	status, body, err := requestThrough(up)
	if err != nil || status != http.StatusOK || strings.TrimSpace(body) != "joiner" {
		t.Fatalf("request: %d %q %v; want the answer of the joiner", status, body, err)
	}
	h.waitText("joiner got token")
	if _, err := stopNow(t, up); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	// It joined the group again, so Stop stops it too.
	requireGone(t, "the joiner", witnessPath(h.dir, "joiner"))
}

var sessionLine = regexp.MustCompile(`(?m)^session sid=(-?\d+) pgid=(\d+) tty=(\w+)$`)

// TestOwnerSceneSession is the scene of the session and the terminal (§7.4):
// the child is the leader of a session and of a group of its own, and has
// no controlling terminal. SIGINT and SIGHUP sent to the group of the "hub"
// (a process of the test binary that runs StartExec and catches them, as the
// hub does) do not reach the child; the Stop of the hub stops it.
//
// The hub here has no controlling terminal either (no pty is opened): the
// signals of a real terminal are left to the manual test of O2.
func TestOwnerSceneSession(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	port := pickPort(t)
	hubOut := &recorder{}
	h.text = hubOut.String
	cmd := exec.Command(h.exe, ownerHubArg, "-port", strconv.Itoa(port), "--", "-witness", h.dir, "-report-session")
	cmd.Env = []string{raceexit.Entry}
	cmd.Stdout = hubOut
	cmd.Stderr = hubOut
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	hubDone := make(chan struct{})
	var hubErr error
	go func() {
		hubErr = cmd.Wait()
		close(hubDone)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-hubDone
	})

	h.waitText("hub ready")
	child := h.proc("child")
	m := sessionLine.FindStringSubmatch(hubOut.String())
	if m == nil {
		t.Fatalf("the child did not report its session; output:\n%s", hubOut.String())
	}
	if m[1] != strconv.Itoa(child.pid) || m[2] != strconv.Itoa(child.pid) {
		t.Fatalf("child pid %d: sid %s, pgid %s; want both to be its pid", child.pid, m[1], m[2])
	}
	if m[3] != "error" {
		t.Fatalf("the child could open /dev/tty (%s); it must have no controlling terminal", m[3])
	}

	hub := cmd.Process.Pid
	if pgid, err := syscall.Getpgid(hub); err != nil || pgid != hub {
		t.Fatalf("the group of the hub is %d (%v), want its pid %d", pgid, err, hub)
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP} {
		if err := syscall.Kill(-hub, sig); err != nil {
			t.Fatal(err)
		}
		h.waitText("hub got " + sig.String())
	}
	requireAlive(t, "the child after SIGINT and SIGHUP to the group of the hub", child.witness)

	if _, err := io.WriteString(stdin, "stop\n"); err != nil {
		t.Fatal(err)
	}
	h.waitText("hub stopped err=<nil>")
	requireGone(t, "the child", child.witness)
	select {
	case <-hubDone:
		if hubErr != nil {
			t.Fatalf("the hub: %v", hubErr)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the hub did not exit")
	}
}
