package upstream

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// Another user (docs/dev/design/m2-owner-check/ §8.4). The dev container runs
// the tests as root, so a test can start processes as other users
// (SysProcAttr.Credential). Elsewhere (CI runs as a user that is not root)
// it is skipped.
//
// The test binary lives in a directory of mode 0700 that other users cannot
// enter, so it is copied into a directory of mode 0755 first, and the other
// users run the copy with that directory as their working directory.

const (
	otherUID   = 65534 // nobody: the other side
	checkerUID = 1000  // a user that is not root: the hub and its child
)

// copyTestBinary copies the test binary into a new directory of mode 0755
// and returns the directory and the copy.
func copyTestBinary(t *testing.T) (dir, exe string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err = os.MkdirTemp("", "owner-uid-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	exe = filepath.Join(dir, "upstream.test")
	// A process that another test forks holds a copy of every fd of this
	// process until it execs, so a copy of the fd open for writing would make
	// the start of the copy fail with ETXTBSY ("text file busy"). Forks wait
	// while the lock is held.
	syscall.ForkLock.RLock()
	err = os.WriteFile(exe, data, 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

// asUser starts the copy of the test binary as uid in dir and returns its
// output. It is killed at the end of the test.
func asUser(t *testing.T, dir, exe string, uid int, args ...string) *recorder {
	t.Helper()
	out, _ := asUserProc(t, dir, exe, uid, args...)
	return out
}

// asUserProc is asUser that also returns the pid, which is the id of the
// process group of the process.
func asUserProc(t *testing.T, dir, exe string, uid int, args ...string) (*recorder, int) {
	t.Helper()
	out := &recorder{}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = []string{raceexit.Entry}
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:    true,
		Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid)},
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start as uid %d: %v", uid, err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return out, cmd.Process.Pid
}

// TestOwnerOtherUIDListener: the check runs as root (here, the test
// process) and finds, in the group, a listener whose socket belongs to
// another user and has SO_REUSEPORT. A socket can share a port by
// SO_REUSEPORT only with sockets of the same user, so the trial bind of root
// fails on it as on a listener without SO_REUSEPORT, while another process of
// that user can share the port. The check must not pass it.
func TestOwnerOtherUIDListener(t *testing.T) {
	t.Parallel()
	if os.Getuid() != 0 {
		t.Skip("needs root (the dev container) to start processes as other users")
	}
	dir, exe := copyTestBinary(t)
	port := pickPort(t)
	impostorLine := "impostor uid=" + strconv.Itoa(otherUID) + " b"
	listener, pid := asUserProc(t, dir, exe, otherUID, ownerImpostorArg, "-port", strconv.Itoa(port), "-reuseport=true")
	if got := lineWith(t, listener, impostorLine); !strings.HasSuffix(got, "bound") {
		t.Fatalf("the listener of the other user could not bind: %q", got)
	}
	_, reason := findListener(defaultOwnerHooks(), pid, port, nil)
	trial := trialBind(port)
	second := asUser(t, dir, exe, otherUID, ownerImpostorArg, "-port", strconv.Itoa(port), "-reuseport=true")
	t.Logf("find: %q; trial bind as root: %q; a second listener of the other user: %s", reason, trial, lineWith(t, second, impostorLine))
	if reason == "" {
		t.Fatal("the check passed a listener of another user that has SO_REUSEPORT")
	}
}

// lineWith waits until out has a line that starts with prefix and returns
// it.
func lineWith(t *testing.T, out *recorder, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		for line := range strings.Lines(out.String()) {
			if strings.HasPrefix(line, prefix) {
				return strings.TrimSpace(line)
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no line %q; output:\n%s", prefix, out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOwnerCrossUID(t *testing.T) {
	t.Parallel()
	if os.Getuid() != 0 {
		t.Skip("needs root (the dev container) to start processes as other users")
	}
	dir, exe := copyTestBinary(t)
	impostorLine := "impostor uid=" + strconv.Itoa(otherUID) + " b"

	// (1) The hub and its child are root; the other side is uid 65534.
	t.Run("root against another user", func(t *testing.T) {
		t.Parallel()

		t.Run("the other user has the port first", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			spec := h.ownerSpec("-keep-on-bind-failure")
			imp := asUser(t, dir, exe, otherUID, ownerImpostorArg, "-port", strconv.Itoa(spec.Port))
			if got := lineWith(t, imp, impostorLine); !strings.HasSuffix(got, "bound") {
				t.Fatalf("the other user could not take the port: %q", got)
			}
			up, err := h.startDirect(spec, h.opts(), defaultExecHooks)
			requireStartOwner(t, h, up, err, OwnerNoListener, OwnerOther)
			if strings.Contains(imp.String(), "impostor got token") {
				t.Fatal("the token reached the other user")
			}
		})

		t.Run("the other user binds next to the child", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			spec := h.ownerSpec()
			up := h.startSpec(&spec, h.opts())
			for _, tc := range []struct {
				mode      listenMode
				reusePort bool
			}{
				{modeLoopback4, false},
				{modeLoopback4, true},
				{modeWild4, false},
				{modeWild4, true},
				{modeV6Only, false},
				{modeWild6, false},
			} {
				args := []string{ownerImpostorArg, "-port", strconv.Itoa(spec.Port), "-mode", string(tc.mode), "-reuseport=" + strconv.FormatBool(tc.reusePort)}
				imp := asUser(t, dir, exe, otherUID, args...)
				got := lineWith(t, imp, impostorLine)
				t.Logf("%s reuseport=%v: %s", tc.mode, tc.reusePort, got)
				if tc.mode == modeLoopback4 && strings.HasSuffix(got, "bound") {
					t.Fatalf("another user could bind 127.0.0.1 next to the child (reuseport=%v): the premise of the check is broken", tc.reusePort)
				}
				status, body, err := requestThrough(up)
				if err != nil || status != http.StatusOK || strings.TrimSpace(body) != "child" {
					t.Fatalf("%s reuseport=%v: request %d %q %v; want the answer of the child", tc.mode, tc.reusePort, status, body, err)
				}
				if strings.Contains(imp.String(), "impostor got token") || strings.Contains(imp.String(), "impostor accepted") {
					t.Fatalf("%s reuseport=%v: the other user got a connection", tc.mode, tc.reusePort)
				}
			}
		})
	})

	// (2) The hub and its child are the same user that is not root; the other
	// side is another user that is not root.
	t.Run("a user against another user", func(t *testing.T) {
		t.Parallel()

		t.Run("the other user has the port first", func(t *testing.T) {
			t.Parallel()
			port := pickPort(t)
			imp := asUser(t, dir, exe, otherUID, ownerImpostorArg, "-port", strconv.Itoa(port))
			if got := lineWith(t, imp, impostorLine); !strings.HasSuffix(got, "bound") {
				t.Fatalf("the other user could not take the port: %q", got)
			}
			checker := asUser(t, dir, exe, checkerUID, ownerCheckerArg, "-port", strconv.Itoa(port))
			got := lineWith(t, checker, "checker start=")
			if got != "checker start=owner reason=no_listener" && got != "checker start=owner reason=other_listener" {
				t.Fatalf("checker: %q, want a start refused by the owner check; output:\n%s", got, checker.String())
			}
			if strings.Contains(imp.String(), "impostor got token") {
				t.Fatal("the token reached the other user")
			}
		})

		t.Run("the other user binds v6only first", func(t *testing.T) {
			t.Parallel()
			port := pickPort(t)
			imp := asUser(t, dir, exe, otherUID, ownerImpostorArg, "-port", strconv.Itoa(port), "-mode", string(modeV6Only))
			if got := lineWith(t, imp, impostorLine); !strings.HasSuffix(got, "bound") {
				t.Fatalf("the other user could not take [::] v6only: %q", got)
			}
			checker := asUser(t, dir, exe, checkerUID, ownerCheckerArg, "-port", strconv.Itoa(port))
			if got := lineWith(t, checker, "checker start="); got != "checker start=ok" {
				t.Fatalf("checker: %q, want a start that passes; output:\n%s", got, checker.String())
			}
			if got := lineWith(t, checker, "checker answer"); got != "checker answer=200 child" {
				t.Fatalf("checker: %q, want the answer of the child", got)
			}
			if strings.Contains(imp.String(), "impostor got token") || strings.Contains(imp.String(), "impostor accepted") {
				t.Fatal("the other user got a connection")
			}
		})
	})
}
