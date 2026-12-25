package e2e

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// errRecords is the error of loadRecords: a record that cannot be read or
// that has a line this package does not write. It quotes nothing of the
// file. The sweep stops on it (it cannot tell what is whose).
var errRecords = errors.New("a record of an earlier run cannot be read")

// maxRunFileBytes bounds what is read of one run.txt.
const maxRunFileBytes = 1 << 20

// recordSet is the records of the runs of this worktree, as the sweep and
// the settling of a creation read them (docs/dev/design/m4-github-e2e/ §3.9).
// The session reads them itself, at the time it needs them: no caller hands
// it records.
type recordSet struct {
	// runs are the runs that saved a marker, in the order of their folders
	// (their start times).
	runs []*runRecord
	// items are the items that a record names (created by a run, taken on
	// by a sweep, or settled), with what the records say of them.
	items map[Item]*recordedItem
	// numbers are the numbers that the records give a marker and a kind.
	numbers map[markerKind]int
}

// runOf returns the run whose marker is m, and how many runs have it.
func (rs *recordSet) runOf(m Marker) (*runRecord, int) {
	var found *runRecord
	n := 0
	for _, r := range rs.runs {
		if sameMarker(r.marker, m) {
			found = r
			n++
		}
	}
	return found, n
}

// recordedItem is what the records say of one item.
type recordedItem struct {
	// marker is the marker that the records give the item (of the run that
	// created it, or written by the sweep that took it on).
	marker Marker
	// conflict is set when the records disagree about the item: two markers
	// for it (BlockMarkerMismatch), its number also named as the other kind
	// (BlockKindMismatch; issues and pull requests share the numbers), or
	// its marker and kind also given to another number (BlockNumberMismatch;
	// a run creates one item of a kind). The sweep and the settling do not
	// choose, they stop.
	conflict BlockReason
	// recovered is the latest state: true after a "recovered" line, false
	// after a "created", "swept" or "unrecovered" line that comes later.
	recovered bool
}

// runRecord is what the sweep needs of one run.txt with a marker.
type runRecord struct {
	marker Marker
	// folder is the name of the record folder of the run (its start time).
	folder string
	// ended is true when the last line is a well-formed end line.
	ended bool
	// announced counts, by kind, the creations announced before they were
	// sent; settled counts the ones whose result is known: a number, a
	// creation refused in the fixed form, or a settled line of a later run.
	announced map[Kind]int
	settled   map[Kind]int
}

// unsettled reports whether a creation of kind k of r has no known result.
func (r *runRecord) unsettled(k Kind) bool { return r.announced[k] > r.settled[k] }

// loadRecords reads every <root>/<folder>/run.txt, in the order of the
// folders (their start times). A missing root is no record at all. A folder
// without run.txt is skipped. A run without a marker created nothing, but its
// sweep and settled lines still count. A last line without its newline (a
// run killed while it wrote) is ignored. Any other line that this package
// does not write is an error. For each item, the latest line about it wins:
// a "recovered" line is undone by a later "swept", "settled" or
// "unrecovered" line. A settled line settles the creation of the runs before
// it that have its marker (parseSettled).
func loadRecords(root string) (*recordSet, error) {
	rs := &recordSet{items: map[Item]*recordedItem{}, numbers: map[markerKind]int{}}
	entries, err := os.ReadDir(root)
	if isNotExist(err) {
		return rs, nil
	}
	if err != nil {
		return nil, errRecords
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := readRunFile(filepath.Join(root, name, runFileName))
		if isNotExist(err) {
			continue
		}
		if err != nil {
			return nil, errRecords
		}
		r, err := rs.parseRun(data)
		if err != nil {
			return nil, err
		}
		r.folder = name
		if !r.marker.IsZero() {
			rs.runs = append(rs.runs, r)
		}
	}
	return rs, nil
}

// readRunFile reads a run.txt without following a symbolic link in its last
// name and without waiting on a FIFO, and only when it is a regular file.
func readRunFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errRecords
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRunFileBytes+1))
	if err != nil || len(data) > maxRunFileBytes {
		return nil, errRecords
	}
	return data, nil
}

// note records that the records give it the marker m and that it is taken
// (not recovered) as of this line.
func (rs *recordSet) note(it Item, m Marker) {
	ri, ok := rs.items[it]
	if !ok {
		ri = &recordedItem{marker: m}
		rs.items[it] = ri
	} else if !sameMarker(ri.marker, m) {
		ri.setConflict(BlockMarkerMismatch)
	}
	ri.recovered = false
	// One number is one item, of one kind.
	if oi, ok := rs.items[Item{Kind: otherKind(it.Kind), Number: it.Number}]; ok {
		ri.setConflict(BlockKindMismatch)
		oi.setConflict(BlockKindMismatch)
	}
	// One marker and kind have one number.
	key := markerKind{marker: m.String(), kind: it.Kind}
	if n, ok := rs.numbers[key]; ok && n != it.Number {
		ri.setConflict(BlockNumberMismatch)
		if oi, ok := rs.items[Item{Kind: it.Kind, Number: n}]; ok {
			oi.setConflict(BlockNumberMismatch)
		}
		return
	}
	rs.numbers[key] = it.Number
}

// setConflict keeps the first disagreement found about the item.
func (ri *recordedItem) setConflict(r BlockReason) {
	if ri.conflict == 0 {
		ri.conflict = r
	}
}

// markerKind is a marker and a kind: the key of the one number that the
// records give them.
type markerKind struct {
	marker string
	kind   Kind
}

// numberOf returns the number that the records give the marker m and the
// kind k.
func (rs *recordSet) numberOf(m Marker, k Kind) (int, bool) {
	n, ok := rs.numbers[markerKind{marker: m.String(), kind: k}]
	return n, ok
}

// kindConflict reports whether the records name the number of it as the
// other kind.
func (rs *recordSet) kindConflict(it Item) bool {
	_, ok := rs.items[Item{Kind: otherKind(it.Kind), Number: it.Number}]
	return ok
}

// otherKind returns the kind that is not k.
func otherKind(k Kind) Kind {
	if k == KindIssue {
		return KindPull
	}
	return KindIssue
}

// setRecovered records the latest recovery state of it, when the records
// name it.
func (rs *recordSet) setRecovered(it Item, recovered bool) {
	if ri, ok := rs.items[it]; ok {
		ri.recovered = recovered
	}
}

// parseRun reads the lines of one run.txt into rs and returns the run.
func (rs *recordSet) parseRun(data []byte) (*runRecord, error) {
	r := &runRecord{announced: map[Kind]int{}, settled: map[Kind]int{}}
	text := string(data)
	if i := strings.LastIndexByte(text, '\n'); i < len(text)-1 {
		// The last line was cut short: ignore it.
		text = text[:i+1]
	}
	lastWasEnd := false
	extras, notes := map[Extra]bool{}, map[Note]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line == "" {
			continue
		}
		lastWasEnd = false
		f := strings.Split(line, "\t")
		switch {
		case f[0] == lineFormat && len(f) == 2 && f[1] == formatVersion:
		case f[0] == lineMarker && len(f) == 2:
			m, err := ParseMarker(f[1])
			if err != nil || !r.marker.IsZero() {
				return nil, errRecords
			}
			r.marker = m
		case f[0] == lineCreating && len(f) == 2, f[0] == lineNotCreated && len(f) == 2:
			k, ok := parseKind(f[1])
			if !ok || r.marker.IsZero() {
				return nil, errRecords
			}
			if f[0] == lineCreating {
				r.announced[k]++
			} else {
				r.settled[k]++
			}
		case f[0] == lineCreated && len(f) == 3:
			it, ok := parseItem(f[1], f[2])
			if !ok || r.marker.IsZero() {
				return nil, errRecords
			}
			r.settled[it.Kind]++
			rs.note(it, r.marker)
		case f[0] == lineSwept && len(f) == 4:
			it, ok := parseItem(f[1], f[2])
			m, err := ParseMarker(f[3])
			if !ok || err != nil {
				return nil, errRecords
			}
			rs.note(it, m)
		case f[0] == lineSettled && len(f) == 4:
			if err := rs.parseSettled(f[1], f[2], f[3]); err != nil {
				return nil, err
			}
		case f[0] == lineRecovered && len(f) == 3:
			it, ok := parseItem(f[1], f[2])
			if !ok {
				return nil, errRecords
			}
			rs.setRecovered(it, true)
		case f[0] == lineUnrecovered && len(f) == 4:
			it, ok := parseItem(f[1], f[2])
			if _, fok := parseFailure(f[3]); !ok || !fok {
				return nil, errRecords
			}
			rs.setRecovered(it, false)
		case f[0] == lineEnd && len(f) == 3:
			if _, ok := parseEnd(f[1]); !ok {
				return nil, errRecords
			}
			if _, err := time.Parse(time.RFC3339, f[2]); err != nil {
				return nil, errRecords
			}
			lastWasEnd = true
		case f[0] == lineExtra:
			// The sweep does not need them, but a line of the extra stage
			// is read as strictly as it is written (G-4).
			if !parseExtraLine(f, extras) {
				return nil, errRecords
			}
		case f[0] == lineNote:
			if !parseNoteLine(f, notes) {
				return nil, errRecords
			}
		case f[0] == lineStage, f[0] == lineVersion, f[0] == lineCount, f[0] == lineVerdict, f[0] == lineCleanup:
			// Kept for the reader; the sweep does not need them.
		default:
			return nil, errRecords
		}
	}
	// An end line counts only as the last line: lines after it mean that
	// something still wrote to the record.
	r.ended = lastWasEnd
	return r, nil
}

// parseSettled reads a settled line: the kind, the marker of the earlier run
// whose creation it settles, and the number of the item or settledNone. The
// creation of that kind of every earlier run with the marker is settled. The
// item, when there is one, is an item of the records with that marker. A
// line whose run is not among the earlier records (its folder was removed)
// settles nothing, but still names the item.
func (rs *recordSet) parseSettled(kind, marker, last string) error {
	k, ok := parseKind(kind)
	m, err := ParseMarker(marker)
	if !ok || err != nil {
		return errRecords
	}
	if last != settledNone {
		it, ok := parseItem(kind, last)
		if !ok {
			return errRecords
		}
		rs.note(it, m)
	}
	for _, r := range rs.runs {
		if sameMarker(r.marker, m) {
			r.settled[k] = r.announced[k]
		}
	}
	return nil
}

// parseItem reads a kind and a positive number.
func parseItem(kind, number string) (Item, bool) {
	k, ok := parseKind(kind)
	if !ok {
		return Item{}, false
	}
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 || strconv.Itoa(n) != number {
		return Item{}, false
	}
	return Item{Kind: k, Number: n}, true
}

// parseEnd reads the word of an end line.
func parseEnd(s string) (End, bool) {
	for _, e := range []End{EndNormal, EndInterrupted} {
		if e.String() == s {
			return e, true
		}
	}
	return 0, false
}
