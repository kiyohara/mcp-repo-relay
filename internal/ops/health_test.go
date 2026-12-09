package ops

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// TestPSServerFromRecord: SERVER is the name of meta.json, never the name of
// a health answer (a hub chose those bytes); without a record it is "?".
func TestPSServerFromRecord(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	recorded := openDir(t, home, keyA)
	writeMeta(t, recorded, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
	holdLock(t, recorded)
	serveHealth(t, recorded, http.StatusOK, health(hub.HealthOK, marker, 4242, keyA, "exec", ptr("")))
	noRecord := openDir(t, home, keyB)
	holdLock(t, noRecord)
	serveHealth(t, noRecord, http.StatusOK, health(hub.HealthOK, marker, 4343, keyB, "exec", ptr("")))

	out, errOut, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d:\n%s%s", code, out, errOut)
	}
	if strings.Contains(out+errOut, marker) {
		t.Errorf("ps wrote the name of a health answer:\n%s", out)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); strings.Join(r, "|") != keyA+`|"/r"|gh|running|2026-01-02T03:04:05Z|-|exec pid=5000|-` {
		t.Errorf("row with a record = %q", r)
	}
	if r := p.row(t, keyB); strings.Join(r, "|") != keyB+"|?|?|running|?|-|?|-" {
		t.Errorf("row without a record = %q", r)
	}
}

// TestPSPIDMismatchOfAStoppedUpstream: a hub of the key answers with another
// pid than meta.json, whose upstream is none: the record is still of another
// hub (§7.2), and its STARTED and UPSTREAM are not shown as the row's.
func TestPSPIDMismatchOfAStoppedUpstream(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, upstreamNone()))
	holdLock(t, d)
	serveHealth(t, d, http.StatusOK, health(hub.HealthOK, "gh", 9999, keyA, "exec", ptr("")))

	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d:\n%s", code, out)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "running" || r[4] != "?" || r[6] != "?" {
		t.Errorf("row = %q, want running with STARTED and UPSTREAM \"?\"", r)
	}
	if n := p.noteWith(keyA, "meta.json is the record of another hub"); n != "meta.json is the record of another hub (pid 4242, started 2026-01-02T03:04:05Z): upstream -" {
		t.Errorf("notes = %q, want the record of another hub", p.notes[keyA])
	}
}

// TestPSSwapWithAnAnswer: the lock is free at the first look and held at the
// second, and the hub answers. With another pid than meta.json, the record
// is of another hub; with the pid of meta.json, it cannot be told whether
// its upstream is left (the lock changed). Neither is told as left.
func TestPSSwapWithAnAnswer(t *testing.T) {
	for _, c := range []struct {
		name     string
		pid      int
		started  string
		upstream string
		note     string
	}{
		{"another pid", 9999, "?", "?", "meta.json is the record of another hub (pid 4242, started 2026-01-02T03:04:05Z): upstream exec pid=5000"},
		{"the same pid", 4242, "2026-01-02T03:04:05Z", "exec pid=5000", "meta.json: hub pid 4242 (started 2026-01-02T03:04:05Z), upstream exec pid=5000: it cannot be told whether it is left (the lock changed while the records were read; a hub may be starting or stopping)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := stateHome(t)
			setPIDs(t, map[int]pidState{5000: pidExists})
			d := openDir(t, home, keyA)
			writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
			holdLock(t, d)()
			serveHealth(t, d, http.StatusOK, health(hub.HealthOK, "gh", c.pid, keyA, "exec", ptr("")))
			setBeforeSecondProbe(t, func(got *state.Dir) {
				if got.Key == keyA {
					holdLock(t, got)
				}
			})
			out, _, code := runPS(t, baseEnv(home))
			if code != ExitOK {
				t.Fatalf("ps = %d:\n%s", code, out)
			}
			p := parsePS(t, out)
			if r := p.row(t, keyA); r[3] != "running" || r[4] != c.started || r[6] != c.upstream {
				t.Errorf("row = %q", r)
			}
			if p.noteWith(keyA, c.note) == "" {
				t.Errorf("notes = %q, want %q", p.notes[keyA], c.note)
			}
			if n := p.noteWith(keyA, "may be left"); n != "" {
				t.Errorf("the upstream is told as left: %q", n)
			}
		})
	}
}

// TestPSLockFileAppears: no lock file at the first look, a free one at the
// second (a relay that starts a hub creates it): the row is unknown, and the
// upstream of meta.json is not told as left.
func TestPSLockFileAppears(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, map[int]pidState{5000: pidExists})
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
	if s, err := d.ProbeLock(); err != nil || s != state.LockMissing {
		t.Fatalf("ProbeLock = %v, %v; want no lock file", s, err)
	}
	setBeforeSecondProbe(t, func(got *state.Dir) {
		if got.Key == keyA {
			holdLock(t, got)()
		}
	})
	out, _, code := runPS(t, baseEnv(home))
	if code != ExitIncomplete {
		t.Errorf("ps = %d, want %d", code, ExitIncomplete)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "unknown" {
		t.Errorf("row = %q, want unknown", r)
	}
	if p.noteWith(keyA, "unknown: hub.lock appeared or went away while the records were read; a relay may be starting a hub") == "" {
		t.Errorf("notes = %q, want why it is unknown", p.notes[keyA])
	}
	if p.noteWith(keyA, "it cannot be told whether it is left (the lock changed") == "" {
		t.Errorf("notes = %q, want that it cannot be told", p.notes[keyA])
	}
	if n := p.noteWith(keyA, "may be left"); n != "" {
		t.Errorf("the upstream is told as left: %q", n)
	}
}

// TestPSLockFileChangesWithNothingElse: the lock file appears (or goes away)
// between the two looks, in a directory with no record or with an upstream
// that is none: the change alone makes the row shown, and unknown.
func TestPSLockFileChangesWithNothingElse(t *testing.T) {
	for _, c := range []struct {
		name   string
		appear bool
		meta   bool
	}{
		{"appears, no record", true, false},
		{"appears, upstream none", true, true},
		{"goes away, no record", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := stateHome(t)
			setPIDs(t, nil)
			d := openDir(t, home, keyA)
			if c.meta {
				writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, upstreamNone()))
			}
			if !c.appear {
				holdLock(t, d)()
			}
			setBeforeSecondProbe(t, func(got *state.Dir) {
				if got.Key != keyA {
					return
				}
				if c.appear {
					holdLock(t, got)()
					return
				}
				if err := os.Remove(filepath.Join(got.Path, "hub.lock")); err != nil {
					t.Error(err)
				}
			})
			out, _, code := runPS(t, baseEnv(home))
			if code != ExitIncomplete {
				t.Errorf("ps = %d, want %d:\n%s", code, ExitIncomplete, out)
			}
			p := parsePS(t, out)
			if r := p.row(t, keyA); r[3] != "unknown" {
				t.Errorf("row = %q, want unknown", r)
			}
			if p.noteWith(keyA, "unknown: hub.lock appeared or went away while the records were read") == "" {
				t.Errorf("notes = %q", p.notes[keyA])
			}
		})
	}
}

// TestPSHealthThatCannotBeUsed: answers that a hub of the key never gives
// (§7.1): each makes the row unknown, nothing of the answer is used or
// written, and ps ends with ExitIncomplete. The bytes of the answers hold
// marker, which never shows.
func TestPSHealthThatCannotBeUsed(t *testing.T) {
	good := func(extra string) string {
		return `{"status":"ok","name":"` + marker + `","pid":4242,"key":"` + keyA + `","upstream":{"kind":"exec"}` + extra + `}`
	}
	for _, c := range []struct {
		name, answer string
	}{
		{"activity null", httpAnswer(200, good(`,"activity":null`))},
		{"activity empty", httpAnswer(200, good(`,"activity":{}`))},
		{"activity without in_flight", httpAnswer(200, good(`,"activity":{"last_request":""}`))},
		{"in_flight negative", httpAnswer(200, good(`,"activity":{"last_request":"","in_flight":-1}`))},
		{"in_flight a string", httpAnswer(200, good(`,"activity":{"last_request":"","in_flight":"0"}`))},
		{"last_request not a time", httpAnswer(200, good(`,"activity":{"last_request":"`+marker+`","in_flight":0}`))},
		{"pid over pid_t", httpAnswer(200, `{"status":"ok","pid":2147483648,"key":"`+keyA+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"pid not an integer", httpAnswer(200, `{"status":"ok","pid":4242.5,"key":"`+keyA+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"pid 1", httpAnswer(200, `{"status":"ok","pid":1,"key":"`+keyA+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"pid missing", httpAnswer(200, `{"status":"ok","key":"`+keyA+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"key missing", httpAnswer(200, `{"status":"ok","pid":4242,"upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"another key", httpAnswer(200, `{"status":"ok","pid":4242,"key":"`+keyB+`","upstream":{"kind":"exec"},"name":"`+marker+`"}`)},
		{"upstream missing", httpAnswer(200, `{"status":"ok","pid":4242,"key":"`+keyA+`","name":"`+marker+`"}`)},
		{"another upstream kind", httpAnswer(200, `{"status":"ok","pid":4242,"key":"`+keyA+`","upstream":{"kind":"`+marker+`"}}`)},
		{"status ok with 503", httpAnswer(503, good(""))},
		{"another status", httpAnswer(200, `{"status":"`+marker+`","pid":4242,"key":"`+keyA+`","upstream":{"kind":"exec"}}`)},
		{"an array", httpAnswer(200, `["`+marker+`"]`)},
		{"not JSON", httpAnswer(200, marker)},
		{"too long", httpAnswer(200, good(`,"pad":"`+strings.Repeat("x", maxHealthBody)+`"`))},
		{"broken HTTP", marker + "\r\n\r\n"},
		{"cut body", "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 400\r\n\r\n" + good("")[:40]},
		// Bytes came, then nothing more, and the connection stays (held
		// below): the time limit of the request ends it.
		{"body stops", "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 400\r\n\r\n" + good("")[:40]},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := stateHome(t)
			setPIDs(t, map[int]pidState{5000: pidExists})
			d := openDir(t, home, keyA)
			writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
			holdLock(t, d)
			serveRawHeld(t, d, c.answer, c.name == "body stops")
			out, errOut, code := runPS(t, baseEnv(home))
			if code != ExitIncomplete {
				t.Errorf("ps = %d, want %d", code, ExitIncomplete)
			}
			if strings.Contains(out+errOut, marker) {
				t.Errorf("ps wrote bytes of the answer:\n%s%s", out, errOut)
			}
			p := parsePS(t, out)
			if r := p.row(t, keyA); strings.Join(r, "|") != keyA+`|"/r"|gh|unknown|2026-01-02T03:04:05Z|?|exec pid=5000|-` {
				t.Errorf("row = %q", r)
			}
			if want := []string{"unknown: the hub's health answer cannot be used"}; strings.Join(p.notes[keyA], "\n") != strings.Join(want, "\n") {
				t.Errorf("notes = %q, want %q", p.notes[keyA], want)
			}
		})
	}
}

// TestPSHealthWithoutAByte: something takes the connection and closes it
// without a byte: no answer, as when nobody is there (busy).
func TestPSHealthWithoutAByte(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	holdLock(t, d)
	serveRaw(t, d, "")
	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Errorf("ps = %d, want 0", code)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); strings.Join(r, "|") != keyA+"|?|?|busy|?|?|?|-" {
		t.Errorf("row = %q", r)
	}
}

// TestPSHealthOfAnM2Hub: the health answer of a hub of M2, which has no
// activity (internal/hub's Health at ceba61a, written out as that hub wrote
// it), is used: the row is running, and LAST REQUEST cannot be told.
func TestPSHealthOfAnM2Hub(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
	holdLock(t, d)
	serveRaw(t, d, httpAnswer(200, `{"status":"ok","name":"gh","version":"0.2.0","pid":4242,"upstream":{"kind":"exec"},"key":"`+keyA+`"}`))
	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d:\n%s", code, out)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); strings.Join(r, "|") != keyA+`|"/r"|gh|running|2026-01-02T03:04:05Z|?|exec pid=5000|-` {
		t.Errorf("row = %q", r)
	}
	if n := p.notes[keyA]; len(n) != 0 {
		t.Errorf("notes = %q, want none", n)
	}
}

// TestPSSocketRecordNotShown: hub.sock does not fit, and the socket-path
// record names another socket: no health is asked, the row is unknown with
// the class of the error only, and the bytes of the record never show.
func TestPSSocketRecordNotShown(t *testing.T) {
	// Only the lock is used here: the path may be long.
	home := filepath.Join(t.TempDir(), strings.Repeat("h", 100))
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	if n := len(filepath.Join(d.Path, "hub.sock")); n <= hub.SocketPathLimit() {
		t.Fatalf("hub.sock fits (%d bytes): the test needs a longer home", n)
	}
	writeRecordFile(t, d, "socket-path", []byte("/tmp/"+marker+"/x.sock\n"))
	_, _, sockErr := d.BoundSocketPath(hub.SocketPathLimit())
	if sockErr == nil {
		t.Fatal("the socket-path record of the test is valid")
	}
	holdLock(t, d)
	out, errOut, code := runPS(t, baseEnv(home))
	if code != ExitIncomplete {
		t.Errorf("ps = %d, want %d", code, ExitIncomplete)
	}
	for _, bad := range []string{marker, sockErr.Error()} {
		if strings.Contains(out+errOut, bad) {
			t.Errorf("ps wrote %q:\n%s%s", bad, out, errOut)
		}
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "unknown" {
		t.Errorf("row = %q, want unknown", r)
	}
	if p.noteWith(keyA, "unknown: the socket of the state directory cannot be told: ") == "" {
		t.Errorf("notes = %q", p.notes[keyA])
	}
}

// TestLookPID: a pid out of the range of a process is never looked at; this
// process exists.
func TestLookPID(t *testing.T) {
	for _, pid := range []int{math.MinInt32, -1, 0, 1, math.MaxInt32 + 1} {
		if s := lookPID(pid); s != pidUnknown {
			t.Errorf("lookPID(%d) = %v, want unknown", pid, s)
		}
	}
	if s := lookPID(os.Getpid()); s != pidExists {
		t.Errorf("lookPID(own pid) = %v, want exists", s)
	}
	for _, c := range []struct {
		pid  int64
		want bool
	}{{1, false}, {2, true}, {math.MaxInt32, true}, {math.MaxInt32 + 1, false}, {-2, false}} {
		if got := validPID(c.pid); got != c.want {
			t.Errorf("validPID(%d) = %v, want %v", c.pid, got, c.want)
		}
	}
}

// failingWriter fails every write.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

// TestPSOutputFails: ps ends with ExitIncomplete when its output cannot be
// written, even when every row is known.
func TestPSOutputFails(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	openDir(t, home, key0)
	var errOut bytes.Buffer
	code := PS(context.Background(), Options{Env: baseEnv(home), Stdout: failingWriter{}, Stderr: &errOut})
	if code != ExitIncomplete {
		t.Errorf("ps = %d, want %d", code, ExitIncomplete)
	}
}
