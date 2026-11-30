package raceexit_test

import (
	"slices"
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
