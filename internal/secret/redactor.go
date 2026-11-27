package secret

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
)

const (
	// minRedactBytes is the shortest value (or line of a value) that is
	// redacted. Shorter ones would also blank unrelated text.
	minRedactBytes = 8
	// maxLineBytes is the longest line, without its line break, that a
	// Redactor's writer passes on.
	maxLineBytes = 64 << 10
	// droppedLine replaces a line that is longer than maxLineBytes.
	droppedLine = "[line longer than 64 KiB dropped]\n"
)

// Redactor replaces, within a line, every byte sequence that equals one of
// its values with "[REDACTED]".
//
// A value with line breaks is split into its lines (a trailing carriage
// return is dropped) and each line is redacted on its own. A value, or a line
// of a value, shorter than 8 bytes is not redacted. Only the same bytes are
// found: a value that is printed in another form, such as base64, is not.
//
// A nil *Redactor and one without values change nothing. A Redactor is safe
// for concurrent use.
type Redactor struct{ values []string }

// NewRedactor returns a Redactor for values.
func NewRedactor(values ...Value) *Redactor {
	r := &Redactor{}
	for _, v := range values {
		for _, line := range strings.Split(v.Reveal(), "\n") {
			line = strings.TrimSuffix(line, "\r")
			if len(line) < minRedactBytes || slices.Contains(r.values, line) {
				continue
			}
			r.values = append(r.values, line)
		}
	}
	return r
}

// Redact returns line with every occurrence of a value replaced. Occurrences
// that overlap or touch become a single "[REDACTED]". line itself is not
// changed; it is returned as it is when nothing was found.
func (r *Redactor) Redact(line []byte) []byte {
	if r == nil || len(r.values) == 0 || len(line) < minRedactBytes {
		return line
	}
	// All occurrences are located in the original line before anything is
	// replaced. Replacing one value after another could leave the rest of a
	// value that overlaps an earlier replacement.
	text := string(line)
	type span struct{ start, end int }
	var spans []span
	for _, value := range r.values {
		for from := 0; from < len(text); {
			i := strings.Index(text[from:], value)
			if i < 0 {
				break
			}
			start := from + i
			spans = append(spans, span{start, start + len(value)})
			from = start + 1
		}
	}
	if len(spans) == 0 {
		return line
	}
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })

	out := make([]byte, 0, len(line))
	pos := 0
	for i := 0; i < len(spans); {
		start, end := spans[i].start, spans[i].end
		for i++; i < len(spans) && spans[i].start <= end; i++ {
			end = max(end, spans[i].end)
		}
		out = append(out, line[pos:start]...)
		out = append(out, redacted...)
		pos = end
	}
	return append(out, line[pos:]...)
}

// Writer returns a writer that puts the bytes written to it, in whatever
// pieces they arrive, together into lines, redacts each line and writes it to
// w. A value that is split over several writes is therefore still found.
//
// Every write to w is one whole line that ends in a line break. A line longer
// than 64 KiB is not passed on: its content is dropped and one line that says
// so is written in its place. Close writes what is left of an unfinished line
// (with a line break added) and does not close w.
//
// Write and Close may be called from any goroutine at the same time; the
// writes to w are serialized, one line at a time. Write reports the first
// error of w but still takes all of its input. After Close, Write fails with
// os.ErrClosed.
func (r *Redactor) Writer(w io.Writer) io.WriteCloser {
	return &lineWriter{redactor: r, w: w}
}

type lineWriter struct {
	redactor *Redactor
	w        io.Writer

	mu       sync.Mutex
	line     []byte // the unfinished line, without a line break
	dropping bool   // the unfinished line is over the limit; its content is gone
	closed   bool
}

func (lw *lineWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	if lw.closed {
		return 0, os.ErrClosed
	}
	var firstErr error
	for rest := p; len(rest) > 0; {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			lw.hold(rest)
			break
		}
		lw.hold(rest[:i])
		if err := lw.flush(); err != nil && firstErr == nil {
			firstErr = err
		}
		rest = rest[i+1:]
	}
	return len(p), firstErr
}

func (lw *lineWriter) Close() error {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	if lw.closed {
		return nil
	}
	lw.closed = true
	if lw.dropping || len(lw.line) > 0 {
		return lw.flush()
	}
	return nil
}

// hold adds a piece without a line break to the unfinished line.
func (lw *lineWriter) hold(piece []byte) {
	if lw.dropping {
		return
	}
	if len(lw.line)+len(piece) > maxLineBytes {
		lw.dropping = true
		lw.line = lw.line[:0]
		return
	}
	lw.line = append(lw.line, piece...)
}

// flush ends the unfinished line and writes it, or its replacement, to w.
func (lw *lineWriter) flush() error {
	var out []byte
	if lw.dropping {
		out = []byte(droppedLine)
	} else {
		out = lw.redactor.Redact(append(lw.line, '\n'))
	}
	lw.line = lw.line[:0]
	lw.dropping = false
	_, err := lw.w.Write(out)
	return err
}
