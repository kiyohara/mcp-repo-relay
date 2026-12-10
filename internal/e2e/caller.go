package e2e

import "context"

// Caller sends one tools/call request through a relay and returns the
// answer. The harness implements it with an MCP client over the stdio of a
// relay (the files with the e2e tag); the tests of this package implement it
// with fakes, and nothing here sends anything anywhere.
//
// An error means that there is no answer: the request may or may not have
// reached the server (a broken pipe, a timeout, a closed relay). An answer,
// whatever it says, is a Reply and a nil error.
type Caller interface {
	CallTool(ctx context.Context, name string, args map[string]any) (Reply, error)
}

// Reply is the answer to a tools/call request.
//
// Its strings come from the server (and through it from GitHub). They are
// read in answers.go and classify.go, and never written to a record, a log
// or an error of this package (docs/design/m4-github-e2e.md §3.10).
type Reply struct {
	// RPCError is the JSON-RPC error of the answer, or nil when the answer is
	// a result.
	RPCError *RPCError
	// IsError is the isError flag of the result: the tool ran and failed.
	IsError bool
	// Text is the text content of the result, its parts joined in order.
	Text string
}

// RPCError is a JSON-RPC error object.
type RPCError struct {
	Code    int
	Message string
}

// codeInvalidParams is the JSON-RPC code with which github-mcp-server v2.3.0
// refuses a tool that is not in its list (`-32602 unknown tool "..."`;
// docs/investigation/m0-github-mcp-server.md §3.3, read by the memo §3.6).
const codeInvalidParams = -32602
