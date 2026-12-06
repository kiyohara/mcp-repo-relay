package relay

import (
	"encoding/json"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// The JSON-RPC errors that the relay makes itself (docs/design/m2-relay.md
// §7.4, §10.2). They never hold a byte of a message body, a header value,
// bytes that the hub or the upstream chose, or the text of an error of
// another package (§3.2).

// The answer to server/discover (§10.2, README D14). The relay never sends
// server/discover to the hub and answers it at once, also while it waits for
// the hub. The hosts that the probe checked (Claude Code, Codex) go on with
// initialize after this code (memo §10.3, case 2; checked on 2026-12-06).
const (
	discoverMethod  = "server/discover"
	discoverCode    = -32601
	discoverMessage = "mcp-repo-relay: server/discover is not supported; use initialize"
)

// JSON-RPC error codes (JSON-RPC 2.0, §5.1).
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeInternalError  = -32603
)

// The values of data.reason (§7.4).
const (
	reasonHubUnavailable     = "hub_unavailable"
	reasonHubError           = "hub_error"
	reasonHTTPError          = "http_error"
	reasonResponseIncomplete = "response_incomplete"
	reasonMessageTooLarge    = "message_too_large"
	reasonSessionLost        = "session_lost"
	reasonParseError         = "parse_error"
	reasonInvalidRequest     = "invalid_request"
)

// dataSource is data.source of every error that the relay makes.
const dataSource = "mcp-repo-relay"

// reasonMessages are the fixed texts of the errors, by reason.
var reasonMessages = map[string]string{
	reasonHubUnavailable:     "mcp-repo-relay: the hub is not available",
	reasonHubError:           "mcp-repo-relay: the hub could not pass on the request",
	reasonHTTPError:          "mcp-repo-relay: the request failed with an HTTP error",
	reasonResponseIncomplete: "mcp-repo-relay: the response ended before the answer to the request",
	reasonMessageTooLarge:    "mcp-repo-relay: the message is larger than the relay accepts",
	reasonSessionLost:        "mcp-repo-relay: the MCP session was lost; restart the server in the host",
	reasonParseError:         "mcp-repo-relay: the message is not valid JSON",
	reasonInvalidRequest:     "mcp-repo-relay: the message is not a valid JSON-RPC request",
}

// knownRelayErrors are the codes of X-Relay-Error that the relay knows. Only
// these go into data.relay_error: the value of an unknown code is a header
// value, which the relay does not repeat (§3.2).
var knownRelayErrors = map[string]bool{
	hub.CodeNotFound:            true,
	hub.CodeMethodNotAllowed:    true,
	hub.CodeUnsupportedEncoding: true,
	hub.CodeRequestTooLarge:     true,
	hub.CodeBadRequest:          true,
	hub.CodeUpstreamUnreachable: true,
	hub.CodeShuttingDown:        true,
	hub.CodeUpstreamExited:      true,
	hub.CodeUpstreamNotVerified: true,
}

// nullID is the id of an error whose request is not known.
var nullID = json.RawMessage("null")

// failure describes an error that the relay makes for a request.
type failure struct {
	reason string
	// status is the HTTP status of the response, or 0 for none.
	status int
	// relayError is the code of X-Relay-Error, or "" for none. An unknown
	// code is left out.
	relayError string
}

type errorObject struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   errorBody       `json:"error"`
}

type errorBody struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *errorData `json:"data,omitempty"`
}

type errorData struct {
	Source     string `json:"source"`
	Reason     string `json:"reason"`
	HTTPStatus int    `json:"http_status,omitempty"`
	RelayError string `json:"relay_error,omitempty"`
}

// errorMessage returns the JSON-RPC error of f for the request id (§7.4). The
// code is -32603, apart from the errors of §6.2 (a message that is too large,
// not JSON, or not an object or an array).
func errorMessage(id json.RawMessage, f failure) []byte {
	code := codeInternalError
	switch f.reason {
	case reasonParseError:
		code = codeParseError
	case reasonInvalidRequest, reasonMessageTooLarge:
		code = codeInvalidRequest
	}
	relayError := ""
	if knownRelayErrors[f.relayError] {
		relayError = f.relayError
	}
	return marshalError(id, errorBody{
		Code:    code,
		Message: reasonMessages[f.reason],
		Data: &errorData{
			Source:     dataSource,
			Reason:     f.reason,
			HTTPStatus: f.status,
			RelayError: relayError,
		},
	})
}

// discoverAnswer returns the answer to the server/discover request id
// (§10.2).
func discoverAnswer(id json.RawMessage) []byte {
	return marshalError(id, errorBody{Code: discoverCode, Message: discoverMessage})
}

func marshalError(id json.RawMessage, body errorBody) []byte {
	if len(id) == 0 {
		id = nullID
	}
	out, err := json.Marshal(errorObject{JSONRPC: "2.0", ID: id, Error: body})
	if err != nil {
		// id comes from a message that passed json.Valid, and the rest is
		// the relay's own; this cannot fail.
		panic("relay: an error message could not be encoded")
	}
	return out
}
