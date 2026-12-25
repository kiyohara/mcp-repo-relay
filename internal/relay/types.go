package relay

import (
	"io"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// Options is the input of the relay. The cli builds it
// (docs/dev/design/m2-relay/ §3.2).
type Options struct {
	// Name is the server name (one that passed state.ValidName).
	Name string
	// Root is the repo root (resolved with realpath).
	Root string
	// ConfigPath is the path of the server definition that was read. The hub
	// gets it with --config; it names the definition in errors.
	ConfigPath string
	// Config is what was read: the content the key was computed from. The
	// hub gets it on its stdin.
	Config []byte
	// Kind is the kind of the upstream of the definition.
	Kind config.Kind
	// Dir is the state directory of the key, already opened.
	Dir *state.Dir
	// Env is the environment for the hub (the cli passes os.Environ() with
	// PATH completed, D20); the hub gets it with PWD set to Root (hubEnv).
	// The relay also reads it for its own decisions (TMPDIR for the fallback
	// socket).
	Env []string
	// HubCommand is the start of the command that runs the hub; the relay
	// adds the hub's flags. Empty means [os.Executable(), "hub"]. Tests
	// replace it.
	HubCommand []string
	// StartBudget bounds the wait for the hub to become ready. The cli always
	// passes hub.StartBudget(cfg) + 5s: the relay has no definition to
	// compute a default from, so 0 is an error (§5.5).
	StartBudget time.Duration
	// StopBudget bounds the wait for the end of a hub that this relay
	// started, after the SIGTERM sent when StartBudget ran out. The cli
	// passes hub.StopBudget(kind) + 2s (§5.5).
	StopBudget time.Duration
	// RespawnWindow is the window of the limit on respawns (§8, K1b). 0
	// means 10 minutes.
	RespawnWindow time.Duration
	// MaxRespawns is the number of respawns while running that the window
	// allows, per key (§8, K1b). 0 means 3.
	MaxRespawns int
	// Stdin carries the JSON-RPC messages of the host, one per line.
	Stdin io.Reader
	// Stdout carries the JSON-RPC messages to the host, and nothing else.
	Stdout io.Writer
	// Stderr carries the diagnostics: lines that start with
	// "mcp-repo-relay: ".
	Stderr io.Writer
}

// Kind classifies an [Error]; the cli maps it to the exit code of the
// relay (docs/dev/design/m2-relay/ §9.2).
type Kind int

const (
	// KindPrecondition means that a precondition does not hold (the socket
	// path, a hub of another key on the socket, a hub that ended with exit
	// code 1 before it was ready, ...). Exit code 1.
	KindPrecondition Kind = iota + 1
	// KindStart means that the hub could not be made ready (it ended with
	// another code than 1 before it was ready, or the wait ran out). Exit
	// code 2.
	KindStart
	// KindLost means that the hub or the session was lost while running,
	// and the relay cannot go on. Exit code 3.
	KindLost
)

// Error is a failure of the relay. Its text is the text of Err, which only
// this repository's packages make (docs/dev/design/m2-relay/ §3.2): it never
// holds message bodies, header values, bytes that the hub or the upstream
// chose, or the text of errors of other packages.
type Error struct {
	Kind Kind
	Err  error
}

// Error returns the text of Err.
func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e *Error) Unwrap() error { return e.Err }
