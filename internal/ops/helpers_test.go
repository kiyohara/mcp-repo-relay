package ops

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// Keys of state directories in the tests: 16 lowercase hexadecimal digits, as
// state.Key gives them.
const (
	keyA = "aaaaaaaaaaaaaaaa"
	keyB = "bbbbbbbbbbbbbbbb"
	keyC = "cccccccccccccccc"
	keyD = "dddddddddddddddd"
	keyE = "eeeeeeeeeeeeeeee"
	keyF = "ffffffffffffffff"
	key0 = "0000000000000000"
	key1 = "1111111111111111"
)

// marker is a value that a test puts where no output may show it: in a
// record that cannot be used, in a .rejected file, in the output of an
// upstream.
const marker = "MARKER-must-not-show-7f3a"

// started is the start time of the hubs of the records of the tests.
var started = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// stateHome returns a state home of the test, short enough that
// <home>/mcp-repo-relay/<key>/hub.sock fits into a socket address (CLAUDE.md:
// a short directory of os.MkdirTemp only when t.TempDir() is too long; on a
// Mac, $TMPDIR alone takes about 48 bytes of the 103, so that directory is
// the state home itself).
func stateHome(t *testing.T) string {
	t.Helper()
	sock := func(home string) string { return filepath.Join(home, "mcp-repo-relay", keyA, "hub.sock") }
	home := filepath.Join(t.TempDir(), "h")
	if len(sock(home)) > hub.SocketPathLimit() {
		short, err := os.MkdirTemp("", "o")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(short) })
		home = short
	}
	if n := len(sock(home)); n > hub.SocketPathLimit() {
		t.Fatalf("the socket path of the state home of the test is %d bytes, over the limit of %d", n, hub.SocketPathLimit())
	}
	return home
}

// baseEnv is the environment of a command of the tests: a PATH without the
// real op, docker and git of a developer's Mac is not enough on its own (they
// may be in /usr/bin), so the tests that run something by name put a fake
// first and check it.
func baseEnv(home string) []string {
	return []string{"PATH=/usr/bin:/bin", "XDG_STATE_HOME=" + home}
}

// pathOf returns the PATH of env.
func pathOf(env []string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			return v
		}
	}
	return ""
}

// openDir creates the state directory of key below home.
func openDir(t *testing.T, home, key string) *state.Dir {
	t.Helper()
	d, err := state.Open(home, key)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// newMeta returns a valid meta.json of a hub of root and name.
func newMeta(root, name, kind string, hubPID int, u state.MetaUpstream) *state.Meta {
	return &state.Meta{Version: 1, Root: root, Name: name, Kind: kind, HubPID: hubPID, Started: started, Upstream: u}
}

func execRunning(pid int) state.MetaUpstream {
	return state.MetaUpstream{State: state.UpstreamRunning, PID: pid}
}

func execPending() state.MetaUpstream {
	return state.MetaUpstream{State: state.UpstreamPending}
}

func dockerRunning(cliPID int, container string) state.MetaUpstream {
	return state.MetaUpstream{State: state.UpstreamRunning, PID: cliPID, Container: container}
}

func upstreamNone() state.MetaUpstream {
	return state.MetaUpstream{State: state.UpstreamNone}
}

// writeMeta writes m as meta.json of d.
func writeMeta(t *testing.T, d *state.Dir, m *state.Meta) {
	t.Helper()
	if err := d.WriteMeta(m); err != nil {
		t.Fatal(err)
	}
}

// carryOver adds m to leftovers of d, as a hub does with the record of an
// earlier hub.
func carryOver(t *testing.T, d *state.Dir, m *state.Meta) {
	t.Helper()
	m.Key = d.Key
	if err := d.CarryOver(m); err != nil {
		t.Fatal(err)
	}
}

// writeRecordFile writes data as the file name of d, with the mode of a
// record (0600).
func writeRecordFile(t *testing.T, d *state.Dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.Path, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeDroppedOnly writes a leftovers of d with no entry and a dropped count
// of n, in the form that the hub writes.
func writeDroppedOnly(t *testing.T, d *state.Dir, n int) {
	t.Helper()
	data, err := json.MarshalIndent(state.Leftovers{Version: 1, Key: d.Key, Entries: []state.Leftover{}, Dropped: n}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeRecordFile(t, d, state.LeftoversName, append(data, '\n'))
	if l, err := d.ReadLeftovers(); err != nil || l == nil || l.Dropped != n {
		t.Fatalf("the leftovers of the test are not valid: %v", err)
	}
}

// holdLock takes the lock of d, as a hub does, until the test ends or the
// returned function is called.
func holdLock(t *testing.T, d *state.Dir) func() {
	t.Helper()
	l, ok, err := d.TryLock()
	if err != nil || !ok {
		t.Fatalf("TryLock = %v, %v", ok, err)
	}
	done := false
	release := func() {
		if !done {
			done = true
			_ = l.Close()
		}
	}
	t.Cleanup(release)
	return release
}

// serveHealth answers the health of the hub of d on its socket (hub.sock)
// with code and h, until the test ends.
func serveHealth(t *testing.T, d *state.Dir, code int, h hub.Health) {
	t.Helper()
	path := filepath.Join(d.Path, "hub.sock")
	if len(path) > hub.SocketPathLimit() {
		t.Fatalf("the socket path of the test is too long: %d bytes", len(path))
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(hub.HealthPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write(body)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		<-done
	})
}

// serveRaw answers every connection to the socket of d (hub.sock) with
// answer, written as it is, and closes it, until the test ends: the raw
// bytes let a test send what a hub never would (a broken HTTP answer, a body
// of another form). An empty answer closes the connection without a byte.
func serveRaw(t *testing.T, d *state.Dir, answer string) {
	t.Helper()
	serveRawHeld(t, d, answer, false)
}

// serveRawHeld is serveRaw; with hold, each connection is kept open after the
// answer until the test ends (an answer that stops in the middle, rather than
// one that is cut by the end of the connection).
func serveRawHeld(t *testing.T, d *state.Dir, answer string, hold bool) {
	t.Helper()
	path := filepath.Join(d.Path, "hub.sock")
	if len(path) > hub.SocketPathLimit() {
		t.Fatalf("the socket path of the test is too long: %d bytes", len(path))
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ended := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { _ = c.Close() }()
				// The request has no body: it ends with an empty line.
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil || line == "\r\n" {
						break
					}
				}
				_, _ = io.WriteString(c, answer)
				if hold {
					<-ended
				}
			}()
		}
	}()
	t.Cleanup(func() {
		close(ended)
		_ = ln.Close()
		wg.Wait()
	})
}

// httpAnswer is a whole HTTP answer with code and body.
func httpAnswer(code int, body string) string {
	return fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", code, http.StatusText(code), len(body), body)
}

// health returns a health answer of a hub of key.
func health(status, name string, pid int, key, kind string, lastRequest *string) hub.Health {
	h := hub.Health{Status: status, Name: name, Version: "test", PID: pid, Upstream: hub.HealthUpstream{Kind: kind}, Key: key}
	if lastRequest != nil {
		h.Activity = &hub.HealthActivity{LastRequest: *lastRequest}
	}
	return h
}

func ptr[T any](v T) *T { return &v }

// setPIDs makes the look at a pid (signal 0) answer from pids, and pidGone
// for any other pid: the tests never look at a real process, not even one
// that they reaped.
func setPIDs(t *testing.T, pids map[int]pidState) {
	t.Helper()
	old := lookPIDFunc
	lookPIDFunc = func(pid int) pidState {
		if s, ok := pids[pid]; ok {
			return s
		}
		return pidGone
	}
	t.Cleanup(func() { lookPIDFunc = old })
}

// setBeforeSecondProbe sets the hook of readView for the test.
func setBeforeSecondProbe(t *testing.T, f func(d *state.Dir)) {
	t.Helper()
	beforeSecondProbe = f
	t.Cleanup(func() { beforeSecondProbe = nil })
}

// repoRoot returns a new folder of the test, resolved as --root resolves it.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := state.ResolveRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// writeConfig writes the definition of name in root and returns its key.
func writeConfig(t *testing.T, root, name, content string) string {
	t.Helper()
	path := state.ConfigPath(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return state.Key(root, name, []byte(content))
}

// The definitions of the tests.
const (
	execConfig = `[upstream]
kind = "exec"
command = "sh"
args = ["--port", "${port}"]
`
	dockerConfig = `[upstream]
kind = "docker"
image = "ghcr.io/example/fake-mcp-server:test"
args = ["http"]
port = 8082
`
)

// output runs a command with out and err as its writers.
type output struct {
	stdout, stderr bytes.Buffer
}

func (o *output) options(env []string, dir string) Options {
	return Options{Env: env, Dir: dir, Stdout: &o.stdout, Stderr: &o.stderr}
}

// runPS runs PS with env.
func runPS(t *testing.T, env []string) (string, string, int) {
	t.Helper()
	var o output
	code := PS(context.Background(), o.options(env, ""))
	return o.stdout.String(), o.stderr.String(), code
}

// psTable is the output of ps, read: the rows by key, and the notes under
// each.
type psTable struct {
	header string
	rows   map[string][]string
	notes  map[string][]string
	order  []string
}

// testPSHeader are the columns of ps (§7.2), written out here rather than
// taken from the code under test.
var testPSHeader = []string{"KEY", "REPO", "SERVER", "STATE", "STARTED", "LAST REQUEST", "UPSTREAM", "LOG"}

// parsePS reads the output of ps. The columns are cut at the places of the
// header's names: the cells hold no line break, and each is padded to the
// width of its column.
func parsePS(t *testing.T, out string) psTable {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "KEY") {
		t.Fatalf("ps printed no header:\n%s", out)
	}
	header := lines[0]
	starts := make([]int, len(testPSHeader))
	for i, name := range testPSHeader {
		starts[i] = strings.Index(header, name)
		if starts[i] < 0 || (i > 0 && starts[i] <= starts[i-1]) {
			t.Fatalf("the header %q does not have the columns in order", header)
		}
	}
	// The whole line: the names at their places, and only spaces between.
	var rebuilt strings.Builder
	for i, name := range testPSHeader {
		for rebuilt.Len() < starts[i] {
			rebuilt.WriteByte(' ')
		}
		rebuilt.WriteString(name)
	}
	if starts[0] != 0 || rebuilt.String() != header {
		t.Fatalf("the header %q is not the names of the columns, padded", header)
	}
	table := psTable{header: header, rows: map[string][]string{}, notes: map[string][]string{}}
	current := ""
	for _, line := range lines[1:] {
		if note, ok := strings.CutPrefix(line, "  "); ok {
			if current == "" {
				t.Fatalf("a note comes before any row: %q", line)
			}
			table.notes[current] = append(table.notes[current], note)
			continue
		}
		cells := make([]string, len(starts))
		for i, s := range starts {
			end := len(line)
			if i+1 < len(starts) {
				end = min(starts[i+1], len(line))
			}
			if s > len(line) {
				t.Fatalf("the row %q is shorter than the header", line)
			}
			cells[i] = strings.TrimRight(line[s:end], " ")
		}
		current = cells[0]
		table.rows[current] = cells
		table.order = append(table.order, current)
	}
	return table
}

// row returns the cells of key, and fails when there is no such row.
func (p psTable) row(t *testing.T, key string) []string {
	t.Helper()
	r, ok := p.rows[key]
	if !ok {
		t.Fatalf("no row of key %s; rows: %v", key, p.order)
	}
	return r
}

// noteWith returns the first note of key that contains part, or "".
func (p psTable) noteWith(key, part string) string {
	for _, n := range p.notes[key] {
		if strings.Contains(n, part) {
			return n
		}
	}
	return ""
}

// treeSnapshot is what a tree holds: per path, the type, mode, size and
// modification time, and the content of the regular files.
type treeSnapshot map[string]string

// snapshot reads the tree below dir (a missing dir is an empty snapshot). It
// changes nothing but access times.
func snapshot(t *testing.T, dir string) treeSnapshot {
	t.Helper()
	s := treeSnapshot{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == dir {
			return filepath.SkipAll
		}
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		v := fmt.Sprintf("%v %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			v += " " + hex.EncodeToString(sum[:])
		}
		s[path] = v
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// requireSameTree fails when after differs from before.
func requireSameTree(t *testing.T, before, after treeSnapshot) {
	t.Helper()
	for path, v := range before {
		if w, ok := after[path]; !ok {
			t.Errorf("%s is gone", path)
		} else if w != v {
			t.Errorf("%s changed: %s, then %s", path, v, w)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Errorf("%s was created", path)
		}
	}
}
