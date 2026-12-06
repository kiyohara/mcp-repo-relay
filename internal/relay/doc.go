// Package relay bridges stdio (newline-delimited JSON-RPC) and the hub without interpreting messages (README §4.2).
//
// The relay starts the hub of its key, or uses the one that runs already
// (docs/design/m2-relay.md §5): the lock of the state directory decides who
// starts it and is handed to the hub, which holds it until it ends; a
// failed start is recorded for the relays that waited for it.
//
// The bridge (§6, §7) posts every line of the host to the hub's /mcp, as the
// host wrote it, and writes the hub's messages to stdout, one per line. It
// reads only the ids and methods of the messages, and the session id and
// protocol version of the answer to initialize. It answers server/discover
// itself, at once, also while it waits for the hub (§10.2), and keeps the
// other lines until the hub is there. It sends a message a second time only
// when nothing of it reached the upstream (§7.5).
//
// Being implemented in M2 (README §12): the start of the hub and the bridge
// are here; Run, which joins them, comes next.
package relay
