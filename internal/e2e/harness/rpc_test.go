package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
)

// relayPipe is the far end of a Client: a fake relay that reads the
// requests and writes the lines that the test gives it.
type relayPipe struct {
	t    *testing.T
	c    *Client
	in   *io.PipeReader
	reqs *bufio.Reader
	out  *io.PipeWriter
}

// testGuard is how long a wait of the tests may take before the test fails
// instead of holding the suite. No test passes because of it: a run that
// works never waits that long.
const testGuard = 30 * time.Second

func newRelayPipe(t *testing.T) *relayPipe {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	closeBoth := func() { _ = outW.Close(); _ = inR.Close() }
	// A client that waits for ever, or that does not read, would hold the
	// test: the end of both pipes frees every wait on them.
	guard := time.AfterFunc(testGuard, func() {
		t.Error("the client and the fake relay wait for each other")
		closeBoth()
	})
	t.Cleanup(func() { guard.Stop(); closeBoth() })
	return &relayPipe{t: t, c: NewClient(outR, inW), in: inR, reqs: bufio.NewReader(inR), out: outW}
}

// holdAnswer sends a ping to the client and returns once the client is in
// the middle of writing its answer: it stays there until the test reads the
// rest (the pipe has no buffer). The request of the client must have been
// read.
func (p *relayPipe) holdAnswer() {
	p.t.Helper()
	p.write(`{"jsonrpc":"2.0","id":"hold","method":"ping"}`)
	if _, err := io.ReadFull(p.in, make([]byte, 1)); err != nil {
		p.t.Fatalf("reading the start of the answer to ping: %v", err)
	}
}

// settle returns once the reader of the client has handled every line
// written before: it reads the next line (a notification, which it drops)
// only then.
func (p *relayPipe) settle() {
	p.write(`{"jsonrpc":"2.0","method":"notifications/message","params":{}}`)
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

// TestClientServerRequestID: a request of the server whose id is neither a
// string nor a number is not a message that the client reads: it ends the
// request that waits, and nothing is sent back, the id least of all (S3 of
// the second review).
func TestClientServerRequestID(t *testing.T) {
	for _, id := range []string{`true`, `false`, `null`, `{"a":1}`, `[1]`} {
		for _, method := range []string{"ping", "roots/list"} {
			p := newRelayPipe(t)
			done := make(chan error, 1)
			go func() {
				_, err := p.c.CallTool(context.Background(), "issue_read", nil)
				done <- err
			}()
			own, _ := json.Marshal(p.request()["id"])
			back := make(chan string, 1)
			go func() {
				line, _ := p.reqs.ReadString('\n')
				back <- line
			}()
			// The answer to the request comes after it: a client that took the
			// request of the server would go on to it.
			p.write(`{"jsonrpc":"2.0","id":`+id+`,"method":"`+method+`"}`,
				`{"jsonrpc":"2.0","id":`+string(own)+`,"result":{}}`)
			if err := <-done; !errors.Is(err, errEnvelope) {
				t.Errorf("%s with the id %s: CallTool = %v, want errEnvelope", method, id, err)
			}
			_ = p.in.Close()
			if line := <-back; line != "" {
				t.Errorf("%s with the id %s: the client sent %q", method, id, line)
			}
		}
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
		// The bound of the exponent is the one of internal/relay.
		"0e1001": 0, "0e1000000000": 0, "0e-1000000000": 0, "1" + strings.Repeat("0", 1001) + "e-1001": 1,
	} {
		if got, ok := exactInt(json.RawMessage(in)); !ok || got != want {
			t.Errorf("exactInt(%s) = %d, %t; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{
		"1.0000000000000001", "-32602.000000000001", "1e-1", "0.5", "1e1001", "1e19", "1e1000000000", "0e1000000001", "0e-1000000001",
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

// TestClientFloodedInFlight: when the answer to the request that is out is
// the line that the reader drops, the request has no answer: it is not a
// timeout, and the write is remembered as one that GitHub may have applied.
// A write that is asked for after it is not sent, and not remembered (M4 of
// the second review).
func TestClientFloodedInFlight(t *testing.T) {
	p := newRelayPipe(t)
	w := testWaiter(time.Hour)
	w.term = io.Discard
	caller := &echoCaller{inner: p.c, log: &answerLog{}, wait: w}
	comment := map[string]any{argIssueNumber: 5}
	done := make(chan error, 1)
	go func() {
		_, err := caller.CallTool(context.Background(), "add_issue_comment", comment)
		done <- err
	}()
	id, _ := json.Marshal(p.request()["id"])
	p.holdAnswer()
	for range queueLines {
		p.write(`{"jsonrpc":"2.0","id":"more","method":"ping"}`)
	}
	p.write(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":{}}`)
	p.settle()
	go func() { _, _ = io.Copy(io.Discard, p.reqs) }()
	if err := <-done; !errors.Is(err, errFlooded) {
		t.Fatalf("CallTool = %v, want errFlooded", err)
	}
	if !w.unanswered.Load() || w.timedOut.Load() {
		t.Errorf("unanswered %t, timed out %t; want a request without an answer that is no timeout", w.unanswered.Load(), w.timedOut.Load())
	}
	if p.c.Usable() {
		t.Error("the client is usable after it dropped a line")
	}
	if _, err := caller.CallTool(context.Background(), "add_issue_comment", comment); !errors.Is(err, errFlooded) {
		t.Errorf("CallTool after the flood = %v, want errFlooded", err)
	}
	if late := w.lateWrites(); len(late) != 1 || late[0].number != 5 || late[0].tool != "add_issue_comment" {
		t.Errorf("writes without an answer = %+v, want the one that was sent", late)
	}
}

// TestClientDeadlineAtReceipt: an answer that is taken once the deadline of
// its request has passed is no answer, even when both are there when the
// client looks: here, the client is held in its answer to a ping while the
// answer comes and the deadline passes (M5 of the second review). select
// takes one of the two at random: the rounds make a client that looks at the
// deadline only there fail.
func TestClientDeadlineAtReceipt(t *testing.T) {
	for range 64 {
		p := newRelayPipe(t)
		w := newWaiter(time.Hour, time.Hour)
		w.term = io.Discard
		var end context.CancelCauseFunc
		w.withDeadline = func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancelCause(ctx)
			end = cancel
			return ctx, func() { cancel(context.Canceled) }
		}
		caller := &echoCaller{inner: p.c, log: &answerLog{}, wait: w}
		done := make(chan error, 1)
		go func() {
			_, err := caller.CallTool(context.Background(), "add_issue_comment", map[string]any{argIssueNumber: 5})
			done <- err
		}()
		id, _ := json.Marshal(p.request()["id"])
		p.holdAnswer()
		p.write(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":{}}`)
		p.settle()
		end(errDeadline)
		if _, err := p.reqs.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, errTimeout) || !w.timedOut.Load() || len(w.lateWrites()) != 1 {
			t.Fatalf("CallTool = %v, timed out %t, %d writes without an answer; want a timeout", err, w.timedOut.Load(), len(w.lateWrites()))
		}
	}
}

// TestWriteDeadline: a write to the relay has the time that is left of its
// request, at most writeTimeout.
func TestWriteDeadline(t *testing.T) {
	now := time.Now()
	if got := writeDeadline(context.Background(), now); !got.Equal(now.Add(writeTimeout)) {
		t.Errorf("writeDeadline without a deadline = %s after now", got.Sub(now))
	}
	for left, want := range map[time.Duration]time.Duration{time.Second: time.Second, -time.Second: -time.Second, time.Hour: writeTimeout} {
		ctx, cancel := context.WithDeadline(context.Background(), now.Add(left))
		if got := writeDeadline(ctx, now); !got.Equal(now.Add(want)) {
			t.Errorf("writeDeadline with %s left = %s after now, want %s", left, got.Sub(now), want)
		}
		cancel()
	}
}

// TestClientLateAnswerAfterAnotherLine: a request that another line ended
// may still be answered: the next request (of the recovery) skips that
// answer, and gets its own.
func TestClientLateAnswerAfterAnotherLine(t *testing.T) {
	p := newRelayPipe(t)
	if _, err := p.call(`not JSON`); !errors.Is(err, errEnvelope) {
		t.Fatalf("CallTool = %v, want errEnvelope", err)
	}
	if !p.c.Usable() {
		t.Error("the client is not usable after a line that it could not read")
	}
	got, err := p.call(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"late"}]}}`,
		`{"jsonrpc":"2.0","id":ID,"result":{"content":[{"type":"text","text":"own"}]}}`)
	if err != nil || got.Text != "own" {
		t.Fatalf("CallTool = %+v, %v; want its own answer", got, err)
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
	if p.c.Usable() {
		t.Error("the client is usable after the end of the relay")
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

// TestClientListToolsError: the error of tools/list is errRPC and tells, in
// fixed words, whether it is one that the relay made itself.
func TestClientListToolsError(t *testing.T) {
	const hubError = `"code":-32603,"message":"mcp-repo-relay: the hub could not pass on the request"`
	for _, tt := range []struct{ answer, want string }{
		{`"error":{` + hubError + `,"data":{"source":"mcp-repo-relay","reason":"hub_error","http_status":502,"relay_error":"upstream_unreachable"}}`, "answered-error:hub_error:upstream_unreachable"},
		{`"error":{` + hubError + `}`, "answered-error:hub_error"},
		{`"error":{` + hubError + `,"data":{"relay_error":"` + dummyWord + `"}}`, "answered-error:hub_error"},
		{`"error":{` + hubError + `,"data":null}`, "answered-error:hub_error"},
		{`"error":{"code":-32603,"message":"mcp-repo-relay: the hub is not available"}`, "answered-error:hub_unavailable"},
		{`"error":{"code":-32000,"message":"mcp-repo-relay: the hub is not available"}`, "answered-error:other"},
		{`"error":{"code":-32603,"message":"` + dummyWord + `","data":{"source":"mcp-repo-relay","reason":"hub_error"}}`, "answered-error:other"},
		{`"result":{},"error":{` + hubError + `}`, "answered-error:other"},
		{`"error":null`, "answered-error:other"},
	} {
		p := newRelayPipe(t)
		done := make(chan error, 1)
		go func() { _, err := p.c.ListTools(context.Background()); done <- err }()
		p.request()
		go p.write(`{"jsonrpc":"2.0","id":1,` + tt.answer + `}`)
		err := <-done
		if !errors.Is(err, errRPC) || err.Error() != errRPC.Error() || answeredError(err).String() != tt.want {
			t.Errorf("ListTools with %s = %v (%s), want errRPC (%s)", tt.answer, err, answeredError(err), tt.want)
		}
	}
}

// TestRelayErrors: relayErrors and the words of package e2e are those of the
// relay and the hub. The relay does not export its own: its source is read.
func TestRelayErrors(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "relay", "errors.go"))
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`(?m)^\t(reason[A-Z]\w*)\s+= "([a-z_]+)"$`).FindAllStringSubmatch(string(src), -1)
	if len(names) != len(relayErrors) {
		t.Errorf("the relay has %d reasons, want the %d of relayErrors", len(names), len(relayErrors))
	}
	for _, n := range names {
		want, ok := relayErrors[n[2]]
		m := regexp.MustCompile(`(?m)^\t` + n[1] + `:\s+"([^"]+)",$`).FindStringSubmatch(string(src))
		if !ok || m == nil || m[1] != want.Message {
			t.Errorf("the message of %s is not the one of the relay", n[2])
		}
		if got := e2e.ExtraAnsweredError(n[2], "").String(); got != "answered-error:"+n[2] {
			t.Errorf("package e2e does not know the reason %s", n[2])
		}
	}
	for name, code := range map[string]int{"codeParseError": -32700, "codeInvalidRequest": -32600, "codeInternalError": -32603} {
		if !regexp.MustCompile(`(?m)^\t` + name + `\s+= ` + strconv.Itoa(code) + `$`).Match(src) {
			t.Errorf("%s of the relay is not %d", name, code)
		}
	}
	for _, c := range []string{hub.CodeNotFound, hub.CodeMethodNotAllowed, hub.CodeUnsupportedEncoding, hub.CodeRequestTooLarge, hub.CodeBadRequest,
		hub.CodeUpstreamUnreachable, hub.CodeShuttingDown, hub.CodeUpstreamExited, hub.CodeUpstreamNotVerified} {
		if got := e2e.ExtraAnsweredError("hub_error", c).String(); got != "answered-error:hub_error:"+c {
			t.Errorf("package e2e does not know the code %s", c)
		}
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
