package relay

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// The reading of a text/event-stream response (docs/dev/design/m2-relay/ §6.5),
// as the SSE standard builds events
// (https://html.spec.whatwg.org/multipage/server-sent-events.html): lines end
// with \n, \r\n or \r; a line that starts with ":" is a comment; an empty
// line ends an event; the data lines of an event are joined with \n. Only
// events named "message", or not named, are passed on; an event with empty
// data is not. The relay keeps the id of the events (for a diagnostic, §6.7)
// and ignores retry.

// errEventTooLarge is the error of an event, or a line, over the limit.
var errEventTooLarge = errors.New("an event of the response is over the limit")

// sseReader reads the events of one response.
type sseReader struct {
	r *bufio.Reader
	// limit bounds a line, and an event: all its lines, with their line
	// breaks.
	limit int
	// cr is true after a line that ended with \r: a \n right after it
	// belongs to the same line break.
	cr bool
	// started is true once the start of the stream was looked at for a byte
	// order mark.
	started bool
	// lastID is the last event id the stream set.
	lastID string
}

// byteOrderMark is U+FEFF in UTF-8. One at the start of the stream is
// ignored (the standard).
const byteOrderMark = "\xef\xbb\xbf"

func newSSEReader(r io.Reader, limit int) *sseReader {
	return &sseReader{r: bufio.NewReaderSize(r, 64<<10), limit: limit}
}

// line returns the next line, without its line break. At the end of the
// stream it returns io.EOF (a last line without a line break is dropped: an
// event is only complete with its empty line).
func (s *sseReader) line() ([]byte, error) {
	if !s.started {
		s.started = true
		if b, _ := s.r.Peek(1); len(b) == 1 && b[0] == byteOrderMark[0] {
			if b, _ := s.r.Peek(len(byteOrderMark)); string(b) == byteOrderMark {
				_, _ = s.r.Discard(len(byteOrderMark))
			}
		}
	}
	var line []byte
	for {
		if _, err := s.r.Peek(1); err != nil {
			return nil, err
		}
		buf, _ := s.r.Peek(s.r.Buffered())
		if s.cr {
			s.cr = false
			if buf[0] == '\n' {
				_, _ = s.r.Discard(1)
				continue
			}
		}
		i := bytes.IndexAny(buf, "\r\n")
		if i < 0 {
			if len(line)+len(buf) > s.limit {
				return nil, errEventTooLarge
			}
			line = append(line, buf...)
			_, _ = s.r.Discard(len(buf))
			continue
		}
		if len(line)+i > s.limit {
			return nil, errEventTooLarge
		}
		line = append(line, buf[:i]...)
		s.cr = buf[i] == '\r'
		_, _ = s.r.Discard(i + 1)
		if line == nil {
			line = []byte{}
		}
		return line, nil
	}
}

// next returns the data of the next event to pass on. At the end of the
// stream it returns io.EOF; an event that was not complete is dropped.
func (s *sseReader) next() ([]byte, error) {
	var (
		data    []byte
		hasData bool
		name    string
		// size counts every line of the event so far, with its line
		// break: not only the data counts against the limit.
		size int
	)
	for {
		line, err := s.line()
		if err != nil {
			return nil, err
		}
		if len(line) == 0 {
			// The end of an event.
			if hasData && len(data) > 0 && (name == "" || name == "message") {
				return data, nil
			}
			data, hasData, name, size = nil, false, "", 0
			continue
		}
		size += len(line) + 1
		if size > s.limit {
			return nil, errEventTooLarge
		}
		if line[0] == ':' {
			continue
		}
		field, value := line, []byte(nil)
		if i := bytes.IndexByte(line, ':'); i >= 0 {
			field, value = line[:i], line[i+1:]
			value = bytes.TrimPrefix(value, []byte(" "))
		}
		switch string(field) {
		case "event":
			name = string(value)
		case "data":
			if hasData {
				data = append(data, '\n')
			}
			hasData = true
			if len(data)+len(value) > s.limit {
				return nil, errEventTooLarge
			}
			data = append(data, value...)
		case "id":
			if bytes.IndexByte(value, 0) < 0 {
				s.lastID = string(value)
			}
		}
	}
}
