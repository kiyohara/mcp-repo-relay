package harness

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

const testRunID = "20261201T090000Z-0a0b0c0d"

func TestParsePlan(t *testing.T) {
	m, err := ParseRunID(testRunID)
	if err != nil {
		t.Fatal(err)
	}
	if runID(m) != testRunID {
		t.Fatalf("runID = %q, want %q", runID(m), testRunID)
	}
	tests := []struct {
		name  string
		words string
		check func(Plan) bool
	}{
		{"none", "", func(p Plan) bool { return !p.SweepOnly && !p.ShapesOnly && len(p.Selected()) == 5 }},
		{"shapes", "--shapes-only", func(p Plan) bool {
			return p.ShapesOnly && slices.Equal(p.Selected(), []e2e.Group{e2e.GroupRead, e2e.GroupActions})
		}},
		// --only always runs the read-only stage (rows 2 to 5) before its
		// writes.
		{"only issue", "--only issue", func(p Plan) bool {
			return slices.Equal(p.Selected(), []e2e.Group{e2e.GroupRead, e2e.GroupActions, e2e.GroupIssue})
		}},
		{"only read", "--only read", func(p Plan) bool {
			return slices.Equal(p.Selected(), []e2e.Group{e2e.GroupRead, e2e.GroupActions})
		}},
		// --sweep-only, and the flags that imply it, pass the read-only stage
		// before the sweep writes (F-1).
		{"sweep", "--sweep-only", func(p Plan) bool {
			return p.SweepOnly && slices.Equal(p.Selected(), []e2e.Group{e2e.GroupRead, e2e.GroupActions})
		}},
		{"sweep run", "--sweep-run " + testRunID, func(p Plan) bool {
			return p.SweepOnly && len(p.Named) == 1 && p.Named[0].String() == m.String() && len(p.Selected()) == 2
		}},
		{"settle", "--settle " + testRunID + " pr 12", func(p Plan) bool {
			return p.SweepOnly && p.Settle != nil && p.Settle.Kind == e2e.KindPull && p.Settle.Number == 12 && p.Settle.Marker.String() == m.String()
		}},
		{"settle none", "--settle-none " + testRunID + " issue", func(p Plan) bool {
			return p.SweepOnly && p.Settle != nil && p.Settle.Kind == e2e.KindIssue && p.Settle.Number == 0
		}},
		{"only review", "--only review", func(p Plan) bool { return slices.Contains(p.Selected(), e2e.GroupPull) }},
		{"extras", "--keep --kill-upstream --wait-idle --pause-for-port", func(p Plan) bool {
			return p.Keep && p.PauseForPort && p.WaitIdle && p.KillUpstream &&
				slices.Equal(p.Extras(), []e2e.Extra{e2e.ExtraPauseForPort, e2e.ExtraWaitIdle, e2e.ExtraKillUpstream})
		}},
		{"no extras", "--only pr", func(p Plan) bool { return len(p.Extras()) == 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := ParsePlan(strings.Fields(tt.words))
			if err != nil {
				t.Fatalf("ParsePlan = %v", err)
			}
			if !tt.check(p) {
				t.Errorf("ParsePlan(%q) = %+v", tt.words, p)
			}
		})
	}
}

func TestParsePlanRefuses(t *testing.T) {
	for _, words := range []string{
		"--unknown",
		"--only",
		"--only nothing",
		"--only issue --only issue",
		"--sweep-run",
		"--sweep-run 20261201T090000Z",
		"--sweep-run " + testRunID + " --sweep-run " + testRunID,
		"--settle " + testRunID + " issue",
		"--settle " + testRunID + " issue 0",
		"--settle " + testRunID + " issue 012",
		"--settle " + testRunID + " repo 1",
		"--settle-none " + testRunID + " issue --settle-none " + testRunID + " pr",
		"--shapes-only --sweep-only",
		"--shapes-only --only issue",
		"--shapes-only --wait-idle",
		"--sweep-only --only read",
		"--settle-none " + testRunID + " issue --kill-upstream",
		"--sweep-run " + testRunID + " --shapes-only",
		"--help",
		"--resolve-only",
	} {
		if p, err := ParsePlan(strings.Fields(words)); err == nil {
			t.Errorf("ParsePlan(%q) = %+v, want an error", words, p)
		}
	}
}

func TestReadRunConfig(t *testing.T) {
	full := map[string]string{
		EnvMode: "run", EnvOpRefFile: "/r/ref", EnvBin: "/b/relay", EnvOpPath: "/o/op", EnvDockerPath: "/d/docker",
		EnvFlags: "--only read --kill-upstream", EnvDockerContext: "desktop-linux",
	}
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := ReadRunConfig(get(full))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != ModeRun || c.OpPath != "/o/op" || c.DockerPath != "/d/docker" || !c.Plan.KillUpstream || c.DockerContext != "desktop-linux" {
		t.Errorf("ReadRunConfig = %+v", c)
	}
	for _, drop := range []string{EnvMode, EnvOpRefFile, EnvBin, EnvOpPath, EnvDockerPath, EnvDockerContext} {
		m := map[string]string{}
		for k, v := range full {
			if k != drop {
				m[k] = v
			}
		}
		_, err := ReadRunConfig(get(m))
		if err == nil {
			t.Errorf("without %s: no error", drop)
			continue
		}
		if !strings.Contains(err.Error(), drop) || strings.Contains(err.Error(), "/") {
			t.Errorf("without %s: error %q does not name it, or quotes a value", drop, err)
		}
	}
	resolve := map[string]string{EnvMode: "resolve", EnvOpRefFile: "/r/ref", EnvBin: "/b/relay"}
	if c, err := ReadRunConfig(get(resolve)); err != nil || c.Mode != ModeResolve {
		t.Errorf("resolve = %+v, %v", c, err)
	}
	bad := map[string]string{EnvMode: "run", EnvOpRefFile: "/r", EnvBin: "/b", EnvOpPath: "/o", EnvDockerPath: "/d", EnvFlags: "--secret-flag"}
	if _, err := ReadRunConfig(get(bad)); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("bad flag: %v", err)
	}
}
