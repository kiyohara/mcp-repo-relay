package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// TestSocketPath: the place of the socket is computed as the relay computes
// it, and a place that does not fit stops the harness before it starts
// anything (§3.4 item 2). The limit is given, so the test does not depend on
// the length of the temporary folders of the system.
func TestSocketPath(t *testing.T) {
	root := t.TempDir()
	// A state home longer than TMPDIR, so that the fallback is the shorter
	// place.
	home := filepath.Join(t.TempDir(), "a-longer-state-home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	env := []string{"XDG_STATE_HOME=" + home, "TMPDIR=" + tmp}
	config := []byte(testTemplate)

	resolved, err := state.ResolveRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	key := state.Key(resolved, "github", config)
	d, err := state.Open(home, key)
	if err != nil {
		t.Fatal(err)
	}
	primary := filepath.Join(d.Path, "hub.sock")
	if got := filepath.Join(home, stateAppDir, key); got != d.Path {
		t.Fatalf("the state directory = %q, state.Open gives %q", got, d.Path)
	}

	// It fits: the socket of the state directory.
	if got, err := SocketPath(env, root, "github", config, len(primary)); err != nil || got != primary {
		t.Errorf("SocketPath = %q, %v; want %q", got, err, primary)
	}

	// It does not fit: the fallback below TMPDIR, as the state package
	// computes it.
	want, _ := (&state.Dir{Path: d.Path, Key: key}).CheckFallbackSocket(env, 1<<10)
	if len(want) >= len(primary) {
		t.Skipf("the fallback (%d bytes) is not shorter than the primary (%d) here", len(want), len(primary))
	}
	if !strings.HasPrefix(want, tmp) {
		t.Fatalf("fallback %q is not below TMPDIR", want)
	}
	if got, err := SocketPath(env, root, "github", config, len(primary)-1); err != nil || got != want {
		t.Errorf("SocketPath = %q, %v; want the fallback %q", got, err, want)
	}

	// Neither fits: an error that quotes no path.
	_, err = SocketPath(env, root, "github", config, len(want)-1)
	if !errors.Is(err, errSocketPath) {
		t.Fatalf("SocketPath = %v, want errSocketPath", err)
	}
	if strings.Contains(err.Error(), home) || strings.Contains(err.Error(), tmp) {
		t.Errorf("error %q quotes a path", err)
	}

	// A root that does not exist, or no state home.
	if _, err := SocketPath(env, filepath.Join(root, "missing"), "github", config, 1<<10); err == nil {
		t.Error("SocketPath with a missing root succeeded")
	}
	if _, err := SocketPath([]string{"TMPDIR=" + tmp}, root, "github", config, 1<<10); err == nil {
		t.Error("SocketPath without a state home succeeded")
	}
	_ = os.Remove(primary)
}
