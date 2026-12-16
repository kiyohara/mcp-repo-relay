package procenv_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
)

// The directories of production (D20), in their order. CompletePath reads
// only its arguments, so the table names them without touching them.
var productionDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func TestCompletePath(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		dirs []string
		want []string
	}{
		{
			name: "added at the end, in the order of dirs",
			env:  []string{"HOME=/h", "PATH=/usr/bin:/bin", "LANG=C"},
			dirs: productionDirs,
			want: []string{"HOME=/h", "PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin", "LANG=C"},
		},
		{
			name: "a dir already in PATH is not added, and keeps its place",
			env:  []string{"PATH=/usr/local/bin:/usr/bin"},
			dirs: productionDirs,
			want: []string{"PATH=/usr/local/bin:/usr/bin:/opt/homebrew/bin"},
		},
		{
			name: "every dir already in PATH: unchanged",
			env:  []string{"PATH=/opt/homebrew/bin:/x:/usr/local/bin"},
			dirs: productionDirs,
			want: []string{"PATH=/opt/homebrew/bin:/x:/usr/local/bin"},
		},
		{
			name: "entries are compared by their exact spelling",
			env:  []string{"PATH=/usr/local/bin/:/opt/homebrew//bin"},
			dirs: productionDirs,
			want: []string{"PATH=/usr/local/bin/:/opt/homebrew//bin:/opt/homebrew/bin:/usr/local/bin"},
		},
		{
			name: "a dir twice in dirs is added once",
			env:  []string{"PATH=/a"},
			dirs: []string{"/b", "/c", "/b"},
			want: []string{"PATH=/a:/b:/c"},
		},
		{
			name: "empty and relative entries are kept: nothing is removed or moved",
			env:  []string{"PATH=:.:/a::bin:"},
			dirs: []string{"/b"},
			want: []string{"PATH=:.:/a::bin::/b"},
		},
		{
			name: "no PATH: the dirs, at the end",
			env:  []string{"HOME=/h", "LANG=C"},
			dirs: productionDirs,
			want: []string{"HOME=/h", "LANG=C", "PATH=/opt/homebrew/bin:/usr/local/bin"},
		},
		{
			name: "empty PATH: the dirs, without a leading separator",
			env:  []string{"HOME=/h", "PATH=", "LANG=C"},
			dirs: productionDirs,
			want: []string{"HOME=/h", "PATH=/opt/homebrew/bin:/usr/local/bin", "LANG=C"},
		},
		{
			name: "several PATH entries: the last one is completed, at its place, and the earlier ones are dropped",
			env:  []string{"A=1", "PATH=/old:/opt/homebrew/bin", "B=2", "PATH=/new", "C=3"},
			dirs: productionDirs,
			want: []string{"A=1", "B=2", "PATH=/new:/opt/homebrew/bin:/usr/local/bin", "C=3"},
		},
		{
			name: "several PATH entries, the last one empty",
			env:  []string{"PATH=/old", "A=1", "PATH="},
			dirs: productionDirs,
			want: []string{"A=1", "PATH=/opt/homebrew/bin:/usr/local/bin"},
		},
		{
			name: "several PATH entries, no dirs: the earlier ones are dropped all the same",
			env:  []string{"PATH=/old", "A=1", "PATH=/new"},
			dirs: nil,
			want: []string{"A=1", "PATH=/new"},
		},
		{
			name: "no dirs: unchanged",
			env:  []string{"HOME=/h", "PATH=/a:.", "LANG=C"},
			dirs: nil,
			want: []string{"HOME=/h", "PATH=/a:.", "LANG=C"},
		},
		{
			name: "no dirs, empty PATH: stays empty",
			env:  []string{"PATH="},
			dirs: []string{},
			want: []string{"PATH="},
		},
		{
			// As in CleanPath: what the tests set completeDirs to (nothing)
			// must not give a process a PATH that it did not have.
			name: "no dirs, no PATH: no PATH is made",
			env:  []string{"HOME=/h"},
			dirs: nil,
			want: []string{"HOME=/h"},
		},
		{
			name: "nil env and dirs: the dirs",
			env:  nil,
			dirs: productionDirs,
			want: []string{"PATH=/opt/homebrew/bin:/usr/local/bin"},
		},
		{
			name: "nil env, no dirs: empty, not nil",
			env:  nil,
			dirs: nil,
			want: []string{},
		},
		{
			name: "other variables are copied as they are",
			env: []string{
				"Path=.", "path=/x", "XPATH=/y", "PATHX=:", "NOEQUALS", "PATH", "", "=odd",
				"DUP=1", "DUP=2", "EMPTY=", "PATH=/a",
			},
			dirs: []string{"/b"},
			want: []string{
				"Path=.", "path=/x", "XPATH=/y", "PATHX=:", "NOEQUALS", "PATH", "", "=odd",
				"DUP=1", "DUP=2", "EMPTY=", "PATH=/a:/b",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := slices.Clone(tt.env)
			beforeDirs := slices.Clone(tt.dirs)
			got := procenv.CompletePath(tt.env, tt.dirs)

			if got == nil {
				t.Fatal("the result is nil")
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("CompletePath = %q, want %q", got, tt.want)
			}
			if !slices.Equal(tt.env, before) || (tt.env == nil) != (before == nil) {
				t.Errorf("CompletePath changed env: %q, was %q", tt.env, before)
			}
			if !slices.Equal(tt.dirs, beforeDirs) {
				t.Errorf("CompletePath changed dirs: %q, was %q", tt.dirs, beforeDirs)
			}

			// Completing again adds nothing.
			if again := procenv.CompletePath(got, tt.dirs); !slices.Equal(again, got) {
				t.Errorf("CompletePath(result) = %q, want %q", again, got)
			}
		})
	}
}

// TestCompleteDirs: the shared list is the list of D20, in its order, and
// each call returns a slice of its own (a caller that changes it changes
// nobody else's list).
func TestCompleteDirs(t *testing.T) {
	got := procenv.CompleteDirs()
	if !slices.Equal(got, productionDirs) {
		t.Fatalf("CompleteDirs() = %q, want %q (D20)", got, productionDirs)
	}
	got[0] = "/changed"
	if again := procenv.CompleteDirs(); !slices.Equal(again, productionDirs) {
		t.Errorf("CompleteDirs() after a change to an earlier result = %q, want %q", again, productionDirs)
	}
}

// The result must not share memory with env: relay mode and the hub keep
// using what they built, and env is the process's own os.Environ().
func TestCompletePathDoesNotAliasItsArgument(t *testing.T) {
	for _, env := range [][]string{
		{"HOME=/h", "PATH=/a:/b", "LANG=C"},
		{"HOME=/h", "PATH=/opt/homebrew/bin:/usr/local/bin"}, // nothing to add
		{"HOME=/h", "LANG=C"},                                // no PATH
	} {
		// Spare capacity, so that an append to env could show up in the
		// result, and the other way round.
		env = append(make([]string, 0, len(env)+4), env...)
		before := slices.Clone(env)

		got := procenv.CompletePath(env, productionDirs)
		for i := range got {
			got[i] = "CHANGED=1"
		}
		_ = append(got, "APPENDED=1")
		if !slices.Equal(env, before) {
			t.Errorf("writing to the result changed env: %q, was %q", env, before)
		}

		got = procenv.CompletePath(env, productionDirs)
		want := slices.Clone(got)
		for i := range env {
			env[i] = "CHANGED=1"
		}
		_ = append(env, "APPENDED=1")
		if !slices.Equal(got, want) {
			t.Errorf("writing to env changed the result: %q, was %q", got, want)
		}
	}
}

// D20: what PATH already resolves keeps resolving there; an added dir only
// serves the names that PATH does not have. The dirs are below t.TempDir().
func TestCompletePathKeepsResolution(t *testing.T) {
	root := t.TempDir()
	first := mkdir(t, filepath.Join(root, "first"))
	added := mkdir(t, filepath.Join(root, "added"))
	writeExecutable(t, filepath.Join(first, "op"))
	writeExecutable(t, filepath.Join(added, "op"))
	writeExecutable(t, filepath.Join(added, "docker"))

	env := procenv.CompletePath([]string{"PATH=" + first}, []string{added})
	wantFound(t, "op", env, filepath.Join(first, "op"))
	wantFound(t, "docker", env, filepath.Join(added, "docker"))

	for _, env := range [][]string{{"HOME=/h"}, {"PATH="}, {"PATH=" + first, "PATH="}} {
		got := procenv.CompletePath(env, []string{added})
		wantFound(t, "op", got, filepath.Join(added, "op"))
	}
}
