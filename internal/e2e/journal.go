package e2e

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The record of a run (docs/design/m4-github-e2e.md §3.10, J13 = k2) is a
// folder <records root>/<UTC time>/ (bin/e2e-records/ in the worktree) with
// two files:
//
//   - run.txt: lines of fields separated by tabs, appended as the run goes
//     and synced to the disk after each line. The first field is a fixed
//     word; the other fields are fixed words, numbers, times, the run
//     marker, and version strings that pass a form (anything else is
//     "unknown"). The marker is saved before the first creation, each
//     creation is announced before it is sent (§3.5), and an item that the
//     sweep takes on is written, with its marker, before it is touched. A
//     creation of an earlier run whose result was not known is settled by a
//     "settled" line (settle.go). The end line is the last line; nothing is
//     appended after it. The verdict counts only with the end line after it:
//     a run.txt with a verdict and no end line is a run that did not end.
//   - summary.tsv: one line per call (row, tool, method, purpose, result,
//     HTTP status, milliseconds, reason), written at the end.
//
// Nothing of an answer, of an error text or of the reference reaches these
// files: their fields are typed values of this package (§3.10). Only this
// package writes them: the session writes the lines as the run goes, and
// Finish writes the end.
const (
	runFileName     = "run.txt"
	summaryFileName = "summary.tsv"
	recordDirMode   = 0o700
	recordFileMode  = 0o600
	recordTimeFmt   = "20060102T150405Z"
	// formatVersion is the form of run.txt. 2 adds the settled line (1 had
	// the same swept line, with the marker, but no settled line, so its
	// creations without a result were read otherwise). A record of another
	// version is refused (no record of version 1 was made outside the
	// tests: no real run has run).
	formatVersion = "2"
)

// The first fields of the lines of run.txt.
const (
	lineFormat      = "format"
	lineMarker      = "marker"
	lineStage       = "stage"
	lineCreating    = "creating"
	lineCreated     = "created"
	lineNotCreated  = "notcreated"
	lineSwept       = "swept"
	lineSettled     = "settled"
	lineRecovered   = "recovered"
	lineUnrecovered = "unrecovered"
	lineVersion     = "version"
	lineCount       = "count"
	lineVerdict     = "verdict"
	lineCleanup     = "cleanup"
	lineEnd         = "end"
)

var (
	// errJournal is the error of a record that could not be written. It
	// quotes no path (the path is the user's).
	errJournal = errors.New("the record of the run could not be written")
	// errMarkerNotSaved: a creation was asked for before the marker was
	// saved (or after a record write failed); nothing was created.
	errMarkerNotSaved = errors.New("the run marker is not saved in the record; nothing is created")
)

// Journal is the record of one run. Only CreateJournal makes a usable one,
// and one Session uses it (NewSession refuses a second).
type Journal struct {
	mu   sync.Mutex
	root string
	dir  string
	f    *os.File
	now  func() time.Time
	// sync makes a file durable; a test replaces it to make it fail.
	sync func(*os.File) error

	// bound is set when a session took the journal.
	bound bool

	marker Marker
	saved  bool
	// announced are the kinds whose creation this run announced: one of
	// each per run.
	announced map[Kind]bool
	// broken is set when a write failed, and ended when the end line was
	// written: no line is appended after either.
	broken bool
	ended  bool
}

// CreateJournal makes the record folder <root>/<now in UTC>/ (mode 0700;
// root is made when missing) and its run.txt, writes the first line, and
// syncs the file, the folder, root, and the folder above root when root was
// made here, so that the folder is on the disk before anything is created.
// It fails when the folder already exists.
func CreateJournal(root string, now func() time.Time) (*Journal, error) {
	return createJournal(root, now, (*os.File).Sync)
}

func createJournal(root string, now func() time.Time, sync func(*os.File) error) (*Journal, error) {
	_, err := os.Lstat(root)
	madeRoot := isNotExist(err)
	if err != nil && !madeRoot {
		return nil, errJournal
	}
	if err := os.MkdirAll(root, recordDirMode); err != nil {
		return nil, errJournal
	}
	dir := filepath.Join(root, now().UTC().Format(recordTimeFmt))
	if err := os.Mkdir(dir, recordDirMode); err != nil {
		return nil, errJournal
	}
	f, err := os.OpenFile(filepath.Join(dir, runFileName), os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, recordFileMode)
	if err != nil {
		return nil, errJournal
	}
	j := &Journal{root: root, dir: dir, f: f, now: now, sync: sync, announced: map[Kind]bool{}}
	if err := j.append(lineFormat, formatVersion); err != nil {
		_ = f.Close()
		return nil, err
	}
	dirs := []string{dir, root}
	if madeRoot {
		dirs = append(dirs, filepath.Dir(root))
	}
	for _, d := range dirs {
		if err := syncDir(d, sync); err != nil {
			_ = f.Close()
			return nil, errJournal
		}
	}
	return j, nil
}

// bind marks j as taken by a session. It fails for a journal that
// CreateJournal did not make, that is closed, or that a session took.
func (j *Journal) bind() bool {
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil || j.announced == nil || j.bound {
		return false
	}
	j.bound = true
	return true
}

// recordsRoot returns the folder of the records of every run (the parent of
// the folder of this run).
func (j *Journal) recordsRoot() string { return j.root }

// folder returns the name of the folder of this run in recordsRoot (its
// start time: the records are read in the order of these names).
func (j *Journal) folder() string { return filepath.Base(j.dir) }

// syncDir syncs the folder d, so that a name made in it is durable.
func syncDir(d string, sync func(*os.File) error) error {
	f, err := os.Open(d)
	if err != nil {
		return err
	}
	serr := sync(f)
	cerr := f.Close()
	if serr != nil {
		return serr
	}
	return cerr
}

// Dir returns the record folder.
func (j *Journal) Dir() string { return j.dir }

// Close closes run.txt. Nothing is appended after it.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil {
		return nil
	}
	err := j.f.Close()
	j.f = nil
	if err != nil {
		return errJournal
	}
	return nil
}

// append writes one line and syncs it. A failure marks the journal broken.
func (j *Journal) append(fields ...string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.appendLocked(fields...)
}

func (j *Journal) appendLocked(fields ...string) error {
	if j.f == nil || j.broken || j.ended {
		return errJournal
	}
	line := strings.Join(fields, "\t") + "\n"
	if _, err := j.f.WriteString(line); err != nil {
		j.broken = true
		return errJournal
	}
	if err := j.sync(j.f); err != nil {
		j.broken = true
		return errJournal
	}
	return nil
}

// saveMarker saves the marker of the run. It is called once, before the
// first creation; a creation is sent only after it returned nil (§3.5).
func (j *Journal) saveMarker(m Marker) error {
	if m.IsZero() {
		return errMarkerNotSaved
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.saved {
		if sameMarker(j.marker, m) {
			return nil
		}
		return errMarkerNotSaved
	}
	if err := j.appendLocked(lineMarker, m.String()); err != nil {
		return err
	}
	j.marker, j.saved = m, true
	return nil
}

// savedMarker returns the saved marker, and false when none is saved.
func (j *Journal) savedMarker() (Marker, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.marker, j.saved
}

// announce writes that an item of kind k is about to be created with the
// saved marker. It fails, and nothing may be created, unless the marker is
// saved and the line is durable. A second creation of a kind in one run is
// refused with errCreatedTwice, and nothing is written.
func (j *Journal) announce(k Kind) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.announced[k] {
		return errCreatedTwice
	}
	if !j.saved {
		return errMarkerNotSaved
	}
	j.announced[k] = true
	if err := j.appendLocked(lineCreating, k.String()); err != nil {
		return errMarkerNotSaved
	}
	return nil
}

func (j *Journal) created(it Item) error {
	return j.append(lineCreated, it.Kind.String(), strconv.Itoa(it.Number))
}

func (j *Journal) notCreated(k Kind) error { return j.append(lineNotCreated, k.String()) }

// swept writes that the sweep takes on it, an item of the run of marker m,
// before it touches it.
func (j *Journal) swept(it Item, m Marker) error {
	return j.append(lineSwept, it.Kind.String(), strconv.Itoa(it.Number), m.String())
}

// settledNone is the last field of a settled line that settles a creation
// as "nothing was made".
const settledNone = "none"

// settled writes that the creation of kind k announced by the earlier run of
// marker m is settled: with the item it (whose title has m), or, when it is
// nil, as nothing made. It is written before the item is touched.
func (j *Journal) settled(k Kind, m Marker, it *Item) error {
	last := settledNone
	if it != nil {
		last = strconv.Itoa(it.Number)
	}
	return j.append(lineSettled, k.String(), m.String(), last)
}

func (j *Journal) recovered(it Item) error {
	return j.append(lineRecovered, it.Kind.String(), strconv.Itoa(it.Number))
}

func (j *Journal) unrecovered(it Item, r RecoveryFailure) error {
	return j.append(lineUnrecovered, it.Kind.String(), strconv.Itoa(it.Number), r.String())
}

// Stage is a stage of a run whose start time run.txt keeps (J13 = k2).
type Stage int

// The stages, in the order of §3.4.
const (
	StagePreflight Stage = iota + 1
	StageToolList
	StageProbe
	StageSweep
	StageCalls
	StageRecovery
	StageExtras
	StageCleanup
)

var stageNames = map[Stage]string{
	StagePreflight: "preflight",
	StageToolList:  "tools-list",
	StageProbe:     "probe",
	StageSweep:     "sweep",
	StageCalls:     "calls",
	StageRecovery:  "recovery",
	StageExtras:    "extras",
	StageCleanup:   "cleanup",
}

// String returns the fixed word of the stage.
func (s Stage) String() string {
	if n, ok := stageNames[s]; ok {
		return n
	}
	return "unknown"
}

// stage writes that stage st starts now.
func (j *Journal) stage(st Stage) error {
	if _, ok := stageNames[st]; !ok {
		return errJournal
	}
	return j.append(lineStage, st.String(), j.now().UTC().Format(time.RFC3339))
}

// Versions are the versions of a run (§3.10). Each is kept only when it has
// the form of a version (a digest for the image); otherwise run.txt says
// "unknown". The caller reads them itself; this package checks only their
// form, not where they came from.
type Versions struct {
	// Relay is the version of the relay binary that the run built.
	Relay string
	// ImageDigest is the digest of the github-mcp-server image that the
	// run pinned.
	ImageDigest string
	// DockerServer is the server version that `docker version` reported.
	DockerServer string
	// Op is the version that `op --version` reported.
	Op string
}

var (
	versionPattern = regexp.MustCompile(`^v?[0-9]{1,6}(\.[0-9]{1,6}){1,3}([-+][0-9A-Za-z.-]{1,32})?$`)
	digestPattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// versionField returns v when it matches p, and "unknown" otherwise.
func versionField(v string, p *regexp.Regexp) string {
	if p.MatchString(v) {
		return v
	}
	return "unknown"
}

// writeVersions writes the versions.
func (j *Journal) writeVersions(v Versions) error {
	for _, kv := range [][2]string{
		{"relay", versionField(v.Relay, versionPattern)},
		{"image", versionField(v.ImageDigest, digestPattern)},
		{"docker-server", versionField(v.DockerServer, versionPattern)},
		{"op", versionField(v.Op, versionPattern)},
	} {
		if err := j.append(lineVersion, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// Counts are the counts of a run that the harness knows from outside the
// calls (§3.10). A negative value is written as "unknown".
type Counts struct {
	// Approvals is the number of approval dialogs the user says they saw.
	Approvals int
	// Hubs is the number of hubs that the run saw (expected 1).
	Hubs int
	// HubLogBytes is the size of hub.log before the cleanup.
	HubLogBytes int64
	// UncalledMethods and UncalledArgValues are the numbers of methods, and
	// of values of the other enum arguments, in the schema that the table
	// does not use (ToolListCheck).
	UncalledMethods   int
	UncalledArgValues int
}

// writeCounts writes the counts, and the counts that the rows give: the
// calls, the 403s that no permission fixes, and the rows skipped for a
// dependency (J12: run.txt counts them).
func (j *Journal) writeCounts(c Counts, rows []RowResult) error {
	calls, unfixable, skipped := 0, 0, 0
	for _, r := range rows {
		switch {
		case r.Outcome == OutcomeNotRun && r.Reason == ReasonDependency:
			skipped++
		case r.Outcome == OutcomeUnfixable403:
			unfixable++
		}
		if r.Outcome != OutcomeNotRun && r.Step != StepToolList {
			calls++
		}
	}
	for _, kv := range []struct {
		name string
		n    int64
	}{
		{"approvals", int64(c.Approvals)},
		{"hubs", int64(c.Hubs)},
		{"hub-log-bytes", c.HubLogBytes},
		{"uncalled-methods", int64(c.UncalledMethods)},
		{"uncalled-arg-values", int64(c.UncalledArgValues)},
		{"calls", int64(calls)},
		{"unfixable-403", int64(unfixable)},
		{"not-run-dependency", int64(skipped)},
	} {
		v := "unknown"
		if kv.n >= 0 {
			v = strconv.FormatInt(kv.n, 10)
		}
		if err := j.append(lineCount, kv.name, v); err != nil {
			return err
		}
	}
	return nil
}

// writeVerdict writes the verdict of the run.
func (j *Journal) writeVerdict(v Verdict) error { return j.append(lineVerdict, v.String()) }

// Cleanup is the fixed class of the cleanup of the hub and the temporary
// folder (§3.9, J13 = k2).
type Cleanup int

const (
	// CleanupDone means that every check of §3.9 passed and the temporary
	// folder was removed.
	CleanupDone Cleanup = iota + 1
	// CleanupKept means that the checks passed and the folder was kept
	// (--keep).
	CleanupKept
	// CleanupNotConfirmed means that a check did not pass; the folder was
	// left.
	CleanupNotConfirmed
)

// String returns the fixed word of the class.
func (c Cleanup) String() string {
	switch c {
	case CleanupDone:
		return "done"
	case CleanupKept:
		return "kept"
	case CleanupNotConfirmed:
		return "not-confirmed"
	}
	return "unknown"
}

// valid reports whether c is one of the constants.
func (c Cleanup) valid() bool { return c >= CleanupDone && c <= CleanupNotConfirmed }

// writeCleanup writes the class of the cleanup.
func (j *Journal) writeCleanup(c Cleanup) error { return j.append(lineCleanup, c.String()) }

// End is how a run ended.
type End int

const (
	// EndNormal is a run that went to its end.
	EndNormal End = iota + 1
	// EndInterrupted is a run that ended early (the first Ctrl-C, a refused
	// approval, a hub that did not start). It is still an ended run for the
	// sweep (§3.9).
	EndInterrupted
)

// String returns the fixed word.
func (e End) String() string {
	switch e {
	case EndNormal:
		return "normal"
	case EndInterrupted:
		return "interrupted"
	}
	return "unknown"
}

// valid reports whether e is one of the constants.
func (e End) valid() bool { return e == EndNormal || e == EndInterrupted }

// writeEnd writes the end line, the last line of run.txt. Only a run with an
// end line is one whose items the sweep may close without the user naming
// it (§3.9).
func (j *Journal) writeEnd(e End) error {
	if !e.valid() {
		return errJournal
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.appendLocked(lineEnd, e.String(), j.now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	j.ended = true
	return nil
}

// writeSummary writes summary.tsv: a header and one line per row.
func (j *Journal) writeSummary(rows []RowResult) error {
	var b strings.Builder
	b.WriteString(summaryHeader)
	for _, r := range rows {
		b.WriteString(summaryLine(r))
	}
	path := filepath.Join(j.dir, summaryFileName)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, recordFileMode)
	if err != nil {
		return errJournal
	}
	_, werr := f.WriteString(b.String())
	serr := j.sync(f)
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		return errJournal
	}
	// The name of the new file is durable only with its folder synced.
	if err := syncDir(j.dir, j.sync); err != nil {
		return errJournal
	}
	return nil
}

// summaryHeader is the first line of summary.tsv.
const summaryHeader = "row\ttool\tmethod\tpurpose\tresult\thttp_status\tduration_ms\treason\n"

// summaryLine returns the line of r. Every field is a constant of the table,
// a fixed word or a number; a status that is not three digits from 100 to
// 599 is written as none. The reason is the one of a call that was not made,
// or the fixed words of the failure of an unexpected one (AnswerFailure).
func summaryLine(r RowResult) string {
	reason := r.Reason.String()
	if r.Outcome == OutcomeUnexpected {
		reason = r.Failure.String()
	}
	status := "none"
	if r.Status != StatusNone && validStatus(r.Status) {
		status = strconv.Itoa(r.Status)
	}
	ms := r.Duration.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
		r.Step.Row(), r.Step.Tool(), r.Step.Method(), r.Purpose, r.Outcome, status, ms, reason)
}

// isNotExist reports whether err is a missing file.
func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }
