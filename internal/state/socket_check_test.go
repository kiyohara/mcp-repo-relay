package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// treeOf reads what the tree below dir holds: per path, the type, the mode,
// the size and the modification time. It changes nothing.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			// A directory that cannot be read (mode 0) is kept as it is.
			if errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		tree[path] = fmt.Sprintf("%v %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// TestCheckFallbackSocketAgreesWithChoose is the differential test of
// CheckFallbackSocket: on each fixture, it answers "usable" exactly when
// ChooseFallbackSocket then succeeds, with the same path, and it changes
// nothing in the tree of the test. Every fixture has an absolute TMPDIR below
// the folder of the test (never the real /tmp) and a state directory that
// exists and can be written (the record of ChooseFallbackSocket is not
// predicted).
func TestCheckFallbackSocketAgreesWithChoose(t *testing.T) {
	type fixture struct {
		name string
		// setup prepares the fixture below tmp for d, and returns the TMPDIR
		// of env and the limit. usable is what the test expects; the check
		// is that both functions agree, and this guards that the fixture is
		// what it is meant to be (nil: it depends on whether the test runs as
		// root).
		setup  func(t *testing.T, d *Dir, tmp string) (string, int)
		usable *bool
	}
	yes, no := true, false
	fallbackDir := func(base string) string {
		return filepath.Join(base, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
	}
	fixtures := []fixture{
		{"missing_directory", func(_ *testing.T, _ *Dir, tmp string) (string, int) {
			return tmp, 1000
		}, &yes},
		{"private_directory", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			mkdirMode(t, fallbackDir(tmp), 0o700)
			return tmp, 1000
		}, &yes},
		{"directory_0755", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			mkdirMode(t, fallbackDir(tmp), 0o755)
			return tmp, 1000
		}, &no},
		{"directory_0710", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			mkdirMode(t, fallbackDir(tmp), 0o710)
			return tmp, 1000
		}, &no},
		{"symlink_to_private_directory", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			target := filepath.Join(tmp, "target")
			mkdirMode(t, target, 0o700)
			if err := os.Symlink(target, fallbackDir(tmp)); err != nil {
				t.Fatal(err)
			}
			return tmp, 1000
		}, &no},
		{"dangling_symlink", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			if err := os.Symlink(filepath.Join(tmp, "nowhere"), fallbackDir(tmp)); err != nil {
				t.Fatal(err)
			}
			return tmp, 1000
		}, &no},
		{"file_in_place", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			if err := os.WriteFile(fallbackDir(tmp), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return tmp, 1000
		}, &no},
		{"tmpdir_missing", func(_ *testing.T, _ *Dir, tmp string) (string, int) {
			return filepath.Join(tmp, "missing"), 1000
		}, &no},
		{"tmpdir_is_a_file", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			file := filepath.Join(tmp, "file")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return file, 1000
		}, &no},
		{"tmpdir_group_writable", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			shared := filepath.Join(tmp, "shared")
			mkdirMode(t, shared, 0o775)
			return shared, 1000
		}, &no},
		{"tmpdir_sticky", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			sticky := filepath.Join(tmp, "sticky")
			mkdirMode(t, sticky, 0o777|fs.ModeSticky)
			return sticky, 1000
		}, &yes},
		{"tmpdir_read_only_mode", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			ro := filepath.Join(tmp, "ro")
			mkdirMode(t, ro, 0o555)
			t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
			return ro, 1000
		}, nil}, // root can create there; another user cannot
		{"tmpdir_through_a_link", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			realDir := filepath.Join(tmp, "real")
			mkdirMode(t, realDir, 0o755)
			link := filepath.Join(tmp, "link")
			if err := os.Symlink(realDir, link); err != nil {
				t.Fatal(err)
			}
			return link, 1000
		}, &yes},
		{"too_long", func(_ *testing.T, d *Dir, tmp string) (string, int) {
			return tmp, len(fallbackPath(tmp, d)) - 1
		}, &no},
		{"exactly_the_limit", func(_ *testing.T, d *Dir, tmp string) (string, int) {
			return tmp, len(fallbackPath(tmp, d))
		}, &yes},
		{"tmpdir_with_a_line_break", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			odd := filepath.Join(tmp, "a\nb")
			mkdirMode(t, odd, 0o755)
			return odd, 1000
		}, &no},
	}
	if os.Geteuid() == 0 {
		fixtures = append(fixtures, fixture{"other_owner", func(t *testing.T, _ *Dir, tmp string) (string, int) {
			dir := fallbackDir(tmp)
			mkdirMode(t, dir, 0o700)
			if err := os.Chown(dir, 12345, -1); err != nil {
				t.Fatal(err)
			}
			return tmp, 1000
		}, &no})
	}

	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			d, tmp := openDeepDir(t)
			base, limit := f.setup(t, d, tmp)
			env := []string{"TMPDIR=" + base}
			root := filepath.Dir(tmp)

			before := treeOf(t, root)
			checked, checkErr := d.CheckFallbackSocket(env, limit)
			after := treeOf(t, root)
			for path, v := range before {
				if w, ok := after[path]; !ok || w != v {
					t.Errorf("CheckFallbackSocket changed %q: %q, then %q", path, v, w)
				}
			}
			for path := range after {
				if _, ok := before[path]; !ok {
					t.Errorf("CheckFallbackSocket created %q", path)
				}
			}
			if want := fallbackPath(base, d); checked != want {
				t.Errorf("CheckFallbackSocket path = %q, want %q", checked, want)
			}

			chosen, chooseErr := d.ChooseFallbackSocket(env, limit)
			if (checkErr == nil) != (chooseErr == nil) {
				t.Fatalf("CheckFallbackSocket error = %v, but ChooseFallbackSocket = %q, %v", checkErr, chosen, chooseErr)
			}
			if chooseErr == nil && chosen != checked {
				t.Errorf("ChooseFallbackSocket = %q, CheckFallbackSocket = %q", chosen, checked)
			}
			if f.usable != nil && *f.usable != (checkErr == nil) {
				t.Errorf("usable = %v (error %v), want %v", checkErr == nil, checkErr, *f.usable)
			}
		})
	}
}

func TestCheckFallbackSocketForAMissingStateDirectory(t *testing.T) {
	// doctor checks the fallback of a state directory that is not created
	// yet: only Path is used, and nothing is created.
	base := realTempDir(t)
	tmp := filepath.Join(base, "tmp")
	mkdirMode(t, tmp, 0o755)
	d := &Dir{Path: filepath.Join(base, "state", "mcp-repo-relay", "0123456789abcdef"), Key: "0123456789abcdef"}
	path, err := d.CheckFallbackSocket([]string{"TMPDIR=" + tmp}, 1000)
	if err != nil || path != fallbackPath(tmp, d) {
		t.Errorf("CheckFallbackSocket = %q, %v; want %q, nil", path, err, fallbackPath(tmp, d))
	}
	for _, p := range []string{filepath.Join(base, "state"), filepath.Dir(path)} {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q was created (%v)", p, err)
		}
	}
}
