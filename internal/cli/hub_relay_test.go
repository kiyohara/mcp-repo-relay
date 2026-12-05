package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// Tests of the flags that the relay gives the hub subcommand
// (docs/design/m2-relay.md §3.4, §5.1, §5.2, §12.3 "cli"). The hubs run as
// hub processes (the cli-test-hub role), as in hub_test.go.

// testKey is a key of the form that state.Key gives.
const testKey = "0123456789abcdef"

// sha256Hex returns the SHA-256 of data in hex, as the relay passes it.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// errReader fails every read.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read " + testToken) }

func TestReadConfigStdin(t *testing.T) {
	// What is read is never repeated in an error.
	const marker = "MARKER_IN_THE_DEFINITION"
	content := []byte("[upstream]\n# " + marker + "\n")
	digest := func(data []byte) []byte { sum := sha256.Sum256(data); return sum[:] }

	t.Run("match", func(t *testing.T) {
		got, err := readConfigStdin(bytes.NewReader(content), digest(content))
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("readConfigStdin = %q, %v; want the content", got, err)
		}
	})
	t.Run("empty", func(t *testing.T) {
		// Not nil: a nil ConfigData would make hub.Run read --config.
		got, err := readConfigStdin(bytes.NewReader(nil), digest(nil))
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("readConfigStdin = %#v, %v; want an empty, non-nil slice", got, err)
		}
	})
	t.Run("at the limit", func(t *testing.T) {
		data := bytes.Repeat([]byte("#"), state.MaxConfigBytes)
		got, err := readConfigStdin(bytes.NewReader(data), digest(data))
		if err != nil || len(got) != state.MaxConfigBytes {
			t.Fatalf("readConfigStdin of %d bytes: %d bytes, %v; want all of them", len(data), len(got), err)
		}
	})
	for name, tt := range map[string]struct {
		data, digest []byte
		want         string
	}{
		"cut off":       {content[:len(content)-1], digest(content), msgConfigIncomplete},
		"other content": {append([]byte("x"), content...), digest(content), msgConfigIncomplete},
		"over the limit": {
			bytes.Repeat([]byte(marker), state.MaxConfigBytes/len(marker)+1),
			digest(bytes.Repeat([]byte(marker), state.MaxConfigBytes/len(marker)+1)),
			"larger than " + strconv.Itoa(state.MaxConfigBytes) + " bytes",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := readConfigStdin(bytes.NewReader(tt.data), tt.digest)
			if err == nil || got != nil {
				t.Fatalf("readConfigStdin = %d bytes, %v; want an error", len(got), err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q, want it to contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("error %q repeats the definition", err)
			}
		})
	}
	t.Run("read error", func(t *testing.T) {
		_, err := readConfigStdin(errReader{}, digest(nil))
		if err == nil {
			t.Fatal("readConfigStdin of a failing reader returned no error")
		}
		requireNoToken(t, "the error", err.Error())
	})
}

// TestHubConfigStdin gives the hub its definition on stdin, as the relay
// does (§5.2), while the file of --config is gone: the hub starts with what
// it read when the digest matches, and ends with ExitError and starts
// nothing when it does not or when there is too much.
func TestHubConfigStdin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stdin  func(content []byte) (data []byte, digest string)
		code   int    // ExitOK: started, ready and stopped with SIGTERM
		stderr string // the error line, for the ends with ExitError
	}{
		{
			name:  "match",
			stdin: func(c []byte) ([]byte, string) { return c, sha256Hex(c) },
			code:  ExitOK,
		},
		{
			name:   "cut off",
			stdin:  func(c []byte) ([]byte, string) { return c[:len(c)/2], sha256Hex(c) },
			code:   ExitError,
			stderr: errorPrefix + "hub: " + msgConfigIncomplete + "\n",
		},
		{
			name: "over the limit",
			stdin: func(c []byte) ([]byte, string) {
				data := append(bytes.Repeat([]byte("#"), state.MaxConfigBytes+1-len(c)), c...)
				return data, sha256Hex(data)
			},
			code:   ExitError,
			stderr: errorPrefix + "hub: the server definition from the relay is larger than " + strconv.Itoa(state.MaxConfigBytes) + " bytes\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pidFile := filepath.Join(t.TempDir(), "upstream.pid")
			s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile))
			content, err := os.ReadFile(s.config)
			if err != nil {
				t.Fatal(err)
			}
			// The hub cannot fall back to the file.
			if err := os.Remove(s.config); err != nil {
				t.Fatal(err)
			}
			data, digest := tt.stdin(content)
			s.stdin = data
			s.hubArgs = []string{"--config-stdin", "--config-sha256", digest, "--key", testKey}

			if tt.code != ExitOK {
				p := s.start()
				if code := p.wait(); code != tt.code {
					t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, tt.code, p.stderr.String())
				}
				if got := p.stderr.String(); got != tt.stderr {
					t.Errorf("stderr = %q, want %q", got, tt.stderr)
				}
				p.requireClean()
				requireNothingStarted(t, s.sock, pidFile)
				return
			}

			p := s.startReady()
			health := hubHealth(t, s.sock)
			if health.Key != testKey || health.Name != "srv" {
				t.Errorf("health has key %q and name %q, want %q and srv", health.Key, health.Name, testKey)
			}
			if line := readyLine(p.stderr.String()); !strings.HasSuffix(line, " key="+testKey+"\n") {
				t.Errorf("the ready record %q does not end with the key; stderr:\n%s", line, p.stderr.String())
			}
			p.signal(syscall.SIGTERM)
			if code := p.wait(); code != ExitOK {
				t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
			}
			p.requireClean()
			requireNoSocket(t, s.sock)
		})
	}
}

// TestHubWithoutKey: a hub in the foreground, without the flags of the relay,
// has no key in its health (as in M1).
func TestHubWithoutKey(t *testing.T) {
	t.Parallel()
	s := newHubSetup(t, "")
	p := s.startReady()
	client := unixClient(s.sock)
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	err = json.NewDecoder(resp.Body).Decode(&fields)
	_ = resp.Body.Close()
	client.CloseIdleConnections()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["key"]; ok {
		t.Errorf("health has a key: %v", fields)
	}
	if line := readyLine(p.stderr.String()); line == "" || strings.Contains(line, "key=") {
		t.Errorf("the ready record is %q, want one without a key", line)
	}
	p.signal(syscall.SIGTERM)
	if code := p.wait(); code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitOK, p.stderr.String())
	}
}

// TestHubLockFD hands the lock of hub.lock to the hub as descriptor 3, as
// the relay does (§5.1, B1 = L1).
//
// Not in parallel: while this test holds a lock file open, a child that a
// parallel test forks holds a copy of the descriptor until it calls exec
// (the hazard of upstream.CheckOwnerSupport, here for a lock).
func TestHubLockFD(t *testing.T) {
	t.Run("handed over", func(t *testing.T) {
		// The upstream must not inherit the lock: once the hub is killed, the
		// lock is free while the upstream lives on (§12.3; a descriptor
		// number is not looked at, §17 E3).
		dir := openStateDir(t)
		lock, ok, err := dir.TryLock()
		if err != nil || !ok {
			t.Fatalf("TryLock = %v, %v; want the lock", ok, err)
		}
		pidFile := filepath.Join(t.TempDir(), "upstream.pid")
		s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile)+`, "-lifetime", "60s"`)
		s.extraFiles = []*os.File{lock.File()}
		s.hubArgs = []string{"--lock-fd", "3"}
		p := s.startReady()
		// The relay closes its descriptor once the hub is ready; the hub's
		// keeps the lock.
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
		pid := readPID(t, pidFile)
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		if l, ok, err := dir.TryLock(); err != nil || ok {
			closeLock(l)
			t.Fatalf("TryLock while the hub runs = %v, %v; want the lock held by the hub", ok, err)
		}

		p.signal(syscall.SIGKILL)
		<-p.done
		if err := syscall.Kill(pid, 0); err != nil {
			t.Fatalf("the upstream (pid %d) is gone after the hub was killed (%v); the test needs it alive", pid, err)
		}
		l, ok, err := dir.TryLock()
		if err != nil || !ok {
			t.Fatalf("TryLock after the hub was killed, with its upstream alive = %v, %v; want the lock (the upstream must not hold it)", ok, err)
		}
		closeLock(l)
		if err := syscall.Kill(pid, 0); err != nil {
			t.Errorf("the upstream (pid %d) ended during the check (%v): the check proves nothing", pid, err)
		}
	})

	t.Run("not open", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "upstream.pid")
		s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile))
		// A number the process does not have open (a low one may be the
		// runtime's own).
		s.hubArgs = []string{"--lock-fd", "200"}
		p := s.start()
		requireLockRefused(t, p, "--lock-fd 200: the descriptor is not open")
		requireNothingStarted(t, s.sock, pidFile)
	})

	t.Run("another open file", func(t *testing.T) {
		// The test holds the lock; the hub gets another open file
		// description of the same hub.lock.
		dir := openStateDir(t)
		lock, ok, err := dir.TryLock()
		if err != nil || !ok {
			t.Fatalf("TryLock = %v, %v; want the lock", ok, err)
		}
		t.Cleanup(func() { closeLock(lock) })
		other, err := os.OpenFile(dir.LockPath(), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Close() })
		pidFile := filepath.Join(t.TempDir(), "upstream.pid")
		s := newHubSetup(t, `, "-pidfile", `+strconv.Quote(pidFile))
		s.extraFiles = []*os.File{other}
		s.hubArgs = []string{"--lock-fd", "3"}
		p := s.start()
		requireLockRefused(t, p, "--lock-fd 3: the descriptor is not the relay's lock")
		requireNothingStarted(t, s.sock, pidFile)
	})
}

// openStateDir opens a state directory of the test (state.Open), for its
// hub.lock.
func openStateDir(t *testing.T) *state.Dir {
	t.Helper()
	dir, err := state.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// closeLock closes l, if any.
func closeLock(l *state.Lock) {
	if l != nil {
		_ = l.Close()
	}
}

// requireLockRefused checks that a hub process ended with ExitError and the
// one error line about --lock-fd.
func requireLockRefused(t *testing.T, p *hubProcess, want string) {
	t.Helper()
	if code := p.wait(); code != ExitError {
		t.Fatalf("exit code = %d, want %d; stderr:\n%s", code, ExitError, p.stderr.String())
	}
	if got, line := p.stderr.String(), errorPrefix+"hub: "+want; !strings.HasPrefix(got, line) || strings.Count(got, "\n") != 1 {
		t.Errorf("stderr = %q, want the one line %q...", got, line)
	}
	p.requireClean()
}

// requireNothingStarted checks that a hub that ended before hub.Run started
// nothing: no upstream wrote its pid, and there is no socket.
func requireNothingStarted(t *testing.T, sock, pidFile string) {
	t.Helper()
	if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the upstream was started (pid file: %v)", err)
	}
	requireNoSocket(t, sock)
}

// hubHealth returns the health of the hub on sock.
func hubHealth(t *testing.T, sock string) hub.Health {
	t.Helper()
	client := unixClient(sock)
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://hub" + hub.HealthPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var health hub.Health
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	return health
}

// readyLine returns the log record "hub is ready" in stderr, with its line
// break, or "".
func readyLine(stderr string) string {
	for line := range strings.Lines(stderr) {
		if strings.Contains(line, `msg="hub is ready"`) {
			return line
		}
	}
	return ""
}
