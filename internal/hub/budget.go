package hub

import (
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// The time budgets of a hub, for the relay that starts it and waits for it
// (docs/dev/design/m2-relay/ §3.4, §5.5). Every part comes from the constant
// that bounds that step in its own package; nothing is copied.

// StartBudget is the longest time from the start of a hub with cfg until it
// is ready, or has failed and begins to return (spec §6.2):
//
//   - docker: the check of the image (upstream.DockerCommandTimeout, 10s)
//   - exec: the owner check of the upstream's port, its self-test and the
//     check at ready (upstream.OwnerCheckBudget, 1s; an estimate, not a
//     limit)
//   - the resolution of the secrets (90s, the default of
//     RunOptions.SecretTimeout; the relay does not set it)
//   - stopping op when that runs out and returning: 2 ×
//     secret.DefaultKillGrace (2s, from SIGTERM to SIGKILL) +
//     secret.PipeGrace (1s), 5s
//   - cfg.Upstream.ReadyTimeout, once: a failed owner check at the start is
//     not retried inside the hub (docs/dev/design/m2-owner-check/, decision 1
//     = (a))
//
// With the default ready_timeout (30s) that is 135s for docker and 126s for
// exec. It does not include the start of the hub's process, the reading of
// the definition and the listen on the socket: the relay adds its own margin
// for those. cfg must not be nil.
func StartBudget(cfg *config.Config) time.Duration {
	budget := defaultSecretTimeout + 2*secret.DefaultKillGrace + secret.PipeGrace + cfg.Upstream.ReadyTimeout
	if cfg.Upstream.Kind == config.KindDocker {
		return budget + upstream.DockerCommandTimeout
	}
	return budget + upstream.OwnerCheckBudget
}

// StopBudget is the longest time from the moment a hub with an upstream of
// kind begins to stop until it has ended (spec §10 D37): the drain of the
// requests in flight (5s, and 1s more for the handlers that it canceled),
// the stop of the upstream (upstream.DefaultStopGrace +
// upstream.CleanupMargin for exec, + upstream.DockerCleanupMargin for
// docker), the shutdown of the connections (2s) and the return of Serve
// (5s). That is 28s for exec and 48s for docker. Any kind but docker is
// counted as exec.
func StopBudget(kind config.Kind) time.Duration {
	stop := stopTimeoutExec
	if kind == config.KindDocker {
		stop = stopTimeoutDocker
	}
	return drainTimeout + drainGrace + stop + shutdownTimeout + serveReturnTimeout
}
