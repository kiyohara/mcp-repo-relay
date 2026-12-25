package e2e

import (
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

// markerPrefix starts every run marker. It is common to every run, of every
// worktree and every Mac: it is never a proof that an item belongs to a run
// whose record is here (docs/dev/design/m4-github-e2e/ §3.4, §3.5).
const markerPrefix = "[mcp-repo-relay-e2e run "

// markerTimeLayout is the UTC time in a marker.
const markerTimeLayout = "20060102T150405Z"

// markerRandomBytes is the number of random bytes in a marker (8 hex digits).
const markerRandomBytes = 4

// markerPattern is the whole form of a marker.
var markerPattern = regexp.MustCompile(`^\[mcp-repo-relay-e2e run [0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}\]$`)

// errMarkerForm is the error of ParseMarker.
var errMarkerForm = errors.New("not a run marker")

// Marker is the run marker: "[mcp-repo-relay-e2e run <UTC time>-<random>]".
// It starts the title, and is in the body, of every issue and pull request
// that one run creates, and it is saved in the record of the run before the
// first one is created (§3.5). The zero Marker is not a marker; only
// [Session.SaveMarker] makes the marker of a run, and [ParseMarker] reads
// one that the user names to the sweep.
type Marker struct {
	s string
}

// newMarker returns the marker of a run that starts at now, with random
// bytes read from rnd (crypto/rand.Reader in the harness).
func newMarker(now time.Time, rnd io.Reader) (Marker, error) {
	b := make([]byte, markerRandomBytes)
	if _, err := io.ReadFull(rnd, b); err != nil {
		return Marker{}, errors.New("cannot read random bytes for the run marker")
	}
	return Marker{s: markerPrefix + now.UTC().Format(markerTimeLayout) + "-" + hex.EncodeToString(b) + "]"}, nil
}

// ParseMarker returns the marker whose text is s. Anything that is not
// exactly the form of a marker is an error.
func ParseMarker(s string) (Marker, error) {
	if !markerPattern.MatchString(s) {
		return Marker{}, errMarkerForm
	}
	return Marker{s: s}, nil
}

// String returns the text of the marker ("" for the zero Marker).
func (m Marker) String() string { return m.s }

// IsZero reports whether m is the zero Marker.
func (m Marker) IsZero() bool { return m.s == "" }

// title returns a title that starts with the marker: the marker, a space and
// rest. Only this package builds the texts that go to GitHub.
func (m Marker) title(rest string) string { return m.s + " " + rest }

// body returns a body that holds the marker: text, an empty line and the
// marker.
func (m Marker) body(text string) string { return text + "\n\n" + m.s }

// titleMarker returns the marker at the start of title: the text up to and
// including the first "]", when the title starts with the common prefix and
// that text has the whole form of a marker, followed by the end of the title
// or a space. It says nothing about whose marker it is: only an exact match
// with a marker of a record does (sameMarker).
func titleMarker(title string) (Marker, bool) {
	if !strings.HasPrefix(title, markerPrefix) {
		return Marker{}, false
	}
	end := strings.IndexByte(title, ']')
	if end < 0 {
		return Marker{}, false
	}
	m, err := ParseMarker(title[:end+1])
	if err != nil {
		return Marker{}, false
	}
	if rest := title[end+1:]; rest != "" && rest[0] != ' ' {
		return Marker{}, false
	}
	return m, true
}

// sameMarker reports whether a and b are the same marker: the whole text,
// byte for byte (§3.5). A shared prefix is never enough.
func sameMarker(a, b Marker) bool {
	return !a.IsZero() && a.s == b.s
}
