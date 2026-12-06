package hub

import (
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/secret"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// Tests of the time budgets for the relay (docs/design/m2-relay.md §3.4,
// §12.3 "hub"): the value computed from the constants of each step, and the
// value that README §6.2 and D37 name.

// budgetConfig parses a minimal definition of kind, with ready_timeout when
// it is not empty (the default of 30s otherwise).
func budgetConfig(t *testing.T, kind config.Kind, readyTimeout string) *config.Config {
	t.Helper()
	text := "[upstream]\nkind = \"exec\"\ncommand = \"srv\"\nargs = [\"--port\", \"${port}\"]\n"
	if kind == config.KindDocker {
		text = "[upstream]\nkind = \"docker\"\nimage = \"example.test/srv:1\"\nport = 8082\n"
	}
	if readyTimeout != "" {
		text += "ready_timeout = \"" + readyTimeout + "\"\n"
	}
	cfg, err := config.Parse([]byte(text), "srv.toml")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestStartBudget(t *testing.T) {
	// Stopping op after the secrets ran out: 2 × the kill grace + the
	// grace of its pipes (README §6.2).
	opStop := 2*secret.DefaultKillGrace + secret.PipeGrace
	tests := []struct {
		name  string
		kind  config.Kind
		ready string
		want  time.Duration // from the constants
		value time.Duration // the number that the design names
	}{
		{
			name:  "docker",
			kind:  config.KindDocker,
			want:  upstream.DockerCommandTimeout + defaultSecretTimeout + opStop + 30*time.Second,
			value: 135 * time.Second,
		},
		{
			// The owner check is added, the image check is not; ready_timeout
			// once (docs/design/m2-owner-check.md, decision 1 = (a)).
			name:  "exec",
			kind:  config.KindExec,
			want:  upstream.OwnerCheckBudget + defaultSecretTimeout + opStop + 30*time.Second,
			value: 126 * time.Second,
		},
		{
			name:  "docker ready_timeout",
			kind:  config.KindDocker,
			ready: "2m",
			want:  upstream.DockerCommandTimeout + defaultSecretTimeout + opStop + 2*time.Minute,
			value: 225 * time.Second,
		},
		{
			name:  "exec ready_timeout",
			kind:  config.KindExec,
			ready: "5s",
			want:  upstream.OwnerCheckBudget + defaultSecretTimeout + opStop + 5*time.Second,
			value: 101 * time.Second,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StartBudget(budgetConfig(t, tt.kind, tt.ready))
			if got != tt.want {
				t.Errorf("StartBudget = %v, want %v (from the constants)", got, tt.want)
			}
			if got != tt.value {
				t.Errorf("StartBudget = %v, want %v", got, tt.value)
			}
		})
	}
}

func TestStopBudget(t *testing.T) {
	// The drain with its grace, the stop of the upstream, the shutdown and
	// the return of Serve (run.go).
	rest := drainTimeout + drainGrace + shutdownTimeout + serveReturnTimeout
	tests := []struct {
		kind  config.Kind
		want  time.Duration
		value time.Duration
	}{
		{config.KindExec, rest + upstream.DefaultStopGrace + upstream.CleanupMargin, 28 * time.Second},
		{config.KindDocker, rest + upstream.DefaultStopGrace + upstream.DockerCleanupMargin, 48 * time.Second},
	}
	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			got := StopBudget(tt.kind)
			if got != tt.want {
				t.Errorf("StopBudget(%s) = %v, want %v (from the constants)", tt.kind, got, tt.want)
			}
			if got != tt.value {
				t.Errorf("StopBudget(%s) = %v, want %v", tt.kind, got, tt.value)
			}
		})
	}
	// Run waits for the stop of the upstream as long as StopBudget counts.
	if stopTimeoutExec != upstream.DefaultStopGrace+upstream.CleanupMargin ||
		stopTimeoutDocker != upstream.DefaultStopGrace+upstream.DockerCleanupMargin {
		t.Errorf("stop timeouts %v and %v do not follow the upstream's bounds", stopTimeoutExec, stopTimeoutDocker)
	}
}
