package ops

import (
	"bytes"
	"errors"
	"fmt"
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

// Tests of stop (docs/design/m3-lifecycle.md §7.3, §7.6, §11.3, §11.5). The
// hubs are fakeStopHub; the clock moves only when stop pauses
// (stop_helpers_test.go). The texts that stop writes are written out here.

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

// TestStopNotRunning: nobody holds the lock (no lock file, a free one, no
// state directory): not running, 0, nothing sent and nothing changed; the
// records are read again and what may be left is told (§7.3, 1 and 5).
func TestStopNotRunning(t *testing.T) {
	t.Run("no lock file", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		before := snapshot(t, s.home)
		out, code := s.stop(t, Selection{})
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireLines(t, out, stopLine(d.Key, "not running: nobody was seen holding hub.lock"))
		if n := strings.Count(out, "\n"); n != 1 {
			t.Errorf("stop wrote %d lines, want 1:\n%s", n, out)
		}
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
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireLines(t, out,
			stopLine(d.Key, "not running: nobody was seen holding hub.lock"),
			stopLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
			stopLine(d.Key, `may be left (from meta.json): hub pid 102 (started 2026-01-02T03:04:05Z), server "gh", docker container "mcp-repo-relay-gh-0a1b2c3d"; docker CLI pid 4343 exists (it may be another process that reused the pid); the container is not checked (doctor checks it)`),
		)
		requireSameTree(t, before, snapshot(t, s.home))
	})
	t.Run("no state directory", func(t *testing.T) {
		s := newStopSetup(t)
		key := writeConfig(t, s.root, "gh", execConfig)
		// The state home may exist already (stateHome makes a short one on a
		// Mac); nothing may be created in it.
		before := snapshot(t, s.home)
		out, code := s.stop(t, Selection{})
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		path := filepath.Join(s.home, "mcp-repo-relay", key)
		requireLines(t, out, stopLine(key, fmt.Sprintf("not running: nobody was seen holding hub.lock (the state directory %q does not exist)", path)))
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
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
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
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out, stopLine(d.Key, fmt.Sprintf("the state directory %q cannot be used: it is not private to the user (another owner, or bits for the group or others); it cannot be told whether a hub runs, and nothing was sent", d.Path)))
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
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out, "mcp-repo-relay: stop: key "+keyA+": a hub holds hub.lock, but the socket of the state directory cannot be told: ")
		for _, bad := range []string{marker, sockErr.Error()} {
			if strings.Contains(out, bad) {
				t.Errorf("stop wrote %q:\n%s", bad, out)
			}
		}
	})
}

// TestStopRequest: a hub that answers ok gets one POST /_relay/stop with the
// key; once the lock is free, it has stopped (0), and the records are read
// again (§7.3, 3 to 5). Nothing of the hub's answers shows, and nothing in
// the state home changes.
func TestStopRequest(t *testing.T) {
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
	before := snapshot(t, s.home)
	out, code := s.stop(t, Selection{})
	if code != ExitOK {
		t.Errorf("stop = %d, want 0:\n%s", code, out)
	}
	requireOnePost(t, f, d.Key)
	requireLines(t, out,
		stopLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"),
		stopLine(d.Key, `may be left (from meta.json): hub pid 4100 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4200 does not exist`),
	)
	if strings.Contains(out, "replaced") {
		t.Errorf("stop told of a replaced hub:\n%s", out)
	}
	requireNoMarker(t, out)
	requireSameTree(t, before, snapshot(t, s.home))
}

// TestStopReplaced: the hub that answered health (A) is replaced before the
// request; the hub that took it (B, the pid of the 202) is the one stopped,
// and one line tells of the change (§7.3, 3; §11.3). A third hub (C) that
// answers later does not end the watch while B's pid exists, and A's pid is
// never looked at.
func TestStopReplaced(t *testing.T) {
	t.Run("stopped", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		release := holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "ok")
		setBeforeStopPost(t, func(*state.Dir) { f.set(4300, "ok") })
		s.clock.setOnPause(func(n int) {
			if n == 1 {
				release()
			}
		})
		out, code := s.stop(t, Selection{})
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireOnePost(t, f, d.Key)
		requireLines(t, out,
			stopLine(d.Key, "the hub seen before (pid 4100) was replaced; the stop request was taken by the current hub (pid 4300)"),
			stopLine(d.Key, "stopped: the hub pid 4300 has ended (nobody holds hub.lock)"),
		)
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
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireOnePost(t, f, d.Key)
		requireLines(t, out, stopLine(d.Key, "stopped: the hub pid 4300 has ended (nobody holds hub.lock)"))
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
// the pid of the 202 is gone, the stopped hub has ended (0), and the other
// hub, which still holds the lock, is not stopped (§7.3, 4; §11.3).
func TestStopAnotherHubAnswers(t *testing.T) {
	s := newStopSetup(t)
	d := s.server(t, execConfig)
	holdLock(t, d)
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
	if code != ExitOK {
		t.Errorf("stop = %d, want 0:\n%s", code, out)
	}
	requireOnePost(t, f, d.Key)
	requireLines(t, out, stopLine(d.Key, "the stopped hub (pid 4100) has ended; another hub (pid 4600) answers on the socket, and it was not stopped"))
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
			if code != ExitIncomplete {
				t.Errorf("stop = %d, want 2:\n%s", code, out)
			}
			requireOnePost(t, f, d.Key)
			requireLines(t, out, stopLine(d.Key, tt.line))
			if n := strings.Count(out, "\n"); n != 1 {
				t.Errorf("stop wrote %d lines, want 1:\n%s", n, out)
			}
			if n := s.clock.count(); n != 0 {
				t.Errorf("stop paused %d times, want none", n)
			}
			for _, bad := range []string{marker, "kill"} {
				if strings.Contains(out, bad) {
					t.Errorf("stop wrote %q:\n%s", bad, out)
				}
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

// TestStopResultUnknown: an answer to the stop request that does not reach
// stop, is cut, or is not of a form of §6.1 makes the result unknown: stop
// only watches, sends nothing more (a redirect is not followed), and ends
// with 2 also when the lock is let go (§7.3, 3). Nothing of the answer shows.
func TestStopResultUnknown(t *testing.T) {
	long := `{"status":"stopping","pid":4100,"x":"` + strings.Repeat("x", 5000) + `"}`
	for _, tt := range []struct {
		name   string
		answer string // a raw answer; "" closes without a byte
	}{
		{"no answer", ""},
		{"cut", "HTTP/1.1 202 Accepted\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"status\":\"stopping\""},
		{"broken", "HTTP/1.1 2" + marker + "\r\n\r\n"},
		{"500", httpAnswer(500, `{"status":"stopping","pid":4100}`)},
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
		{"202 with an error code", "HTTP/1.1 202 Accepted\r\nX-Relay-Error: x\r\nContent-Length: 32\r\nConnection: close\r\n\r\n{\"status\":\"stopping\",\"pid\":4100}"},
		{"404 without its code", httpAnswer(404, `{}`)},
		{"409 without its code", httpAnswer(409, `{}`)},
		{"404 with another code", httpError(404, "key_mismatch")},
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
			if code != ExitIncomplete {
				t.Errorf("stop = %d, want 2:\n%s", code, out)
			}
			requireOnePost(t, f, d.Key)
			requireLines(t, out, stopLine(d.Key, "the result of the stop request is unknown (no answer, a cut answer, or one not of its form; pid 4100 answered the health request just before); afterwards, nobody was seen holding hub.lock"))
			if strings.Contains(out, "stopped") {
				t.Errorf("stop told of a stopped hub:\n%s", out)
			}
			requireNoMarker(t, out)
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
	if code != ExitIncomplete {
		t.Errorf("stop = %d, want 2:\n%s", code, out)
	}
	requireOnePost(t, f, d.Key)
	requireLines(t, out, stopLine(d.Key, "the result of the stop request is unknown (no answer, a cut answer, or one not of its form; pid 4100 answered the health request just before); last seen: hub.lock was held, the hub pid 4700 answered ok; nothing more was done"))
	if got := s.clock.elapsed(); got != 38*time.Second {
		t.Errorf("stop watched for %s of the clock, want 38s", got)
	}
	if st, err := d.ProbeLock(); err != nil || st != state.LockHeld {
		t.Errorf("ProbeLock after stop = %v, %v; the other hub must still hold the lock", st, err)
	}
	requireNoMarker(t, out)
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
			if code != ExitIncomplete {
				t.Errorf("stop = %d, want 2:\n%s", code, out)
			}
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
// (§7.3, 2; §11.3).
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
			if code != ExitOK {
				t.Errorf("stop = %d, want 0:\n%s", code, out)
			}
			requireNoPost(t, f)
			requireLines(t, out,
				stopLine(d.Key, "the hub pid 4100 "+tt.what+" (not by this command); it has ended; nothing was sent"),
				stopLine(d.Key, `may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", exec: upstream pid 4242 does not exist`),
			)
			if n := s.clock.count(); n != 3 {
				t.Errorf("stop paused %d times, want 3 (until the pid was gone)", n)
			}
			requireNoMarker(t, out)
		})
	}
	t.Run("deadline", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		f := newFakeStopHub(t, d, s.clock, 4100, "stopping")
		s.pids.set(4100, pidExists)
		out, code := s.stop(t, Selection{})
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireNoPost(t, f)
		requireLines(t, out, stopLine(d.Key, "the hub pid 4100 is stopping (not by this command); it could not be confirmed that it ended: hub pid 4100 exists (it may be another process that reused the pid); nothing was sent"))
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
			if code != ExitIncomplete {
				t.Errorf("stop = %d, want 2:\n%s", code, out)
			}
			requireNoPost(t, f)
			requireLines(t, out, stopLine(d.Key, "a hub holds hub.lock, but its health answer cannot be used (another key, or not of its form); nothing was sent"))
			requireNoMarker(t, out)
		})
	}
}

// waitLine is the line of stop that it waits for a hub that starts (Y4 =
// (a)): the budget of the relay is 131s for exec and 140s for docker with
// the default ready_timeout of 30s.
func waitLine(key, budget string) string {
	return stopLine(key, "a hub holds hub.lock and does not answer: it is starting or stopping; waiting up to "+budget+" for it to answer")
}

// TestStopWaitsForAStartingHub: a hub that holds the lock and does not
// answer, of the key of the current definition, is waited for (Y4 = (a);
// §7.3, 2; §11.3): one line at once; an ok answer during the wait is sent the
// request, a 503 goes to its watch, a free lock is "ended", and the end of
// the budget of the relay is 2. Its deadline is its own.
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
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireOnePost(t, f, d.Key)
		wait := waitLine(d.Key, "2m11s")
		if !strings.HasPrefix(out, wait) {
			t.Errorf("stop did not first write %q:\n%s", wait, out)
		}
		requireLines(t, out, stopLine(d.Key, "stopped: the hub pid 4100 has ended (nobody holds hub.lock)"))
	})
	t.Run("ended during the wait", func(t *testing.T) {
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
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireNoPost(t, f)
		requireLines(t, out,
			waitLine(d.Key, "2m11s"),
			stopLine(d.Key, "the hub ended while it was starting or stopping; nothing was sent"),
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
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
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
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireNoPost(t, f)
		requireLines(t, out, stopLine(d.Key, "a hub holds hub.lock, but its health answer cannot be used (another key, or not of its form); nothing was sent"))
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
			if code != ExitIncomplete {
				t.Errorf("stop = %d, want 2:\n%s", code, out)
			}
			requireNoPost(t, f)
			requireLines(t, out, waitLine(d.Key, tt.budget), stopLine(d.Key, "the hub is still starting or stopping, or does not answer; it was not stopped"))
			if got := s.clock.elapsed(); got != tt.want {
				t.Errorf("stop waited for %s of the clock, want %s", got, tt.want)
			}
		})
	}
	const notWaited = "a hub holds hub.lock and does not answer: it is starting or stopping; it was not stopped (no current server definition has this key, so it is not waited for)"
	t.Run("selected by its record", func(t *testing.T) {
		s := newStopSetup(t)
		d := openDir(t, s.home, keyB)
		writeMeta(t, d, newMeta(s.root, "gh", "exec", 4100, execRunning(4200)))
		holdLock(t, d)
		out, code := s.stop(t, Selection{})
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out, stopLine(keyB, notWaited))
		if n := s.clock.count(); n != 0 {
			t.Errorf("stop paused %d times, want none", n)
		}
	})
	t.Run("all", func(t *testing.T) {
		s := newStopSetup(t)
		d := s.server(t, execConfig)
		holdLock(t, d)
		out, code := s.stop(t, Selection{All: true})
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out, "mcp-repo-relay: stop: key "+d.Key+": "+notWaited+"\n")
		if n := s.clock.count(); n != 0 {
			t.Errorf("stop paused %d times, want none", n)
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
	waitGL := "mcp-repo-relay: stop: key " + gl.Key + " (server gl): a hub holds hub.lock and does not answer: it is starting or stopping; waiting up to 2m20s for it to answer\n"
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
	if code := Stop(s.ctx, opts, targets); code != ExitOK {
		t.Errorf("stop = %d, want 0:\n%s", code, errOut.String())
	}
	requireLines(t, errOut.String(),
		stopLine(gh.Key, "the hub ended while it was starting or stopping; nothing was sent"),
		"mcp-repo-relay: stop: key "+gl.Key+" (server gl): the hub ended while it was starting or stopping; nothing was sent\n",
	)
	requireNoMarker(t, errOut.String())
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
	t.Run("two directories", func(t *testing.T) {
		s := newStopSetup(t)
		gh := openDir(t, s.home, writeConfig(t, s.root, "gh", execConfig))
		gl := openDir(t, s.home, writeConfig(t, s.root, "gl", dockerConfig))
		if err := os.Mkdir(gl.LockPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		out, code := s.stop(t, Selection{})
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out,
			stopLine(gh.Key, "not running: nobody was seen holding hub.lock"),
			"mcp-repo-relay: stop: key "+gl.Key+" (server gl): it cannot be told whether a hub runs: hub.lock is not a regular file of the user; nothing was sent\n",
		)
		out, code = s.stop(t, Selection{Name: "gh"})
		if code != ExitOK || strings.Contains(out, gl.Key) {
			t.Errorf("stop gh = %d, want 0 and nothing of gl:\n%s", code, out)
		}
	})
	t.Run("a definition that cannot be read", func(t *testing.T) {
		s := newStopSetup(t)
		gh := s.server(t, execConfig)
		writeConfig(t, s.root, "bad", "[upstream\n")
		out, code := s.stop(t, Selection{})
		if code != ExitIncomplete {
			t.Errorf("stop = %d, want 2:\n%s", code, out)
		}
		requireLines(t, out,
			fmt.Sprintf("mcp-repo-relay: stop: the server definition %q: ", state.ConfigPath(s.root, "bad")),
			stopLine(gh.Key, "not running: nobody was seen holding hub.lock"),
		)
	})
	t.Run("a directory that cannot be assigned", func(t *testing.T) {
		s := newStopSetup(t)
		gh := s.server(t, execConfig)
		other := openDir(t, s.home, keyB)
		writeRecordFile(t, other, state.MetaName, []byte(marker))
		out, code := s.stop(t, Selection{})
		if code != ExitOK {
			t.Errorf("stop = %d, want 0:\n%s", code, out)
		}
		requireLines(t, out,
			fmt.Sprintf("mcp-repo-relay: stop: the meta.json of the state directory %q (key %s) cannot be used: it is not a valid record of this state directory (it was left as it is); it cannot be told whose it is; nothing was done to it\n", other.Path, keyB),
			stopLine(gh.Key, "not running: nobody was seen holding hub.lock"),
		)
		requireNoMarker(t, out)
	})
	t.Run("no directory", func(t *testing.T) {
		s := newStopSetup(t)
		out, code := s.stop(t, Selection{})
		if code != ExitOK || out != "mcp-repo-relay: stop: no state directory of the selection was found; nothing was sent\n" {
			t.Errorf("stop = %d, %q", code, out)
		}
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
	if code != ExitOK {
		t.Errorf("stop --all = %d, want 0:\n%s", code, out)
	}
	requireOnePost(t, f, d.Key)
	// --all reads no record to select: without a meta.json, no server name.
	requireLines(t, out,
		"mcp-repo-relay: stop: key "+d.Key+": stopped: the hub pid 4100 has ended (nobody holds hub.lock)\n",
		"mcp-repo-relay: stop: key "+d.Key+`: may be left (from leftovers): hub pid 101 (started 2026-01-02T03:04:05Z), server "gh", docker container "mcp-repo-relay-gh-0a1b2c3d"; docker CLI pid 4343 does not exist; the container is not checked (doctor checks it)`+"\n",
	)
	if calls := docker.Calls(); len(calls) != 0 {
		t.Errorf("stop ran docker: %v", calls)
	}
	if calls := git.Calls(); len(calls) != 0 {
		t.Errorf("stop --all ran git: %v", calls)
	}
}
