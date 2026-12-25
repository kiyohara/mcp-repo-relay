package harness

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
)

// The environment of the test binary with the e2e tag
// (docs/dev/design/m4-github-e2e/ §3.2, §13). scripts/manual/e2e/run.sh sets
// them on the test binary only (never exported to the user's shell). None of
// them holds a token or a reference: the reference file is given by its path.
const (
	// EnvGate must be "1", or the E2E is skipped.
	EnvGate = "MCP_RELAY_E2E"
	// EnvMode is "resolve" (show the op and docker that the hub would use,
	// and end) or "run".
	EnvMode = "MCP_RELAY_E2E_MODE"
	// EnvOpRefFile is the path of the file that holds the op:// reference.
	EnvOpRefFile = "MCP_RELAY_E2E_OP_REF_FILE"
	// EnvBin is the path of the relay binary (bin/mcp-repo-relay).
	EnvBin = "MCP_RELAY_E2E_BIN"
	// EnvOpPath and EnvDockerPath are the absolute paths of op and docker
	// that the user approved in this run (§3.2). Required in "run".
	EnvOpPath     = "MCP_RELAY_E2E_OP_PATH"
	EnvDockerPath = "MCP_RELAY_E2E_DOCKER_PATH"
	// EnvFlags are the flags of run.sh that the harness takes, as words
	// separated by spaces (no word holds a space).
	EnvFlags = "MCP_RELAY_E2E_FLAGS"
	// EnvDockerContext is the docker context of the user's shell (`docker
	// context show`, run by run.sh in the whole environment of the shell),
	// for --kill-upstream (§3.7). Empty when the flag is not given.
	EnvDockerContext = "MCP_RELAY_E2E_DOCKER_CONTEXT"
)

// Mode is what the test binary does.
type Mode int

const (
	// ModeResolve resolves op and docker as the hub would, prints them, and
	// ends: it starts nothing (§3.2 item 1, run.sh --resolve-only and the
	// first half of every run).
	ModeResolve Mode = iota + 1
	// ModeRun is a run of the E2E.
	ModeRun
)

// Plan is what a run does, from the flags of run.sh.
type Plan struct {
	// ShapesOnly ends the run after the read-only stage (rows 1, 1a and the
	// reads of rows 2 to 5): nothing is written (--shapes-only).
	ShapesOnly bool
	// SweepOnly runs rows 1, 1a, the read-only stage, the settling and the
	// sweep (row 0), and no group that writes (--sweep-only; --sweep-run,
	// --settle and --settle-none imply it).
	SweepOnly bool
	// Named are the markers of runs without an end line that the user named
	// as not running (--sweep-run).
	Named []e2e.Marker
	// Settle is the creation that the user settles, if any.
	Settle *SettleSpec
	// Only are the groups of the run (--only); empty for all.
	Only []e2e.Group
	// Keep keeps the temporary folder after a normal end (--keep).
	Keep bool
	// The extra stage (§3.7), each off by default.
	PauseForPort bool
	WaitIdle     bool
	KillUpstream bool
}

// SettleSpec is a creation of an earlier run that the user settles: with the
// number of the item (--settle) or as "nothing was made" (--settle-none).
type SettleSpec struct {
	Marker e2e.Marker
	Kind   e2e.Kind
	// Number is the number of the item; 0 for --settle-none.
	Number int
}

// RunConfig is the environment of the test binary, read and checked.
type RunConfig struct {
	Mode       Mode
	OpRefFile  string
	Bin        string
	OpPath     string
	DockerPath string
	// DockerContext is the context of the user's shell (--kill-upstream).
	DockerContext string
	Plan          Plan
}

// runEnvError is the error of a missing or wrong variable; its text names the
// variable and quotes no value.
type runEnvError struct{ name, problem string }

func (e *runEnvError) Error() string { return "e2e: " + e.name + ": " + e.problem }

// errFlag is the error of a flag that the harness does not take, or takes
// otherwise. It quotes the flag only when it is one of the names of the
// harness.
var errFlag = errors.New("e2e: the flags of the run are not ones the harness takes, or do not go together")

// ReadRunConfig reads the environment through getenv. It is called only
// when EnvGate is "1". Every path must be given (a missing reference file or
// relay binary stops the run before anything starts, §3.2); the paths that
// the user approved are needed in ModeRun only.
func ReadRunConfig(getenv func(string) string) (RunConfig, error) {
	var c RunConfig
	switch getenv(EnvMode) {
	case "resolve":
		c.Mode = ModeResolve
	case "run":
		c.Mode = ModeRun
	default:
		return RunConfig{}, &runEnvError{EnvMode, `must be "resolve" or "run"`}
	}
	need := func(name string) (string, error) {
		v := getenv(name)
		if v == "" {
			return "", &runEnvError{name, "is not set"}
		}
		return v, nil
	}
	var err error
	if c.OpRefFile, err = need(EnvOpRefFile); err != nil {
		return RunConfig{}, err
	}
	if c.Bin, err = need(EnvBin); err != nil {
		return RunConfig{}, err
	}
	if c.Mode == ModeRun {
		if c.OpPath, err = need(EnvOpPath); err != nil {
			return RunConfig{}, err
		}
		if c.DockerPath, err = need(EnvDockerPath); err != nil {
			return RunConfig{}, err
		}
	}
	if c.Plan, err = ParsePlan(strings.Fields(getenv(EnvFlags))); err != nil {
		return RunConfig{}, err
	}
	c.DockerContext = getenv(EnvDockerContext)
	if c.Mode == ModeRun && c.Plan.KillUpstream && c.DockerContext == "" {
		return RunConfig{}, &runEnvError{EnvDockerContext, "is not set (--kill-upstream compares it)"}
	}
	return c, nil
}

// ParsePlan reads the flags of run.sh that the harness takes (run.sh passes
// them in EnvFlags, in the same words):
//
//	--shapes-only
//	--sweep-only
//	--sweep-run <run id>                 (repeatable)
//	--settle <run id> <issue|pr> <number>
//	--settle-none <run id> <issue|pr>
//	--only <read|actions|issue|pr|review> (repeatable)
//	--keep
//	--pause-for-port
//	--wait-idle
//	--kill-upstream
//
// A run id is the part of a marker after "run " and before "]"
// (20261216T120000Z-0a1b2c3d). --sweep-run, --settle and --settle-none imply
// --sweep-only. --shapes-only and --sweep-only go with no group (--only) and
// no extra stage; --shapes-only goes with no sweep flag; at most one
// --settle or --settle-none.
func ParsePlan(words []string) (Plan, error) {
	var p Plan
	sweep := false
	for i := 0; i < len(words); i++ {
		arg := func(n int) ([]string, bool) {
			if i+n >= len(words) {
				return nil, false
			}
			out := words[i+1 : i+1+n]
			i += n
			return out, true
		}
		switch words[i] {
		case "--shapes-only":
			p.ShapesOnly = true
		case "--sweep-only":
			p.SweepOnly = true
		case "--sweep-run":
			a, ok := arg(1)
			if !ok {
				return Plan{}, errFlag
			}
			m, err := ParseRunID(a[0])
			if err != nil || slices.ContainsFunc(p.Named, func(x e2e.Marker) bool { return x.String() == m.String() }) {
				return Plan{}, errFlag
			}
			p.Named = append(p.Named, m)
			sweep = true
		case "--settle", "--settle-none":
			n := 3
			if words[i] == "--settle-none" {
				n = 2
			}
			a, ok := arg(n)
			if !ok || p.Settle != nil {
				return Plan{}, errFlag
			}
			m, err := ParseRunID(a[0])
			k, kok := parseKind(a[1])
			if err != nil || !kok {
				return Plan{}, errFlag
			}
			s := &SettleSpec{Marker: m, Kind: k}
			if n == 3 {
				num, err := strconv.Atoi(a[2])
				if err != nil || num <= 0 || strconv.Itoa(num) != a[2] {
					return Plan{}, errFlag
				}
				s.Number = num
			}
			p.Settle = s
			sweep = true
		case "--only":
			a, ok := arg(1)
			if !ok {
				return Plan{}, errFlag
			}
			g, gok := e2e.ParseGroup(a[0])
			if !gok || slices.Contains(p.Only, g) {
				return Plan{}, errFlag
			}
			p.Only = append(p.Only, g)
		case "--keep":
			p.Keep = true
		case "--pause-for-port":
			p.PauseForPort = true
		case "--wait-idle":
			p.WaitIdle = true
		case "--kill-upstream":
			p.KillUpstream = true
		default:
			return Plan{}, errFlag
		}
	}
	if sweep {
		p.SweepOnly = true
	}
	extras := p.PauseForPort || p.WaitIdle || p.KillUpstream
	switch {
	case p.ShapesOnly && (p.SweepOnly || len(p.Only) > 0 || extras):
		return Plan{}, errFlag
	case p.SweepOnly && (len(p.Only) > 0 || extras):
		return Plan{}, errFlag
	}
	return p, nil
}

// parseKind reads the kind of a settle flag: "issue" or "pr", the words of
// e2e.Kind.
func parseKind(s string) (e2e.Kind, bool) {
	for _, k := range []e2e.Kind{e2e.KindIssue, e2e.KindPull} {
		if s == k.String() {
			return k, true
		}
	}
	return 0, false
}

// runIDPrefix is the start of every run marker, up to the run id. ParseMarker
// checks the whole marker: a prefix that is not the one of the package gives
// no marker.
const runIDPrefix = "[mcp-repo-relay-e2e run "

// ParseRunID returns the marker whose run id is id: the text between
// "run " and "]" of a marker.
func ParseRunID(id string) (e2e.Marker, error) {
	return e2e.ParseMarker(runIDPrefix + id + "]")
}

// runID returns the run id of m (the inverse of ParseRunID).
func runID(m e2e.Marker) string {
	return strings.TrimSuffix(strings.TrimPrefix(m.String(), runIDPrefix), "]")
}

// Selected returns the groups of the run, in the order of the table: read
// and actions for --shapes-only and --sweep-only, the groups of --only with
// the groups they depend on, and otherwise all. Every mode has read and
// actions: the read-only stage (their reads) runs before any write of any
// mode, the settling and the sweep included (F-1).
func (p Plan) Selected() []e2e.Group {
	switch {
	case p.SweepOnly, p.ShapesOnly:
		return []e2e.Group{e2e.GroupRead, e2e.GroupActions}
	case len(p.Only) > 0:
		return e2e.Groups(append([]e2e.Group{e2e.GroupRead, e2e.GroupActions}, p.Only...)...)
	}
	return e2e.Groups(e2e.GroupRead, e2e.GroupActions, e2e.GroupIssue, e2e.GroupPull, e2e.GroupReview)
}

// Extras returns the checks of the extra stage that the flags ask for, in
// the order of §3.7.
func (p Plan) Extras() []e2e.Extra {
	var out []e2e.Extra
	if p.PauseForPort {
		out = append(out, e2e.ExtraPauseForPort)
	}
	if p.WaitIdle {
		out = append(out, e2e.ExtraWaitIdle)
	}
	if p.KillUpstream {
		out = append(out, e2e.ExtraKillUpstream)
	}
	return out
}
