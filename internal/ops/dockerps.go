package ops

import (
	"bytes"
	"context"
	"strings"

	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// The labels that a hub puts on its container (internal/hub's serverLabel
// and keyLabel; README D50), and the form of its name.
const (
	serverLabel     = "mcp-repo-relay.server"
	keyLabel        = "mcp-repo-relay.key"
	containerPrefix = "mcp-repo-relay-"
	containerRand   = 8
)

// dockerPSOutputLimit bounds what is kept of the output of docker ps; a
// longer output is not used.
const dockerPSOutputLimit = 64 << 10

// dockerPSFormat is the --format of docker ps: the name and the two labels,
// separated by tabs (docs/test-doubles.md §6.2: {{.Label "k"}}, not the
// order of {{.Labels}}).
var dockerPSFormat = "{{.Names}}\t{{.Label \"" + serverLabel + "\"}}\t{{.Label \"" + keyLabel + "\"}}"

// containersResult is what docker ps told of the containers of one key.
type containersResult struct {
	// ok is false when the answer cannot be used: docker ps failed, did not
	// end in time, gave an output that is cut or too long, a line that is not
	// of a container of the key (bad counts them), or a name twice.
	ok  bool
	bad int
	// names are the containers of the key whose name and both labels agree
	// (the name is mcp-repo-relay-<server label>-<8 hexadecimal digits>, and
	// the key label is the key). Only when ok.
	names map[string]bool
}

// listContainers asks the Docker of env, once, for every container (running
// or not) with the label of key: docker ps -a --filter
// label=mcp-repo-relay.key=<key> (§5.4), with upstream.DockerPS (docker gets
// env as its whole environment, runs in its own process group for at most
// upstream.DockerCommandTimeout, and the group is killed after that; §7.5).
// The output is never shown: only the names that pass the checks are used,
// and the lines that do not are counted (§10.2). A failure of docker ps, and
// an output longer than dockerPSOutputLimit, leave the answer unusable; the
// error is not shown.
func listContainers(ctx context.Context, dockerPath string, env []string, key string) containersResult {
	out, err := upstream.DockerPS(ctx, dockerPath, upstream.Env(env), dockerPSOutputLimit, "-a", "--filter", "label="+keyLabel+"="+key, "--format", dockerPSFormat)
	if err != nil {
		return containersResult{}
	}
	return parseContainers(out, key)
}

// parseContainers reads the output of listContainers for key.
func parseContainers(out []byte, key string) containersResult {
	r := containersResult{ok: true, names: map[string]bool{}}
	if len(out) == 0 {
		return r
	}
	body, complete := bytes.CutSuffix(out, []byte("\n"))
	if !complete {
		// Cut: the last line has no line break.
		return containersResult{}
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[2] != key || !containerOf(fields[0], fields[1]) {
			r.bad++
			continue
		}
		if r.names[fields[0]] {
			// A name twice: not one container.
			r.bad++
			continue
		}
		r.names[fields[0]] = true
	}
	if r.bad > 0 {
		r.ok = false
		r.names = nil
	}
	return r
}

// containerOf reports whether name is the name that a hub of the server
// server gives: mcp-repo-relay-<server>-<8 lowercase hexadecimal digits>
// (D50), with a server name.
func containerOf(name, server string) bool {
	if !state.ValidName(server) {
		return false
	}
	rest, ok := strings.CutPrefix(name, containerPrefix+server+"-")
	if !ok || len(rest) != containerRand {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if c := rest[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
