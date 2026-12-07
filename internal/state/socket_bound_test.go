package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBoundSocketPath(t *testing.T) {
	d, tmp := openDeepDir(t)
	own := filepath.Join(d.Path, "hub.sock")

	// hub.sock fits: it is the path, whatever the record says.
	writeRecord(t, d, "/elsewhere/other.sock\n")
	if path, ok, err := d.BoundSocketPath(len(own)); path != own || !ok || err != nil {
		t.Errorf("BoundSocketPath = %q, %v, %v; want %q, true, nil", path, ok, err, own)
	}

	// hub.sock does not fit; the records below do.
	limit := len(own) - 1
	private := filepath.Join(tmp, "private")
	mkdirMode(t, private, 0o700)
	bound := filepath.Join(private, fallbackSocketName(d.Path))
	if filepath.Base(bound) != filepath.Base(fallbackPath(tmp, d)) {
		t.Fatalf("the name %q is not the fallback name of the directory", filepath.Base(bound))
	}

	t.Run("no record", func(t *testing.T) {
		if err := os.Remove(filepath.Join(d.Path, "socket-path")); err != nil {
			t.Fatal(err)
		}
		if path, ok, err := d.BoundSocketPath(limit); path != "" || ok || err != nil {
			t.Errorf("BoundSocketPath = %q, %v, %v; want \"\", false, nil", path, ok, err)
		}
	})

	t.Run("the name of the directory", func(t *testing.T) {
		writeRecord(t, d, bound+"\n")
		if path, ok, err := d.BoundSocketPath(limit); path != bound || !ok || err != nil {
			t.Errorf("BoundSocketPath = %q, %v, %v; want %q, true, nil", path, ok, err, bound)
		}
		// The directory is gone: as without a record (SocketPath's rule).
		writeRecord(t, d, filepath.Join(tmp, "gone", filepath.Base(bound))+"\n")
		if path, ok, err := d.BoundSocketPath(limit); path != "" || ok || err != nil {
			t.Errorf("BoundSocketPath = %q, %v, %v; want \"\", false, nil", path, ok, err)
		}
	})

	t.Run("another name", func(t *testing.T) {
		// The fallback name of another state directory of the key, and a name
		// that no relay chooses: SocketPath (M2) takes them, BoundSocketPath
		// does not, also when the directory is gone.
		otherDir := d.Path + "-other"
		for _, recorded := range []string{
			filepath.Join(private, fallbackSocketName(otherDir)),
			filepath.Join(private, "x.sock"),
			filepath.Join(private, strings.ToUpper(filepath.Base(bound))),
		} {
			writeRecord(t, d, recorded+"\n")
			if path, ok, err := d.SocketPath(limit); path != recorded || !ok || err != nil {
				t.Fatalf("SocketPath = %q, %v, %v; want %q, true, nil", path, ok, err, recorded)
			}
			path, ok, err := d.BoundSocketPath(limit)
			if err == nil || path != "" || ok {
				t.Errorf("record %q: BoundSocketPath = %q, %v, %v; want an error", recorded, path, ok, err)
			}
			gone := filepath.Join(tmp, "gone", filepath.Base(recorded))
			writeRecord(t, d, gone+"\n")
			path, ok, err = d.BoundSocketPath(limit)
			if err == nil || path != "" || ok {
				t.Errorf("record %q: BoundSocketPath = %q, %v, %v; want an error", gone, path, ok, err)
			}
		}
	})

	t.Run("the rules of SocketPath", func(t *testing.T) {
		open := filepath.Join(tmp, "open")
		mkdirMode(t, open, 0o755)
		for _, recorded := range []string{
			"relative/" + filepath.Base(bound),
			filepath.Join(open, filepath.Base(bound)),
		} {
			writeRecord(t, d, recorded+"\n")
			if path, ok, err := d.BoundSocketPath(limit); err == nil || path != "" || ok {
				t.Errorf("record %q: BoundSocketPath = %q, %v, %v; want an error", recorded, path, ok, err)
			}
		}
	})

	t.Run("errors do not quote the record", func(t *testing.T) {
		const marker = "MARKER_FROM_THE_RECORD"
		writeRecord(t, d, filepath.Join(private, marker+".sock")+"\n")
		_, _, err := d.BoundSocketPath(limit)
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Errorf("BoundSocketPath: %v", err)
		}
	})

	t.Run("creates nothing", func(t *testing.T) {
		before := tree(t, tmp)
		writeRecord(t, d, filepath.Join(tmp, "new", filepath.Base(bound))+"\n")
		if _, _, err := d.BoundSocketPath(limit); err != nil {
			t.Fatal(err)
		}
		if after := tree(t, tmp); strings.Join(after, "\n") != strings.Join(before, "\n") {
			t.Errorf("BoundSocketPath changed %s: %q, was %q", tmp, after, before)
		}
	})
}
