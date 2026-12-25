package state

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// openDeepDir returns a new state directory whose hub.sock is longer than
// the fallback socket below tmp, so that a limit can sit between the two.
// The limits passed to SocketPath and ChooseFallbackSocket in these tests
// are chosen by the tests; no socket is created at those paths.
func openDeepDir(t *testing.T) (d *Dir, tmp string) {
	t.Helper()
	base := realTempDir(t)
	tmp = filepath.Join(base, "tmp")
	mkdirMode(t, tmp, 0o755)
	d, err := Open(filepath.Join(base, "state", "a-deeper-directory-for-the-test"), Key("/repo", "github", []byte(t.Name())))
	if err != nil {
		t.Fatal(err)
	}
	if own, fallback := len(filepath.Join(d.Path, "hub.sock")), len(fallbackPath(tmp, d)); own <= fallback {
		t.Fatalf("hub.sock (%d bytes) is not longer than the fallback (%d bytes)", own, fallback)
	}
	return d, tmp
}

// fallbackPath is the path ChooseFallbackSocket should choose for d below
// tmp: the name is the first 16 hexadecimal digits of
// sha256("fallback-socket\x00" + d.Path), written out here again.
func fallbackPath(tmp string, d *Dir) string {
	sum := sha256.Sum256([]byte("fallback-socket\x00" + d.Path))
	return filepath.Join(tmp, fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()), hex.EncodeToString(sum[:8])+".sock")
}

func TestFallbackSocketName(t *testing.T) {
	// Fixed examples, computed outside Go:
	// perl -MDigest::SHA=sha256_hex -e 'print substr(sha256_hex("fallback-socket\0<path>"),0,16)'
	for path, want := range map[string]string{
		"/state/mcp-repo-relay/0123456789abcdef":  "1ad75035f687e6a8.sock",
		"/state2/mcp-repo-relay/0123456789abcdef": "5a5dd181fb5a0467.sock",
	} {
		if got := fallbackSocketName(path); got != want {
			t.Errorf("fallbackSocketName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestChooseFallbackSocketPerStateDir(t *testing.T) {
	// Two state directories of one key (two state homes) under one TMPDIR
	// choose different paths in the same directory, as long as the key's
	// <key>.sock. One state directory chooses the same path every time.
	base := realTempDir(t)
	tmp := filepath.Join(base, "tmp")
	mkdirMode(t, tmp, 0o755)
	key := Key("/repo", "github", []byte(t.Name()))
	env := []string{"TMPDIR=" + tmp}
	var paths []string
	for _, home := range []string{"state-a", "state-b"} {
		d, err := Open(filepath.Join(base, home), key)
		if err != nil {
			t.Fatal(err)
		}
		first, err := d.ChooseFallbackSocket(env, 1000)
		if err != nil {
			t.Fatal(err)
		}
		again, err := d.ChooseFallbackSocket(env, 1000)
		if err != nil || again != first {
			t.Errorf("%s: ChooseFallbackSocket again = %q, %v; want %q", home, again, err, first)
		}
		if want := fallbackPath(tmp, d); first != want {
			t.Errorf("%s: ChooseFallbackSocket = %q, want %q", home, first, want)
		}
		if len(filepath.Base(first)) != len(key+".sock") {
			t.Errorf("%s: name %q is not as long as %q", home, filepath.Base(first), key+".sock")
		}
		paths = append(paths, first)
	}
	if paths[0] == paths[1] {
		t.Errorf("two state directories of one key chose the same path %q", paths[0])
	}
	if filepath.Dir(paths[0]) != filepath.Dir(paths[1]) {
		t.Errorf("the paths %q and %q are in different directories", paths[0], paths[1])
	}
}

// writeRecord writes the socket-path record of d by hand.
func writeRecord(t *testing.T, d *Dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.Path, "socket-path"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSocketPathOwn(t *testing.T) {
	d := openTestDir(t)
	own := filepath.Join(d.Path, "hub.sock")
	// A record is ignored while hub.sock fits.
	writeRecord(t, d, "/elsewhere/x.sock\n")
	for _, limit := range []int{len(own), len(own) + 1, 1000} {
		path, ok, err := d.SocketPath(limit)
		if path != own || !ok || err != nil {
			t.Errorf("SocketPath(%d) = %q, %v, %v; want %q, true, nil", limit, path, ok, err, own)
		}
	}
}

func TestChooseFallbackSocket(t *testing.T) {
	d, tmp := openDeepDir(t)
	env := []string{"TMPDIR=" + tmp, "HOME=/nonexistent"}
	want := fallbackPath(tmp, d)
	limit := len(want)

	// Before a relay has chosen: no path, no error.
	if path, ok, err := d.SocketPath(limit); path != "" || ok || err != nil {
		t.Fatalf("SocketPath without a record = %q, %v, %v; want \"\", false, nil", path, ok, err)
	}

	got, err := d.ChooseFallbackSocket(env, limit)
	if err != nil || got != want {
		t.Fatalf("ChooseFallbackSocket = %q, %v; want %q", got, err, want)
	}
	requireMode(t, filepath.Dir(want), 0o700)
	requireOwnerIsMe(t, filepath.Dir(want))
	record := filepath.Join(d.Path, "socket-path")
	requireMode(t, record, 0o600)
	requireOwnerIsMe(t, record)
	if data, err := os.ReadFile(record); err != nil || string(data) != want+"\n" {
		t.Errorf("record = %q, %v; want %q", data, err, want+"\n")
	}
	// Nothing else is left in the state directory (no temporary file).
	entries, err := os.ReadDir(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "socket-path" {
		t.Errorf("state directory holds %v, want only socket-path", entries)
	}

	// Every call reads the record again.
	if path, ok, err := d.SocketPath(limit); path != want || !ok || err != nil {
		t.Errorf("SocketPath = %q, %v, %v; want %q, true, nil", path, ok, err, want)
	}
	// A record that has become too long for the limit is refused.
	if _, _, err := d.SocketPath(limit - 1); err == nil {
		t.Error("SocketPath accepted a record over the limit")
	}

	// Another key reuses the existing directory, and choosing again for the
	// same key rewrites the record.
	other, err := Open(filepath.Dir(filepath.Dir(d.Path)), Key("/repo", "other", nil))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := other.ChooseFallbackSocket(env, limit); err != nil || got != fallbackPath(tmp, other) {
		t.Errorf("ChooseFallbackSocket for another key = %q, %v", got, err)
	}
	writeRecord(t, d, "/stale/x.sock\n")
	if got, err := d.ChooseFallbackSocket(env, limit); err != nil || got != want {
		t.Errorf("ChooseFallbackSocket again = %q, %v", got, err)
	}
	if data, err := os.ReadFile(record); err != nil || string(data) != want+"\n" {
		t.Errorf("rewritten record = %q, %v; want %q", data, err, want+"\n")
	}
}

func TestChooseFallbackSocketTooLong(t *testing.T) {
	d, tmp := openDeepDir(t)
	want := fallbackPath(tmp, d)
	_, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + tmp}, len(want)-1)
	if err == nil {
		t.Fatal("ChooseFallbackSocket accepted a path over the limit")
	}
	if !strings.Contains(err.Error(), "TMPDIR") || !strings.Contains(err.Error(), "XDG_STATE_HOME") {
		t.Errorf("error %q does not say what to shorten", err)
	}
	// Nothing was created.
	if _, err := os.Lstat(filepath.Dir(want)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket directory was created: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(d.Path, "socket-path")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the record was written: %v", err)
	}
}

func TestChooseFallbackSocketNotPrivate(t *testing.T) {
	check := func(t *testing.T, d *Dir, tmp string) {
		t.Helper()
		want := fallbackPath(tmp, d)
		if _, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + tmp}, len(want)); !errors.Is(err, ErrNotPrivate) {
			t.Errorf("ChooseFallbackSocket: error %v, want ErrNotPrivate", err)
		}
		if _, err := os.Lstat(filepath.Join(d.Path, "socket-path")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the record was written: %v", err)
		}
	}

	t.Run("modes", func(t *testing.T) {
		for _, mode := range []fs.FileMode{0o755, 0o750, 0o710, 0o701, 0o770, 0o777} {
			d, tmp := openDeepDir(t)
			dir := filepath.Dir(fallbackPath(tmp, d))
			mkdirMode(t, dir, mode)
			check(t, d, tmp)
			requireMode(t, dir, mode) // no chmod
		}
	})

	t.Run("symlink_to_private_dir", func(t *testing.T) {
		// A link to a 0700 directory of the current user is refused too: the
		// link could be replaced after the check (docs/dev/design/m2-relay/ §4.4).
		d, tmp := openDeepDir(t)
		target := filepath.Join(tmp, "target")
		mkdirMode(t, target, 0o700)
		if err := os.Symlink(target, filepath.Dir(fallbackPath(tmp, d))); err != nil {
			t.Fatal(err)
		}
		check(t, d, tmp)
	})

	t.Run("other_owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a directory to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		d, tmp := openDeepDir(t)
		dir := filepath.Dir(fallbackPath(tmp, d))
		mkdirMode(t, dir, 0o700)
		if err := os.Chown(dir, 12345, -1); err != nil {
			t.Fatal(err)
		}
		check(t, d, tmp)
	})

	t.Run("file_in_place", func(t *testing.T) {
		d, tmp := openDeepDir(t)
		if err := os.WriteFile(filepath.Dir(fallbackPath(tmp, d)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + tmp}, 1000); err == nil {
			t.Error("ChooseFallbackSocket accepted a file in place of the directory")
		}
	})
}

func TestSocketPathRecord(t *testing.T) {
	d, tmp := openDeepDir(t)
	// hub.sock does not fit; the records below do.
	limit := len(filepath.Join(d.Path, "hub.sock")) - 1
	private := filepath.Join(tmp, "private")
	mkdirMode(t, private, 0o700)
	open := filepath.Join(tmp, "open")
	mkdirMode(t, open, 0o755)
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(tmp, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("valid", func(t *testing.T) {
		want := filepath.Join(private, "x.sock")
		for _, content := range []string{want + "\n", want} {
			writeRecord(t, d, content)
			if path, ok, err := d.SocketPath(limit); path != want || !ok || err != nil {
				t.Errorf("record %q: SocketPath = %q, %v, %v; want %q, true, nil", content, path, ok, err, want)
			}
		}
	})

	t.Run("directory_gone", func(t *testing.T) {
		// The temporary directory was cleaned up since the record was
		// written: no hub can be there, so it is as without a record.
		writeRecord(t, d, filepath.Join(tmp, "gone", "x.sock")+"\n")
		if path, ok, err := d.SocketPath(limit); path != "" || ok || err != nil {
			t.Errorf("SocketPath = %q, %v, %v; want \"\", false, nil", path, ok, err)
		}
	})

	t.Run("refused", func(t *testing.T) {
		for name, tc := range map[string]struct {
			content    string
			limit      int
			notPrivate bool
		}{
			"relative":       {content: "relative/x.sock\n", limit: limit},
			"empty":          {content: "", limit: limit},
			"only_newline":   {content: "\n", limit: limit},
			"two_lines":      {content: private + "/x.sock\n" + private + "/y.sock\n", limit: limit},
			"not_clean":      {content: private + "/../private/x.sock\n", limit: limit},
			"root":           {content: "/\n", limit: limit},
			"over_the_limit": {content: private + "/x.sock\n", limit: len(private+"/x.sock") - 1},
			"open_dir":       {content: open + "/x.sock\n", limit: limit, notPrivate: true},
			"symlink_dir":    {content: link + "/x.sock\n", limit: limit, notPrivate: true},
			"below_a_file":   {content: file + "/x.sock\n", limit: limit},
		} {
			t.Run(name, func(t *testing.T) {
				writeRecord(t, d, tc.content)
				path, ok, err := d.SocketPath(tc.limit)
				if err == nil {
					t.Fatalf("SocketPath = %q, %v; want an error", path, ok)
				}
				if path != "" || ok {
					t.Errorf("SocketPath = %q, %v with the error", path, ok)
				}
				if tc.notPrivate && !errors.Is(err, ErrNotPrivate) {
					t.Errorf("error %v, want ErrNotPrivate", err)
				}
			})
		}
	})

	t.Run("other_owner", func(t *testing.T) {
		if os.Geteuid() != 0 {
			t.Skip("needs root to give a directory to another user (the dev container runs the tests as root; the Mac and CI do not)")
		}
		dir := filepath.Join(tmp, "theirs")
		mkdirMode(t, dir, 0o700)
		if err := os.Chown(dir, 12345, -1); err != nil {
			t.Fatal(err)
		}
		writeRecord(t, d, dir+"/x.sock\n")
		if _, _, err := d.SocketPath(limit); !errors.Is(err, ErrNotPrivate) {
			t.Errorf("error %v, want ErrNotPrivate", err)
		}
	})
}

func TestFallbackSocketBase(t *testing.T) {
	for _, tc := range []struct {
		env  []string
		want string
	}{
		{nil, "/tmp"},
		{[]string{"TMPDIR="}, "/tmp"},
		{[]string{"TMPDIR=relative"}, "/tmp"},
		{[]string{"TMPDIR=/var/folders/xy/T/"}, "/var/folders/xy/T"},
		{[]string{"TMPDIR=/a", "TMPDIR=/b"}, "/b"},
	} {
		if got := fallbackSocketBase(tc.env); got != tc.want {
			t.Errorf("fallbackSocketBase(%q) = %q, want %q", tc.env, got, tc.want)
		}
	}
}

// socketLimit is the longest socket path the operating system accepts.
func socketLimit() int {
	if runtime.GOOS == "linux" {
		return 107
	}
	return 103
}

// shortSocketDir returns a 0700 directory in which a socket path fits:
// below t.TempDir() when that is short enough, and otherwise a directory
// with a short name made by os.MkdirTemp and removed at the end of the test.
func shortSocketDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "s")
	if len(filepath.Join(dir, "stale.sock")) <= socketLimit() {
		mkdirMode(t, dir, 0o700)
		return dir
	}
	dir, err := os.MkdirTemp("", "st")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if len(filepath.Join(dir, "stale.sock")) > socketLimit() {
		t.Fatalf("no short directory for a socket: %s", dir)
	}
	return dir
}

// staleSocket leaves a socket file at path with nobody listening, as a
// killed hub does.
func staleSocket(t *testing.T, path string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveStaleSocket(t *testing.T) {
	dir := shortSocketDir(t)

	t.Run("socket", func(t *testing.T) {
		path := filepath.Join(dir, "stale.sock")
		staleSocket(t, path)
		if err := RemoveStaleSocket(path); err != nil {
			t.Fatalf("RemoveStaleSocket: %v", err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the socket is still there: %v", err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		if err := RemoveStaleSocket(filepath.Join(dir, "missing.sock")); err != nil {
			t.Errorf("RemoveStaleSocket of a missing path: %v", err)
		}
	})

	t.Run("kept", func(t *testing.T) {
		target := filepath.Join(dir, "target.sock")
		staleSocket(t, target)
		cases := map[string]func(path string) error{
			"file":     func(path string) error { return os.WriteFile(path, []byte("x"), 0o600) },
			"dir":      func(path string) error { return os.Mkdir(path, 0o700) },
			"symlink":  func(path string) error { return os.Symlink(target, path) },
			"dangling": func(path string) error { return os.Symlink(filepath.Join(dir, "nowhere"), path) },
		}
		for name, create := range cases {
			t.Run(name, func(t *testing.T) {
				path := filepath.Join(dir, "k-"+name)
				if err := create(path); err != nil {
					t.Fatal(err)
				}
				before, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := RemoveStaleSocket(path); err == nil {
					t.Error("RemoveStaleSocket removed or accepted something that is not a socket")
				}
				after, err := os.Lstat(path)
				if err != nil {
					t.Fatalf("it is gone: %v", err)
				}
				if before.Mode() != after.Mode() {
					t.Errorf("mode changed from %v to %v", before.Mode(), after.Mode())
				}
			})
		}
		// The target of the link is left alone as well.
		if info, err := os.Lstat(target); err != nil || info.Mode().Type() != fs.ModeSocket {
			t.Errorf("the socket behind the link: %v, %v", info, err)
		}
	})
}

func TestSocketPathErrorsDoNotQuoteTheRecord(t *testing.T) {
	// What the record holds is not shown: only the record's own path, which
	// is in the state directory, and a fixed reason. The cause stays
	// available to errors.Is.
	d, tmp := openDeepDir(t)
	limit := len(filepath.Join(d.Path, "hub.sock")) - 1
	target := filepath.Join(tmp, "target")
	mkdirMode(t, target, 0o700)
	link := filepath.Join(tmp, "MARKER_LINK")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(tmp, "MARKER_OPEN")
	mkdirMode(t, open, 0o755)
	for _, tc := range []struct {
		content    string
		notPrivate bool
	}{
		{"/dev/null/MARKER/x.sock\n", false},
		{link + "/x.sock\n", true},
		{open + "/x.sock\n", true},
	} {
		writeRecord(t, d, tc.content)
		path, ok, err := d.SocketPath(limit)
		if err == nil {
			t.Errorf("record %q: SocketPath = %q, %v; want an error", tc.content, path, ok)
			continue
		}
		if strings.Contains(err.Error(), "MARKER") {
			t.Errorf("record %q: the error quotes the record: %v", tc.content, err)
		}
		if !strings.Contains(err.Error(), filepath.Join(d.Path, "socket-path")) {
			t.Errorf("record %q: the error %q does not name the record", tc.content, err)
		}
		if tc.notPrivate != errors.Is(err, ErrNotPrivate) {
			t.Errorf("record %q: errors.Is(err, ErrNotPrivate) = %v, want %v", tc.content, !tc.notPrivate, tc.notPrivate)
		}
	}
}

func TestFallbackSocketInAReplaceablePlace(t *testing.T) {
	// The directories above the fallback directory get the check of Open:
	// in a directory that the group can write without the sticky bit, the
	// private fallback directory could be renamed and replaced after the
	// check. Refused when choosing (nothing is created) and when reading a
	// record (without quoting it).
	const hint = "(chmod g-w, or chmod go-w)"

	t.Run("choose", func(t *testing.T) {
		d, tmp := openDeepDir(t)
		shared := filepath.Join(tmp, "shared")
		mkdirMode(t, shared, 0o775)
		want := fallbackPath(shared, d)
		_, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + shared}, len(want))
		if !errors.Is(err, ErrNotPrivate) || !strings.Contains(err.Error(), hint) {
			t.Errorf("error %v, want ErrNotPrivate with %q", err, hint)
		}
		if entries, err := os.ReadDir(shared); err != nil || len(entries) != 0 {
			t.Errorf("the shared directory holds %d entries (%v), want none", len(entries), err)
		}
		if _, err := os.Lstat(filepath.Join(d.Path, "socket-path")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("socket-path was written (%v)", err)
		}
	})

	t.Run("read", func(t *testing.T) {
		d, tmp := openDeepDir(t)
		limit := len(filepath.Join(d.Path, "hub.sock")) - 1
		shared := filepath.Join(tmp, "MARKER_SHARED")
		mkdirMode(t, shared, 0o775)
		recorded := fallbackPath(shared, d)
		mkdirMode(t, filepath.Dir(recorded), 0o700)
		writeRecord(t, d, recorded+"\n")
		path, ok, err := d.SocketPath(limit)
		if !errors.Is(err, ErrNotPrivate) || !strings.Contains(err.Error(), hint) {
			t.Fatalf("SocketPath = %q, %v, %v; want ErrNotPrivate with %q", path, ok, err, hint)
		}
		if strings.Contains(err.Error(), "MARKER") {
			t.Errorf("the error quotes the record: %v", err)
		}
		if !strings.Contains(err.Error(), filepath.Join(d.Path, "socket-path")) {
			t.Errorf("the error %q does not name the record", err)
		}
	})
}

// openDirWithLongSocket returns a state directory whose hub.sock is longer
// than any fallback path of the test.
func openDirWithLongSocket(t *testing.T) *Dir {
	t.Helper()
	d, err := Open(filepath.Join(realTempDir(t), strings.Repeat("s", 200)), Key("/repo", "github", []byte(t.Name())))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFallbackSocketUsualPlaces(t *testing.T) {
	// The usual places of the fallback pass, as the dev container (root),
	// CI (not root) and the Mac have them.
	d := openDirWithLongSocket(t)
	limit := len(filepath.Join(d.Path, "hub.sock")) - 1

	mkdirTemp, err := os.MkdirTemp("", "state-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(mkdirTemp) })
	// t.TempDir() is not resolved: on macOS it is below /var, a link to
	// /private/var.
	for _, base := range []string{t.TempDir(), mkdirTemp} {
		path, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + base}, limit)
		if err != nil {
			t.Errorf("TMPDIR %s: ChooseFallbackSocket: %v", base, err)
			continue
		}
		if got, ok, err := d.SocketPath(limit); got != path || !ok || err != nil {
			t.Errorf("TMPDIR %s: SocketPath = %q, %v, %v; want %q, true, nil", base, got, ok, err, path)
		}
	}

	// The real TMPDIR of the test and /tmp (on macOS a link to
	// /private/tmp) are only checked: nothing is created there.
	bases := []string{"/tmp"}
	if dir := os.Getenv("TMPDIR"); filepath.IsAbs(dir) {
		bases = append(bases, dir)
	}
	for _, base := range bases {
		dir := filepath.Join(filepath.Clean(base), fmt.Sprintf("mcp-repo-relay-%d", os.Geteuid()))
		if err := checkNotReplaceable(dir, placeCheck{what: "check the socket directory"}); err != nil {
			t.Errorf("TMPDIR %s: %v", base, err)
		}
	}
}

func TestChooseFallbackSocketUnusableTMPDIR(t *testing.T) {
	// A TMPDIR with a line break is a valid directory name, but the record
	// could not hold it: SocketPath would refuse what was written. It is
	// refused before anything is created.
	for _, name := range []string{"a\nb", "a\rb"} {
		d, tmp := openDeepDir(t)
		odd := filepath.Join(tmp, name)
		mkdirMode(t, odd, 0o755)
		if got, err := d.ChooseFallbackSocket([]string{"TMPDIR=" + odd}, 1000); err == nil {
			t.Errorf("TMPDIR %q: ChooseFallbackSocket = %q, want an error", odd, got)
		}
		if _, err := os.Lstat(filepath.Dir(fallbackPath(odd, d))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("TMPDIR %q: the socket directory was created: %v", odd, err)
		}
		if _, err := os.Lstat(filepath.Join(d.Path, "socket-path")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("TMPDIR %q: the record was written: %v", odd, err)
		}
	}
}
