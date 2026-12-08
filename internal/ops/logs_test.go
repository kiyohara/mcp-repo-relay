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

// hubLog returns a hub.log as a hub writes it: slog's text form (with values
// that need quoting), a line of the cli, and the output of an upstream, which
// the hub logs with msgUpstreamOutput, and bare lines that no logger wrote.
func hubLog(t *testing.T) (log string, shown []string) {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logger.Info("hub is ready", "socket", "/tmp/a b/hub.sock", "pid", 4242)
	shown = append(shown, buf.String())
	buf.Reset()

	logger.Info(msgUpstreamOutput, "stream", "stderr", "line", "token="+marker)
	logger.Info(msgUpstreamOutput, "line", `msg="hub is ready" `+marker)
	hidden := buf.String()
	buf.Reset()

	logger.Warn(msgSecretFailed, "name", "TOKEN", detailKey, "op: "+marker+" detail", "class", "exit")
	secret := buf.String()
	buf.Reset()

	logger.Info("a value with msg=upstream output inside", "k", "v")
	inside := buf.String()
	buf.Reset()

	cli := "mcp-repo-relay: hub: a line of the cli\n"
	bare := "upstream wrote this " + marker + "\n"
	broken := `time=2026 level=INFO msg="unclosed ` + marker + "\n"

	log = shown[0] + hidden + secret + inside + cli + bare + broken
	shown = append(shown, secretWithoutDetail(t, secret), inside, cli)
	return log, shown
}

// secretWithoutDetail is the line of msgSecretFailed without its detail
// field, as logs shows it.
func secretWithoutDetail(t *testing.T, line string) string {
	t.Helper()
	fields, ok := slogFields([]byte(strings.TrimSuffix(line, "\n")))
	if !ok {
		t.Fatalf("slog wrote a line that logs cannot read: %q", line)
	}
	var parts []string
	for _, f := range fields {
		if f.key != detailKey {
			parts = append(parts, string(f.raw))
		}
	}
	return strings.Join(parts, " ") + "\n"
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

// waitFor waits until b holds want; it fails the test after a long time,
// which no correct run comes near (nothing here depends on a time).
func waitFor(t *testing.T, b *lockedBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(b.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("output %q never held %q", b.String(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestLogsFollow: -f goes on from the open file; a line without its line
// break is held until it has one; logs ends with its code when ctx ends.
func TestLogsFollow(t *testing.T) {
	old := followInterval
	followInterval = 5 * time.Millisecond
	t.Cleanup(func() { followInterval = old })

	f := newLogsFixture(t)
	d := f.hub(t, keyA, started, "mcp-repo-relay: first\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- Logs(ctx, Options{Env: f.env, Stdout: &stdout, Stderr: &stderr}, LogsRequest{Selection: Selection{Root: f.root, Name: "gh"}, Follow: true})
	}()
	waitFor(t, &stdout, "mcp-repo-relay: first\n")

	w, err := os.OpenFile(d.LogPath(), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	write := func(s string) {
		if _, err := w.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	write("upstream line " + marker + "\nmcp-repo-relay: sec")
	write("ond\n")
	waitFor(t, &stdout, "mcp-repo-relay: second\n")
	write("mcp-repo-relay: held")
	cancel()
	if code := <-done; code != ExitOK {
		t.Errorf("logs -f = %d, stderr %q", code, stderr.String())
	}
	if got := stdout.String(); got != "mcp-repo-relay: first\nmcp-repo-relay: second\n" {
		t.Errorf("logs -f wrote %q", got)
	}
}
