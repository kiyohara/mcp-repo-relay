package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// recordsDirEnv names a records root (bin/e2e-records of a checkout) for
// TestRecordsFolder.
const recordsDirEnv = "MCP_RELAY_E2E_RECORDS_DIR"

// recordsReport reads the records below root as the next sweep will, and
// changes nothing. It returns, in fixed words, numbers and run markers, what
// it found, and what stops the sweep whatever GitHub answers. It never quotes
// a record that cannot be read: it names its folder by its position.
func recordsReport(root string) (found, stops []string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, []string{"folder-unreadable"}
	}
	folders, records := 0, 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		folders++
		data, err := readRunFile(filepath.Join(root, e.Name(), runFileName))
		if isNotExist(err) {
			continue
		}
		records++
		if err == nil {
			_, err = (&recordSet{items: map[Item]*recordedItem{}, numbers: map[markerKind]int{}}).parseRun(data)
		}
		if err != nil {
			stops = append(stops, BlockRecordsUnreadable.String()+" folder "+strconv.Itoa(folders))
		}
	}
	found = append(found, "folders "+strconv.Itoa(folders), "records "+strconv.Itoa(records))
	rs, err := loadRecords(root)
	if err != nil {
		if len(stops) == 0 {
			stops = append(stops, BlockRecordsUnreadable.String())
		}
		return found, stops
	}
	found = append(found, "readable all")
	var seen []Marker
	for _, r := range rs.runs {
		if hasMarker(seen, r.marker) {
			stops = append(stops, BlockMarkerReused.String()+" "+r.marker.String())
		}
		seen = append(seen, r.marker)
		if !r.ended {
			found = append(found, "not-ended "+r.marker.String())
		}
		for _, k := range []Kind{KindIssue, KindPull} {
			if r.unsettled(k) {
				found = append(found, "unsettled-creation "+k.String()+" "+r.marker.String())
			}
		}
	}
	var items []Item
	for it := range rs.items {
		items = append(items, it)
	}
	sortItems(items)
	for _, it := range items {
		ri := rs.items[it]
		name := it.Kind.String() + " " + strconv.Itoa(it.Number)
		if ri.conflict != 0 {
			stops = append(stops, ri.conflict.String()+" "+name)
		}
		if !ri.recovered {
			found = append(found, "not-recovered "+name)
		}
	}
	return found, stops
}

// TestRecordsFolder reads the records root that recordsDirEnv names, and only
// reads it: no call, no op, no docker. It is skipped without the variable. It
// fails on what stops the next sweep whatever GitHub answers; an
// unsettled-creation stops it too, unless its marker finds exactly one item
// (docs/dev/manual-test/ §8.6).
func TestRecordsFolder(t *testing.T) {
	root := os.Getenv(recordsDirEnv)
	if root == "" {
		t.Skip(recordsDirEnv + " is not set")
	}
	if !filepath.IsAbs(root) {
		t.Fatal(recordsDirEnv + " is not an absolute path")
	}
	found, stops := recordsReport(root)
	for _, l := range found {
		t.Log("records: " + l)
	}
	for _, l := range stops {
		t.Error("records: stops the sweep: " + l)
	}
	if len(stops) == 0 {
		t.Log("records: nothing in the records alone stops the sweep")
	}
}

// The lines of the records of the runs of 2026-12-22, as the harness of that
// day wrote them (format 2). Records like these are in the checkout of the
// user: the sweep of every later harness must read them.
const (
	recordFailedRun = `format	2
stage	tools-list	2026-12-22T15:23:13Z
stage	probe	2026-12-22T15:23:13Z
marker	[mcp-repo-relay-e2e run 20261222T152314Z-9412df98]
stage	calls	2026-12-22T15:23:14Z
note	identity-not-checked
note	paging-not-checked
stage	sweep	2026-12-22T15:23:18Z
stage	calls	2026-12-22T15:23:19Z
creating	issue
created	issue	2
creating	pr
created	pr	3
stage	recovery	2026-12-22T15:23:42Z
recovered	issue	2
recovered	pr	3
stage	extras	2026-12-22T15:23:52Z
extra	wait-idle	passed
extra	kill-upstream	failed
stage	cleanup	2026-12-22T15:25:38Z
version	relay	unknown
version	image	sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6
version	docker-server	29.10.1
version	op	2.42.0
count	approvals	1
count	hubs	1
count	hub-log-bytes	36385
count	uncalled-methods	2
count	uncalled-arg-values	69
count	calls	64
count	unfixable-403	1
count	not-run-dependency	0
cleanup	done
verdict	failed
end	normal	2026-12-22T15:25:38Z
`
	recordUnsettledRun = `format	2
marker	[mcp-repo-relay-e2e run 20261222T150830Z-30f19294]
creating	issue
created	issue	1
creating	pr
recovered	issue	1
extra	wait-idle	not-run
extra	kill-upstream	not-run
cleanup	done
verdict	failed
end	normal	2026-12-22T15:09:30Z
`
	recordStoppedRun = `format	2
marker	[mcp-repo-relay-e2e run 20261222T151530Z-0a0b0c0d]
extra	wait-idle	not-run
extra	kill-upstream	not-run
verdict	stopped
end	normal	2026-12-22T15:16:00Z
`
	recordSettlingRun = `format	2
marker	[mcp-repo-relay-e2e run 20261222T152000Z-0a0b0c0e]
settled	pr	[mcp-repo-relay-e2e run 20261222T150830Z-30f19294]	none
verdict	success
end	normal	2026-12-22T15:21:00Z
`
)

// writeRawRecord writes text as the run.txt of the folder name below root.
func writeRawRecord(t *testing.T, root, name, text string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, runFileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestRecordsOfEarlierHarnesses: the records of 2026-12-22 are read, before
// and after the settling of the creation without its number, next to a record
// with the failure of a check of the extra stage; the sweep of the next run
// goes through.
func TestRecordsOfEarlierHarnesses(t *testing.T) {
	root := filepath.Join(t.TempDir(), "e2e-records")
	writeRawRecord(t, root, "20261222T150830Z", recordUnsettledRun)
	writeRawRecord(t, root, "20261222T151530Z", recordStoppedRun)
	const unsettled = "unsettled-creation pr [mcp-repo-relay-e2e run 20261222T150830Z-30f19294]"
	found, stops := recordsReport(root)
	if want := []string{"folders 2", "records 2", "readable all", unsettled}; !slices.Equal(found, want) || len(stops) != 0 {
		t.Errorf("before the settling: %q, stops %q; want %q and none", found, stops, want)
	}

	writeRawRecord(t, root, "20261222T152000Z", recordSettlingRun)
	writeRawRecord(t, root, "20261222T152314Z", recordFailedRun)
	writeRawRecord(t, root, "20261223T100000Z", strings.ReplaceAll(strings.Replace(strings.Replace(recordStoppedRun,
		"extra\twait-idle\tnot-run", "extra\twait-idle\tfailed\tno-answer", 1),
		"extra\tkill-upstream\tnot-run", "extra\tkill-upstream\tfailed\tanswered-error:hub_error:upstream_unreachable", 1), "0a0b0c0d", "0a0b0c0f"))
	found, stops = recordsReport(root)
	if want := []string{"folders 5", "records 5", "readable all"}; !slices.Equal(found, want) || len(stops) != 0 {
		t.Errorf("after the settling: %q, stops %q; want %q and none", found, stops, want)
	}

	clock := newClock()
	j, err := CreateJournal(root, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j.Close() }()
	fake := newFake()
	s, err := NewSession(fake, j, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, fake: fake, s: s, j: j, root: root, clock: clock}
	h.start()
	if sw := s.Sweep(t.Context(), nil); sw.Stopped() || len(fake.writes()) != 0 {
		t.Errorf("Sweep = %+v, writes %d; want it to go through and write nothing", sw, len(fake.writes()))
	}
}

// TestRecordsReport: what the records alone say stops the sweep, and that
// nothing of an unreadable record is shown.
func TestRecordsReport(t *testing.T) {
	m := testMarker(t, 1)
	root := filepath.Join(t.TempDir(), "e2e-records")
	writeRecord(t, root, "a", endedRun(m, Item{KindIssue, 5})...)
	writeRecord(t, root, "b", openRun(m, Item{KindIssue, 6})...)
	found, stops := recordsReport(root)
	for _, want := range []string{"not-ended " + m.String(), "not-recovered issue 5", "not-recovered issue 6"} {
		if !slices.Contains(found, want) {
			t.Errorf("found = %q, want %q in it", found, want)
		}
	}
	if want := []string{"marker-reused " + m.String(), "number-mismatch issue 5", "number-mismatch issue 6"}; !slices.Equal(stops, want) {
		t.Errorf("stops = %q, want %q", stops, want)
	}

	writeRecord(t, root, "c", "note\t"+refLike)
	found, stops = recordsReport(root)
	if want := []string{"records-unreadable folder 3"}; !slices.Equal(stops, want) || slices.Contains(found, "readable all") {
		t.Errorf("found %q, stops %q; want %q", found, stops, want)
	}
	if _, stops := recordsReport(filepath.Join(root, "missing")); !slices.Equal(stops, []string{"folder-unreadable"}) {
		t.Errorf("stops of a missing folder = %q", stops)
	}
}
