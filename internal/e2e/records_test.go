package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// secretish are the strings that must never reach a record: the
// reference-shaped and token-shaped strings that the fake puts into its
// answers and errors, and the words that start a token (§3.10).
var secretish = []string{refLike, dummyToken, "op://", "github_pat_", "ghp_", "gho_", "ghs_", "ghu_", "ghr_", "Secret Vault", "Hidden Item", "someone/elsewhere"}

// TestRecordHasAllowedFieldsOnly runs a whole session on a fake whose every
// answer and error carries reference-shaped and token-shaped words, with
// failures of every class, and checks that run.txt and summary.tsv have
// none of them, and that each of their fields has a form of the allowed
// fields (condition 7).
func TestRecordHasAllowedFieldsOnly(t *testing.T) {
	m := testMarker(t, 1)
	h := newHarness(t, endedRun(m, Item{KindIssue, 5}))
	leftIssue(h.fake, 5, m)
	h.fake.noise = refLike + " " + dummyToken + " github_pat_dummy_noise someone/elsewhere"
	h.fake.override = func(c fakeCall) (Reply, error, bool) {
		switch {
		case c.tool == "pull_request_read" && c.method() == "get_diff":
			return Reply{IsError: true, Text: "403 Forbidden " + refLike}, nil, true
		case c.tool == "pull_request_read" && c.method() == "get_check_runs":
			return Reply{IsError: true, Text: dummyToken + " x: 403 Forbidden"}, nil, true
		case c.tool == "pull_request_read" && c.method() == "get_files":
			return Reply{RPCError: &RPCError{Code: -32000, Message: refLike + " " + dummyToken}}, nil, true
		case c.tool == "pull_request_read" && c.method() == "get_commits":
			return Reply{}, errors.New(refLike + " " + dummyToken), true
		}
		return Reply{}, nil, false
	}
	ctx := context.Background()
	tools := append(tableTools(), ToolSchema{Name: dummyToken})
	tools[2].Methods = append(tools[2].Methods, refLike)
	h.s.CheckToolList(tools[:len(tools)-1]) // passes, with an uncalled method named like a reference
	h.s.ProbeAllowlist(ctx, strings.NewReader("\x00\x00\x00\x07"))
	h.s.Sweep(ctx, h.records(), nil)
	if err := h.s.SaveMarker(testMarker(t, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.CreateIssue(ctx, refLike, dummyToken); err != nil {
		t.Fatal(err)
	}
	pv, err := h.s.CreatePull(ctx, refLike, dummyToken)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range GroupSteps(GroupPull) {
		if st.info().numberArg != "" && !st.IsWrite() {
			_, _, _ = h.s.Call(ctx, st, &pv, map[string]any{"note": refLike})
		}
	}
	h.s.RecoverAll(ctx)
	v, err := h.s.Finish(Versions{
		Relay:        "v1.2.3",
		ImageDigest:  "sha256:" + strings.Repeat("ab", 32),
		DockerServer: "29.1.0 " + dummyToken,
		Op:           refLike,
	}, Counts{Approvals: 1, Hubs: 1, HubLogBytes: 1234, UncalledMethods: 1}, CleanupDone, EndNormal)
	if err != nil {
		t.Fatal(err)
	}
	if v != VerdictFailed {
		t.Errorf("verdict = %v, want failed (unexpected rows)", v)
	}

	run := h.readFile(runFileName)
	summary := h.readFile(summaryFileName)
	for _, s := range secretish {
		if strings.Contains(run, s) || strings.Contains(summary, s) {
			t.Errorf("a record holds %q", s)
		}
	}
	for _, want := range []string{"version\trelay\tv1.2.3\n", "version\tdocker-server\tunknown\n", "version\top\tunknown\n", "count\tapprovals\t1\n", "verdict\tfailed\n", "cleanup\tdone\n"} {
		if !strings.Contains(run, want) {
			t.Errorf("run.txt has no %q", want)
		}
	}
	checkRunFields(t, run)
	checkSummaryFields(t, summary)
	if !strings.Contains(summary, "13\tpull_request_read\tget_check_runs\ttest\tunfixable-403\t403\t") {
		t.Errorf("summary.tsv has no unfixable 403 for get_check_runs:\n%s", summary)
	}
	if !strings.Contains(summary, "13\tpull_request_read\tget_diff\ttest\tpermission-403\t403\t") {
		t.Errorf("summary.tsv has no permission 403 for get_diff:\n%s", summary)
	}
}

// The forms of the fields of run.txt.
var (
	fieldWord   = regexp.MustCompile(`^[a-z0-9-]+$`)
	fieldNumber = regexp.MustCompile(`^[0-9]+$`)
	fieldTime   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
)

// checkRunFields checks that every field of run.txt is a fixed word, a
// number, a time, a marker or a version of the allowed form.
func checkRunFields(t *testing.T, run string) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSuffix(run, "\n"), "\n") {
		f := strings.Split(line, "\t")
		for i, field := range f {
			ok := fieldWord.MatchString(field) || fieldNumber.MatchString(field) || fieldTime.MatchString(field) ||
				markerPattern.MatchString(field) ||
				(f[0] == lineVersion && i == 2 && (versionPattern.MatchString(field) || digestPattern.MatchString(field)))
			if !ok {
				t.Errorf("run.txt field %q of line %q is not of an allowed form", field, line)
			}
		}
	}
}

// checkSummaryFields checks every line of summary.tsv against the table:
// the row, the tool and the method are those of a step.
func checkSummaryFields(t *testing.T, summary string) {
	t.Helper()
	known := map[string]bool{}
	for st := StepID(0); st < numSteps; st++ {
		known[st.Row()+"\t"+st.Tool()+"\t"+st.Method()] = true
	}
	lines := strings.Split(strings.TrimSuffix(summary, "\n"), "\n")
	if lines[0]+"\n" != summaryHeader {
		t.Errorf("summary.tsv header = %q", lines[0])
	}
	for _, line := range lines[1:] {
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			t.Errorf("summary.tsv line %q has %d fields, want 8", line, len(f))
			continue
		}
		if !known[f[0]+"\t"+f[1]+"\t"+f[2]] {
			t.Errorf("summary.tsv line %q names no step of the table", line)
		}
		for _, field := range f[3:] {
			if !fieldWord.MatchString(field) {
				t.Errorf("summary.tsv field %q of line %q is not a fixed word or a number", field, line)
			}
		}
	}
}

// TestSummaryLine: the form of a line of summary.tsv.
func TestSummaryLine(t *testing.T) {
	got := summaryLine(RowResult{Step: StepPullGetCheckRuns, Purpose: PurposeTest, Outcome: OutcomeUnfixable403, Status: 403, Duration: 1500 * 1e6})
	if want := "13\tpull_request_read\tget_check_runs\ttest\tunfixable-403\t403\t1500\t-\n"; got != want {
		t.Errorf("summaryLine = %q, want %q", got, want)
	}
	got = summaryLine(RowResult{Step: StepJobLogsByJob, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: ReasonDependency})
	if want := "5\tget_job_logs\tjob_id\ttest\tnot-run\tnone\t0\tdependency\n"; got != want {
		t.Errorf("summaryLine = %q, want %q", got, want)
	}
	got = summaryLine(RowResult{Step: StepSweepListIssues, Purpose: PurposeRecovery, Outcome: OutcomeOK})
	if want := "0\tlist_issues\t-\trecovery\tok\tnone\t0\t-\n"; got != want {
		t.Errorf("summaryLine = %q, want %q", got, want)
	}
}

// TestLoadRecords: what the sweep reads of the records, and what it refuses.
func TestLoadRecords(t *testing.T) {
	m := testMarker(t, 1)
	root := filepath.Join(t.TempDir(), "records")
	writeRecord(t, root, "a", endedRun(m, Item{KindIssue, 5})...)
	writeRecord(t, root, "b") // no marker: nothing was created
	if err := os.MkdirAll(filepath.Join(root, "c"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A run killed while it wrote its last line.
	if err := os.MkdirAll(filepath.Join(root, "d"), 0o700); err != nil {
		t.Fatal(err)
	}
	m2 := testMarker(t, 2)
	if err := os.WriteFile(filepath.Join(root, "d", runFileName), []byte("format\t1\nmarker\t"+m2.String()+"\ncreating\tissue\ncreated\tiss"), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, err := LoadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.runs) != 2 {
		t.Fatalf("runs = %d, want 2", len(rs.runs))
	}
	if r := rs.runs[0]; !sameMarker(r.marker, m) || !r.ended || len(r.created) != 1 {
		t.Errorf("run a = %+v", r)
	}
	if r := rs.runs[1]; !sameMarker(r.marker, m2) || r.ended || r.announced[KindIssue] != 1 || r.settled[KindIssue] != 0 {
		t.Errorf("run d = %+v, want an announced issue without its number", r)
	}

	if rs, err := LoadRecords(filepath.Join(root, "missing")); err != nil || len(rs.runs) != 0 {
		t.Errorf("LoadRecords(missing) = %v, %v; want no records", rs, err)
	}

	for _, bad := range [][]string{
		{"marker\t[mcp-repo-relay-e2e run x]"},
		{"marker\t" + m.String(), "created\tissue\t0"},
		{"marker\t" + m.String(), "created\tcommit\t5"},
		{"marker\t" + m.String(), "note\t" + refLike},
		{"marker\t" + m.String(), "marker\t" + m2.String()},
		{"marker\t" + m.String(), "end\tmaybe\t2026-12-01T00:00:00Z"},
	} {
		dir := filepath.Join(t.TempDir(), "records")
		writeRecord(t, dir, "x", bad...)
		if _, err := LoadRecords(dir); !errors.Is(err, errRecords) {
			t.Errorf("LoadRecords(%q) = %v, want errRecords", bad, err)
		}
	}

	// A symbolic link in place of run.txt is not followed.
	dir := filepath.Join(t.TempDir(), "records")
	if err := os.MkdirAll(filepath.Join(dir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.txt")
	if err := os.WriteFile(target, []byte("format\t1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "x", runFileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecords(dir); err == nil {
		t.Error("LoadRecords followed a symbolic link")
	}
}

// TestCreateJournalRefusesAnExistingFolder: two runs never share a folder.
func TestCreateJournalRefusesAnExistingFolder(t *testing.T) {
	root := t.TempDir()
	clock := newClock()
	fixed := func() time.Time { return clock.t }
	j, err := CreateJournal(root, fixed)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j.Close() }()
	if _, err := CreateJournal(root, fixed); err == nil {
		t.Error("a second journal in the same folder was created")
	}
	info, err := os.Stat(j.Dir())
	if err != nil || info.Mode().Perm() != recordDirMode {
		t.Errorf("record folder mode = %v, %v; want %v", info.Mode().Perm(), err, recordDirMode)
	}
}
