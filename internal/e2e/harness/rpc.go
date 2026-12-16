package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// This file is the MCP client of the harness: JSON-RPC 2.0 over the stdio of
// one relay, one message per line (the relay writes only MCP messages to its
// stdout, README §15). It turns the envelope of an answer into a [Reply]
// (caller.go) and nothing more: it does not read the text of a result, and
// it never writes what a server sent to a record, a log or an error. It starts
// nothing: the files with the e2e tag start the relay and hand its pipes to
// NewClient.
//
// The envelope (MCP, the JSON-RPC 2.0 of README §15 and docs/design/
// m2-relay.md §6.1, as internal/relay reads it):
//
//   - a message with a "method" member and no "id" is a notification of the
//     server: the reader drops it;
//   - a message with a "method" member and an "id" is a request of the
//     server: the client answers ping with an empty result, and any other
//     request with the error "method not found" (G-3);
//   - an answer has an "id" equal to the id of the request and an "error"
//     member, a "result" member, or both. The ids are compared by their exact
//     value, as internal/relay compares them: 1, 1.0 and 10e-1 are the same
//     id, and 1.0000000000000001 is not 1 (F-3);
//   - the members are matched by their exact names, and a name given twice
//     makes the line unreadable.

// The errors of the client. Each is a fixed text: nothing of a line of the
// relay reaches one.
var (
	// errRelayClosed: the relay closed its stdout (it ended), or a line of
	// it could not be read.
	errRelayClosed = errors.New("the relay closed its output")
	// errRelayWrite: the request could not be written to the relay.
	errRelayWrite = errors.New("the request could not be written to the relay")
	// errEnvelope: a line of the relay is not a JSON-RPC message that the
	// client can read, or is an answer to no request that it sent.
	errEnvelope = errors.New("the relay wrote a line that is not an answer to the request")
	// errCanceled: the request was given up before its answer came.
	errCanceled = errors.New("the request was given up before its answer came")
	// errRPC: the answer to a request of the client itself (initialize,
	// tools/list) was a JSON-RPC error, or had no result object.
	errRPC = errors.New("the relay answered the request with an error, or without a result")
	// errProtocolVersion: the answer to initialize named another protocol
	// version than the one that the client sent.
	errProtocolVersion = errors.New("the relay answered initialize with another protocol version")
	// errFlooded: the relay wrote more lines than the client could keep
	// while no request waited for them; the client is not used again.
	errFlooded = errors.New("the relay wrote more lines than the client could keep")
)

// maxLineBytes bounds one line of the relay: the hub refuses bodies above 64
// MiB (internal/hub), and an answer may be long (a diff, a job log).
const maxLineBytes = 64 << 20

// queueLines is the number of lines of the relay that the client keeps while
// no request reads them (late answers, requests of the server). Past it, the
// reader drops the line, goes on reading the output of the relay (so that
// the relay is never stuck on its writes), and the client is broken.
const queueLines = 16

// writeTimeout bounds one write to the stdin of the relay, when the writer
// takes a deadline (an *os.File of a pipe does): a relay that does not read
// its stdin does not hold the harness.
const writeTimeout = 60 * time.Second

// maxNumberExponent bounds the exponent of a number that the client reads
// (an id, a code): a larger one is not an integer that the client sent.
const maxNumberExponent = 1000

// The protocol version and the client info that initialize sends.
const (
	clientProtocolVersion = "2025-06-18"
	clientName            = "mcp-repo-relay-e2e"
	clientVersion         = "1"
)

// Client sends requests to one relay and reads its answers. It sends one
// request at a time; a second caller waits until the first one has its
// answer. It is safe for concurrent use, but the harness gives each relay to
// one goroutine at a time.
type Client struct {
	w     io.Writer
	lines chan readItem
	// broken is closed when the reader dropped a line (errFlooded).
	broken     chan struct{}
	brokenOnce sync.Once

	mu   sync.Mutex
	next int64
	// abandoned are the ids of the requests that were given up (their ctx
	// ended): a late answer to one of them is skipped.
	abandoned map[int64]bool
}

// readItem is one line of the relay, as the reader read it.
type readItem struct {
	e   envelope
	err error
}

// NewClient returns a client that writes its requests to w (the stdin of the
// relay) and reads the answers from r (its stdout). It reads r in a goroutine
// of its own until r ends.
func NewClient(r io.Reader, w io.Writer) *Client {
	c := &Client{w: w, lines: make(chan readItem, queueLines), broken: make(chan struct{}), abandoned: map[int64]bool{}}
	go c.read(r)
	return c
}

// read reads every line of r until r ends, fails, or has a line longer than
// maxLineBytes; then it closes c.lines. It drops the notifications of the
// server, and hands any other line to the requests. It never waits for a
// request (F-6): when c.lines is full, it drops the line and breaks the
// client.
func (c *Client) read(r io.Reader) {
	defer close(c.lines)
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readLine(br, maxLineBytes)
		if err != nil {
			return
		}
		if len(line) == 0 {
			continue
		}
		e, perr := parseEnvelope(line)
		if perr == nil && e.isRequest && e.id == nil {
			continue
		}
		select {
		case c.lines <- readItem{e, perr}:
		default:
			c.brokenOnce.Do(func() { close(c.broken) })
		}
	}
}

// write writes b to the relay, within writeTimeout when the writer takes a
// deadline. The caller holds c.mu.
func (c *Client) write(b []byte) error {
	if d, ok := c.w.(interface{ SetWriteDeadline(time.Time) error }); ok {
		if d.SetWriteDeadline(time.Now().Add(writeTimeout)) == nil {
			defer func() { _ = d.SetWriteDeadline(time.Time{}) }()
		}
	}
	if _, err := c.w.Write(b); err != nil {
		return errRelayWrite
	}
	return nil
}

// readLine returns the next line of br without its line break. A line longer
// than limit is an error. A last line without its line break is dropped with
// the error of the read (a cut line is not a message).
func readLine(br *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		part, err := br.ReadSlice('\n')
		// The line break may be "\r\n".
		if len(buf)+len(part) > limit+2 {
			return nil, errEnvelope
		}
		buf = append(buf, part...)
		switch {
		case err == nil:
			line := bytes.TrimSuffix(bytes.TrimSuffix(buf, []byte("\n")), []byte("\r"))
			if len(line) > limit {
				return nil, errEnvelope
			}
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, err
		}
	}
}

// envelope is what the client reads of one message of the relay.
type envelope struct {
	// isRequest: it has a method. With an id, it is a request of the server;
	// without, a notification.
	isRequest bool
	method    string
	id        json.RawMessage
	hasError  bool
	errObj    json.RawMessage
	hasResult bool
	result    json.RawMessage
}

// parseEnvelope reads one line of the relay. It fails on a line that is not
// one JSON object (a batch included: the client sends no batch), on a member
// name given twice, and on an object that is neither a message of the server
// with a method nor an answer with an id and an error or a result.
func parseEnvelope(line []byte) (envelope, error) {
	members, err := objectMembers(line)
	if err != nil {
		return envelope{}, errEnvelope
	}
	var e envelope
	if m, ok := members["method"]; ok {
		e.isRequest = true
		e.id = members["id"]
		if !jsonString(m, &e.method) {
			return envelope{}, errEnvelope
		}
		return e, nil
	}
	id, ok := members["id"]
	if !ok {
		return envelope{}, errEnvelope
	}
	e.id = id
	e.errObj, e.hasError = members["error"]
	e.result, e.hasResult = members["result"]
	if !e.hasError && !e.hasResult {
		return envelope{}, errEnvelope
	}
	return e, nil
}

// objectMembers returns the members of the JSON object text, by their exact
// names. It fails when text is not one whole JSON object, or when a name is
// given twice.
func objectMembers(text []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errEnvelope
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, errEnvelope
		}
		k, ok := kt.(string)
		if !ok {
			return nil, errEnvelope
		}
		if _, dup := out[k]; dup {
			return nil, errEnvelope
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, errEnvelope
		}
		out[k] = v
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errEnvelope
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errEnvelope
	}
	return out, nil
}

// exactInt returns the JSON number raw as an int64, when its exact decimal
// value is an integer that fits (F-3). It reads the digits and the exponent
// as internal/relay does (numberKey of message.go), without a float: 1, 1.0
// and 10e-1 are 1; 1.0000000000000001 and 1e-1 are not integers; an exponent
// past maxNumberExponent is refused. Anything that is not one JSON number (a
// string, null, a bad spelling) is refused.
func exactInt(raw json.RawMessage) (int64, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) || !json.Valid(t) {
		return 0, false
	}
	s := string(t)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mantissa, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa = s[:i]
		e, err := strconv.Atoi(strings.TrimPrefix(s[i+1:], "+"))
		if err != nil || e > maxNumberExponent || e < -maxNumberExponent {
			return 0, false
		}
		exp = e
	}
	whole, frac, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	exp -= len(frac)
	if digits == "" {
		return 0, true
	}
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	// An int64 has at most 19 digits.
	if exp < 0 || len(trimmed)+exp > 19 {
		return 0, false
	}
	text := trimmed + strings.Repeat("0", exp)
	if neg {
		text = "-" + text
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// jsonString reads raw into s when raw is a JSON string (null is not one).
func jsonString(raw json.RawMessage, s *string) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '"' && json.Unmarshal(t, s) == nil
}

// replyOf turns the envelope of an answer to tools/call into a Reply
// (caller.go): RPCError when it has an "error" member, HasResult when it has a
// "result" member, whatever their values. From a result that is an object
// with a "content" list of text parts and an optional boolean "isError", Text
// is the text of the parts joined in order and IsError the flag. A result
// that is not of that form (null, another type, a part that is not text) is
// read as a failed tool with no text: IsError is set, so that it is never
// taken as a success, and its class is unexpected (its text is not the fixed
// error form of answers.go).
func replyOf(e envelope) e2e.Reply {
	var r e2e.Reply
	if e.hasError {
		r.RPCError = rpcErrorOf(e.errObj)
	}
	if !e.hasResult {
		return r
	}
	r.HasResult = true
	text, isError, ok := callResult(e.result)
	if !ok {
		r.IsError, r.Text = true, ""
		return r
	}
	r.IsError, r.Text = isError, text
	return r
}

// rpcErrorOf reads a JSON-RPC error object. One that is not an object with
// an exact integer code and a string message (null is not one) is still an
// error, but an empty one: code 0 and no message, which no expectation of
// package e2e takes (F-3).
func rpcErrorOf(raw json.RawMessage) *e2e.RPCError {
	m, err := objectMembers(raw)
	if err != nil {
		return &e2e.RPCError{}
	}
	n, ok := exactInt(m["code"])
	if !ok || n != int64(int(n)) {
		return &e2e.RPCError{}
	}
	var msg string
	if !jsonString(m["message"], &msg) {
		return &e2e.RPCError{}
	}
	return &e2e.RPCError{Code: int(n), Message: msg}
}

// callResult reads the result of tools/call: {"content": [{"type": "text",
// "text": "..."}...], "isError": bool}. Other members are not read. ok is
// false for any other form.
func callResult(raw json.RawMessage) (text string, isError bool, ok bool) {
	m, err := objectMembers(raw)
	if err != nil {
		return "", false, false
	}
	if v, has := m["isError"]; has {
		if json.Unmarshal(v, &isError) != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return "", false, false
		}
	}
	content, has := m["content"]
	if !has {
		return "", isError, true
	}
	var parts []json.RawMessage
	if json.Unmarshal(content, &parts) != nil || bytes.Equal(bytes.TrimSpace(content), []byte("null")) {
		return "", false, false
	}
	var b bytes.Buffer
	for _, p := range parts {
		pm, err := objectMembers(p)
		if err != nil {
			return "", false, false
		}
		var typ, s string
		if !jsonString(pm["type"], &typ) || typ != "text" {
			return "", false, false
		}
		// A text that is null is not an empty text (F-3).
		if !jsonString(pm["text"], &s) {
			return "", false, false
		}
		b.WriteString(s)
	}
	return b.String(), isError, true
}

// roundTrip sends the request method with params and returns the envelope
// of its answer. It answers the requests of the server (answerServer), and
// skips the late answers to requests that were given up; any other line ends
// the request with errEnvelope. A broken client sends nothing.
func (c *Client) roundTrip(ctx context.Context, method string, params any) (envelope, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	select {
	case <-c.broken:
		return envelope{}, errFlooded
	default:
	}
	c.next++
	id := c.next
	msg, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return envelope{}, errRelayWrite
	}
	if err := c.write(append(msg, '\n')); err != nil {
		return envelope{}, err
	}
	for {
		select {
		case <-ctx.Done():
			c.abandoned[id] = true
			return envelope{}, errCanceled
		case <-c.broken:
			return envelope{}, errFlooded
		case it, ok := <-c.lines:
			if !ok {
				return envelope{}, errRelayClosed
			}
			if it.err != nil {
				return envelope{}, errEnvelope
			}
			e := it.e
			if e.isRequest {
				if err := c.answerServer(e); err != nil {
					return envelope{}, err
				}
				continue
			}
			got, ok := exactInt(e.id)
			switch {
			case ok && got == id:
				return e, nil
			case ok && c.abandoned[got]:
				delete(c.abandoned, got)
				continue
			}
			return envelope{}, errEnvelope
		}
	}
}

// codeMethodNotFound is the JSON-RPC code of a method that the client does
// not have.
const codeMethodNotFound = -32601

// answerServer answers a request of the server (G-3): ping with an empty
// result, anything else with the error "method not found". The id goes back
// as the server wrote it (it is valid JSON: the line was parsed). The caller
// holds c.mu.
func (c *Client) answerServer(e envelope) error {
	var answer map[string]any
	if e.method == "ping" {
		answer = map[string]any{"jsonrpc": "2.0", "id": e.id, "result": map[string]any{}}
	} else {
		answer = map[string]any{"jsonrpc": "2.0", "id": e.id, "error": map[string]any{"code": codeMethodNotFound, "message": "Method not found"}}
	}
	msg, err := json.Marshal(answer)
	if err != nil {
		return errRelayWrite
	}
	return c.write(append(msg, '\n'))
}

// notify sends a notification (no id, no answer).
func (c *Client) notify(method string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	msg, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	if err != nil {
		return errRelayWrite
	}
	return c.write(append(msg, '\n'))
}

// Initialize sends initialize and, after its answer, the initialized
// notification. The answer must be a result object without an error, whose
// protocolVersion is the one that the client sent (G-3; the client speaks no
// other). The relay answers it once the hub is ready: for the first relay,
// after the approval of 1Password.
func (c *Client) Initialize(ctx context.Context) error {
	e, err := c.roundTrip(ctx, "initialize", map[string]any{
		"protocolVersion": clientProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": clientName, "version": clientVersion},
	})
	if err != nil {
		return err
	}
	if e.hasError || !e.hasResult {
		return errRPC
	}
	m, err := objectMembers(e.result)
	if err != nil {
		return errRPC
	}
	var v string
	if !jsonString(m["protocolVersion"], &v) || v != clientProtocolVersion {
		return errProtocolVersion
	}
	return c.notify("notifications/initialized")
}

// ListTools sends tools/list and returns its result as it came, for
// [Session.CheckToolList] (which reads it, the nextCursor included). An answer
// with an error, or without a result, is errRPC.
func (c *Client) ListTools(ctx context.Context) ([]byte, error) {
	e, err := c.roundTrip(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	if e.hasError || !e.hasResult {
		return nil, errRPC
	}
	return append([]byte(nil), e.result...), nil
}

// fixedClientError returns an error of the client for the terminal: its
// fixed text, or the type of any other error.
func fixedClientError(err error) string {
	if err == nil {
		return "-"
	}
	for _, known := range []error{errRelayClosed, errRelayWrite, errEnvelope, errCanceled, errRPC, errProtocolVersion, errFlooded} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "an error of type " + typeName(err)
}

// typeName is the Go type of err, without its text.
func typeName(err error) string { return fmt.Sprintf("%T", err) }

// CallTool sends tools/call and returns its answer as a Reply. An error means
// that no answer came (the relay ended or wrote something else, the request
// could not be written, or ctx ended): it is one of the fixed errors of this
// file, never a text of the relay.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (e2e.Reply, error) {
	e, err := c.roundTrip(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return e2e.Reply{}, err
	}
	return replyOf(e), nil
}
