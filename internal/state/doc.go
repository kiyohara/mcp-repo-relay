// Package state finds the repository root, computes the key of a
// (repository, server name, config) triple and manages the state directory
// of that key: its lock, the path of the hub's socket and the records that
// the relays keep there (spec §6, docs/dev/design/m2-relay/ §3.1, §4, §5, §8).
//
// The state directory is <Home>/mcp-repo-relay/<key>/, with mode 0700. In M2
// it holds:
//
//   - hub.lock: the flock that marks a live hub of the key. The relay that
//     starts a hub hands the open file to the hub, which keeps it until it
//     exits. Nobody removes this file (§5.1).
//   - hub.log: the log of the hub.
//   - hub.sock: the hub's socket, when its path fits (§4.4).
//   - socket-path: the path of the socket when hub.sock does not fit.
//   - start-failed: the record of a failed start (§5.8).
//   - respawns: the times at which a running hub was started again (§8).
//
// M3 adds (docs/dev/design/m3-lifecycle/ §3.1, §5):
//
//   - meta.json: the record of the current hub, written by the hub that a
//     relay started with --state-dir, while it holds the lock.
//   - leftovers: the upstreams that earlier hubs may have left behind,
//     written by the same hubs. Only the user removes it, by hand.
//   - meta.json.rejected, leftovers.rejected: the last record of each that
//     could not be read, set aside by a hub (Y10).
//
// Every file in the state directory is read with [OpenPrivate], which does
// not wait on a FIFO and does not follow a symbolic link. The operation
// commands look at the directories with [List], [Lookup] and
// [Dir.ProbeLock], which create nothing.
//
// The package never reads the environment of its own process. Every
// function that needs a variable (HOME, XDG_STATE_HOME, TMPDIR, PATH) takes
// the environment as an argument, so that tests can run in parallel with
// environments of their own. Where the state directory and the fallback
// socket directory are placed is decided in two places only, [Home] and
// fallbackSocketBase, because what the MCP hosts pass to the relay may still
// change that decision (§4.3).
//
// The records are written only by a relay or a hub that holds the lock; the
// functions do no locking of their own.
package state
