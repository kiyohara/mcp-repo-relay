package ops

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"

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

const (
	// dockerPSOutputLimit bounds what is kept of the output of docker ps; a
	// longer output is not used.
	dockerPSOutputLimit = 64 << 10
	// dockerWaitDelay bounds the wait for the output of docker ps after it
	// has ended or has been killed, in case something that it started holds
	// the pipe.
	dockerWaitDelay = time.Second
)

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
// label=mcp-repo-relay.key=<key> (§5.4), for at most
// upstream.DockerCommandTimeout. The output is never shown: only the names
// that pass the checks are used, and the lines that do not are counted
// (§10.2). docker gets env as its whole environment, /dev/null as stdin, and
// nothing for stderr. When the time is up, the docker process is killed (not
// its group: it was not started in a group of its own).
func listContainers(ctx context.Context, dockerPath string, env []string, key string) containersResult {
	ctx, cancel := context.WithTimeout(ctx, upstream.DockerCommandTimeout)
	defer cancel()
	out := &limitedBuffer{limit: dockerPSOutputLimit}
	cmd := exec.CommandContext(ctx, dockerPath, "ps", "-a", "--filter", "label="+keyLabel+"="+key, "--format", dockerPSFormat)
	// Never nil: os/exec would pass the environment of this process.
	cmd.Env = append([]string{}, env...)
	cmd.Stdout = out
	cmd.WaitDelay = dockerWaitDelay
	if err := cmd.Run(); err != nil || ctx.Err() != nil || out.overflow {
		return containersResult{}
	}
	return parseContainers(out.buf, key)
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

// limitedBuffer keeps the first limit bytes written to it and notes whether
// more came. It never fails a write.
type limitedBuffer struct {
	buf      []byte
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.limit - len(b.buf)
	if len(p) > room {
		b.overflow = true
		b.buf = append(b.buf, p[:max(room, 0)]...)
	} else {
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}
