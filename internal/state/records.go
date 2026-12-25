package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// MetaName is the record of the current hub of a state directory. Only a hub
// that a relay started with --lock-fd and --state-dir writes it, while it
// holds the lock; it replaces the file at every start. Nothing removes it:
// neither the program nor, by its guidance, the user (§5.3).
const MetaName = "meta.json"

// LeftoversName is the record of what earlier hubs of the directory may have
// left behind (§5.3). Written by the same hubs, under the same lock.
const LeftoversName = "leftovers"

// MaxRecordBytes bounds meta.json and leftovers, on read and on write.
const MaxRecordBytes = 64 << 10

// MaxLeftovers bounds Leftovers.Entries.
const MaxLeftovers = 8

const (
	// recordVersion is the version of meta.json and leftovers.
	recordVersion = 1
	// rejectedSuffix is added to the name of a record that SetAside puts
	// aside.
	rejectedSuffix = ".rejected"
	// containerPrefix and containerRandLen give the form of the name of a
	// docker upstream: mcp-repo-relay-<name>-<8 hexadecimal digits> (D50;
	// internal/hub's containerName).
	containerPrefix  = "mcp-repo-relay-"
	containerRandLen = 8
	// minPID is the smallest process ID that a record may hold: 0 is no
	// process, and 1 is init.
	minPID = 2
)

// Meta is the content of meta.json, version 1.
type Meta struct {
	Version  int          `json:"version"` // 1
	Key      string       `json:"key"`     // must equal the Dir's key
	Root     string       `json:"root"`    // the repo root the key was made from
	Name     string       `json:"name"`    // the server name
	Kind     string       `json:"kind"`    // "exec" or "docker"
	HubPID   int          `json:"hub_pid"`
	Started  time.Time    `json:"started"` // when the hub started (UTC)
	Upstream MetaUpstream `json:"upstream"`
}

// UpstreamState is what a record knows of an upstream (§5.2).
type UpstreamState string

// The states of an upstream in a record.
const (
	UpstreamNone    UpstreamState = "none"    // nothing was started, or nothing of it is left (confirmed)
	UpstreamPending UpstreamState = "pending" // about to be started; exec: no pid yet
	UpstreamRunning UpstreamState = "running" // started; PID is set
)

// MetaUpstream is the upstream of a record: of meta.json, or of an entry of
// leftovers.
type MetaUpstream struct {
	State     UpstreamState `json:"state"`
	PID       int           `json:"pid,omitempty"`       // the child (exec) or the docker CLI (docker)
	Container string        `json:"container,omitempty"` // docker: the name (D50), from pending on
}

// Leftovers is the content of leftovers, version 1.
type Leftovers struct {
	Version int        `json:"version"` // 1
	Key     string     `json:"key"`     // must equal the Dir's key
	Entries []Leftover `json:"entries"` // oldest first, at most MaxLeftovers
	Dropped int        `json:"dropped"` // entries dropped at MaxLeftovers, in all
}

// Leftover is the upstream of an earlier hub whose state was not none.
type Leftover struct {
	HubPID   int          `json:"hub_pid"`
	Started  time.Time    `json:"started"` // of that hub
	Name     string       `json:"name"`    // the server name of that hub (Meta.Name)
	Kind     string       `json:"kind"`
	Upstream MetaUpstream `json:"upstream"` // pending or running
}

// ReadMeta and ReadLeftovers read with OpenPrivate. A missing file is
// (nil, nil). Anything else that is not a valid record of this Dir is an
// error, and the file is left as it is.
//
// A valid record is one that the rules of docs/dev/design/m3-lifecycle/ §3.1
// allow (see checkMeta and checkLeftovers), of at most MaxRecordBytes, whose
// bytes are exactly what this version writes for the decoded value: the
// value is encoded again, as WriteMeta and CarryOver encode it (indented
// JSON, times in UTC, a final line break), and the record is used only when
// the two are the same. So a duplicate or misspelt field, a missing field, a
// null, a time that is not in UTC, a string that JSON had to repair, and
// anything after the record are all refused. The errors name the file and
// the rule, and quote nothing of the record.
//
// The price: a later version that writes the records otherwise sees the
// records of this version as not valid (they are then set aside, Y10).
func (d *Dir) ReadMeta() (*Meta, error) {
	data, found, err := d.readRecord(MetaName)
	if err != nil || !found {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, d.invalidRecord(MetaName, errNotJSON)
	}
	if !sameEncoding(data, canonicalMeta(m)) {
		return nil, d.invalidRecord(MetaName, errNotCanonical)
	}
	if err := checkMeta(&m, d.Key); err != nil {
		return nil, d.invalidRecord(MetaName, err)
	}
	return &m, nil
}

// ReadLeftovers reads leftovers as ReadMeta reads meta.json (see there). A
// record of leftovers is checked on its own: it needs no meta.json.
func (d *Dir) ReadLeftovers() (*Leftovers, error) {
	data, found, err := d.readRecord(LeftoversName)
	if err != nil || !found {
		return nil, err
	}
	var l Leftovers
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, d.invalidRecord(LeftoversName, errNotJSON)
	}
	if !sameEncoding(data, canonicalLeftovers(l)) {
		return nil, d.invalidRecord(LeftoversName, errNotCanonical)
	}
	if err := checkLeftovers(&l, d.Key); err != nil {
		return nil, d.invalidRecord(LeftoversName, err)
	}
	return &l, nil
}

// WriteMeta writes m atomically (0600). It sets Key, and refuses an m that
// is not valid or is larger than MaxRecordBytes.
//
// The file gets Started in UTC; m itself changes only in Key. A record that
// would not come back the same from its JSON (a root that is not valid
// UTF-8, say) is refused too. A refusal writes nothing and leaves the file
// as it was.
func (d *Dir) WriteMeta(m *Meta) error {
	if m == nil {
		return errors.New("refused to write meta.json: no record")
	}
	m.Key = d.Key
	if err := checkMeta(m, d.Key); err != nil {
		return fmt.Errorf("refused to write meta.json: %w", err)
	}
	out := canonicalMeta(*m)
	data, err := encodeRecord(MetaName, out)
	if err != nil {
		return err
	}
	var back Meta
	if err := json.Unmarshal(data, &back); err != nil || back != out {
		return fmt.Errorf("refused to write meta.json: %w", errNoRoundTrip)
	}
	return d.writeFileAtomic(MetaName, data, time.Time{})
}

// CarryOver adds the upstream of prev to leftovers when its state is not
// none (§5.3). An entry with the HubPID and Started of one already there is
// not added again. Past MaxLeftovers the oldest go and Dropped grows.
//
// prev is the meta.json of the earlier hub, as [Dir.ReadMeta] returned it; a
// nil prev (no record) adds nothing. A prev that is not a valid record of
// this Dir is an error. So is a leftovers that [Dir.ReadLeftovers] refuses:
// then nothing is written, and the file is left as it is (the caller sets
// it aside first, docs/dev/design/m3-lifecycle/ §5.3). Started is compared as
// an instant (time.Time.Equal), whatever its location.
//
// Dropped stops at math.MaxInt (it saturates): from there on it means "at
// least that many", and entries still go at MaxLeftovers, so that the hub
// keeps starting. The record is written as WriteMeta writes, with the same
// check that it comes back the same from its JSON.
func (d *Dir) CarryOver(prev *Meta) error {
	if prev == nil {
		return nil
	}
	if err := checkMeta(prev, d.Key); err != nil {
		return fmt.Errorf("refused to carry over meta.json: %w", err)
	}
	if prev.Upstream.State == UpstreamNone {
		return nil
	}
	l, err := d.ReadLeftovers()
	if err != nil {
		return err
	}
	if l == nil {
		l = &Leftovers{Version: recordVersion, Key: d.Key}
	}
	for _, e := range l.Entries {
		if e.HubPID == prev.HubPID && e.Started.Equal(prev.Started) {
			return nil
		}
	}
	l.Entries = append(l.Entries, Leftover{
		HubPID:   prev.HubPID,
		Started:  prev.Started.UTC(),
		Name:     prev.Name,
		Kind:     prev.Kind,
		Upstream: prev.Upstream,
	})
	if over := len(l.Entries) - MaxLeftovers; over > 0 {
		l.Entries = l.Entries[over:]
		if l.Dropped > math.MaxInt-over {
			l.Dropped = math.MaxInt
		} else {
			l.Dropped += over
		}
	}
	if err := checkLeftovers(l, d.Key); err != nil {
		return fmt.Errorf("refused to write leftovers: %w", err)
	}
	out := canonicalLeftovers(*l)
	data, err := encodeRecord(LeftoversName, out)
	if err != nil {
		return err
	}
	var back Leftovers
	if err := json.Unmarshal(data, &back); err != nil || !sameLeftovers(&back, &out) {
		return fmt.Errorf("refused to write leftovers: %w", errNoRoundTrip)
	}
	return d.writeFileAtomic(LeftoversName, data, time.Time{})
}

// SetAside renames name (MetaName or LeftoversName) to name+".rejected",
// replacing an earlier one (§5.3, Y10). Before that it checks an existing
// destination with Lstat: only a regular file of the current user may be
// replaced; anything else (a link, a directory) is an error, and nothing is
// renamed.
//
// The rename does not follow a symbolic link at name: a link is set aside as
// a link. When name and the destination are the same file (two hard links
// of one file, where rename(2) does nothing and succeeds), it is an error
// too, and nothing changes. The check and the rename are two steps: a
// process of the current user can change the destination in between. The
// state directory is trusted to the processes of its user ([Open]; D33),
// and the caller holds the lock, so no hub of the key does that.
func (d *Dir) SetAside(name string) error {
	if name != MetaName && name != LeftoversName {
		return fmt.Errorf("only %s and %s can be set aside", MetaName, LeftoversName)
	}
	src := filepath.Join(d.Path, name)
	dst := src + rejectedSuffix
	info, err := os.Lstat(dst)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file; %q was not set aside", dst, src)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("cannot tell the owner of %q; %q was not set aside", dst, src)
		}
		if int(stat.Uid) != os.Geteuid() {
			return fmt.Errorf("%w: %q is owned by another user; %q was not set aside", ErrNotPrivate, dst, src)
		}
		srcInfo, err := os.Lstat(src)
		if err != nil {
			return pathError("set aside", src, err)
		}
		if os.SameFile(srcInfo, info) {
			return fmt.Errorf("%q and %q are the same file; %q was not set aside", src, dst, src)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return pathError("check", dst, err)
	}
	if err := os.Rename(src, dst); err != nil {
		return pathError("set aside", src, err)
	}
	return nil
}

// The fixed reasons of the errors about the form of a record. The errors of
// encoding/json quote the record, so they are not shown.
var (
	errNotJSON      = errors.New("it is not a JSON object of the record")
	errNotCanonical = errors.New("it is not written as this version writes its records")
	errNoRoundTrip  = errors.New("it would not come back the same from its JSON")
)

// readRecord reads the record name, up to MaxRecordBytes, with OpenPrivate.
// found is false, with no error, when the file is missing.
func (d *Dir) readRecord(name string) (data []byte, found bool, err error) {
	data, err = d.readSmallFile(name, MaxRecordBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// invalidRecord returns the error for the record name that broke a rule.
func (d *Dir) invalidRecord(name string, why error) error {
	return fmt.Errorf("the record %q is not valid (%w); it was left as it is", filepath.Join(d.Path, name), why)
}

// encodeRecord encodes v as this version writes the record name: indented
// JSON and a final line break. More than MaxRecordBytes is an error.
func encodeRecord(name string, v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, opError("refused to write "+name, err)
	}
	data = append(data, '\n')
	if len(data) > MaxRecordBytes {
		return nil, fmt.Errorf("refused to write %s: %d bytes, over the limit of %d", name, len(data), MaxRecordBytes)
	}
	return data, nil
}

// sameEncoding reports whether data is exactly what encodeRecord gives for
// v.
func sameEncoding(data []byte, v any) bool {
	again, err := encodeRecord("", v)
	return err == nil && bytes.Equal(again, data)
}

// canonicalMeta returns m as this version writes it: Started in UTC.
func canonicalMeta(m Meta) Meta {
	m.Started = m.Started.UTC()
	return m
}

// canonicalLeftovers returns l as this version writes it: the entries in a
// new slice that is never nil, each Started in UTC.
func canonicalLeftovers(l Leftovers) Leftovers {
	entries := make([]Leftover, len(l.Entries))
	for i, e := range l.Entries {
		e.Started = e.Started.UTC()
		entries[i] = e
	}
	l.Entries = entries
	return l
}

// sameLeftovers reports whether a and b hold the same record.
func sameLeftovers(a, b *Leftovers) bool {
	return a.Version == b.Version && a.Key == b.Key && a.Dropped == b.Dropped && slices.Equal(a.Entries, b.Entries)
}

// checkMeta checks m against the rules of a record (docs/dev/design/m3-lifecycle/
// §3.1) for the directory of key. The errors quote nothing of m.
func checkMeta(m *Meta, key string) error {
	switch {
	case m.Version != recordVersion:
		return errors.New("its version is not 1")
	case m.Key != key:
		return errors.New("its key is not the key of the state directory")
	case !filepath.IsAbs(m.Root):
		return errors.New("its root is not an absolute path")
	}
	return checkHub(m.HubPID, m.Started, m.Name, m.Kind, m.Upstream, false)
}

// checkLeftovers checks l as checkMeta does m.
func checkLeftovers(l *Leftovers, key string) error {
	switch {
	case l.Version != recordVersion:
		return errors.New("its version is not 1")
	case l.Key != key:
		return errors.New("its key is not the key of the state directory")
	case len(l.Entries) > MaxLeftovers:
		return fmt.Errorf("it has more than %d entries", MaxLeftovers)
	case l.Dropped < 0:
		return errors.New("its count of dropped entries is negative")
	}
	for i, e := range l.Entries {
		if err := checkHub(e.HubPID, e.Started, e.Name, e.Kind, e.Upstream, true); err != nil {
			return fmt.Errorf("entry %d: %w", i, err)
		}
	}
	return nil
}

// checkHub checks what meta.json and an entry of leftovers both hold. An
// entry (leftover) cannot have an upstream that is none.
func checkHub(hubPID int, started time.Time, name, kind string, u MetaUpstream, leftover bool) error {
	switch {
	case hubPID < minPID:
		return errors.New("its hub_pid is not a process ID")
	case started.IsZero():
		return errors.New("its started time is zero")
	case !ValidName(name):
		return errors.New("its name is not a valid server name")
	case kind != "exec" && kind != "docker":
		return errors.New(`its kind is not "exec" or "docker"`)
	}
	switch u.State {
	case UpstreamNone:
		if leftover {
			return errors.New("its upstream is none")
		}
		if u.PID != 0 || u.Container != "" {
			return errors.New("its upstream is none but has a pid or a container")
		}
		return nil
	case UpstreamPending:
		if u.PID != 0 {
			return errors.New("its upstream is pending but has a pid")
		}
	case UpstreamRunning:
		if u.PID < minPID {
			return errors.New("its upstream is running without a pid")
		}
	default:
		return errors.New("its upstream has no known state")
	}
	if kind == "docker" {
		if !validContainer(u.Container, name) {
			return errors.New("its container is not a name that the hub of its server gives")
		}
	} else if u.Container != "" {
		return errors.New("its upstream is exec but has a container")
	}
	return nil
}

// validContainer reports whether c is mcp-repo-relay-<name>-<8 lowercase
// hexadecimal digits> (D50).
func validContainer(c, name string) bool {
	rest, ok := strings.CutPrefix(c, containerPrefix+name+"-")
	if !ok || len(rest) != containerRandLen {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if !isLowerHex(rest[i]) {
			return false
		}
	}
	return true
}

// isLowerHex reports whether c is a lowercase hexadecimal digit.
func isLowerHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f'
}
