package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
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

func TestClientSkipsServerMessages(t *testing.T) {
	p := newRelayPipe(t)
	got, err := p.call(
		`{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info"}}`,
		`{"jsonrpc":"2.0","id":"s1","method":"ping"}`,
		`{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"ok"}]}}`,
	)
	if err != nil || got.Text != "ok" || !got.HasResult {
		t.Fatalf("CallTool = %+v, %v; want the answer after the messages of the server", got, err)
	}
}

func TestClientIDByValue(t *testing.T) {
	p := newRelayPipe(t)
	got, err := p.call(`{"jsonrpc":"2.0","id":ID.0,"result":{}}`)
	if err != nil || !got.HasResult {
		t.Fatalf("CallTool = %+v, %v; want the answer with the id 1.0", got, err)
	}
}

func TestClientRefusesOtherLines(t *testing.T) {
	tests := []struct{ name, line string }{
		{"other id", `{"jsonrpc":"2.0","id":99,"result":{}}`},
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
}

func TestClientWriteFails(t *testing.T) {
	inR, inW := io.Pipe()
	_ = inR.Close()
	c := NewClient(strings.NewReader(""), inW)
	if _, err := c.CallTool(context.Background(), "x", nil); !errors.Is(err, errRelayWrite) {
		t.Fatalf("CallTool = %v, want errRelayWrite", err)
	}
}
