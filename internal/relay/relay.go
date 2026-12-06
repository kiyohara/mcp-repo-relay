package relay

import (
	"context"
	"fmt"
	"io"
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
// KindLost when the hub or the session was lost while running. A hub that
// was lost is not started again: the relay ends with KindLost (Q5b adds the
// respawn of §8). Run never stops the hub, which other relays share.
//
// Wrong Options (no Dir or Config, a StartBudget or StopBudget that is not
// positive) give a KindPrecondition *Error at once, before anything is read
// or started (§3.2). o.Stderr is written through one locked writer, shared by
// the start and the bridge; nil discards the diagnostics.
func Run(ctx context.Context, o Options) error {
	if err := checkOptions(o); err != nil {
		return err
	}
	stderr := o.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	o.Stderr = &lockedWriter{w: stderr}
	s := &starter{o: o, allowStart: refuseRespawn(o.Name)}
	p := newProxy(o, func(ctx context.Context, respawn, _ bool) (string, error) {
		return s.start(ctx, respawn)
	})
	return p.run(ctx)
}

// refuseRespawn returns the allowStart of the starter until Q5b: the first
// start is allowed, and a start after the relay lost the hub it was connected
// to is refused with KindLost (docs/design/m2-relay.md §13.3, Q5a). A hub
// that another relay has started again in the meantime is still used: the
// starter finds it before it asks.
func refuseRespawn(name string) func(respawn bool) *Error {
	return func(respawn bool) *Error {
		if !respawn {
			return nil
		}
		return &Error{Kind: KindLost, Err: fmt.Errorf("the hub for %q ended while the relay was using it, and the relay does not start it again; restart the server in the host", name)}
	}
}
