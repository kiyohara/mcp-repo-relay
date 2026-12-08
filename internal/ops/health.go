package ops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

const (
	// healthTimeout bounds one health request, and maxHealthBody what is
	// read of its answer: the limits of the relay (internal/relay's
	// healthTimeout and maxHealthBody; docs/design/m2-relay.md §5.4), which
	// §7.1 asks for.
	healthTimeout = time.Second
	maxHealthBody = 4 << 10
)

// healthKind is what one look at the health of a state directory's socket
// gave.
type healthKind int

const (
	// healthNone: no answer. Nobody is there (no socket path yet, no socket,
	// a refused connection), or something did not answer in time, or the
	// answer was cut.
	healthNone healthKind = iota
	// healthOK: 200 and status "ok".
	healthOK
	// healthStopping: 503 and status "stopping" (the hub stops).
	healthStopping
	// healthExited: 503 and status "upstream_exited" (the upstream ended, and
	// the hub ends; not because of this command).
	healthExited
	// healthUnverified: an answer that does not pass the checks of §7.1
	// (another status code or status, a body that does not decode, another
	// key, a pid below 2, an unknown upstream kind). Nothing of it is used.
	healthUnverified
	// healthNoSocket: the socket of the state directory cannot be told
	// (BoundSocketPath failed); nothing was sent.
	healthNoSocket
)

// healthResult is one look at the health of a state directory (§7.1). Only
// the fields of an answer that passed the checks are set.
type healthResult struct {
	kind healthKind
	// pid is the pid of the hub (2 or more) and upstreamKind "exec" or
	// "docker"; set for healthOK, healthStopping and healthExited.
	pid          int
	upstreamKind string
	// name is the server name of the answer, when it is one
	// (state.ValidName); "" otherwise.
	name string
	// activity: hasActivity is false for an older hub (no "activity").
	// lastRequest is zero when no request came (""); lastBad is set when the
	// value is not a time in RFC 3339 (it is then not shown).
	hasActivity bool
	lastRequest time.Time
	lastBad     bool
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

// getHealth asks the health of the hub on the unix socket at path, with the
// limits of the relay: one request of at most healthTimeout, no redirect
// followed, at most maxHealthBody of the answer read (§7.1). The answer is
// used only when its status code and status agree (200 "ok", 503 "stopping"
// or "upstream_exited"), it decodes, and its key is key, its pid 2 or more and
// its upstream kind exec or docker.
func getHealth(ctx context.Context, path, key string) healthResult {
	// nobody is set when the dial finds nobody there. The dial runs in a
	// goroutine of the transport that can outlive Do.
	var nobody atomic.Bool
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			c, err := d.DialContext(ctx, "unix", path)
			if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
				nobody.Store(true)
			}
			return c, err
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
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
		// No socket, a refused connection, no answer in time: no answer.
		return healthResult{kind: healthNone}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHealthBody+1))
	if err != nil {
		// The answer was cut, or did not come whole in time.
		return healthResult{kind: healthNone}
	}
	if len(body) > maxHealthBody {
		return healthResult{kind: healthUnverified}
	}
	var h hub.Health
	if err := json.Unmarshal(body, &h); err != nil {
		return healthResult{kind: healthUnverified}
	}
	r := healthResult{kind: healthUnverified}
	switch {
	case resp.StatusCode == http.StatusOK && h.Status == hub.HealthOK:
		r.kind = healthOK
	case resp.StatusCode == http.StatusServiceUnavailable && h.Status == hub.HealthStopping:
		r.kind = healthStopping
	case resp.StatusCode == http.StatusServiceUnavailable && h.Status == hub.HealthUpstreamExited:
		r.kind = healthExited
	default:
		return r
	}
	if h.Key != key || h.PID < minPID || (h.Upstream.Kind != "exec" && h.Upstream.Kind != "docker") {
		return healthResult{kind: healthUnverified}
	}
	r.pid = h.PID
	r.upstreamKind = h.Upstream.Kind
	if state.ValidName(h.Name) {
		r.name = h.Name
	}
	if a := h.Activity; a != nil {
		r.hasActivity = true
		if a.LastRequest != "" {
			t, err := time.Parse(time.RFC3339, a.LastRequest)
			if err != nil {
				r.lastBad = true
			} else {
				r.lastRequest = t
			}
		}
	}
	return r
}

// minPID is the smallest pid that a record or a health answer may hold: 0 is
// no process, 1 is init (as in internal/state).
const minPID = 2
