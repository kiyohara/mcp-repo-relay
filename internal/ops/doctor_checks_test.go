package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// setEnv gives f the environment base, with both fakes first in PATH
// (checked).
func (f *doctorFixture) setEnv(t *testing.T, base []string) {
	t.Helper()
	f.env = f.docker.Env(f.git.Env(base))
	f.git.RequireFirstInPath(t, pathOf(f.env))
	f.docker.RequireFirstInPath(t, pathOf(f.env))
}

// longHome returns a state home of the test in which hub.sock does not fit.
func longHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), strings.Repeat("h", 100))
	if n := len(filepath.Join(home, "mcp-repo-relay", keyA, "hub.sock")); n <= hub.SocketPathLimit() {
		t.Fatalf("hub.sock fits (%d bytes): the test needs a longer home", n)
	}
	return home
}

// shortTemp returns a new short directory for TMPDIR, removed at the end of
// the test: the fallback socket below it must fit (it is not resolved: on a
// Mac, /private would take 8 more bytes).
func shortTemp(t *testing.T) string {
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

// TestDoctorFallbackSocket: when hub.sock does not fit, doctor checks the
// fallback socket that a relay would choose (D72, D75), without creating it,
// for every selected state directory (the one of a record whose definition
// is gone included); a fallback that cannot be used is an error line.
func TestDoctorFallbackSocket(t *testing.T) {
	t.Run("usable", func(t *testing.T) {
		f := newDoctorFixture(t)
		f.home = longHome(t)
		tmp := shortTemp(t)
		f.setEnv(t, append(baseEnv(f.home), "TMPDIR="+tmp))
		writeConfig(t, f.root, "gh", execConfig)
		old := openDir(t, f.home, keyA)
		writeMeta(t, old, newMeta(f.root, "gone", "exec", 4300, upstreamNone()))
		beforeTmp := snapshot(t, tmp)
		beforeHome := snapshot(t, f.home)

		out, errOut, code := f.run(t, "")
		requireSameTree(t, beforeTmp, snapshot(t, tmp))
		requireSameTree(t, beforeHome, snapshot(t, f.home))
		if code != ExitOK || errOut != "" {
			t.Fatalf("doctor = %d, stderr %q:\n%s", code, errOut, out)
		}
		base := filepath.Join(tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
		for _, name := range []string{"gh", "gone"} {
			requireLine(t, out, "ok", "socket "+name+": ", "is over the limit of", `; the fallback "`+base+"/")
		}
		requireLine(t, out, "ok", "state directory gone: ", keyA)
	})
	t.Run("not private", func(t *testing.T) {
		f := newDoctorFixture(t)
		f.home = longHome(t)
		tmp := shortTemp(t)
		f.setEnv(t, append(baseEnv(f.home), "TMPDIR="+tmp))
		writeConfig(t, f.root, "gh", execConfig)
		if err := os.Mkdir(filepath.Join(tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid())), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid())), 0o755); err != nil {
			t.Fatal(err)
		}
		out, _, code := f.run(t, "")
		if code != ExitIncomplete {
			t.Errorf("doctor = %d, want %d:\n%s", code, ExitIncomplete, out)
		}
		requireLine(t, out, "error", "socket gh: ", "and the fallback", "cannot be used: it is not private to the user")
	})
	t.Run("too long", func(t *testing.T) {
		f := newDoctorFixture(t)
		f.home = longHome(t)
		tmp := filepath.Join(shortTemp(t), strings.Repeat("t", 100))
		f.setEnv(t, append(baseEnv(f.home), "TMPDIR="+tmp))
		writeConfig(t, f.root, "gh", execConfig)
		out, _, code := f.run(t, "")
		if code != ExitIncomplete {
			t.Errorf("doctor = %d, want %d:\n%s", code, ExitIncomplete, out)
		}
		requireLine(t, out, "error", "socket gh: ", "and so is the fallback", "use a shorter XDG_STATE_HOME or TMPDIR")
	})
	t.Run("state directory cannot be used", func(t *testing.T) {
		// The error of the directory stays, and the fallback is still checked
		// by its path: a hub of the key would need it too.
		f := newDoctorFixture(t)
		f.home = longHome(t)
		tmp := shortTemp(t)
		f.setEnv(t, append(baseEnv(f.home), "TMPDIR="+tmp))
		key := writeConfig(t, f.root, "gh", execConfig)
		dir := openDir(t, f.home, key)
		if err := os.Chmod(dir.Path, 0o755); err != nil {
			t.Fatal(err)
		}
		out, _, code := f.run(t, "")
		if code != ExitIncomplete {
			t.Errorf("doctor = %d, want %d:\n%s", code, ExitIncomplete, out)
		}
		requireLine(t, out, "error", "state directory gh: ", key, "it is not private to the user")
		base := filepath.Join(tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
		requireLine(t, out, "ok", "socket gh: ", "is over the limit of", `; the fallback "`+base+"/")
		if strings.Contains(out, "socket-path") {
			t.Errorf("doctor looked at the recorded socket of a directory that cannot be used:\n%s", out)
		}
	})
}

// TestDoctorStateHomeFirst: a state home that cannot be used ends doctor
// with ExitError before any check, with nothing on stdout and no docker run.
func TestDoctorStateHomeFirst(t *testing.T) {
	t.Run("not private", func(t *testing.T) {
		f := newDoctorFixture(t)
		writeConfig(t, f.root, "dk", dockerConfig)
		if err := os.MkdirAll(filepath.Join(f.home, "mcp-repo-relay"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(f.home, "mcp-repo-relay"), 0o777); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := f.run(t, "")
		if code != ExitError || out != "" || !strings.HasPrefix(errOut, "mcp-repo-relay: doctor: cannot use the state home ") {
			t.Errorf("doctor = %d, %q, stderr %q", code, out, errOut)
		}
		if calls := f.docker.Calls(); len(calls) != 0 {
			t.Errorf("docker ran: %q", calls)
		}
	})
	t.Run("no home", func(t *testing.T) {
		f := newDoctorFixture(t)
		f.setEnv(t, []string{"PATH=/usr/bin:/bin"})
		writeConfig(t, f.root, "dk", dockerConfig)
		out, errOut, code := f.run(t, "")
		if code != ExitError || out != "" || errOut != "mcp-repo-relay: doctor: cannot place the state home: neither XDG_STATE_HOME nor HOME is an absolute path\n" {
			t.Errorf("doctor = %d, %q, stderr %q", code, out, errOut)
		}
		if calls := f.docker.Calls(); len(calls) != 0 {
			t.Errorf("docker ran: %q", calls)
		}
	})
}

// TestDoctorDockerKeys: the containers of a key are asked for when its
// current definition or a record is of kind docker, also when the state
// directory does not exist and when the record has no container.
func TestDoctorDockerKeys(t *testing.T) {
	f := newDoctorFixture(t)
	key := writeConfig(t, f.root, "dk", dockerConfig)
	old := openDir(t, f.home, keyA)
	writeMeta(t, old, newMeta(f.root, "olddk", "docker", 4100, upstreamNone()))
	startContainer(t, f.docker, "mcp-repo-relay-dk-0000000a", "dk", key)
	startContainer(t, f.docker, "mcp-repo-relay-olddk-0000000b", "olddk", keyA)
	callsBefore := len(f.docker.Calls())

	out, _, code := f.run(t, "")
	if code != ExitOK {
		t.Errorf("doctor = %d:\n%s", code, out)
	}
	requireLine(t, out, "warn", "hub of key "+key+" (server dk): ", `the container "mcp-repo-relay-dk-0000000a" is not in the records`)
	requireLine(t, out, "warn", "hub of key "+keyA+" (server olddk): ", `the container "mcp-repo-relay-olddk-0000000b" is not in the records`)
	format := `{{.Names}}` + "\t" + `{{.Label "mcp-repo-relay.server"}}` + "\t" + `{{.Label "mcp-repo-relay.key"}}`
	var ps []string
	for _, c := range f.docker.Calls()[callsBefore:] {
		if c[0] == "ps" {
			ps = append(ps, strings.Join(c, " "))
		}
	}
	want := []string{
		"ps -a --filter label=mcp-repo-relay.key=" + keyA + " --format " + format,
		"ps -a --filter label=mcp-repo-relay.key=" + key + " --format " + format,
	}
	if keyA > key {
		want[0], want[1] = want[1], want[0]
	}
	if strings.Join(ps, "\n") != strings.Join(want, "\n") {
		t.Errorf("docker ps calls =\n%s\nwant\n%s", strings.Join(ps, "\n"), strings.Join(want, "\n"))
	}
	noRemoval(t, out, f.docker)
}

// TestDoctorConfigEntries: an entry <name>.toml that is there but cannot be
// read (a symbolic link to nothing, a folder) is an error line, not "no
// definition"; the lines of a definition that cannot be parsed hold its path
// once (it is shown apart).
func TestDoctorConfigEntries(t *testing.T) {
	f := newDoctorFixture(t)
	dir := filepath.Join(f.root, ".config", "mcp-repo-relay")
	writeConfig(t, f.root, "syn", "[upstream\nkind = \"exec\"\n")
	if err := os.Symlink(filepath.Join(f.root, "nothing-here"), filepath.Join(dir, "gh.toml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dk.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, code := f.run(t, "")
	if code != ExitIncomplete {
		t.Errorf("doctor = %d, want %d:\n%s", code, ExitIncomplete, out)
	}
	requireLine(t, out, "error", "config gh: ", `"cannot read the server definition: it is there, but what it points to does not exist"`)
	requireLine(t, out, "error", "config dk: ", `"cannot read the server definition: `)
	syn := lines(out, "config syn: ")
	if len(syn) == 0 {
		t.Fatalf("no line of syn:\n%s", out)
	}
	path := filepath.Join(dir, "syn.toml")
	for _, l := range syn {
		if !strings.HasPrefix(l, "error config syn: ") || strings.Count(l, path) != 1 {
			t.Errorf("line %q, want an error with the path once", l)
		}
	}

	// With the name: the same.
	out, _, code = f.run(t, "gh")
	if code != ExitIncomplete {
		t.Errorf("doctor gh = %d, want %d:\n%s", code, ExitIncomplete, out)
	}
	requireLine(t, out, "error", "config gh: ", "it is there, but what it points to does not exist")
}

// TestProblemLines: the lines of a *config.Error are built from its fields.
func TestProblemLines(t *testing.T) {
	ce := &config.Error{Source: "/r\n/x.toml", Problems: []config.Problem{
		{Key: "upstream.image", Message: "is required"},
		{Line: 3, Message: "the TOML is not valid"},
		{Message: "the TOML is not valid"},
	}}
	want := []string{"upstream.image: is required", "line 3: the TOML is not valid", "the TOML is not valid"}
	if got := problemLines(ce); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("problemLines = %q, want %q", got, want)
	}
	if got := problemLines(&config.Error{Source: "/x.toml"}); len(got) != 1 || got[0] != "the server definition is not valid" {
		t.Errorf("problemLines of no problem = %q", got)
	}
}

// TestDoctorSelectionNotes: a selected state directory without meta.json says
// so, and one whose meta.json cannot be used and that no current definition
// selects is told with its key and path.
func TestDoctorSelectionNotes(t *testing.T) {
	f := newDoctorFixture(t)
	key := writeConfig(t, f.root, "gh", execConfig)
	openDir(t, f.home, key)
	broken := openDir(t, f.home, keyB)
	writeRecordFile(t, broken, state.MetaName, []byte(marker))
	out, _, code := f.run(t, "")
	if code != ExitOK {
		t.Errorf("doctor = %d:\n%s", code, out)
	}
	requireLine(t, out, "ok", "state directory gh: ", key, "(no record)")
	requireLine(t, out, "warn", "the meta.json of the state directory", keyB, "it cannot be told whose it is")
	if strings.Contains(out, marker) {
		t.Errorf("doctor wrote the content of a record:\n%s", out)
	}
}

// TestDoctorOutputFails: doctor ends with ExitIncomplete when its output
// cannot be written.
func TestDoctorOutputFails(t *testing.T) {
	f := newDoctorFixture(t)
	var o output
	opts := o.options(f.env, f.root)
	opts.Stdout = failingWriter{}
	if code := Doctor(context.Background(), opts, DoctorRequest{}); code != ExitIncomplete {
		t.Errorf("doctor = %d, want %d", code, ExitIncomplete)
	}
}
