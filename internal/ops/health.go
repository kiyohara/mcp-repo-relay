package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

const (
	// healthTimeout bounds one health request, and maxHealthBody what is
	// read of its answer: the limits of the relay (internal/relay's
	// healthTimeout and maxHealthBody; docs/dev/design/m2-relay/ §5.4), which
	// §7.1 asks for.
	healthTimeout = time.Second
	maxHealthBody = 4 << 10
)

// healthKind is what one look at the health of a state directory's socket
// gave.
type healthKind int

const (
	// healthNone: no answer. Not a byte of an answer came back before the
	// time was up: nobody is there (no socket path yet, no socket, a refused
	// connection), or something took the connection and closed it, or stayed
	// silent. A hub that starts or stops looks so (ps: busy).
	healthNone healthKind = iota
	// healthOK: 200 and status "ok".
	healthOK
	// healthStopping: 503 and status "stopping" (the hub stops).
	healthStopping
	// healthExited: 503 and status "upstream_exited" (the upstream ended, and
	// the hub ends; not because of this command).
	healthExited
	// healthUnverified: an answer that cannot be used. Something answered (a
	// byte of an answer came), but the HTTP answer is broken or cut, or it
	// does not pass the checks of §7.1: another status code or status, a
	// body that is not of the form (status, pid, key and upstream.kind, each
	// of its type), another key, a pid out of the range of a process, an
	// unknown upstream kind, or an activity that is there but not of its
	// form. Nothing of it is used (ps: unknown).
	healthUnverified
	// healthNoSocket: the socket of the state directory cannot be told
	// (BoundSocketPath failed); nothing was sent.
	healthNoSocket
)

// healthResult is one look at the health of a state directory (§7.1). Only
// the fields of an answer that passed the checks are set.
type healthResult struct {
	kind healthKind
	// pid is the pid of the hub (minPID to maxPID) and upstreamKind "exec" or
	// "docker"; set for healthOK, healthStopping and healthExited. The name
	// of the answer is never kept: a hub chose it (ps shows the name of the
	// record).
	pid          int
	upstreamKind string
	// hasActivity is false for an older hub (M2: no "activity").
	// hadRequest is false when no request came (""); lastRequest is the time
	// of the last one when it is true, whatever the time (also the zero
	// time, which a hub can send).
	hasActivity bool
	hadRequest  bool
	lastRequest time.Time
	// socketErr is the error of BoundSocketPath, for healthNoSocket. Show
	// its class only.
	socketErr error
}

// answered reports whether the result is an answer of a hub of the key that
// passed the checks.
func (h healthResult) answered() bool {
	return h.kind == healthOK || h.kind == healthStopping || h.kind == healthExited
}

// lookHealth looks once at the health of the hub of d, on the socket that d
// gives (BoundSocketPath, §7.1): only that socket, and nothing is sent when
// it cannot be told.
func lookHealth(ctx context.Context, d *state.Dir) healthResult {
	path, ok, err := d.BoundSocketPath(hub.SocketPathLimit())
	switch {
	case err != nil:
		return healthResult{kind: healthNoSocket, socketErr: err}
	case !ok:
		return healthResult{kind: healthNone}
	}
	return getHealth(ctx, path, d.Key)
}

// healthAnswer is the form of a health answer that §7.1 checks: each field
// a pointer (or the raw bytes), so that a field that is missing, null or of
// another type is told apart from a zero value. Other fields are ignored.
type healthAnswer struct {
	Status   *string `json:"status"`
	PID      *int64  `json:"pid"`
	Key      *string `json:"key"`
	Upstream *struct {
		Kind *string `json:"kind"`
	} `json:"upstream"`
	// Activity is nil when the field is missing (an older hub); "null" and
	// anything that is not of the form of healthActivity are refused.
	Activity json.RawMessage `json:"activity"`
}

// healthActivity is the form of "activity" (internal/hub's HealthActivity):
// both fields are needed.
type healthActivity struct {
	LastRequest *string `json:"last_request"`
	InFlight    *int64  `json:"in_flight"`
}

// getHealth asks the health of the hub on the unix socket at path, with the
// limits of the relay: one request of at most healthTimeout, no redirect
// followed, at most maxHealthBody of the answer read (§7.1). An attempt that
// got not a byte of an answer is healthNone; one that got bytes but no
// usable answer is healthUnverified (checkHealth tells the rest).
func getHealth(ctx context.Context, path, key string) healthResult {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	// answering is set when the first byte of an answer came: it parts an
	// answer that cannot be used from no answer. The transport sets it from
	// its own goroutine.
	var answering atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotFirstResponseByte: func() { answering.Store(true) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://hub"+hub.HealthPath, http.NoBody)
	if err != nil {
		return healthResult{kind: healthNone}
	}
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		if answering.Load() {
			// A broken or cut HTTP answer.
			return healthResult{kind: healthUnverified}
		}
		return healthResult{kind: healthNone}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBody+1))
	if err != nil || len(body) > maxHealthBody {
		// Cut, not whole in time, or too long.
		return healthResult{kind: healthUnverified}
	}
	return checkHealth(resp.StatusCode, body, key)
}

// checkHealth checks an answer with status code code and body for key
// (§7.1). It is used only when the code and the status agree (200 "ok", 503
// "stopping" or "upstream_exited") and it has the form of healthAnswer, with
// key, a pid of a process (minPID to maxPID) and an upstream kind exec or
// docker, and, when it has an activity, one whose last_request is "" or a
// time in RFC 3339 and whose in_flight is 0 or more. An older hub (M2) has
// no activity, and passes. Fields that are not checked are ignored; a field
// that JSON gives twice is not refused.
func checkHealth(code int, body []byte, key string) healthResult {
	unverified := healthResult{kind: healthUnverified}
	var a healthAnswer
	if err := json.Unmarshal(body, &a); err != nil {
		return unverified
	}
	if a.Status == nil || a.PID == nil || a.Key == nil || a.Upstream == nil || a.Upstream.Kind == nil {
		return unverified
	}
	r := healthResult{}
	switch {
	case code == http.StatusOK && *a.Status == hub.HealthOK:
		r.kind = healthOK
	case code == http.StatusServiceUnavailable && *a.Status == hub.HealthStopping:
		r.kind = healthStopping
	case code == http.StatusServiceUnavailable && *a.Status == hub.HealthUpstreamExited:
		r.kind = healthExited
	default:
		return unverified
	}
	if *a.Key != key || !validPID(*a.PID) || (*a.Upstream.Kind != "exec" && *a.Upstream.Kind != "docker") {
		return unverified
	}
	r.pid = int(*a.PID)
	r.upstreamKind = *a.Upstream.Kind
	if a.Activity != nil {
		var act healthActivity
		if bytes.Equal(bytes.TrimSpace(a.Activity), []byte("null")) || json.Unmarshal(a.Activity, &act) != nil {
			return unverified
		}
		if act.LastRequest == nil || act.InFlight == nil || *act.InFlight < 0 {
			return unverified
		}
		if *act.LastRequest != "" {
			t, err := time.Parse(time.RFC3339, *act.LastRequest)
			if err != nil {
				return unverified
			}
			r.hadRequest, r.lastRequest = true, t
		}
		r.hasActivity = true
	}
	return r
}
