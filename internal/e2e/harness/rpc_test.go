package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// relayPipe is the far end of a Client: a fake relay that reads the
// requests and writes the lines that the test gives it.
type relayPipe struct {
	t    *testing.T
	c    *Client
	reqs *bufio.Reader
	out  *io.PipeWriter
}

func newRelayPipe(t *testing.T) *relayPipe {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	t.Cleanup(func() { _ = outW.Close(); _ = inR.Close() })
	return &relayPipe{t: t, c: NewClient(outR, inW), reqs: bufio.NewReader(inR), out: outW}
}

// request reads the next request of the client.
func (p *relayPipe) request() map[string]any {
	p.t.Helper()
	line, err := p.reqs.ReadString('\n')
	if err != nil {
		p.t.Errorf("reading the request: %v", err)
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		p.t.Errorf("the request is not JSON: %v", err)
	}
	return m
}

// write writes lines as the relay.
func (p *relayPipe) write(lines ...string) {
	for _, l := range lines {
		if _, err := io.WriteString(p.out, l+"\n"); err != nil {
			p.t.Errorf("writing a line: %v", err)
		}
	}
}

// call sends tools/call in a goroutine, answers it with lines (the id of the
// request replaces ID in them), and returns what CallTool returned.
func (p *relayPipe) call(lines ...string) (e2e.Reply, error) {
	type result struct {
		r   e2e.Reply
		err error
	}
	done := make(chan result, 1)
	go func() {
		r, err := p.c.CallTool(context.Background(), "issue_read", map[string]any{"method": "get"})
		done <- result{r, err}
	}()
	req := p.request()
	id, _ := json.Marshal(req["id"])
	for i := range lines {
		lines[i] = strings.ReplaceAll(lines[i], "ID", string(id))
	}
	go p.write(lines...)
	select {
	case res := <-done:
		return res.r, res.err
	case <-time.After(10 * time.Second):
		p.t.Fatal("CallTool did not return")
	}
	return e2e.Reply{}, nil
}

func TestReplyOfEnvelope(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	tests := []struct {
		name string
		line string
		want e2e.Reply
	}{
		{"text", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}}`, e2e.Reply{HasResult: true, Text: "ab"}},
		{"tool error", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"failed"}],"isError":true}}`, e2e.Reply{HasResult: true, IsError: true, Text: "failed"}},
		{"empty result", `{"jsonrpc":"2.0","id":ID,"result":{}}`, e2e.Reply{HasResult: true}},
		{"empty content", `{"jsonrpc":"2.0","id":ID,"result":{"content":[]}}`, e2e.Reply{HasResult: true}},
		{"null result", `{"jsonrpc":"2.0","id":ID,"result":null}`, e2e.Reply{HasResult: true, IsError: true}},
		{"result not an object", `{"jsonrpc":"2.0","id":ID,"result":[1]}`, e2e.Reply{HasResult: true, IsError: true}},
		{"part not text", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"image","data":"x"}]}}`, e2e.Reply{HasResult: true, IsError: true}},
		{"isError not bool", `{"jsonrpc":"2.0","id":ID,"result":{"content":[],"isError":"yes"}}`, e2e.Reply{HasResult: true, IsError: true}},
		{"rpc error", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602,"message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{Code: -32602, Message: "bad"}}},
		{"rpc error not an object", `{"jsonrpc":"2.0","id":ID,"error":"x"}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"error and result", `{"jsonrpc":"2.0","id":ID,"error":{"code":-1,"message":"m"},"result":{}}`, e2e.Reply{RPCError: &e2e.RPCError{Code: -1, Message: "m"}, HasResult: true}},
		{"rpc error code spelled 1.0", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602.0,"message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{Code: -32602, Message: "bad"}}},
		// F-3: a code that is not an exact integer, or a message that is not
		// a string, is an empty error, which no expectation takes.
		{"rpc error code rounds", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602.000000000001,"message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"rpc error code fraction", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602.5,"message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"rpc error code string", `{"jsonrpc":"2.0","id":ID,"error":{"code":"-32602","message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"rpc error code huge exponent", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602e100000,"message":"bad"}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"rpc error message null", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602,"message":null}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"rpc error no message", `{"jsonrpc":"2.0","id":ID,"error":{"code":-32602}}`, e2e.Reply{RPCError: &e2e.RPCError{}}},
		{"text null", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":null}]}}`, e2e.Reply{HasResult: true, IsError: true}},
		{"type null", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":null,"text":"a"}]}}`, e2e.Reply{HasResult: true, IsError: true}},
		{"long line", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"` + long + `"}]}}`, e2e.Reply{HasResult: true, Text: long}},
		{"other members", `{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"a","annotations":{}}],"structuredContent":{"x":1},"_meta":{}}}`, e2e.Reply{HasResult: true, Text: "a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newRelayPipe(t)
			got, err := p.call(tt.line)
			if err != nil {
				t.Fatalf("CallTool error = %v", err)
			}
			if got.HasResult != tt.want.HasResult || got.IsError != tt.want.IsError || got.Text != tt.want.Text {
				t.Errorf("Reply = {HasResult %t IsError %t Text %d bytes}, want {%t %t %d bytes}", got.HasResult, got.IsError, len(got.Text), tt.want.HasResult, tt.want.IsError, len(tt.want.Text))
			}
			if (got.RPCError == nil) != (tt.want.RPCError == nil) || (got.RPCError != nil && *got.RPCError != *tt.want.RPCError) {
				t.Errorf("RPCError = %+v, want %+v", got.RPCError, tt.want.RPCError)
			}
		})
	}
}

// TestClientAnswersServerRequests: the client drops the notifications of the
// server, answers ping with an empty result and any other request with
// "method not found", with the id as the server wrote it, and then takes the
// answer to its own request (G-3).
func TestClientAnswersServerRequests(t *testing.T) {
	p := newRelayPipe(t)
	type result struct {
		r   e2e.Reply
		err error
	}
	done := make(chan result, 1)
	go func() {
		r, err := p.c.CallTool(context.Background(), "issue_read", nil)
		done <- result{r, err}
	}()
	id, _ := json.Marshal(p.request()["id"])
	go p.write(
		`{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info"}}`,
		`{"jsonrpc":"2.0","id":"s1","method":"ping"}`,
		`{"jsonrpc":"2.0","id":7.0,"method":"roots/list","params":{}}`,
		`{"jsonrpc":"2.0","id":`+string(id)+`,"result":{"content":[{"type":"text","text":"ok"}]}}`,
	)
	ping := p.request()
	if ping["id"] != "s1" || ping["jsonrpc"] != "2.0" || ping["error"] != nil {
		t.Errorf("answer to ping = %v", ping)
	}
	if r, ok := ping["result"].(map[string]any); !ok || len(r) != 0 {
		t.Errorf("result of the answer to ping = %v, want {}", ping["result"])
	}
	other := p.request()
	e, _ := other["error"].(map[string]any)
	if other["id"] != 7.0 || e["code"] != float64(codeMethodNotFound) || other["result"] != nil {
		t.Errorf("answer to roots/list = %v, want method not found", other)
	}
	if res := <-done; res.err != nil || res.r.Text != "ok" || !res.r.HasResult {
		t.Fatalf("CallTool = %+v, %v; want the answer after the messages of the server", res.r, res.err)
	}
}

// TestClientIDByValue: the ids are compared by their exact value (F-3).
func TestClientIDByValue(t *testing.T) {
	for _, form := range []string{`ID.0`, `ID0e-1`, `IDe0`, `ID.00E+0`} {
		p := newRelayPipe(t)
		got, err := p.call(`{"jsonrpc":"2.0","id":` + form + `,"result":{}}`)
		if err != nil || !got.HasResult {
			t.Errorf("CallTool with the id %s = %+v, %v; want the answer", form, got, err)
		}
	}
}

// TestExactInt: a number is an integer only when its exact decimal value is
// one, and fits an int64 (F-3).
func TestExactInt(t *testing.T) {
	for in, want := range map[string]int64{
		"1": 1, "1.0": 1, "10e-1": 1, "1E0": 1, "1e+0": 1, "-0": 0, "0.0": 0, "0e5": 0,
		"-32602": -32602, "-32602.0": -32602, "-3260.2e1": -32602, "\t7\n": 7,
		"9223372036854775807": 9223372036854775807, "-9223372036854775808": -9223372036854775808,
	} {
		if got, ok := exactInt(json.RawMessage(in)); !ok || got != want {
			t.Errorf("exactInt(%s) = %d, %t; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{
		"1.0000000000000001", "-32602.000000000001", "1e-1", "0.5", "1e1001", "1e19",
		"9223372036854775808", "-9223372036854775809", `"1"`, "null", "true", "01", "1.", "+1", ".5", "", "1 2", "[1]",
	} {
		if got, ok := exactInt(json.RawMessage(in)); ok {
			t.Errorf("exactInt(%s) = %d, want no integer", in, got)
		}
	}
}

// TestClientNotificationsDoNotFlood: the reader drops the notifications
// itself, however many come between two requests (F-6).
func TestClientNotificationsDoNotFlood(t *testing.T) {
	p := newRelayPipe(t)
	lines := make([]string, 0, 4*queueLines)
	for range 4 * queueLines {
		lines = append(lines, `{"jsonrpc":"2.0","method":"notifications/progress","params":{}}`)
	}
	p.write(lines...)
	if got, err := p.call(`{"jsonrpc":"2.0","id":ID,"result":{}}`); err != nil || !got.HasResult {
		t.Fatalf("CallTool after the notifications = %+v, %v", got, err)
	}
}

// TestClientFlooded: when more lines come than the client keeps while no
// request reads them, the reader goes on reading (the relay is not held on
// its writes), and the client sends no request again (F-6).
func TestClientFlooded(t *testing.T) {
	p := newRelayPipe(t)
	lines := make([]string, 0, 2*queueLines)
	for i := range 2 * queueLines {
		lines = append(lines, `{"jsonrpc":"2.0","id":`+strconv.Itoa(1000+i)+`,"result":{}}`)
	}
	// p.write returns only when the reader has read every line.
	p.write(lines...)
	p.write(`{"jsonrpc":"2.0","id":5000,"result":{}}`)
	// Nobody reads the requests: a CallTool that wrote one would not return.
	if _, err := p.c.CallTool(context.Background(), "x", nil); !errors.Is(err, errFlooded) {
		t.Fatalf("CallTool = %v, want errFlooded", err)
	}
}

func TestClientRefusesOtherLines(t *testing.T) {
	tests := []struct{ name, line string }{
		{"other id", `{"jsonrpc":"2.0","id":99,"result":{}}`},
		{"id that rounds", `{"jsonrpc":"2.0","id":ID.0000000000000001,"result":{}}`},
		{"id with a fraction", `{"jsonrpc":"2.0","id":ID.5,"result":{}}`},
		{"id with a huge exponent", `{"jsonrpc":"2.0","id":IDe100000,"result":{}}`},
		{"method not a string", `{"jsonrpc":"2.0","id":ID,"method":1}`},
		{"string id", `{"jsonrpc":"2.0","id":"ID","result":{}}`},
		{"null id", `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse"}}`},
		{"no id", `{"jsonrpc":"2.0","result":{}}`},
		{"neither error nor result", `{"jsonrpc":"2.0","id":ID}`},
		{"batch", `[{"jsonrpc":"2.0","id":ID,"result":{}}]`},
		{"not JSON", `secret text of the relay`},
		{"two objects", `{"jsonrpc":"2.0","id":ID,"result":{}} {}`},
		{"duplicate member", `{"jsonrpc":"2.0","id":ID,"result":{},"result":{}}`},
		{"other case", `{"jsonrpc":"2.0","Id":ID,"Result":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newRelayPipe(t)
			got, err := p.call(tt.line)
			if !errors.Is(err, errEnvelope) {
				t.Fatalf("CallTool = %+v, %v; want errEnvelope", got, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "99") {
				t.Errorf("the error quotes the line: %q", err)
			}
		})
	}
}

func TestClientRelayEnds(t *testing.T) {
	p := newRelayPipe(t)
	done := make(chan error, 1)
	go func() {
		_, err := p.c.CallTool(context.Background(), "x", nil)
		done <- err
	}()
	p.request()
	// A cut line (no line break) is not a message.
	_, _ = io.WriteString(p.out, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	_ = p.out.Close()
	if err := <-done; !errors.Is(err, errRelayClosed) {
		t.Fatalf("CallTool = %v, want errRelayClosed", err)
	}
}

func TestReadLineLimit(t *testing.T) {
	const limit = 100 << 10
	ok := strings.Repeat("a", limit)
	br := bufio.NewReaderSize(strings.NewReader(ok+"\r\n"+ok+"b\n"), 4<<10)
	if line, err := readLine(br, limit); err != nil || string(line) != ok {
		t.Fatalf("readLine of a line at the limit = %d bytes, %v", len(line), err)
	}
	if line, err := readLine(br, limit); !errors.Is(err, errEnvelope) || line != nil {
		t.Fatalf("readLine of a line over the limit = %d bytes, %v; want errEnvelope", len(line), err)
	}
}

func TestClientCanceledThenLateAnswer(t *testing.T) {
	p := newRelayPipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.c.CallTool(ctx, "x", nil)
		done <- err
	}()
	p.request()
	cancel()
	if err := <-done; !errors.Is(err, errCanceled) {
		t.Fatalf("CallTool = %v, want errCanceled", err)
	}
	// The late answer to request 1 is skipped; request 2 gets its own.
	got, err := p.call(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"late"}]}}`,
		`{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"own"}]}}`)
	if err != nil || got.Text != "own" {
		t.Fatalf("CallTool = %+v, %v; want its own answer", got, err)
	}
}

func TestClientInitializeAndListTools(t *testing.T) {
	p := newRelayPipe(t)
	done := make(chan error, 1)
	go func() { done <- p.c.Initialize(context.Background()) }()
	req := p.request()
	if req["method"] != "initialize" || req["jsonrpc"] != "2.0" {
		t.Fatalf("first request = %v, want initialize", req)
	}
	params, _ := req["params"].(map[string]any)
	if params["protocolVersion"] != clientProtocolVersion {
		t.Errorf("protocolVersion = %v", params["protocolVersion"])
	}
	go p.write(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{},"serverInfo":{"name":"s","version":"1"}}}`)
	if n := p.request(); n["method"] != "notifications/initialized" || n["id"] != nil {
		t.Errorf("after initialize = %v, want the initialized notification", n)
	}
	if err := <-done; err != nil {
		t.Fatalf("Initialize = %v", err)
	}

	list := make(chan []byte, 1)
	go func() {
		b, err := p.c.ListTools(context.Background())
		if err != nil {
			t.Errorf("ListTools = %v", err)
		}
		list <- b
	}()
	if r := p.request(); r["method"] != "tools/list" {
		t.Fatalf("request = %v, want tools/list", r)
	}
	go p.write(`{"jsonrpc":"2.0","id":2,"result":{"tools":[],"nextCursor":"n"}}`)
	if got := string(<-list); got != `{"tools":[],"nextCursor":"n"}` {
		t.Errorf("ListTools = %s, want the result as it came", got)
	}
}

func TestClientInitializeRefused(t *testing.T) {
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"m"}}`,
		`{"jsonrpc":"2.0","id":1,"result":null}`,
		`{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":1,"message":"m"}}`,
	} {
		p := newRelayPipe(t)
		done := make(chan error, 1)
		go func() { done <- p.c.Initialize(context.Background()) }()
		p.request()
		go p.write(line)
		if err := <-done; !errors.Is(err, errRPC) {
			t.Errorf("Initialize with %s = %v, want errRPC", line, err)
		}
	}
	// G-3: the client speaks only the version that it sent.
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":null,"capabilities":{}}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"capabilities":{}}}`,
	} {
		p := newRelayPipe(t)
		done := make(chan error, 1)
		go func() { done <- p.c.Initialize(context.Background()) }()
		p.request()
		go p.write(line)
		if err := <-done; !errors.Is(err, errProtocolVersion) {
			t.Errorf("Initialize with %s = %v, want errProtocolVersion", line, err)
		}
	}
}

func TestClientWriteFails(t *testing.T) {
	inR, inW := io.Pipe()
	_ = inR.Close()
	c := NewClient(strings.NewReader(""), inW)
	if _, err := c.CallTool(context.Background(), "x", nil); !errors.Is(err, errRelayWrite) {
		t.Fatalf("CallTool = %v, want errRelayWrite", err)
	}
}
