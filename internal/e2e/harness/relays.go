package harness

import (
	"context"
	"sync"
)

// This file keeps the relays that the harness started, without the
// processes: a relay is on the list from the moment that its process runs,
// before its initialize, until the cleanup has seen its end. The file with
// the e2e tag starts them.

// startedRelay is a relay whose process runs.
type startedRelay interface {
	// initialize sends initialize and waits for its answer.
	initialize(ctx context.Context) error
	// stop ends the relay, and reports whether its end was seen.
	stop() bool
}

// startedRelays are the relays that the harness started. It is safe for
// concurrent use: relays B and C start at once.
type startedRelays struct {
	mu   sync.Mutex
	list []startedRelay
}

// launchRelay starts a relay with start, puts it on the list, and only then
// sends its initialize: whatever happens to the initialize (an error, a
// panic of this goroutine or of the one of another relay), the cleanup knows
// the process. A relay whose initialize failed is not ended here: the
// cleanup ends it with the others. start returns an error only when no
// process runs.
func launchRelay[R startedRelay](ctx context.Context, s *startedRelays, start func() (R, error)) (R, error) {
	var none R
	p, err := start()
	if err != nil {
		return none, err
	}
	s.mu.Lock()
	s.list = append(s.list, p)
	s.mu.Unlock()
	if err := p.initialize(ctx); err != nil {
		return none, err
	}
	return p, nil
}

// endAll ends every relay of the list, one after the other, and reports
// whether the end of each was seen (CleanupChecks.RelaysEnded). A relay whose
// end was not seen keeps the temporary folders of the run.
func (s *startedRelays) endAll() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ended := true
	for _, p := range s.list {
		if !p.stop() {
			ended = false
		}
	}
	return ended
}
