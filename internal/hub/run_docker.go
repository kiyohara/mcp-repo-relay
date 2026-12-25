package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// The parts of Run that only an upstream of kind docker has
// (docs/dev/design/m1-hub/ §5, §5.2, §7 steps 3 and 4).

const (
	// containerPrefix starts the name of every container of a hub:
	// mcp-repo-relay-<name>-<8 hex digits>.
	containerPrefix = "mcp-repo-relay-"
	// serverLabel is the label that names the server of a container.
	serverLabel = "mcp-repo-relay.server"
	// keyLabel is the label that has the key of the hub (RunOptions.Key),
	// when it has one.
	keyLabel = "mcp-repo-relay.key"
)

// containerName returns a new name for the container of the server name: the
// random part keeps two hubs of the same server apart.
func containerName(name string) string {
	var b [4]byte
	// crypto/rand.Read does not fail (it crashes the program instead).
	_, _ = rand.Read(b[:])
	return containerPrefix + name + "-" + hex.EncodeToString(b[:])
}

// containerLabels returns the labels of the container of the server name,
// with the key of the hub when it is not empty.
func containerLabels(name, key string) map[string]string {
	labels := map[string]string{serverLabel: name}
	if key != "" {
		labels[keyLabel] = key
	}
	return labels
}

// checkImage does step 4: `docker image inspect` makes sure that the image is
// present, because the container is started with --pull=never (J4). It is the
// one command that runs before the secrets are resolved.
//
// stopped reports that ctx ended meanwhile: that is a stop by the caller, not
// a missing image. Every other failure is PhasePrecondition. The hint to pull
// the image is given only when docker ran and said no: a docker command that
// cannot be started is a different problem.
func checkImage(ctx context.Context, p *plan, env []string, hooks runHooks) (stopped bool, err error) {
	image := p.cfg.Upstream.Image
	err = hooks.checkDockerImage(ctx, upstream.DockerSpec{
		DockerPath: p.dockerPath,
		CLIEnv:     upstream.Env(slices.Clone(env)),
		Image:      image,
		Name:       p.container,
		Labels:     containerLabels(p.name, p.key),
	})
	if err == nil {
		return false, nil
	}
	// CheckDockerImage reports the end of ctx as a StagePreflight error too,
	// so this comes before the phase. Only Run's own ctx says that it was a
	// stop: a context error inside err alone could be a time limit of the
	// check, and a docker that hangs must not end as a stop (exit code 0).
	if ctx.Err() != nil {
		return true, nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		// The start of docker failed (no such file, permission denied, not
		// an executable): the errno of the start is wrapped.
		return false, &Error{Phase: PhasePrecondition, Err: fmt.Errorf("the docker command could not be run: %w", err)}
	}
	return false, &Error{Phase: PhasePrecondition, Err: fmt.Errorf(
		"the image %s is not present locally, or Docker is not running; to get the image, run `docker pull %s`: %w",
		image, image, err)}
}

// portHint is added to a start of the docker upstream that failed because the
// upstream never answered on the published port. A server that listens on
// another port inside the container than upstream.port (the port that is
// published) ends this way, and so does one that only starts slowly. The hub
// does not read the arguments, so it cannot tell; the text is fixed.
//
// StagePort does not get it: `docker port` reports what -p published,
// whoever listens inside, so a port that disagrees never ends there.
const portHint = "the upstream may listen on another port inside the container than upstream.port, " +
	"or may need more time to start: check that upstream.port is that port " +
	"(for example, pass it with `--port ${port}` in args), and that ready_timeout is long enough"

// withPortHint adds portHint to err when it is a start of the docker upstream
// that failed at StageReady.
func withPortHint(err error) error {
	var startErr *upstream.StartError
	if errors.As(err, &startErr) && startErr.Stage == upstream.StageReady {
		return fmt.Errorf("%s: %w", portHint, err)
	}
	return err
}

// dockerSpec builds the spec of the docker upstream. The docker commands get
// env as it is: it was cleaned in step 1, and [inject.env] cannot set PATH
// for docker (the definition refuses it), so nothing is cleaned again. The
// variables of [inject.env] go into the container only, by name (-e NAME).
//
// ${port} in the arguments and in [inject.env] is upstream.port, the port
// that is published; the hub does not read the arguments, so a --port there
// has to agree with upstream.port (docs/dev/design/m1-hub/ §5).
func dockerSpec(p *plan, env []string, l lookup) (upstream.DockerSpec, error) {
	args, err := expandArgs(p.cfg.Upstream.Args, l)
	if err != nil {
		return upstream.DockerSpec{}, err
	}
	containerEnv := upstream.Env{}
	for _, pair := range p.cfg.Env {
		entry, err := expandEnv(pair, l)
		if err != nil {
			return upstream.DockerSpec{}, err
		}
		containerEnv = append(containerEnv, entry)
	}
	return upstream.DockerSpec{
		DockerPath:    p.dockerPath,
		CLIEnv:        upstream.Env(slices.Clone(env)),
		Image:         p.cfg.Upstream.Image,
		Args:          args,
		ContainerPort: p.cfg.Upstream.Port,
		ContainerEnv:  containerEnv,
		Name:          p.container,
		Labels:        containerLabels(p.name, p.key),
	}, nil
}
