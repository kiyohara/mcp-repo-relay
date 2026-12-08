package upstream

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakeupstream"
)

func TestDockerPS(t *testing.T) {
	t.Parallel()
	// The format and the filter are written out here, as the operation
	// commands pass them.
	const format = `{{.Names}}	{{.Label "mcp-repo-relay.server"}}`
	args := []string{"-a", "--filter", "label=mcp-repo-relay.server=test", "--format", format}

	t.Run("output", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.mustStart(h.spec(), h.opts())
		out, err := DockerPS(context.Background(), h.fake.Path(), h.cliEnv(), 1024, args...)
		if err != nil {
			t.Fatalf("DockerPS: %v", err)
		}
		if got, want := string(out), testContainer+"\ttest\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		if calls := h.commands("ps"); len(calls) != 1 || !slices.Equal(calls[0], append([]string{"ps"}, args...)) {
			t.Errorf("docker ps commands = %q, want one %q", calls, append([]string{"ps"}, args...))
		}
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		out, err := DockerPS(context.Background(), h.fake.Path(), h.cliEnv(), 1024, args...)
		if err != nil || len(out) != 0 {
			t.Errorf("DockerPS = %q, %v; want no output and no error", out, err)
		}
	})

	t.Run("longer_than_keep", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.mustStart(h.spec(), h.opts())
		out, err := DockerPS(context.Background(), h.fake.Path(), h.cliEnv(), 5, args...)
		if err == nil || out != nil {
			t.Fatalf("DockerPS = %q, %v; want an error", out, err)
		}
		if got, want := err.Error(), "the output of docker ps is longer than 5 bytes"; got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
	})

	t.Run("fails", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		h.fake.SetFail(fakedocker.FailPsFails)
		out, err := DockerPS(context.Background(), h.fake.Path(), h.cliEnv(), 1024, args...)
		if err == nil || out != nil {
			t.Fatalf("DockerPS = %q, %v; want an error", out, err)
		}
		if got, want := err.Error(), "docker ps exited with code 1"; got != want {
			t.Errorf("error = %q, want %q (no output of docker)", got, want)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		for _, tc := range []struct {
			path string
			keep int
		}{{"", 1024}, {"docker", 1024}, {h.fake.Path(), 0}} {
			if _, err := DockerPS(context.Background(), tc.path, h.cliEnv(), tc.keep, args...); err == nil {
				t.Errorf("DockerPS(%q, keep %d) succeeded", tc.path, tc.keep)
			}
		}
		if calls := h.fake.Calls(); len(calls) != 0 {
			t.Errorf("docker commands were run:\n%s", formatCalls(calls))
		}
	})

	t.Run("cannot_be_started", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		missing := filepath.Join(t.TempDir(), "docker")
		_, err := DockerPS(context.Background(), missing, h.cliEnv(), 1024, args...)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("error = %v, want one that wraps fs.ErrNotExist", err)
		}
		if err != nil && strings.Contains(err.Error(), missing) {
			t.Errorf("the error holds the path: %v", err)
		}
	})

	t.Run("canceled_before", func(t *testing.T) {
		t.Parallel()
		h := newDockerHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := DockerPS(ctx, h.fake.Path(), h.cliEnv(), 1024, args...); !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want one that wraps context.Canceled", err)
		}
		if calls := h.fake.Calls(); len(calls) != 0 {
			t.Errorf("docker commands were run:\n%s", formatCalls(calls))
		}
	})

	t.Run("canceled_while_it_hangs", func(t *testing.T) {
		// A docker ps that does not answer: the end of ctx kills its process
		// group, and DockerPS returns.
		t.Parallel()
		dir := t.TempDir()
		env := Env{testDockerHangEnv + "=ps", testDockerWitnessEnv + "=" + dir}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		type result struct {
			out []byte
			err error
		}
		results := make(chan result, 1)
		go func() {
			out, err := DockerPS(ctx, fakeupstream.Executable(t), env, 1024, args...)
			results <- result{out, err}
		}()
		witness := witnessPath(dir, "docker-ps")
		// The gate: the hanging docker ps holds its witness lock. The deadline
		// only bounds a failure.
		deadline := time.Now().Add(20 * time.Second)
		for !alive(witness) {
			if time.Now().After(deadline) {
				t.Fatal("the hanging docker ps did not start")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		var res result
		select {
		case res = <-results:
		case <-time.After(20 * time.Second):
			t.Fatal("DockerPS did not return after the end of ctx")
		}
		if res.out != nil || !errors.Is(res.err, context.Canceled) {
			t.Errorf("DockerPS = %q, %v; want an error that wraps context.Canceled", res.out, res.err)
		}
		requireGone(t, "the hanging docker ps", witness)
	})
}
