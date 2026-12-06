package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Run relays between the host (o.Stdin, o.Stdout) and the hub of the key
// until stdin ends, ctx is done, or stdout cannot be written; those ends are
// nil (docs/design/m2-relay.md §3.2). It starts the hub of the key, or uses
// the one that runs already (§5), and reads stdin while it waits: it answers
// server/discover at once and keeps the other lines until the hub is there
// (§5.5, §6.2).
//
// Every other end is an *Error, whose Kind the cli maps to the exit code
// (§9.2): KindPrecondition and KindStart when the hub could not be started
// (the requests of the host that wait get the error of §7.4 first), and
// KindLost when the hub or the session was lost while running and the relay
// cannot go on. A hub that was lost while running is started again, within
// the limits of §8 (respawnGate). Run never stops the hub, which other relays
// share.
//
// Wrong Options (no Dir or Config, a StartBudget or StopBudget that is not
// positive, a negative RespawnWindow or MaxRespawns) give a KindPrecondition
// *Error at once, before anything is read or started (§3.2). o.Stderr is
// written through one locked writer, shared by the start and the bridge; nil
// discards the diagnostics.
func Run(ctx context.Context, o Options) error {
	if err := checkOptions(o); err != nil {
		return err
	}
	if err := checkRespawnOptions(o); err != nil {
		return err
	}
	stderr := o.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	o.Stderr = &lockedWriter{w: stderr}
	p := newProxy(o, newConnect(&starter{o: o}))
	return p.run(ctx)
}

// checkRespawnOptions is the part of the check of Options for the limit on
// respawns (§3.2, §8): 0 is the default, a negative value is wrong, with the
// fixed text of checkOptions.
func checkRespawnOptions(o Options) error {
	var problem string
	switch {
	case o.RespawnWindow < 0:
		problem = "a negative window for the limit on respawns"
	case o.MaxRespawns < 0:
		problem = "a negative limit on respawns"
	default:
		return nil
	}
	return &Error{Kind: KindPrecondition, Err: fmt.Errorf("the relay was called wrongly: %s", problem)}
}

// newConnect returns the connect of the bridge for the starter s: the start
// of s (§5.5), whose allowStart it sets to a respawnGate of s's Options. The
// bridge never runs two calls of connect at once (proxy.go), so the session
// state of the running call is handed to the gate in a field.
func newConnect(s *starter) connectFunc {
	g := &respawnGate{o: s.o}
	s.allowStart = g.allow
	return func(ctx context.Context, respawn, session bool) (string, error) {
		g.session = session
		return s.start(ctx, respawn)
	}
}

const (
	// defaultRespawnWindow and defaultMaxRespawns are the limit on respawns
	// while running when Options leaves it at 0: 3 in 10 minutes, per key
	// (docs/design/m2-relay.md §8, K1b).
	defaultRespawnWindow = 10 * time.Minute
	defaultMaxRespawns   = 3
	// respawnsName is the name of the record of the respawns in the state
	// directory, which internal/state reads and writes (Dir.RespawnsWithin,
	// Dir.RecordRespawn). The relay names it only in the hint of §8.
	respawnsName = "respawns"
	// markReadLimit bounds what is read from the end of hub.log for the mark
	// of §8 (iii): at least 64 KiB (§8).
	markReadLimit = 64 << 10
	// lineStoppedNotVerified is what follows the time in the fixed line of
	// the hub when it stopped its upstream because the port could not be
	// verified while it served: the mark of §8 (iii), a contract with the hub
	// (docs/design/m2-owner-check.md §6.3, 4; internal/hub's
	// msgStoppedNotVerified as its text handler writes it, without
	// attributes).
	lineStoppedNotVerified = `level=ERROR msg="the upstream was stopped because its port could not be verified"`
	// msgReadyField starts the rest of the ready line of a hub, after its
	// time and level (internal/hub's msgReady).
	msgReadyField = `msg="hub is ready"`
)

// respawnGate is the allowStart of the relay (docs/design/m2-relay.md §8,
// §13.3 Q5b). It is asked with the lock held, after the starter found no
// usable hub; a hub that another relay started in the meantime is used
// without asking. In order:
//
//  1. The first start of the relay (respawn false) is allowed, and is not
//     counted.
//  2. A relay that holds a session does not start the hub again (§8, §6.4):
//     KindLost.
//  3. The mark (iii): when the part of hub.log after the last ready line has
//     the fixed line of a hub that stopped because the port of its upstream
//     could not be verified, the hub is not started again: KindLost.
//  4. The limit (K1b): when the record of respawns has Options.MaxRespawns
//     or more in Options.RespawnWindow, the hub is not started again:
//     KindLost.
//  5. Otherwise the respawn is recorded, and allowed.
//
// A refusal writes nothing to the record. A failure to read hub.log or the
// record, or to write the record, is a failure of the state before the start
// (§5.7): KindPrecondition, and no start. The text of every refusal is the
// one line that the cli prints on stderr; the gate writes nothing itself.
type respawnGate struct {
	o Options
	// session tells whether the bridge holds a session, as the running call
	// of connect was asked.
	session bool
	// now is the clock of the record; nil means time.Now. Tests replace it.
	now func() time.Time
}

// allow is the gate (see respawnGate). A nil result allows the start.
func (g *respawnGate) allow(respawn bool) *Error {
	if !respawn {
		return nil
	}
	o := g.o
	if g.session {
		return &Error{Kind: KindLost, Err: fmt.Errorf("the hub for %q ended while the relay held a session, which a new hub would not know; the relay does not start it again; restart the server in the host", o.Name)}
	}

	logPath := o.Dir.LogPath()
	marked, err := stoppedNotVerified(logPath)
	if err != nil {
		return &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot tell whether the hub for %q may be started again: %q could not be read (%s)", o.Name, logPath, errorClass(err))}
	}
	if marked {
		return &Error{Kind: KindLost, Err: fmt.Errorf("the hub for %q stopped because the port of its upstream could not be verified; the relay does not start it again; see %q", o.Name, logPath)}
	}

	window := o.RespawnWindow
	if window == 0 {
		window = defaultRespawnWindow
	}
	limit := o.MaxRespawns
	if limit == 0 {
		limit = defaultMaxRespawns
	}
	now := time.Now()
	if g.now != nil {
		now = g.now()
	}
	n, err := o.Dir.RespawnsWithin(now, window)
	if err != nil {
		return &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot tell whether the hub for %q may be started again: %w", o.Name, err)}
	}
	if n >= limit {
		return &Error{Kind: KindLost, Err: fmt.Errorf("the hub for %q reached the limit of %d starts within %s after it ended while running; the relay does not start it again; see %q; to count again, remove %q", o.Name, limit, window, logPath, filepath.Join(o.Dir.Path, respawnsName))}
	}
	if err := o.Dir.RecordRespawn(now, window); err != nil {
		return &Error{Kind: KindPrecondition, Err: fmt.Errorf("cannot record the new start of the hub for %q: %w", o.Name, err)}
	}
	return nil
}

// stoppedNotVerified reports whether the hub.log at path has the mark of
// docs/design/m2-relay.md §8 (iii). It reads at most markReadLimit bytes from
// the end; when that starts within a line, the cut line is dropped. Of what
// it read, it looks at the part after the last ready line (all of it when
// there is none): the mark is there when one line of that part is the fixed
// line (fixedLine). A missing hub.log has no mark. Nothing that is read goes
// anywhere else.
func stoppedNotVerified(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	start := max(info.Size()-markReadLimit, 0)
	// One byte before start tells whether start begins a line.
	from := max(start-1, 0)
	data := make([]byte, info.Size()-from)
	n, err := f.ReadAt(data, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	data = data[:n]
	if start > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return false, nil
		}
		data = data[i+1:]
	}
	marked := false
	for line := range strings.SplitSeq(string(data), "\n") {
		switch {
		case readyLine(line):
			marked = false
		case fixedLine(line):
			marked = true
		}
	}
	return marked, nil
}

// readyLine reports whether line is the ready line of a hub: its first
// field starts with "time=", its second is exactly "level=INFO", and the
// rest starts with msg="hub is ready", followed by a space or nothing (§8).
func readyLine(line string) bool {
	first, rest, ok := strings.Cut(line, " ")
	if !ok || !strings.HasPrefix(first, "time=") {
		return false
	}
	second, rest, ok := strings.Cut(rest, " ")
	if !ok || second != "level=INFO" {
		return false
	}
	after, ok := strings.CutPrefix(rest, msgReadyField)
	return ok && (after == "" || after[0] == ' ')
}

// fixedLine reports whether line is the fixed line of the mark (iii): its
// first field starts with "time=", and the rest is exactly
// lineStoppedNotVerified, with nothing after it (§8).
func fixedLine(line string) bool {
	first, rest, ok := strings.Cut(line, " ")
	return ok && strings.HasPrefix(first, "time=") && rest == lineStoppedNotVerified
}
