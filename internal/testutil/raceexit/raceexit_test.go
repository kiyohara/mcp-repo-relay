package raceexit_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/raceexit"
)

func TestEntry(t *testing.T) {
	if raceexit.Entry != "GORACE=atexit_sleep_ms=0" {
		t.Errorf("Entry = %q", raceexit.Entry)
	}
}

func TestEnv(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"nil", nil, []string{raceexit.Entry}},
		{"added at the end", []string{"PATH=/bin", "HOME=/h"}, []string{"PATH=/bin", "HOME=/h", raceexit.Entry}},
		{"a GORACE of the caller is kept", []string{"GORACE=halt_on_error=1", "PATH=/bin"}, []string{"GORACE=halt_on_error=1", "PATH=/bin"}},
		{"an empty GORACE is kept", []string{"GORACE="}, []string{"GORACE="}},
		{"a similar name is not GORACE", []string{"GORACEX=1"}, []string{"GORACEX=1", raceexit.Entry}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := slices.Clone(tt.in)
			got := raceexit.Env(in)
			if !slices.Equal(got, tt.want) {
				t.Errorf("Env(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if !slices.Equal(in, tt.in) {
				t.Errorf("Env changed its argument to %q", in)
			}
		})
	}
}

// recordingTB records what RequireNoReport reports instead of failing.
type recordingTB struct {
	testing.TB
	errors []string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// other stands for output of the child that is not part of a report.
const other = "github_pat_dummyOTHER"

func TestRequireNoReport(t *testing.T) {
	// The shape of a report as the race runtime prints it, once as it is and
	// once as lines of a text log.
	report := "==================\n" + raceexit.Report + "\nWrite at 0x00c0000a0 by goroutine 7:\n  main.f()\n==================\n"
	logged := `level=INFO msg="upstream output" line==================` + "\n" +
		`level=INFO msg="upstream output" line="` + raceexit.Report + `"` + "\n" +
		`level=INFO msg="upstream output" line="Write at 0x00c0000a0 by goroutine 7:"` + "\n" +
		`level=INFO msg="upstream output" line==================` + "\n"
	tests := []struct {
		name   string
		output string
		want   []string // in the message; nil: no failure
	}{
		{name: "empty", output: ""},
		{name: "no report", output: "listening on 127.0.0.1:1\nserver stopped gracefully\n"},
		{
			name:   "a report among other output",
			output: "before " + other + "\n" + report + "after " + other + "\n",
			want:   []string{"1 race(s)", "my child", raceexit.Report, "Write at", "main.f()"},
		},
		{
			name:   "two reports",
			output: report + "between " + other + "\n" + report,
			want:   []string{"2 race(s)"},
		},
		{
			name:   "a report in a log",
			output: "level=INFO msg=start\n" + logged + `level=INFO msg="` + other + `"` + "\n",
			want:   []string{"1 race(s)", "Write at"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &recordingTB{TB: t}
			raceexit.RequireNoReport(r, "my child", tt.output)
			if tt.want == nil {
				if len(r.errors) != 0 {
					t.Errorf("failed with %q, want no failure", r.errors)
				}
				return
			}
			if len(r.errors) != 1 {
				t.Fatalf("failed %d times, want once: %q", len(r.errors), r.errors)
			}
			for _, w := range tt.want {
				if !strings.Contains(r.errors[0], w) {
					t.Errorf("message has no %q:\n%s", w, r.errors[0])
				}
			}
			// Only the reports are printed.
			if strings.Contains(r.errors[0], other) {
				t.Errorf("message has output that is not part of a report:\n%s", r.errors[0])
			}
		})
	}
}
