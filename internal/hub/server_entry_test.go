package hub

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Tests of the refusals before the body is read (B8 = H1,
// docs/dev/design/m2-relay/ §13.3; docs/dev/investigation/m1-hub-entry-refusals.md,
// case (b)): a refused request with a body gets Connection: close, so that a
// client that stops in the middle of its body still gets the answer; a
// refused request without a body keeps its connection.

// entryRefusal is one refusal on entry, and the hub that makes it.
type entryRefusal struct {
	name   string
	state  string // "", "draining", "exited" or "not verified": see entryHubs
	method string
	path   string
	header []string // more header lines
	status int
	code   string
}

var entryRefusals = []entryRefusal{
	{name: "404", method: "POST", path: "/other", status: http.StatusNotFound, code: CodeNotFound},
	{name: "405 health", method: "POST", path: HealthPath, status: http.StatusMethodNotAllowed, code: CodeMethodNotAllowed},
	{name: "405 mcp", method: "PUT", path: MCPPath, status: http.StatusMethodNotAllowed, code: CodeMethodNotAllowed},
	{name: "415", method: "POST", path: MCPPath, header: []string{"Content-Encoding: gzip"}, status: http.StatusUnsupportedMediaType, code: CodeUnsupportedEncoding},
	{name: "503 shutting_down", state: "draining", method: "POST", path: MCPPath, status: http.StatusServiceUnavailable, code: CodeShuttingDown},
	{name: "503 upstream_exited", state: "exited", method: "POST", path: MCPPath, status: http.StatusServiceUnavailable, code: CodeUpstreamExited},
	{name: "502 upstream_not_verified", state: "not verified", method: "POST", path: MCPPath, status: http.StatusBadGateway, code: CodeUpstreamNotVerified},
}

// entryHubs starts one hub for each state of entryRefusals, in front of an
// upstream that must never get a request.
func entryHubs(t *testing.T) map[string]*testHub {
	t.Helper()
	up := startUpstream(t, nil)
	t.Cleanup(func() {
		if n := len(up.requests()); n != 0 {
			t.Errorf("%d refused requests reached the upstream, want 0", n)
		}
	})
	exited := make(chan struct{})
	close(exited)
	hubs := map[string]*testHub{
		"":             startHub(t, up.URL, nil),
		"draining":     startHub(t, up.URL, nil),
		"exited":       startHub(t, up.URL, func(o *ServerOptions) { o.UpstreamDone = exited }),
		"not verified": startHub(t, up.URL, nil),
	}
	hubs["draining"].Server.Drain(context.Background())
	hubs["not verified"].Server.notVerified()
	return hubs
}

// TestEntryRefusalStalledBody: the client announces a body and stops in the
// middle of it (100 KiB announced, 10 KiB sent; or chunked, without the last
// chunk). The refusal must arrive with Connection: close. Without the close,
// net/http reads the rest of the body before it writes the answer, and the
// read here runs into the deadline of the connection (testTimeout).
func TestEntryRefusalStalledBody(t *testing.T) {
	hubs := entryHubs(t)
	bodies := map[string]func(e entryRefusal) string{
		"Content-Length": func(e entryRefusal) string {
			head := rawRequest(e.method, e.path, "", append(e.header, "Content-Type: application/json", "Content-Length: 102400")...)
			return head + strings.Repeat("x", 10<<10)
		},
		"chunked": func(e entryRefusal) string {
			head := rawRequest(e.method, e.path, "", append(e.header, "Content-Type: application/json", "Transfer-Encoding: chunked")...)
			return head + "400\r\n" + strings.Repeat("x", 1<<10) + "\r\n"
		},
	}
	for _, e := range entryRefusals {
		for form, request := range bodies {
			t.Run(e.name+"/"+form, func(t *testing.T) {
				r := hubs[e.state].raw(t, request(e))
				if r.Status != e.status || r.relayError(t) != e.code {
					t.Errorf("status %d, X-Relay-Error %q; want %d and %q", r.Status, r.Header.Get(RelayErrorHeader), e.status, e.code)
				}
				if !r.Close {
					t.Error("no Connection: close, want the connection closed after the refusal of a request with a body")
				}
			})
		}
	}
}

// TestEntryRefusalNoBody: a refused request without a body keeps its
// connection: no Connection: close, and the next request on the same
// connection is answered.
func TestEntryRefusalNoBody(t *testing.T) {
	hubs := entryHubs(t)
	for _, e := range entryRefusals {
		t.Run(e.name, func(t *testing.T) {
			h := hubs[e.state]
			conn := h.dial(t)
			br := bufio.NewReader(conn)
			send := func(request string) reply {
				t.Helper()
				if _, err := io.WriteString(conn, request); err != nil {
					t.Fatalf("write the request: %v", err)
				}
				method, _, _ := strings.Cut(request, " ")
				return readReply(t, br, method)
			}

			r := send(rawRequest(e.method, e.path, "", e.header...))
			if r.Status != e.status || r.relayError(t) != e.code {
				t.Errorf("status %d, X-Relay-Error %q; want %d and %q", r.Status, r.Header.Get(RelayErrorHeader), e.status, e.code)
			}
			if r.Close {
				t.Error("Connection: close on the refusal of a request without a body, want the connection kept")
			}
			// The same connection still serves (the health is 503 while
			// draining or after the upstream exited).
			if next := send(rawRequest("GET", HealthPath, "")); next.Status != http.StatusOK && next.Status != http.StatusServiceUnavailable {
				t.Errorf("the next request on the connection: status %d, want the health", next.Status)
			}
		})
	}
}
