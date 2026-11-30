package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// readFixture reads a file below testdata (the tests run in the package folder).
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return data
}

// parseFixture parses a fixture that must be valid.
func parseFixture(t *testing.T, name string) *Config {
	t.Helper()
	cfg, err := Parse(readFixture(t, name), name)
	if err != nil {
		t.Fatalf("Parse(%s) failed:\n%v", name, err)
	}
	return cfg
}

// templates returns the written form of each template.
func templates(ts []Template) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.String())
	}
	return out
}

// pairs returns "Name=Value" (as written) for each pair.
func pairs(ps []Pair) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name+"="+p.Value.String())
	}
	return out
}

func TestParseGitHubPreset(t *testing.T) {
	cfg := parseFixture(t, "valid/docker-github.toml")

	want := Upstream{
		Kind:         KindDocker,
		Image:        "ghcr.io/github/github-mcp-server@sha256:f8ee4dedc7d5c8cb32854ab91cc92a31c55a8a5510708cf8742e9f9427588ca6",
		Args:         cfg.Upstream.Args,
		Port:         8082,
		Path:         "/mcp",
		ReadyPath:    "/.well-known/oauth-protected-resource",
		ReadyTimeout: 30 * time.Second,
	}
	if !reflect.DeepEqual(cfg.Upstream, want) {
		t.Errorf("Upstream = %+v, want %+v", cfg.Upstream, want)
	}
	if got, want := templates(cfg.Upstream.Args), []string{"http"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Args = %q, want %q", got, want)
	}
	if got, want := cfg.Secrets, map[string]string{"GITHUB_TOKEN": "op://Vault/Item/token"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Secrets = %v, want %v", got, want)
	}
	if len(cfg.Headers) != 2 || cfg.Headers[0].Name != "Authorization" || cfg.Headers[1].Name != "X-MCP-Tools" {
		t.Fatalf("Headers = %q, want Authorization and X-MCP-Tools (as written)", pairs(cfg.Headers))
	}
	if got, want := cfg.Headers[0].Value.String(), "Bearer ${secrets.GITHUB_TOKEN}"; got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
	if got, want := cfg.Headers[0].Value.Refs(), []Ref{{Namespace: NamespaceSecrets, Name: "GITHUB_TOKEN"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Authorization refs = %v, want %v", got, want)
	}
	if !strings.HasPrefix(cfg.Headers[1].Value.String(), "list_pull_requests,") {
		t.Errorf("X-MCP-Tools = %q, want the allowlist", cfg.Headers[1].Value)
	}
	if cfg.Env != nil {
		t.Errorf("Env = %q, want nil", pairs(cfg.Env))
	}
	if got, want := cfg.Lifecycle.IdleTimeout, 30*time.Minute; got != want {
		t.Errorf("IdleTimeout = %v, want the default %v", got, want)
	}
}

func TestParseExecExample(t *testing.T) {
	cfg := parseFixture(t, "valid/exec.toml")

	want := Upstream{
		Kind:         KindExec,
		Command:      "github-mcp-server",
		Args:         cfg.Upstream.Args,
		Path:         "/mcp",
		ReadyTimeout: 30 * time.Second,
	}
	if !reflect.DeepEqual(cfg.Upstream, want) {
		t.Errorf("Upstream = %+v, want %+v", cfg.Upstream, want)
	}
	wantArgs := []string{"http", "--listen-host", "127.0.0.1", "--port", "${port}"}
	if got := templates(cfg.Upstream.Args); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("Args = %q, want %q", got, wantArgs)
	}
	if got, want := cfg.Upstream.Args[4].Refs(), []Ref{RefPort}; !reflect.DeepEqual(got, want) {
		t.Errorf("refs of the last argument = %v, want %v", got, want)
	}
	if cfg.Secrets == nil || len(cfg.Secrets) != 0 {
		t.Errorf("Secrets = %v, want an empty map that is not nil", cfg.Secrets)
	}
	if cfg.Headers != nil || cfg.Env != nil {
		t.Errorf("Headers = %q, Env = %q, want nil", pairs(cfg.Headers), pairs(cfg.Env))
	}
}

func TestParseDefaults(t *testing.T) {
	cfg := parseFixture(t, "valid/docker-minimal.toml")

	want := &Config{
		Upstream: Upstream{
			Kind:         KindDocker,
			Image:        "example.test/server:1",
			Port:         1,
			Path:         "/mcp",
			ReadyTimeout: 30 * time.Second,
		},
		Secrets:   map[string]string{},
		Lifecycle: Lifecycle{IdleTimeout: 30 * time.Minute},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("Config = %+v, want %+v", cfg, want)
	}
}

// An exec upstream may take ${port} from [inject.env] alone, and the names
// that are refused for docker are ordinary names there.
func TestParseExecPortFromEnv(t *testing.T) {
	cfg := parseFixture(t, "valid/exec-env-port.toml")

	if got, want := cfg.Upstream.Command, "/opt/server/bin/server"; got != want {
		t.Errorf("Command = %q, want %q", got, want)
	}
	if got, want := cfg.Upstream.ReadyTimeout, time.Second; got != want {
		t.Errorf("ReadyTimeout = %v, want %v (the lower bound)", got, want)
	}
	if cfg.Upstream.Args != nil {
		t.Errorf("Args = %q, want nil", templates(cfg.Upstream.Args))
	}
	wantEnv := []string{
		"DOCKER_HOST=unix:///nonexistent.sock",
		"HOME=/nonexistent",
		"LISTEN=127.0.0.1:${port}",
		"PATH=/usr/bin:/bin",
	}
	if got := pairs(cfg.Env); !reflect.DeepEqual(got, wantEnv) {
		t.Errorf("Env = %q, want %q", got, wantEnv)
	}
	if got, want := cfg.Lifecycle.IdleTimeout, 30*time.Minute; got != want {
		t.Errorf("IdleTimeout = %v, want the default %v", got, want)
	}
}

func TestParseFull(t *testing.T) {
	cfg := parseFixture(t, "valid/full.toml")

	want := Upstream{
		Kind:         KindDocker,
		Image:        "example.test/server@sha256:0000",
		Args:         cfg.Upstream.Args,
		Port:         65535,
		Path:         "/api/mcp",
		ReadyPath:    "/healthz",
		ReadyTimeout: 5 * time.Minute,
	}
	if !reflect.DeepEqual(cfg.Upstream, want) {
		t.Errorf("Upstream = %+v, want %+v", cfg.Upstream, want)
	}
	wantArgs := []string{"serve", "--port=${port}", "--price", "5$$", "a$b", "end$"}
	if got := templates(cfg.Upstream.Args); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("Args = %q, want %q", got, wantArgs)
	}
	wantSecrets := map[string]string{
		"API_TOKEN": "op://Vault/Item/Section/field",
		"_second2":  "env:SECOND_VALUE",
	}
	if !reflect.DeepEqual(cfg.Secrets, wantSecrets) {
		t.Errorf("Secrets = %v, want %v", cfg.Secrets, wantSecrets)
	}
	// Sorted by the canonical form (Authorization, X-Both, X-Literal,
	// X-Mcp-Tools, X-Zebra); the names stay as written. Sorting the written
	// names would put the upper-case ones first.
	wantHeaders := []string{
		"Authorization=Bearer ${secrets.API_TOKEN}",
		"x-both=${secrets.API_TOKEN}:${secrets._second2}:${secrets.API_TOKEN}",
		"X-Literal=$$ {port} $ ${secrets.API_TOKEN}$",
		"X-MCP-Tools=a,b",
		"x-zebra=last",
	}
	if got := pairs(cfg.Headers); !reflect.DeepEqual(got, wantHeaders) {
		t.Errorf("Headers = %q, want %q", got, wantHeaders)
	}
	wantEnv := []string{
		"DOCKER=no underscore, so it is allowed",
		"LISTEN=0.0.0.0:${port}",
		"MY_PATH=/x",
		"TOKEN=${secrets._second2}",
		"b_lower=plain",
	}
	if got := pairs(cfg.Env); !reflect.DeepEqual(got, wantEnv) {
		t.Errorf("Env = %q, want %q", got, wantEnv)
	}
	if got, want := cfg.Lifecycle.IdleTimeout, 90*time.Minute; got != want {
		t.Errorf("IdleTimeout = %v, want %v", got, want)
	}
}

func TestLoad(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		cfg, err := Load(filepath.Join("testdata", "valid", "exec.toml"))
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if cfg.Upstream.Kind != KindExec {
			t.Errorf("Kind = %q, want %q", cfg.Upstream.Kind, KindExec)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.toml")
		_, err := Load(path)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Load = %v, want an error that wraps fs.ErrNotExist", err)
		}
		var cerr *Error
		if errors.As(err, &cerr) {
			t.Errorf("Load returned *Error for an unreadable file: %v", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("error = %q, want it to name the file", err)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		path := filepath.Join("testdata", "invalid", "kind-missing.toml")
		cfg, err := Load(path)
		if cfg != nil {
			t.Errorf("Load returned a Config together with an error")
		}
		var cerr *Error
		if !errors.As(err, &cerr) {
			t.Fatalf("Load = %v, want *Error", err)
		}
		if cerr.Source != path {
			t.Errorf("Source = %q, want %q", cerr.Source, path)
		}
		if want := path + ": upstream.kind: " + msgKindRequired; err.Error() != want {
			t.Errorf("Error() = %q, want %q", err.Error(), want)
		}
	})
}
