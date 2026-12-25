package hub

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
)

// Tests of what Run takes from the relay (docs/dev/design/m2-relay/ §3.4,
// §12.3 "hub"): the definition as content (RunOptions.ConfigData) and the
// key (RunOptions.Key).

// relayKey is a key of the form that state.Key gives.
const relayKey = "0123456789abcdef"

// TestRunConfigData: with ConfigData, Run parses it and does not read
// ConfigPath, which is gone here; ConfigPath still gives the name. The key
// is in the health and in the ready record.
func TestRunConfigData(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	h.withoutOp()
	data, err := os.ReadFile(h.opts.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(h.opts.ConfigPath); err != nil {
		t.Fatal(err)
	}
	h.opts.ConfigData = data
	h.opts.Key = relayKey
	r := h.startReady()

	var health Health
	if status := getJSON(t, unixClient(t, h.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK {
		t.Errorf("health: status %d", status)
	}
	if health.Key != relayKey || health.Name != "srv" || health.Status != HealthOK {
		t.Errorf("health is %+v, want key %q, name srv, status ok", health, relayKey)
	}
	if record, ok := h.record(msgReady); !ok || record["key"] != relayKey || record["name"] != "srv" {
		t.Errorf("ready record %v, want the key %q and the name srv", record, relayKey)
	}

	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
}

// TestRunWithoutKey: without a key (a hub in the foreground, as in M1), the
// health has no "key" and the ready record no key attribute.
func TestRunWithoutKey(t *testing.T) {
	t.Parallel()
	h := newRunEnv(t, quietEnvConfig)
	h.withoutOp()
	r := h.startReady()

	var fields map[string]any
	if status := getJSON(t, unixClient(t, h.opts.SocketPath, nil), HealthPath, &fields); status != http.StatusOK {
		t.Errorf("health: status %d", status)
	}
	if _, ok := fields["key"]; ok {
		t.Errorf("health %v has a key", fields)
	}
	if record, ok := h.record(msgReady); !ok {
		t.Error("no ready record")
	} else if _, has := record["key"]; has {
		t.Errorf("ready record %v has a key", record)
	}

	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
}

// TestRunDataBad: ConfigData is what is checked, even when the file of
// ConfigPath is a valid definition; errors name ConfigPath, never the
// content. An empty ConfigData is an empty definition, not "read the file".
// (A short name: the socket path holds it, at most 103 bytes on macOS.)
func TestRunDataBad(t *testing.T) {
	t.Parallel()
	const marker = "MARKER_OF_THE_DATA"
	for name, data := range map[string][]byte{
		"bad":    []byte("[upstream]\nkind = \"exec\"\nbogus = \"" + marker + "\"\n"),
		"syntax": []byte("[upstream\n" + marker + "\n"),
		"empty":  {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newRunEnv(t, quietEnvConfig)
			h.withoutOp()
			h.opts.ConfigData = data
			err := h.runOnce(context.Background())
			requirePhase(t, err, PhaseConfig)
			var ce *config.Error
			if !errors.As(err, &ce) || ce.Source != h.opts.ConfigPath {
				t.Errorf("%v: want a *config.Error with the source %s", err, h.opts.ConfigPath)
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("%v repeats the content", err)
			}
		})
	}
}

// TestDockerKey: the key goes into the label mcp-repo-relay.key of the
// container (and the health); without one, there is no such label
// (TestDockerFlow).
func TestDockerKey(t *testing.T) {
	t.Parallel()
	d := newDockerEnv(t, presetConfig)
	d.opts.Key = relayKey
	r := d.startReady()

	args, name := d.runArgs()
	labels := []string{"--label", "mcp-repo-relay.key=" + relayKey, "--label", "mcp-repo-relay.server=srv"}
	if i := slices.Index(args, "--label"); i < 0 || !slices.Equal(args[i:min(i+len(labels), len(args))], labels) {
		t.Errorf("docker run %q, want the labels %q", args, labels)
	}
	var health Health
	if status := getJSON(t, unixClient(t, d.opts.SocketPath, nil), HealthPath, &health); status != http.StatusOK || health.Key != relayKey {
		t.Errorf("health: status %d, key %q; want 200 and %q", status, health.Key, relayKey)
	}

	r.cancel()
	if err := r.wait(t); err != nil {
		t.Errorf("Run returned %v after the cancellation, want nil", err)
	}
	d.requireRemovedLast(name)
}
