package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
)

// Tests of Run (docs/design/m2-relay.md §3.2). The start and the bridge
// have their own tests (start_test.go, proxy_test.go); the flows through a
// real hub are the cli's (internal/cli, relay_test.go). Like the tests of
// the start, those with a state directory are not parallel (start_test.go).

// TestRunOptions: wrong Options end with KindPrecondition at once, before
// stdin is read (§3.2).
func TestRunOptions(t *testing.T) {
	f := newFixture(t, true)
	good := func() Options {
		return Options{
			Name: testName, Root: f.root, Config: f.config, Kind: config.KindExec, Dir: f.dir, Env: f.env,
			StartBudget: time.Minute, StopBudget: time.Second,
		}
	}
	for name, change := range map[string]func(*Options){
		"no dir":          func(o *Options) { o.Dir = nil },
		"no config":       func(o *Options) { o.Config = nil },
		"no start budget": func(o *Options) { o.StartBudget = 0 },
		"no stop budget":  func(o *Options) { o.StopBudget = -time.Second },
	} {
		t.Run(name, func(t *testing.T) {
			o := good()
			change(&o)
			stdin := &countingReader{}
			stderr := newStderrBuffer()
			var stdout strings.Builder
			o.Stdin, o.Stdout, o.Stderr = stdin, &stdout, stderr
			requireKind(t, Run(context.Background(), o), KindPrecondition)
			if stdin.reads != 0 || stdout.Len() != 0 || stderr.String() != "" {
				t.Errorf("Run read stdin %d times, wrote %q to stdout and %q to stderr; want nothing", stdin.reads, stdout.String(), stderr.String())
			}
		})
	}
}

// countingReader counts the calls of Read, and ends at once.
type countingReader struct{ reads int }

func (r *countingReader) Read([]byte) (int, error) {
	r.reads++
	return 0, io.EOF
}

// TestRefuseRespawn: until Q5b, the first start is allowed, and a start
// after the hub was lost is refused with KindLost (§13.3, Q5a).
func TestRefuseRespawn(t *testing.T) {
	t.Parallel()
	allow := refuseRespawn(testName)
	if err := allow(false); err != nil {
		t.Errorf("first start: %v, want nil", err)
	}
	err := allow(true)
	if err == nil || err.Kind != KindLost {
		t.Fatalf("start after a lost hub: %v, want KindLost", err)
	}
	if !strings.Contains(err.Error(), `"`+testName+`"`) {
		t.Errorf("error %q does not name the server", err)
	}
}

// TestRunDiscoverWhileWaiting: Run reads stdin while it waits for the hub
// (here another session holds the lock) and answers server/discover at once
// with the answer of §10.2; a cancel of ctx then ends it with nil, without a
// start (§5.5, §9.1).
func TestRunDiscoverWhileWaiting(t *testing.T) {
	f := newFixture(t, true)
	lock, got, err := f.dir.TryLock()
	if err != nil || !got {
		t.Fatalf("TryLock = %v, %v", got, err)
	}
	t.Cleanup(func() { _ = lock.Close() })

	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	stderr := newStderrBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{
			Name: testName, Root: f.root, Config: f.config, Kind: config.KindExec, Dir: f.dir, Env: f.env,
			HubCommand:  []string{f.exe, "no-such-role"},
			StartBudget: time.Hour, StopBudget: time.Second,
			Stdin: stdinR, Stdout: stdoutW, Stderr: stderr,
		})
	}()
	t.Cleanup(func() {
		_ = stdinW.Close()
		_ = stdoutR.Close()
	})
	stderr.waitFor(t, "waiting for the hub for")

	// A write to the pipe ends only when Run reads it: it has its own limit,
	// so that a Run that does not read fails the test instead of holding it.
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(stdinW, `{"jsonrpc":"2.0","id":7,"method":"server/discover","params":{}}`+"\n")
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(waitLimit):
		t.Fatalf("Run did not read stdin within %s", waitLimit)
	}
	lines := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdoutR).ReadString('\n')
		lines <- line
	}()
	select {
	case line := <-lines:
		if want := string(discoverAnswer(json.RawMessage("7"))) + "\n"; line != want {
			t.Errorf("answer = %q, want %q", line, want)
		}
	case <-time.After(waitLimit):
		t.Fatalf("no answer to server/discover within %s", waitLimit)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v, want nil after the cancel", err)
		}
	case <-time.After(waitLimit):
		t.Fatalf("Run did not return within %s after the cancel", waitLimit)
	}
	if n := strings.Count(stderr.String(), "waiting for the hub for"); n != 1 {
		t.Errorf("stderr has the waiting line %d times, want 1:\n%s", n, stderr.String())
	}
}
