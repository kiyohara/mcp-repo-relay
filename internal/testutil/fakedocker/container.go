package fakedocker

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The CLI and the container are two processes, as with Docker
// (docs/dev/design/m3-lifecycle/ §11.4). `docker run` (the CLI, cmdRun) starts
// the test binary again in the role containerArg, in a process group of its
// own. The container listens, holds the lock of its state file and serves;
// the CLI only watches it. Killing the CLI, or its process group, leaves the
// container running; `docker stop`, `docker rm -f` and the cleanup of
// fakedocker.New end it.
//
// Between the two:
//
//   - stdin of the container: from the CLI, one line of JSON (containerSpec),
//     and later the go-ahead (one byte).
//   - stdout and stderr of the container: one pipe to the CLI, which passes
//     what comes on to its own stderr. The container never holds the output
//     of the CLI's caller, so a caller that waits for the end of that output
//     (os/exec) waits for the CLI only.
//   - fd 3 of the container: the container writes one byte once its state is
//     published. The CLI then sends the go-ahead. A container that gets no
//     go-ahead (the CLI is gone) removes its state and ends: there is never a
//     container that its CLI did not see, and that the cleanup of a test
//     could miss because it appeared afterwards.

// containerArg is the first argument of the container process. It is not a
// docker command: [RunIfChild] takes it, and nothing records it.
const containerArg = "fake-docker-container"

// goAhead is the byte of the go-ahead, and of the notice that the state is
// published.
const goAhead = 1

// containerSpec is what the CLI passes to the container on its stdin: the
// accepted command line, without anything that may be a secret. The values
// of the -e variables reach the container through its environment, which is
// that of the CLI.
type containerSpec struct {
	Name          string            `json:"name"`
	Labels        map[string]string `json:"labels"`
	ContainerPort int               `json:"container_port"`
	EnvNames      []string          `json:"env_names"`
	Image         string            `json:"image"`
	CLIPID        int               `json:"cli_pid"`
}

func (c containerSpec) runSpec() runSpec {
	return runSpec{name: c.Name, labels: c.Labels, containerPort: c.ContainerPort, envNames: c.EnvNames, image: c.Image}
}

// containerMain is the container process. Its exit code is what the CLI ends
// with.
func containerMain(stdin io.Reader, stderr io.Writer) int {
	// Before the container is visible to `docker stop`, so that a SIGTERM
	// never finds the default action (which would end the process with a
	// signal instead of status 0).
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	// The container outlives the CLI, and with it the reader of its output.
	// Writes then fail with EPIPE, which is ignored, instead of ending the
	// process with SIGPIPE.
	signal.Ignore(syscall.SIGPIPE)

	in := bufio.NewReader(stdin)
	line, err := in.ReadBytes('\n')
	if err != nil {
		// The CLI ended before it passed the container on.
		fmt.Fprintln(stderr, "fake-docker: the docker run CLI ended before the container was created")
		return ExitDockerError
	}
	var spec containerSpec
	if err := json.Unmarshal(line, &spec); err != nil || spec.CLIPID <= 1 {
		fmt.Fprintln(stderr, "docker mock: the container process got no valid spec from the docker run CLI")
		return ExitMockMisuse
	}
	s, err := readSettings()
	if err != nil {
		fmt.Fprintf(stderr, "docker mock: %v\n", err)
		return ExitMockMisuse
	}
	if s.fails[FailIgnoreTerm] {
		// Before the container is visible, so before anyone sends SIGTERM.
		signal.Ignore(syscall.SIGTERM)
	}
	status := os.NewFile(3, "status")
	if status == nil {
		fmt.Fprintln(stderr, "docker mock: the container process has no status pipe")
		return ExitMockMisuse
	}
	return serveContainer(spec.runSpec(), spec.CLIPID, s, containerLink{status: status, ack: in}, signals, stderr)
}

// containerLink is the side of the container of the handshake with the CLI.
type containerLink struct {
	status *os.File      // fd 3: the notice that the state is published
	ack    *bufio.Reader // stdin, after the spec: the go-ahead
}

type handshakeResult int

const (
	handshakeOK       handshakeResult = iota // the CLI saw the container
	handshakeCLIGone                         // the CLI ended before
	handshakeSignaled                        // SIGTERM or SIGINT came first
	handshakeExpired                         // the lifetime ran out first
)

// handshake tells the CLI that the state is published, and waits for the
// go-ahead.
func (l containerLink) handshake(signals <-chan os.Signal, lifetime <-chan time.Time) handshakeResult {
	_, err := l.status.Write([]byte{goAhead})
	_ = l.status.Close()
	if err != nil {
		return handshakeCLIGone
	}
	answered := make(chan bool, 1)
	go func() {
		b, err := l.ack.ReadByte()
		answered <- err == nil && b == goAhead
	}()
	select {
	case ok := <-answered:
		if ok {
			return handshakeOK
		}
		return handshakeCLIGone
	case <-signals:
		return handshakeSignaled
	case <-lifetime:
		return handshakeExpired
	}
}

// newContainerID returns 64 random hexadecimal digits.
func newContainerID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// superviseContainer is the part of the CLI after the checks: it starts the
// container process, passes it on, and ends the way it ended.
func superviseContainer(spec runSpec, s settings, signals <-chan os.Signal, stderr io.Writer) int {
	misuse := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "docker mock: "+format+"\n", a...)
		return ExitMockMisuse
	}
	exe, err := os.Executable()
	if err != nil {
		return misuse("docker run: %v", err)
	}
	specIn, specOut, err := os.Pipe()
	if err != nil {
		return misuse("docker run: %v", err)
	}
	outIn, outOut, err := os.Pipe()
	if err != nil {
		closeAll(specIn, specOut)
		return misuse("docker run: %v", err)
	}
	statusIn, statusOut, err := os.Pipe()
	if err != nil {
		closeAll(specIn, specOut, outIn, outOut)
		return misuse("docker run: %v", err)
	}
	cmd := &exec.Cmd{
		Path:       exe,
		Args:       []string{exe, containerArg},
		Env:        containerEnv(os.Environ(), spec.envNames),
		Stdin:      specIn,
		Stdout:     outOut,
		Stderr:     outOut,
		ExtraFiles: []*os.File{statusOut},
		// A process group of its own: a SIGKILL to the group of the CLI
		// (what the hub sends) does not reach the container.
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true},
	}
	startErr := cmd.Start()
	// The ends of the container; the CLI keeps its own.
	closeAll(specIn, outOut, statusOut)
	if startErr != nil {
		closeAll(specOut, outIn, statusIn)
		return misuse("docker run: cannot start the container process: %v", startErr)
	}

	// The output of the container, passed on until the container (the only
	// writer) has ended. A failing stderr does not stop the reading: the
	// container would block on its writes.
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		buf := make([]byte, 32<<10)
		for {
			n, err := outIn.Read(buf)
			if n > 0 {
				_, _ = stderr.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	// SIGTERM and SIGINT go on to the container, as with --sig-proxy. The
	// container is a child of this process, so its pid stays its own until
	// Wait reaps it. The forwarding goroutine has returned before Wait is
	// called, so no signal can go to the pid once it is reaped (os.Process
	// does not guarantee that on every system while a Wait is under way).
	forwarderDone := make(chan struct{})
	stopForwarding := make(chan struct{})
	go func() {
		defer close(forwarderDone)
		for {
			select {
			case sig := <-signals:
				_ = cmd.Process.Signal(sig)
			case <-stopForwarding:
				return
			}
		}
	}()

	data, err := json.Marshal(containerSpec{
		Name:          spec.name,
		Labels:        spec.labels,
		ContainerPort: spec.containerPort,
		EnvNames:      spec.envNames,
		Image:         spec.image,
		CLIPID:        os.Getpid(),
	})
	if err == nil {
		_, _ = specOut.Write(append(data, '\n'))
	}
	// The notice that the state is published, or the end of the container
	// before it (EOF): then there is nothing to go ahead with.
	notice := make([]byte, 1)
	var gateErr error
	if n, _ := io.ReadFull(statusIn, notice); n == 1 && notice[0] == goAhead {
		if s.pauseDir != "" {
			gateErr = holdAtTheGate(s.pauseDir, copied)
		} else {
			_, _ = specOut.Write([]byte{goAhead})
		}
	}
	// Without the go-ahead, closing the pipe tells the container that the
	// CLI will not go on: it removes itself.
	closeAll(specOut, statusIn)

	// The end of the output: the container (the only writer) has ended, but
	// is not reaped yet (a zombie keeps its pid). Stop forwarding first,
	// then reap.
	<-copied
	close(stopForwarding)
	<-forwarderDone
	_ = cmd.Wait()
	_ = outIn.Close()
	if gateErr != nil {
		return misuse("docker run: %v", gateErr)
	}
	return endLike(cmd.ProcessState)
}

// containerEnv is the environment of the container process, from that of the
// CLI: the settings of the fake (FAKE_DOCKER_*), the race detector's setting
// (GORACE), and the variables that -e names. Nothing else of the CLI's
// environment reaches the container.
func containerEnv(cliEnv, envNames []string) []string {
	var env []string
	for _, kv := range cliEnv {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "FAKE_DOCKER_") || name == "GORACE" || slices.Contains(envNames, name) {
			env = append(env, kv)
		}
	}
	return env
}

// holdAtTheGate is the gate of EnvPauseBeforeGoAhead, for the fake's own
// tests: the container has published its state, and the CLI never sends the
// go-ahead. The CLI writes <dir>/<its pid> and waits until it is killed, or
// until the container has ended (containerEnded is closed): the container
// ends without the go-ahead, by its lifetime, a signal, or the CLI gone.
// No clock decides which comes first.
//
// When the file cannot be written, it returns at once: the test would wait
// for a gate that it cannot see. The caller then lets the container go
// (closes the pipe of the go-ahead) and reports a misuse.
func holdAtTheGate(dir string, containerEnded <-chan struct{}) error {
	path := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return fmt.Errorf("cannot write the gate file of %s: %w", EnvPauseBeforeGoAhead, err)
	}
	<-containerEnded
	return nil
}

// endLike returns the exit code of the container, or, for a container that
// a signal ended (SIGKILL from `docker rm -f`), ends this process with the
// same signal.
func endLike(state *os.ProcessState) int {
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return state.ExitCode()
	}
	sig := status.Signal()
	signal.Reset(sig)
	_ = syscall.Kill(os.Getpid(), sig)
	// Only for a signal whose default action does not end a process.
	time.Sleep(time.Second)
	return 128 + int(sig)
}

func closeAll(files ...*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}
