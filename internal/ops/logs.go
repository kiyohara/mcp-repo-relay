package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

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

// followInterval is how often logs -f looks for more of the log (§7.4).
const followInterval = 200 * time.Millisecond

// followWait waits, at the end of the log, for followInterval or the end of
// ctx, and reports whether ctx goes on. The tests replace it with a gate.
var followWait = func(ctx context.Context) bool {
	timer := time.NewTimer(followInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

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
// (docs/dev/design/m3-lifecycle/ §7.4). The hub is chosen as Y7 says: the state
// directory of the key of the current definition when it has hub.log;
// otherwise, of the directories whose meta.json has the repo root and the
// name, the one whose hub started last (the first key on a tie). The key that
// it shows, and every other key of the server, are written to o.Stderr, one
// line each.
//
// When no log is chosen, every directory of the selection is told on
// o.Stderr before that. A key is told with "(no record)" when its directory
// has no meta.json, and
// the directories that the selection could not assign are told on o.Stderr
// too (Targets.Unassigned).
//
// By default only the lines that the hub wrote itself are shown (Y8 = (b)):
// the slog lines (they start with "time=") whose fields all parse in slog's
// form and that have exactly one msg, without those whose msg is "upstream
// output", and without the field "detail" of those whose msg is "reading a
// secret failed"; and the lines that start with "mcp-repo-relay: ". With Raw,
// all of it. This makes less of the log go out by default; it does not
// promise that no secret is in what is shown (§10.2). With Follow, it goes on
// from the open file every followInterval (it is never opened again: M3 does
// not rotate the log, U3), and a line without its line break is held until
// it has one; it ends when ctx ends, also in the middle of a long copy (the
// cli ends it on SIGINT and SIGTERM).
//
// The log is opened with state.OpenPrivate. ExitIncomplete: no log was
// found, it cannot be opened or read, a current definition could not be read,
// or the directory of a current key cannot be used (its lines are on
// o.Stderr; the records still choose the log).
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
	for _, u := range t.Unassigned {
		errLine(o.Stderr, "logs: %s", unassignedText(u))
	}
	chosen, problems := chooseLog(t, r.Name)
	for _, p := range problems {
		errLine(o.Stderr, "logs: %s", p)
		code = ExitIncomplete
	}
	if chosen == nil {
		// The directories that were looked at, so that a key without a
		// record or a log is not left out.
		for i := range t.List {
			c := &t.List[i]
			switch {
			case c.Err != nil && c.Current != nil:
				// Told with the problems above.
			case c.Err != nil:
				errLine(o.Stderr, "logs: the state directory of key %s cannot be used: %q: %s", c.Key, c.Path, errorClass(c.Err))
			case c.Dir == nil:
				errLine(o.Stderr, "logs: the state directory of key %s: %q (not created yet)", c.Key, c.Path)
			default:
				errLine(o.Stderr, "logs: the state directory of key %s: %q%s", c.Key, c.Path, c.recordNote())
			}
		}
		errLine(o.Stderr, "logs: no log of the server %q was found", r.Name)
		return ExitIncomplete
	}
	path := chosen.Dir.LogPath()
	errLine(o.Stderr, "logs: the log of the hub of key %s: %q%s", chosen.Key, path, chosen.recordNote())
	for i := range t.List {
		if other := &t.List[i]; other.Key != chosen.Key && other.Dir != nil {
			errLine(o.Stderr, "logs: another hub of the server has key %s: %q%s", other.Key, other.Path, other.recordNote())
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

// chooseLog returns the target of the server name whose log is shown (Y7), or
// nil, and the lines of what got in the way: a directory of a current key
// that cannot be used (the records still choose).
func chooseLog(t *Targets, name string) (*Target, []string) {
	var problems []string
	for i := range t.List {
		c := &t.List[i]
		if c.Current == nil {
			continue
		}
		switch {
		case c.Err != nil:
			problems = append(problems, fmt.Sprintf("the state directory %q of the current definition cannot be used: %s", c.Path, errorClass(c.Err)))
		case c.Dir != nil:
			if _, err := os.Lstat(c.Dir.LogPath()); !errors.Is(err, fs.ErrNotExist) {
				return c, problems
			}
		}
	}
	// The records rank only the directories whose meta.json has the root and
	// the name: one that the current key selected may hold the record of
	// another root or server.
	var chosen *Target
	for i := range t.List {
		c := &t.List[i]
		if c.Dir == nil || c.Meta == nil || c.Meta.Root != t.Root || c.Meta.Name != name {
			continue
		}
		// The list is in the order of the keys: on a tie, the first stays.
		if chosen == nil || c.Meta.Started.After(chosen.Meta.Started) {
			chosen = c
		}
	}
	return chosen, problems
}

// copyLog copies f to w in chunks: to its end, or, with follow, on and on
// until ctx ends. ctx is looked at between the chunks, so that a large log or
// one that keeps growing does not keep logs -f from ending. With follow, the
// end of ctx is the end of the command (nil), also when it makes a write
// fail (the cli's writer returns when ctx ends). A *hubLines w gets told at
// the end of a log that is not followed, so that it shows a last line
// without its line break.
func copyLog(ctx context.Context, f *os.File, w io.Writer, follow bool) error {
	ended := func() error {
		if follow {
			return nil
		}
		return ctx.Err()
	}
	buf := make([]byte, 32<<10)
	for {
		if ctx.Err() != nil {
			return ended()
		}
		n, err := f.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				if ctx.Err() != nil {
					return ended()
				}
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
		if !followWait(ctx) {
			return nil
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
	// Exactly one msg: a line with none, or with two (the second may say
	// that it is the output of an upstream), cannot be told; it is dropped
	// whole.
	msg, msgs := "", 0
	for _, f := range fields {
		if f.key == "msg" {
			msg = f.value
			msgs++
		}
	}
	if msgs != 1 {
		return nil, false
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
// quoted or not, and returns it unquoted, with the rest of s. A token that is
// not quoted must be one that slog's TextHandler writes without quotes
// (plainToken); otherwise ok is false.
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
	if !plainToken(s[:i]) {
		return "", "", false
	}
	return s[:i], s[i:], true
}

// plainToken reports whether slog's TextHandler writes s without quotes: it
// is not empty, and holds no space, "=", '"', control character, other
// character that is not printable, or byte that is not of valid UTF-8 (the
// reverse of slog's needsQuoting).
func plainToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b <= ' ' || b == '=' || b == '"' || b == 0x7f {
				return false
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError || unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return false
		}
		i += size
	}
	return true
}
