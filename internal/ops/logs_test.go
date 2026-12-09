package ops

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// The messages of the hub that logs treats apart, and the field that it
// drops, written out here (internal/hub's msgUpstreamOutput and
// msgSecretFailed, and the detail of the latter): the test must not take
// them from the code that it tests.
const (
	testMsgUpstreamOutput = "upstream output"
	testMsgSecretFailed   = "reading a secret failed"
	testDetailKey         = "detail"
)

// hubLog returns a hub.log as a hub writes it: slog's text form (with values
// that need quoting), a line of the cli, and the output of an upstream, which
// the hub logs with "upstream output", and bare lines that no logger wrote.
func hubLog(t *testing.T) (log string, shown []string) {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("hub is ready", "socket", "/tmp/a b/hub.sock", "pid", 4242)
	shown = append(shown, buf.String())
	buf.Reset()

	logger.Info(testMsgUpstreamOutput, "stream", "stderr", "line", "token="+marker)
	logger.Info(testMsgUpstreamOutput, "line", `msg="hub is ready" `+marker)
	hidden := buf.String()
	buf.Reset()

	const detail = ` detail="op: ` + marker + ` detail"`
	logger.Warn(testMsgSecretFailed, "name", "TOKEN", testDetailKey, "op: "+marker+" detail", "class", "exit")
	secret := buf.String()
	buf.Reset()
	if !strings.Contains(secret, detail) {
		t.Fatalf("slog wrote %q, without %q", secret, detail)
	}

	logger.Info("a value with msg=upstream output inside", "k", "v")
	inside := buf.String()
	buf.Reset()

	cli := "mcp-repo-relay: hub: a line of the cli\n"
	bare := "upstream wrote this " + marker + "\n"
	broken := `time=2026 level=INFO msg="unclosed ` + marker + "\n"

	log = shown[0] + hidden + secret + inside + cli + bare + broken
	// The line of the failed secret is shown without its detail field.
	shown = append(shown, strings.Replace(secret, detail, "", 1), inside, cli)
	return log, shown
}

// TestHubLineAmbiguous: a slog line is shown only when it has exactly one
// msg and every token is in slog's form (§7.4); anything else is dropped
// whole, so that no output of an upstream comes out behind a line that looks
// like the hub's (M1 of the first review).
func TestHubLineAmbiguous(t *testing.T) {
	const ts = "time=2026-01-02T03:04:05.000Z level=INFO "
	for _, line := range []string{
		// A second msg that says that it is the output of an upstream.
		ts + `msg="hub is ready" msg="upstream output" line=` + marker,
		ts + `msg="hub is ready" msg="reading a secret failed" detail=` + marker,
		// The same msg twice.
		ts + `msg="hub is ready" msg="hub is ready" x=` + marker,
		// No msg at all.
		ts + `line=` + marker,
		"time=2026 " + marker,
		// An unquoted token that slog would have quoted: invalid UTF-8, a
		// control character, a character that is not printable, an empty
		// value.
		ts + "msg=ok x=\xff" + marker,
		ts + "msg=ok x=\x1b[31m" + marker,
		ts + "msg=ok x=a\x7f" + marker,
		ts + "msg=ok x=\xe2\x80\x8b" + marker, // U+200B, a zero width space
		ts + "msg=ok x\x00=1 y=" + marker,
		ts + "msg=ok x= y=" + marker,
		ts + "msg=ok k\x1b=v y=" + marker,
		// A tab in place of the space between fields.
		ts + "msg=ok\tline=" + marker,
		// A quoted value with a raw line break cannot be one line, but a
		// quote that is not closed is not slog's either.
		ts + `msg="ok line=` + marker,
	} {
		if out, ok := hubLine([]byte(line)); ok {
			t.Errorf("hubLine(%q) = %q, want it dropped", line, out)
		}
	}
	// What slog writes for the same fields passes.
	for _, line := range []string{
		ts + `msg="hub is ready" pid=4242`,
		ts + `msg=ready path="/a b" ok=true dur=1.5s ünïcode=é back\slash=x`,
	} {
		if out, ok := hubLine([]byte(line)); !ok || string(out) != line {
			t.Errorf("hubLine(%q) = %q, %v; want it shown as it is", line, out, ok)
		}
	}
	// The line of a failed secret keeps its fields but every detail.
	line := ts + `msg="reading a secret failed" name=TOKEN detail=a class=exit detail="b c"`
	if out, ok := hubLine([]byte(line)); !ok || string(out) != ts+`msg="reading a secret failed" name=TOKEN class=exit` {
		t.Errorf("hubLine(%q) = %q, %v", line, out, ok)
	}
}

// logsFixture is a repo root and a state home with the hubs of the server gh.
type logsFixture struct {
	root, home string
	env        []string
}

func newLogsFixture(t *testing.T) *logsFixture {
	t.Helper()
	home := stateHome(t)
	return &logsFixture{root: repoRoot(t), home: home, env: baseEnv(home)}
}

// hub makes the state directory of key with a meta.json of gh in the root,
// started at at, and a hub.log with log (none when log is "").
func (f *logsFixture) hub(t *testing.T, key string, at time.Time, log string) *state.Dir {
	t.Helper()
	d := openDir(t, f.home, key)
	m := newMeta(f.root, "gh", "exec", 4242, upstreamNone())
	m.Started = at
	writeMeta(t, d, m)
	if log != "" {
		if err := os.WriteFile(d.LogPath(), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func (f *logsFixture) run(t *testing.T, r LogsRequest) (string, string, int) {
	t.Helper()
	var o output
	code := Logs(context.Background(), o.options(f.env, ""), r)
	return o.stdout.String(), o.stderr.String(), code
}

// TestLogsDefaultAndRaw: by default only the lines that the hub wrote itself
// (§7.4, Y8 = (b)): no output of the upstream, no detail of a failed secret,
// no line that is not of the hub's forms; with --raw, all of it.
func TestLogsDefaultAndRaw(t *testing.T) {
	f := newLogsFixture(t)
	log, shown := hubLog(t)
	// No trailing line break: a log that is not followed shows its last line.
	log += "mcp-repo-relay: last line without a break"
	shown = append(shown, "mcp-repo-relay: last line without a break\n")
	f.hub(t, keyA, started, log)

	out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
	if code != ExitOK {
		t.Fatalf("logs = %d, stderr %q", code, errOut)
	}
	if want := strings.Join(shown, ""); out != want {
		t.Errorf("logs wrote\n%s\nwant\n%s", out, want)
	}
	if strings.Contains(out, marker) {
		t.Errorf("logs wrote the marker:\n%s", out)
	}
	if !strings.Contains(errOut, "logs: the log of the hub of key "+keyA) {
		t.Errorf("stderr = %q, want the key", errOut)
	}

	out, _, code = f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}, Raw: true})
	if code != ExitOK || out != log {
		t.Errorf("logs --raw = %d, wrote\n%s\nwant\n%s", code, out, log)
	}
}

// TestHubLineLong: a line over maxLogLine is not shown, and the next line is.
func TestHubLineLong(t *testing.T) {
	var out bytes.Buffer
	h := &hubLines{w: &out}
	long := "mcp-repo-relay: " + strings.Repeat("x", maxLogLine) + "\n"
	for _, chunk := range []string{long[:100], long[100:], "mcp-repo-relay: next\n"} {
		if _, err := h.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.end(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "mcp-repo-relay: next\n" {
		t.Errorf("wrote %d bytes, want only the next line", out.Len())
	}
}

// TestLogsChoice: the hub whose log is shown (Y7): the key of the current
// definition when its directory has hub.log; otherwise the one of the
// records that started last; the other keys are named on stderr.
func TestLogsChoice(t *testing.T) {
	t.Run("latest record", func(t *testing.T) {
		f := newLogsFixture(t)
		f.hub(t, keyA, started.Add(time.Hour), "mcp-repo-relay: a\n")
		f.hub(t, keyB, started.Add(2*time.Hour), "mcp-repo-relay: b\n")
		f.hub(t, keyC, started, "mcp-repo-relay: c\n")
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitOK || out != "mcp-repo-relay: b\n" {
			t.Errorf("logs = %d, %q", code, out)
		}
		for _, key := range []string{keyA, keyC} {
			if !strings.Contains(errOut, "another hub of the server has key "+key) {
				t.Errorf("stderr = %q, want key %s named", errOut, key)
			}
		}
	})
	t.Run("tie", func(t *testing.T) {
		f := newLogsFixture(t)
		f.hub(t, keyB, started, "mcp-repo-relay: b\n")
		f.hub(t, keyA, started, "mcp-repo-relay: a\n")
		if out, _, _ := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}}); out != "mcp-repo-relay: a\n" {
			t.Errorf("logs = %q, want the first key", out)
		}
	})
	t.Run("current", func(t *testing.T) {
		f := newLogsFixture(t)
		key := writeConfig(t, f.root, "gh", execConfig)
		f.hub(t, keyA, started.Add(time.Hour), "mcp-repo-relay: newer record\n")
		f.hub(t, key, started, "mcp-repo-relay: current\n")
		if out, _, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}}); code != ExitOK || out != "mcp-repo-relay: current\n" {
			t.Errorf("logs = %d, %q", code, out)
		}
	})
	t.Run("current without a log", func(t *testing.T) {
		f := newLogsFixture(t)
		// The directory of the current key exists, without hub.log and
		// without a record: the records choose.
		key := writeConfig(t, f.root, "gh", execConfig)
		openDir(t, f.home, key)
		f.hub(t, keyA, started, "mcp-repo-relay: record\n")
		if out, _, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}}); code != ExitOK || out != "mcp-repo-relay: record\n" {
			t.Errorf("logs = %d, %q", code, out)
		}
	})
	t.Run("another server or root", func(t *testing.T) {
		f := newLogsFixture(t)
		d := openDir(t, f.home, keyA)
		writeMeta(t, d, newMeta(f.root, "other", "exec", 4242, upstreamNone()))
		d2 := openDir(t, f.home, keyB)
		writeMeta(t, d2, newMeta("/elsewhere", "gh", "exec", 4242, upstreamNone()))
		for _, dir := range []*state.Dir{d, d2} {
			if err := os.WriteFile(dir.LogPath(), []byte("mcp-repo-relay: x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitIncomplete || out != "" || errOut != `mcp-repo-relay: logs: no log of the server "gh" was found`+"\n" {
			t.Errorf("logs = %d, %q, stderr %q", code, out, errOut)
		}
	})
	t.Run("current directory cannot be used", func(t *testing.T) {
		f := newLogsFixture(t)
		key := writeConfig(t, f.root, "gh", execConfig)
		d := openDir(t, f.home, key)
		if err := os.Chmod(d.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		f.hub(t, keyA, started, "mcp-repo-relay: record\n")
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitIncomplete || out != "mcp-repo-relay: record\n" {
			t.Errorf("logs = %d, %q, stderr %q", code, out, errOut)
		}
		want := `mcp-repo-relay: logs: the state directory "` + d.Path + `" of the current definition cannot be used: it is not private to the user (another owner, or bits for the group or others)` + "\n"
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr = %q, want %q", errOut, want)
		}
	})
	t.Run("current key with the record of another server or root", func(t *testing.T) {
		// The directory of the current key has no hub.log, and its meta.json
		// (newer) is of another server, or of gh in another root: it is not
		// ranked with the records of gh in this root.
		for _, other := range []struct{ root, name string }{{"", "other"}, {"/elsewhere", "gh"}} {
			f := newLogsFixture(t)
			key := writeConfig(t, f.root, "gh", execConfig)
			cur := openDir(t, f.home, key)
			root := other.root
			if root == "" {
				root = f.root
			}
			m := newMeta(root, other.name, "exec", 4242, upstreamNone())
			m.Started = started.Add(time.Hour)
			writeMeta(t, cur, m)
			// The log of the other record exists only where the current
			// key does not look (hub.log of the current key would win).
			f.hub(t, keyA, started, "mcp-repo-relay: record of gh\n")
			out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
			if code != ExitOK || out != "mcp-repo-relay: record of gh\n" {
				t.Errorf("record of %q in %q: logs = %d, %q, stderr %q", other.name, root, code, out, errOut)
			}
		}
	})
	t.Run("no record and no log", func(t *testing.T) {
		// The directory of the current key has neither meta.json nor hub.log,
		// and there is no other: no log wins, and the directory is told
		// before the end.
		f := newLogsFixture(t)
		key := writeConfig(t, f.root, "gh", execConfig)
		cur := openDir(t, f.home, key)
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		want := `mcp-repo-relay: logs: the state directory of key ` + key + `: "` + cur.Path + `" (no record)` + "\n" +
			`mcp-repo-relay: logs: no log of the server "gh" was found` + "\n"
		if code != ExitIncomplete || out != "" || errOut != want {
			t.Errorf("logs = %d, %q, stderr %q; want %d, no output, stderr %q", code, out, errOut, ExitIncomplete, want)
		}
	})
	t.Run("no record and unassigned", func(t *testing.T) {
		// The directory of the current key has hub.log and no meta.json: it
		// is shown, with "(no record)". Two directories that the selection
		// cannot assign are told, and change nothing else.
		f := newLogsFixture(t)
		key := writeConfig(t, f.root, "gh", execConfig)
		cur := openDir(t, f.home, key)
		if err := os.WriteFile(cur.LogPath(), []byte("mcp-repo-relay: current\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		brokenMeta := openDir(t, f.home, keyD)
		writeRecordFile(t, brokenMeta, state.MetaName, []byte(`{"version":1,"root":"`+marker+`"}`))
		notPrivate := openDir(t, f.home, keyE)
		if err := os.Chmod(notPrivate.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitOK || out != "mcp-repo-relay: current\n" {
			t.Errorf("logs = %d, %q, stderr %q", code, out, errOut)
		}
		for _, want := range []string{
			`mcp-repo-relay: logs: the log of the hub of key ` + key + `: "` + cur.LogPath() + `" (no record)` + "\n",
			`mcp-repo-relay: logs: the meta.json of the state directory "` + brokenMeta.Path + `" (key ` + keyD + `) cannot be used: it is not a valid record of this state directory (it was left as it is); it cannot be told whose it is` + "\n",
			`mcp-repo-relay: logs: the state directory "` + notPrivate.Path + `" (key ` + keyE + `) cannot be used: it is not private to the user (another owner, or bits for the group or others); it cannot be told whose it is` + "\n",
		} {
			if !strings.Contains(errOut, want) {
				t.Errorf("stderr = %q, want %q", errOut, want)
			}
		}
		if strings.Contains(errOut, marker) {
			t.Errorf("stderr holds the content of a record: %q", errOut)
		}
	})
	t.Run("broken definition", func(t *testing.T) {
		f := newLogsFixture(t)
		writeConfig(t, f.root, "gh", "[upstream]\nkind = \"exec\"\n")
		f.hub(t, keyA, started, "mcp-repo-relay: record\n")
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitIncomplete || out != "mcp-repo-relay: record\n" || !strings.Contains(errOut, "logs: the server definition ") {
			t.Errorf("logs = %d, %q, stderr %q", code, out, errOut)
		}
	})
}

// TestLogsProblems: a hub.log that state.OpenPrivate refuses (bits for the
// group or others) ends logs with ExitIncomplete and the class of the error
// only; a root that cannot be used ends it with ExitError.
func TestLogsProblems(t *testing.T) {
	t.Run("not private", func(t *testing.T) {
		f := newLogsFixture(t)
		d := f.hub(t, keyA, started, "mcp-repo-relay: "+marker+"\n")
		if err := os.Chmod(d.LogPath(), 0o644); err != nil {
			t.Fatal(err)
		}
		_, openErr := state.OpenPrivate(d.LogPath())
		if openErr == nil {
			t.Fatal("OpenPrivate opened the log of the test")
		}
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}})
		if code != ExitIncomplete || out != "" {
			t.Errorf("logs = %d, %q", code, out)
		}
		if !strings.Contains(errOut, "logs: cannot open ") || !strings.Contains(errOut, ": it is not private to the user") || strings.Contains(errOut, openErr.Error()) {
			t.Errorf("stderr = %q", errOut)
		}
	})
	t.Run("no root", func(t *testing.T) {
		f := newLogsFixture(t)
		out, errOut, code := f.run(t, LogsRequest{Selection: Selection{Root: f.root + "/missing", Name: "gh"}})
		if code != ExitError || out != "" || !strings.HasPrefix(errOut, "mcp-repo-relay: logs: cannot use the root ") {
			t.Errorf("logs = %d, %q, stderr %q", code, out, errOut)
		}
	})
}

// lockedBuffer is a buffer that logs -f writes while the test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// followGate replaces followWait for a test: logs -f tells the test each
// time that it has read to the end of the log (atEnd), and goes on only when
// the test lets it (next). Both end with ctx.
type followGate struct {
	atEnd, next chan struct{}
}

// setFollowGate installs a gate as followWait until the test ends. Register
// it before starting Logs, so that its cleanup runs after the one that joins
// Logs.
func setFollowGate(t *testing.T) *followGate {
	t.Helper()
	g := &followGate{atEnd: make(chan struct{}), next: make(chan struct{})}
	old := followWait
	followWait = func(ctx context.Context) bool {
		select {
		case g.atEnd <- struct{}{}:
		case <-ctx.Done():
			return false
		}
		select {
		case <-g.next:
			return true
		case <-ctx.Done():
			return false
		}
	}
	t.Cleanup(func() { followWait = old })
	return g
}

// reachEnd waits until logs -f has read to the end of the log; a correct run
// is far from the deadline, which only bounds a failure.
func (g *followGate) reachEnd(t *testing.T) {
	t.Helper()
	select {
	case <-g.atEnd:
	case <-time.After(30 * time.Second):
		t.Fatal("logs -f did not come to the end of the log")
	}
}

// release lets logs -f go on from the end of the log.
func (g *followGate) release(t *testing.T) {
	t.Helper()
	select {
	case g.next <- struct{}{}:
	case <-time.After(30 * time.Second):
		t.Fatal("logs -f is not waiting at the end of the log")
	}
}

// TestLogsFollow: -f goes on from the open file, read by read: a line without
// its line break is held until a later read brings it (the two writes are
// seen apart), and the file is never opened again (a new file at the path is
// not read). logs ends with its code when ctx ends, also right after a read
// that left a line without its line break, which is not shown.
func TestLogsFollow(t *testing.T) {
	g := setFollowGate(t)
	f := newLogsFixture(t)
	d := f.hub(t, keyA, started, "mcp-repo-relay: first\n")
	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderr lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- Logs(ctx, Options{Env: f.env, Stdout: &stdout, Stderr: &stderr}, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}, Follow: true})
	}()
	// Joined before the gate is taken away, also when the test fails.
	joined := false
	t.Cleanup(func() {
		cancel()
		if !joined {
			<-done
		}
	})

	g.reachEnd(t)
	if got := stdout.String(); got != "mcp-repo-relay: first\n" {
		t.Fatalf("logs -f wrote %q at the first end", got)
	}
	w, err := os.OpenFile(d.LogPath(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	write := func(s string) {
		t.Helper()
		if _, err := w.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	// The open file moves away, and another file takes its path.
	if err := os.Rename(d.LogPath(), d.LogPath()+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.LogPath(), []byte("mcp-repo-relay: a new file at the path "+marker+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	write("upstream line " + marker + "\nmcp-repo-relay: sec")
	g.release(t)
	g.reachEnd(t)
	if got := stdout.String(); got != "mcp-repo-relay: first\n" {
		t.Fatalf("logs -f wrote %q after the first half of a line", got)
	}
	write("ond\n")
	g.release(t)
	g.reachEnd(t)
	if got := stdout.String(); got != "mcp-repo-relay: first\nmcp-repo-relay: second\n" {
		t.Fatalf("logs -f wrote %q after the second half", got)
	}

	write("mcp-repo-relay: held")
	g.release(t)
	g.reachEnd(t)
	cancel()
	code := <-done
	joined = true
	if code != ExitOK {
		t.Errorf("logs -f = %d, stderr %q", code, stderr.String())
	}
	if got := stdout.String(); got != "mcp-repo-relay: first\nmcp-repo-relay: second\n" {
		t.Errorf("logs -f wrote %q", got)
	}
}

// cancelOnWrite is a writer that ends ctx at its first write and counts what
// it was given.
type cancelOnWrite struct {
	cancel context.CancelFunc
	n      int
}

func (c *cancelOnWrite) Write(p []byte) (int, error) {
	c.cancel()
	c.n += len(p)
	return len(p), nil
}

// testLogChunk is the size of the chunks of copyLog, written out here.
const testLogChunk = 32 << 10

// TestLogsFollowCanceledWhileCopying: ctx is looked at between the chunks of
// a copy, not only at the end of the log: a log of many chunks that is
// canceled at the first write stops after that chunk (M7 of the first
// review).
func TestLogsFollowCanceledWhileCopying(t *testing.T) {
	f := newLogsFixture(t)
	line := "mcp-repo-relay: " + strings.Repeat("x", 100) + "\n"
	log := strings.Repeat(line, 4000) // about 460 KiB: many chunks
	f.hub(t, keyA, started, log)
	for _, raw := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		w := &cancelOnWrite{cancel: cancel}
		var stderr bytes.Buffer
		code := Logs(ctx, Options{Env: f.env, Stdout: w, Stderr: &stderr}, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}, Follow: true, Raw: raw})
		cancel()
		if code != ExitOK {
			t.Errorf("raw %v: logs -f = %d, stderr %q", raw, code, stderr.String())
		}
		// At most the chunk of the first write: the lines of one chunk are
		// passed on together.
		if w.n == 0 || w.n > testLogChunk {
			t.Errorf("raw %v: logs -f wrote %d of %d bytes after it was canceled at the first write, want at most one chunk (%d)", raw, w.n, len(log), testLogChunk)
		}
	}
}

// failAfterCancel is a writer that fails once ctx has ended, as the cli's
// writer of logs -f does when its stdout is not read.
type failAfterCancel struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (f *failAfterCancel) Write([]byte) (int, error) {
	f.cancel()
	return 0, f.ctx.Err()
}

// TestLogsFollowWriteEndedByCancel: with -f, a write that fails because ctx
// ended is the end of the command (0), not a failure of the output.
func TestLogsFollowWriteEndedByCancel(t *testing.T) {
	f := newLogsFixture(t)
	f.hub(t, keyA, started, "mcp-repo-relay: first\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	code := Logs(ctx, Options{Env: f.env, Stdout: &failAfterCancel{ctx: ctx, cancel: cancel}, Stderr: &stderr}, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}, Follow: true})
	if code != ExitOK || strings.Contains(stderr.String(), "failed") {
		t.Errorf("logs -f = %d, stderr %q", code, stderr.String())
	}
}
