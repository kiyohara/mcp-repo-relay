package relay

import (
	"bytes"
	"encoding/json"
)

// What the relay reads of the messages (docs/design/m2-relay.md §6.1): the
// id and the method of the host's messages, the id and whether there is a
// result, an error or a method in the hub's, and the protocolVersion of the
// answer to initialize. The relay decodes these and nothing else; it never
// encodes a message again. What it sends to the hub is the line that the
// host wrote, byte for byte.

const initializeMethod = "initialize"

// fields are the members of a JSON-RPC message that the relay looks at. A
// member that is not there stays nil; a member that is null holds "null".
// (encoding/json matches the names without regard to case.)
type fields struct {
	ID     json.RawMessage `json:"id"`
	Method json.RawMessage `json:"method"`
	Result present         `json:"result"`
	Error  present         `json:"error"`
}

// present records that a member is there (also when it is null), without
// keeping a copy of its value.
type present bool

// UnmarshalJSON implements json.Unmarshaler.
func (p *present) UnmarshalJSON([]byte) error {
	*p = true
	return nil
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
	return f.ID != nil && f.Method == nil && (bool(f.Result) || bool(f.Error))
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
		var f fields
		if err := json.Unmarshal(line, &f); err != nil {
			// Valid JSON that does not fit fields (an id that is not a
			// value, which cannot happen): not a JSON-RPC message.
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
		var elems []json.RawMessage
		if err := json.Unmarshal(line, &elems); err != nil {
			return lineAnswer, [][]byte{errorMessage(nil, failure{reason: reasonInvalidRequest})}, nil
		}
		m.batch = true
		discover := false
		for _, e := range elems {
			var f fields
			if !isObject(e) || json.Unmarshal(e, &f) != nil {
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
func isObject(v json.RawMessage) bool {
	t := bytes.TrimLeft(v, " \t\r\n")
	return len(t) > 0 && t[0] == '{'
}

// hubMessage is a message of the hub (one JSON value: an object or a batch),
// read as §6.1 allows.
type hubMessage struct {
	// answered are the ids of the responses in it.
	answered []json.RawMessage
}

// readHubMessage reads the ids of the responses in msg, a compacted JSON
// value.
func readHubMessage(msg []byte) hubMessage {
	var hm hubMessage
	switch {
	case isObject(msg):
		var f fields
		if json.Unmarshal(msg, &f) == nil && f.isResponse() {
			hm.answered = append(hm.answered, f.ID)
		}
	case len(msg) > 0 && msg[0] == '[':
		var elems []json.RawMessage
		if json.Unmarshal(msg, &elems) != nil {
			return hm
		}
		for _, e := range elems {
			var f fields
			if isObject(e) && json.Unmarshal(e, &f) == nil && f.isResponse() {
				hm.answered = append(hm.answered, f.ID)
			}
		}
	}
	return hm
}

// protocolVersion returns result.protocolVersion of msg, the answer to an
// initialize request, and false when it has none that the relay can send in
// a header (§6.4).
func protocolVersion(msg []byte) (string, bool) {
	var answer struct {
		Result *struct {
			ProtocolVersion *string `json:"protocolVersion"`
		} `json:"result"`
	}
	if json.Unmarshal(msg, &answer) != nil || answer.Result == nil || answer.Result.ProtocolVersion == nil {
		return "", false
	}
	v := *answer.Result.ProtocolVersion
	return v, headerSafe(v)
}

// headerSafe reports whether v can be sent as a header value: not empty, and
// visible ASCII only (the MCP session ids are, and the protocol versions
// are dates). A value that is not is not sent: the transport would refuse
// the request before a byte of it is written, and it would look like a hub
// that is gone (§7.5).
func headerSafe(v string) bool {
	if v == "" || len(v) > 1024 {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x21 || v[i] > 0x7e {
			return false
		}
	}
	return true
}

// idKey is the key of an id in the sets of ids that wait for answers.
func idKey(id json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, id) != nil {
		return string(id)
	}
	return buf.String()
}
