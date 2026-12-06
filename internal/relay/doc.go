// Package relay bridges stdio (newline-delimited JSON-RPC) and the hub without interpreting messages (README §4.2).
//
// The relay starts the hub of its key, or uses the one that runs already
// (docs/design/m2-relay.md §5): the lock of the state directory decides who
// starts it and is handed to the hub, which holds it until it ends; a
// failed start is recorded for the relays that waited for it.
//
// Being implemented in M2 (README §12): the start of the hub is here; the
// bridge and Run come next.
package relay
