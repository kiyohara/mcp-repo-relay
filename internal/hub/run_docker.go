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
// (docs/design/m1-hub.md §5, §5.2, §7 steps 3 and 4).

const (
	// containerPrefix starts the name of every container of a hub:
	// mcp-repo-relay-<name>-<8 hex digits>.
	containerPrefix = "mcp-repo-relay-"
	// serverLabel is the label that names the server of a container.
	serverLabel = "mcp-repo-relay.server"
)

// containerName returns a new name for the container of the server name: the
// random part keeps two hubs of the same server apart.
func containerName(name string) string {
	var b [4]byte
	// crypto/rand.Read does not fail (it crashes the program instead).
	_, _ = rand.Read(b[:])
	return containerPrefix + name + "-" + hex.EncodeToString(b[:])
}

// containerLabels returns the labels of the container of the server name.
func containerLabels(name string) map[string]string {
	return map[string]string{serverLabel: name}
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
		Labels:     containerLabels(p.name),
	})
	if err == nil {
		return false, nil
	}
	// CheckDockerImage reports the end of ctx as a StagePreflight error too,
	// so this comes before the phase.
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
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

// dockerSpec builds the spec of the docker upstream. The docker commands get
// env as it is: it was cleaned in step 1, and [inject.env] cannot set PATH
// for docker (the definition refuses it), so nothing is cleaned again. The
// variables of [inject.env] go into the container only, by name (-e NAME).
//
// ${port} in the arguments and in [inject.env] is upstream.port, the port
// that is published; the hub does not read the arguments, so a --port there
// has to agree with upstream.port (docs/design/m1-hub.md §5).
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
		Labels:        containerLabels(p.name),
	}, nil
}
