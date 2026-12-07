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
// [Run] joins the two: the bridge asks the start for the hub when it begins,
// and again before it sends a message a second time. A hub that was lost
// while the relay used it is started again within the limits of §8: not by
// a relay that holds a session, not after the hub stopped because the port
// of its upstream could not be verified, and not more often than the limit
// per key. When it is not started again, Run ends with KindLost
// (KindPrecondition when the state that decides it cannot be read or
// written).
package relay
