package harness

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// fakeProc is a started relay of the tests.
type fakeProc struct {
	init  func() error
	ends  bool
	stops atomic.Int32
}

func (p *fakeProc) initialize(context.Context) error { return p.init() }

func (p *fakeProc) stop() bool { p.stops.Add(1); return p.ends }

func (p *fakeProc) start() (*fakeProc, error) { return p, nil }

// TestLaunchRelayFailedInitialize: a relay whose initialize fails is on the
// list from before it: the cleanup ends it, and when its end is not seen, the
// cleanup is not confirmed, which keeps the temporary folders (M2 of the
// second review).
func TestLaunchRelayFailedInitialize(t *testing.T) {
	var s startedRelays
	listed := 0
	stuck := &fakeProc{init: func() error { listed = len(s.list); return errRelayClosed }}
	if p, err := launchRelay(context.Background(), &s, stuck.start); !errors.Is(err, errRelayClosed) || p != nil {
		t.Fatalf("launchRelay = %v, %v; want the error of initialize", p, err)
	}
	if listed != 1 {
		t.Error("the relay was not on the list during its initialize")
	}
	ok := &fakeProc{init: func() error { return nil }, ends: true}
	if p, err := launchRelay(context.Background(), &s, ok.start); err != nil || p != ok {
		t.Fatalf("launchRelay = %v, %v; want the relay", p, err)
	}
	checks := cleanChecks
	checks.RelaysEnded = s.endAll()
	if stuck.stops.Load() != 1 || ok.stops.Load() != 1 {
		t.Errorf("stops: %d and %d, want every relay ended once", stuck.stops.Load(), ok.stops.Load())
	}
	if checks.RelaysEnded || checks.Confirmed() {
		t.Error("a relay whose end was not seen is reported as ended")
	}

	stuck.ends = true
	if !s.endAll() {
		t.Error("endAll = false with every end seen")
	}
}

// TestLaunchRelayPanic: a panic in the start of relay B or C, which start at
// once, leaves both on the list of the cleanup.
func TestLaunchRelayPanic(t *testing.T) {
	var s startedRelays
	b := &fakeProc{init: func() error { panic("initialize") }, ends: true}
	c := &fakeProc{init: func() error { return nil }, ends: true}
	got := func() (p any) {
		defer func() { p = recover() }()
		both(func() { _, _ = launchRelay(context.Background(), &s, b.start) },
			func() { _, _ = launchRelay(context.Background(), &s, c.start) })
		return nil
	}()
	if got != "initialize" {
		t.Fatalf("panic = %v, want the one of initialize", got)
	}
	if !s.endAll() || b.stops.Load() != 1 || c.stops.Load() != 1 {
		t.Errorf("stops: %d and %d, want both relays ended", b.stops.Load(), c.stops.Load())
	}
}

// TestLaunchRelayNotStarted: a relay whose process did not start is not on
// the list.
func TestLaunchRelayNotStarted(t *testing.T) {
	var s startedRelays
	other := errors.New("no process")
	if _, err := launchRelay(context.Background(), &s, func() (*fakeProc, error) { return nil, other }); !errors.Is(err, other) {
		t.Fatalf("launchRelay = %v, want the error of the start", err)
	}
	if len(s.list) != 0 || !s.endAll() {
		t.Error("a relay that did not start is on the list")
	}
}
