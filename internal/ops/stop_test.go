package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// Tests of stop (docs/dev/design/m3-lifecycle/ §7.3, §7.6, §11.3, §11.5). The
// hubs are fakeStopHub; the clock moves only when stop pauses, or when a test
// moves it while stop waits for an answer (stop_helpers_test.go). The texts
// that stop writes are written out here, and each output is compared whole.

// releaseOnce makes a release function safe to call from several stops.
func releaseOnce(release func()) func() {
	var once sync.Once
	return func() { once.Do(release) }
}

// requireOnePost checks that f got exactly one stop request, a POST of
// {"key":"<key>"} as JSON.
func requireOnePost(t *testing.T, f *fakeStopHub, key string) stopPost {
	t.Helper()
	posts := f.stopPosts()
	if len(posts) != 1 {
		t.Fatalf("the hub got %d stop requests, want 1: %+v", len(posts), posts)
	}
	p := posts[0]
	if p.method != "POST" || p.contentType != "application/json" || p.body != `{"key":"`+key+`"}` {
		t.Errorf("stop request = %+v, want POST application/json {\"key\":%q}", p, key)
	}
	return p
}

// requireNoPost checks that f got no stop request.
func requireNoPost(t *testing.T, f *fakeStopHub) {
	t.Helper()
	if posts := f.stopPosts(); len(posts) != 0 {
		t.Errorf("the hub got %d stop requests, want none: %+v", len(posts), posts)
	}
}

// requireCode fails unless stop ended with want.
func requireCode(t *testing.T, code, want int, out string) {
	t.Helper()
	if code != want {
		t.Errorf("stop = %d, want %d:\n%s", code, want, out)
	}
}

// TestStopNotRunning: nobody holds the lock (no lock file, a free one, no
// state directory): not running, 0, nothing sent and nothing changed; the
// records are read again and what may be left is told (§7.3, 1 and 5). A
// directory of the key of the current definition without meta.json says so
// (§7.1).
func TestStopNotRunning(t *testing.T) {
	t.Run("no lock file", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		before := snapshot(t, s.home)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out, stopLine(d.Key, "not running: nobody was seen holding hub.lock (the file hub.lock was not seen)"))
		requireSameTree(t, before, snapshot(t, s.home))
	})
	t.Run("free, with what may be left", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)()
		carryOver(t, d, newMeta(s.root, "gh", "exec", 101, execRunning(4242)))
		writeMeta(t, d, newMeta(s.root, "gh", "docker", 102, dockerRunning(4343, "mcp-repo-relay-gh-0a1b2c3d")))
		s.pids.set(4343, pidExists)
		before := snapshot(t, s.home)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			recordedLine(d.Key, "not running: nobody was seen holding hub.lock"),
			recordedLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
			recordedLine(d.Key, `may be left (from meta.json): hub pid 102 (started 2026-01-02T03:04:05Z), server "gh", docker container "mcp-repo-relay-gh-0a1b2c3d"; docker CLI pid 4343 exists (it may be another process that reused the pid); the container is not checked (doctor checks it)`),
		)
		requireSameTree(t, before, snapshot(t, s.home))
	})
	t.Run("a meta.json that cannot be used", func(t *testing.T) {
		// Of the key of the current definition: told as a record that cannot
		// be used, not as no record, and nothing of it shows.
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		writeRecordFile(t, d, state.MetaName, []byte(marker))
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out, "mcp-repo-relay: stop: key "+d.Key+" (server gh) (its meta.json cannot be used: it is not a valid record of this state directory (it was left as it is)): not running: nobody was seen holding hub.lock (the file hub.lock was not seen)\n")
	})
	t.Run("no state directory", func(t *testing.T) {
		s := newStopSetup(t)
		key := writeConfig(t, s.root, "gh", execConfig)
		// The state home may exist already (stateHome makes a short one on a
		// Mac); nothing may be created in it.
		before := snapshot(t, s.home)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		path := filepath.Join(s.home, "mcp-repo-relay", key)
		requireLines(t, out, recordedLine(key, fmt.Sprintf("not running: nobody was seen holding hub.lock (the state directory %q does not exist)", path)))
		requireSameTree(t, before, snapshot(t, s.home))
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stop created the state directory (Lstat: %v)", err)
		}
	})
}

// TestStopCannotTell: a lock that is not a regular file, and a state
// directory that cannot be used, are "it cannot be told" (2), with fixed
// words; nothing is sent.
func TestStopCannotTell(t *testing.T) {
	t.Run("lock", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		if err := os.Mkdir(d.LockPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireLines(t, out, stopLine(d.Key, "it cannot be told whether a hub runs: hub.lock is not a regular file of the user; nothing was sent"))
		requireNoPost(t, f)
	})
	t.Run("state directory", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		if err := os.Chmod(d.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireLines(t, out, recordedLine(d.Key, fmt.Sprintf("the state directory %q cannot be used: it is not private to the user (another owner, or bits for the group or others); it cannot be told whether a hub runs, and nothing was sent", d.Path)))
	})
	t.Run("socket", func(t *testing.T) {
		// hub.sock does not fit, and the socket-path record names another
		// socket (as TestPSSocketRecordNotShown): nothing is asked or sent,
		// and neither the record nor the error shows.
		ctxSetup := newStopSetup(t)
		home := filepath.Join(t.TempDir(), strings.Repeat("h", 100))
		d := openDir(t, home, keyA)
		writeRecordFile(t, d, "socket-path", []byte("/tmp/"+marker+"/x.sock\n"))
		_, _, sockErr := d.BoundSocketPath(hub.SocketPathLimit())
		if sockErr == nil {
			t.Fatal("the socket-path record of the test is valid")
		}
		holdLock(t, d)
		ctxSetup.env = baseEnv(home)
		out, code := ctxSetup.stop(t, Selection{All: true})
		requireCode(t, code, ExitIncomplete, out)
		requireLines(t, out, allLine(keyA, "hub.lock was held, but the socket of the state directory cannot be told: "+errorClass(sockErr)+"; nothing was sent"))
		if strings.Contains(out, sockErr.Error()) {
			t.Errorf("stop wrote the error:\n%s", out)
		}
	})
}

// TestStopRequest: a hub that answers ok gets one POST /_relay/stop with the
// key; once the lock is free, it has stopped (0), and the records are read
// again (§7.3, 3 to 5): what they hold then, not what they held when stop
// began. Nothing of the hub's answers shows, and stop changes nothing in the
// state home.
func TestStopRequest(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	writeMeta(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4200)))
	release := holdLock(t, d)
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	g := newGate(t)
	s.clock.setOnPause(func(n int) {
		if n == 1 {
			g.wait()
		}
	})
	start := snapshot(t, s.home)
	wait := s.stopInBackground(t, Selection{}, g)
	<-g.reached
	requireSameTree(t, start, snapshot(t, s.home))
	// The hub writes its record again as it ends (here with an upstream that
	// is still there), and lets the lock go.
	writeMeta(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4300)))
	release()
	before := snapshot(t, s.home)
	g.open()
	out, code := wait()
	requireCode(t, code, ExitOK, out)
	requireOnePost(t, f, d.Key)
	requireLines(t, out,
		recordedLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
		recordedLine(d.Key, `may be left (from meta.json): hub pid 4100 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4300 does not exist`),
	)
	requireSameTree(t, before, snapshot(t, s.home))
}

// takeLockInFinalRead makes readView take the lock of the directory between
// its two looks at the lock, once (a hub starts again), and then call then
// (in the goroutine of stop). The test checks that it was taken.
func takeLockInFinalRead(t *testing.T, then func()) {
	t.Helper()
	var mu sync.Mutex
	var taken *state.Lock
	var takeErr error
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if taken == nil {
			t.Errorf("the test did not take the lock in the final read: %v", takeErr)
			return
		}
		_ = taken.Close()
	})
	setBeforeSecondProbe(t, func(d *state.Dir) {
		mu.Lock()
		defer mu.Unlock()
		if taken != nil || takeErr != nil {
			return
		}
		l, ok, err := d.TryLock()
		switch {
		case err != nil:
			takeErr = err
		case !ok:
			takeErr = errors.New("the lock was held")
		default:
			taken = l
			if then != nil {
				then()
			}
		}
	})
}

// TestStopFinalReadUnknown: when the lock changes between the two looks of
// the final read (a hub starts again), it cannot be told whether the upstream
// of meta.json is left (§5.4); stop says so in fixed words, and still ends
// with 0 (§7.3, 5). Also when the new hub answers with another pid than the
// record. A record that leftovers also holds is told once, from leftovers.
func TestStopFinalReadUnknown(t *testing.T) {
	const unknownMeta = `it cannot be told whether it is left (from meta.json; the lock changed while the records were read; a hub may be starting or stopping): hub pid 4100 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4200 does not exist`
	setup := func(t *testing.T) (*stopSetup, *state.Dir, *fakeStopHub) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		writeMeta(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4200)))
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		s.clock.setOnPause(func(n int) {
			if n == 1 {
				release()
			}
		})
		return s, d, f
	}
	t.Run("the lock changed", func(t *testing.T) {
		s, d, _ := setup(t)
		takeLockInFinalRead(t, nil)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			recordedLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
			recordedLine(d.Key, unknownMeta),
		)
	})
	t.Run("a new hub answers with another pid", func(t *testing.T) {
		s, d, f := setup(t)
		takeLockInFinalRead(t, func() { f.set(4900, "ok") })
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			recordedLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
			recordedLine(d.Key, unknownMeta),
		)
	})
	t.Run("leftovers hold the record", func(t *testing.T) {
		s, d, _ := setup(t)
		carryOver(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4200)))
		takeLockInFinalRead(t, nil)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			recordedLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
			recordedLine(d.Key, `may be left (from leftovers): hub pid 4100 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4200 does not exist`),
		)
	})
}

// TestStopReplaced: the hub that answered health (A) is replaced before the
// request; the hub that took it (B, the pid of the 202) is the one stopped,
// and one line tells of the change (§7.3, 3; §11.3). A third hub (C) that
// answers later does not end the watch while B's pid exists, and A's pid is
// never looked at.
func TestStopReplaced(t *testing.T) {
	t.Run("stopped", func(t *testing.T) {
		// A and B are two servers of their own on the socket, one after the
		// other: A is gone when the request is sent.
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		a := newFakeStopHub(t, d, s.clock, 4100, "ok")
		g := newGate(t)
		setBeforeStopPost(t, func(*state.Dir) { g.wait() })
		s.clock.setOnPause(func(n int) {
			if n == 1 {
				release()
			}
		})
		wait := s.stopInBackground(t, Selection{}, g)
		<-g.reached
		a.close()
		b := newFakeStopHub(t, d, s.clock, 4300, "ok")
		g.open()
		out, code := wait()
		requireCode(t, code, ExitOK, out)
		requireNoPost(t, a)
		requireOnePost(t, b, d.Key)
		requireLines(t, out,
			stopLine(d.Key, "the hub seen before (pid 4100) was replaced; the stop request was taken by the current hub (pid 4300)"),
			stopLine(d.Key, "stopped: the hub pid 4300 has ended (nobody holds hub.lock)"),
		)
		if s.pids.wasAsked(4100) {
			t.Error("stop looked at the pid of the hub seen before the request")
		}
	})
	t.Run("a third hub answers", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		setBeforeStopPost(t, func(*state.Dir) { f.set(4300, "ok") })
		s.pids.set(4300, pidExists)
		s.clock.setOnPause(func(n int) {
			switch n {
			case 1:
				f.set(4500, "ok")
			case 3:
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireOnePost(t, f, d.Key)
		requireLines(t, out,
			stopLine(d.Key, "the hub seen before (pid 4100) was replaced; the stop request was taken by the current hub (pid 4300)"),
			stopLine(d.Key, "stopped: the hub pid 4300 has ended (nobody holds hub.lock)"),
		)
		if n := s.clock.count(); n != 3 {
			t.Errorf("stop paused %d times, want 3 (until the lock was free)", n)
		}
		if s.pids.wasAsked(4100) {
			t.Error("stop looked at the pid of the hub seen before the request")
		}
		if !s.pids.wasAsked(4300) {
			t.Error("stop did not look at the pid of the hub that took the request")
		}
	})
}

// setBeforeStopPost sets the hook of stop before its request for the test.
func setBeforeStopPost(t *testing.T, f func(d *state.Dir)) {
	t.Helper()
	beforeStopPost = f
	t.Cleanup(func() { beforeStopPost = nil })
}

// TestStopAnotherHubAnswers: after the 202, another pid answers health; once
// the pid of the 202 is gone, the stopped hub has ended (0), the other hub,
// which still holds the lock, is not stopped, and the records are read again
// (§7.3, 4 and 5; §11.3).
func TestStopAnotherHubAnswers(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	holdLock(t, d)
	carryOver(t, d, newMeta(s.root, "gh", "exec", 101, execRunning(4242)))
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	s.pids.set(4100, pidExists)
	s.clock.setOnPause(func(n int) {
		switch n {
		case 1:
			f.set(4600, "ok")
		case 4:
			s.pids.set(4100, pidGone)
		}
	})
	out, code := s.stop(t, Selection{})
	requireCode(t, code, ExitOK, out)
	requireOnePost(t, f, d.Key)
	requireLines(t, out,
		stopLine(d.Key, "the stopped hub (pid 4100) has ended; another hub (pid 4600) answers on the socket, and it was not stopped"),
		stopLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
	)
	if n := s.clock.count(); n != 4 {
		t.Errorf("stop paused %d times, want 4 (until the pid was gone)", n)
	}
	if st, err := d.ProbeLock(); err != nil || st != state.LockHeld {
		t.Errorf("ProbeLock after stop = %v, %v; the other hub must still hold the lock", st, err)
	}
}

// TestStopRefused: 404 not_found (an older hub, one not bound, one on
// another socket) is "cannot stop", 409 key_mismatch "cannot be confirmed":
// both 2, with the pid of the health answer just before, without the body of
// the answer, and without a watch (§7.3, 3).
func TestStopRefused(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer string
		line   string
	}{
		{"404", httpError(404, "not_found"), "cannot stop: on this socket the hub takes no stop request (an older hub, a hub not bound to the state directory, or a hub on another socket); pid 4100 answered the health request just before"},
		{"409", httpError(409, "key_mismatch"), "it cannot be confirmed: the hub that answered the stop request is not of the key of this state directory, and did not stop; pid 4100 answered the health request just before"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, execConfig)
			holdLock(t, d)
			f := newFakeStopHub(t, d, s.clock, 4100, "ok")
			f.setAnswer(func(w http.ResponseWriter) { writeRawAndClose(w, tt.answer) })
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitIncomplete, out)
			requireOnePost(t, f, d.Key)
			requireLines(t, out, stopLine(d.Key, tt.line))
			if n := s.clock.count(); n != 0 {
				t.Errorf("stop paused %d times, want none", n)
			}
		})
	}
}

// httpError is an error answer of a hub with code, X-Relay-Error and a body
// that holds the marker.
func httpError(status int, code string) string {
	body := `{"error":{"code":"` + code + `","message":"` + marker + `"}}`
	return fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nX-Relay-Error: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, http.StatusText(status), code, len(body), body)
}

// unknownLine is the text of a stop request whose result is unknown.
const unknownLine = "the result of the stop request is unknown (no answer, a cut answer, or one not of its form; pid 4100 answered the health request just before)"

// TestStopResultUnknown: an answer to the stop request that does not reach
// stop, is cut, or is not of a form of §6.1 makes the result unknown: stop
// only watches, sends nothing more (a redirect is not followed), and ends
// with 2 also when the lock is let go (§7.3, 3). Nothing of the answer shows.
// Every value of X-Relay-Error counts: a 202 has none, and a 404 or 409 has
// exactly its one code.
func TestStopResultUnknown(t *testing.T) {
	long := `{"status":"stopping","pid":4100,"x":"` + strings.Repeat("x", 5000) + `"}`
	const accepted = `{"status":"stopping","pid":4100}`
	for _, tt := range []struct {
		name   string
		answer string // a raw answer; "" closes without a byte
	}{
		{"no answer", ""},
		{"cut", "HTTP/1.1 202 Accepted\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"status\":\"stopping\""},
		{"broken", "HTTP/1.1 2" + marker + "\r\n\r\n"},
		{"500", httpAnswer(500, accepted)},
		{"400", httpError(400, "bad_request")},
		{"405", httpError(405, "method_not_allowed")},
		{"413", httpError(413, "request_too_large")},
		{"redirect", "HTTP/1.1 307 Temporary Redirect\r\nLocation: /_relay/stop\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"},
		{"202 not JSON", httpAnswer(202, marker)},
		{"202 null", httpAnswer(202, `null`)},
		{"202 without pid", httpAnswer(202, `{"status":"stopping"}`)},
		{"202 without status", httpAnswer(202, `{"pid":4100}`)},
		{"202 another status", httpAnswer(202, `{"status":"`+marker+`","pid":4100}`)},
		{"202 pid 1", httpAnswer(202, `{"status":"stopping","pid":1}`)},
		{"202 pid too large", httpAnswer(202, `{"status":"stopping","pid":2147483648}`)},
		{"202 pid a string", httpAnswer(202, `{"status":"stopping","pid":"4100"}`)},
		{"202 too long", httpAnswer(202, long)},
		{"202 with an error code", "HTTP/1.1 202 Accepted\r\nX-Relay-Error: x\r\nContent-Length: 32\r\nConnection: close\r\n\r\n" + accepted},
		{"202 with an empty error code", "HTTP/1.1 202 Accepted\r\nX-Relay-Error: \r\nContent-Length: 32\r\nConnection: close\r\n\r\n" + accepted},
		{"202 with two error codes", "HTTP/1.1 202 Accepted\r\nX-Relay-Error: x\r\nX-Relay-Error: y\r\nContent-Length: 32\r\nConnection: close\r\n\r\n" + accepted},
		{"404 without its code", httpAnswer(404, `{}`)},
		{"409 without its code", httpAnswer(409, `{}`)},
		{"404 with another code", httpError(404, "key_mismatch")},
		{"404 with two codes", "HTTP/1.1 404 Not Found\r\nX-Relay-Error: not_found\r\nX-Relay-Error: not_found\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"},
		{"409 with two codes", "HTTP/1.1 409 Conflict\r\nX-Relay-Error: key_mismatch\r\nX-Relay-Error: x\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"},
		{"409 with its code twice", "HTTP/1.1 409 Conflict\r\nX-Relay-Error: key_mismatch\r\nX-Relay-Error: key_mismatch\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, execConfig)
			release := holdLock(t, d)
			f := newFakeStopHub(t, d, s.clock, 4100, "ok")
			f.setAnswer(func(w http.ResponseWriter) { writeRawAndClose(w, tt.answer) })
			s.clock.setOnPause(func(n int) {
				if n == 1 {
					release()
				}
			})
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitIncomplete, out)
			requireOnePost(t, f, d.Key)
			requireLines(t, out, stopLine(d.Key, unknownLine+"; afterwards, nobody was seen holding hub.lock"))
		})
	}
}

// TestStopLostAnswer (§11.3, a stop whose answer is lost): the hub takes the
// request and ends without an answer, and another hub takes the socket and
// the lock at once. stop sends no second request, says that the result is
// unknown with what it saw last, ends with 2 at its deadline, and the other
// hub goes on.
func TestStopLostAnswer(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	holdLock(t, d)
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	f.setAnswer(func(w http.ResponseWriter) {
		f.set(4700, "ok")
		writeRawAndClose(w, "")
	})
	out, code := s.stop(t, Selection{})
	requireCode(t, code, ExitIncomplete, out)
	requireOnePost(t, f, d.Key)
	requireLines(t, out, stopLine(d.Key, unknownLine+"; last seen: hub.lock was held, the hub pid 4700 answered ok; nothing more was done"))
	if got := s.clock.elapsed(); got != 38*time.Second {
		t.Errorf("stop watched for %s of the clock, want 38s", got)
	}
	if st, err := d.ProbeLock(); err != nil || st != state.LockHeld {
		t.Errorf("ProbeLock after stop = %v, %v; the other hub must still hold the lock", st, err)
	}
}

// setStopPostContext makes stop bound its request with f until the test
// ends.
func setStopPostContext(t *testing.T, f func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc)) {
	t.Helper()
	old := stopPostContext
	stopPostContext = f
	t.Cleanup(func() { stopPostContext = old })
}

// TestStopRequestNotAnswered: a hub that takes the request and keeps the
// connection open without an answer. stop bounds the request by what is left
// of its one deadline (38s from the request); when it is over, the result is
// unknown, nothing more is sent, and stop ends with 2 at once. The clock of
// the test does not run in real time: the test moves it past the deadline
// while the hub holds the request, and ends the request as its deadline
// would.
func TestStopRequestNotAnswered(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	holdLock(t, d)
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	var mu sync.Mutex
	var limits []time.Duration
	var cancels []context.CancelFunc
	setStopPostContext(t, func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(ctx)
		mu.Lock()
		defer mu.Unlock()
		limits = append(limits, d)
		cancels = append(cancels, cancel)
		return ctx, cancel
	})
	f.setOnPost(func() {
		s.clock.advance(38 * time.Second)
		mu.Lock()
		defer mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
	})
	f.setAnswer(func(w http.ResponseWriter) {
		// No answer: the connection stays open until stop goes away.
		c, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_, _ = io.Copy(io.Discard, c)
	})
	out, code := s.stop(t, Selection{})
	requireCode(t, code, ExitIncomplete, out)
	requireOnePost(t, f, d.Key)
	mu.Lock()
	if len(limits) != 1 || limits[0] != 38*time.Second {
		t.Errorf("stop bounded its requests by %v, want one of 38s", limits)
	}
	mu.Unlock()
	requireLines(t, out, stopLine(d.Key, unknownLine+"; last seen: hub.lock was held, and no time was left to ask the health of the hub; nothing more was done"))
	if n := s.clock.count(); n != 0 {
		t.Errorf("stop paused %d times, want none", n)
	}
}

// TestStopDeadline: one deadline from the request, StopBudget of the kind in
// the health answer + 10s (exec 38s, docker 58s; §7.3), with the reading of
// the answer and the watch in it. Past it, stop says what it saw last, does
// nothing more, and ends with 2.
func TestStopDeadline(t *testing.T) {
	for _, tt := range []struct {
		name, config, kind string
		want               time.Duration
	}{
		{"exec", execConfig, "exec", 38 * time.Second},
		{"docker", dockerConfig, "docker", 58 * time.Second},
		{"the kind of the health answer", execConfig, "docker", 58 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, tt.config)
			holdLock(t, d)
			f := newFakeStopHub(t, d, s.clock, 4100, "ok")
			f.setKind(tt.kind)
			// The answer takes 5s of the clock: the deadline counts from the
			// request, not from the answer.
			f.setOnPost(func() { s.clock.advance(5 * time.Second) })
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitIncomplete, out)
			post := requireOnePost(t, f, d.Key)
			if got := s.clock.Now().Sub(post.at); got != tt.want {
				t.Errorf("stop watched for %s of the clock after the request, want %s", got, tt.want)
			}
			requireLines(t, out, stopLine(d.Key, "it could not be confirmed that the hub pid 4100 ended; last seen: hub.lock was held, the hub pid 4100 answered ok; nothing more was done"))
		})
	}
}

// TestStopWhileStopping: a hub that answers 503 stopping or upstream_exited
// gets no request; it has ended once its pid is gone, not when the lock is
// free; the records are read again then. Its deadline counts from the 503
// (§7.3, 2; §11.3), and a pid that is gone only at the deadline is not taken
// for the end.
func TestStopWhileStopping(t *testing.T) {
	for _, tt := range []struct {
		status, what string
	}{
		{"stopping", "is stopping"},
		{"upstream_exited", "ends because its upstream exited"},
	} {
		t.Run(tt.status, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, execConfig)
			release := holdLock(t, d)
			carryOver(t, d, newMeta(s.root, "gh", "exec", 101, execRunning(4242)))
			f := newFakeStopHub(t, d, s.clock, 4100, tt.status)
			s.pids.set(4100, pidExists)
			s.clock.setOnPause(func(n int) {
				switch n {
				case 1:
					release() // the lock is not what tells
				case 3:
					s.pids.set(4100, pidGone)
				}
			})
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitOK, out)
			requireNoPost(t, f)
			requireLines(t, out,
				stopLine(d.Key, "the hub pid 4100 "+tt.what+" (not by this command); it has ended; nothing was sent"),
				stopLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
			)
			if n := s.clock.count(); n != 3 {
				t.Errorf("stop paused %d times, want 3 (until the pid was gone)", n)
			}
		})
	}
	t.Run("deadline", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "stopping")
		s.pids.set(4100, pidExists)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, stopLine(d.Key, "the hub pid 4100 is stopping (not by this command); it could not be confirmed that it ended: hub pid 4100 exists (it may be another process that reused the pid); nothing was sent"))
		if got := s.clock.elapsed(); got != 38*time.Second {
			t.Errorf("stop watched for %s of the clock, want 38s", got)
		}
	})
	t.Run("gone only at the deadline", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "stopping")
		s.pids.set(4100, pidExists)
		s.clock.setOnPause(func(n int) {
			if n == 190 { // 38s of the clock: the deadline
				s.pids.set(4100, pidGone)
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, stopLine(d.Key, "the hub pid 4100 is stopping (not by this command); it could not be confirmed that it ended: hub pid 4100 does not exist (seen only at the end of the watch); nothing was sent"))
		if got := s.clock.elapsed(); got != 38*time.Second {
			t.Errorf("stop watched for %s of the clock, want 38s", got)
		}
	})
}

// TestStopHealthUnusable: an answer that does not pass the checks of §7.1
// (another key, another status, a broken form) is "cannot be used": nothing
// is sent, 2, and nothing of it shows.
func TestStopHealthUnusable(t *testing.T) {
	for _, tt := range []struct {
		name string
		set  func(f *fakeStopHub)
	}{
		{"another key", func(f *fakeStopHub) { f.setKey(keyF) }},
		{"another status", func(f *fakeStopHub) { f.set(4100, marker) }},
		{"200 stopping", func(f *fakeStopHub) {
			f.setRaw(httpAnswer(200, `{"status":"stopping","pid":4100,"key":"`+f.d.Key+`","upstream":{"kind":"exec"}}`))
		}},
		{"no pid", func(f *fakeStopHub) {
			f.setRaw(httpAnswer(200, `{"status":"ok","key":"`+f.d.Key+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`))
		}},
		{"pid 1", func(f *fakeStopHub) { f.set(1, "ok") }},
		{"another kind", func(f *fakeStopHub) { f.setKind(marker) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, execConfig)
			holdLock(t, d)
			f := newFakeStopHub(t, d, s.clock, 4100, "ok")
			tt.set(f)
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitIncomplete, out)
			requireNoPost(t, f)
			requireLines(t, out, stopLine(d.Key, "hub.lock was held, but its health answer cannot be used (another key, or not of its form); nothing was sent"))
		})
	}
}

// waitLine is the line of stop that it waits for a hub that starts (Y4 =
// (a)): the budget of the relay is 131s for exec and 140s for docker with
// the default ready_timeout of 30s.
func waitLine(key, budget string) string {
	return stopLine(key, "hub.lock was held, and no hub answers: a hub may be starting or stopping; waiting up to "+budget+" for it to answer")
}

// waitEnd is the text of a wait of Y4 that came to its end, with what it saw
// last.
func waitEnd(seen string) string {
	return "the wait for the hub came to its end; last seen: " + seen + "; nothing was sent"
}

// TestStopWaitsForAStartingHub: a hub that holds the lock and does not
// answer, of the key of the current definition, is waited for (Y4 = (a);
// §7.3, 2; §11.3): one line at once; an ok answer during the wait is sent the
// request, a 503 goes to its watch, a free lock ends the wait, and the end of
// the budget of the relay is 2. Its deadline is its own. A directory of
// another key is not waited for, and gets no request.
func TestStopWaitsForAStartingHub(t *testing.T) {
	t.Run("ok during the wait", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.clock.setOnPause(func(n int) {
			switch n {
			case 3:
				f.set(4100, "ok")
			case 4:
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireOnePost(t, f, d.Key)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"))
	})
	t.Run("let go during the wait", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		carryOver(t, d, newMeta(s.root, "gh", "exec", 101, execRunning(4242)))
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.clock.setOnPause(func(n int) {
			if n == 2 {
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireNoPost(t, f)
		requireLines(t, out,
			waitLine(d.Key, "2m11s"),
			stopLine(d.Key, "nobody holds hub.lock any more (it was let go during the wait); nothing was sent"),
			stopLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
		)
	})
	t.Run("stopping during the wait", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.pids.set(4100, pidExists)
		s.clock.setOnPause(func(n int) {
			switch n {
			case 2:
				f.set(4100, "stopping")
			case 4:
				s.pids.set(4100, pidGone)
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireNoPost(t, f)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, "the hub pid 4100 is stopping (not by this command); it has ended; nothing was sent"))
	})
	t.Run("an answer that cannot be used", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.clock.setOnPause(func(n int) {
			if n == 2 {
				f.setKey(keyF)
				f.set(4100, "ok")
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, "hub.lock was held, but its health answer cannot be used (another key, or not of its form); nothing was sent"))
		if n := s.clock.count(); n != 2 {
			t.Errorf("stop paused %d times, want 2", n)
		}
	})
	for _, tt := range []struct {
		name, config, budget string
		want                 time.Duration
	}{
		{"deadline exec", execConfig, "2m11s", 131 * time.Second},
		{"deadline docker", dockerConfig, "2m20s", 140 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newStopSetup(t)
			d := s.server(t, tt.config)
			holdLock(t, d)
			f := newFakeStopHub(t, d, s.clock, 4100, "")
			out, code := s.stop(t, Selection{})
			requireCode(t, code, ExitIncomplete, out)
			requireNoPost(t, f)
			requireLines(t, out, waitLine(d.Key, tt.budget), stopLine(d.Key, waitEnd("hub.lock was held, no health answer")))
			if got := s.clock.elapsed(); got != tt.want {
				t.Errorf("stop waited for %s of the clock, want %s", got, tt.want)
			}
		})
	}
	t.Run("let go at the end of the wait", func(t *testing.T) {
		// The lock is free only when the wait has come to its end: not told
		// as let go during the wait, but with what was seen.
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.clock.setOnPause(func(n int) {
			if n == 655 { // 131s of the clock: the end of the wait
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, waitEnd("nobody held hub.lock, seen only at the end of the wait")))
		if got := s.clock.elapsed(); got != 131*time.Second {
			t.Errorf("stop waited for %s of the clock, want 131s", got)
		}
	})
	t.Run("ok, but the wait ends before the request", func(t *testing.T) {
		// The hub answers ok within the wait; the wait comes to its end while
		// stop gets ready to send (the hook of the test before the socket is
		// looked up again takes 131s of the clock): no request is sent.
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		s.clock.setOnPause(func(n int) {
			if n == 1 {
				f.set(4100, "ok")
			}
		})
		setBeforeStopPost(t, func(*state.Dir) { s.clock.advance(131 * time.Second) })
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, waitEnd("hub.lock was held, the hub pid 4100 answered ok")))
	})
	const notWaited = "hub.lock was held, and no hub answers: a hub may be starting or stopping; it was not stopped (no current server definition has this key, so it is not waited for)"
	t.Run("selected by its record", func(t *testing.T) {
		s := newStopSetup(t)
		d := openDir(t, s.home, keyB)
		writeMeta(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4200)))
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, recordedLine(keyB, notWaited))
		if n := s.clock.count(); n != 0 {
			t.Errorf("stop paused %d times, want none", n)
		}
	})
	t.Run("all", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		out, code := s.stop(t, Selection{All: true})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, allLine(d.Key, notWaited))
		if n := s.clock.count(); n != 0 {
			t.Errorf("stop paused %d times, want none", n)
		}
	})
}

// TestStopLateLooks: what stop sees at or after the deadline of a stage,
// while a health answer is read, leads neither to a request nor to "stopped"
// or "ended" (§7.3): it ends that stage at its deadline, with 2.
func TestStopLateLooks(t *testing.T) {
	t.Run("an ok answer after the end of the wait", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "")
		var once sync.Once
		s.clock.setOnPause(func(n int) {
			if n == 1 {
				// The hub answers ok, but the answer takes the rest of the
				// wait (131s) and more.
				f.set(4100, "ok")
				f.setOnHealth(func() { once.Do(func() { s.clock.advance(131 * time.Second) }) })
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireNoPost(t, f)
		requireLines(t, out, waitLine(d.Key, "2m11s"), stopLine(d.Key, waitEnd("hub.lock was held, the hub pid 4100 answered ok")))
	})
	t.Run("another hub answers after the deadline", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		s.pids.set(4100, pidExists)
		var once sync.Once
		f.setOnPost(func() {
			f.set(4600, "ok")
			// The first health answer after the request takes 38s: by then
			// the pid of the stopped hub is gone, but it is past the deadline.
			f.setOnHealth(func() {
				once.Do(func() {
					s.clock.advance(38 * time.Second)
					s.pids.set(4100, pidGone)
				})
			})
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireOnePost(t, f, d.Key)
		requireLines(t, out, stopLine(d.Key, "it could not be confirmed that the hub pid 4100 ended; last seen: hub.lock was held, the hub pid 4600 answered ok; nothing more was done"))
	})
	t.Run("the lock is let go at the deadline", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		var once sync.Once
		f.setOnPost(func() {
			// The first health answer after the request takes 37.7s: the
			// pauses come at 37.7s (200ms) and 37.9s, where only 100ms is
			// left, and the last pause is cut to that.
			f.setOnHealth(func() { once.Do(func() { s.clock.advance(37700 * time.Millisecond) }) })
		})
		s.clock.setOnPause(func(n int) {
			if n == 2 { // 38s after the request: the deadline
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireOnePost(t, f, d.Key)
		requireLines(t, out, stopLine(d.Key, "it could not be confirmed that the hub pid 4100 ended; last seen: nobody held hub.lock, seen only at the end of the watch; nothing more was done"))
		if got := s.clock.elapsed(); got != 38*time.Second {
			t.Errorf("stop watched for %s of the clock, want 38s", got)
		}
		if n, last := s.clock.count(), s.clock.lastPause(); n != 2 || last != 100*time.Millisecond {
			t.Errorf("stop paused %d times, the last for %s; want 2, the last for 100ms", n, last)
		}
	})
}

// TestStopSideBySide: the state directories are handled side by side, and the
// line that stop waits for a starting hub (Y4 = (a)) is written at once, not
// with the block of its directory: two hubs that hold their locks and do not
// answer, of current keys, are both waited for at the same time. The hubs end
// only once both lines are out, so a stop that handles one directory after the
// other, or holds the line back, never ends them in time and fails.
func TestStopSideBySide(t *testing.T) {
	s := newStopSetup(t)
	gh := openDir(t, s.home, writeConfig(t, s.root, "gh", execConfig))
	gl := openDir(t, s.home, writeConfig(t, s.root, "gl", dockerConfig))
	releaseGH, releaseGL := holdLock(t, gh), holdLock(t, gl)
	newFakeStopHub(t, gh, s.clock, 4100, "")
	newFakeStopHub(t, gl, s.clock, 4200, "")
	waitGH := waitLine(gh.Key, "2m11s")
	waitGL := "mcp-repo-relay: stop: key " + gl.Key + " (server gl) (no record): hub.lock was held, and no hub answers: a hub may be starting or stopping; waiting up to 2m20s for it to answer\n"
	errOut := &syncBuffer{}
	var once sync.Once
	s.clock.setOnPause(func(int) {
		once.Do(func() {
			// 60s only bounds a failure.
			deadline := time.Now().Add(60 * time.Second)
			for !strings.Contains(errOut.String(), waitGH) || !strings.Contains(errOut.String(), waitGL) {
				if time.Now().After(deadline) {
					t.Errorf("the two lines of the wait were not both written while stop waited:\n%s", errOut.String())
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			releaseGH()
			releaseGL()
		})
	})
	opts := Options{Env: s.env, Stdout: &bytes.Buffer{}, Stderr: errOut}
	targets, problem := Select(s.ctx, opts, Selection{Root: s.root})
	if problem != "" {
		t.Fatal(problem)
	}
	code := Stop(s.ctx, opts, targets)
	out := errOut.String()
	requireCode(t, code, ExitOK, out)
	requireBlocks(t, out,
		waitGH,
		waitGL,
		stopLine(gh.Key, "nobody holds hub.lock any more (it was let go during the wait); nothing was sent"),
		"mcp-repo-relay: stop: key "+gl.Key+" (server gl) (no record): nobody holds hub.lock any more (it was let go during the wait); nothing was sent\n",
	)
	requireNoMarker(t, out)
}

// TestStopOverlapping (§11.3): two stops of the same hub at the same time;
// the hub answers both with 202 only once both requests have come. Each
// stop sends one request, and both see the hub stop.
func TestStopOverlapping(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	release := releaseOnce(holdLock(t, d))
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	both := make(chan struct{})
	var once sync.Once
	f.setOnPost(func() {
		if len(f.stopPosts()) == 2 {
			once.Do(func() { close(both) })
		}
		select {
		case <-both:
		case <-time.After(60 * time.Second):
			t.Error("the second stop request did not come")
		}
	})
	s.clock.setOnPause(func(int) { release() })
	type result struct {
		out  string
		code int
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, code := s.stop(t, Selection{})
			results[i] = result{out, code}
		}()
	}
	wg.Wait()
	for i, r := range results {
		if r.code != ExitOK {
			t.Errorf("stop %d = %d, want 0:\n%s", i, r.code, r.out)
		}
		requireLines(t, r.out, stopLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"))
	}
	if n := len(f.stopPosts()); n != 2 {
		t.Errorf("the hub got %d stop requests, want 2 (one of each stop)", n)
	}
}

// TestStopCodes: the code of several directories is the strongest (2 over
// 0), a definition that cannot be read is 2, a directory that the selection
// could not assign is told and nothing is done to it, no directory is 0 with
// one line, and a failed write is 2 (§7.6).
func TestStopCodes(t *testing.T) {
	const notRunning = "not running: nobody was seen holding hub.lock (the file hub.lock was not seen)"
	t.Run("two directories", func(t *testing.T) {
		s := newStopSetup(t)
		gh := openDir(t, s.home, writeConfig(t, s.root, "gh", execConfig))
		gl := openDir(t, s.home, writeConfig(t, s.root, "gl", dockerConfig))
		if err := os.Mkdir(gl.LockPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		requireBlocks(t, out,
			stopLine(gh.Key, notRunning),
			"mcp-repo-relay: stop: key "+gl.Key+" (server gl) (no record): it cannot be told whether a hub runs: hub.lock is not a regular file of the user; nothing was sent\n",
		)
		out, code = s.stop(t, Selection{Name: "gh"})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out, stopLine(gh.Key, notRunning))
	})
	t.Run("a definition that cannot be read", func(t *testing.T) {
		s := newStopSetup(t)
		gh := s.server(t, execConfig)
		writeConfig(t, s.root, "bad", "[upstream]\n")
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitIncomplete, out)
		// The lines of the definition come first, one per problem, each in
		// the %q form.
		requireLines(t, out,
			fmt.Sprintf("mcp-repo-relay: stop: the server definition %q: \"upstream.kind: is required (\\\"docker\\\" or \\\"exec\\\")\"\n", state.ConfigPath(s.root, "bad")),
			stopLine(gh.Key, notRunning),
		)
	})
	t.Run("a directory that cannot be assigned", func(t *testing.T) {
		s := newStopSetup(t)
		gh := s.server(t, execConfig)
		other := openDir(t, s.home, keyB)
		writeRecordFile(t, other, state.MetaName, []byte(marker))
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			fmt.Sprintf("mcp-repo-relay: stop: the meta.json of the state directory %q (key %s) cannot be used: it is not a valid record of this state directory (it was left as it is); it cannot be told whose it is; nothing was done to it\n", other.Path, keyB),
			stopLine(gh.Key, notRunning),
		)
	})
	t.Run("only a directory that cannot be assigned", func(t *testing.T) {
		s := newStopSetup(t)
		other := openDir(t, s.home, keyB)
		writeRecordFile(t, other, state.MetaName, []byte(marker))
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out,
			fmt.Sprintf("mcp-repo-relay: stop: the meta.json of the state directory %q (key %s) cannot be used: it is not a valid record of this state directory (it was left as it is); it cannot be told whose it is; nothing was done to it\n", other.Path, keyB),
			"mcp-repo-relay: stop: no state directory of the selection was found; nothing was sent\n",
		)
	})
	t.Run("no directory", func(t *testing.T) {
		s := newStopSetup(t)
		out, code := s.stop(t, Selection{})
		requireCode(t, code, ExitOK, out)
		requireLines(t, out, "mcp-repo-relay: stop: no state directory of the selection was found; nothing was sent\n")
	})
	t.Run("a write fails", func(t *testing.T) {
		s := newStopSetup(t)
		s.server(t, execConfig)
		targets, problem := Select(s.ctx, Options{Env: s.env}, Selection{Root: s.root})
		if problem != "" {
			t.Fatal(problem)
		}
		code := Stop(s.ctx, Options{Env: s.env, Stdout: &bytes.Buffer{}, Stderr: failingWriter{}}, targets)
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2", code)
		}
	})
}

// TestStopRunsNoDockerNorGit (§11.3, §11.5): stop asks Docker nothing, also
// with records of kind docker, and stop --all runs no git. The fakes are
// first in the PATH of the command, so that a call would be seen.
func TestStopRunsNoDockerNorGit(t *testing.T) {
	s := newStopSetup(t)
	docker := fakedocker.New(t)
	git := fakegit.New(t)
	s.env = git.Env(docker.Env(s.env))
	docker.RequireFirstInPath(t, pathOf(s.env))
	git.RequireFirstInPath(t, pathOf(s.env))
	d := s.server(t, dockerConfig)
	release := holdLock(t, d)
	carryOver(t, d, newMeta(s.root, "gh", "docker", 101, dockerRunning(4343, "mcp-repo-relay-gh-0a1b2c3d")))
	f := newFakeStopHub(t, d, s.clock, 4100, "ok")
	f.setKind("docker")
	s.clock.setOnPause(func(n int) {
		if n == 1 {
			release()
		}
	})
	out, code := s.stop(t, Selection{All: true})
	requireCode(t, code, ExitOK, out)
	requireOnePost(t, f, d.Key)
	// --all reads no record to select: without a meta.json, no server name
	// (and no note that there is no record).
	requireLines(t, out,
		allLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
		allLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", docker container "mcp-repo-relay-gh-0a1b2c3d"; docker CLI pid 4343 does not exist; the container is not checked (doctor checks it)`),
	)
	if calls := docker.Calls(); len(calls) != 0 {
		t.Errorf("stop ran docker: %v", calls)
	}
	if calls := git.Calls(); len(calls) != 0 {
		t.Errorf("stop --all ran git: %v", calls)
	}
}
