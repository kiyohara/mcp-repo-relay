package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestMarker(t *testing.T) {
	m, err := newMarker(time.Date(2026, 12, 10, 15, 4, 5, 0, time.FixedZone("JST", 9*3600)), bytes.NewReader([]byte{0xde, 0xad, 0xbe, 0xef}))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[mcp-repo-relay-e2e run 20261210T060405Z-deadbeef]"; m.String() != want {
		t.Errorf("newMarker = %q, want %q", m, want)
	}
	if p, err := ParseMarker(m.String()); err != nil || !sameMarker(p, m) {
		t.Errorf("ParseMarker(%q) = %q, %v", m, p, err)
	}
	if _, err := newMarker(time.Now(), bytes.NewReader([]byte{1})); err == nil {
		t.Error("newMarker with too few random bytes succeeded")
	}
	if sameMarker(Marker{}, Marker{}) {
		t.Error("two zero markers are the same marker")
	}

	for title, want := range map[string]bool{
		m.title("x"):           true,
		m.String():             true,
		m.String() + "x":       false, // glued to the next word
		"x " + m.String():      false, // not at the start
		markerPrefix + "x] y":  false,
		strings.ToUpper(m.s):   false,
		m.s[:len(m.s)-1] + " ": false,
		strings.Replace(m.s, "deadbeef", "deadbeefe", 1): false,
		"": false,
	} {
		got, ok := titleMarker(title)
		if ok != want || (ok && !sameMarker(got, m)) {
			t.Errorf("titleMarker(%q) = %q, %v; want %v", title, got, ok, want)
		}
	}
	if b := m.body("text"); !strings.Contains(b, m.String()) {
		t.Errorf("Body = %q, want the marker in it", b)
	}
}
