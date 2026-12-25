// Package hub serves Streamable HTTP on a unix socket and reverse-proxies it
// to the upstream, injecting headers (spec §4.2, docs/dev/design/m1-hub/ §6).
//
// [Server] is the HTTP part. It accepts two paths only, /mcp and
// /_relay/health, forwards /mcp to one fixed upstream URL, lets through only
// an allowlist of client headers, and adds the headers that the caller
// injects (the secret lives in those; the Server never sees its type and
// never logs a header value). It reads a request body to the end (up to
// 64 MiB) before it sends anything to the upstream, and forwards it with its
// length; the response is passed on as it comes. Neither body is interpreted
// or logged.
//
// [ListenUnix] creates the socket the Server listens on, readable and
// writable by the current user only, inside a directory that only the current
// user can enter.
//
// The Server and the socket code do not import config, secret, upstream or
// procenv; whoever assembles a hub passes them plain values and functions.
//
// [Run] is that assembly (docs/dev/design/m1-hub/ §7). It reads the server
// definition, checks what can be checked without running anything, makes
// sure that the image of a docker upstream is present, resolves the secrets
// (env: first, then op), starts the upstream (an exec process or a docker
// container), and serves a Server on the socket until its ctx ends or the
// upstream exits. Whatever the end, it stops the upstream and confirms that
// nothing is left before it returns; its error says in which [Phase] it
// failed, and PhaseCleanup that something may be left running. Run looks up
// executables only in the PATH it is given. What it writes itself (the log
// and its errors) never has the values of the definition that may hold a
// token (the values of [inject.headers] and [inject.env], and the arguments,
// before and after expansion), the names in env: references, a resolved
// secret, or bytes that the upstream chose. Other values of the definition,
// such as the image, the command, the paths and the ports, may appear.
package hub
