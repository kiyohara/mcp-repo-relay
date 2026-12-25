package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// testStarted is a start time of a hub in the records of these tests.
var testStarted = time.Date(2026, 12, 8, 1, 2, 3, 456789000, time.UTC)

// testContainer is a container name of the server "github" (D50).
const testContainer = "mcp-repo-relay-github-0123abcd"

// validMeta returns a valid record of d with the upstream u.
func validMeta(d *Dir, kind string, u MetaUpstream) *Meta {
	return &Meta{
		Version:  1,
		Key:      d.Key,
		Root:     "/repo",
		Name:     "github",
		Kind:     kind,
		HubPID:   1234,
		Started:  testStarted,
		Upstream: u,
	}
}

// running returns the upstream of a running hub of kind.
func running(kind string) MetaUpstream {
	if kind == "docker" {
		return MetaUpstream{State: UpstreamRunning, PID: 2345, Container: testContainer}
	}
	return MetaUpstream{State: UpstreamRunning, PID: 2345}
}

// encoded returns v encoded as this version writes a record, without the
// checks of WriteMeta and CarryOver.
func encoded(t testing.TB, v any) []byte {
	t.Helper()
	data, err := encodeRecord("test", v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// writeJSON writes v as the record name of d, as this version encodes it,
// but without the checks of WriteMeta and CarryOver.
func writeJSON(t testing.TB, d *Dir, name string, v any) {
	t.Helper()
	writeMode(t, filepath.Join(d.Path, name), encoded(t, v), 0o600)
}

// replaced returns s with old replaced by with once, and fails the test when
// s does not hold old.
func replaced(t testing.TB, s, old, with string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("%q is not in the record:\n%s", old, s)
	}
	return strings.Replace(s, old, with, 1)
}

// names lists the names in the state directory of d.
func names(t testing.TB, d *Dir) []string {
	t.Helper()
	got, err := readNames(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

// sameMeta reports whether a and b hold the same record (Started as an
// instant).
func sameMeta(a, b *Meta) bool {
	x, y := *a, *b
	x.Started, y.Started = time.Time{}, time.Time{}
	return x == y && a.Started.Equal(b.Started)
}

func TestMetaRoundTrip(t *testing.T) {
	d := openTestDir(t)
	for _, u := range []struct {
		kind string
		up   MetaUpstream
	}{
		{"exec", MetaUpstream{State: UpstreamNone}},
		{"exec", MetaUpstream{State: UpstreamPending}},
		{"exec", running("exec")},
		{"docker", MetaUpstream{State: UpstreamNone}},
		{"docker", MetaUpstream{State: UpstreamPending, Container: testContainer}},
		{"docker", running("docker")},
	} {
		m := validMeta(d, u.kind, u.up)
		m.Key = ""
		// A time in another location is written in UTC.
		m.Started = testStarted.In(time.FixedZone("UTC+9", 9*60*60))
		if err := d.WriteMeta(m); err != nil {
			t.Fatalf("%s %s: WriteMeta: %v", u.kind, u.up.State, err)
		}
		if m.Key != d.Key {
			t.Errorf("WriteMeta did not set Key: %q", m.Key)
		}
		if m.Started.Location() == time.UTC {
			t.Error("WriteMeta changed Started of its argument")
		}
		requireMode(t, filepath.Join(d.Path, MetaName), 0o600)
		got, err := d.ReadMeta()
		if err != nil {
			t.Fatalf("%s %s: ReadMeta: %v", u.kind, u.up.State, err)
		}
		if !sameMeta(got, m) {
			t.Errorf("ReadMeta = %+v, want %+v", got, m)
		}
		if got.Started.Location() != time.UTC {
			t.Errorf("Started was read in %v, want UTC", got.Started.Location())
		}
	}
	if got := names(t, d); !slices.Equal(got, []string{MetaName}) {
		t.Errorf("the state directory holds %q, want only %s", got, MetaName)
	}
}

func TestReadRecordsMissing(t *testing.T) {
	d := openTestDir(t)
	if m, err := d.ReadMeta(); m != nil || err != nil {
		t.Errorf("ReadMeta = %v, %v; want nil, nil", m, err)
	}
	if l, err := d.ReadLeftovers(); l != nil || err != nil {
		t.Errorf("ReadLeftovers = %v, %v; want nil, nil", l, err)
	}
	if got := names(t, d); len(got) != 0 {
		t.Errorf("reading created %q", got)
	}
}

// readRecord reads the record name of d with ReadMeta or ReadLeftovers and
// returns the error; it fails the test when a record comes back with it.
func readRecordOf(t *testing.T, d *Dir, name string) error {
	t.Helper()
	if name == MetaName {
		m, err := d.ReadMeta()
		if m != nil {
			t.Errorf("ReadMeta returned a record: %+v", m)
		}
		return err
	}
	l, err := d.ReadLeftovers()
	if l != nil {
		t.Errorf("ReadLeftovers returned a record: %+v", l)
	}
	return err
}

func TestReadRecordsRefusesFiles(t *testing.T) {
	// What is not a private regular file is not read, and is left as it is.
	for _, name := range []string{MetaName, LeftoversName} {
		t.Run(name, func(t *testing.T) {
			d := openTestDir(t)
			valid := func() any {
				if name == MetaName {
					return validMeta(d, "exec", running("exec"))
				}
				return &Leftovers{Version: 1, Key: d.Key, Entries: []Leftover{}}
			}
			path := filepath.Join(d.Path, name)
			// A valid record elsewhere, for the links to point to.
			other := filepath.Join(d.Path, "elsewhere")
			data := encoded(t, valid())
			writeMode(t, other, data, 0o600)

			for _, tc := range []struct {
				what       string
				make       func()
				notPrivate bool
			}{
				{"link with a target", func() { symlink(t, other, path) }, false},
				{"link without a target", func() { symlink(t, filepath.Join(d.Path, "nothing"), path) }, false},
				{"directory", func() { mkdirMode(t, path, 0o700) }, false},
				{"group read", func() { writeMode(t, path, data, 0o640) }, true},
				{"group write", func() { writeMode(t, path, data, 0o620) }, true},
				{"other read", func() { writeMode(t, path, data, 0o604) }, true},
				{"other write", func() { writeMode(t, path, data, 0o602) }, true},
			} {
				tc.make()
				before := takeSnapshot(t, path)
				err := readRecordOf(t, d, name)
				if err == nil {
					t.Errorf("%s: no error", tc.what)
				}
				if tc.notPrivate && !errors.Is(err, ErrNotPrivate) {
					t.Errorf("%s: error %v, want ErrNotPrivate", tc.what, err)
				}
				requireSame(t, path, before)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}

			mkfifo(t, path)
			if err := returnsWithoutWriter(t, path, func() error { return readRecordOf(t, d, name) }); err == nil {
				t.Error("FIFO: no error")
			}
			requireSame(t, path, snapshot{typ: fs.ModeNamedPipe})
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}

			if os.Geteuid() == 0 {
				writeMode(t, path, data, 0o600)
				if err := os.Chown(path, 12345, -1); err != nil {
					t.Fatal(err)
				}
				before := takeSnapshot(t, path)
				if err := readRecordOf(t, d, name); !errors.Is(err, ErrNotPrivate) {
					t.Errorf("a file of another user: error %v, want ErrNotPrivate", err)
				}
				requireSame(t, path, before)
			}
		})
	}
}

// testEntry is a valid entry of leftovers.
var testEntry = Leftover{HubPID: 1234, Started: testStarted, Name: "github", Kind: "docker", Upstream: MetaUpstream{State: UpstreamRunning, PID: 2345, Container: testContainer}}

func TestReadRecordsRefusesContent(t *testing.T) {
	// A record is used only when its bytes are exactly what this version
	// writes for the value read (docs/dev/design/m3-lifecycle/ §3.1): anything
	// else is an error, and the file is left as it is.
	d := openTestDir(t)
	meta := string(encoded(t, validMeta(d, "docker", running("docker"))))
	leftovers := string(encoded(t, &Leftovers{Version: 1, Key: d.Key, Entries: []Leftover{testEntry}}))
	const started = `"started": "2026-12-08T01:02:03.456789Z"`
	const startedJST = `"started": "2026-12-08T10:02:03.456789+09:00"`
	for _, rec := range []struct {
		name  string
		valid string
		bad   map[string]string
	}{
		{MetaName, meta, map[string]string{
			"duplicate name":           replaced(t, meta, `"name": "github",`, `"name": "other",`+"\n  "+`"name": "github",`),
			"missing root":             replaced(t, meta, `"root": "/repo",`+"\n  ", ""),
			"time not in UTC":          replaced(t, meta, started, startedJST),
			"string that was repaired": replaced(t, meta, `"root": "/repo"`, "\"root\": \"/re\xffpo\""),
			"field in another case":    replaced(t, meta, `"hub_pid"`, `"Hub_PID"`),
		}},
		{LeftoversName, leftovers, map[string]string{
			// The later field wins in Go: an entry would be hidden.
			"duplicate entries": replaced(t, leftovers, `"dropped": 0`, `"entries": [],`+"\n  "+`"dropped": 0`),
			"missing entries": string(encoded(t, struct {
				Version int    `json:"version"`
				Key     string `json:"key"`
				Dropped int    `json:"dropped"`
			}{1, d.Key, 0})),
			"null entries":          string(encoded(t, &Leftovers{Version: 1, Key: d.Key})),
			"time not in UTC":       replaced(t, leftovers, started, startedJST),
			"field in another case": replaced(t, leftovers, `"dropped"`, `"Dropped"`),
		}},
	} {
		common := map[string]string{
			"empty":              "",
			"broken JSON":        `{"version": 1,`,
			"not an object":      `[1, 2]`,
			"null":               "null\n",
			"compact":            string(mustCompact(t, rec.valid)),
			"no final line":      strings.TrimSuffix(rec.valid, "\n"),
			"white space after":  rec.valid + " \n",
			"something after":    rec.valid + "{}\n",
			"version 2":          replaced(t, rec.valid, `"version": 1`, `"version": 2`),
			"other key":          replaced(t, rec.valid, d.Key, "0123456789abcdef"),
			"unknown field":      replaced(t, rec.valid, "{\n  ", "{\n  "+`"extra": true,`+"\n  "),
			"duplicate version":  replaced(t, rec.valid, "{\n  ", "{\n  "+`"version": 1,`+"\n  "),
			"field in uppercase": replaced(t, rec.valid, `"version"`, `"VERSION"`),
			"too large":          rec.valid + strings.Repeat(" ", MaxRecordBytes),
		}
		for what, content := range common {
			rec.bad[what] = content
		}
		path := filepath.Join(d.Path, rec.name)
		for what, content := range rec.bad {
			if content == rec.valid {
				t.Fatalf("%s %s: the case did not change the record", rec.name, what)
			}
			writeMode(t, path, []byte(content), 0o600)
			if err := readRecordOf(t, d, rec.name); err == nil {
				t.Errorf("%s %s: no error", rec.name, what)
			}
			requireSame(t, path, snapshot{content: []byte(content)})
		}
		// The record as written is read.
		writeMode(t, path, []byte(rec.valid), 0o600)
		var err error
		if rec.name == MetaName {
			_, err = d.ReadMeta()
		} else {
			_, err = d.ReadLeftovers()
		}
		if err != nil {
			t.Errorf("%s: the valid record was not read: %v", rec.name, err)
		}
	}
}

// mustCompact returns the JSON s without its white space.
func mustCompact(t testing.TB, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(s)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCarryOverOverDuplicateEntries(t *testing.T) {
	// A leftovers with a second "entries" (which would hide the first) is
	// refused: CarryOver writes nothing, and the file stays.
	d := openTestDir(t)
	content := replaced(t, string(encoded(t, &Leftovers{Version: 1, Key: d.Key, Entries: []Leftover{testEntry}})),
		`"dropped": 0`, `"entries": [],`+"\n  "+`"dropped": 0`)
	path := filepath.Join(d.Path, LeftoversName)
	writeMode(t, path, []byte(content), 0o600)
	prev := validMeta(d, "exec", running("exec"))
	prev.HubPID = 5555
	if err := d.CarryOver(prev); err == nil {
		t.Error("CarryOver wrote over a record with two entries fields")
	}
	requireSame(t, path, snapshot{content: []byte(content)})
}

func TestWriteMetaRoundTrip(t *testing.T) {
	// What would not come back the same from its JSON is not written: a
	// root that is not valid UTF-8 (JSON would turn the byte into U+FFFD,
	// and the root would no longer be the one the key was made from).
	d := openTestDir(t)
	path := filepath.Join(d.Path, MetaName)
	if err := d.WriteMeta(validMeta(d, "exec", running("exec"))); err != nil {
		t.Fatal(err)
	}
	before := takeSnapshot(t, path)
	bad := validMeta(d, "exec", running("exec"))
	bad.Root = "/re\xffpo"
	if err := d.WriteMeta(bad); err == nil {
		t.Error("WriteMeta wrote a root that is not valid UTF-8")
	}
	requireSame(t, path, before)

	// Characters that JSON escapes come back the same.
	odd := validMeta(d, "exec", running("exec"))
	odd.Root = "/a&b<c>\u2028d \"e\" \\f\u00e9"
	if err := d.WriteMeta(odd); err != nil {
		t.Fatal(err)
	}
	got, err := d.ReadMeta()
	if err != nil || got.Root != odd.Root {
		t.Errorf("ReadMeta = %+v, %v; want the root %q", got, err, odd.Root)
	}
}

func TestWriteMetaSize(t *testing.T) {
	// A record of exactly MaxRecordBytes is written and read; one byte more
	// is refused, and the record there stays.
	d := openTestDir(t)
	path := filepath.Join(d.Path, MetaName)
	m := validMeta(d, "exec", running("exec"))
	m.Root = "/"
	pad := MaxRecordBytes - len(encoded(t, m))
	m.Root = "/" + strings.Repeat("a", pad)
	if n := len(encoded(t, m)); n != MaxRecordBytes {
		t.Fatalf("the record has %d bytes, want %d", n, MaxRecordBytes)
	}
	if err := d.WriteMeta(m); err != nil {
		t.Fatalf("WriteMeta of %d bytes: %v", MaxRecordBytes, err)
	}
	if got, err := d.ReadMeta(); err != nil || got.Root != m.Root {
		t.Fatalf("ReadMeta of %d bytes: %v", MaxRecordBytes, err)
	}
	before := takeSnapshot(t, path)
	m.Root += "a"
	if err := d.WriteMeta(m); err == nil {
		t.Errorf("WriteMeta wrote %d bytes", MaxRecordBytes+1)
	}
	requireSame(t, path, before)
}

// metaCases are records that break one rule of docs/dev/design/m3-lifecycle/
// §3.1 each.
func metaCases(d *Dir) map[string]*Meta {
	m := func(kind string, u MetaUpstream, change func(*Meta)) *Meta {
		r := validMeta(d, kind, u)
		if change != nil {
			change(r)
		}
		return r
	}
	none := MetaUpstream{State: UpstreamNone}
	return map[string]*Meta{
		"version 0":                          m("exec", none, func(r *Meta) { r.Version = 0 }),
		"version 2":                          m("exec", none, func(r *Meta) { r.Version = 2 }),
		"relative root":                      m("exec", none, func(r *Meta) { r.Root = "repo" }),
		"no root":                            m("exec", none, func(r *Meta) { r.Root = "" }),
		"no name":                            m("exec", none, func(r *Meta) { r.Name = "" }),
		"reserved name":                      m("exec", none, func(r *Meta) { r.Name = "ps" }),
		"name with a space":                  m("exec", none, func(r *Meta) { r.Name = "a b" }),
		"no kind":                            m("exec", none, func(r *Meta) { r.Kind = "" }),
		"other kind":                         m("exec", none, func(r *Meta) { r.Kind = "podman" }),
		"hub pid 0":                          m("exec", none, func(r *Meta) { r.HubPID = 0 }),
		"hub pid 1":                          m("exec", none, func(r *Meta) { r.HubPID = 1 }),
		"negative hub pid":                   m("exec", none, func(r *Meta) { r.HubPID = -5 }),
		"zero started":                       m("exec", none, func(r *Meta) { r.Started = time.Time{} }),
		"no state":                           m("exec", MetaUpstream{}, nil),
		"unknown state":                      m("exec", MetaUpstream{State: "gone"}, nil),
		"none with a pid":                    m("exec", MetaUpstream{State: UpstreamNone, PID: 2345}, nil),
		"docker none with a container":       m("docker", MetaUpstream{State: UpstreamNone, Container: testContainer}, nil),
		"exec pending with a pid":            m("exec", MetaUpstream{State: UpstreamPending, PID: 2345}, nil),
		"docker pending with a pid":          m("docker", MetaUpstream{State: UpstreamPending, PID: 2345, Container: testContainer}, nil),
		"running without a pid":              m("exec", MetaUpstream{State: UpstreamRunning}, nil),
		"running with pid 1":                 m("exec", MetaUpstream{State: UpstreamRunning, PID: 1}, nil),
		"exec with a container":              m("exec", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: testContainer}, nil),
		"docker pending without a container": m("docker", MetaUpstream{State: UpstreamPending}, nil),
		"docker running without a container": m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345}, nil),
		"container of another server":        m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: "mcp-repo-relay-other-0123abcd"}, nil),
		"container with uppercase digits":    m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: "mcp-repo-relay-github-0123ABCD"}, nil),
		"container with 7 digits":            m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: "mcp-repo-relay-github-0123abc"}, nil),
		"container with 9 digits":            m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: "mcp-repo-relay-github-0123abcde"}, nil),
		"container without the prefix":       m("docker", MetaUpstream{State: UpstreamRunning, PID: 2345, Container: "github-0123abcd"}, nil),
	}
}

func TestMetaRules(t *testing.T) {
	d := openTestDir(t)
	path := filepath.Join(d.Path, MetaName)
	for what, m := range metaCases(d) {
		// On read.
		writeJSON(t, d, MetaName, m)
		before := takeSnapshot(t, path)
		if got, err := d.ReadMeta(); err == nil {
			t.Errorf("%s: ReadMeta accepted %+v", what, got)
		}
		requireSame(t, path, before)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}

		// On write: nothing is written.
		if err := d.WriteMeta(m); err == nil {
			t.Errorf("%s: WriteMeta accepted it", what)
		}
		if got := names(t, d); len(got) != 0 {
			t.Errorf("%s: WriteMeta left %q", what, got)
		}
	}

	// A refused write leaves the record that is there as it was.
	if err := d.WriteMeta(validMeta(d, "exec", running("exec"))); err != nil {
		t.Fatal(err)
	}
	before := takeSnapshot(t, path)
	if err := d.WriteMeta(metaCases(d)["zero started"]); err == nil {
		t.Error("WriteMeta accepted a zero start")
	}
	requireSame(t, path, before)
	if err := d.WriteMeta(nil); err == nil {
		t.Error("WriteMeta accepted nil")
	}
	requireSame(t, path, before)

	// A key that is not the directory's: on read only (WriteMeta sets Key).
	other := validMeta(d, "exec", running("exec"))
	other.Key = "0123456789abcdef"
	writeJSON(t, d, MetaName, other)
	if _, err := d.ReadMeta(); err == nil {
		t.Error("ReadMeta accepted the record of another key")
	}
}

func TestLeftoversRules(t *testing.T) {
	d := openTestDir(t)
	entry := Leftover{HubPID: 1234, Started: testStarted, Name: "github", Kind: "docker", Upstream: running("docker")}
	l := func(change func(*Leftovers)) *Leftovers {
		r := &Leftovers{Version: 1, Key: d.Key, Entries: []Leftover{entry}}
		change(r)
		return r
	}
	nine := make([]Leftover, MaxLeftovers+1)
	for i := range nine {
		nine[i] = entry
		nine[i].HubPID = 1000 + i
	}
	path := filepath.Join(d.Path, LeftoversName)
	for what, rec := range map[string]*Leftovers{
		"version 2":               l(func(r *Leftovers) { r.Version = 2 }),
		"other key":               l(func(r *Leftovers) { r.Key = "0123456789abcdef" }),
		"negative dropped":        l(func(r *Leftovers) { r.Dropped = -1 }),
		"too many entries":        l(func(r *Leftovers) { r.Entries = nine }),
		"entry without a name":    l(func(r *Leftovers) { r.Entries[0].Name = "" }),
		"entry with a bad name":   l(func(r *Leftovers) { r.Entries[0].Name = "../x" }),
		"entry pending with pid":  l(func(r *Leftovers) { r.Entries[0].Upstream.State = UpstreamPending }),
		"entry with zero started": l(func(r *Leftovers) { r.Entries[0].Started = time.Time{} }),
		"entry with hub pid 0":    l(func(r *Leftovers) { r.Entries[0].HubPID = 0 }),
		"entry without a kind":    l(func(r *Leftovers) { r.Entries[0].Kind = "" }),
		"entry that is none":      l(func(r *Leftovers) { r.Entries[0].Upstream = MetaUpstream{State: UpstreamNone} }),
		// The container is checked against the entry's own name.
		"container of another name": l(func(r *Leftovers) { r.Entries[0].Name = "gitlab" }),
	} {
		writeJSON(t, d, LeftoversName, rec)
		before := takeSnapshot(t, path)
		if got, err := d.ReadLeftovers(); err == nil {
			t.Errorf("%s: ReadLeftovers accepted %+v", what, got)
		}
		requireSame(t, path, before)
	}

	// A valid record is read without meta.json, for both kinds and states,
	// with entries of other server names, and with dropped entries only.
	valid := &Leftovers{Version: 1, Key: d.Key, Dropped: 3, Entries: []Leftover{
		entry,
		{HubPID: 1235, Started: testStarted.Add(time.Minute), Name: "gitlab", Kind: "docker", Upstream: MetaUpstream{State: UpstreamPending, Container: "mcp-repo-relay-gitlab-ffffffff"}},
		{HubPID: 1236, Started: testStarted.Add(2 * time.Minute), Name: "github", Kind: "exec", Upstream: MetaUpstream{State: UpstreamPending}},
		{HubPID: 1237, Started: testStarted.Add(3 * time.Minute), Name: "github", Kind: "exec", Upstream: running("exec")},
	}}
	for _, rec := range []*Leftovers{valid, {Version: 1, Key: d.Key, Entries: []Leftover{}, Dropped: 5}} {
		writeJSON(t, d, LeftoversName, rec)
		got, err := d.ReadLeftovers()
		if err != nil {
			t.Fatalf("ReadLeftovers: %v", err)
		}
		if got.Dropped != rec.Dropped || len(got.Entries) != len(rec.Entries) {
			t.Fatalf("ReadLeftovers = %+v, want %+v", got, rec)
		}
		for i := range rec.Entries {
			a, b := got.Entries[i], rec.Entries[i]
			if a.HubPID != b.HubPID || !a.Started.Equal(b.Started) || a.Name != b.Name || a.Kind != b.Kind || a.Upstream != b.Upstream {
				t.Errorf("entry %d = %+v, want %+v", i, a, b)
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(d.Path, MetaName)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("meta.json is there (%v)", err)
	}
}

// pidsOf returns the hub pids of the entries of l.
func pidsOf(l *Leftovers) []int {
	var pids []int
	for _, e := range l.Entries {
		pids = append(pids, e.HubPID)
	}
	return pids
}

func TestCarryOver(t *testing.T) {
	d := openTestDir(t)

	// Nothing to carry over: no file.
	if err := d.CarryOver(nil); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"exec", "docker"} {
		if err := d.CarryOver(validMeta(d, kind, MetaUpstream{State: UpstreamNone})); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(t, d); len(got) != 0 {
		t.Fatalf("CarryOver of nothing left %q", got)
	}

	prev := validMeta(d, "docker", running("docker"))
	if err := d.CarryOver(prev); err != nil {
		t.Fatal(err)
	}
	requireMode(t, filepath.Join(d.Path, LeftoversName), 0o600)
	l, err := d.ReadLeftovers()
	if err != nil {
		t.Fatal(err)
	}
	want := Leftover{HubPID: prev.HubPID, Started: prev.Started, Name: prev.Name, Kind: prev.Kind, Upstream: prev.Upstream}
	if l.Version != 1 || l.Key != d.Key || l.Dropped != 0 || len(l.Entries) != 1 {
		t.Fatalf("leftovers = %+v", l)
	}
	if e := l.Entries[0]; e.HubPID != want.HubPID || !e.Started.Equal(want.Started) || e.Name != want.Name || e.Kind != want.Kind || e.Upstream != want.Upstream {
		t.Fatalf("entry = %+v, want %+v", e, want)
	}

	// The same hub again (a hub that ended between CarryOver and WriteMeta):
	// not added again, also with Started in another location.
	again := *prev
	again.Started = prev.Started.In(time.FixedZone("UTC-5", -5*60*60))
	again.Upstream = MetaUpstream{State: UpstreamPending, Container: testContainer}
	before := takeSnapshot(t, filepath.Join(d.Path, LeftoversName))
	if err := d.CarryOver(&again); err != nil {
		t.Fatal(err)
	}
	requireSame(t, filepath.Join(d.Path, LeftoversName), before)

	// The same pid with another start is another hub.
	later := *prev
	later.Started = prev.Started.Add(time.Second)
	if err := d.CarryOver(&later); err != nil {
		t.Fatal(err)
	}
	if l, err = d.ReadLeftovers(); err != nil || len(l.Entries) != 2 {
		t.Fatalf("leftovers = %+v, %v; want 2 entries", l, err)
	}

	// Past MaxLeftovers the oldest go, and Dropped counts them.
	for i := range MaxLeftovers {
		next := validMeta(d, "exec", MetaUpstream{State: UpstreamPending})
		next.HubPID = 3000 + i
		if err := d.CarryOver(next); err != nil {
			t.Fatal(err)
		}
	}
	if l, err = d.ReadLeftovers(); err != nil {
		t.Fatal(err)
	}
	wantPIDs := []int{3000, 3001, 3002, 3003, 3004, 3005, 3006, 3007}
	if !slices.Equal(pidsOf(l), wantPIDs) || l.Dropped != 2 {
		t.Fatalf("leftovers: pids %v, dropped %d; want %v, 2", pidsOf(l), l.Dropped, wantPIDs)
	}
	next := validMeta(d, "exec", running("exec"))
	next.HubPID = 4000
	if err := d.CarryOver(next); err != nil {
		t.Fatal(err)
	}
	if l, err = d.ReadLeftovers(); err != nil {
		t.Fatal(err)
	}
	if got := pidsOf(l); got[0] != 3001 || got[len(got)-1] != 4000 || len(got) != MaxLeftovers || l.Dropped != 3 {
		t.Fatalf("leftovers: pids %v, dropped %d", got, l.Dropped)
	}
}

func TestCarryOverDroppedSaturates(t *testing.T) {
	// At math.MaxInt, Dropped stays there ("at least that many"), and the
	// oldest entry still goes: the hub is not stopped by the count.
	d := openTestDir(t)
	full := &Leftovers{Version: 1, Key: d.Key, Dropped: math.MaxInt}
	for i := range MaxLeftovers {
		e := testEntry
		e.HubPID = 100 + i
		full.Entries = append(full.Entries, e)
	}
	writeJSON(t, d, LeftoversName, full)
	prev := validMeta(d, "exec", running("exec"))
	prev.HubPID = 9999
	if err := d.CarryOver(prev); err != nil {
		t.Fatal(err)
	}
	l, err := d.ReadLeftovers()
	if err != nil {
		t.Fatal(err)
	}
	if got := pidsOf(l); l.Dropped != math.MaxInt || len(got) != MaxLeftovers || got[0] != 101 || got[len(got)-1] != 9999 {
		t.Errorf("leftovers: pids %v, dropped %d; want 101..107, 9999 and math.MaxInt", got, l.Dropped)
	}
}

func TestCarryOverRefuses(t *testing.T) {
	d := openTestDir(t)
	path := filepath.Join(d.Path, LeftoversName)
	prev := validMeta(d, "exec", running("exec"))

	// A leftovers that cannot be read is left as it is, and nothing is added.
	writeMode(t, path, []byte(`{"version": 1, broken`), 0o600)
	before := takeSnapshot(t, path)
	if err := d.CarryOver(prev); err == nil {
		t.Error("CarryOver wrote over a broken leftovers")
	}
	requireSame(t, path, before)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(d.Path, "nothing"), path)
	before = takeSnapshot(t, path)
	if err := d.CarryOver(prev); err == nil {
		t.Error("CarryOver wrote over a link")
	}
	requireSame(t, path, before)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	// A prev that is not a valid record of the directory.
	for what, m := range map[string]*Meta{
		"other key":       func() *Meta { m := validMeta(d, "exec", running("exec")); m.Key = "0123456789abcdef"; return m }(),
		"running, no pid": validMeta(d, "exec", MetaUpstream{State: UpstreamRunning}),
	} {
		if err := d.CarryOver(m); err == nil {
			t.Errorf("%s: CarryOver accepted it", what)
		}
	}
	if got := names(t, d); len(got) != 0 {
		t.Errorf("the refusals left %q", got)
	}
}

func TestSetAside(t *testing.T) {
	for _, name := range []string{MetaName, LeftoversName} {
		t.Run(name, func(t *testing.T) {
			d := openTestDir(t)
			src := filepath.Join(d.Path, name)
			dst := src + ".rejected"

			// No earlier one.
			writeMode(t, src, []byte("first"), 0o600)
			if err := d.SetAside(name); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(src); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s is still there (%v)", src, err)
			}
			requireSame(t, dst, snapshot{content: []byte("first")})

			// An earlier one is replaced: only the last stays.
			writeMode(t, src, []byte("second"), 0o600)
			if err := d.SetAside(name); err != nil {
				t.Fatal(err)
			}
			requireSame(t, dst, snapshot{content: []byte("second")})

			// A link at name is set aside as a link.
			symlink(t, filepath.Join(d.Path, "nothing"), src)
			if err := d.SetAside(name); err != nil {
				t.Fatal(err)
			}
			requireSame(t, dst, snapshot{typ: fs.ModeSymlink, target: filepath.Join(d.Path, "nothing")})
			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}

			// A destination that is not a regular file: nothing is renamed.
			target := filepath.Join(d.Path, "target")
			writeMode(t, target, []byte("target"), 0o600)
			for what, mk := range map[string]func(){
				"link to a file":        func() { symlink(t, target, dst) },
				"link without a target": func() { symlink(t, filepath.Join(d.Path, "nothing"), dst) },
				"directory":             func() { mkdirMode(t, dst, 0o700) },
				"FIFO":                  func() { mkfifo(t, dst) },
			} {
				writeMode(t, src, []byte("third"), 0o600)
				mk()
				beforeDst := takeSnapshot(t, dst)
				if err := d.SetAside(name); err == nil {
					t.Errorf("%s: SetAside replaced it", what)
				}
				requireSame(t, src, snapshot{content: []byte("third")})
				requireSame(t, dst, beforeDst)
				requireSame(t, target, snapshot{content: []byte("target")})
				if err := os.Remove(dst); err != nil {
					t.Fatal(err)
				}
			}

			// The destination is the same file as name (a hard link):
			// rename(2) would do nothing and succeed; SetAside fails, and
			// nothing changes.
			if err := os.Link(src, dst); err != nil {
				t.Fatal(err)
			}
			if err := d.SetAside(name); err == nil {
				t.Error("same file: SetAside succeeded")
			}
			requireSame(t, src, snapshot{content: []byte("third")})
			requireSame(t, dst, snapshot{content: []byte("third")})
			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}

			if os.Geteuid() == 0 {
				writeMode(t, dst, []byte("theirs"), 0o600)
				if err := os.Chown(dst, 12345, -1); err != nil {
					t.Fatal(err)
				}
				if err := d.SetAside(name); !errors.Is(err, ErrNotPrivate) {
					t.Errorf("a destination of another user: error %v, want ErrNotPrivate", err)
				}
				requireSame(t, src, snapshot{content: []byte("third")})
				requireSame(t, dst, snapshot{content: []byte("theirs")})
				if err := os.Remove(dst); err != nil {
					t.Fatal(err)
				}
			}

			// Nothing at name.
			if err := os.Remove(src); err != nil {
				t.Fatal(err)
			}
			if err := d.SetAside(name); err == nil {
				t.Error("SetAside of nothing: no error")
			}
		})
	}

	// Other names are refused even when the file is there, and stay as they
	// are; nothing named .rejected appears.
	d := openTestDir(t)
	for _, name := range []string{"hub.lock", "respawns", "meta.json.rejected"} {
		writeMode(t, filepath.Join(d.Path, name), []byte(name), 0o600)
	}
	for _, name := range []string{"hub.lock", "respawns", "meta.json.rejected", "../x", ""} {
		if err := d.SetAside(name); err == nil {
			t.Errorf("SetAside(%q) accepted it", name)
		}
	}
	for _, name := range []string{"hub.lock", "respawns", "meta.json.rejected"} {
		requireSame(t, filepath.Join(d.Path, name), snapshot{content: []byte(name)})
	}
	if got := names(t, d); !slices.Equal(got, []string{"hub.lock", "meta.json.rejected", "respawns"}) {
		t.Errorf("the state directory holds %q", got)
	}
}

func TestRecordErrorsDoNotQuoteTheRecord(t *testing.T) {
	// The errors name the file and the rule; what the record holds is not
	// shown (docs/dev/design/m3-lifecycle/ §10.2).
	d := openTestDir(t)
	const marker = "MARKER_FROM_THE_RECORD"
	// Errors of the syntax and of the form.
	for _, content := range []string{
		`{"version": 1, "` + marker + `": 1}`,
		`{"version": "` + marker + `"}`,
		marker,
	} {
		for _, name := range []string{MetaName, LeftoversName} {
			writeMode(t, filepath.Join(d.Path, name), []byte(content), 0o600)
			err := readRecordOf(t, d, name)
			if err == nil {
				t.Fatalf("%s %q: no error", name, content)
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("the error quotes the record: %v", err)
			}
		}
	}

	// Errors of the rules: records in the canonical form, so that they get
	// past the check of the form to the rules (asserted below).
	meta := func(change func(*Meta)) *Meta {
		m := validMeta(d, "docker", running("docker"))
		change(m)
		return m
	}
	entry := func(change func(*Leftover)) *Leftovers {
		e := testEntry
		change(&e)
		return &Leftovers{Version: 1, Key: d.Key, Entries: []Leftover{e}}
	}
	for what, rec := range map[string]struct {
		name  string
		value any
	}{
		"meta name and root":  {MetaName, meta(func(m *Meta) { m.Name = marker + " x"; m.Root = "/" + marker })},
		"meta kind":           {MetaName, meta(func(m *Meta) { m.Kind = marker })},
		"meta container":      {MetaName, meta(func(m *Meta) { m.Upstream.Container = marker })},
		"meta state":          {MetaName, meta(func(m *Meta) { m.Upstream.State = marker })},
		"leftovers name":      {LeftoversName, entry(func(e *Leftover) { e.Name = marker + " x" })},
		"leftovers kind":      {LeftoversName, entry(func(e *Leftover) { e.Kind = marker })},
		"leftovers container": {LeftoversName, entry(func(e *Leftover) { e.Upstream.Container = marker })},
		"leftovers state":     {LeftoversName, entry(func(e *Leftover) { e.Upstream.State = marker })},
	} {
		writeJSON(t, d, rec.name, rec.value)
		err := readRecordOf(t, d, rec.name)
		if err == nil {
			t.Fatalf("%s: no error", what)
		}
		if errors.Is(err, errNotCanonical) || errors.Is(err, errNotJSON) {
			t.Errorf("%s: refused for its form (%v), not by the rules", what, err)
		}
		if strings.Contains(err.Error(), marker) {
			t.Errorf("%s: the error quotes the record: %v", what, err)
		}
	}
	bad := validMeta(d, "docker", MetaUpstream{State: UpstreamRunning, PID: 5, Container: marker})
	bad.Root = "/" + marker
	if err := d.WriteMeta(bad); err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("WriteMeta: %v", err)
	}
}
