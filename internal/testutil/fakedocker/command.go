package fakedocker

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

// ChildArg is the first argument that makes a test binary act as the fake
// docker instead of running tests (see [RunIfChild]). The shim passes it.
const ChildArg = "fake-docker"

const defaultMaxLifetime = 10 * time.Minute

// defaultStopTimeout is what `docker stop` waits without -t, like Docker.
const defaultStopTimeout = 10 * time.Second

// upstreamDefaultPort is the port the upstream listens on without --port,
// like github-mcp-server and the fake upstream.
const upstreamDefaultPort = 8082

// Messages of the simulated docker failures. They are approximations of what
// the real CLI prints; nothing should depend on the wording.
const (
	msgDaemonDown = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"
	msgDaemon     = "Error response from daemon: "
)

// Fields of a call log line (see record).
const (
	callLogEnvMarker = "%env"
	envSet           = "set"
	envUnset         = "unset"
)

// runUsage is the only shape of `docker run` that the fake accepts.
const runUsage = "docker run --rm --pull=never --name <name> [--label <key>=<value>]... -p 127.0.0.1::<port> [-e <NAME>]... <image> [<arg>...]"

// childHookInstalled records that RunIfChild ran in this process.
var childHookInstalled bool

// RunIfChild turns the current process into the fake docker when it was
// started with [ChildArg] as its first argument, and never returns in that
// case. Otherwise it does nothing. Call it at the top of TestMain in every
// test package that uses the fake; the order with fakeupstream.RunIfChild
// does not matter.
//
// It also takes the role of the container process that `docker run` starts
// (containerArg), which is not a docker command and is not recorded.
func RunIfChild() {
	childHookInstalled = true
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case ChildArg:
			os.Exit(Main(os.Args[2:], os.Stdout, os.Stderr))
		case containerArg:
			os.Exit(containerMain(os.Stdin, os.Stderr))
		}
	}
}

// Main runs the fake docker as a command and returns its exit code. args are
// the arguments after [ChildArg], that is, what follows `docker` on the
// command line. The settings come from the FAKE_DOCKER_* environment
// variables.
//
// The order is fixed: record the call, check the settings, check the command
// line, and only then simulate a failure or do the work. A command line that
// the hub must not build is therefore reported with [ExitMockMisuse] even
// when a failure is selected.
func Main(args []string, stdout, stderr io.Writer) int {
	misuse := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "docker mock: "+format+"\n", a...)
		return ExitMockMisuse
	}

	// Parsing has no side effects. It comes first only because the record of
	// `docker run` says which -e names were set.
	var (
		run    runSpec
		runErr error
	)
	isRun := len(args) > 0 && args[0] == "run"
	if isRun {
		run, runErr = parseRun(args[1:])
	}
	if err := record(args, isRun && runErr == nil, run.envNames); err != nil {
		return misuse("cannot append to %s: %v", EnvCallLog, err)
	}

	s, err := readSettings()
	if err != nil {
		return misuse("%v", err)
	}
	if len(args) == 0 {
		return misuse("no command given (supported: run, port, stop, rm -f, image inspect, ps)")
	}
	switch args[0] {
	case "run":
		if runErr != nil {
			return misuse("docker run: %v; the only accepted form is: %s", runErr, runUsage)
		}
		return cmdRun(run, s, stderr)
	case "ps":
		return cmdPs(args[1:], s, stdout, stderr, misuse)
	case "port":
		return cmdPort(args[1:], s, stdout, stderr, misuse)
	case "stop":
		return cmdStop(args[1:], s, stdout, stderr, misuse)
	case "rm":
		return cmdRm(args[1:], s, stdout, stderr, misuse)
	case "image":
		return cmdImage(args[1:], s, stdout, stderr, misuse)
	default:
		return misuse("unsupported command: %s (supported: run, port, stop, rm -f, image inspect, ps)", args[0])
	}
}

type misuseFunc func(format string, a ...any) int

// settings are the FAKE_DOCKER_* variables of one invocation.
type settings struct {
	stateDir    string
	fails       map[FailKind]bool
	crash       bool
	crashAfter  time.Duration
	readyDelay  time.Duration
	maxLifetime time.Duration
	pauseDir    string // EnvPauseBeforeGoAhead; "" when not set
}

func readSettings() (settings, error) {
	s := settings{fails: map[FailKind]bool{}, maxLifetime: defaultMaxLifetime}

	s.stateDir = os.Getenv(EnvState)
	if !filepath.IsAbs(s.stateDir) {
		return s, fmt.Errorf("%s must be the absolute path of a directory (use fakedocker.New and its Env)", EnvState)
	}
	if info, err := os.Stat(s.stateDir); err != nil || !info.IsDir() {
		return s, fmt.Errorf("%s is not a directory: %s", EnvState, s.stateDir)
	}

	if value := os.Getenv(EnvFail); value != "" {
		for _, item := range strings.Split(value, ",") {
			name, param, hasParam := strings.Cut(item, "=")
			switch {
			case name == failCrashAfter:
				d, err := time.ParseDuration(param)
				if !hasParam || err != nil || d <= 0 {
					return s, fmt.Errorf("invalid %s: %s needs a positive duration, as in %s=200ms", EnvFail, failCrashAfter, failCrashAfter)
				}
				s.crash, s.crashAfter = true, d
			case !hasParam && slices.Contains(failKinds, FailKind(name)):
				s.fails[FailKind(name)] = true
			default:
				return s, fmt.Errorf("invalid %s: unknown failure %q", EnvFail, item)
			}
		}
	}

	if value, ok := os.LookupEnv(EnvReadyDelay); ok {
		d, err := time.ParseDuration(value)
		if err != nil || d < 0 {
			return s, fmt.Errorf("invalid %s: %q is not a duration such as 300ms", EnvReadyDelay, value)
		}
		s.readyDelay = d
	}
	if value, ok := os.LookupEnv(EnvMaxLifetime); ok {
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return s, fmt.Errorf("invalid %s: %q is not a positive duration such as 10m (the limit cannot be turned off)", EnvMaxLifetime, value)
		}
		s.maxLifetime = d
	}
	if value, ok := os.LookupEnv(EnvPauseBeforeGoAhead); ok && !filepath.IsAbs(value) {
		return s, fmt.Errorf("%s must be the absolute path of a directory", EnvPauseBeforeGoAhead)
	}
	s.pauseDir = os.Getenv(EnvPauseBeforeGoAhead)
	return s, nil
}

// callLogEscaper keeps one call on one line with tab-separated arguments, in
// the same way as the op mock.
var callLogEscaper = strings.NewReplacer("%", "%25", "\t", "%09", "\n", "%0A", "\r", "%0D")

// record appends one line for this invocation to the call log, if there is
// one: "docker" and the arguments, separated by tabs. For a `docker run` that
// was accepted, the field "%env" follows, and then one "NAME=set" or
// "NAME=unset" for every -e NAME. An argument can never be "%env", because
// "%" is always written as "%25". The line is written with one append, before
// anything else happens, so that concurrent calls stay intact and a caller
// can see a call while the fake is still working.
func record(args []string, withEnv bool, envNames []string) error {
	path := os.Getenv(EnvCallLog)
	if path == "" {
		return nil
	}
	var line strings.Builder
	line.WriteString("docker")
	for _, arg := range redactEnvValues(args) {
		line.WriteByte('\t')
		line.WriteString(callLogEscaper.Replace(arg))
	}
	if withEnv {
		line.WriteString("\t" + callLogEnvMarker)
		for _, name := range envNames {
			state := envUnset
			if _, ok := os.LookupEnv(name); ok {
				state = envSet
			}
			line.WriteString("\t" + name + "=" + state)
		}
	}
	line.WriteByte('\n')

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line.String())
	return errors.Join(err, f.Close())
}

// redactEnvValues returns the arguments for the call log. The hub must pass
// environment variables by name (-e NAME). If it passes -e NAME=value by
// mistake, the fake rejects the command line, and the record keeps the name
// but not the value: values are treated as secrets even in tests.
func redactEnvValues(args []string) []string {
	if len(args) == 0 || args[0] != "run" {
		return args
	}
	out := make([]string, len(args))
	copy(out, args)
	redact := func(s string) string {
		if name, _, ok := strings.Cut(s, "="); ok {
			return name + "=[REDACTED]"
		}
		return s
	}
	for i := 1; i < len(out); i++ {
		arg := out[i]
		switch {
		case arg == "-e" || arg == "--env":
			if i+1 < len(out) {
				out[i+1] = redact(out[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--env="):
			out[i] = "--env=" + redact(strings.TrimPrefix(arg, "--env="))
		case strings.HasPrefix(arg, "-e") && !strings.HasPrefix(arg, "--"):
			out[i] = "-e" + redact(arg[2:])
		}
	}
	return out
}

// runSpec is an accepted `docker run` command line.
type runSpec struct {
	name          string
	labels        map[string]string // from --label; a later key wins, as with Docker
	containerPort int
	envNames      []string
	image         string
	upstreamArgs  []string
}

var (
	envName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	publishSpec = regexp.MustCompile(`^127\.0\.0\.1::([0-9]{1,5})$`)
)

// parseRun checks the arguments after `docker run` against runUsage. The
// flags may come in any order, but only in the spelling shown there. The
// errors never contain the value of a -e argument.
func parseRun(args []string) (runSpec, error) {
	var (
		spec                  runSpec
		rm, pull, name, pport bool
	)
	next := func(i int, flag string) (string, error) {
		if i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", flag)
		}
		return args[i+1], nil
	}
	i := 0
loop:
	for ; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--rm":
			rm = true
		case arg == "--pull=never":
			pull = true
		case arg == "--name":
			value, err := next(i, arg)
			if err != nil {
				return spec, err
			}
			if name {
				return spec, errors.New("--name is given twice")
			}
			if !containerName.MatchString(value) {
				return spec, errors.New("--name is not a valid container name")
			}
			spec.name, name = value, true
			i++
		case arg == "--label":
			value, err := next(i, arg)
			if err != nil {
				return spec, err
			}
			key, labelValue, ok := strings.Cut(value, "=")
			if !ok || key == "" {
				return spec, errors.New("--label must have the form <key>=<value>")
			}
			if spec.labels == nil {
				spec.labels = map[string]string{}
			}
			spec.labels[key] = labelValue
			i++
		case arg == "-p":
			value, err := next(i, arg)
			if err != nil {
				return spec, err
			}
			if pport {
				return spec, errors.New("-p is given twice")
			}
			match := publishSpec.FindStringSubmatch(value)
			if match == nil {
				return spec, errors.New("-p must publish on loopback with a port chosen by docker, as in 127.0.0.1::8082")
			}
			port, err := strconv.Atoi(match[1])
			if err != nil || port < 1 || port > 65535 {
				return spec, errors.New("-p has a container port outside 1-65535")
			}
			spec.containerPort, pport = port, true
			i++
		case arg == "-e":
			value, err := next(i, arg)
			if err != nil {
				return spec, err
			}
			if strings.Contains(value, "=") {
				return spec, errors.New("-e NAME=value puts a value on the command line; pass -e NAME and set the variable in the environment of the docker command")
			}
			if !envName.MatchString(value) {
				return spec, errors.New("-e needs the name of an environment variable")
			}
			spec.envNames = append(spec.envNames, value)
			i++
		case arg == "-d" || arg == "--detach":
			return spec, errors.New("-d is not allowed: the container must stay attached")
		case arg == "-i" || arg == "-t" || arg == "-it" || arg == "-ti" || arg == "--interactive" || arg == "--tty":
			return spec, fmt.Errorf("%s is not allowed: no stdin and no terminal", arg)
		case strings.HasPrefix(arg, "-"):
			// Only the name of the flag: what follows "=" could be a value.
			flagName, _, _ := strings.Cut(arg, "=")
			return spec, fmt.Errorf("unsupported flag or spelling: %s", flagName)
		default:
			spec.image = arg
			spec.upstreamArgs = args[i+1:]
			break loop
		}
	}
	switch {
	case !rm:
		return spec, errors.New("--rm is missing")
	case !pull:
		return spec, errors.New("--pull=never is missing")
	case !name:
		return spec, errors.New("--name is missing")
	case !pport:
		return spec, errors.New("-p is missing")
	case spec.image == "":
		return spec, errors.New("the image is missing")
	case strings.ContainsAny(spec.image, " \t\r\n"):
		return spec, errors.New("the image contains white space")
	}
	return spec, nil
}

// checkUpstreamArgs reads the arguments after the image with the rules of
// fakeupstream.Main, which they copy: the first one is "http", and the only
// flags are --listen-host (a loopback IP address) and --port. Two rules
// differ, because the upstream runs in a container: --listen-host is
// optional, and the port the upstream listens on (--port, or 8082 without
// it) must be the container port of -p.
func checkUpstreamArgs(args []string, containerPort int, stderr io.Writer) bool {
	logf := func(format string, a ...any) {
		fmt.Fprintf(stderr, "fake-upstream: "+format+"\n", a...)
	}
	if len(args) == 0 || args[0] != "http" {
		logf("usage: <image> http [--port <port>]")
		return false
	}
	flags := flag.NewFlagSet("fake-upstream http", flag.ContinueOnError)
	flags.SetOutput(stderr)
	host := flags.String("listen-host", "", "loopback address to listen on")
	port := flags.Int("port", upstreamDefaultPort, "port to listen on")
	if err := flags.Parse(args[1:]); err != nil {
		return false
	}
	if flags.NArg() > 0 {
		logf("unexpected arguments: %q", flags.Args())
		return false
	}
	ok := true
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "listen-host" {
			if ip := net.ParseIP(*host); ip == nil || !ip.IsLoopback() {
				logf("--listen-host must be a loopback IP address such as 127.0.0.1, got %q", *host)
				ok = false
			}
		}
	})
	// Without --port the upstream listens on its default port, so that is
	// what has to be published.
	if *port != containerPort {
		logf("the upstream listens on port %d, but -p publishes the container port %d", *port, containerPort)
		ok = false
	}
	return ok
}

// cmdRun is `docker run`: the attached CLI. It checks what Docker would
// check before it creates a container, then starts the container as a
// process of its own (startContainer) and watches it: it passes the output of
// the container on to its own stderr, forwards SIGTERM and SIGINT to it, and
// ends when the container ends, the way the container ended. The container
// does not end with the CLI.
func cmdRun(spec runSpec, s settings, stderr io.Writer) int {
	logf := func(format string, a ...any) {
		fmt.Fprintf(stderr, "fake-docker: "+format+"\n", a...)
	}

	// Caught from the start, to be forwarded once the container runs.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	// The CLI outlives the reader of its output (a hub killed with SIGKILL)
	// and keeps watching its container, like the container itself.
	signal.Ignore(syscall.SIGPIPE)

	if s.fails[FailDaemonDown] {
		fmt.Fprintln(stderr, "docker: "+msgDaemonDown)
		return ExitDockerError
	}
	if s.fails[FailImageMissing] {
		fmt.Fprintf(stderr, "docker: %sNo such image: %s\n", msgDaemon, spec.image)
		return ExitRunFailed
	}
	if !checkUpstreamArgs(spec.upstreamArgs, spec.containerPort, stderr) {
		return ExitUpstreamUsage
	}
	// exit_early without a ready delay: gone before the container exists.
	// With a delay, the container exists first (see the loop below).
	if s.fails[FailExitEarly] && s.readyDelay == 0 {
		logf("container %s exits before it is ready (%s=%s)", spec.name, EnvFail, FailExitEarly)
		return ExitDockerError
	}
	return superviseContainer(spec, s, signals, stderr)
}

// serveContainer is the container: it serves the fake upstream until it is
// stopped, crashes on request, or its lifetime ends. It runs in the container
// process (containerMain), which is not the `docker run` CLI. link is how it
// tells the CLI that it exists, and learns that the CLI saw it.
func serveContainer(spec runSpec, cliPID int, s settings, link containerLink, signals <-chan os.Signal, stderr io.Writer) int {
	logf := func(format string, a ...any) {
		fmt.Fprintf(stderr, "fake-docker: "+format+"\n", a...)
	}
	// The limit counts from here, before the state is published and before
	// the handshake, and cannot be turned off (readSettings).
	lifetime := time.After(s.maxLifetime)

	// The environment of the container is what -e names, and nothing else.
	expectedAuthorization := ""
	for _, name := range spec.envNames {
		if name == fakeupstream.EnvExpectedAuthorization {
			expectedAuthorization = os.Getenv(name)
		}
	}

	// The port is bound from the start. Connections are accepted only once
	// Serve runs: until then a client connects (the kernel completes the
	// handshake) but gets no answer.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(stderr, "docker: %s%v\n", msgDaemon, err)
		return ExitRunFailed
	}
	hostPort := listener.Addr().(*net.TCPAddr).Port
	id, err := newContainerID()
	if err != nil {
		_ = listener.Close()
		fmt.Fprintf(stderr, "docker mock: cannot make an id for %s: %v\n", spec.name, err)
		return ExitMockMisuse
	}
	state, err := publishState(s.stateDir, stateRecord{
		Container: Container{
			Name:          spec.name,
			ID:            id,
			PID:           os.Getpid(),
			CLIPID:        cliPID,
			HostPort:      hostPort,
			ContainerPort: spec.containerPort,
			Image:         spec.image,
		},
		Labels: spec.labels,
	})
	if err != nil {
		_ = listener.Close()
		if errors.Is(err, errNameInUse) {
			fmt.Fprintf(stderr, "docker: %sConflict. The container name %q is already in use.\n", msgDaemon, "/"+spec.name)
			return ExitRunFailed
		}
		fmt.Fprintf(stderr, "docker mock: cannot write the state of %s: %v\n", spec.name, err)
		return ExitMockMisuse
	}
	// --rm: whichever way the container ends by itself, it is gone afterwards.
	defer state.remove()

	// The container is visible now. It goes on only once the CLI has seen
	// that: a CLI killed before then would leave a container that nobody
	// started, and that the cleanup of a test could miss.
	switch link.handshake(signals, lifetime) {
	case handshakeCLIGone:
		_ = listener.Close()
		logf("container %s: the docker run CLI ended before it saw the container; the container goes", spec.name)
		return ExitDockerError
	case handshakeSignaled:
		_ = listener.Close()
		logf("container %s stopped", spec.name)
		return 0
	case handshakeExpired:
		_ = listener.Close()
		logf("%s (%v) elapsed before the docker run CLI saw container %s", EnvMaxLifetime, s.maxLifetime, spec.name)
		return ExitLifetime
	}

	upstream := fakeupstream.NewHandler(fakeupstream.Options{
		ExpectedAuthorization: expectedAuthorization,
		Logf: func(format string, a ...any) {
			fmt.Fprintf(stderr, "fake-upstream: "+format+"\n", a...)
		},
	})
	// answered is closed when the handler has answered its first request.
	// That is where the clock of crash_after starts, so that the crash cannot
	// come before the caller has seen the container ready: the readiness
	// check is itself a request.
	var (
		answered     = make(chan struct{})
		answeredOnce sync.Once
	)
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upstream.ServeHTTP(w, r)
			answeredOnce.Do(func() { close(answered) })
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	var (
		serving     bool
		serveErr    = make(chan error, 1)
		ready       <-chan time.Time
		firstAnswer <-chan struct{}
		crash       <-chan time.Time
	)
	if s.crash {
		firstAnswer = answered
	}
	serve := func() {
		serving = true
		go func() { serveErr <- server.Serve(listener) }()
		logf("container %s accepts connections on 127.0.0.1:%d", spec.name, hostPort)
	}
	if s.readyDelay > 0 {
		logf("container %s is not ready for %v (%s)", spec.name, s.readyDelay, EnvReadyDelay)
		ready = time.After(s.readyDelay)
	} else {
		serve()
	}
	closeNow := func() {
		if serving {
			_ = server.Close()
		} else {
			_ = listener.Close()
		}
	}

	for {
		select {
		case <-ready:
			ready = nil
			if s.fails[FailExitEarly] {
				// The container existed and `docker port` worked, but it
				// never accepted a connection.
				closeNow()
				logf("container %s exits before it is ready (%s=%s after %s=%v)", spec.name, EnvFail, FailExitEarly, EnvReadyDelay, s.readyDelay)
				return ExitDockerError
			}
			serve()
		case <-firstAnswer:
			firstAnswer = nil
			crash = time.After(s.crashAfter)
		case <-signals:
			// Like github-mcp-server: stop gracefully, status 0.
			if serving {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				if err := server.Shutdown(ctx); err != nil {
					_ = server.Close()
				}
				cancel()
			} else {
				_ = listener.Close()
			}
			logf("container %s stopped", spec.name)
			return 0
		case <-crash:
			closeNow()
			logf("container %s crashes (%s=%s=%v)", spec.name, EnvFail, failCrashAfter, s.crashAfter)
			return ExitDockerError
		case <-lifetime:
			closeNow()
			logf("%s (%v) elapsed; was container %s left behind by a test?", EnvMaxLifetime, s.maxLifetime, spec.name)
			return ExitLifetime
		case err := <-serveErr:
			closeNow()
			logf("container %s: %v", spec.name, err)
			return ExitDockerError
		}
	}
}

// daemonDown reports the daemon_down failure for the commands other than run.
func daemonDown(s settings, stderr io.Writer) bool {
	if s.fails[FailDaemonDown] {
		fmt.Fprintln(stderr, msgDaemonDown)
		return true
	}
	return false
}

// cmdPort is `docker port <name> <port>/tcp`.
func cmdPort(args []string, s settings, stdout, stderr io.Writer, misuse misuseFunc) int {
	if len(args) != 2 || strings.HasPrefix(args[0], "-") {
		return misuse("docker port: the only accepted form is: docker port <name> <port>/tcp")
	}
	name := args[0]
	portText, ok := strings.CutSuffix(args[1], "/tcp")
	port, err := strconv.Atoi(portText)
	if !ok || err != nil || port < 1 || port > 65535 {
		return misuse("docker port: the only accepted form is: docker port <name> <port>/tcp")
	}
	if daemonDown(s, stderr) {
		return ExitDockerError
	}
	c, lock, err := openContainer(s.stateDir, name)
	if errors.Is(err, errNoSuchContainer) {
		fmt.Fprintf(stderr, "%sNo such container: %s\n", msgDaemon, name)
		return ExitDockerError
	}
	if err != nil {
		return misuse("docker port: %v", err)
	}
	_ = lock.Close()
	if port != c.ContainerPort {
		fmt.Fprintf(stderr, "Error: No public port '%d/tcp' published for %s\n", port, name)
		return ExitDockerError
	}
	switch {
	case s.fails[FailPortMultiline]:
		fmt.Fprintf(stdout, "0.0.0.0:%d\n[::]:%d\n", c.HostPort, c.HostPort)
	case s.fails[FailPortWildcard]:
		fmt.Fprintf(stdout, "0.0.0.0:%d\n", c.HostPort)
	default:
		fmt.Fprintf(stdout, "127.0.0.1:%d\n", c.HostPort)
	}
	return 0
}

// cmdStop is `docker stop [-t <seconds>] <name>`.
func cmdStop(args []string, s settings, stdout, stderr io.Writer, misuse misuseFunc) int {
	const usage = "docker stop: the only accepted form is: docker stop [-t <seconds>] <name>"
	timeout := defaultStopTimeout
	if len(args) == 3 && args[0] == "-t" {
		// The hub rounds its grace period up to whole seconds, at least 1
		// (docs/dev/design/m1-hub/ §5). A 0 would be a rounding mistake.
		seconds, err := strconv.Atoi(args[1])
		if err != nil || seconds < 1 {
			return misuse("docker stop: -t needs a whole number of seconds, 1 or more")
		}
		timeout = time.Duration(seconds) * time.Second
		args = args[2:]
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return misuse(usage)
	}
	name := args[0]
	if daemonDown(s, stderr) {
		return ExitDockerError
	}
	if s.fails[FailStopFails] {
		fmt.Fprintf(stderr, "%scannot stop container: %s (%s=%s)\n", msgDaemon, name, EnvFail, FailStopFails)
		return ExitDockerError
	}
	c, lock, err := openContainer(s.stateDir, name)
	if errors.Is(err, errNoSuchContainer) {
		fmt.Fprintf(stderr, "%sNo such container: %s\n", msgDaemon, name)
		return ExitDockerError
	}
	if err != nil {
		return misuse("docker stop: %v", err)
	}
	defer func() { _ = lock.Close() }()

	if err := signalContainer(c, syscall.SIGTERM); err != nil {
		return misuse("docker stop: %v", err)
	}
	if !waitReleased(lock, timeout) {
		if err := signalContainer(c, syscall.SIGKILL); err != nil {
			return misuse("docker stop: %v", err)
		}
		if !waitReleased(lock, killWait) {
			return misuse("docker stop: the process %d did not exit within %v of SIGKILL", c.PID, killWait)
		}
	}
	// A killed container could not remove its own state.
	removeState(s.stateDir, name, lock)
	fmt.Fprintln(stdout, name)
	return 0
}

// cmdRm is `docker rm -f <name>`. Exit status 0 means that no container with
// that name is left, whether there was one or not.
func cmdRm(args []string, s settings, stdout, stderr io.Writer, misuse misuseFunc) int {
	if len(args) != 2 || args[0] != "-f" || strings.HasPrefix(args[1], "-") {
		return misuse("docker rm: the only accepted form is: docker rm -f <name>")
	}
	name := args[1]
	if daemonDown(s, stderr) {
		return ExitDockerError
	}
	if s.fails[FailRmFails] {
		fmt.Fprintf(stderr, "%scannot remove container: %s (%s=%s)\n", msgDaemon, name, EnvFail, FailRmFails)
		return ExitDockerError
	}
	c, lock, err := openContainer(s.stateDir, name)
	if errors.Is(err, errNoSuchContainer) {
		return 0 // nothing to print, like Docker
	}
	if err != nil {
		return misuse("docker rm: %v", err)
	}
	defer func() { _ = lock.Close() }()

	if err := signalContainer(c, syscall.SIGKILL); err != nil {
		return misuse("docker rm: %v", err)
	}
	if !waitReleased(lock, killWait) {
		return misuse("docker rm: the process %d did not exit within %v of SIGKILL", c.PID, killWait)
	}
	removeState(s.stateDir, name, lock)
	fmt.Fprintln(stdout, name)
	return 0
}

// cmdImage is `docker image inspect <image>`.
func cmdImage(args []string, s settings, stdout, stderr io.Writer, misuse misuseFunc) int {
	if len(args) != 2 || args[0] != "inspect" || args[1] == "" || strings.HasPrefix(args[1], "-") {
		return misuse("docker image: the only accepted form is: docker image inspect <image>")
	}
	image := args[1]
	if daemonDown(s, stderr) {
		return ExitDockerError
	}
	if s.fails[FailImageMissing] {
		fmt.Fprintln(stdout, "[]")
		fmt.Fprintf(stderr, "%sNo such image: %s\n", msgDaemon, image)
		return ExitDockerError
	}
	// Enough to look like the real output; nothing should parse it.
	fmt.Fprintf(stdout, "[\n    {\n        \"Id\": \"sha256:fake\",\n        \"RepoTags\": [],\n        \"Comment\": \"fakedocker\"\n    }\n]\n")
	return 0
}
