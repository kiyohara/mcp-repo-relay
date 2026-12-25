// Package fakeupstream is a small MCP server for tests that behaves like
// github-mcp-server v2.3.0 in HTTP mode, as far as the hub and the relay can
// tell (docs/dev/investigation/m0-github-mcp-server.md §3).
//
// It can run in two ways:
//
//   - In the test process: [Start] serves [NewHandler] on 127.0.0.1.
//   - As a separate process, the way the hub starts a `kind = "exec"`
//     upstream. There is no extra binary: the test binary runs itself again
//     in another role. The package's TestMain must call [RunIfChild] first,
//     and the command line is [Executable] followed by [ChildArgs], which has
//     the same shape as `github-mcp-server http --listen-host 127.0.0.1
//     --port <port>`. [StartProcess] does all of that for tests that need the
//     process without a hub.
//
// Tests must not call `go` at run time and have to pass on a Mac without Go
// (spec §14.1), which is why the separate process is the test binary itself
// and not something built on demand.
//
// What is mimicked, and measured against the pinned v2.3.0 image on
// 2026-11-27 unless noted:
//
//   - Stateless: no Mcp-Session-Id is issued, a received one is ignored, and
//     tools/list or tools/call work without initialize.
//   - GET /.well-known/oauth-protected-resource (also with a path appended)
//     answers 200 without authentication. This is the readiness check. Other
//     methods on that path get 405 "Method not allowed", with or without
//     authentication.
//   - OPTIONS answers 200 without authentication.
//   - Any other request without an Authorization header gets 401 and a
//     WWW-Authenticate header, on every path (there is no health endpoint).
//   - An Authorization value that does not look like a GitHub token gets 400
//     "bad request: Authorization header is badly formatted" (see
//     wellFormedAuthorization for the exact rule).
//   - Authenticated requests other than POST get 405 with "Allow: POST".
//   - Every path is the MCP endpoint, not only /mcp.
//   - A request (with an id) is answered with 200 and one text/event-stream
//     body; a notification with 202 and no body. The Accept header must list
//     both application/json and text/event-stream, or the answer is 400. Go's
//     net/http sends no Accept header unless told to.
//   - A request that arrives on a loopback address with a Host header that is
//     not a loopback name gets 403. A hub that forwards requests from its unix
//     socket has to set Host to the upstream's address.
//   - A body larger than 5 MiB gets 413 (the wording of the message differs).
//
// The MCP part is the same SDK, version and stateless mode that
// github-mcp-server v2.3.0 uses, so protocol details not listed above follow
// the SDK rather than a measurement.
//
// What is different on purpose: there is one tool, [ToolName], which reports
// the HTTP headers its request arrived with. No tool filtering headers
// (X-MCP-Tools and so on) are interpreted, no CORS headers are sent, and
// nothing ever talks to GitHub. The real server does: for a token shaped like
// a classic one ("ghp_" or 40 hexadecimal digits) it looks up the scopes at
// api.github.com on every authenticated request. Dummy tokens in this
// repository therefore start with "github_pat_", which triggers no lookup
// (docs/dev/test-doubles/).
package fakeupstream

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolName is the only tool of the fake upstream. It takes no arguments and
// returns an [EchoResult] as structured content (and as JSON text content).
const ToolName = "echo_headers"

// wellKnownPath answers 200 without authentication; the hub uses it to tell
// when the upstream is ready.
const wellKnownPath = "/.well-known/oauth-protected-resource"

// Options configures the fake upstream.
type Options struct {
	// ExpectedAuthorization is the complete Authorization header value that
	// the hub is supposed to inject, for example "Bearer github_pat_dummy". The echo
	// tool reports whether the received value is equal to it. It does not
	// decide whether a request is accepted.
	ExpectedAuthorization string

	// Logf, if not nil, receives one line per request (method and path, never
	// header values).
	Logf func(format string, args ...any)
}

// EchoResult is what the [ToolName] tool returns: how the tools/call request
// reached the upstream.
type EchoResult struct {
	// Method, Host and Path of the HTTP request. Go keeps the Host header
	// here and not in Headers.
	Method string `json:"method"`
	Host   string `json:"host"`
	Path   string `json:"path"`
	// Headers of the HTTP request with canonical names. Authorization and
	// Proxy-Authorization are left out so that a token never appears in a
	// test log.
	Headers map[string][]string `json:"headers"`
	// Authorization describes the Authorization header without its value.
	Authorization AuthorizationInfo `json:"authorization"`
}

// AuthorizationInfo describes a received Authorization header.
type AuthorizationInfo struct {
	// Present is true when the header was sent. It is always true in a tool
	// result, because requests without the header are rejected with 401.
	Present bool `json:"present"`
	// MatchesExpected is true when the value equals
	// [Options.ExpectedAuthorization]. It is false when no expectation is set.
	MatchesExpected bool `json:"matches_expected"`
}

// NewHandler returns the HTTP handler of the fake upstream.
func NewHandler(opts Options) http.Handler {
	return &handler{
		opts: opts,
		mcp: mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
			return newServer(r, opts)
		}, &mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: maxRequestBodyBytes}),
	}
}

// maxRequestBodyBytes is the largest request body that is accepted. The real
// server has the same limit: a body of exactly 5 MiB (5,242,880 bytes) gets
// 200 and one byte more gets 413 (measured in the second review of the pull
// request that added this package). The SDK default would be 4 MiB.
const maxRequestBodyBytes = 5 << 20

type handler struct {
	opts Options
	mcp  http.Handler
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.opts.Logf != nil {
		h.opts.Logf("%s %s", r.Method, r.URL.Path)
	}

	// The order matters and follows the real server: the metadata endpoint
	// and OPTIONS need no authentication, and the method is only looked at
	// for authenticated requests (an unauthenticated GET is 401, not 405).
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}
	if suffix, ok := strings.CutPrefix(r.URL.Path, wellKnownPath); ok && (suffix == "" || strings.HasPrefix(suffix, "/")) {
		if r.Method != http.MethodGet {
			// No Allow header, and a different wording than the 405 below:
			// both as measured.
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		serveMetadata(w, r, suffix)
		return
	}

	authorization := r.Header.Get("Authorization")
	if authorization == "" {
		resource := wellKnownPath
		if r.URL.Path != "/" {
			resource += r.URL.Path
		}
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="http://`+r.Host+resource+`"`)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if !wellFormedAuthorization(authorization) {
		http.Error(w, "bad request: Authorization header is badly formatted", http.StatusBadRequest)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	h.mcp.ServeHTTP(w, r)
}

func serveMetadata(w http.ResponseWriter, r *http.Request, suffix string) {
	if suffix == "" {
		suffix = "/"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"resource":                 "http://" + r.Host + suffix,
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "mcp-repo-relay fake upstream",
	})
}

var (
	// Prefixes of the GitHub token formats that github-mcp-server accepts.
	tokenPrefixes = []string{"ghp_", "github_pat_", "gho_", "ghu_", "ghs_"}
	// The older token format: 40 hexadecimal digits.
	legacyToken = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// wellFormedAuthorization reports whether github-mcp-server v2.3.0 accepts the
// shape of an Authorization value. The rule reproduces what the pinned image
// did for the values listed in TestAuthorizationFormat (2026-11-27); it was
// not taken from the server's source. An optional "Bearer " (any case) is
// stripped, and the rest has to start with a known token prefix or be a
// 40-digit hexadecimal string. Nothing checks whether the token is valid.
//
// Tests therefore need dummy tokens with a known prefix; a value like
// "dummy-token" would be rejected by the real server with 400. Use
// "github_pat_dummy...": the "ghp_" and 40-digit shapes make the real server
// contact api.github.com (see the package comment).
func wellFormedAuthorization(value string) bool {
	token := value
	if len(value) > 7 && strings.EqualFold(value[:7], "Bearer ") {
		token = value[7:]
	}
	for _, prefix := range tokenPrefixes {
		if strings.HasPrefix(token, prefix) {
			return true
		}
	}
	return legacyToken.MatchString(token)
}

// newServer builds the MCP server for one HTTP request. A server per request
// is what makes the upstream stateless, and it lets the tool see the headers
// of exactly the request that called it.
func newServer(r *http.Request, opts Options) *mcp.Server {
	result := EchoResult{
		Method:  r.Method,
		Host:    r.Host,
		Path:    r.URL.Path,
		Headers: map[string][]string{},
		Authorization: AuthorizationInfo{
			Present:         r.Header.Get("Authorization") != "",
			MatchesExpected: opts.ExpectedAuthorization != "" && r.Header.Get("Authorization") == opts.ExpectedAuthorization,
		},
	}
	for name, values := range r.Header {
		if name == "Authorization" || name == "Proxy-Authorization" {
			continue
		}
		result.Headers[name] = append([]string(nil), values...)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "mcp-repo-relay-fake-upstream", Version: "0.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Description: "Return the HTTP headers this request arrived with. The Authorization value is never returned, only whether it was present and matched the expected value.",
	}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, EchoResult, error) {
		return nil, result, nil
	})
	return server
}
