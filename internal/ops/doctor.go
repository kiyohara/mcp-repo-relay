package ops

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/upstream"
)

// DoctorRequest is what doctor is asked: the server Name of the repo of
// Options.Dir, or every server of it ("").
type DoctorRequest struct {
	Name string
}

// The results of a line of doctor (§7.5).
const (
	resultOK    = "ok"
	resultWarn  = "warn"
	resultError = "error"
)

// ownerSupport is upstream.CheckOwnerSupport; the tests replace it.
var ownerSupport = upstream.CheckOwnerSupport

// readmeLeftUpstream points to where the README tells how to check and remove
// a container that a hub left (memo §5.4, §16: a row of README §7, written
// by P8). doctor never writes the command itself.
const readmeLeftUpstream = "to check it and remove it, see the README (section 7, the row on upstreams left behind), on the Docker that the hub used"

// Doctor checks what the hubs of the repo need, and what they may have left,
// without starting anything (docs/design/m3-lifecycle.md §7.5; U4): one line
// per check on o.Stdout, "ok", "warn" or "error" and what was found.
//
//  1. git, and docker and op, in the PATH of o.Env (docker is an error only
//     when a server needs it; op is looked at only when a server has an
//     op:// secret, and it is never run).
//  2. The definitions: read and parsed (each line of a *config.Error), and the
//     .toml files that are not server names (a reserved name: M2-21).
//  3. exec: the command in PATH, and the self-test of the owner check (once,
//     after every docker command, never beside one). docker: the image is
//     present (docker image inspect; never pulled).
//  4. The state home and the state directories (looked up, not created), and
//     whether hub.sock fits; the recorded socket path.
//  5. The records, as ps tells them (§5.4), and, for the containers, once per
//     key of a docker server or record: docker ps -a --filter
//     label=mcp-repo-relay.key=<key>.
//
// It ends with ExitIncomplete when a line is "error", and with ExitError when
// no repo root is found (it then writes to o.Stderr only).
func Doctor(ctx context.Context, o Options, r DoctorRequest) int {
	root, problem := FindRoot(ctx, o, "")
	if problem != "" {
		errLine(o.Stderr, "doctor: %s", problem)
		return ExitError
	}
	d := &doctor{o: o}
	d.run(ctx, root, r.Name)
	if d.errors > 0 {
		return ExitIncomplete
	}
	return ExitOK
}

// doctor writes the lines of one run.
type doctor struct {
	o      Options
	errors int
}

func (d *doctor) line(result, format string, args ...any) {
	if result == resultError {
		d.errors++
	}
	_, _ = fmt.Fprintf(d.o.Stdout, "%-5s %s\n", result, fmt.Sprintf(format, args...))
}

func (d *doctor) run(ctx context.Context, root, name string) {
	env := d.o.Env
	configs, ignored := ReadConfigs(root, name)
	var needDocker, needOp, needOwner bool
	for _, c := range configs {
		if c.Config == nil {
			continue
		}
		needDocker = needDocker || c.Config.Upstream.Kind == config.KindDocker
		needOwner = needOwner || c.Config.Upstream.Kind == config.KindExec
		needOp = needOp || usesOp(c.Config)
	}

	// 1. The commands.
	if path, err := procenv.LookPath("git", env); err == nil {
		d.line(resultOK, "git: %q", path)
	} else {
		d.line(resultError, "git: not found in PATH")
	}
	dockerPath, err := procenv.LookPath("docker", env)
	switch {
	case err == nil:
		d.line(resultOK, "docker: %q", dockerPath)
	case needDocker:
		d.line(resultError, "docker: not found in PATH, and a server of kind docker needs it")
	default:
		d.line(resultOK, "docker: not found in PATH (no server here needs it)")
	}
	if needOp {
		// Looked up only: op is never run here.
		if path, err := procenv.LookPath("op", env); err == nil {
			d.line(resultOK, "op: %q", path)
		} else {
			d.line(resultError, "op: not found in PATH, and an op:// secret needs it")
		}
	}

	// 2. The definitions.
	if len(configs) == 0 {
		d.line(resultWarn, "config: no server definition in %q", filepath.Join(root, configDirName))
	}
	for _, c := range configs {
		if c.Problems == nil {
			d.line(resultOK, "config %s: %q", c.Name, c.Path)
			continue
		}
		for _, p := range c.Problems {
			d.line(resultError, "config %s: %q: %q", c.Name, c.Path, p)
		}
	}
	for _, n := range ignored {
		d.line(resultWarn, "config: %q in %q is not a server name (a reserved name, or not of the form of one), and is not used", n, filepath.Join(root, configDirName))
	}

	// 3. The upstreams (docker first; the self-test comes after every docker
	// command).
	for _, c := range configs {
		if c.Config == nil {
			continue
		}
		u := c.Config.Upstream
		switch u.Kind {
		case config.KindExec:
			if path, err := procenv.LookPath(u.Command, env); err == nil {
				d.line(resultOK, "upstream %s: command %q", c.Name, path)
			} else {
				d.line(resultError, "upstream %s: upstream.command %q was not found in PATH, or is not an executable file", c.Name, u.Command)
			}
		case config.KindDocker:
			if dockerPath == "" {
				d.line(resultError, "upstream %s: the image %q cannot be checked: docker is not in PATH", c.Name, u.Image)
				continue
			}
			if err := upstream.CheckDockerImage(ctx, upstream.DockerSpec{DockerPath: dockerPath, CLIEnv: env, Image: u.Image}); err != nil {
				d.line(resultError, "upstream %s: the image %q is not present, or the docker daemon cannot be reached (docker image inspect failed; it is never pulled)", c.Name, u.Image)
			} else {
				d.line(resultOK, "upstream %s: the image %q is present", c.Name, u.Image)
			}
		}
	}

	// 4. The state home and the state directories.
	home, entries, homeOK := d.stateHome(configs)

	// 5. The records.
	if homeOK {
		t := &Targets{Root: root, Home: home, Configs: configs, Ignored: ignored}
		t.List = selectDirs(t, entries, Selection{Name: name})
		for _, target := range t.List {
			d.records(ctx, readView(ctx, target), dockerPath)
		}
	}

	// 3, the self-test of the owner check: last, when no child of doctor
	// runs (upstream.CheckOwnerSupport).
	if needOwner {
		if err := ownerSupport(); err != nil {
			d.line(resultError, "owner check: it does not work here, so a hub cannot start an upstream of kind exec (%T)", err)
		} else {
			d.line(resultOK, "owner check: it works")
		}
	}
}

// stateHome checks the state home and the state directory of each current
// definition, without creating anything (§7.5, 4), and returns the state
// home and its list.
func (d *doctor) stateHome(configs []Config) (string, []state.ListEntry, bool) {
	home, err := state.Home(d.o.Env)
	if err != nil {
		d.line(resultError, "state home: neither XDG_STATE_HOME nor HOME is an absolute path")
		return "", nil, false
	}
	entries, err := state.List(home)
	if err != nil {
		d.line(resultError, "state home %q: %s", home, errorClass(err))
		return "", nil, false
	}
	d.line(resultOK, "state home %q", home)
	limit := hub.SocketPathLimit()
	for _, c := range configs {
		if c.Key == "" {
			continue
		}
		dir, err := state.Lookup(home, c.Key)
		path := filepath.Join(home, "mcp-repo-relay", c.Key)
		switch {
		case err != nil:
			d.line(resultError, "state directory %s: %q: %s", c.Name, path, errorClass(err))
		case dir == nil:
			d.line(resultOK, "state directory %s: %q (not created yet)", c.Name, path)
		default:
			d.line(resultOK, "state directory %s: %q", c.Name, path)
		}
		sock := filepath.Join(path, "hub.sock")
		if len(sock) <= limit {
			d.line(resultOK, "socket %s: %q fits (%d of %d bytes)", c.Name, sock, len(sock), limit)
		} else {
			d.line(resultWarn, "socket %s: %q is over the limit of %d bytes; a fallback below TMPDIR is used, which doctor does not check", c.Name, sock, limit)
		}
		if dir == nil {
			continue
		}
		recorded, ok, err := dir.BoundSocketPath(limit)
		switch {
		case err != nil:
			d.line(resultError, "socket %s: the socket path recorded in %q cannot be used: %s", c.Name, filepath.Join(path, "socket-path"), errorClass(err))
		case ok && recorded != sock:
			d.line(resultOK, "socket %s: recorded %q", c.Name, recorded)
		}
	}
	return home, entries, true
}

// records writes the lines of the records of one state directory (§7.5, 5).
func (d *doctor) records(ctx context.Context, v *view, dockerPath string) {
	t := v.target
	who := "hub of key " + t.Key
	if t.Name != "" {
		who += " (server " + t.Name + ")"
	}
	if t.Err != nil {
		d.line(resultError, "%s: the state directory %q cannot be used: %s", who, t.Path, errorClass(t.Err))
		return
	}
	if t.Dir == nil {
		return
	}
	switch st, why := v.rowState(); st {
	case stateUnknown:
		d.line(resultWarn, "%s: unknown: %s", who, why)
	default:
		d.line(resultOK, "%s: %s", who, st)
	}

	// The containers of the key, once (§5.4): when a record or the current
	// definition is of kind docker.
	recorded := map[string]bool{}
	for _, e := range v.leftovers() {
		if e.Kind == "docker" {
			recorded[e.Upstream.Container] = true
		}
	}
	if m := v.meta; m != nil && m.Kind == "docker" && m.Upstream.Container != "" {
		recorded[m.Upstream.Container] = true
	}
	askDocker := len(recorded) > 0 || (t.Current != nil && t.Current.Config != nil && t.Current.Config.Upstream.Kind == config.KindDocker)
	var containers containersResult
	if askDocker && dockerPath != "" {
		containers = listContainers(ctx, dockerPath, d.o.Env, t.Key)
	}

	for _, item := range v.leftItems() {
		text := leftText(item.hubPID, item.started, item.name, item.kind, item.upstream)
		if item.kind == "docker" {
			text += "; " + containerText(item.upstream.Container, dockerPath, containers)
		}
		d.line(resultWarn, "%s: may be left (from %s): %s", who, item.source, text)
	}
	for _, n := range v.noteLines() {
		d.line(resultWarn, "%s: %s", who, n)
	}
	if askDocker && dockerPath != "" {
		if !containers.ok {
			d.line(resultWarn, "%s: the containers of the key cannot be told: docker ps failed, or its answer could not be used (%d lines were not of a container of the key)", who, containers.bad)
		}
		var others []string
		for n := range containers.names {
			if !recorded[n] {
				others = append(others, n)
			}
		}
		slices.Sort(others)
		for _, n := range others {
			d.line(resultWarn, "%s: the container %q is not in the records (it may be of a hub of another state home, or of a hub started by hand)", who, n)
		}
	}
	if v.logState == fileThere {
		d.line(resultOK, "%s: hub.log is %s", who, sizeText(v.logSize))
	}
}

// containerText tells what docker ps told of a recorded container (§5.4).
// Only "the recorded container" gets guidance, and that is a pointer to the
// README: the command is never written (§13.2, the fifth review).
func containerText(name, dockerPath string, c containersResult) string {
	switch {
	case dockerPath == "":
		return "the container cannot be checked: docker is not in PATH"
	case !c.ok:
		return "it cannot be told whether the container exists (docker ps failed, or its answer could not be used)"
	case c.names[name]:
		return "it is the recorded container, on the current Docker; " + readmeLeftUpstream
	}
	return "the current Docker daemon does not show the container (another daemon may have it)"
}

// usesOp reports whether a secret of cfg is an op:// reference.
func usesOp(cfg *config.Config) bool {
	for _, ref := range cfg.Secrets {
		if strings.HasPrefix(ref, "op://") {
			return true
		}
	}
	return false
}
