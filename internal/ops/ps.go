package ops

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// psHeader are the columns of ps (docs/design/m3-lifecycle.md §7.2).
var psHeader = []string{"KEY", "REPO", "SERVER", "STATE", "STARTED", "LAST REQUEST", "UPSTREAM", "LOG"}

// PS writes to o.Stdout one row per state directory of the state home that is
// worth showing (§7.2): those whose hub may run, and those that hold what may
// be left, a record that could not be used, or an error. Under a row it
// writes, indented, what may be left (§5.4) and the notes. It does not find a
// repo (git is not run) and does not ask Docker; a container is "not
// checked". It ends with ExitIncomplete when a row is unknown or a write to
// o.Stdout or o.Stderr failed, and with ExitError when the state home cannot
// be used.
func PS(ctx context.Context, o Options) (code int) {
	o, failed := trackOutput(o)
	defer func() {
		if failed() && code == ExitOK {
			code = ExitIncomplete
		}
	}()
	t, problem := Select(ctx, o, Selection{All: true})
	if problem != "" {
		errLine(o.Stderr, "ps: %s", problem)
		return ExitError
	}
	code = ExitOK
	var rows []psRow
	for _, target := range t.List {
		v := readView(ctx, target)
		if !v.worthShowing() {
			continue
		}
		row := newPSRow(v)
		if row.cells[3] == stateUnknown {
			code = ExitIncomplete
		}
		rows = append(rows, row)
	}
	// The columns are as wide as their widest cell; the notes are written
	// below their row, indented, outside the columns.
	widths := make([]int, len(psHeader))
	for _, cells := range append([][]string{psHeader}, cellsOf(rows)...) {
		for i, c := range cells {
			widths[i] = max(widths[i], len(c))
		}
	}
	writeCells(o.Stdout, psHeader, widths)
	for _, row := range rows {
		writeCells(o.Stdout, row.cells, widths)
		for _, n := range row.notes {
			_, _ = fmt.Fprintln(o.Stdout, "  "+n)
		}
	}
	return code
}

// cellsOf returns the cells of rows.
func cellsOf(rows []psRow) [][]string {
	cells := make([][]string, len(rows))
	for i, r := range rows {
		cells[i] = r.cells
	}
	return cells
}

// writeCells writes one line of cells, each padded to its width and two
// spaces apart; the last is not padded.
func writeCells(w io.Writer, cells []string, widths []int) {
	var b strings.Builder
	for i, c := range cells {
		b.WriteString(c)
		if i < len(cells)-1 {
			b.WriteString(strings.Repeat(" ", widths[i]-len(c)+2))
		}
	}
	_, _ = fmt.Fprintln(w, b.String())
}

// psRow is one row of ps and its notes.
type psRow struct {
	cells []string
	notes []string
}

// newPSRow makes the row of v (§7.2).
func newPSRow(v *view) psRow {
	st, why := v.rowState()
	m := v.meta
	row := psRow{cells: []string{v.target.Key, "?", "?", st, "?", "?", "?", "?"}}
	if m != nil {
		// REPO and SERVER come from the record only: the name in a health
		// answer is bytes that a hub chose (§10.2), and is never shown.
		row.cells[1] = fmt.Sprintf("%q", m.Root)
		row.cells[2] = m.Name
		if !v.pidMismatch() {
			row.cells[4] = timeText(m.Started)
			row.cells[6] = upstreamText(m.Kind, m.Upstream)
		}
	}
	// LAST REQUEST: "-" only for an answer that said that no request came;
	// "?" when no answer was asked for or used, or for an older hub.
	if h := v.health; h.answered() && h.hasActivity {
		row.cells[5] = "-"
		if !h.lastRequest.IsZero() {
			row.cells[5] = timeText(h.lastRequest)
		}
	}
	switch v.logState {
	case fileThere:
		row.cells[7] = sizeText(v.logSize)
	case fileMissing:
		if v.target.Err == nil {
			row.cells[7] = "-"
		}
	}

	if why != "" {
		row.notes = append(row.notes, "unknown: "+why)
	}
	if v.target.Err != nil {
		row.notes = append(row.notes, fmt.Sprintf("state directory %q", v.target.Path))
	}
	for _, item := range v.leftItems() {
		text := leftText(item.hubPID, item.started, item.name, item.kind, item.upstream)
		if item.kind == "docker" {
			text += "; the container is not checked (doctor checks it)"
		}
		row.notes = append(row.notes, fmt.Sprintf("may be left (from %s): %s", item.source, text))
	}
	row.notes = append(row.notes, v.noteLines()...)
	return row
}
