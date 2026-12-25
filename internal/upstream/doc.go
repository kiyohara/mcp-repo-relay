// Package upstream starts and supervises the upstream MCP server (spec
// §4.2, docs/dev/design/m1-hub/ §2.4 and §5).
//
// [StartExec] runs an executable that listens on a loopback port. It returns
// an [Upstream] once the server answers the readiness request, and from then
// on the process lives until [Upstream.Stop] is called or it exits on its own.
//
// The package resolves nothing by name and reads nothing from the
// environment of its own process: executables arrive as absolute paths and
// the environment of the child arrives as an [Env] (docs/dev/design/m1-hub/
// §2.1). It imports only the standard library.
package upstream
