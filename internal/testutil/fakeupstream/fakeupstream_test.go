package fakeupstream_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

// The HTTP behaviour asserted here was measured against the pinned
// github-mcp-server v2.3.0 image on 2026-11-27 (docs/dev/test-doubles/ §2.3).
// The tests use plain net/http on purpose: that is what the hub and the relay
// will use, not the MCP SDK client.

func TestMain(m *testing.M) {
	fakeupstream.RunIfChild()
	os.Exit(m.Run())
}

// Dummy tokens have the shape of GitHub tokens (the real server rejects
// anything else with 400) but are far too short to be real ones. They start
// with "github_pat_" because that is the shape for which the real server does
// not contact api.github.com; the same values can then be sent to the real
// image when the two are compared (docs/dev/test-doubles/ §2.3).
const (
	dummyToken     = "github_pat_dummyA1"
	dummyAuth      = "Bearer " + dummyToken
	otherAuth      = "Bearer github_pat_dummyB2"
	acceptBoth     = "application/json, text/event-stream"
	initializeMsg  = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`
	initializedMsg = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	toolsListMsg   = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	toolsCallMsg   = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo_headers","arguments":{}}}`
)

type response struct {
	status int
	header http.Header
	body   string
}

// request sends one request. headers are name/value pairs; a POST gets the
// JSON content type and an Accept header with both media types unless given.
// An empty value removes the header, and "Host" sets the Host of the request.
func request(method, url, body string, headers ...string) (response, error) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		return response{}, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", acceptBoth)
	}
	for i := 0; i < len(headers); i += 2 {
		switch name, value := headers[i], headers[i+1]; {
		case name == "Host":
			req.Host = value
		case value == "":
			req.Header.Del(name)
		default:
			req.Header.Set(name, value)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	return response{resp.StatusCode, resp.Header, string(data)}, nil
}

func do(t *testing.T, method, url, body string, headers ...string) response {
	t.Helper()
	r, err := request(method, url, body, headers...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// rpcMessage is a JSON-RPC response, as far as the tests look at it.
type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

// parseSSE checks that r is a 200 event stream and returns its messages.
func parseSSE(r response) ([]rpcMessage, error) {
	if r.status != http.StatusOK {
		return nil, fmt.Errorf("status = %d, want 200; body: %s", r.status, r.body)
	}
	if got := r.header.Get("Content-Type"); got != "text/event-stream" {
		return nil, fmt.Errorf("Content-Type = %q, want text/event-stream", got)
	}
	var messages []rpcMessage
	for _, event := range strings.Split(r.body, "\n\n") {
		if strings.TrimSpace(event) == "" {
			continue
		}
		var data []string
		for _, line := range strings.Split(event, "\n") {
			switch {
			case line == "event: message":
			case strings.HasPrefix(line, "data: "):
				data = append(data, strings.TrimPrefix(line, "data: "))
			default:
				return nil, fmt.Errorf("unexpected line %q in event %q", line, event)
			}
		}
		var msg rpcMessage
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &msg); err != nil {
			return nil, fmt.Errorf("event %q: %w", event, err)
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("JSON-RPC error: %s", msg.Error)
		}
		messages = append(messages, msg)
	}
	return messages, nil
}

func sseMessages(t *testing.T, r response) []rpcMessage {
	t.Helper()
	messages, err := parseSSE(r)
	if err != nil {
		t.Fatal(err)
	}
	return messages
}

// echo calls the echo tool and returns its structured result. It does not
// need a *testing.T, so goroutines can use it.
func echo(url string, headers ...string) (fakeupstream.EchoResult, error) {
	var none fakeupstream.EchoResult
	r, err := request(http.MethodPost, url, toolsCallMsg, headers...)
	if err != nil {
		return none, err
	}
	messages, err := parseSSE(r)
	if err != nil {
		return none, err
	}
	if len(messages) != 1 {
		return none, fmt.Errorf("got %d messages, want 1", len(messages))
	}
	var result struct {
		StructuredContent fakeupstream.EchoResult `json:"structuredContent"`
		Content           []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(messages[0].Result, &result); err != nil {
		return none, err
	}
	if result.IsError {
		return none, fmt.Errorf("tool error: %s", messages[0].Result)
	}
	// The text content carries the same JSON, for clients that ignore
	// structured content.
	if len(result.Content) != 1 || result.Content[0].Type != "text" {
		return none, fmt.Errorf("content = %+v, want one text item", result.Content)
	}
	var fromText fakeupstream.EchoResult
	if err := json.Unmarshal([]byte(result.Content[0].Text), &fromText); err != nil {
		return none, err
	}
	if !reflect.DeepEqual(fromText, result.StructuredContent) {
		return none, fmt.Errorf("text content %+v differs from structured content %+v", fromText, result.StructuredContent)
	}
	return result.StructuredContent, nil
}

func callEcho(t *testing.T, url string, headers ...string) fakeupstream.EchoResult {
	t.Helper()
	result, err := echo(url, headers...)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func start(t *testing.T) string {
	t.Helper()
	return fakeupstream.Start(t, fakeupstream.Options{ExpectedAuthorization: dummyAuth}).URL
}

func TestReadyEndpointNeedsNoAuthorization(t *testing.T) {
	url := start(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		r := do(t, http.MethodGet, url+path, "")
		if r.status != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", path, r.status)
		}
		if got := r.header.Get("Content-Type"); got != "application/json" {
			t.Errorf("GET %s: Content-Type = %q, want application/json", path, got)
		}
		if !json.Valid([]byte(r.body)) {
			t.Errorf("GET %s: body is not JSON: %s", path, r.body)
		}
	}
	if r := do(t, http.MethodOptions, url+"/mcp", ""); r.status != http.StatusOK || r.body != "" {
		t.Errorf("OPTIONS /mcp: status = %d, body = %q, want 200 and no body", r.status, r.body)
	}
	if err := fakeupstream.WaitReady(t.Context(), url); err != nil {
		t.Errorf("WaitReady: %v", err)
	}
}

func TestMissingAuthorization(t *testing.T) {
	url := start(t)
	host := strings.TrimPrefix(url, "http://")
	tests := []struct{ method, path string }{
		{http.MethodPost, "/mcp"},
		{http.MethodPost, "/"},
		// There is no health endpoint: without a token even GET is 401, not 405.
		{http.MethodGet, "/mcp"},
		{http.MethodGet, "/health"},
		{http.MethodDelete, "/mcp"},
	}
	for _, tt := range tests {
		r := do(t, tt.method, url+tt.path, initializeMsg)
		if r.status != http.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401", tt.method, tt.path, r.status)
		}
		if r.body != "Unauthorized\n" {
			t.Errorf("%s %s: body = %q, want %q", tt.method, tt.path, r.body, "Unauthorized\n")
		}
		suffix := tt.path
		if suffix == "/" {
			suffix = ""
		}
		want := fmt.Sprintf(`Bearer resource_metadata="http://%s/.well-known/oauth-protected-resource%s"`, host, suffix)
		if got := r.header.Get("WWW-Authenticate"); got != want {
			t.Errorf("%s %s: WWW-Authenticate = %q, want %q", tt.method, tt.path, got, want)
		}
	}
}

// The rule for the shape of an Authorization value. The real server (v2.3.0
// image, 2026-11-27) gave the same status for every row.
//
// Do not send these rows to the real image as they are: for the "ghp_" and
// 40-digit values it tries to look up the token's scopes at api.github.com on
// every authenticated request. When these rows were first measured, outbound
// traffic was not blocked, so those requests may have reached GitHub with a
// dummy token. To repeat the measurement, cut the container off from the
// network (docs/dev/test-doubles/ §2.3). Here the rows only go to the fake.
//
// The 40-digit value is not short like the other dummies; the old token
// format cannot be pinned down with fewer digits.
func TestAuthorizationFormat(t *testing.T) {
	url := start(t)
	tests := []struct {
		value string
		want  int
	}{
		{"Bearer ghp_dummy", 200},
		{"Bearer gho_dummy", 200},
		{"Bearer ghu_dummy", 200},
		{"Bearer ghs_dummy", 200},
		{"Bearer github_pat_dummy", 200},
		{"Bearer ghp_", 200},
		{"Bearer 0123456789abcdef0123456789abcdef01234567", 200},
		{"BEARER ghp_dummy", 200},
		{"bearer ghp_dummy", 200},
		{"ghp_dummy", 200},
		{"Bearer ghp_dummy extra", 200},
		{"Bearer ghr_dummy", 400},
		{"Bearer 0123456789abcdef", 400},
		{"Bearer GHP_dummy", 400},
		{"Bearer  ghp_dummy", 400},
		{"Bearer", 400},
		{"Bearer x", 400},
		{"Bearer dummy-token", 400},
		{"token ghp_dummy", 400},
		{"GitHub-Bearer ghp_dummy", 400},
		{"Basic abc", 400},
	}
	for _, tt := range tests {
		r := do(t, http.MethodPost, url+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Authorization", tt.value)
		if r.status != tt.want {
			t.Errorf("Authorization %q: status = %d, want %d", tt.value, r.status, tt.want)
		}
		if tt.want == 400 && r.body != "bad request: Authorization header is badly formatted\n" {
			t.Errorf("Authorization %q: body = %q", tt.value, r.body)
		}
	}
}

func TestOnlyPostIsAllowed(t *testing.T) {
	url := start(t)
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPut} {
		r := do(t, method, url+"/mcp", "", "Authorization", dummyAuth, "Accept", "text/event-stream")
		if r.status != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want 405", method, r.status)
		}
		if got := r.header.Get("Allow"); got != "POST" {
			t.Errorf("%s: Allow = %q, want POST", method, got)
		}
	}
}

func TestInitialize(t *testing.T) {
	url := start(t)
	r := do(t, http.MethodPost, url+"/mcp", initializeMsg, "Authorization", dummyAuth)
	messages := sseMessages(t, r)
	if len(messages) != 1 || string(messages[0].ID) != "1" {
		t.Fatalf("messages = %+v, want one response with id 1", messages)
	}
	if !strings.HasPrefix(r.body, "event: message\ndata: {") {
		t.Errorf("body = %q, want it to start with an `event: message` and a `data:` line", r.body)
	}
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools *struct{} `json:"tools"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(messages[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.ProtocolVersion != "2025-11-25" {
		t.Errorf("protocolVersion = %q, want the requested 2025-11-25", result.ProtocolVersion)
	}
	if result.Capabilities.Tools == nil {
		t.Error("capabilities.tools is missing")
	}
	// Stateless: no session is created.
	if got := r.header.Get("Mcp-Session-Id"); got != "" {
		t.Errorf("Mcp-Session-Id = %q, want none", got)
	}
}

func TestAcceptMustListBothMediaTypes(t *testing.T) {
	url := start(t)
	for accept, want := range map[string]int{
		acceptBoth: 200,
		"text/event-stream;q=0.9, application/json": 200,
		"*/*":               200,
		"application/json":  400,
		"text/event-stream": 400,
		// No Accept header at all, which is what Go's net/http sends unless
		// the caller sets one.
		"": 400,
	} {
		r := do(t, http.MethodPost, url+"/mcp", initializeMsg, "Authorization", dummyAuth, "Accept", accept)
		if r.status != want {
			t.Errorf("Accept %q: status = %d, want %d", accept, r.status, want)
		}
		if want == 400 && r.body != "Accept must contain both 'application/json' and 'text/event-stream'\n" {
			t.Errorf("Accept %q: body = %q", accept, r.body)
		}
	}
}

// Only GET (and OPTIONS) is served on the metadata endpoint; the answer to
// other methods does not depend on authentication.
func TestReadyEndpointRejectsOtherMethods(t *testing.T) {
	url := start(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead} {
			for _, auth := range []string{"", dummyAuth} {
				r := do(t, method, url+path, "", "Authorization", auth)
				if r.status != http.StatusMethodNotAllowed {
					t.Errorf("%s %s (Authorization %t): status = %d, want 405", method, path, auth != "", r.status)
				}
				if method != http.MethodHead && r.body != "Method not allowed\n" {
					t.Errorf("%s %s: body = %q, want %q", method, path, r.body, "Method not allowed\n")
				}
				if got := r.header.Get("Allow"); got != "" {
					t.Errorf("%s %s: Allow = %q, want none", method, path, got)
				}
			}
		}
		if r := do(t, http.MethodOptions, url+path, ""); r.status != http.StatusOK {
			t.Errorf("OPTIONS %s: status = %d, want 200", path, r.status)
		}
	}
	// A path that merely starts with the same characters is an MCP path.
	if r := do(t, http.MethodGet, url+"/.well-known/oauth-protected-resourcex", ""); r.status != http.StatusUnauthorized {
		t.Errorf("GET ...resourcex: status = %d, want 401", r.status)
	}
}

// A request that arrives on a loopback address must name a loopback host.
// The hub receives requests on a unix socket and has to rewrite Host.
func TestHostMustBeLoopback(t *testing.T) {
	url := start(t)
	_, port, _ := strings.Cut(strings.TrimPrefix(url, "http://"), ":")
	for host, want := range map[string]int{
		"127.0.0.1:" + port: 200,
		"localhost:" + port: 200,
		"127.0.0.1:1":       200, // the port is not compared
		"example.com":       403,
	} {
		r := do(t, http.MethodPost, url+"/mcp", initializeMsg, "Authorization", dummyAuth, "Host", host)
		if r.status != want {
			t.Errorf("Host %q: status = %d, want %d", host, r.status, want)
		}
		if want == 403 && !strings.HasPrefix(r.body, "Forbidden: invalid Host header") {
			t.Errorf("Host %q: body = %q", host, r.body)
		}
	}
}

// The real server accepts bodies up to exactly 5 MiB (the SDK default is
// 4 MiB): 5,242,880 bytes get 200 and 5,242,881 bytes get 413.
func TestRequestBodyLimit(t *testing.T) {
	const limit = 5 << 20
	url := start(t)
	// ping returns a request of exactly size bytes.
	ping := func(size int) string {
		const head, tail = `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"`, `"}}`
		return head + strings.Repeat("x", size-len(head)-len(tail)) + tail
	}
	for size, want := range map[int]int{
		limit - 1: http.StatusOK,
		limit:     http.StatusOK,
		limit + 1: http.StatusRequestEntityTooLarge,
	} {
		body := ping(size)
		if len(body) != size {
			t.Fatalf("built a body of %d bytes, want %d", len(body), size)
		}
		if r := do(t, http.MethodPost, url+"/mcp", body, "Authorization", dummyAuth); r.status != want {
			t.Errorf("body of %d bytes: status = %d, want %d", size, r.status, want)
		}
	}
}

func TestContentTypeMustBeJSON(t *testing.T) {
	url := start(t)
	r := do(t, http.MethodPost, url+"/mcp", initializeMsg, "Authorization", dummyAuth, "Content-Type", "text/plain")
	if r.status != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want 415", r.status)
	}
}

func TestNotificationIsAccepted(t *testing.T) {
	url := start(t)
	r := do(t, http.MethodPost, url+"/mcp", initializedMsg, "Authorization", dummyAuth)
	if r.status != http.StatusAccepted || r.body != "" {
		t.Errorf("status = %d, body = %q, want 202 and no body", r.status, r.body)
	}
}

// Stateless: no initialize is needed, and a session id is ignored.
func TestToolsListWithoutInitialize(t *testing.T) {
	url := start(t)
	r := do(t, http.MethodPost, url+"/mcp", toolsListMsg, "Authorization", dummyAuth, "Mcp-Session-Id", "no-such-session")
	messages := sseMessages(t, r)
	if len(messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(messages))
	}
	var result struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(messages[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 1 || result.Tools[0].Name != fakeupstream.ToolName {
		t.Errorf("tools = %+v, want only %q", result.Tools, fakeupstream.ToolName)
	}
	if got := r.header.Get("Mcp-Session-Id"); got != "" {
		t.Errorf("Mcp-Session-Id = %q, want none", got)
	}
}

func TestEchoTool(t *testing.T) {
	url := start(t)
	host := strings.TrimPrefix(url, "http://")

	got := callEcho(t, url+"/mcp",
		"Authorization", dummyAuth,
		"X-MCP-Tools", "issue_read,list_issues",
		"X-MCP-Readonly", "true",
	)
	if got.Method != http.MethodPost || got.Path != "/mcp" || got.Host != host {
		t.Errorf("method, path, host = %q, %q, %q, want POST, /mcp, %q", got.Method, got.Path, got.Host, host)
	}
	// Header names are in the canonical form of net/http.
	for name, want := range map[string]string{
		"X-Mcp-Tools":    "issue_read,list_issues",
		"X-Mcp-Readonly": "true",
		"Content-Type":   "application/json",
	} {
		if values := got.Headers[name]; len(values) != 1 || values[0] != want {
			t.Errorf("headers[%q] = %q, want [%q]", name, values, want)
		}
	}
	if !got.Authorization.Present || !got.Authorization.MatchesExpected {
		t.Errorf("authorization = %+v, want present and matching", got.Authorization)
	}

	// A well-formed but different token is accepted and reported as a mismatch.
	got = callEcho(t, url+"/mcp", "Authorization", otherAuth)
	if !got.Authorization.Present || got.Authorization.MatchesExpected {
		t.Errorf("other token: authorization = %+v, want present and not matching", got.Authorization)
	}

	// Any path is the MCP endpoint.
	if got := callEcho(t, url+"/some/other/path", "Authorization", dummyAuth); got.Path != "/some/other/path" {
		t.Errorf("path = %q, want /some/other/path", got.Path)
	}
}

func TestEchoToolNeverReturnsTheToken(t *testing.T) {
	url := start(t)
	headers := []string{"Authorization", dummyAuth, "Proxy-Authorization", "Basic ZHVtbXk6ZHVtbXk="}
	r := do(t, http.MethodPost, url+"/mcp", toolsCallMsg, headers...)
	for _, secret := range []string{dummyToken, "ZHVtbXk6ZHVtbXk="} {
		if strings.Contains(r.body, secret) {
			t.Errorf("the response contains %q: %s", secret, r.body)
		}
	}
	for name := range callEcho(t, url+"/mcp", headers...).Headers {
		if strings.Contains(strings.ToLower(name), "authorization") {
			t.Errorf("headers contain %q", name)
		}
	}
}

// Without an expectation, nothing matches.
func TestEchoToolWithoutExpectation(t *testing.T) {
	url := fakeupstream.Start(t, fakeupstream.Options{}).URL
	got := callEcho(t, url+"/mcp", "Authorization", dummyAuth)
	if !got.Authorization.Present || got.Authorization.MatchesExpected {
		t.Errorf("authorization = %+v, want present and not matching", got.Authorization)
	}
}

func TestBatch(t *testing.T) {
	url := start(t)
	batch := `[{"jsonrpc":"2.0","id":3,"method":"ping"},{"jsonrpc":"2.0","id":4,"method":"ping"}]`
	messages := sseMessages(t, do(t, http.MethodPost, url+"/mcp", batch, "Authorization", dummyAuth))
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	ids := map[string]bool{string(messages[0].ID): true, string(messages[1].ID): true}
	if !ids["3"] || !ids["4"] {
		t.Errorf("ids = %v, want 3 and 4", ids)
	}
}

// Many clients share one upstream; each must see only its own headers.
func TestConcurrentClientsDoNotMix(t *testing.T) {
	const clients = 30
	url := start(t)
	var wg sync.WaitGroup
	for i := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			auth := dummyAuth
			if i%2 == 1 {
				auth = otherAuth
			}
			want := fmt.Sprintf("client-%d", i)
			got, err := echo(url+"/mcp", "Authorization", auth, "X-Test-Client", want)
			if err != nil {
				t.Errorf("client %d: %v", i, err)
				return
			}
			if values := got.Headers["X-Test-Client"]; len(values) != 1 || values[0] != want {
				t.Errorf("client %d: X-Test-Client = %q, want [%q]", i, values, want)
			}
			if got.Authorization.MatchesExpected != (i%2 == 0) {
				t.Errorf("client %d: matches_expected = %v", i, got.Authorization.MatchesExpected)
			}
		}()
	}
	wg.Wait()
}

// The separate process: the test binary started again as the upstream, the
// way a hub starts a `kind = "exec"` upstream.
func TestProcess(t *testing.T) {
	p := fakeupstream.StartProcess(t, fakeupstream.Options{ExpectedAuthorization: dummyAuth})

	if r := do(t, http.MethodPost, p.URL+"/mcp", initializeMsg); r.status != http.StatusUnauthorized {
		t.Errorf("without Authorization: status = %d, want 401", r.status)
	}
	if n := len(sseMessages(t, do(t, http.MethodPost, p.URL+"/mcp", initializeMsg, "Authorization", dummyAuth))); n != 1 {
		t.Errorf("initialize: got %d messages, want 1", n)
	}
	if r := do(t, http.MethodPost, p.URL+"/mcp", initializedMsg, "Authorization", dummyAuth); r.status != http.StatusAccepted {
		t.Errorf("notification: status = %d, want 202", r.status)
	}
	if n := len(sseMessages(t, do(t, http.MethodPost, p.URL+"/mcp", toolsListMsg, "Authorization", dummyAuth))); n != 1 {
		t.Errorf("tools/list: got %d messages, want 1", n)
	}
	got := callEcho(t, p.URL+"/mcp", "Authorization", dummyAuth, "X-MCP-Tools", "issue_read")
	if values := got.Headers["X-Mcp-Tools"]; len(values) != 1 || values[0] != "issue_read" {
		t.Errorf("X-Mcp-Tools = %q, want [issue_read]", values)
	}
	// The expectation reached the process through its environment.
	if !got.Authorization.MatchesExpected {
		t.Error("matches_expected = false, want true")
	}

	// SIGTERM stops it gracefully with status 0, like github-mcp-server.
	code, err := p.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Errorf("exit code after SIGTERM = %d, want 0", code)
	}
	stderr := p.Stderr()
	for _, want := range []string{"listening on 127.0.0.1:", "POST /mcp", "server stopped gracefully"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, dummyToken) {
		t.Errorf("stderr contains the token:\n%s", stderr)
	}
}

// Command lines that would be a mistake of the hub are rejected.
func TestProcessRejectsUnsafeCommandLines(t *testing.T) {
	exe := fakeupstream.Executable(t)
	tests := []struct {
		name string
		args []string
		env  []string
	}{
		{name: "no subcommand", args: []string{fakeupstream.ChildArg}},
		{name: "stdio mode", args: []string{fakeupstream.ChildArg, "stdio"}},
		// The real server would listen on all interfaces.
		{name: "no listen host", args: []string{fakeupstream.ChildArg, "http", "--port", "0"}},
		{name: "all interfaces", args: fakeupstream.ChildArgs("0.0.0.0", 0)},
		{name: "host name", args: fakeupstream.ChildArgs("localhost", 0)},
		// Filtering belongs in the injected headers, not on the command line.
		{name: "filtering flag", args: append(fakeupstream.ChildArgs("127.0.0.1", 0), "--read-only")},
		{name: "extra argument", args: append(fakeupstream.ChildArgs("127.0.0.1", 0), "extra")},
		{name: "invalid lifetime", args: fakeupstream.ChildArgs("127.0.0.1", 0), env: []string{fakeupstream.EnvMaxLifetime + "=soon"}},
		{name: "relative lock directory", args: fakeupstream.HoldLockArgs("127.0.0.1", 0, "locks")},
		{name: "missing lock directory", args: fakeupstream.HoldLockArgs("127.0.0.1", 0, filepath.Join(t.TempDir(), "missing"))},
		{name: "lock directory flag without a value", args: append(fakeupstream.ChildArgs("127.0.0.1", 0), fakeupstream.HoldLockFlag)},
		{name: "explicit empty lock directory", args: append(fakeupstream.ChildArgs("127.0.0.1", 0), fakeupstream.HoldLockFlag+"=")},
		{name: "empty lock directory from the helper", args: fakeupstream.HoldLockArgs("127.0.0.1", 0, "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// If a command line that should be rejected is accepted, the
			// process serves until it is killed; do not wait for that.
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, tt.args...)
			// Only what the row sets, and the race setting: a setting
			// inherited from the test's environment (an invalid lifetime,
			// say) would also end with status 2, before the check the row
			// is about.
			cmd.Env = raceexit.Env(tt.env)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			_ = cmd.Run()
			if ctx.Err() != nil {
				t.Fatalf("the process did not exit and was killed; stderr: %s", stderr.String())
			}
			if code := cmd.ProcessState.ExitCode(); code != 2 {
				t.Errorf("exit code = %d, want 2; stderr: %s", code, stderr.String())
			}
			// Not 0, so a race would not change the exit code (raceexit).
			raceexit.RequireNoReport(t, "stderr of the fake upstream", stderr.String())
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			if stderr.Len() == 0 {
				t.Error("stderr is empty, want a message")
			}
		})
	}
}

func TestProcessMaxLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fakeupstream.Executable(t), fakeupstream.ChildArgs("127.0.0.1", 0)...)
	// Only the lifetime and the race setting, nothing of the test's
	// environment.
	cmd.Env = raceexit.Env([]string{fakeupstream.EnvMaxLifetime + "=200ms"})
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	_ = cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("the process did not exit and was killed; stderr: %s", stderr.String())
	}
	if code := cmd.ProcessState.ExitCode(); code != 3 {
		t.Errorf("exit code = %d, want 3; stderr: %s", code, stderr.String())
	}
	// Not 0, so a race would not change the exit code (raceexit).
	raceexit.RequireNoReport(t, "stderr of the fake upstream", stderr.String())
}

// lockedProcess is the fake upstream started with -hold-lock, its stderr on
// a pipe that the test can close.
type lockedProcess struct {
	cmd    *exec.Cmd
	url    string
	stderr *os.File // the read end; nil once closed
	done   chan struct{}
}

func startLocked(t *testing.T, dir string) *lockedProcess {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(fakeupstream.Executable(t), fakeupstream.HoldLockArgs("127.0.0.1", 0, dir)...)
	// Nothing of the test's environment; only the race setting for an exit
	// with status 0 (raceexit).
	cmd.Env = raceexit.Env(nil)
	cmd.Stderr = w
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		_ = r.Close()
		t.Fatal(err)
	}
	p := &lockedProcess{cmd: cmd, stderr: r, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.done
		if p.stderr != nil {
			_ = p.stderr.Close()
		}
	})
	// The "listening on" line; reading stops there, the rest of the output
	// stays in the pipe.
	lines := bufio.NewReader(r)
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatalf("the process ended before it was listening: %v", err)
		}
		if _, rest, ok := strings.Cut(strings.TrimSpace(line), "listening on "); ok {
			p.url = "http://" + rest
			return p
		}
	}
}

func (p *lockedProcess) wait(t *testing.T) int {
	t.Helper()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(30 * time.Second):
		t.Fatal("the process did not exit")
		return 0
	}
}

func holdsLock(t *testing.T, dir string, pid int) bool {
	t.Helper()
	held, err := fakeupstream.HoldsLock(dir, pid)
	if err != nil {
		t.Fatal(err)
	}
	return held
}

// With -hold-lock the process holds DIR/<pid>.lock from before it listens
// until it ends, survives a closed stderr, and stops when DIR/stop appears.
func TestProcessHoldLock(t *testing.T) {
	dir := t.TempDir()
	p := startLocked(t, dir)
	pid := p.cmd.Process.Pid
	if !holdsLock(t, dir, pid) {
		t.Fatal("the lock is free while the process listens")
	}

	// Nobody reads its output any more, as after a kill of the hub. Every
	// request writes a line of log to stderr.
	_ = p.stderr.Close()
	p.stderr = nil
	for range 3 {
		if r := do(t, http.MethodPost, p.url+"/mcp", initializeMsg, "Authorization", dummyAuth); r.status != http.StatusOK {
			t.Fatalf("initialize after stderr was closed: status = %d", r.status)
		}
	}
	select {
	case <-p.done:
		t.Fatalf("the process ended after its stderr was closed: %v", p.cmd.ProcessState)
	default:
	}
	if !holdsLock(t, dir, pid) {
		t.Fatal("the lock is free while the process serves")
	}

	if err := fakeupstream.RequestStop(dir); err != nil {
		t.Fatal(err)
	}
	if code := p.wait(t); code != 0 {
		t.Errorf("exit code after the stop file = %d, want 0", code)
	}
	if holdsLock(t, dir, pid) {
		t.Error("the lock is still held after the process ended")
	}
	if _, err := os.Stat(fakeupstream.LockPath(dir, pid)); err != nil {
		t.Errorf("the lock file: %v, want it kept", err)
	}
}

// SIGTERM still stops a process with -hold-lock, and frees its lock; two
// processes in one directory hold separate locks.
func TestProcessHoldLockSIGTERM(t *testing.T) {
	dir := t.TempDir()
	a, b := startLocked(t, dir), startLocked(t, dir)
	if err := a.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := a.wait(t); code != 0 {
		t.Errorf("exit code after SIGTERM = %d, want 0", code)
	}
	if holdsLock(t, dir, a.cmd.Process.Pid) {
		t.Error("the lock of the stopped process is still held")
	}
	if !holdsLock(t, dir, b.cmd.Process.Pid) {
		t.Error("the lock of the other process is free")
	}
	// A pid without a lock file is a mistake of the test, not an ended
	// process.
	if _, err := fakeupstream.HoldsLock(dir, 1); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("HoldsLock of a pid without a file: %v, want fs.ErrNotExist", err)
	}
	if err := fakeupstream.RequestStop(dir); err != nil {
		t.Fatal(err)
	}
	if code := b.wait(t); code != 0 {
		t.Errorf("exit code after the stop file = %d, want 0", code)
	}
}
