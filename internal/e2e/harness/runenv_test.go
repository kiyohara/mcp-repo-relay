package harness

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

func TestRelayEnv(t *testing.T) {
	if got := RelayPath("/opt/homebrew/bin/op", "/usr/local/bin/docker"); got != "/opt/homebrew/bin:/usr/local/bin:"+systemPath {
		t.Errorf("RelayPath = %q", got)
	}
	if got := RelayPath("/opt/homebrew/bin/op", "/opt/homebrew/bin/docker"); got != "/opt/homebrew/bin:"+systemPath {
		t.Errorf("RelayPath (one folder) = %q", got)
	}
	env := RelayEnv("/p", "/h", "/t", "/s")
	want := []string{"PATH=/p", "HOME=/h", "TMPDIR=/t", "XDG_STATE_HOME=/s"}
	if !slices.Equal(env, want) {
		t.Errorf("RelayEnv = %v, want %v", env, want)
	}
	for _, kv := range RelayEnv("/p", "/h", "", "") {
		if strings.HasPrefix(kv, "DOCKER_") || strings.HasPrefix(kv, "TMPDIR=") || strings.HasPrefix(kv, "MCP_RELAY_E2E") {
			t.Errorf("RelayEnv has %q", kv)
		}
	}
	if ResolvedLine("op", "/x/op") != ResolvedPrefix+"op /x/op" {
		t.Error("ResolvedLine")
	}
}

func TestVersions(t *testing.T) {
	if got := RelayVersion("mcp-repo-relay v0.1.0\n"); got != "v0.1.0" {
		t.Errorf("RelayVersion = %q", got)
	}
	for _, out := range []string{"", "other v1", "mcp-repo-relay a b", "mcp-repo-relay v1\nmore"} {
		if got := RelayVersion(out); got != "" {
			t.Errorf("RelayVersion(%q) = %q, want none", out, got)
		}
	}
	if got := VersionLine(" 28.5.1\n"); got != "28.5.1" {
		t.Errorf("VersionLine = %q", got)
	}
	if got := VersionLine("2.30.0\nwarning"); got != "" {
		t.Errorf("VersionLine of two lines = %q", got)
	}
}

func TestPresetImage(t *testing.T) {
	tmpl, ok := preset.Example("github")
	if !ok {
		t.Fatal("no github preset")
	}
	image, digest, err := PresetImage(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(image, "ghcr.io/github/github-mcp-server@sha256:") || !strings.HasSuffix(image, digest) || len(digest) != len("sha256:")+64 {
		t.Errorf("PresetImage = %q, %q", image, digest)
	}
	unpinned := strings.Replace(string(tmpl), "@"+digest, ":latest", 1)
	if _, _, err := PresetImage([]byte(unpinned)); err == nil {
		t.Error("an image without a digest was taken")
	}
}

func TestHubView(t *testing.T) {
	start := time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC)
	ok := HubView{Key: "k", HubPID: 10, Started: start, HealthPID: 10, HealthKey: "k", StateDirs: 1}
	if p := ok.Problem(); p != "" {
		t.Errorf("Problem = %q", p)
	}
	for _, tt := range []struct {
		mod  func(*HubView)
		want string
	}{
		{func(v *HubView) { v.HubPID = 0 }, "no-hub-pid"},
		{func(v *HubView) { v.StateDirs = 2 }, "state-dirs"},
		{func(v *HubView) { v.HealthKey = "x" }, "health-key"},
		{func(v *HubView) { v.HealthPID = 11 }, "health-pid"},
	} {
		v := ok
		tt.mod(&v)
		if p := v.Problem(); p != tt.want {
			t.Errorf("Problem = %q, want %q", p, tt.want)
		}
	}
	other := ok
	other.Started = start.Add(time.Second)
	if !SameHub(ok, ok) || SameHub(ok, other) || SameHub(HubView{}, HubView{}) {
		t.Error("SameHub")
	}
}

func TestCleanupChecks(t *testing.T) {
	all := CleanupChecks{RelaysEnded: true, StopOK: true, LockReleased: true, HubsGone: true, NoContainer: true}
	removed := all
	removed.Removed = true
	if removed.Class(false) != e2e.CleanupDone || all.Class(true) != e2e.CleanupKept || all.Class(false) != e2e.CleanupNotConfirmed {
		t.Error("Class of passed checks")
	}
	bad := removed
	bad.NoContainer = false
	if bad.Confirmed() || bad.Class(false) != e2e.CleanupNotConfirmed || !slices.Equal(bad.Failed(), []string{"no-container"}) {
		t.Errorf("a failed check: %v", bad.Failed())
	}
}

func TestContainerIDs(t *testing.T) {
	ids, ok := ContainerIDs("0123456789ab\nabcdefabcdef\n")
	if !ok || len(ids) != 2 {
		t.Errorf("ContainerIDs = %v, %t", ids, ok)
	}
	if ids, ok := ContainerIDs("\n"); !ok || len(ids) != 0 {
		t.Errorf("ContainerIDs(empty) = %v, %t", ids, ok)
	}
	if _, ok := ContainerIDs("Cannot connect to the Docker daemon"); ok {
		t.Error("an error text was taken as ids")
	}
	if !ValidContainerName("mcp-repo-relay-github-0a1b2c3d") || ValidContainerName("other") || ValidContainerName("mcp-repo-relay-github-0a1b2c3d$") {
		t.Error("ValidContainerName")
	}
}

// TestKillTarget: the container of --kill-upstream is chosen only from one
// line with a whole id, the exact name and the key label (G-1).
func TestKillTarget(t *testing.T) {
	const name, key = "mcp-repo-relay-github-0a1b2c3d", "k0123"
	id := strings.Repeat("ab", 32)
	args := KillTargetArgs(key, name)
	if !slices.Contains(args, "--no-trunc") || !slices.Contains(args, "label="+KeyLabel+"="+key) || !slices.Contains(args, "name=^"+name+"$") || args[0] != "ps" {
		t.Errorf("KillTargetArgs = %q", args)
	}
	if got, ok := KillTarget(id+"\t"+name+"\t"+key+"\n", name, key); !ok || got != id {
		t.Errorf("KillTarget = %q, %t", got, ok)
	}
	for _, out := range []string{
		"",
		"\n",
		id + "\t" + name + "\t" + key + "\n" + id + "\t" + name + "\t" + key + "\n",
		id[:12] + "\t" + name + "\t" + key + "\n",
		strings.ToUpper(id) + "\t" + name + "\t" + key + "\n",
		id + "\t" + name + ",other\t" + key + "\n",
		id + "\t" + name + "\tother-key\n",
		id + "\t" + name + "\n",
		"Cannot connect to the Docker daemon\n",
	} {
		if got, ok := KillTarget(out, name, key); ok {
			t.Errorf("KillTarget(%q) = %q, want nothing chosen", out, got)
		}
	}
}

// TestHubsGone: the hubs are gone only when every pid that the run saw is
// gone, or when no hub was started at all; with no pid and a state directory,
// nothing shows it (G-2).
func TestHubsGone(t *testing.T) {
	gone := func(pid int) bool { return pid != 7 }
	for _, tt := range []struct {
		pids       map[int]bool
		noStateDir bool
		want       bool
	}{
		{map[int]bool{5: true}, false, true},
		{map[int]bool{5: true, 7: true}, false, false},
		{nil, true, true},
		{nil, false, false},
		{map[int]bool{7: true}, true, false},
	} {
		if got := HubsGone(tt.pids, tt.noStateDir, gone); got != tt.want {
			t.Errorf("HubsGone(%v, %t) = %t, want %t", tt.pids, tt.noStateDir, got, tt.want)
		}
	}
}

// TestCommandLeft: the line of a command that was left names the program and
// its first argument only (no id, no path).
func TestCommandLeft(t *testing.T) {
	const rest = " did not end within 1m0s. It was not stopped: it may still be running, and may still take effect later"
	if got := CommandLeft("/some/where/docker", []string{"kill", "0123456789ab"}, time.Minute); got != "docker kill"+rest {
		t.Errorf("CommandLeft = %q", got)
	}
	if got := CommandLeft("/some/where/docker", nil, time.Minute); got != "docker"+rest {
		t.Errorf("CommandLeft without arguments = %q", got)
	}
}

func TestParseCount(t *testing.T) {
	for in, want := range map[string]int{"1\n": 1, "0": 0, "\t2\n": 2, "": -1, "two": -1, "-3": -1} {
		if got := ParseCount(in); got != want {
			t.Errorf("ParseCount(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestRunLock(t *testing.T) {
	dir := t.TempDir()
	release, err := RunLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RunLock(dir); !errors.Is(err, errRunLock) {
		t.Errorf("second RunLock = %v, want errRunLock", err)
	}
	release()
	release2, err := RunLock(dir)
	if err != nil {
		t.Fatalf("RunLock after release = %v", err)
	}
	release2()

	link := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), filepath.Join(link, runLockName)); err != nil {
		t.Fatal(err)
	}
	if _, err := RunLock(link); !errors.Is(err, errRunLock) {
		t.Errorf("RunLock through a symbolic link = %v, want errRunLock", err)
	}
}

func TestProcessGone(t *testing.T) {
	if ProcessGone(os.Getpid()) {
		t.Error("this process is gone")
	}
	if !ProcessGone(0) || !ProcessGone(-1) {
		t.Error("a pid that is not positive is not gone")
	}
}

// TestSocketPathOfARun: in the temporary folder of a run in the TMPDIR of a
// Mac (/var/folders/xx/<30 characters>/T, then mrr-e2e-<10 digits>: 67
// bytes; 69 here), neither the socket of the state directory nor the
// fallback below <tmp>/t fits the limit of macOS (103 bytes); with the TMPDIR
// of the relays in ShortTempDir, the fallback fits. The folder of the run is
// made below /tmp to have the length that the test wants.
func TestSocketPathOfARun(t *testing.T) {
	const runTmpLen, darwinLimit = 69, 103
	base, err := os.MkdirTemp("/tmp", "e2e")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	if len(base)+2 > runTmpLen {
		t.Skipf("the base %q is too long for the test", base)
	}
	tmp := filepath.Join(base, strings.Repeat("x", runTmpLen-len(base)-1))
	if len(tmp) != runTmpLen {
		t.Fatalf("len(tmp) = %d", len(tmp))
	}
	for _, d := range []string{tmp, filepath.Join(tmp, "r"), filepath.Join(tmp, "s"), filepath.Join(tmp, "t")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	root, config := filepath.Join(tmp, "r"), []byte("# a definition of the test\n")
	env := RelayEnv("/usr/bin", "/home/none", filepath.Join(tmp, "t"), filepath.Join(tmp, "s"))
	if p, err := e2e.SocketPath(env, root, "github", config, darwinLimit); err == nil {
		t.Errorf("SocketPath below <tmp>/t = %q; want an error (the case of ShortTempDir)", p)
	}

	short, err := ShortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	if info, err := os.Stat(short); err != nil || info.Mode().Perm() != 0o700 || !strings.HasPrefix(filepath.Base(short), TempPrefix) {
		t.Fatalf("ShortTempDir = %q, %v", short, err)
	}
	env = RelayEnv("/usr/bin", "/home/none", short, filepath.Join(tmp, "s"))
	p, err := e2e.SocketPath(env, root, "github", config, darwinLimit)
	if err != nil {
		t.Fatalf("SocketPath with ShortTempDir = %v", err)
	}
	if len(p) > darwinLimit || !strings.HasPrefix(p, short+"/") {
		t.Errorf("SocketPath = %q (%d bytes), want the fallback below %q within %d", p, len(p), short, darwinLimit)
	}
}

// The folders of the test doubles of this repository that run as op and
// docker, relative to the root of the working tree (package e2e keeps the
// same paths, and its tests check them against opmock and fakedocker).
const (
	opMockDir     = "internal/testutil/opmock/testdata/bin"
	fakeDockerDir = "internal/testutil/fakedocker/testdata/bin"
)

// sameFile reports whether a and b name the same file, following symbolic
// links.
func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// TestTestDoublesResolve: the check of the tagged harness against the test
// doubles (requireNotTestDouble) finds them in their folders of the working
// tree, as opmock.Resolve and fakedocker.Resolve do (it runs nothing). The
// test binary runs in internal/e2e/harness, three folders below the root.
func TestTestDoublesResolve(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("the root of the working tree is not three folders up: %v", err)
	}
	op, ok := opmock.Resolve(filepath.Join(root, filepath.FromSlash(opMockDir)))
	if !ok || !sameFile(op, filepath.Join(root, filepath.FromSlash(opMockDir), "op")) || !sameFile(op, opmock.New(t).Path()) {
		t.Errorf("opmock.Resolve = %q, %t", op, ok)
	}
	docker, ok := fakedocker.Resolve(filepath.Join(root, filepath.FromSlash(fakeDockerDir)))
	if !ok || !sameFile(docker, filepath.Join(root, filepath.FromSlash(fakeDockerDir), "docker")) {
		t.Errorf("fakedocker.Resolve = %q, %t", docker, ok)
	}
}

// TestLeftTempFolders: only the folders that a run makes (a folder of the
// user, 0700, not a link) are shown (NIT).
func TestLeftTempFolders(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{TempPrefix + "abc", "other"} {
		if err := os.Mkdir(filepath.Join(dir, n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, TempPrefix+"open"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, TempPrefix+"open"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, TempPrefix+"file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, TempPrefix+"abc"), filepath.Join(dir, TempPrefix+"link")); err != nil {
		t.Fatal(err)
	}
	if got := LeftTempFolders(dir); len(got) != 1 || filepath.Base(got[0]) != TempPrefix+"abc" {
		t.Errorf("LeftTempFolders = %v", got)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/tmp/mcp-repo-relay-e2e-1": "'/tmp/mcp-repo-relay-e2e-1'",
		"/a b/c":                    "'/a b/c'",
		"/a'b":                      `'/a'\''b'`,
	} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
