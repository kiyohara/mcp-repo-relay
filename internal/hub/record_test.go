package hub

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// Tests of RunOptions.OnUpstream (docs/dev/design/m3-lifecycle/ §3.2, §5.2,
// §5.6, §11.3): when Run calls it, with what, and what its errors do. The
// records themselves (meta.json) are the cli's; here a recorder stands in.

// recordMarker is in the text of every error that the recorder returns. Run
// must never write it: the error of OnUpstream may name paths of the
// caller's records.
const recordMarker = "MARKER_OF_THE_RECORD_ERROR"

// upstreamRecorder is an OnUpstream that keeps what it got, and returns the
// error of fail (nil: none) for each.
type upstreamRecorder struct {
	mu      sync.Mutex
	records []UpstreamRecord
	fail    func(UpstreamRecord) error
}

func (r *upstreamRecorder) onUpstream(u UpstreamRecord) error {
	r.mu.Lock()
	r.records = append(r.records, u)
	r.mu.Unlock()
	if r.fail != nil {
		return r.fail(u)
	}
	return nil
}

// lastStart returns the records from the latest pending on: those of the
// latest attempt (startReady and runOnce start Run again after a taken port).
// An earlier attempt must have ended with none before the next pending: a
// pending that follows anything else would be a second start within one
// attempt, which the cut at the latest pending would hide.
func (r *upstreamRecorder) lastStart(t testing.TB) []UpstreamRecord {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	start := 0
	for i, u := range r.records {
		if u.State != upstreamPending {
			continue
		}
		if i > 0 && r.records[i-1].State != upstreamNone {
			t.Errorf("OnUpstream got %+v: a pending follows %+v, not none", r.records, r.records[i-1])
		}
		start = i
	}
	return slices.Clone(r.records[start:])
}

// errRecordFailed is what the recorder returns when it fails.
var errRecordFailed = errors.New("writing " + recordMarker + "/meta.json failed")

// failOn returns a fail function that fails the records of state.
func failOn(state string) func(UpstreamRecord) error {
	return func(u UpstreamRecord) error {
		if u.State == state {
			return errRecordFailed
		}
		return nil
	}
}

// requireRecords fails unless got is want.
func requireRecords(t testing.TB, got []UpstreamRecord, want ...UpstreamRecord) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("OnUpstream got %+v, want %+v", got, want)
	}
}

// requireNoMarker checks that neither the log nor err has the text of an
// error of OnUpstream, and that err still wraps it when wraps is set.
func (h *runEnv) requireNoMarker(err error, wraps bool) {
	h.t.Helper()
	if strings.Contains(h.logs.String(), recordMarker) || strings.Contains(h.text.String(), recordMarker) {
		h.t.Error("the log has the text of the error of OnUpstream")
	}
	if err != nil && strings.Contains(err.Error(), recordMarker) {
		h.t.Errorf("Run's error %q has the text of the error of OnUpstream", err)
	}
	if wraps && !errors.Is(err, errRecordFailed) {
		h.t.Errorf("Run's error %v does not wrap the error of OnUpstream", err)
	}
}

// An exec upstream that became ready and was stopped: pending before the
// start, running with the child's pid right after it, none after the Stop
// that confirmed its end.
func TestRecExec(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	rec := &upstreamRecorder{}
	h.opts.OnUpstream = rec.onUpstream
	r := h.startReady()
	pid := h.upstreamPID()
	requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: pid})
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	requireRecords(t, rec.lastStart(t),
		UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: pid}, UpstreamRecord{State: upstreamNone})
	requireGone(t, "the upstream", pid)
}

// A docker upstream: pending and running carry the name of the container
// (D50), running the pid of the `docker run` CLI.
func TestRecDocker(t *testing.T) {
	t.Parallel()
	d := newDockerEnv(t, presetConfig)
	rec := &upstreamRecorder{}
	d.opts.OnUpstream = rec.onUpstream
	r := d.startReady()
	_, name := d.runArgs()
	if !containerNamePattern.MatchString(name) {
		t.Fatalf("the container is named %q", name)
	}
	// The pid comes from the fake Docker, not from the record: the CLI that
	// started the one container.
	containers := d.docker.Containers()
	if len(containers) != 1 || containers[0].Name != name || containers[0].CLIPID <= 1 {
		t.Fatalf("the fake Docker runs %+v, want the one container %s with the pid of its CLI", containers, name)
	}
	pid := containers[0].CLIPID
	requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending, Container: name}, UpstreamRecord{State: upstreamRunning, PID: pid, Container: name})
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	requireRecords(t, rec.lastStart(t),
		UpstreamRecord{State: upstreamPending, Container: name},
		UpstreamRecord{State: upstreamRunning, PID: pid, Container: name},
		UpstreamRecord{State: upstreamNone})
}

// none after a failed start that does not wrap ErrLeftBehind (§5.2, 4 (a)),
// both when nothing was started and when what was started has been stopped;
// and not after one that wraps it. (The names are short: t.TempDir() holds
// them, and the socket below it must fit the limit of macOS.)
func TestRecStartFail(t *testing.T) {
	t.Parallel()
	t.Run("nothing", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, envConfig)
		rec := &upstreamRecorder{}
		h.opts.OnUpstream = rec.onUpstream
		h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
			return nil, &upstream.StartError{Stage: upstream.StageSpawn, Err: errors.New("test")}
		}
		requirePhase(t, h.runOnce(context.Background()), PhaseUpstream)
		requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamNone})
	})
	t.Run("cancel", func(t *testing.T) {
		// A cancellation that arrives while none is written does not turn
		// the failed start into a stop by the caller: still PhaseUpstream
		// (2), not nil (0).
		t.Parallel()
		h := newRunEnv(t, envConfig)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := &upstreamRecorder{fail: func(u UpstreamRecord) error {
			if u.State == upstreamNone {
				cancel()
			}
			return nil
		}}
		h.opts.OnUpstream = rec.onUpstream
		h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
			return nil, &upstream.StartError{Stage: upstream.StageSpawn, Err: errors.New("test")}
		}
		requirePhase(t, h.runOnce(ctx), PhaseUpstream)
		if ctx.Err() == nil {
			t.Fatal("ctx was not canceled: the record of none did not run")
		}
		requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamNone})
	})
	t.Run("stopped", func(t *testing.T) {
		// The fake upstream refuses to start without --listen-host: it exits
		// before it is ready, and the start has reaped it.
		t.Parallel()
		h := newRunEnv(t, `
[upstream]
kind = "exec"
command = @EXE@
args = ["fake-upstream", "http"]
ready_path = "/.well-known/oauth-protected-resource"

[inject.env]
PORT = "${port}"
`)
		rec := &upstreamRecorder{}
		h.opts.OnUpstream = rec.onUpstream
		requirePhase(t, h.runOnce(context.Background()), PhaseUpstream)
		pid := h.upstreamPID()
		requireRecords(t, rec.lastStart(t),
			UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: pid}, UpstreamRecord{State: upstreamNone})
	})
	t.Run("left", func(t *testing.T) {
		// The start reported the child and could not confirm its end: the
		// record stays running, for the next hub to carry over.
		t.Parallel()
		h := newRunEnv(t, envConfig)
		rec := &upstreamRecorder{}
		h.opts.OnUpstream = rec.onUpstream
		h.hooks.startExec = func(_ context.Context, _ upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
			if err := o.OnSpawn(upstream.SpawnInfo{PID: 4242}); err != nil {
				t.Errorf("OnSpawn returned %v", err)
			}
			return nil, errors.Join(&upstream.StartError{Stage: upstream.StageReady, Err: errors.New("test")}, errTestLeft)
		}
		h.requireLeft(h.runOnce(context.Background()))
		requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: 4242})
	})
}

// No none after a Stop that could not confirm the end (§5.2, 4 (b)).
func TestRecLeftAfterStop(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	rec := &upstreamRecorder{}
	h.opts.OnUpstream = rec.onUpstream
	h.hooks.startExec = startLeft
	r := h.startReady()
	pid := h.upstreamPID()
	r.cancel()
	h.requireLeft(r.wait(t))
	requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: pid})
}

// A failed record of pending: nothing is started, and the result is
// PhasePrecondition, also when ctx ended at the same time (§5.6).
func TestRecPending(t *testing.T) {
	t.Parallel()
	for _, cancelToo := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "cancel"}[cancelToo], func(t *testing.T) {
			t.Parallel()
			h := newRunEnv(t, envConfig)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rec := &upstreamRecorder{fail: func(u UpstreamRecord) error {
				if cancelToo {
					cancel()
				}
				return failOn(upstreamPending)(u)
			}}
			h.opts.OnUpstream = rec.onUpstream
			started := false
			h.hooks.startExec = func(context.Context, upstream.ExecSpec, upstream.Options) (upstream.Upstream, error) {
				started = true
				return nil, errors.New("must not be called")
			}
			err := h.runOnce(ctx)
			requirePhase(t, err, PhasePrecondition)
			if started {
				t.Error("the upstream was started after the record of pending failed")
			}
			requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending})
			h.requireNoMarker(err, true)
			requireNoSocket(t, h.opts.SocketPath)
		})
	}
}

// A failed record of running (upstream.StageRecord), with ctx ended at the
// same time: the start's cleanup confirmed the end, so PhaseUpstream (exit
// code 2), not nil (§5.6); with a cleanup that could not, PhaseCleanup (4).
func TestRecRunningCancel(t *testing.T) {
	t.Parallel()
	t.Run("clean", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, quietEnvConfig)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := &upstreamRecorder{fail: func(u UpstreamRecord) error {
			if u.State != upstreamRunning {
				return nil
			}
			cancel()
			return errRecordFailed
		}}
		h.opts.OnUpstream = rec.onUpstream
		err := h.runOnce(ctx)
		if ctx.Err() == nil {
			t.Fatal("the test did not cancel ctx")
		}
		requirePhase(t, err, PhaseUpstream)
		var startErr *upstream.StartError
		if !errors.As(err, &startErr) || startErr.Stage != upstream.StageRecord {
			t.Errorf("%v: want a start that failed in StageRecord", err)
		}
		h.requireNoMarker(err, true)
		pid := h.upstreamPID()
		requireGone(t, "the upstream", pid)
		// The start stopped the child and confirmed it: none.
		requireRecords(t, rec.lastStart(t),
			UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: pid}, UpstreamRecord{State: upstreamNone})
	})
	t.Run("left", func(t *testing.T) {
		t.Parallel()
		h := newRunEnv(t, envConfig)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := &upstreamRecorder{fail: func(u UpstreamRecord) error {
			if u.State != upstreamRunning {
				return nil
			}
			cancel()
			return errRecordFailed
		}}
		h.opts.OnUpstream = rec.onUpstream
		// As the upstream package returns it when the stop after the error
		// of OnSpawn could not confirm the end.
		h.hooks.startExec = func(_ context.Context, _ upstream.ExecSpec, o upstream.Options) (upstream.Upstream, error) {
			spawnErr := o.OnSpawn(upstream.SpawnInfo{PID: 4242})
			if spawnErr == nil {
				t.Error("OnSpawn returned nil, want the error of the record")
			}
			return nil, errors.Join(&upstream.StartError{Stage: upstream.StageRecord, Err: spawnErr}, errTestLeft)
		}
		err := h.runOnce(ctx)
		h.requireLeft(err)
		h.requireNoMarker(err, true)
		requireRecords(t, rec.lastStart(t), UpstreamRecord{State: upstreamPending}, UpstreamRecord{State: upstreamRunning, PID: 4242})
	})
}

// A failed record of none: a warning without the text, and the result as
// without it (§5.6).
func TestRecNoneFails(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	rec := &upstreamRecorder{fail: failOn(upstreamNone)}
	h.opts.OnUpstream = rec.onUpstream
	r := h.startReady()
	r.cancel()
	err := r.wait(t)
	if err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	record, ok := h.record(msgUpstreamNotRecorded)
	if !ok || record["level"] != "WARN" {
		t.Errorf("the log has no warning %q: %v", msgUpstreamNotRecorded, record)
	}
	h.requireNoMarker(err, false)
	got := rec.lastStart(t)
	if len(got) != 3 || got[2].State != upstreamNone {
		t.Errorf("OnUpstream got %+v, want pending, running and none", got)
	}
}

// Without OnUpstream, Run starts as before (the hub in the foreground, and
// one that a relay started without --state-dir).
func TestRecWithout(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	r := h.startReady()
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatalf("Run returned %v, want nil", err)
	}
	if _, ok := h.record(msgUpstreamNotRecorded); ok {
		t.Error("a Run without OnUpstream warned about the record")
	}
}
