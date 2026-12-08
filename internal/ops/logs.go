package ops

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// LogsRequest is what logs is asked: the hub of the server Name of a repo
// (Root, or git), all of its log (Raw) or the lines that the hub wrote itself,
// and whether to follow it.
type LogsRequest struct {
	Selection
	Follow bool
	Raw    bool
}

// followInterval is how often logs -f looks for more of the log (§7.4). Only
// the tests change it.
var followInterval = 200 * time.Millisecond

// maxLogLine bounds a line of hub.log that logs reads to tell whether it is
// one of the hub's own. A longer line is not shown (it cannot be told), but
// with Raw.
const maxLogLine = 1 << 20

// The messages of the hub whose lines logs treats apart (§7.4; internal/hub's
// msgUpstreamOutput and msgSecretFailed).
const (
	msgUpstreamOutput = "upstream output"
	msgSecretFailed   = "reading a secret failed"
	// detailKey is the attribute of msgSecretFailed that logs drops: the
	// diagnostics of op (§10.2).
	detailKey = "detail"
)

// Logs writes the log of a hub of the server to o.Stdout
// (docs/design/m3-lifecycle.md §7.4). The hub is chosen as Y7 says: the state
// directory of the key of the current definition when it has hub.log;
// otherwise, of the directories whose meta.json has the repo root and the
// name, the one whose hub started last (the first key on a tie). The key that
// it shows, and every other key of the server, are written to o.Stderr, one
// line each.
//
// By default only the lines that the hub wrote itself are shown (Y8 = (b)):
// the slog lines (they start with "time=") whose fields all parse, without
// those whose msg is "upstream output", and without the field "detail" of
// those whose msg is "reading a secret failed"; and the lines that start with
// "mcp-repo-relay: ". With Raw, all of it. This makes less of the log go out
// by default; it does not promise that no secret is in what is shown
// (§10.2). With Follow, it goes on from the open file every followInterval
// (it is never opened again: M3 does not rotate the log, U3), and a line
// without its line break is held until it has one; it ends when ctx ends
// (the cli ends it on SIGINT and SIGTERM).
//
// The log is opened with state.OpenPrivate. ExitIncomplete: no log was
// found, it cannot be opened or read, or a current definition could not be
// read (its lines are on o.Stderr; the records still choose the log).
func Logs(ctx context.Context, o Options, r LogsRequest) int {
	t, problem := Select(ctx, o, r.Selection)
	if problem != "" {
		errLine(o.Stderr, "logs: %s", problem)
		return ExitError
	}
	code := ExitOK
	for _, c := range t.Configs {
		for _, p := range c.Problems {
			errLine(o.Stderr, "logs: the server definition %q: %q", c.Path, p)
			code = ExitIncomplete
		}
	}
	chosen := chooseLog(t)
	if chosen == nil {
		errLine(o.Stderr, "logs: no log of the server %q was found", r.Name)
		return ExitIncomplete
	}
	path := chosen.Dir.LogPath()
	errLine(o.Stderr, "logs: the log of the hub of key %s: %q", chosen.Key, path)
	for _, other := range t.List {
		if other.Key != chosen.Key && other.Dir != nil {
			errLine(o.Stderr, "logs: another hub of the server has key %s: %q", other.Key, other.Path)
		}
	}
	f, err := state.OpenPrivate(path)
	if err != nil {
		errLine(o.Stderr, "logs: cannot open %q: %s", path, errorClass(err))
		return ExitIncomplete
	}
	defer func() { _ = f.Close() }()
	lw := o.Stdout
	if !r.Raw {
		lw = &hubLines{w: o.Stdout}
	}
	if err := copyLog(ctx, f, lw, r.Follow); err != nil {
		errLine(o.Stderr, "logs: reading %q or writing it out failed: %s", path, errorClass(err))
		return ExitIncomplete
	}
	return code
}

// chooseLog returns the target whose log is shown (Y7), or nil.
func chooseLog(t *Targets) *Target {
	for i := range t.List {
		c := &t.List[i]
		if c.Current != nil && c.Dir != nil {
			if _, err := os.Lstat(c.Dir.LogPath()); !errors.Is(err, fs.ErrNotExist) {
				return c
			}
		}
	}
	var chosen *Target
	for i := range t.List {
		c := &t.List[i]
		if c.Dir == nil || c.Meta == nil {
			continue
		}
		// The list is in the order of the keys: on a tie, the first stays.
		if chosen == nil || c.Meta.Started.After(chosen.Meta.Started) {
			chosen = c
		}
	}
	return chosen
}

// copyLog copies f to w: to its end, or, with follow, on and on until ctx
// ends. A *hubLines w gets told at the end of a log that is not followed, so
// that it shows a last line without its line break.
func copyLog(ctx context.Context, f *os.File, w io.Writer, follow bool) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		switch {
		case err == nil:
			continue
		case !errors.Is(err, io.EOF):
			return err
		case !follow:
			if h, ok := w.(*hubLines); ok {
				return h.end()
			}
			return nil
		}
		timer := time.NewTimer(followInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

// hubLines is the writer of logs without Raw: it passes on only the lines
// that the hub wrote itself (see Logs), each whole. A line is held until its
// line break comes; one over maxLogLine is dropped.
type hubLines struct {
	w        io.Writer
	pending  []byte
	skipping bool // the current line is over maxLogLine: dropped up to its end
}

func (h *hubLines) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if !h.skipping {
				h.pending = append(h.pending, p...)
				if len(h.pending) > maxLogLine {
					h.pending, h.skipping = nil, true
				}
			}
			break
		}
		if !h.skipping {
			h.pending = append(h.pending, p[:i]...)
			if len(h.pending) <= maxLogLine {
				if err := h.emit(h.pending); err != nil {
					return 0, err
				}
			}
		}
		h.pending, h.skipping = h.pending[:0], false
		p = p[i+1:]
	}
	return n, nil
}

// end shows the last line of a log that is not followed, which has no line
// break.
func (h *hubLines) end() error {
	if h.skipping || len(h.pending) == 0 {
		return nil
	}
	line := h.pending
	h.pending = nil
	return h.emit(line)
}

// emit writes line (without its line break) when the hub wrote it itself.
func (h *hubLines) emit(line []byte) error {
	out, ok := hubLine(line)
	if !ok {
		return nil
	}
	_, err := h.w.Write(append(out, '\n'))
	return err
}

// prefixCLI starts the lines of the cli of the hub; prefixSlog the lines of
// its logger (slog's text form).
var (
	prefixCLI  = []byte(errorPrefix)
	prefixSlog = []byte("time=")
)

// hubLine returns line as logs shows it by default, and whether it is shown
// at all (§7.4).
func hubLine(line []byte) ([]byte, bool) {
	if bytes.HasPrefix(line, prefixCLI) {
		return line, true
	}
	if !bytes.HasPrefix(line, prefixSlog) {
		return nil, false
	}
	fields, ok := slogFields(line)
	if !ok {
		return nil, false
	}
	msg := ""
	for _, f := range fields {
		if f.key == "msg" {
			msg = f.value
			break
		}
	}
	switch msg {
	case msgUpstreamOutput:
		return nil, false
	case msgSecretFailed:
		var out []byte
		for _, f := range fields {
			if f.key == detailKey {
				continue
			}
			if len(out) > 0 {
				out = append(out, ' ')
			}
			out = append(out, f.raw...)
		}
		return out, true
	}
	return line, true
}

// slogField is one key=value of a line of slog's text form: the key and the
// value unquoted, and the raw bytes of the whole field.
type slogField struct {
	key, value string
	raw        []byte
}

// slogFields splits a line of slog's text form into its fields: key=value
// separated by one space, where a key or a value that needs it is quoted as
// strconv.Quote does (slog's TextHandler). The whole line is read before
// anything is decided, quoted values included: a quoted value may hold
// "msg=". Anything else (two spaces, an unclosed quote, a field without "=")
// is not of that form, and ok is false.
func slogFields(line []byte) ([]slogField, bool) {
	var fields []slogField
	s := string(line)
	for len(s) > 0 {
		start := len(line) - len(s)
		key, rest, ok := slogToken(s, true)
		if !ok || rest == "" || rest[0] != '=' {
			return nil, false
		}
		value, rest, ok := slogToken(rest[1:], false)
		if !ok {
			return nil, false
		}
		end := len(line) - len(rest)
		fields = append(fields, slogField{key: key, value: value, raw: line[start:end]})
		if rest == "" {
			break
		}
		if rest[0] != ' ' || len(rest) == 1 {
			return nil, false
		}
		s = rest[1:]
	}
	return fields, len(fields) > 0
}

// slogToken reads a key (up to "=") or a value (up to " ") at the start of s,
// quoted or not, and returns it unquoted, with the rest of s.
func slogToken(s string, isKey bool) (token, rest string, ok bool) {
	if s != "" && s[0] == '"' {
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", "", false
		}
		token, err = strconv.Unquote(quoted)
		if err != nil {
			return "", "", false
		}
		return token, s[len(quoted):], true
	}
	stop := byte(' ')
	if isKey {
		stop = '='
	}
	i := 0
	for i < len(s) && s[i] != stop && s[i] != ' ' && s[i] != '"' {
		if !isKey && s[i] == '=' {
			return "", "", false
		}
		i++
	}
	if isKey && i == 0 {
		return "", "", false
	}
	return s[:i], s[i:], true
}
