package upstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// DockerCommandTimeout limits one `docker port`, `docker rm -f` and
	// `docker image inspect`. `docker stop` gets StopGrace on top of it.
	// hub.StartBudget uses it (the check of the image).
	DockerCommandTimeout = 10 * time.Second

	// dockerPortInterval is the pause between two `docker port` calls while
	// the container does not exist yet.
	dockerPortInterval = 100 * time.Millisecond

	// dockerPortOutputLimit bounds what is kept of the output of `docker
	// port`. One address is a few bytes; more is not an answer.
	dockerPortOutputLimit = 4 << 10

	// dockerRunFailed is the exit code of `docker run` when docker itself
	// failed (no such image, the name is taken, an invalid option), as opposed
	// to the container.
	dockerRunFailed = 125

	// dockerLoopback is the only host address `docker port` may report: the
	// port is published with -p 127.0.0.1::<port>.
	dockerLoopback = "127.0.0.1"

	// DockerCleanupMargin bounds a docker cleanup (Stop, and the cleanup
	// after a failed start): it ends at most StopGrace + DockerCleanupMargin
	// after it began. The exec upstream ends within StopGrace + cleanupMargin
	// (+10s: the grace period for SIGTERM, then 10s for SIGKILL and the empty
	// process group). Docker needs +30s, because every step is a command that
	// a daemon may answer slowly:
	//
	//   - `docker stop -t <grace>`: StopGrace + 10s (DockerCommandTimeout)
	//   - waiting for `docker run` to exit, repeating `docker rm -f`: 5s
	//   - the `docker run` CLI after SIGKILL: 2s
	//   - the final `docker rm -f`: 10s, reserved (dockerConfirmReserve)
	//
	// That is StopGrace + 27s, with 3s to spare. Every command gets the
	// smaller of its own limit and the time that is left; the steps before
	// the final `rm -f` end dockerConfirmReserve before the deadline. One
	// exception: when they have used up their time, the CLI still gets
	// dockerKillWaitFloor after SIGKILL, borrowed from the reserve, so that a
	// CLI that is merely slow to be reaped is not reported as one that
	// survived SIGKILL; the final `rm -f` then has at least 9.5s. When the
	// deadline passes before `rm -f` has confirmed, the cleanup reports
	// ErrLeftBehind. The hub uses it for its stop times (hub.StopBudget).
	DockerCleanupMargin = 30 * time.Second

	// dockerConfirmReserve is the part of the cleanup time kept for the final
	// `docker rm -f`: one full DockerCommandTimeout.
	dockerConfirmReserve = DockerCommandTimeout

	// dockerKillWaitFloor is the least time the `docker run` CLI gets after
	// SIGKILL (at most hooks.killWait), even when the steps before have used
	// up their share of the cleanup time.
	dockerKillWaitFloor = 500 * time.Millisecond
)

// dockerHooks are the points where the tests replace the system and shorten
// the waits of the cleanup.
type dockerHooks struct {
	// kill sends a signal; a negative pid is a process group.
	kill func(pid int, sig syscall.Signal) error
	// cleanupMargin and confirmReserve are DockerCleanupMargin and
	// dockerConfirmReserve.
	cleanupMargin  time.Duration
	confirmReserve time.Duration
	// killWait is how long the `docker run` CLI may take to go after SIGKILL.
	killWait time.Duration
	// runExitWait is how long the cleanup waits for the `docker run` CLI to
	// exit (repeating `docker rm -f`) before it kills the CLI.
	runExitWait time.Duration
	// rmAttempts is how often the final `docker rm -f` is tried before the
	// cleanup gives up with ErrLeftBehind, and rmPause the pause between
	// two attempts (and between two `rm -f` while waiting for the CLI).
	rmAttempts int
	rmPause    time.Duration
}

var defaultDockerHooks = dockerHooks{
	kill:           syscall.Kill,
	cleanupMargin:  DockerCleanupMargin,
	confirmReserve: dockerConfirmReserve,
	killWait:       2 * time.Second,
	runExitWait:    5 * time.Second,
	rmAttempts:     3,
	rmPause:        500 * time.Millisecond,
}

// DockerSpec describes an upstream that runs in a Docker container, started
// attached with `docker run` and published on a loopback port that Docker
// chooses. Do not log or print a spec: CLIEnv and ContainerEnv may hold
// secrets.
type DockerSpec struct {
	// DockerPath is the absolute path of the docker command. It is not
	// looked up.
	DockerPath string
	// CLIEnv is the whole environment of every docker command. Nil means
	// empty: the environment of this process is never inherited.
	CLIEnv Env
	// Image is the image to run. It must be present locally: the container
	// is started with --pull=never (see CheckDockerImage).
	Image string
	// Args are the arguments after the image, with every placeholder
	// already expanded.
	Args []string
	// ContainerPort is the port the upstream listens on inside the
	// container. It is published on 127.0.0.1 with a port chosen by Docker.
	ContainerPort int
	// ContainerEnv are the variables passed into the container. They are
	// given to `docker run` by name only (-e NAME), and their values through
	// the environment of the `docker run` process, on top of CLIEnv. Values
	// never appear on a command line.
	ContainerEnv Env
	// Name is the name of the container. Required.
	Name string
	// Labels are put on the container (--label key=value).
	Labels map[string]string
}

var (
	// dockerNamePattern is what Docker accepts as a container name
	// (RestrictedNamePattern: two characters at least). It also keeps a name
	// from looking like an option.
	dockerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)
	// envNamePattern is a name that can be passed as -e NAME.
	envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// validateCLI reports the first problem of the fields that every docker
// command needs. The messages carry no values.
func (s DockerSpec) validateCLI() error {
	switch {
	case s.DockerPath == "":
		return errors.New("docker path is empty")
	case !filepath.IsAbs(s.DockerPath):
		return errors.New("docker path is not absolute")
	case s.Image == "":
		return errors.New("image is empty")
	case strings.HasPrefix(s.Image, "-"):
		return errors.New("image starts with a dash")
	}
	return nil
}

// validate reports the first problem of s for StartDocker. The messages
// carry no values.
func (s DockerSpec) validate() error {
	if err := s.validateCLI(); err != nil {
		return err
	}
	switch {
	case s.Name == "":
		return errors.New("container name is empty")
	case !dockerNamePattern.MatchString(s.Name):
		return errors.New("container name is not a valid docker container name")
	case s.ContainerPort < 1 || s.ContainerPort > 65535:
		return errors.New("container port is not between 1 and 65535")
	}
	for key := range s.Labels {
		if key == "" || strings.ContainsAny(key, "= \t\r\n") {
			return errors.New("a label key is empty or contains an equals sign or white space")
		}
	}
	for i, entry := range s.ContainerEnv {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || !envNamePattern.MatchString(name) {
			return fmt.Errorf("container environment entry %d has no valid name", i)
		}
	}
	return nil
}

// containerEnvNames returns the distinct names of ContainerEnv, sorted.
// Call it on a validated spec.
func containerEnvNames(env Env) []string {
	names := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// dockerRunArgs returns the arguments of `docker run` for s, after the
// program name (docs/dev/design/m1-hub/ §5): attached, removed when it ends,
// never pulled, labels and -e names sorted, published on 127.0.0.1 only.
// Call it on a validated spec.
func dockerRunArgs(s DockerSpec) []string {
	args := []string{"run", "--rm", "--pull=never", "--name", s.Name}
	keys := make([]string, 0, len(s.Labels))
	for key := range s.Labels {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		args = append(args, "--label", key+"="+s.Labels[key])
	}
	args = append(args, "-p", dockerLoopback+"::"+strconv.Itoa(s.ContainerPort))
	for _, name := range containerEnvNames(s.ContainerEnv) {
		args = append(args, "-e", name)
	}
	args = append(args, s.Image)
	return append(args, s.Args...)
}

// dockerRunEnv returns the environment of the `docker run` process: cli with
// the variables of container on top. A name of container replaces every
// entry of that name in cli; when container has a name twice, the later
// entry wins. Never nil. Call it on a validated container.
func dockerRunEnv(cli, container Env) []string {
	values := map[string]string{}
	for _, entry := range container {
		name, _, _ := strings.Cut(entry, "=")
		values[name] = entry
	}
	env := make([]string, 0, len(cli)+len(values))
	for _, entry := range cli {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := values[name]; !replaced {
			env = append(env, entry)
		}
	}
	for _, name := range containerEnvNames(container) {
		env = append(env, values[name])
	}
	return env
}

// CheckDockerImage runs `docker image inspect` to make sure that the image
// of s is present locally (StartDocker never pulls). It uses only DockerPath,
// CLIEnv and Image of s.
//
// Every failure is a *StartError with StagePreflight: an invalid spec, a
// docker command that cannot be started, a non-zero exit (no such image, or
// no daemon: Docker answers both with exit code 1), and the end of ctx, in
// which case the error also wraps ctx.Err(). The messages carry the exit
// code but never the output of docker.
func CheckDockerImage(ctx context.Context, s DockerSpec) error {
	preflight := func(err error) error { return &StartError{Stage: StagePreflight, Err: err} }
	if err := s.validateCLI(); err != nil {
		return preflight(err)
	}
	if err := ctx.Err(); err != nil {
		return preflight(fmt.Errorf("docker image inspect was canceled: %w", err))
	}
	cli := dockerCLI{path: s.DockerPath, env: s.CLIEnv, kill: syscall.Kill, log: slog.New(slog.DiscardHandler)}
	res := cli.run(ctx, DockerCommandTimeout, 0, "image", "inspect", s.Image)
	if err := ctx.Err(); err != nil {
		return preflight(fmt.Errorf("docker image inspect was canceled: %w", err))
	}
	if !res.ok() {
		return preflight(res.failure("docker image inspect"))
	}
	return nil
}

// DockerPS runs `docker ps <args>` for the operation commands (doctor;
// docs/dev/design/m3-lifecycle/ §5.4, §7.5) and returns its output: the docker
// command at dockerPath (absolute; not looked up), with env as its whole
// environment (nil: empty), in its own process group, for at most
// DockerCommandTimeout and as long as ctx lasts; then the group gets SIGKILL,
// as for the other short docker commands. It runs only the subcommand ps:
// args come after it. stderr is discarded, and at most keep bytes of stdout
// are kept.
//
// The error says, in fixed words and the exit code, why there is no output
// to use: an invalid docker path, a command that could not be started (it
// wraps the error of the start, without the path), a non-zero exit, the end
// of the time limit, the end of ctx, an output that was not read to its end
// (exit code 0, but stdout still held open when the wait gave up on it), or
// an output longer than keep. It never
// holds the output of docker.
func DockerPS(ctx context.Context, dockerPath string, env Env, keep int, args ...string) ([]byte, error) {
	switch {
	case dockerPath == "":
		return nil, errors.New("docker path is empty")
	case !filepath.IsAbs(dockerPath):
		return nil, errors.New("docker path is not absolute")
	case keep < 1:
		return nil, errors.New("the output limit is not positive")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("docker ps was canceled: %w", err)
	}
	cli := dockerCLI{path: dockerPath, env: env, kill: syscall.Kill, log: slog.New(slog.DiscardHandler)}
	res := cli.run(ctx, DockerCommandTimeout, keep, append([]string{"ps"}, args...)...)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("docker ps was canceled: %w", err)
	}
	if !res.ok() {
		return nil, res.failure("docker ps")
	}
	if res.waitErr != nil {
		// Exit code 0, but stdout was not read to its end (something kept
		// it open past WaitDelay): what was kept may be a part of the list.
		return nil, errors.New("the output of docker ps was not read to its end")
	}
	if res.overflow {
		return nil, fmt.Errorf("the output of docker ps is longer than %d bytes", keep)
	}
	return res.stdout, nil
}

// StartDocker starts the container of s with an attached `docker run`, finds
// the published port with `docker port`, and returns once the upstream is
// ready. ReadyTimeout covers both: the wait for the port and the wait for
// readiness.
//
// ctx limits only the start and the wait for readiness. After StartDocker
// has returned, ending ctx does nothing to the container. If ctx ends during
// the start, the container is removed and the error wraps ctx.Err().
//
// An invalid spec or invalid options, a docker command that cannot be
// started, and a `docker run` that exits with code 125 (docker itself failed,
// for example the image is missing) are a *StartError with StageSpawn. A
// `docker run` that exits otherwise before the upstream is ready is
// StageExited. In both cases Err is the *ExitError. `docker port` reporting
// anything but one address on 127.0.0.1 is StagePort, and so is no port
// within ReadyTimeout; no ready response is StageReady. An error of
// Options.OnSpawn, which is called with the pid of the `docker run` CLI right
// after its start and before the wait for the port, is StageRecord, and the
// cleanup removes the container all the same. Whenever StartDocker
// returns an error, it has removed the container first (the same cleanup as
// Stop); if it could not confirm that, the error also wraps ErrLeftBehind and
// names the container.
func StartDocker(ctx context.Context, s DockerSpec, o Options) (Upstream, error) {
	return startDocker(ctx, s, o, defaultDockerHooks)
}

func startDocker(ctx context.Context, s DockerSpec, o Options, hooks dockerHooks) (Upstream, error) {
	if err := o.validate(); err != nil {
		return nil, &StartError{Stage: StageSpawn, Err: err}
	}
	if err := s.validate(); err != nil {
		return nil, &StartError{Stage: StageSpawn, Err: err}
	}
	if err := ctx.Err(); err != nil {
		return nil, startCanceled(err)
	}
	log := o.logger()
	started := time.Now()

	// Built by hand, like the exec upstream: nothing is looked up, and ctx
	// must not kill the CLI after the start.
	cmd := &exec.Cmd{
		Path: s.DockerPath,
		Args: append([]string{s.DockerPath}, dockerRunArgs(s)...),
		Env:  dockerRunEnv(s.CLIEnv, s.ContainerEnv),
		// Its own process group, like every child of the hub (§2.1).
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true},
		WaitDelay:   waitDelay,
	}
	if o.Output != nil {
		output := &outputWriter{w: o.Output}
		cmd.Stdout = output
		cmd.Stderr = output
	}
	if err := cmd.Start(); err != nil {
		log.Debug("docker run could not be started", "docker", s.DockerPath, "error", spawnError(err).Error())
		return nil, &StartError{Stage: StageSpawn, Err: spawnError(err)}
	}

	u := &dockerUpstream{
		name:          s.Name,
		containerPort: s.ContainerPort,
		pid:           cmd.Process.Pid,
		cmd:           cmd,
		cli:           dockerCLI{path: s.DockerPath, env: s.CLIEnv, kill: hooks.kill, log: log},
		log:           log,
		grace:         o.stopGrace(),
		hooks:         hooks,
		done:          make(chan struct{}),
		stopDone:      make(chan struct{}),
		force:         make(chan struct{}),
	}
	go u.wait()
	log.Info("docker run started", "docker", s.DockerPath, "container", s.Name, "pid", u.pid,
		"container_port", s.ContainerPort, "env", containerEnvNames(s.ContainerEnv))

	// Before the wait for the port and for ready, and whatever ctx says: a
	// caller that cannot record the CLI must not have the container running
	// unrecorded (StageRecord).
	startErr := o.spawned(SpawnInfo{PID: u.pid}, log)
	deadline := started.Add(o.ReadyTimeout)
	var port int
	if startErr == nil {
		port, startErr = u.waitPort(ctx, deadline)
	}
	if startErr == nil {
		u.url = *loopbackURL(port)
		target := readyTarget(&u.url, o.ReadyPath)
		outcome, readyErr := waitReady(ctx, target, o.ReadyAnyStatus, time.Until(deadline), u.done)
		switch outcome {
		case readyOK:
			log.Info("upstream is ready", "container", s.Name, "port", port, "elapsed", time.Since(started))
			return u, nil
		case readyExited:
			startErr = u.exitedError()
		case readyCanceled:
			startErr = startCanceled(readyErr)
		default:
			startErr = &StartError{Stage: StageReady, Err: errors.New("no ready response before the ready timeout (last attempt: " + readyErr.Error() + ")")}
		}
	}

	// Never return an error with the container still there. The cleanup has
	// its own time limits, apart from ctx.
	if err := u.Stop(context.Background()); err != nil {
		return nil, errors.Join(startErr, err)
	}
	return nil, startErr
}

// dockerUpstream is the Upstream of StartDocker.
type dockerUpstream struct {
	url           url.URL // set before StartDocker returns it
	name          string  // of the container
	containerPort int
	pid           int // of the `docker run` CLI; also the id of its process group
	cmd           *exec.Cmd
	cli           dockerCLI
	log           *slog.Logger
	grace         time.Duration
	hooks         dockerHooks

	done chan struct{} // closed by wait

	mu sync.Mutex
	// stopFirst: Stop was called before done closed. Decided under mu,
	// together with closing done, so that Err has one answer.
	stopFirst bool
	// exitErr is the value of Err, set when done closes.
	exitErr error

	stopOnce  sync.Once
	stopDone  chan struct{} // closed when the first Stop has finished
	stopErr   error         // result of the first Stop; read after stopDone
	force     chan struct{} // closed when a caller of Stop ran out of time
	forceOnce sync.Once
}

func (u *dockerUpstream) URL() *url.URL {
	copied := u.url
	return &copied
}

func (u *dockerUpstream) Done() <-chan struct{} { return u.done }

// Dial is a plain dial to the published port, limited by ctx and
// dialTimeout. There is no owner check for docker: the host port is held by
// the side of Docker, not by the process group of the CLI (spec §10 D53;
// docs/dev/design/m2-owner-check/ §5.5).
func (u *dockerUpstream) Dial(ctx context.Context) (net.Conn, error) {
	dialer := net.Dialer{Timeout: dialTimeout}
	return dialer.DialContext(ctx, "tcp4", u.url.Host)
}

func (u *dockerUpstream) Err() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.exitErr
}

// wait reaps the `docker run` CLI and closes done, like execUpstream.wait.
func (u *dockerUpstream) wait() {
	waitErr := u.cmd.Wait()
	exitErr := exitErrorFromState(u.cmd.ProcessState)

	u.mu.Lock()
	requested := u.stopFirst
	if !requested {
		u.exitErr = exitErr
	}
	close(u.done)
	u.mu.Unlock()

	if errors.Is(waitErr, exec.ErrWaitDelay) {
		u.log.Warn("upstream output was cut off: another process kept it open after docker run exited", "container", u.name, "pid", u.pid)
	}
	level := slog.LevelWarn
	if requested {
		level = slog.LevelInfo
	}
	u.log.Log(context.Background(), level, "docker run exited",
		"container", u.name, "pid", u.pid, "code", exitErr.Code, "signal", exitErr.Signal, "requested", requested)
}

// exitedError is the error of a start during which `docker run` exited. Call
// it only after done has closed and before Stop.
func (u *dockerUpstream) exitedError() error {
	err := u.Err()
	var exitErr *ExitError
	if errors.As(err, &exitErr) && exitErr.Code == dockerRunFailed {
		return &StartError{Stage: StageSpawn, Err: err}
	}
	return &StartError{Stage: StageExited, Err: err}
}

// waitPort calls `docker port` until it reports the published port. A
// non-zero exit means that the container does not exist yet (or the daemon
// does not answer), and is tried again until deadline. An exit code of 0
// with anything but one address on 127.0.0.1 fails at once: waiting does not
// change how the port was published.
func (u *dockerUpstream) waitPort(ctx context.Context, deadline time.Time) (int, error) {
	portArg := strconv.Itoa(u.containerPort) + "/tcp"
	last := "none was made"
	pause := time.NewTimer(0)
	defer pause.Stop()
	<-pause.C
	for {
		if err := ctx.Err(); err != nil {
			return 0, startCanceled(err)
		}
		if isClosed(u.done) {
			return 0, u.exitedError()
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return 0, &StartError{Stage: StagePort, Err: errors.New("docker port did not report the published port before the ready timeout (last attempt: " + last + ")")}
		}
		res := u.cli.run(ctx, min(remaining, DockerCommandTimeout), dockerPortOutputLimit, "port", u.name, portArg)
		if err := ctx.Err(); err != nil {
			return 0, startCanceled(err)
		}
		if res.ok() {
			if port, ok := parseDockerPort(res.stdout, res.overflow); ok {
				u.log.Debug("docker port reported the published port", "container", u.name, "port", port)
				return port, nil
			}
			u.log.Warn("docker port did not report exactly one address on "+dockerLoopback, "container", u.name)
			return 0, &StartError{Stage: StagePort, Err: errors.New("docker port did not report exactly one address on " + dockerLoopback)}
		}
		last = res.failure("docker port").Error()
		u.log.Debug("docker port has no port yet", "container", u.name, "result", last)

		remaining = time.Until(deadline)
		if remaining <= 0 {
			continue
		}
		pause.Reset(min(remaining, dockerPortInterval))
		select {
		case <-ctx.Done():
			return 0, startCanceled(ctx.Err())
		case <-u.done:
		case <-pause.C:
		}
	}
}

// parseDockerPort reads the output of `docker port <name> <port>/tcp`: one
// line "127.0.0.1:<port>".
func parseDockerPort(out []byte, overflow bool) (int, bool) {
	if overflow {
		return 0, false
	}
	line, ok := strings.CutSuffix(string(out), "\n")
	if !ok || strings.ContainsAny(line, "\r\n") {
		return 0, false
	}
	host, portText, err := net.SplitHostPort(line)
	if err != nil || host != dockerLoopback {
		return 0, false
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != portText {
		return 0, false
	}
	return port, true
}

func (u *dockerUpstream) Stop(ctx context.Context) error {
	if ctx.Err() != nil {
		// Before the cleanup starts, so that it does not begin with a
		// graceful docker stop that nobody can wait for.
		u.forceOnce.Do(func() { close(u.force) })
	}
	u.stopOnce.Do(func() {
		u.mu.Lock()
		running := !isClosed(u.done)
		u.stopFirst = running
		u.mu.Unlock()
		go func() {
			u.stopErr = u.terminate(running)
			close(u.stopDone)
		}()
	})
	select {
	case <-u.stopDone:
	case <-ctx.Done():
		// This caller cannot wait any longer: go to the forced stop. The
		// result still comes only after the confirmation.
		u.forceOnce.Do(func() { close(u.force) })
		<-u.stopDone
	}
	return u.stopErr
}

// terminate stops the container and confirms that it is gone. running says
// whether `docker run` was still running when Stop was called.
//
// The steps (docs/dev/design/m1-hub/ §2.4, §5): `docker stop -t <seconds>`
// unless the caller has run out of time; then, until `docker run` has
// exited, `docker rm -f` again and again (the container may be created only
// after a first `rm -f` found nothing); SIGKILL to the CLI if it still does
// not exit; and on every path, a last `docker rm -f` whose exit code 0 is
// the confirmation that no container of that name is left. All of it ends
// within StopGrace + DockerCleanupMargin (see there).
func (u *dockerUpstream) terminate(running bool) error {
	deadline := time.Now().Add(u.grace + u.hooks.cleanupMargin)
	// The steps before the confirmation end here, so that it keeps its time.
	steps := deadline.Add(-u.hooks.confirmReserve)
	if running {
		u.log.Info("stopping upstream container", "container", u.name, "pid", u.pid)
		stopped := false
		if !isClosed(u.force) {
			stopped = u.dockerStop(steps)
		}
		u.awaitRunExit(stopped, steps)
		if !isClosed(u.done) {
			u.log.Warn("docker run did not exit; sending SIGKILL to its process group", "container", u.name, "pid", u.pid)
			u.group().signal(syscall.SIGKILL)
			// The floor comes out of the reserve of the final rm -f.
			wait := min(u.hooks.killWait, max(time.Until(steps), dockerKillWaitFloor))
			limit := time.NewTimer(wait)
			defer limit.Stop()
			select {
			case <-u.done:
			case <-limit.C:
				// The container may still be removed: rm -f on every path.
				return errors.Join(
					u.leftBehind("docker run (pid "+strconv.Itoa(u.pid)+") did not exit after SIGKILL"),
					u.confirmRemoved(deadline))
			}
		}
	}
	return u.confirmRemoved(deadline)
}

// group returns the process group of the `docker run` CLI.
func (u *dockerUpstream) group() processGroup {
	return processGroup{pid: u.pid, process: u.cmd.Process, kill: u.hooks.kill, log: u.log}
}

// dockerStopSeconds is the -t of `docker stop`: StopGrace rounded up to whole
// seconds, at least 1.
func dockerStopSeconds(grace time.Duration) int {
	return max(1, int((grace+time.Second-1)/time.Second))
}

// dockerStop runs `docker stop -t <seconds> <name>`, ending by until at the
// latest, and reports whether it exited with code 0. A caller of Stop that
// runs out of time aborts it.
func (u *dockerUpstream) dockerStop(until time.Time) bool {
	limit := min(u.grace+DockerCommandTimeout, time.Until(until))
	if limit <= 0 {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-u.force:
			cancel()
		case <-ctx.Done():
		}
	}()
	res := u.cli.run(ctx, limit, 0, "stop", "-t", strconv.Itoa(dockerStopSeconds(u.grace)), u.name)
	if !res.ok() {
		u.log.Warn("docker stop failed; removing the container", "container", u.name, "result", res.failure("docker stop").Error())
		return false
	}
	return true
}

// awaitRunExit waits until `docker run` has exited, calling `docker rm -f`
// meanwhile, for at most hooks.runExitWait and not past until. After a
// `docker stop` that succeeded, the CLI gets a moment to exit before the
// first `rm -f`.
func (u *dockerUpstream) awaitRunExit(stopped bool, until time.Time) {
	wait := min(u.hooks.runExitWait, time.Until(until))
	if wait <= 0 {
		return
	}
	end := time.Now().Add(wait)
	limit := time.NewTimer(wait)
	defer limit.Stop()
	pause := time.NewTimer(u.hooks.rmPause)
	defer pause.Stop()
	if stopped {
		select {
		case <-u.done:
			return
		case <-limit.C:
			return
		case <-pause.C:
		}
	}
	for !isClosed(u.done) {
		remaining := time.Until(end)
		if remaining <= 0 {
			return
		}
		res := u.cli.run(context.Background(), min(DockerCommandTimeout, remaining), 0, "rm", "-f", u.name)
		u.log.Debug("attempted to remove the container while docker run is still running", "container", u.name, "result", res.failure("docker rm -f").Error())
		pause.Reset(u.hooks.rmPause)
		select {
		case <-u.done:
			return
		case <-limit.C:
			return
		case <-pause.C:
		}
	}
}

// confirmRemoved runs `docker rm -f <name>` until it exits with code 0, the
// confirmation that no container of that name is left (Docker answers 0 also
// for a name that does not exist), at most hooks.rmAttempts times and not
// past deadline.
func (u *dockerUpstream) confirmRemoved(deadline time.Time) error {
	last := "none could run before the cleanup deadline"
	for attempt := 1; attempt <= u.hooks.rmAttempts; attempt++ {
		if attempt > 1 {
			if time.Until(deadline) <= u.hooks.rmPause {
				break
			}
			time.Sleep(u.hooks.rmPause)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		res := u.cli.run(context.Background(), min(DockerCommandTimeout, remaining), 0, "rm", "-f", u.name)
		if res.ok() {
			u.log.Info("upstream container is gone", "container", u.name)
			return nil
		}
		last = res.failure("docker rm -f").Error()
		u.log.Warn("docker rm -f did not confirm that the container is gone", "container", u.name, "attempt", attempt, "result", last)
	}
	return u.leftBehind("docker rm -f did not confirm that it is gone (last attempt: " + last + ")")
}

// leftBehind builds the error of a cleanup that could not confirm that the
// container is gone. The name tells the user what to look for.
func (u *dockerUpstream) leftBehind(what string) error {
	return fmt.Errorf("upstream container %s: %s: %w", u.name, what, ErrLeftBehind)
}

// dockerCLI runs the short docker commands (port, stop, rm, image inspect).
// They get CLIEnv only, never the variables of the container, and their
// output never reaches Options.Output, a log or an error: only the exit code
// does.
type dockerCLI struct {
	path string
	env  Env
	kill func(pid int, sig syscall.Signal) error
	log  *slog.Logger
}

// cliResult is how one docker command ended.
type cliResult struct {
	// code is the exit code; -1 when a signal ended the command or it did
	// not run to its end.
	code int
	// err is set when the command could not be started (the error of the
	// start, without the path) or did not end within its limit or its ctx
	// (the error of the ctx).
	err error
	// stdout is what was kept of the output, if it was asked for; overflow
	// says that there was more.
	stdout   []byte
	overflow bool
	// waitErr is the error of the wait, for a command that ran to its end.
	// With exit code 0 it is set only when stdout was not read to its end
	// (exec.ErrWaitDelay: something else still held it when WaitDelay
	// ended). Only DockerPS looks at it.
	waitErr error
}

// ok reports whether the command ran to its end with exit code 0.
func (r cliResult) ok() bool { return r.err == nil && r.code == 0 }

// failure describes a result that is not ok, in fixed words and the exit
// code. what names the command. Only the error of a start is wrapped: a
// command that ran out of its own time limit must not look like the end of
// the caller's ctx, which the callers check and wrap themselves.
func (r cliResult) failure(what string) error {
	switch {
	case r.err == nil:
		return errors.New(what + " exited with code " + strconv.Itoa(r.code))
	case errors.Is(r.err, context.DeadlineExceeded):
		return errors.New(what + " did not finish in time")
	case errors.Is(r.err, context.Canceled):
		return errors.New(what + " was canceled")
	default:
		return fmt.Errorf("%s could not be started: %w", what, r.err)
	}
}

// run runs `docker <args>` in its own process group and waits for it, for at
// most limit and as long as ctx lasts; then the group gets SIGKILL. keep is
// how much of stdout to keep (0: none). stderr is discarded.
func (c dockerCLI) run(ctx context.Context, limit time.Duration, keep int, args ...string) cliResult {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := &exec.Cmd{
		Path:        c.path,
		Args:        append([]string{c.path}, args...),
		Env:         append([]string{}, c.env...),
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true},
		WaitDelay:   waitDelay,
	}
	var stdout *boundedBuffer
	if keep > 0 {
		stdout = &boundedBuffer{limit: keep}
		cmd.Stdout = stdout
	}
	if err := cmd.Start(); err != nil {
		return cliResult{code: -1, err: spawnError(err)}
	}
	waited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait() // the exit is read from ProcessState
		close(waited)
	}()
	select {
	case <-waited:
	case <-ctx.Done():
		processGroup{pid: cmd.Process.Pid, process: cmd.Process, kill: c.kill, log: c.log}.signal(syscall.SIGKILL)
		<-waited
		return cliResult{code: -1, err: ctx.Err()}
	}
	res := cliResult{code: exitErrorFromState(cmd.ProcessState).Code, waitErr: waitErr}
	if stdout != nil {
		res.stdout, res.overflow = stdout.buf, stdout.overflow
	}
	return res
}

// boundedBuffer keeps the first limit bytes written to it and notes whether
// there were more. It never fails a write, so the command is not cut off.
type boundedBuffer struct {
	limit    int
	buf      []byte
	overflow bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	kept := p
	if room := b.limit - len(b.buf); len(kept) > room {
		b.overflow = true
		kept = kept[:max(room, 0)]
	}
	b.buf = append(b.buf, kept...)
	return len(p), nil
}
