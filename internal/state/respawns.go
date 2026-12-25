package state

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

const (
	// respawnsName is the record of the starts of a hub after a running one
	// went away (docs/dev/design/m2-relay/ §8, K1b).
	respawnsName = "respawns"
	// maxRespawnsRecord bounds what is read of that record. Written by
	// RecordRespawn, it holds a few lines of about 31 bytes each.
	maxRespawnsRecord = 64 << 10
)

// RespawnsPath returns <dir>/respawns (M2-17).
func (d *Dir) RespawnsPath() string { return filepath.Join(d.Path, respawnsName) }

// respawnLine is one line of the record, as read.
type respawnLine struct {
	text string
	// counted: the line is in the window. That holds for a time in the
	// window, a time after now and a line that cannot be read.
	counted bool
	// readable: the line is a time.
	readable bool
}

// RespawnsWithin returns how many lines of <Path>/respawns, the times at
// which a hub was started again after a running one went away (one per
// line), are in the window: in the last window before now. A time after now
// (the clock went back) and a line that is not a time (an empty line too)
// count as in the window, so that the limit is never loosened. A time
// exactly window before now, or older, is out. Without the file the count
// is 0. Only a relay that holds the lock calls it (docs/dev/design/m2-relay/
// §8).
//
// Beyond the memo, two cases are errors, which never loosen the limit: a
// window that is not positive (the caller turns its default of 0 into 10
// minutes first), and a record larger than 64 KiB, far more than
// [Dir.RecordRespawn] writes. The caller treats any error as "do not start
// the hub again", never as a count of 0.
func (d *Dir) RespawnsWithin(now time.Time, window time.Duration) (int, error) {
	lines, err := d.readRespawns(now, window)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range lines {
		if l.counted {
			n++
		}
	}
	return n, nil
}

// RecordRespawn adds now to <Path>/respawns and writes the record again
// (mode 0600, replaced with a rename). The lines out of the window are
// dropped. A line that is not a time is dropped too, and a line with now
// takes its place, so that the count does not go down. A time after now is
// kept as it is. Only a relay that holds the lock calls it
// (docs/dev/design/m2-relay/ §8).
//
// The errors of [Dir.RespawnsWithin] apply. In addition, when the new record
// would be larger than 64 KiB (many unreadable lines, each turned into a
// time), it is an error and the record is left as it was, so that it stays
// readable.
func (d *Dir) RecordRespawn(now time.Time, window time.Duration) error {
	lines, err := d.readRespawns(now, window)
	if err != nil {
		return err
	}
	stamp := now.UTC().Format(time.RFC3339Nano)
	var out strings.Builder
	for _, l := range lines {
		switch {
		case !l.readable:
			out.WriteString(stamp + "\n")
		case l.counted:
			out.WriteString(l.text + "\n")
		}
	}
	out.WriteString(stamp + "\n")
	if out.Len() > maxRespawnsRecord {
		return fmt.Errorf("the respawn record would be larger than %d bytes; it was left as it is (remove %q to count again)",
			maxRespawnsRecord, d.RespawnsPath())
	}
	return d.writeFileAtomic(respawnsName, []byte(out.String()), time.Time{})
}

// readRespawns reads the record and classifies its lines against now and
// window. A missing record has no lines.
func (d *Dir) readRespawns(now time.Time, window time.Duration) ([]respawnLine, error) {
	if window <= 0 {
		return nil, fmt.Errorf("invalid respawn window %v: want a positive duration", window)
	}
	data, err := d.readSmallFile(respawnsName, maxRespawnsRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lines []respawnLine
	for text := range strings.Lines(string(data)) {
		text = strings.TrimSuffix(text, "\n")
		t, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			lines = append(lines, respawnLine{text: text, counted: true})
			continue
		}
		// now.Sub(t) is negative for a time after now.
		lines = append(lines, respawnLine{text: text, readable: true, counted: now.Sub(t) < window})
	}
	return lines, nil
}
