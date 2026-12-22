package e2e

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// secretish are the strings that must never reach a record: the
// reference-shaped and token-shaped strings that the fake puts into its
// answers and errors, and the words that start a token (§3.10). A failure
// names one by its index, never by its text.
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
			return ghError("get diff", "/pulls/1", 403, permissionMessage), nil, true
		case c.tool == "pull_request_read" && c.method() == "get_check_runs":
			return ghError("get check runs", "/commits/x/check-runs", 403, permissionMessage), nil, true
		case c.tool == "pull_request_read" && c.method() == "get_status":
			return Reply{IsError: true, Text: "403 Forbidden " + refLike}, nil, true
		case c.tool == "pull_request_read" && c.method() == "get_files":
			return Reply{RPCError: &RPCError{Code: -32000, Message: refLike + " " + dummyToken}}, nil, true
		case c.tool == "pull_request_read" && c.method() == "get_commits":
			return Reply{}, errors.New(refLike + " " + dummyToken), true
		}
		return Reply{}, nil, false
	}
	ctx := context.Background()
	tools := tableTools()
	tools[2].methods = append(tools[2].methods, refLike)
	tools[3].enums["x"] = []string{dummyToken}
	if c := h.s.CheckToolList(toolListJSON(tools, nil)); !c.Passed {
		t.Fatal("tools/list with an uncalled method did not pass")
	}
	h.s.ProbeAllowlist(ctx, probeRand())
	h.s.Sweep(ctx, nil)
	if _, err := h.s.SaveMarker(strings.NewReader("\x02\x02\x02\x02")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.CreateIssue(ctx); err != nil {
		t.Fatal(err)
	}
	pv, err := h.s.CreatePull(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []PullRead{PullGet, PullGetDiff, PullGetStatus, PullGetFiles, PullGetCommits, PullGetReviews, PullGetComments, PullGetCheckRuns} {
		_, _ = h.s.ReadPull(ctx, pv, r)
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
	for i, s := range secretish {
		if strings.Contains(run, s) || strings.Contains(summary, s) {
			t.Errorf("a record holds secretish[%d]", i)
		}
	}
	for _, want := range []string{"version\trelay\tv1.2.3\n", "version\tdocker-server\tunknown\n", "version\top\tunknown\n", "count\tapprovals\t1\n", "verdict\tfailed\n", "cleanup\tdone\n"} {
		if !strings.Contains(run, want) {
			t.Errorf("run.txt has no %q", want)
		}
	}
	checkRunFields(t, run)
	checkSummaryFields(t, summary)
	for _, want := range []string{
		"13\tpull_request_read\tget_check_runs\ttest\tunfixable-403\t403\t",
		"13\tpull_request_read\tget_diff\ttest\tpermission-403\t403\t",
		"13\tpull_request_read\tget_status\ttest\tunexpected\tnone\t",
		"\ttool-error\n", "\trpc-error\n", "\tno-answer\n",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary.tsv has no line with %q", want)
		}
	}
}

// The forms of the fields of run.txt.
var (
	fieldWord   = regexp.MustCompile(`^[a-z0-9-]+$`)
	fieldNumber = regexp.MustCompile(`^[0-9]+$`)
	fieldTime   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
	// fieldReason is the reason of summary.tsv that names a field,
	// or the kind of a tool error.
	fieldReason = regexp.MustCompile(`^key-(missing|value):[A-Za-z_]+$|^key-type:[A-Za-z_]+:[a-z]+$|^tool-error:(validation|field-errors|graphql-permission)$`)
)

// checkRunFields checks that every field of run.txt is a fixed word, a
// number, a time, a marker or a version of the allowed form. A failure
// names the line and the field by number only.
func checkRunFields(t *testing.T, run string) {
	t.Helper()
	for n, line := range strings.Split(strings.TrimSuffix(run, "\n"), "\n") {
		f := strings.Split(line, "\t")
		for i, field := range f {
			ok := fieldWord.MatchString(field) || fieldNumber.MatchString(field) || fieldTime.MatchString(field) ||
				markerPattern.MatchString(field) ||
				(f[0] == lineVersion && i == 2 && (versionPattern.MatchString(field) || digestPattern.MatchString(field)))
			if !ok {
				t.Errorf("run.txt line %d field %d is not of an allowed form", n+1, i+1)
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
		t.Error("summary.tsv has another header")
	}
	for n, line := range lines[1:] {
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			t.Errorf("summary.tsv line %d has %d fields, want 8", n+2, len(f))
			continue
		}
		if !known[f[0]+"\t"+f[1]+"\t"+f[2]] {
			t.Errorf("summary.tsv line %d names no step of the table", n+2)
		}
		for i, field := range f[3:] {
			if !fieldWord.MatchString(field) && (i != 4 || !fieldReason.MatchString(field)) {
				t.Errorf("summary.tsv line %d field %d is not a fixed word or a number", n+2, i+4)
			}
		}
	}
}

// TestSummaryLine: the form of a line of summary.tsv; a status that is not
// three digits from 100 to 599 is none (B-4).
func TestSummaryLine(t *testing.T) {
	for _, tt := range []struct {
		r    RowResult
		want string
	}{
		{RowResult{Step: StepPullGetCheckRuns, Purpose: PurposeTest, Outcome: OutcomeUnfixable403, Status: 403, Duration: 1500 * time.Millisecond},
			"13\tpull_request_read\tget_check_runs\ttest\tunfixable-403\t403\t1500\t-\n"},
		{RowResult{Step: StepJobLogsByJob, Purpose: PurposeTest, Outcome: OutcomeNotRun, Reason: ReasonDependency},
			"5\tget_job_logs\tjob_id\ttest\tnot-run\tnone\t0\tdependency\n"},
		{RowResult{Step: StepSweepListIssues, Purpose: PurposeRecovery, Outcome: OutcomeOK},
			"0\tlist_issues\t-\trecovery\tok\tnone\t0\t-\n"},
		{RowResult{Step: StepIssueGet, Purpose: PurposeTest, Outcome: OutcomeUnexpected, Status: 4030},
			"7\tissue_read\tget\ttest\tunexpected\tnone\t0\t-\n"},
		{RowResult{Step: StepIssueGet, Purpose: PurposeTest, Outcome: OutcomeUnexpected, Status: 42, Duration: -time.Second},
			"7\tissue_read\tget\ttest\tunexpected\tnone\t0\t-\n"},
		{RowResult{Step: StepIssueGet, Purpose: PurposeTest, Outcome: OutcomeUnexpected, Failure: AnswerFailure{kind: failKeyType, field: "labels", jsonType: "null"}},
			"7\tissue_read\tget\ttest\tunexpected\tnone\t0\tkey-type:labels:null\n"},
		// Only an unexpected failure has the words of one.
		{RowResult{Step: StepIssueGet, Purpose: PurposeTest, Outcome: OutcomeOK, Failure: AnswerFailure{kind: failNotJSON}},
			"7\tissue_read\tget\ttest\tok\tnone\t0\t-\n"},
	} {
		if got := summaryLine(tt.r); got != tt.want {
			t.Errorf("summaryLine = %q, want %q", got, tt.want)
		}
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
	if err := os.WriteFile(filepath.Join(root, "d", runFileName), []byte("format\t2\nmarker\t"+m2.String()+"\ncreating\tissue\ncreated\tiss"), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, err := loadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.runs) != 2 {
		t.Fatalf("runs = %d, want 2", len(rs.runs))
	}
	if r := rs.runs[0]; !sameMarker(r.marker, m) || !r.ended || r.settled[KindIssue] != 1 {
		t.Error("run a: want its marker, ended, one issue settled")
	}
	if ri := rs.items[Item{KindIssue, 5}]; ri == nil || !sameMarker(ri.marker, m) || ri.recovered {
		t.Error("issue #5: want it with the marker of run a, not recovered")
	}
	if r := rs.runs[1]; !sameMarker(r.marker, m2) || r.ended || r.announced[KindIssue] != 1 || r.settled[KindIssue] != 0 {
		t.Error("run d: want an announced issue without its number, not ended")
	}

	if rs, err := loadRecords(filepath.Join(root, "missing")); err != nil || len(rs.runs) != 0 {
		t.Errorf("loadRecords(missing) = %v; want no records", err)
	}

	// A record of format 1, in the lines that the journal of that format
	// wrote (its swept line already had the marker), is refused, not read
	// as format 2.
	old := filepath.Join(t.TempDir(), "records")
	if err := os.MkdirAll(filepath.Join(old, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	v1 := "format\t1\nmarker\t" + m.String() + "\ncreating\tissue\nswept\tissue\t5\t" + m2.String() + "\n" + endLine + "\n"
	if err := os.WriteFile(filepath.Join(old, "x", runFileName), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRecords(old); !errors.Is(err, errRecords) {
		t.Errorf("loadRecords of format 1 = %v, want errRecords", err)
	}

	for i, bad := range [][]string{
		{"marker\t[mcp-repo-relay-e2e run x]"},
		{"marker\t" + m.String(), "created\tissue\t0"},
		{"marker\t" + m.String(), "created\tcommit\t5"},
		{"marker\t" + m.String(), "note\t" + refLike},
		{"marker\t" + m.String(), "marker\t" + m2.String()},
		{"marker\t" + m.String(), "end\tmaybe\t2026-12-01T00:00:00Z"},
		{"marker\t" + m.String(), "end\tnormal\tgarbage"},
		{"marker\t" + m.String(), "end\tnormal"},
		{"created\tissue\t5"},
		{"swept\tissue\t5"},
		{"swept\tissue\t5\tnot-a-marker"},
		{"unrecovered\tissue\t5\tmaybe"},
		{"settled\tissue\t" + m.String()},
		{"settled\tissue\tnot-a-marker\t5"},
		{"settled\tcommit\t" + m.String() + "\t5"},
		{"settled\tissue\t" + m.String() + "\t0"},
		{"settled\tissue\t" + m.String() + "\t05"},
		{"settled\tissue\t" + m.String() + "\tnothing"},
		// G-4: an extra line is read as strictly as it is written, and so
		// is a note line.
		{"extra\twait-idle"},
		{"extra\twait-idle\tpassed\tmore"},
		{"extra\twait-idle\tpassed\tno-answer"},
		{"extra\twait-idle\tfailed\tmore"},
		{"extra\twait-idle\tfailed\tno-answer\tmore"},
		{"extra\tsleep\tpassed"},
		{"extra\twait-idle\tmaybe"},
		{"extra\twait-idle\tpassed", "extra\twait-idle\tfailed"},
		{"note"},
		{"note\tidentity-not-checked\tmore"},
		{"note\tunknown"},
		{"note\twrite-may-apply-late", "note\twrite-may-apply-late"},
	} {
		dir := filepath.Join(t.TempDir(), "records")
		writeRecord(t, dir, "x", bad...)
		if _, err := loadRecords(dir); !errors.Is(err, errRecords) {
			t.Errorf("loadRecords of bad record %d = %v, want errRecords", i, err)
		}
	}

	// A symbolic link in place of run.txt is not followed.
	dir := filepath.Join(t.TempDir(), "records")
	if err := os.MkdirAll(filepath.Join(dir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.txt")
	if err := os.WriteFile(target, []byte("format\t2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "x", runFileName)); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRecords(dir); err == nil {
		t.Error("loadRecords followed a symbolic link")
	}
}

// TestRecordsSettled: a settled line settles the unsettled creation of the
// earlier run of its marker, with a number (the item is then an item of the
// records with that marker) or with none.
func TestRecordsSettled(t *testing.T) {
	m := testMarker(t, 1)
	unresolved := []string{"marker\t" + m.String(), "creating\tissue", "creating\tpr", endLine}
	root := filepath.Join(t.TempDir(), "records")
	writeRecord(t, root, "a", unresolved...)
	writeRecord(t, root, "b", "settled\tissue\t"+m.String()+"\t7", endLine)
	rs, err := loadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	r := rs.runs[0]
	if r.unsettled(KindIssue) || !r.unsettled(KindPull) {
		t.Errorf("issue unsettled %v, pull unsettled %v; want false, true", r.unsettled(KindIssue), r.unsettled(KindPull))
	}
	if ri := rs.items[Item{KindIssue, 7}]; ri == nil || !sameMarker(ri.marker, m) || ri.recovered {
		t.Error("issue #7: want it with the marker of run a, not recovered")
	}

	writeRecord(t, root, "c", "settled\tpr\t"+m.String()+"\tnone", endLine)
	rs, err = loadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	if rs.runs[0].unsettled(KindPull) {
		t.Error("the pull request is unsettled after a settled none line")
	}
	if len(rs.items) != 1 {
		t.Errorf("items = %d, want 1 (none names no item)", len(rs.items))
	}

	// A settled line before the run of its marker (another order of the
	// folders) settles nothing.
	root2 := filepath.Join(t.TempDir(), "records")
	writeRecord(t, root2, "a", "settled\tissue\t"+m.String()+"\tnone", endLine)
	writeRecord(t, root2, "b", unresolved...)
	rs, err = loadRecords(root2)
	if err != nil {
		t.Fatal(err)
	}
	if !rs.runs[0].unsettled(KindIssue) {
		t.Error("a settled line of an earlier folder settled a later run")
	}
}

// TestRecordsLatestStateWins: for each item, the latest line about it, in
// the order of the folders and of the lines, decides whether it is
// recovered (A-5); a run without a marker (a sweep only) counts.
func TestRecordsLatestStateWins(t *testing.T) {
	m := testMarker(t, 1)
	m2 := testMarker(t, 2)
	for _, tt := range []struct {
		name      string
		recs      [][]string
		recovered bool
		conflict  bool
	}{
		{"recovered", [][]string{beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5")}, true, false},
		{"unrecovered after recovered", [][]string{beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5", "unrecovered\tissue\t5\tnot-closed")}, false, false},
		{"recovered after unrecovered", [][]string{beforeEnd(endedRun(m, Item{KindIssue, 5}), "unrecovered\tissue\t5\tno-label", "recovered\tissue\t5")}, true, false},
		{"unrecovered in a later run", [][]string{
			beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5"),
			{"unrecovered\tissue\t5\tnot-closed", endLine},
		}, false, false},
		{"swept in a later run", [][]string{
			beforeEnd(endedRun(m, Item{KindIssue, 5}), "recovered\tissue\t5"),
			{"swept\tissue\t5\t" + m.String(), endLine},
		}, false, false},
		{"swept by a run without a marker only", [][]string{{"swept\tissue\t5\t" + m.String(), endLine}}, false, false},
		{"two markers", [][]string{
			endedRun(m, Item{KindIssue, 5}),
			{"swept\tissue\t5\t" + m2.String(), endLine},
		}, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "records")
			for i, lines := range tt.recs {
				writeRecord(t, root, "r"+itoa(i), lines...)
			}
			rs, err := loadRecords(root)
			if err != nil {
				t.Fatal(err)
			}
			ri := rs.items[Item{KindIssue, 5}]
			if ri == nil {
				t.Fatal("issue #5 is not in the records")
			}
			if ri.recovered != tt.recovered || (ri.conflict != 0) != tt.conflict {
				t.Errorf("issue #5: recovered %v, conflict %v; want %v, %v", ri.recovered, ri.conflict, tt.recovered, tt.conflict)
			}
		})
	}
}

// TestRecordsEndMustBeLast: a run is ended only when a well-formed end line
// is its last line (B-3).
func TestRecordsEndMustBeLast(t *testing.T) {
	m := testMarker(t, 1)
	for _, tt := range []struct {
		name  string
		lines []string
		ended bool
	}{
		{"end last", endedRun(m), true},
		{"line after the end", append(endedRun(m), "stage\tcalls\t2026-12-01T09:11:00Z"), false},
		{"no end", openRun(m), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "records")
			writeRecord(t, root, "x", tt.lines...)
			rs, err := loadRecords(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(rs.runs) != 1 || rs.runs[0].ended != tt.ended {
				t.Errorf("ended = %v, want %v", len(rs.runs) == 1 && rs.runs[0].ended, tt.ended)
			}
		})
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

// TestCreateJournalSyncsFolders: the new folder and the records root are
// synced before the journal is returned, so that the marker of a creation is
// in a folder that is on the disk (B-3).
func TestCreateJournalSyncsFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "records")
	var synced []string
	j, err := createJournal(root, newClock().now, func(f *os.File) error {
		synced = append(synced, f.Name())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = j.Close() }()
	// root was made here: the folder above it is synced too.
	for _, want := range []string{filepath.Join(j.Dir(), runFileName), j.Dir(), root, filepath.Dir(root)} {
		if !slices.Contains(synced, want) {
			t.Errorf("%s was not synced", filepath.Base(want))
		}
	}
	if _, err := createJournal(filepath.Join(t.TempDir(), "r2"), newClock().now, func(f *os.File) error {
		if info, err := f.Stat(); err == nil && info.IsDir() {
			return errors.New("no sync")
		}
		return nil
	}); err == nil {
		t.Error("createJournal succeeded although a folder could not be synced")
	}
}

// TestJournalEndsAtTheEndLine: nothing is appended after the end line.
func TestJournalEndsAtTheEndLine(t *testing.T) {
	h := newHarness(t)
	if err := h.j.writeEnd(EndNormal); err != nil {
		t.Fatal(err)
	}
	if err := h.j.stage(StageCalls); err == nil {
		t.Error("a line was appended after the end line")
	}
	if err := h.j.saveMarker(testMarker(t, 1)); err == nil {
		t.Error("a marker was saved after the end line")
	}
}
