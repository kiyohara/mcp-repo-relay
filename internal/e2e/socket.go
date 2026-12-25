package e2e

import (
	"errors"
	"path/filepath"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// errSocketPath: the socket of the hub would not fit into the limit of the
// operating system at either of its places, or its place cannot be used. It
// quotes no path.
var errSocketPath = errors.New("the socket path of the hub would not fit; choose a shorter temporary folder")

// stateAppDir is the folder below the state home that holds the state
// directories (internal/state's appName; a test checks it against
// state.Open).
const stateAppDir = "mcp-repo-relay"

// SocketPath returns the socket path that the relay will use for the server
// name of the repo root, whose definition has the bytes config, with env (the
// environment that the harness gives the relay; its XDG_STATE_HOME, HOME and
// TMPDIR decide), and fails when it would not fit into limit (P2b passes
// hub.SocketPathLimit()). It computes it as the relay does
// (docs/dev/design/m4-github-e2e/ §3.4 item 2): the root resolved with
// state.ResolveRoot, the key with state.Key, then <state home>/<app>/<key>/
// hub.sock when it fits, and otherwise the fallback below TMPDIR, checked as
// state.Dir.CheckFallbackSocket checks it (which looks at the folders but
// creates nothing). The harness calls it before it starts anything and
// starts nothing when it fails.
func SocketPath(env []string, root, name string, config []byte, limit int) (string, error) {
	resolved, err := state.ResolveRoot(root)
	if err != nil {
		return "", errSocketPath
	}
	home, err := state.Home(env)
	if err != nil {
		return "", errSocketPath
	}
	key := state.Key(resolved, name, config)
	dir := filepath.Join(home, stateAppDir, key)
	if p := filepath.Join(dir, "hub.sock"); len(p) <= limit {
		return p, nil
	}
	d := &state.Dir{Path: dir, Key: key}
	p, err := d.CheckFallbackSocket(env, limit)
	if err != nil || len(p) > limit {
		return "", errSocketPath
	}
	return p, nil
}
