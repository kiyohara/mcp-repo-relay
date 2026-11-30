// Package hub serves Streamable HTTP on a unix socket and reverse-proxies it
// to the upstream, injecting headers (README §4.2, docs/design/m1-hub.md §6).
//
// [Server] is the HTTP part. It accepts two paths only, /mcp and
// /_relay/health, forwards /mcp to one fixed upstream URL, lets through only
// an allowlist of client headers, and adds the headers that the caller
// injects (the secret lives in those; the Server never sees its type and
// never logs a header value). The request and response bodies are passed on
// unread.
//
// [ListenUnix] creates the socket the Server listens on, readable and
// writable by the current user only, inside a directory that only the current
// user can enter.
//
// The Server and the socket code do not import config, secret, upstream or
// procenv; whoever assembles a hub passes them plain values and functions.
package hub
