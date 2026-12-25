package relay

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// What the relay reads of the messages (docs/dev/design/m2-relay/ §6.1): the
// id and the method of the host's messages, the id and whether there is a
// result, an error or a method in the hub's, and the protocolVersion of the
// answer to initialize. The relay decodes these and nothing else; it never
// encodes a message again. What it sends to the hub is the line that the
// host wrote, byte for byte.

const initializeMethod = "initialize"

// fields are the members of a JSON-RPC message that the relay looks at. A
// member that is not there stays nil; a member that is null holds "null".
type fields struct {
	ID     json.RawMessage
	Method json.RawMessage
	Result bool
	Error  bool
}

// rawRef is a JSON value as it is in the input, not copied: the members that
// the relay skips (params, result) cost no copy.
type rawRef []byte

// UnmarshalJSON implements json.Unmarshaler.
func (r *rawRef) UnmarshalJSON(b []byte) error {
	*r = b
	return nil
}

// members returns the members of the JSON object v by their names. The names
// are matched exactly, as JSON-RPC does, after their escapes are read
// (encoding/json would match struct fields without regard to case). For a
// name given more than once, the last value counts, as encoding/json and
// JavaScript take it. ok is false when v is not an object.
func members(v []byte) (map[string]rawRef, bool) {
	if !isObject(v) {
		return nil, false
	}
	var m map[string]rawRef
	if json.Unmarshal(v, &m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

// readFields reads the fields of the JSON object v. ok is false when v is not
// an object.
func readFields(v []byte) (fields, bool) {
	m, ok := members(v)
	if !ok {
		return fields{}, false
	}
	var f fields
	if id, ok := m["id"]; ok {
		f.ID = json.RawMessage(slices.Clone(id))
	}
	if method, ok := m["method"]; ok {
		f.Method = json.RawMessage(slices.Clone(method))
	}
	_, f.Result = m["result"]
	_, f.Error = m["error"]
	return f, true
}

// methodName returns the method as a string, and false when there is none or
// it is not a string.
func (f *fields) methodName() (string, bool) {
	if f.Method == nil {
		return "", false
	}
	var s string
	if err := json.Unmarshal(f.Method, &s); err != nil {
		return "", false
	}
	return s, true
}

// isRequest reports whether the message is a request: it has an id and a
// method (§6.6).
func (f *fields) isRequest() bool { return f.ID != nil && f.Method != nil }

// isResponse reports whether the message answers a request: an id, a result
// or an error, and no method (§6.1, §7.3).
func (f *fields) isResponse() bool {
	return f.ID != nil && f.Method == nil && (f.Result || f.Error)
}

// lineKind is what the relay does with a line of the host.
type lineKind int

const (
	// lineSkip: an empty line, or one of white space only; or a
	// server/discover notification. Nothing is sent, nothing answered.
	lineSkip lineKind = iota
	// lineAnswer: the relay answers the line itself (answers) and sends
	// nothing to the hub: server/discover, a line that is not JSON, JSON
	// that is neither an object nor an array, or a batch with
	// server/discover in it.
	lineAnswer
	// lineSend: the line goes to the hub.
	lineSend
)

// hostMessage is a line of the host, read as §6.1 allows.
type hostMessage struct {
	// line is the line as the host wrote it, without its line break.
	line []byte
	// ids are the ids of the requests in it, in order: one for a request,
	// one per request of a batch, none for a notification or a response.
	ids []json.RawMessage
	// method names a single message for the diagnostics: its method, or ""
	// for a response (or a method that is not a string).
	method string
	// batch is true for an array.
	batch bool
	// initialize is true for a single initialize request (§6.4).
	initialize bool
}

// isRequest reports whether the relay waits for answers to the message: a
// request, or a batch with a request in it (§6.6).
func (m *hostMessage) isRequest() bool { return len(m.ids) > 0 }

// size is what the message counts against the limit of the lines that wait
// for the hub (§6.2).
func (m *hostMessage) size() int { return len(m.line) }

// classify reads a line of the host (§6.2, §10.2). For lineAnswer it returns
// the answers to write; for lineSend the message.
func classify(line []byte) (lineKind, [][]byte, *hostMessage) {
	trimmed := bytes.TrimLeft(line, " \t\r\n")
	if len(trimmed) == 0 {
		return lineSkip, nil, nil
	}
	if !json.Valid(line) {
		return lineAnswer, [][]byte{errorMessage(nil, failure{reason: reasonParseError})}, nil
	}
	m := &hostMessage{line: line}
	switch trimmed[0] {
	case '{':
		f, ok := readFields(line)
		if !ok {
			// Valid JSON that does not read as an object, which cannot
			// happen: not a JSON-RPC message.
			return lineAnswer, [][]byte{errorMessage(nil, failure{reason: reasonInvalidRequest})}, nil
		}
		name, _ := f.methodName()
		if f.Method != nil && name == discoverMethod {
			// Never to the hub (§10.2). A server/discover without an id
			// is a notification: it gets no answer (the orchestrator's
			// decision, 2026-12-06).
			if f.ID == nil {
				return lineSkip, nil, nil
			}
			return lineAnswer, [][]byte{discoverAnswer(f.ID)}, nil
		}
		m.method = name
		if f.isRequest() {
			m.ids = []json.RawMessage{f.ID}
			m.initialize = name == initializeMethod
		}
		return lineSend, nil, m
	case '[':
		var elems []rawRef
		if err := json.Unmarshal(line, &elems); err != nil {
			return lineAnswer, [][]byte{errorMessage(nil, failure{reason: reasonInvalidRequest})}, nil
		}
		m.batch = true
		discover := false
		for _, e := range elems {
			f, ok := readFields(e)
			if !ok {
				continue
			}
			if name, _ := f.methodName(); f.Method != nil && name == discoverMethod {
				discover = true
			}
			if f.isRequest() {
				m.ids = append(m.ids, f.ID)
			}
		}
		if discover {
			// The line cannot go to the hub, and the relay does not
			// rewrite it (§6.1): every request of the batch gets
			// invalid_request, the notifications nothing (the
			// orchestrator's decision, 2026-12-06).
			answers := make([][]byte, 0, len(m.ids))
			for _, id := range m.ids {
				answers = append(answers, errorMessage(id, failure{reason: reasonInvalidRequest}))
			}
			return lineAnswer, answers, nil
		}
		return lineSend, nil, m
	}
	// A string, a number, true, false or null.
	return lineAnswer, [][]byte{errorMessage(nil, failure{reason: reasonInvalidRequest})}, nil
}

// isObject reports whether the JSON value v is an object.
func isObject(v []byte) bool {
	t := bytes.TrimLeft(v, " \t\r\n")
	return len(t) > 0 && t[0] == '{'
}

// hubMessage is a message of the hub (one JSON value: an object or a batch),
// read as §6.1 allows.
type hubMessage struct {
	// answered are the ids of the responses in it.
	answered []json.RawMessage
	// errorsOnly is true when it has responses, and every part of it is a
	// response with an error and no result (§7.2).
	errorsOnly bool
}

// readHubMessage reads msg, a JSON value from the hub. ok is false when msg
// is not a JSON-RPC message: an object with a method (a request or a
// notification) or with an id and a result or an error (a response), or a
// batch of at least one such object (§6.5). Such a value is not written to
// stdout: it would break stdout's "only MCP messages".
func readHubMessage(msg []byte) (hubMessage, bool) {
	var parts []rawRef
	switch {
	case isObject(msg):
		parts = []rawRef{msg}
	case len(msg) > 0 && msg[0] == '[':
		if json.Unmarshal(msg, &parts) != nil || len(parts) == 0 {
			return hubMessage{}, false
		}
	default:
		return hubMessage{}, false
	}
	hm := hubMessage{errorsOnly: true}
	for _, p := range parts {
		f, ok := readFields(p)
		if !ok || (f.Method == nil && !f.isResponse()) {
			return hubMessage{}, false
		}
		if f.isResponse() {
			hm.answered = append(hm.answered, f.ID)
		}
		if !f.isResponse() || !f.Error || f.Result {
			hm.errorsOnly = false
		}
	}
	return hm, true
}

// protocolVersion returns result.protocolVersion of the response in msg (one
// object, or an element of a batch) to the request whose id has the key
// idKey, the answer to initialize; and false when it has none (no such
// member, null, or not a string). An empty string is a version: whether it
// can be sent in a header is headerSafe's (§6.4). The names are matched
// exactly.
func protocolVersion(msg []byte, key string) (string, bool) {
	m, ok := members(responseTo(msg, key))
	if !ok {
		return "", false
	}
	result, ok := members(m["result"])
	if !ok {
		return "", false
	}
	raw, ok := result["protocolVersion"]
	if !ok {
		return "", false
	}
	var v *string
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return "", false
	}
	return *v, true
}

// responseTo returns the response in msg (one object, or a batch) to the
// request whose id has the key idKey: the first one, or nil when there is
// none.
func responseTo(msg []byte, key string) []byte {
	var parts []rawRef
	switch {
	case isObject(msg):
		parts = []rawRef{msg}
	case len(msg) > 0 && msg[0] == '[':
		if json.Unmarshal(msg, &parts) != nil {
			return nil
		}
	}
	for _, p := range parts {
		if f, ok := readFields(p); ok && f.isResponse() && idKey(f.ID) == key {
			return p
		}
	}
	return nil
}

// headerSafe reports whether v can be sent as a header value: not empty, and
// visible ASCII only (the MCP session ids are, and the protocol versions
// are dates). There is no limit on its length (§6.4 sets none). A value that
// is not safe is never sent: the transport would refuse the request before a
// byte of it is written, and it would look like a hub that is gone (§7.5).
// An answer to initialize that carries one is not passed on (§7.3; the
// orchestrator's decision on P7, 2026-12-07).
func headerSafe(v string) bool {
	if v == "" {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x21 || v[i] > 0x7e {
			return false
		}
	}
	return true
}

// idKey is the key of an id in the sets of ids that wait for answers. Ids
// are compared by value (§6.4, §7.3): a string by its characters, a number
// by its value, whatever their spelling ("a" and "a", 1 and 1.0).
// Anything else, and a number whose exponent is too large to read cheaply,
// keeps its compact spelling.
func idKey(id json.RawMessage) string {
	t := bytes.TrimSpace(id)
	if len(t) > 0 {
		switch {
		case t[0] == '"':
			var s string
			if json.Unmarshal(t, &s) == nil {
				return "s" + s
			}
		case t[0] == '-' || ('0' <= t[0] && t[0] <= '9'):
			if k, ok := numberKey(string(t)); ok {
				return "n" + k
			}
		}
	}
	var buf bytes.Buffer
	if json.Compact(&buf, id) != nil {
		return "r" + string(id)
	}
	return "r" + buf.String()
}

// maxIDExponent bounds the exponent that numberKey reads.
const maxIDExponent = 1_000_000_000

// numberKey returns a spelling of the JSON number s that is the same for
// numbers of the same value: the digits without leading and trailing zeros,
// and the exponent. It returns false when the exponent is too large.
func numberKey(s string) (string, bool) {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mantissa, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa = s[:i]
		e, err := strconv.Atoi(s[i+1:])
		if err != nil || e > maxIDExponent || e < -maxIDExponent {
			return "", false
		}
		exp = e
	}
	whole, frac, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+frac, "0")
	exp -= len(frac)
	if digits == "" {
		return "0", true
	}
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	sign := ""
	if neg {
		sign = "-"
	}
	return sign + trimmed + "e" + strconv.Itoa(exp), true
}
