package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/ops"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// TestParseOps: the command lines of the operation commands (§3.5): the
// server name first, the flags of each command, and the mistakes, which end
// with ExitError and the usage, and never quote a flag's value.
func TestParseOps(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args    []string
		want    opsRequest
		code    int
		ok      bool
		problem string // in stderr when not ok and code is ExitError
	}{
		{args: []string{"ps"}, want: opsRequest{command: "ps"}, ok: true},
		{args: []string{"ps", "gh"}, code: ExitError, problem: "ps: unexpected arguments"},
		{args: []string{"ps", "--root", "/r"}, code: ExitError, problem: "ps: the flags are not valid"},
		{args: []string{"ps", "--help"}, code: ExitOK},
		{args: []string{"ps", "-help"}, code: ExitOK},
		// ps takes no name: the flags end at "gh" (package flag).
		{args: []string{"ps", "gh", "--help"}, code: ExitError, problem: "ps: unexpected arguments"},

		{args: []string{"stop"}, want: opsRequest{command: "stop"}, ok: true},
		{args: []string{"stop", "gh"}, want: opsRequest{command: "stop", sel: ops.Selection{Name: "gh"}}, ok: true},
		{args: []string{"stop", "gh", "--root", "/r"}, want: opsRequest{command: "stop", sel: ops.Selection{Name: "gh", Root: "/r"}}, ok: true},
		{args: []string{"stop", "--all"}, want: opsRequest{command: "stop", sel: ops.Selection{All: true}}, ok: true},
		{args: []string{"stop", "gh", "--all"}, code: ExitError, problem: "stop: --all goes with neither a server name nor --root"},
		{args: []string{"stop", "--root", "/r", "--all"}, code: ExitError, problem: "stop: --all goes with neither a server name nor --root"},
		{args: []string{"stop", "--root", ""}, code: ExitError, problem: "stop: --root must not be empty"},
		{args: []string{"stop", "gh", "lin"}, code: ExitError, problem: "stop: unexpected arguments"},
		{args: []string{"stop", "init"}, code: ExitError, problem: `stop: "init" is a reserved name`},
		{args: []string{"stop", "-x"}, code: ExitError, problem: "stop: the flags are not valid"},
		{args: []string{"stop", "--help"}, code: ExitOK},
		{args: []string{"stop", "bad name", "-h"}, code: ExitOK},
		{args: []string{"stop", "gh", "--all", "--help"}, code: ExitOK},
		// A help-like word taken as the value of --root is a value.
		{args: []string{"stop", "--root", "--help"}, want: opsRequest{command: "stop", sel: ops.Selection{Root: "--help"}}, ok: true},
		{args: []string{"stop", "bad name", "lin"}, code: ExitError, problem: "stop: unexpected arguments"},

		{args: []string{"logs", "gh"}, want: opsRequest{command: "logs", sel: ops.Selection{Name: "gh"}}, ok: true},
		{args: []string{"logs", "gh", "-f", "--raw", "--root", "/r"}, want: opsRequest{command: "logs", sel: ops.Selection{Name: "gh", Root: "/r"}, follow: true, raw: true}, ok: true},
		{args: []string{"logs"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "-f"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "--help"}, code: ExitOK},
		{args: []string{"logs", "-f", "--help"}, code: ExitOK},
		{args: []string{"logs", "bad name", "--help"}, code: ExitOK},
		// --root takes "--help" as its value: no usage, and the name is
		// still needed (the empty name would select every server).
		{args: []string{"logs", "--root", "--help"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "--root", "-h", "-f"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "--raw"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "gh", "--all"}, code: ExitError, problem: "logs: the flags are not valid"},
		{args: []string{"logs", "bad name"}, code: ExitError, problem: `logs: "bad name" is not a valid server name`},

		{args: []string{"doctor"}, want: opsRequest{command: "doctor"}, ok: true},
		{args: []string{"doctor", "gh"}, want: opsRequest{command: "doctor", sel: ops.Selection{Name: "gh"}}, ok: true},
		{args: []string{"doctor", "--root", "/r"}, code: ExitError, problem: "doctor: the flags are not valid"},
		{args: []string{"doctor", "-h"}, code: ExitOK},
		{args: []string{"doctor", "bad name", "--help"}, code: ExitOK},
		{args: []string{"doctor", "bad name"}, code: ExitError, problem: `doctor: "bad name" is not a valid server name`},
		{args: []string{"doctor", "gh", "lin"}, code: ExitError, problem: "doctor: unexpected arguments"},

		// A name that is given is checked, also when it is empty: "" must
		// not widen the selection as a name that is left out does.
		{args: []string{"stop"}, want: opsRequest{command: "stop"}, ok: true},
		{args: []string{"stop", ""}, code: ExitError, problem: `stop: "" is not a valid server name`},
		{args: []string{"stop", "--all"}, want: opsRequest{command: "stop", sel: ops.Selection{All: true}}, ok: true},
		{args: []string{"stop", "", "--all"}, code: ExitError, problem: `stop: "" is not a valid server name`},
		{args: []string{"doctor"}, want: opsRequest{command: "doctor"}, ok: true},
		{args: []string{"doctor", ""}, code: ExitError, problem: `doctor: "" is not a valid server name`},
		{args: []string{"logs", "-f"}, code: ExitError, problem: "logs: a server name is needed"},
		{args: []string{"logs", "", "-f"}, code: ExitError, problem: `logs: "" is not a valid server name`},
		{args: []string{"ps", ""}, code: ExitError, problem: "ps: unexpected arguments"},
		// --help still shows the usage, whatever the name.
		{args: []string{"stop", "", "--help"}, code: ExitOK},
	} {
		var stderr bytes.Buffer
		got, code, ok := parseOps(tt.args, &stderr)
		if ok != tt.ok || code != tt.code || got != tt.want {
			t.Errorf("parseOps(%q) = %+v, %d, %v; want %+v, %d, %v (stderr %q)", tt.args, got, code, ok, tt.want, tt.code, tt.ok, stderr.String())
			continue
		}
		switch {
		case ok:
			if stderr.Len() != 0 {
				t.Errorf("parseOps(%q) wrote %q", tt.args, stderr.String())
			}
		case code == ExitOK:
			if !strings.HasPrefix(stderr.String(), "Usage:\n  mcp-repo-relay "+tt.args[0]) {
				t.Errorf("parseOps(%q) wrote %q, want the usage", tt.args, stderr.String())
			}
		default:
			// A mistake in the name is told on one line, as in relay mode;
			// the other mistakes come with the usage.
			nameMistake := strings.Contains(tt.problem, `" is `)
			if !strings.HasPrefix(stderr.String(), "mcp-repo-relay: "+tt.problem) || strings.Contains(stderr.String(), "Usage:") == nameMistake {
				t.Errorf("parseOps(%q) wrote %q, want %q and the usage", tt.args, stderr.String(), tt.problem)
			}
			if nameMistake && strings.Count(stderr.String(), "\n") != 1 {
				t.Errorf("parseOps(%q) wrote %q, want one line", tt.args, stderr.String())
			}
		}
	}

	// The value of a flag that is not valid is not repeated.
	var stderr bytes.Buffer
	if _, _, ok := parseOps([]string{"logs", "gh", "--secret=github_pat_dummy_flag"}, &stderr); ok || strings.Contains(stderr.String(), "github_pat_dummy") {
		t.Errorf("parseOps wrote %q", stderr.String())
	}
}

// stuckWriter is a stdout that nobody reads: a write blocks until the test
// lets it go, and then is kept.
type stuckWriter struct {
	entered chan struct{} // gets a value when a write has begun
	release chan struct{} // closed to let the writes go
	mu      sync.Mutex
	got     []byte
}

func (s *stuckWriter) Write(p []byte) (int, error) {
	s.entered <- struct{}{}
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, p...)
	return len(p), nil
}

// TestCancelWriter: the stdout of logs -f returns from a write that is not
// taken when ctx ends (M7 of the first review), and fails every write after.
func TestCancelWriter(t *testing.T) {
	t.Parallel()
	s := &stuckWriter{entered: make(chan struct{}, 1), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &cancelWriter{ctx: ctx, w: s}
	results := make(chan error, 1)
	buf := []byte("mcp-repo-relay: line\n")
	go func() {
		_, err := w.Write(buf)
		results <- err
	}()
	select {
	case <-s.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the write did not reach the writer")
	}
	cancel()
	select {
	case err := <-results:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Write = %v, want context.Canceled", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Write did not return when ctx ended")
	}
	// The caller may reuse its buffer: the write that goes on has a copy.
	copy(buf, "xxxxxxxxxxxxxxxxxxxxx")
	if n, err := w.Write([]byte("later\n")); n != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("Write after the end = %d, %v", n, err)
	}
	// The write that went on ends once the writer takes it.
	close(s.release)
	deadline := time.Now().Add(30 * time.Second)
	for {
		s.mu.Lock()
		got := string(s.got)
		s.mu.Unlock()
		if got == "mcp-repo-relay: line\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the writer got %q", got)
		}
		time.Sleep(time.Millisecond)
	}

	// Before the end of ctx, a write is passed on and its result returned.
	var b bytes.Buffer
	w = &cancelWriter{ctx: context.Background(), w: &b}
	if n, err := w.Write([]byte("ok\n")); n != 3 || err != nil || b.String() != "ok\n" {
		t.Errorf("Write = %d, %v; wrote %q", n, err, b.String())
	}
}

// opsProc is an operation command run as main runs it (the cli-test-hub or
// cli-test-completing role). Nobody waits for it until wait (or the end of
// the test): a test may signal it before that, and the signal reaches this
// process (as startUnreaped and reapKilled of the hub tests).
type opsProc struct {
	cmd            *exec.Cmd
	stdout, stderr syncBuffer
	reapOnce       sync.Once
	// reaping is set before the one Wait starts: from then on the pid may be
	// reaped at any moment, and no signal is sent to it.
	reaping atomic.Bool
	done    chan struct{} // closed once the process has been reaped
}

// startOps starts the test binary with args (a role and its arguments) in dir
// with env. A process that nobody has started to reap when the test ends is
// killed, and only then reaped; one that is being reaped already (wait ran out
// of time) gets no signal, and is waited for a while. Its stderr is checked
// for race reports.
func startOps(t *testing.T, env []string, dir string, args ...string) *opsProc {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &opsProc{cmd: exec.Command(exe, args...), done: make(chan struct{})}
	p.cmd.Env, p.cmd.Dir = env, dir
	p.cmd.Stdout, p.cmd.Stderr = &p.stdout, &p.stderr
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The cleanup runs after the test: nothing else calls reap now.
		if !p.reaping.Load() {
			// Nobody has started to reap it: the pid is still this
			// process's (a zombie at worst), so the signal cannot reach
			// another one.
			_ = p.cmd.Process.Kill()
		}
		p.reap()
		select {
		case <-p.done:
		case <-time.After(60 * time.Second):
			t.Errorf("the operation command did not end; it is left running")
			return
		}
		raceexit.RequireNoReport(t, "stderr of the operation command", p.stderr.String())
	})
	return p
}

// reap starts the one Wait of p.
func (p *opsProc) reap() {
	p.reapOnce.Do(func() {
		p.reaping.Store(true)
		go func() {
			_ = p.cmd.Wait()
			close(p.done)
		}()
	})
}

// wait reaps p and returns its exit code.
func (p *opsProc) wait(t *testing.T) int {
	t.Helper()
	p.reap()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(60 * time.Second):
		t.Fatalf("the operation command did not end; stderr %q", p.stderr.String())
		return 0
	}
}

// opsHome returns a state home of the test (not created).
func opsHome(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "state")
}

// TestOpsCommands: ps and stop run as main runs them, with the environment of
// the process: ps reads the state home of XDG_STATE_HOME and runs no git;
// stop selects its targets (none here: no definition and no record) and
// says so, with 0.
func TestOpsCommands(t *testing.T) {
	t.Parallel()
	home := opsHome(t)
	g := fakegit.New(t)
	env := g.Env([]string{"PATH=/usr/bin:/bin", "XDG_STATE_HOME=" + home})
	g.RequireFirstInPath(t, pathOf(env))

	p := startOps(t, env, t.TempDir(), hubRoleArg, "ps")
	if code := p.wait(t); code != ExitOK {
		t.Errorf("ps = %d, stderr %q", code, p.stderr.String())
	}
	if out := p.stdout.String(); !strings.HasPrefix(out, "KEY ") || strings.Count(out, "\n") != 1 {
		t.Errorf("ps wrote %q, want the header only", out)
	}
	if calls := g.Calls(); len(calls) != 0 {
		t.Errorf("ps ran git: %v", calls)
	}

	root := t.TempDir()
	p = startOps(t, env, t.TempDir(), hubRoleArg, "stop", "gh", "--root", root)
	if code := p.wait(t); code != ExitOK || p.stderr.String() != "mcp-repo-relay: stop: no state directory of the selection was found; no hub runs for it\n" {
		t.Errorf("stop = %d, stderr %q", code, p.stderr.String())
	}
	if calls := g.Calls(); len(calls) != 0 {
		t.Errorf("stop --root ran git: %v", calls)
	}

	p = startOps(t, env, t.TempDir(), hubRoleArg, "stop", "gh", "--root", filepath.Join(root, "missing"))
	if code := p.wait(t); code != ExitError || !strings.HasPrefix(p.stderr.String(), "mcp-repo-relay: stop: cannot use the root ") {
		t.Errorf("stop with a missing root = %d, stderr %q", code, p.stderr.String())
	}
}

// TestOpsCompletesPath: the operation commands complete the PATH of the
// process with completeDirs (§7.1, §11.5): doctor finds git only in the added
// directory, and runs that one.
func TestOpsCompletesPath(t *testing.T) {
	t.Parallel()
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := fakegit.New(t)
	g.SetToplevel(root)
	dirs := []string{linkDir(t, map[string]string{"git": g.Path()})}
	empty := t.TempDir()
	env := withPath(g.Env([]string{"XDG_STATE_HOME=" + opsHome(t)}), empty)
	link := filepath.Join(dirs[0], "git")
	requireLinkFirst(t, fakegit.Resolve, env, dirs, link, g.Path())

	p := startOps(t, env, root, completingRoleArg, strings.Join(dirs, ":"), hubRoleArg, "doctor")
	code := p.wait(t)
	out := p.stdout.String()
	if code != ExitOK {
		t.Errorf("doctor = %d, stderr %q:\n%s", code, p.stderr.String(), out)
	}
	if !strings.Contains(out, "ok    git: \""+link+"\"\n") {
		t.Errorf("doctor did not find git in the added directory:\n%s", out)
	}
	if len(g.Calls()) != 1 {
		t.Errorf("git calls = %v, want one", g.Calls())
	}
}

// opsDockerOpConfig is a definition of kind docker with an op:// secret:
// doctor looks up op for it (never runs it), and runs no owner check.
const opsDockerOpConfig = `[upstream]
kind = "docker"
image = "ghcr.io/example/fake-mcp-server:test"
args = ["http"]
port = 8082

[secrets]
TOKEN = "op://vault/item/field"

[inject.headers]
"Authorization" = "Bearer ${secrets.TOKEN}"
`

// writeOpsConfig writes the definition gh in root.
func writeOpsConfig(t *testing.T, root, content string) {
	t.Helper()
	path := state.ConfigPath(root, "gh")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestOpsCompletesPathCases: doctor completes a PATH that has neither git
// nor op (an empty directory, no PATH at all, an empty PATH; §11.5 (2)): it
// finds both in the added directory, runs git once, and only looks op up. A
// duplicated "PATH=" cannot reach a child through os/exec, which keeps the
// last one only: TestOpsDuplicatedPath has it, in this process.
func TestOpsCompletesPathCases(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		paths func(t *testing.T) []string
	}{
		{"empty directory", func(t *testing.T) []string { return []string{t.TempDir()} }},
		{"no PATH", func(*testing.T) []string { return nil }},
		{"empty PATH", func(*testing.T) []string { return []string{""} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, err := state.ResolveRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			writeOpsConfig(t, root, opsDockerOpConfig)
			g := fakegit.New(t)
			g.SetToplevel(root)
			op := opmock.New(t)
			added := linkDir(t, map[string]string{"git": g.Path(), "op": op.Path()})
			dirs := []string{added}
			env := withPath(op.Env(g.Env([]string{"XDG_STATE_HOME=" + opsHome(t)})), tt.paths(t)...)
			requireLinkFirst(t, fakegit.Resolve, env, dirs, filepath.Join(added, "git"), g.Path())
			requireLinkFirst(t, opmock.Resolve, env, dirs, filepath.Join(added, "op"), op.Path())
			// No docker at all on the completed PATH: doctor must not find
			// one (it would run docker image inspect).
			if found, ok := fakedocker.Resolve(completedPath(env, dirs)); ok {
				t.Fatalf("a docker is on the completed PATH: %s", found)
			}

			p := startOps(t, env, root, completingRoleArg, strings.Join(dirs, ":"), hubRoleArg, "doctor")
			// The definition needs docker, which is not there: an error line.
			if code := p.wait(t); code != ops.ExitIncomplete {
				t.Errorf("doctor = %d, want %d; stderr %q", code, ops.ExitIncomplete, p.stderr.String())
			}
			out := p.stdout.String()
			for _, want := range []string{
				"ok    git: \"" + filepath.Join(added, "git") + "\"\n",
				"ok    op: \"" + filepath.Join(added, "op") + "\"\n",
				"error docker: not found in PATH, and a server of kind docker needs it\n",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("doctor did not write %q:\n%s", want, out)
				}
			}
			if n := len(g.Calls()); n != 1 {
				t.Errorf("git was run %d times, want 1", n)
			}
			if calls := op.Calls(); len(calls) != 0 {
				t.Errorf("op was run: %q", calls)
			}
		})
	}
}

// TestOpsDuplicatedPath: an environment with two "PATH=" entries goes through
// the steps of runOps (procenv.CompletePath with the added directories, then
// procenv.CleanPath) into Options.Env, and doctor runs with it in this
// process: one PATH is left, the last one completed; the doubles of that one
// are found and run, and the decoys of the first one never run.
func TestOpsDuplicatedPath(t *testing.T) {
	t.Parallel()
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeOpsConfig(t, root, opsDockerOpConfig)
	g := fakegit.New(t)
	g.SetToplevel(root)
	op := opmock.New(t)
	docker := fakedocker.New(t)
	decoys, record := decoyDir(t)
	added := t.TempDir()
	dirs := []string{added}
	env := withPath(docker.Env(op.Env(g.Env([]string{"XDG_STATE_HOME=" + opsHome(t), "TMPDIR=" + opsShortTemp(t)}))),
		decoys, g.BinDir()+":"+op.BinDir()+":"+docker.BinDir())

	// The steps of runOps, on env instead of os.Environ().
	clean, _ := procenv.CleanPath(procenv.CompletePath(env, dirs))
	var paths []string
	for _, kv := range clean {
		if strings.HasPrefix(kv, "PATH=") {
			paths = append(paths, kv)
		}
	}
	want := "PATH=" + g.BinDir() + ":" + op.BinDir() + ":" + docker.BinDir() + ":" + added
	if len(paths) != 1 || paths[0] != want {
		t.Fatalf("PATH entries after the steps = %q, want one %q", paths, want)
	}
	g.RequireFirstInPath(t, pathOf(clean))
	op.RequireFirstInPath(t, pathOf(clean))
	docker.RequireFirstInPath(t, pathOf(clean))

	var stdout, stderr bytes.Buffer
	code := ops.Doctor(context.Background(), ops.Options{Env: clean, Dir: root, Stdout: &stdout, Stderr: &stderr}, ops.DoctorRequest{})
	out := stdout.String()
	if code != opsDoubleDoctorCode {
		t.Errorf("doctor = %d, want %d; stderr %q:\n%s", code, opsDoubleDoctorCode, stderr.String(), out)
	}
	requireDoublesFound(t, out, g, op, docker)
	requireNoDecoyCalls(t, record)
}

// opsShortTemp returns a new short directory for TMPDIR, removed at the end
// of the test. On a Mac, hub.sock below t.TempDir() does not fit, and doctor
// checks the fallback below TMPDIR (it creates nothing there): with this, the
// check does not depend on what the system's temporary directory holds.
func opsShortTemp(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "f")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()), "0123456789abcdef.sock")
	if len(sock) > hub.SocketPathLimit() {
		t.Fatalf("the fallback socket below %q would be %d bytes, over the limit", dir, len(sock))
	}
	return dir
}

// opsDoubleDoctorCode is the code of doctor for opsDockerOpConfig when git,
// op and the fake docker are found: the fake has the image, and no state
// directory exists yet.
const opsDoubleDoctorCode = ExitOK

// requireDoublesFound checks the lines of doctor that name the doubles first
// in PATH, and what each was asked: git once, op never, docker the image of
// the definition and nothing that removes.
func requireDoublesFound(t *testing.T, out string, g *fakegit.Fake, op *opmock.Mock, docker *fakedocker.Fake) {
	t.Helper()
	for _, want := range []string{
		"ok    git: \"" + g.Path() + "\"\n",
		"ok    op: \"" + op.Path() + "\"\n",
		"ok    docker: \"" + docker.Path() + "\"\n",
		"ok    upstream gh: the image \"ghcr.io/example/fake-mcp-server:test\" is present\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor did not write %q:\n%s", want, out)
		}
	}
	if n := len(g.Calls()); n != 1 {
		t.Errorf("git was run %d times, want 1", n)
	}
	if calls := op.Calls(); len(calls) != 0 {
		t.Errorf("op was run: %q", calls)
	}
	calls := docker.Calls()
	inspected := false
	for _, c := range calls {
		switch {
		case len(c) >= 2 && c[0] == "image" && c[1] == "inspect":
			inspected = true
		case len(c) > 0 && (c[0] == "rm" || c[0] == "stop" || c[0] == "kill" || c[0] == "run"):
			t.Errorf("doctor ran docker %q", c)
		}
	}
	if !inspected {
		t.Errorf("docker calls = %q, want docker image inspect", calls)
	}
}

// TestOpsCompletesPathAtTheEnd: the added directory comes after what PATH
// has (§11.5 (1)): the doubles first in PATH (git, op, docker) are the ones
// that doctor finds and runs; the decoys of the added directory never run.
func TestOpsCompletesPathAtTheEnd(t *testing.T) {
	t.Parallel()
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeOpsConfig(t, root, opsDockerOpConfig)
	g := fakegit.New(t)
	g.SetToplevel(root)
	op := opmock.New(t)
	docker := fakedocker.New(t)
	decoys, record := decoyDir(t)
	dirs := []string{decoys}
	env := withPath(docker.Env(op.Env(g.Env([]string{"XDG_STATE_HOME=" + opsHome(t), "TMPDIR=" + opsShortTemp(t)}))), g.BinDir()+":"+op.BinDir()+":"+docker.BinDir())
	path := completedPath(env, dirs)
	if !strings.HasSuffix(path, ":"+decoys) {
		t.Fatalf("the completed PATH %q does not end with the added directory", path)
	}
	g.RequireFirstInPath(t, path)
	op.RequireFirstInPath(t, path)
	docker.RequireFirstInPath(t, path)

	p := startOps(t, env, root, completingRoleArg, strings.Join(dirs, ":"), hubRoleArg, "doctor")
	code := p.wait(t)
	out := p.stdout.String()
	if code != opsDoubleDoctorCode {
		t.Errorf("doctor = %d, want %d; stderr %q:\n%s", code, opsDoubleDoctorCode, p.stderr.String(), out)
	}
	requireDoublesFound(t, out, g, op, docker)
	requireNoDecoyCalls(t, record)
}

// TestLogsCompletesPath: logs without --root finds git in the added
// directory (§11.5 (2)), and runs it once.
func TestLogsCompletesPath(t *testing.T) {
	t.Parallel()
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := fakegit.New(t)
	g.SetToplevel(root)
	added := linkDir(t, map[string]string{"git": g.Path()})
	dirs := []string{added}
	env := withPath(g.Env([]string{"XDG_STATE_HOME=" + opsHome(t)}), t.TempDir())
	requireLinkFirst(t, fakegit.Resolve, env, dirs, filepath.Join(added, "git"), g.Path())

	p := startOps(t, env, root, completingRoleArg, strings.Join(dirs, ":"), hubRoleArg, "logs", "gh")
	code := p.wait(t)
	// No hub of gh ran: no log (ExitIncomplete), but the root was found.
	if code != ops.ExitIncomplete || strings.Contains(p.stderr.String(), "git is not in PATH") {
		t.Errorf("logs = %d, stderr %q", code, p.stderr.String())
	}
	if n := len(g.Calls()); n != 1 {
		t.Errorf("git was run %d times, want 1", n)
	}
}

// TestLogsFollowSignal: logs -f ends on SIGTERM with the code of logs (0),
// after it has shown the log.
func TestLogsFollowSignal(t *testing.T) {
	t.Parallel()
	home := opsHome(t)
	root, err := state.ResolveRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, err := state.Open(home, "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.WriteMeta(&state.Meta{Version: 1, Root: root, Name: "gh", Kind: "exec", HubPID: 4242, Started: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Upstream: state.MetaUpstream{State: state.UpstreamNone}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.LogPath(), []byte("mcp-repo-relay: hub: first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin:/bin", "XDG_STATE_HOME=" + home}
	p := startOps(t, env, t.TempDir(), hubRoleArg, "logs", "gh", "--root", root, "-f")
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(p.stdout.String(), "first\n") {
		if time.Now().After(deadline) {
			t.Fatalf("logs -f showed nothing; stderr %q", p.stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The process has not been waited for: its pid is still its own.
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := p.wait(t); code != ExitOK {
		t.Errorf("logs -f = %d after SIGTERM, stderr %q", code, p.stderr.String())
	}
}
