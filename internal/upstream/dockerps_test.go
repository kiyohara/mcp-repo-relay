package upstream

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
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

	t.Run("stdout_held_after_the_exit", func(t *testing.T) {
		// docker ps prints a part of a list and exits with code 0, but a
		// member of its group keeps stdout open: the wait gives up on stdout
		// after WaitDelay, so what was kept may be a part of the list, and it
		// must not be used as the list.
		t.Parallel()
		dir := t.TempDir()
		killLeftGroup(t, dir, "ps")
		env := Env{testDockerLeaveEnv + "=ps", testDockerWitnessEnv + "=" + dir}
		out, err := DockerPS(context.Background(), fakeupstream.Executable(t), env, 1024, args...)
		if err == nil || out != nil {
			t.Fatalf("DockerPS = %q, %v; want an error", out, err)
		}
		if got, want := err.Error(), "the output of docker ps was not read to its end"; got != want {
			t.Errorf("error = %q, want %q", got, want)
		}
		// The case is the one meant: the member took its witness and still
		// holds stdout (a slow start is waited for; the deadline only bounds
		// a failure). The cleanup then ends its group.
		member := witnessPath(dir, "linger")
		deadline := time.Now().Add(20 * time.Second)
		for !alive(member) {
			if time.Now().After(deadline) {
				t.Fatal("the member that holds stdout did not start")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	t.Run("canceled_while_it_hangs", func(t *testing.T) {
		// A docker ps that does not answer, with a member of its group that
		// has a witness of its own: the end of ctx kills the whole process
		// group (not only its leader), and DockerPS returns.
		t.Parallel()
		dir := t.TempDir()
		killLeftGroup(t, dir, "ps")
		env := Env{testDockerHangEnv + "=ps", testDockerMemberEnv + "=1", testDockerWitnessEnv + "=" + dir}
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
		member := witnessPath(dir, "linger")
		// The gate: the hanging docker ps holds its witness lock, which it
		// takes after it started the member, and the member holds its own.
		// The deadline only bounds a failure.
		deadline := time.Now().Add(20 * time.Second)
		for !alive(witness) || !alive(member) {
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
		// The caller's cancel and the 10 s limit of the command give the same
		// error here (DockerPS looks at the caller's ctx first); the test
		// does not tell them apart by time (a known limit).
		if res.out != nil || !errors.Is(res.err, context.Canceled) {
			t.Errorf("DockerPS = %q, %v; want an error that wraps context.Canceled", res.out, res.err)
		}
		requireGone(t, "the hanging docker ps", witness)
		requireGone(t, "the member of its group", member)
	})
}

// killLeftGroup ends, in the cleanup of t, the process group that a docker of
// testDockerLeaveEnv or testDockerMemberEnv left (its id is in
// <dir>/docker-<subcommand>.pgid), if its member is still alive. The group
// exists as long as the member does, so its id cannot have been reused.
func killLeftGroup(t *testing.T, dir, subcommand string) {
	t.Helper()
	t.Cleanup(func() {
		member := witnessPath(dir, "linger")
		if !alive(member) {
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "docker-"+subcommand+".pgid"))
		if err != nil {
			t.Errorf("the member of the docker group is alive, but its group id cannot be read: %v", err)
			return
		}
		pgid, err := strconv.Atoi(string(data))
		if err != nil || pgid < 2 || pgid == syscall.Getpgrp() {
			t.Errorf("the group id of the docker group is not usable: %q", data)
			return
		}
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		requireGone(t, "the member of the docker group", member)
	})
}
