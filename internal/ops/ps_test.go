package ops

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
)

// TestPSStates: one state home with a directory for each STATE of ps (§7.2),
// and two that are not shown (O2). ps runs neither git nor docker (§11.5:
// both fakes are first in PATH, and neither is called), and changes nothing
// in the state home.
func TestPSStates(t *testing.T) {
	home := stateHome(t)
	root := "/work/repo"
	setPIDs(t, map[int]pidState{6000: pidExists, 6100: pidGone})

	// running: the lock is held and the hub answers with the pid of meta.json.
	running := openDir(t, home, keyA)
	writeMeta(t, running, newMeta(root, "gh", "exec", 4242, execRunning(5000)))
	holdLock(t, running)
	serveHealth(t, running, http.StatusOK, health(hub.HealthOK, "gh", 4242, keyA, "exec", ptr("2026-02-03T04:05:06Z")))
	if err := os.WriteFile(running.LogPath(), make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}

	// stopping: 503 "stopping"; and upstream_exited, which also stops.
	stopping := openDir(t, home, keyB)
	writeMeta(t, stopping, newMeta(root, "lin", "exec", 4300, execRunning(5100)))
	holdLock(t, stopping)
	serveHealth(t, stopping, http.StatusServiceUnavailable, health(hub.HealthStopping, "lin", 4300, keyB, "exec", ptr("")))
	exited := openDir(t, home, keyC)
	writeMeta(t, exited, newMeta(root, "sl", "exec", 4400, execRunning(5200)))
	holdLock(t, exited)
	serveHealth(t, exited, http.StatusServiceUnavailable, health(hub.HealthUpstreamExited, "sl", 4400, keyC, "exec", nil))

	// busy: the lock is held, and nobody answers (a relay that starts a hub).
	busy := openDir(t, home, keyD)
	holdLock(t, busy)

	// left: no lock file, and meta.json has an upstream that is not none.
	left := openDir(t, home, keyE)
	writeMeta(t, left, newMeta(root, "gh", "exec", 4500, execRunning(6000)))
	carryOver(t, left, newMeta(root, "gh", "exec", 4499, execRunning(6100)))

	// Not shown: a free lock and an upstream that is none; an empty directory.
	quiet := openDir(t, home, keyF)
	writeMeta(t, quiet, newMeta(root, "gh", "exec", 4600, upstreamNone()))
	release := holdLock(t, quiet)
	release()
	openDir(t, home, key0)

	g := fakegit.New(t)
	f := fakedocker.New(t)
	env := f.Env(g.Env(baseEnv(home)))
	g.RequireFirstInPath(t, pathOf(env))
	f.RequireFirstInPath(t, pathOf(env))

	before := snapshot(t, home)
	out, errOut, code := runPS(t, env)
	requireSameTree(t, before, snapshot(t, home))
	if code != ExitOK || errOut != "" {
		t.Fatalf("ps = %d, stderr %q; want 0 and nothing", code, errOut)
	}
	if calls := g.Calls(); len(calls) != 0 {
		t.Errorf("ps ran git: %v", calls)
	}
	if calls := f.Calls(); len(calls) != 0 {
		t.Errorf("ps ran docker: %v", calls)
	}

	p := parsePS(t, out)
	if want := []string{keyA, keyB, keyC, keyD, keyE}; strings.Join(p.order, " ") != strings.Join(want, " ") {
		t.Fatalf("rows = %v, want %v:\n%s", p.order, want, out)
	}
	quotedRoot := `"/work/repo"`
	for _, c := range []struct {
		key  string
		want []string
	}{
		{keyA, []string{keyA, quotedRoot, "gh", "running", "2026-01-02T03:04:05Z", "2026-02-03T04:05:06Z", "exec pid=5000", "2.0KiB"}},
		{keyB, []string{keyB, quotedRoot, "lin", "stopping", "2026-01-02T03:04:05Z", "-", "exec pid=5100", "-"}},
		{keyC, []string{keyC, quotedRoot, "sl", "stopping", "2026-01-02T03:04:05Z", "?", "exec pid=5200", "-"}},
		{keyD, []string{keyD, "?", "?", "busy", "?", "?", "?", "-"}},
		// No hub was asked: LAST REQUEST cannot be told.
		{keyE, []string{keyE, quotedRoot, "gh", "left", "2026-01-02T03:04:05Z", "?", "exec pid=6000", "-"}},
	} {
		if got := p.row(t, c.key); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("row %s = %q, want %q", c.key, got, c.want)
		}
	}
	for _, key := range []string{keyA, keyB, keyC, keyD} {
		if n := p.notes[key]; len(n) != 0 {
			t.Errorf("notes of %s = %q, want none", key, n)
		}
	}

	// What may be left: the entry of leftovers first, then meta.json; the pid
	// that exists gets a way to look at it, the one that is gone does not.
	notes := p.notes[keyE]
	if len(notes) < 3 {
		t.Fatalf("notes of the left row = %q", notes)
	}
	if !strings.HasPrefix(notes[0], "may be left (from leftovers): hub pid 4499") || !strings.Contains(notes[0], "upstream pid 6100 does not exist") || strings.Contains(notes[0], "ps -p") {
		t.Errorf("first note = %q", notes[0])
	}
	if !strings.HasPrefix(notes[1], "may be left (from meta.json): hub pid 4500") || !strings.Contains(notes[1], "upstream pid 6000 exists") || !strings.Contains(notes[1], "ps -p 6000 -o lstart=,comm=") {
		t.Errorf("second note = %q", notes[1])
	}
	if n := p.noteWith(keyE, "once what may be left is dealt with"); !strings.Contains(n, filepath.Join(left.Path, "leftovers")) {
		t.Errorf("no guidance to remove leftovers: %q", notes)
	}
}

// TestPSHubPIDMismatch: the lock is held both times, and the hub that
// answers has another pid than meta.json: the record is of another hub, so
// STARTED and UPSTREAM are "?" (§7.2), and nothing is told as left.
func TestPSHubPIDMismatch(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
	holdLock(t, d)
	serveHealth(t, d, http.StatusOK, health(hub.HealthOK, "gh", 9999, keyA, "exec", ptr("")))

	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d:\n%s", code, out)
	}
	p := parsePS(t, out)
	r := p.row(t, keyA)
	if r[3] != "running" || r[4] != "?" || r[6] != "?" {
		t.Errorf("row = %q, want running with STARTED and UPSTREAM \"?\"", r)
	}
	if p.noteWith(keyA, "meta.json is the record of another hub (pid 4242") == "" {
		t.Errorf("notes = %q, want the record of another hub", p.notes[keyA])
	}
	if p.noteWith(keyA, "may be left") != "" {
		t.Errorf("notes = %q, want nothing told as left", p.notes[keyA])
	}
}

// TestPSLastRequestZeroTime: a last_request that is not empty is the time of
// a request, also the zero time; only "" is "-".
func TestPSLastRequestZeroTime(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	for i, c := range []struct{ key, last string }{
		{keyA, "0001-01-01T00:00:00Z"},
		{keyB, ""},
	} {
		d := openDir(t, home, c.key)
		writeMeta(t, d, newMeta("/r", "gh", "exec", 4242+i, execRunning(5000+i)))
		holdLock(t, d)
		serveHealth(t, d, http.StatusOK, health(hub.HealthOK, "gh", 4242+i, c.key, "exec", ptr(c.last)))
	}
	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d:\n%s", code, out)
	}
	p := parsePS(t, out)
	for key, want := range map[string]string{keyA: "0001-01-01T00:00:00Z", keyB: "-"} {
		if r := p.row(t, key); r[3] != "running" || r[5] != want {
			t.Errorf("row %s = %q, want running with LAST REQUEST %q", key, r, want)
		}
	}
}

// TestPSSwap: the lock changes between the two looks (§5.4). The upstream of
// meta.json is told as left only when both looks found the lock free.
func TestPSSwap(t *testing.T) {
	t.Run("taken", func(t *testing.T) {
		home := stateHome(t)
		setPIDs(t, map[int]pidState{5000: pidExists})
		d := openDir(t, home, keyA)
		writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
		// The lock file exists and is free at the first look; a hub takes it
		// before the second.
		holdLock(t, d)()
		setBeforeSecondProbe(t, func(got *state.Dir) {
			if got.Key == keyA {
				holdLock(t, got)
			}
		})
		out, _, code := runPS(t, baseEnv(home))
		p := parsePS(t, out)
		if r := p.row(t, keyA); r[3] != "busy" {
			t.Errorf("row = %q, want busy", r)
		}
		if code != ExitOK {
			t.Errorf("ps = %d, want 0", code)
		}
		if n := p.noteWith(keyA, "may be left"); n != "" {
			t.Errorf("the upstream is told as left: %q", n)
		}
		if p.noteWith(keyA, "it cannot be told whether it is left (the lock changed") == "" {
			t.Errorf("notes = %q, want that it cannot be told", p.notes[keyA])
		}
	})
	t.Run("let go", func(t *testing.T) {
		home := stateHome(t)
		setPIDs(t, nil)
		d := openDir(t, home, keyA)
		writeMeta(t, d, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))
		release := holdLock(t, d)
		setBeforeSecondProbe(t, func(*state.Dir) { release() })
		out, _, code := runPS(t, baseEnv(home))
		p := parsePS(t, out)
		if r := p.row(t, keyA); r[3] != "unknown" {
			t.Errorf("row = %q, want unknown", r)
		}
		if code != ExitIncomplete {
			t.Errorf("ps = %d, want %d", code, ExitIncomplete)
		}
		if p.noteWith(keyA, "unknown: the lock was let go") == "" || p.noteWith(keyA, "may be left") != "" {
			t.Errorf("notes = %q", p.notes[keyA])
		}
	})
}

// TestPSDockerNotChecked: a docker upstream that may be left is told with its
// container, which ps does not check (§7.2; doctor does).
func TestPSDockerNotChecked(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, map[int]pidState{7000: pidGone})
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r", "gh", "docker", 4242, dockerRunning(7000, "mcp-repo-relay-gh-0123abcd")))
	out, _, code := runPS(t, baseEnv(home))
	if code != ExitOK {
		t.Fatalf("ps = %d", code)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "left" || r[6] != `docker "mcp-repo-relay-gh-0123abcd"` {
		t.Errorf("row = %q", r)
	}
	n := p.noteWith(keyA, "may be left (from meta.json)")
	for _, part := range []string{`docker container "mcp-repo-relay-gh-0123abcd"`, "docker CLI pid 7000 does not exist", "the container is not checked (doctor checks it)"} {
		if !strings.Contains(n, part) {
			t.Errorf("note %q does not contain %q", n, part)
		}
	}
	if strings.Contains(out, "rm -f") {
		t.Errorf("ps wrote a removal command:\n%s", out)
	}
}

// TestPSPendingAndDropped: an exec upstream that was pending (no pid) gets
// its own line, and the dropped count of leftovers is told.
func TestPSPendingAndDropped(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	for i := range state.MaxLeftovers + 2 {
		carryOver(t, d, newMeta("/r", "gh", "exec", 3000+i, execRunning(8000+i)))
	}
	carryOver(t, d, newMeta("/r", "gh", "exec", 3999, execPending()))
	out, _, _ := runPS(t, baseEnv(home))
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "left" {
		t.Errorf("row = %q, want left", r)
	}
	if p.noteWith(keyA, "hub pid 3999 (started 2026-01-02T03:04:05Z), server \"gh\", exec: an upstream whose pid is unknown may be running") == "" {
		t.Errorf("notes = %q, want the pending upstream on a line", p.notes[keyA])
	}
	if p.noteWith(keyA, "leftovers: 3 older entries were dropped (at most 8 are kept)") == "" {
		t.Errorf("notes = %q, want the dropped count", p.notes[keyA])
	}
}

// TestPSRecordCases: the four cases of a state directory of §11.3: only a
// .rejected file, only a dropped count, a record that cannot be used, and a
// record with no lock file. The content of a record that cannot be used, and
// the text of the error of internal/state, never show.
func TestPSRecordCases(t *testing.T) {
	home := stateHome(t)
	setPIDs(t, nil)

	rejected := openDir(t, home, keyA)
	writeRecordFile(t, rejected, "meta.json.rejected", []byte(`{"root":"`+marker+`"}`))

	dropped := openDir(t, home, keyB)
	writeDroppedOnly(t, dropped, 3)

	broken := openDir(t, home, keyC)
	writeRecordFile(t, broken, state.MetaName, []byte(`{"version":1,"root":"`+marker+`"}`))
	writeRecordFile(t, broken, state.LeftoversName, []byte("not json "+marker+"\n"))
	_, metaErr := broken.ReadMeta()
	_, leftErr := broken.ReadLeftovers()
	if metaErr == nil || leftErr == nil {
		t.Fatal("the broken records of the test are valid")
	}

	noLock := openDir(t, home, keyD)
	writeMeta(t, noLock, newMeta("/r", "gh", "exec", 4242, execRunning(5000)))

	before := snapshot(t, home)
	out, errOut, code := runPS(t, baseEnv(home))
	requireSameTree(t, before, snapshot(t, home))
	if code != ExitOK {
		t.Errorf("ps = %d, want 0", code)
	}
	all := out + errOut
	for _, bad := range []string{marker, metaErr.Error(), leftErr.Error()} {
		if strings.Contains(all, bad) {
			t.Errorf("the output holds %q:\n%s", bad, all)
		}
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[3] != "stopped" {
		t.Errorf("row of .rejected = %q", r)
	}
	if p.noteWith(keyA, `meta.json.rejected" exists: a record that could not be used was set aside (its content is not read)`) == "" {
		t.Errorf("notes of .rejected = %q", p.notes[keyA])
	}
	if r := p.row(t, keyB); r[3] != "stopped" {
		t.Errorf("row of dropped = %q", r)
	}
	if p.noteWith(keyB, "leftovers: 3 older entries were dropped") == "" || p.noteWith(keyB, "once what may be left is dealt with") == "" {
		t.Errorf("notes of dropped = %q", p.notes[keyB])
	}
	if r := p.row(t, keyC); r[3] != "stopped" || r[1] != "?" {
		t.Errorf("row of broken = %q", r)
	}
	for _, name := range []string{"meta.json", "leftovers"} {
		if p.noteWith(keyC, filepath.Join(broken.Path, name)+`" cannot be used: it is not a valid record of this state directory (it was left as it is)`) == "" {
			t.Errorf("notes of broken = %q, want %s", p.notes[keyC], name)
		}
	}
	if r := p.row(t, keyD); r[3] != "left" {
		t.Errorf("row of no lock = %q", r)
	}
}

// TestPSUnknown: a state directory that cannot be used is a row "unknown"
// with only the class of the error, and ps ends with ExitIncomplete; a state
// home that cannot be used ends ps with ExitError.
func TestPSUnknown(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		home := stateHome(t)
		setPIDs(t, nil)
		d := openDir(t, home, keyA)
		if err := os.Chmod(d.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		out, _, code := runPS(t, baseEnv(home))
		if code != ExitIncomplete {
			t.Errorf("ps = %d, want %d", code, ExitIncomplete)
		}
		p := parsePS(t, out)
		r := p.row(t, keyA)
		if strings.Join(r[1:], "|") != "?|?|unknown|?|?|?|?" {
			t.Errorf("row = %q", r)
		}
		if p.noteWith(keyA, "unknown: the state directory cannot be used: it is not private to the user") == "" || p.noteWith(keyA, `state directory "`+d.Path+`"`) == "" {
			t.Errorf("notes = %q", p.notes[keyA])
		}
	})
	t.Run("home", func(t *testing.T) {
		home := stateHome(t)
		if err := os.MkdirAll(filepath.Join(home, "mcp-repo-relay"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(home, "mcp-repo-relay"), 0o777); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := runPS(t, baseEnv(home))
		if code != ExitError || !strings.HasPrefix(errOut, "mcp-repo-relay: ps: cannot use the state home ") {
			t.Errorf("ps = %d, stderr %q", code, errOut)
		}
	})
	t.Run("no home", func(t *testing.T) {
		_, errOut, code := runPS(t, []string{"PATH=/usr/bin:/bin"})
		if code != ExitError || errOut != "mcp-repo-relay: ps: cannot place the state home: neither XDG_STATE_HOME nor HOME is an absolute path\n" {
			t.Errorf("ps = %d, stderr %q", code, errOut)
		}
	})
}

// TestPSEscapes: a root with a line break and control characters, and the
// path of a state home with them, are written in the %q form: every row and
// note stays one line, and no control character goes out.
func TestPSEscapes(t *testing.T) {
	// No lock is held here, so no socket is used: the path may be long.
	home := filepath.Join(t.TempDir(), "h\x1b[31m\nx")
	setPIDs(t, nil)
	d := openDir(t, home, keyA)
	writeMeta(t, d, newMeta("/r\n\x1b]0;title\x07\tx", "gh", "exec", 4242, execRunning(5000)))
	bad := openDir(t, home, keyB)
	if err := os.Chmod(bad.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, _ := runPS(t, baseEnv(home))
	if strings.ContainsAny(out, "\x1b\x07\t\r") {
		t.Errorf("ps wrote a control character:\n%q", out)
	}
	p := parsePS(t, out)
	if r := p.row(t, keyA); r[1] != `"/r\n\x1b]0;title\a\tx"` {
		t.Errorf("REPO = %s", r[1])
	}
	if p.noteWith(keyB, `h\x1b[31m\nx`) == "" {
		t.Errorf("notes = %q, want the path in the %%q form", p.notes[keyB])
	}
}
