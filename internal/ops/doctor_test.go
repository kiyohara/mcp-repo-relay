package ops

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakegit"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// doctorFixture is a repo root (found by the fake git), a state home, and
// the fake docker; env has both fakes first in PATH (checked).
type doctorFixture struct {
	root, home string
	git        *fakegit.Fake
	docker     *fakedocker.Fake
	env        []string
}

func newDoctorFixture(t *testing.T) *doctorFixture {
	t.Helper()
	f := &doctorFixture{root: repoRoot(t), home: stateHome(t), git: fakegit.New(t), docker: fakedocker.New(t)}
	f.git.SetToplevel(f.root)
	f.env = f.docker.Env(f.git.Env(baseEnv(f.home)))
	f.git.RequireFirstInPath(t, pathOf(f.env))
	f.docker.RequireFirstInPath(t, pathOf(f.env))
	setOwnerSupport(t, nil)
	setPIDs(t, nil)
	return f
}

func (f *doctorFixture) run(t *testing.T, name string) (string, string, int) {
	t.Helper()
	var o output
	code := Doctor(context.Background(), o.options(f.env, f.root), DoctorRequest{Name: name})
	return o.stdout.String(), o.stderr.String(), code
}

// setOwnerSupport makes the self-test of the owner check give err.
func setOwnerSupport(t *testing.T, err error) {
	t.Helper()
	old := ownerSupport
	ownerSupport = func() error { return err }
	t.Cleanup(func() { ownerSupport = old })
}

// startContainer starts a container of the fake docker with the labels of a
// hub (server and key), and waits until docker ps can show it. Nobody waits
// for the `docker run` CLI until the end of the test, when it is killed and
// only then reaped (its pid stays its own until then: the signal cannot reach
// another process); the fake removes the container.
func startContainer(t *testing.T, f *fakedocker.Fake, name, server, key string) {
	t.Helper()
	cmd := exec.Command(f.Path(), "run", "--rm", "--pull=never", "--name", name,
		// The labels of a hub (D50), written out here.
		"--label", "mcp-repo-relay.server="+server, "--label", "mcp-repo-relay.key="+key,
		"-p", "127.0.0.1::8082", "ghcr.io/example/fake-mcp-server:test", "http")
	cmd.Env = f.Env([]string{"PATH=/usr/bin:/bin"})
	var stderr syncBuffer
	cmd.Stderr = &stderr
	// The reap must not hang on a child of the fake that keeps stderr open.
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		raceexit.RequireNoReport(t, "stderr of docker run", stderr.String())
	})
	deadline := time.Now().Add(30 * time.Second)
	for {
		for _, c := range f.Containers() {
			if c.Name == name {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the container %s did not appear", name)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// withOnlyPath returns env with its PATH replaced by dirs: a PATH that holds
// no directory of the system, for the checks of what is not found.
func withOnlyPath(env []string, dirs ...string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PATH=") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+strings.Join(dirs, ":"))
}

// lines returns the lines of out that contain part.
func lines(out, part string) []string {
	var found []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, part) {
			found = append(found, l)
		}
	}
	return found
}

// requireLine fails unless a line of out starts with result and contains
// every part.
func requireLine(t *testing.T, out, result string, parts ...string) {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(l, result+" ") {
			continue
		}
		all := true
		for _, p := range parts {
			all = all && strings.Contains(l, p)
		}
		if all {
			return
		}
	}
	t.Errorf("no %q line with %q in:\n%s", result, parts, out)
}

// noRemoval fails when doctor ran a command of the fake that removes, stops
// or kills, or wrote one (§11.3).
func noRemoval(t *testing.T, out string, f *fakedocker.Fake) {
	t.Helper()
	if strings.Contains(out, "rm -f") {
		t.Errorf("doctor wrote a removal command:\n%s", out)
	}
	for _, c := range f.Calls() {
		if len(c) > 0 && (c[0] == "rm" || c[0] == "stop" || c[0] == "kill") {
			t.Errorf("doctor ran docker %q", c)
		}
	}
}

// TestDoctorContainers: the containers of a key are asked once, with docker
// ps -a and the filter of the key (§5.4), and told apart: the recorded
// container that docker shows, a recorded one that it does not show, and one
// of the key that no record holds. One of another key is not asked for.
func TestDoctorContainers(t *testing.T) {
	f := newDoctorFixture(t)
	key := writeConfig(t, f.root, "gh", dockerConfig)
	d := openDir(t, f.home, key)
	seen, unseen, other := "mcp-repo-relay-gh-0000000a", "mcp-repo-relay-gh-0000000b", "mcp-repo-relay-gh-0000000c"
	carryOver(t, d, newMeta(f.root, "gh", "docker", 4100, dockerRunning(7100, seen)))
	carryOver(t, d, newMeta(f.root, "gh", "docker", 4200, dockerRunning(7200, unseen)))
	startContainer(t, f.docker, seen, "gh", key)
	startContainer(t, f.docker, other, "gh", key)
	startContainer(t, f.docker, "mcp-repo-relay-gh-0000000d", "gh", keyA)
	before := snapshot(t, f.home)
	callsBefore := len(f.docker.Calls())

	out, errOut, code := f.run(t, "")
	requireSameTree(t, before, snapshot(t, f.home))
	if code != ExitOK || errOut != "" {
		t.Fatalf("doctor = %d, stderr %q:\n%s", code, errOut, out)
	}
	requireLine(t, out, "warn", `(from leftovers)`, `"`+seen+`"`, "it is the recorded container, on the current Docker", `see the README (section "Security")`)
	requireLine(t, out, "warn", `(from leftovers)`, `"`+unseen+`"`, "the current Docker daemon does not show the container")
	requireLine(t, out, "warn", `the container "`+other+`" is not in the records`)
	if got := lines(out, "mcp-repo-relay-gh-0000000d"); len(got) != 0 {
		t.Errorf("a container of another key is told: %q", got)
	}
	// The pointer to the README is on the line of the recorded container
	// that docker shows, and on no other.
	if got := lines(out, "see the README"); len(got) != 1 || !strings.Contains(got[0], `"`+seen+`"`) {
		t.Errorf("lines with the README = %q, want the one of %s", got, seen)
	}
	noRemoval(t, out, f.docker)

	var ps [][]string
	for _, c := range f.docker.Calls()[callsBefore:] {
		if c[0] == "ps" {
			ps = append(ps, c)
		}
	}
	// The format is written out here, not taken from the code under test.
	want := []string{"ps", "-a", "--filter", "label=mcp-repo-relay.key=" + key, "--format", `{{.Names}}` + "\t" + `{{.Label "mcp-repo-relay.server"}}` + "\t" + `{{.Label "mcp-repo-relay.key"}}`}
	if len(ps) != 1 || strings.Join(ps[0], "\x00") != strings.Join(want, "\x00") {
		t.Errorf("docker ps calls = %q, want one %q", ps, want)
	}
}

// TestDoctorContainersUnknown: when docker ps fails, its output is cut, or a
// container shows twice, doctor cannot tell whether the recorded container
// exists, and says so (§11.3).
func TestDoctorContainersUnknown(t *testing.T) {
	for _, fail := range []fakedocker.FailKind{fakedocker.FailPsFails, fakedocker.FailPsTruncated, fakedocker.FailPsDuplicate} {
		t.Run(string(fail), func(t *testing.T) {
			f := newDoctorFixture(t)
			key := writeConfig(t, f.root, "gh", dockerConfig)
			d := openDir(t, f.home, key)
			name := "mcp-repo-relay-gh-0000000a"
			carryOver(t, d, newMeta(f.root, "gh", "docker", 4100, dockerRunning(7100, name)))
			startContainer(t, f.docker, name, "gh", key)
			f.docker.SetFail(fail)
			f.env = f.docker.Env(f.git.Env(baseEnv(f.home)))
			f.docker.RequireFirstInPath(t, pathOf(f.env))

			out, _, code := f.run(t, "")
			if code != ExitOK {
				t.Errorf("doctor = %d:\n%s", code, out)
			}
			requireLine(t, out, "warn", `"`+name+`"`, "it cannot be told whether the container exists")
			requireLine(t, out, "warn", "the containers of the key cannot be told")
			if got := lines(out, "is the recorded container"); len(got) != 0 {
				t.Errorf("the container is told as found: %q", got)
			}
			// The pointer to the README goes only with a container that
			// docker shows: never on these lines.
			if got := lines(out, "see the README"); len(got) != 0 {
				t.Errorf("lines with the README = %q, want none", got)
			}
			noRemoval(t, out, f.docker)
		})
	}
}

// decoyDocker returns a new directory with an executable docker that only
// appends its path to record and exits with 97, and record. Nothing may run
// it: a test that puts it in the PATH of the test process checks that record
// was never written.
func decoyDocker(t *testing.T) (dir, record string) {
	t.Helper()
	dir = t.TempDir()
	record = filepath.Join(t.TempDir(), "decoy-calls.log")
	if strings.ContainsAny(record, "'\n") {
		t.Fatalf("the record path %q cannot be quoted in the script", record)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$0\" >> '" + record + "'\nexit 97\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, record
}

// requireNoDecoyCalls fails when the decoy of decoyDocker ran.
func requireNoDecoyCalls(t *testing.T, record string) {
	t.Helper()
	data, err := os.ReadFile(record)
	switch {
	case err == nil:
		t.Errorf("the docker of the test process's PATH ran:\n%s", data)
	case !errors.Is(err, os.ErrNotExist):
		t.Errorf("reading the record of the decoy: %v", err)
	}
}

// TestDoctorDockerFromEnv: doctor finds docker in the PATH of the
// environment that it is given, never in the one of the test process (§11.5):
// a decoy first in the process's PATH is never run, with the fake in the
// environment or with no docker there.
func TestDoctorDockerFromEnv(t *testing.T) {
	f := newDoctorFixture(t)
	key := writeConfig(t, f.root, "gh", dockerConfig)
	d := openDir(t, f.home, key)
	carryOver(t, d, newMeta(f.root, "gh", "docker", 4100, dockerRunning(7100, "mcp-repo-relay-gh-0000000a")))
	decoy, record := decoyDocker(t)
	t.Setenv("PATH", decoy+":/usr/bin:/bin")

	out, _, _ := f.run(t, "")
	if len(f.docker.Calls()) == 0 {
		t.Errorf("the docker of the environment was not run:\n%s", out)
	}
	requireNoDecoyCalls(t, record)

	// Without docker in the environment: an error line (a server needs it),
	// and still not the one of the process. The PATH is fixed: the fake git
	// and an empty directory, so that no docker of the system is there.
	f.env = withOnlyPath(f.git.Env(baseEnv(f.home)), f.git.BinDir(), t.TempDir())
	f.git.RequireFirstInPath(t, pathOf(f.env))
	if path, found := fakedocker.Resolve(pathOf(f.env)); found {
		// doctor would run this docker: stop before it does.
		t.Fatalf("a docker is in the fixed PATH of the test: %s", path)
	}
	out, _, code := f.run(t, "")
	requireNoDecoyCalls(t, record)
	if code != ExitIncomplete {
		t.Errorf("doctor = %d, want %d", code, ExitIncomplete)
	}
	requireLine(t, out, "error", "docker: not found in PATH, and a server of kind docker needs it")
	requireLine(t, out, "warn", "the container cannot be checked: docker is not in PATH")
	requireLine(t, out, "warn", "hub of key "+key+" (server gh): the containers of the key cannot be asked for: docker is not in PATH")
}

// TestDoctorChecks: the lines of the checks 1 to 4 (§7.5), and the exit code:
// a definition that cannot be used, a reserved name, a command that is not
// found, the self-test of the owner check, and a state directory not created
// yet (doctor creates nothing).
func TestDoctorChecks(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		f := newDoctorFixture(t)
		writeConfig(t, f.root, "gh", execConfig)
		key := writeConfig(t, f.root, "dk", dockerConfig)
		writeConfig(t, f.root, "init", execConfig)
		out, errOut, code := f.run(t, "")
		if code != ExitOK || errOut != "" {
			t.Fatalf("doctor = %d, stderr %q:\n%s", code, errOut, out)
		}
		requireLine(t, out, "ok", "git: ", f.git.Path())
		requireLine(t, out, "ok", "docker: ", f.docker.Path())
		requireLine(t, out, "ok", "config gh: ")
		requireLine(t, out, "ok", "config dk: ")
		requireLine(t, out, "warn", `config: "init.toml" in `, "is not a server name")
		requireLine(t, out, "ok", "upstream gh: command ", "/sh")
		requireLine(t, out, "ok", `upstream dk: the image "ghcr.io/example/fake-mcp-server:test" is present`)
		requireLine(t, out, "ok", "state home ")
		requireLine(t, out, "ok", "state directory dk: ", key, "(not created yet)")
		requireLine(t, out, "ok", "socket dk: ", "fits")
		requireLine(t, out, "ok", "owner check: it works")
		if !strings.HasSuffix(out, "ok    owner check: it works\n") {
			t.Errorf("the owner check is not the last line:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(f.home, "mcp-repo-relay")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("doctor created the state home: %v", err)
		}
		if strings.Contains(out, "op:") {
			t.Errorf("op is looked at, though no server has an op:// secret:\n%s", out)
		}
	})
	t.Run("errors", func(t *testing.T) {
		f := newDoctorFixture(t)
		// A fixed PATH (the fakes and an empty directory): no op of the
		// system can be found.
		f.env = withOnlyPath(f.env, f.docker.BinDir(), f.git.BinDir(), t.TempDir())
		f.git.RequireFirstInPath(t, pathOf(f.env))
		f.docker.RequireFirstInPath(t, pathOf(f.env))
		setOwnerSupport(t, errors.New("unsupported "+marker))
		writeConfig(t, f.root, "bad", "[upstream]\nkind = \"exec\"\n")
		writeConfig(t, f.root, "gh", "[upstream]\nkind = \"exec\"\ncommand = \"no-such-command-of-the-test\"\nargs = [\"${port}\"]\n\n[secrets]\nTOKEN = \"op://vault/item/field\"\n\n[inject.headers]\n\"Authorization\" = \"Bearer ${secrets.TOKEN}\"\n")
		out, _, code := f.run(t, "")
		if code != ExitIncomplete {
			t.Errorf("doctor = %d, want %d", code, ExitIncomplete)
		}
		requireLine(t, out, "error", "config bad: ", "upstream.command")
		requireLine(t, out, "error", "upstream gh: upstream.command was not found in PATH, or is not an executable file")
		if strings.Contains(out, "no-such-command-of-the-test") {
			t.Errorf("doctor wrote the value of upstream.command:\n%s", out)
		}
		requireLine(t, out, "error", "op: not found in PATH, and an op:// secret needs it")
		requireLine(t, out, "error", "owner check: it does not work here")
		if strings.Contains(out, marker) {
			t.Errorf("doctor wrote the text of an error:\n%s", out)
		}
	})
	t.Run("one server", func(t *testing.T) {
		f := newDoctorFixture(t)
		writeConfig(t, f.root, "gh", execConfig)
		writeConfig(t, f.root, "bad", "[upstream]\n")
		out, _, code := f.run(t, "gh")
		if code != ExitOK || strings.Contains(out, "config bad") {
			t.Errorf("doctor gh = %d:\n%s", code, out)
		}
	})
	t.Run("escapes", func(t *testing.T) {
		f := newDoctorFixture(t)
		writeConfig(t, f.root, "gh", execConfig)
		name := "x\x1b[31m\n.toml"
		if err := os.WriteFile(filepath.Join(f.root, ".config", "mcp-repo-relay", name), []byte(execConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		out, _, _ := f.run(t, "")
		if strings.ContainsAny(out, "\x1b\r") {
			t.Errorf("doctor wrote a control character:\n%q", out)
		}
		requireLine(t, out, "warn", `config: "x\x1b[31m\n.toml" in `)
	})
	t.Run("no definition", func(t *testing.T) {
		f := newDoctorFixture(t)
		out, _, code := f.run(t, "")
		if code != ExitOK {
			t.Errorf("doctor = %d", code)
		}
		requireLine(t, out, "warn", "config: no server definition in ")
		if strings.Contains(out, "owner check") {
			t.Errorf("the owner check ran without an exec server:\n%s", out)
		}
	})
	t.Run("no repo", func(t *testing.T) {
		f := newDoctorFixture(t)
		f.git.SetExit(128, "")
		f.env = f.docker.Env(f.git.Env(baseEnv(f.home)))
		f.git.RequireFirstInPath(t, pathOf(f.env))
		out, errOut, code := f.run(t, "")
		if code != ExitError || out != "" || errOut != "mcp-repo-relay: doctor: the repository root could not be found with git rev-parse --show-toplevel; run inside a git repository\n" {
			t.Errorf("doctor = %d, %q, stderr %q", code, out, errOut)
		}

		// No git in PATH (an empty folder only).
		f.env = withOnlyPath(f.env, t.TempDir())
		out, errOut, code = f.run(t, "")
		if code != ExitError || out != "" || errOut != "mcp-repo-relay: doctor: git is not in PATH; install git or fix PATH\n" {
			t.Errorf("doctor without git = %d, %q, stderr %q", code, out, errOut)
		}
	})
}

// TestDoctorRecords: the records of check 5 are told as ps tells them; the
// lines say what is wrong, with the classes only, and doctor changes nothing.
func TestDoctorRecords(t *testing.T) {
	f := newDoctorFixture(t)
	key := writeConfig(t, f.root, "gh", execConfig)
	setPIDs(t, map[int]pidState{5000: pidExists})
	d := openDir(t, f.home, key)
	writeMeta(t, d, newMeta(f.root, "gh", "exec", 4242, execRunning(5000)))
	writeRecordFile(t, d, "leftovers.rejected", []byte(marker))
	if err := os.WriteFile(d.LogPath(), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A record of the repo whose definition is gone: selected by its record.
	old := openDir(t, f.home, keyA)
	writeMeta(t, old, newMeta(f.root, "gone", "exec", 4300, execPending()))
	writeDroppedOnly(t, old, 3)
	// A record of another repo: not selected.
	elsewhere := openDir(t, f.home, keyB)
	writeMeta(t, elsewhere, newMeta("/elsewhere", "gh", "exec", 4400, execRunning(5100)))
	before := snapshot(t, f.home)

	out, _, code := f.run(t, "")
	requireSameTree(t, before, snapshot(t, f.home))
	if code != ExitOK {
		t.Errorf("doctor = %d:\n%s", code, out)
	}
	who := "hub of key " + key + " (server gh)"
	requireLine(t, out, "ok", who+": left")
	requireLine(t, out, "warn", who+": may be left (from meta.json)", "upstream pid 5000 exists", "ps -p 5000 -o lstart=,comm=")
	requireLine(t, out, "warn", who+": ", `leftovers.rejected" exists`)
	requireLine(t, out, "ok", who+": hub.log is 1B")
	requireLine(t, out, "warn", "hub of key "+keyA+" (server gone): may be left (from meta.json)", "an upstream whose pid is unknown may be running")
	requireLine(t, out, "warn", "hub of key "+keyA+" (server gone): leftovers: 3 older entries were dropped (at most 8 are kept)")
	if got := lines(out, keyB); len(got) != 0 {
		t.Errorf("a hub of another repo is told: %q", got)
	}
	if strings.Contains(out, marker) {
		t.Errorf("doctor wrote the content of a .rejected file:\n%s", out)
	}
	noRemoval(t, out, f.docker)
	if calls := f.docker.Calls(); len(calls) != 0 {
		t.Errorf("docker was asked without a docker record or server: %q", calls)
	}
}
