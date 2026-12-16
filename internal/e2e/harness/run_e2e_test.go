//go:build e2e

package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/e2e"
	"github.com/kiyohara/mcp-repo-relay/internal/hub"
	"github.com/kiyohara/mcp-repo-relay/internal/preset"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/fakedocker"
	"github.com/kiyohara/mcp-repo-relay/internal/testutil/opmock"
)

// This file is the E2E of the GitHub preset (docs/design/m4-github-e2e.md
// §3): the gate, the checks before anything starts, the temporary folder,
// the relays, the check of one hub, the extra stage and the cleanup. The
// order of the calls is drive.go's, and every decision is in a file without
// the tag. Only scripts/manual/e2e/run.sh builds and runs it, and only the
// user runs that (§12 J2).

// serverName is the server of the preset.
const serverName = "github"

// TestE2E runs the E2E. Without MCP_RELAY_E2E=1 it is skipped; with it,
// every check before the first process (the paths, op and docker, the
// reference file, the lock, the socket path) must pass, or it fails before
// anything starts (§3.2, §3.4 item 1).
func TestE2E(t *testing.T) {
	if os.Getenv(EnvGate) != "1" {
		t.Skip("the E2E runs only with " + EnvGate + "=1, from scripts/manual/e2e/run.sh")
	}
	cfg, err := ReadRunConfig(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := worktreeRoot()
	if err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("HOME")
	if !filepath.IsAbs(home) {
		t.Fatal("e2e: HOME is not an absolute path")
	}
	if cfg.Mode == ModeResolve {
		resolveOnly(t, cfg, worktree, home)
		return
	}
	r := &liveRun{t: t, cfg: cfg, worktree: worktree, home: home, prompt: NewPrompter(os.Stderr, os.Stdin), hubs: map[int]bool{}}
	r.run()
}

// worktreeRoot returns the root of the working tree: the test binary runs in
// the folder of its package, internal/e2e/harness (CLAUDE.md, run.sh).
func worktreeRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil || filepath.Base(wd) != "harness" || filepath.Base(filepath.Dir(wd)) != "e2e" || filepath.Base(filepath.Dir(filepath.Dir(wd))) != "internal" {
		return "", fmt.Errorf("e2e: the test binary must run in the folder internal/e2e/harness of the working tree")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(wd)))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return "", fmt.Errorf("e2e: the working tree has no go.mod")
	}
	return root, nil
}

// say writes a line of the harness to the user's terminal.
func say(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "e2e: "+format+"\n", args...)
}

// requireNotTestDouble stops when path is the same file as the op mock or the
// fake docker of this working tree, as opmock.Resolve and fakedocker.Resolve
// find them in their folders (CLAUDE.md, D20 turned around). It runs
// nothing. ResolveTool and CheckApproved check the same without
// internal/testutil; this is the check of the test doubles themselves.
func requireNotTestDouble(t *testing.T, name, path, worktree string) {
	t.Helper()
	var double string
	var ok bool
	switch name {
	case "op":
		double, ok = opmock.Resolve(filepath.Join(worktree, filepath.FromSlash(opMockDir)))
	case "docker":
		double, ok = fakedocker.Resolve(filepath.Join(worktree, filepath.FromSlash(fakeDockerDir)))
	}
	if !ok {
		t.Fatalf("e2e: the test double of %s is not where this working tree keeps it; the check cannot be made", name)
	}
	if sameFile(path, double) {
		t.Fatalf("e2e: %s resolves to the test double of this working tree; the E2E does not run it", name)
	}
}

// resolveOnly is ModeResolve: it resolves op and docker in the user's PATH
// as the relay completes it, checks the reference file and the relay binary,
// and prints the two paths for run.sh. It runs nothing (§3.2 items 1 and 2).
func resolveOnly(t *testing.T, cfg RunConfig, worktree, home string) {
	env := RelayEnv(os.Getenv("PATH"), home, "", "")
	var lines []string
	for _, name := range []string{"op", "docker"} {
		p, err := e2e.ResolveTool(name, env, worktree)
		if err != nil {
			t.Fatalf("e2e: %s: %v", name, err)
		}
		requireNotTestDouble(t, name, p, worktree)
		lines = append(lines, ResolvedLine(name, p))
	}
	if _, err := e2e.ReadRefFile(cfg.OpRefFile, worktree); err != nil {
		t.Fatal(err)
	}
	if _, err := relayBinary(cfg.Bin); err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}

// relayBinary returns the absolute path of the relay binary, when it is an
// executable regular file.
func relayBinary(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("e2e: the relay binary path cannot be used")
	}
	info, err := os.Stat(abs)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 {
		return "", fmt.Errorf("e2e: the relay binary is not an executable file (run scripts/build-darwin.sh)")
	}
	return abs, nil
}

// liveRun is one run of ModeRun.
type liveRun struct {
	t        *testing.T
	cfg      RunConfig
	worktree string
	home     string
	prompt   *Prompter

	opPath, dockerPath, bin string
	// base is the environment of the commands before the temporary folder,
	// env the one of the relays and of every command after it.
	base, env []string
	tmp, root string
	// shortTmp is the TMPDIR of the relays when the one in tmp is too long
	// for the socket ("" otherwise).
	shortTmp string
	config   []byte
	key      string
	versions e2e.Versions

	relays []*relayProc
	ra     *relayProc
	// hubs are the pids of the hubs that the run saw; killed is the
	// container that --kill-upstream killed.
	hubs   map[int]bool
	killed string
	// firstHub is the hub after relay A started: the hub after B and C
	// started, and the one after the calls, are compared with it (SameHub:
	// the pid and the start time).
	firstHub HubView
}

// fail stops the run before any relay started: it removes the temporary
// folder (nothing ran in it) and fails.
func (r *liveRun) fail(format string, args ...any) {
	r.t.Helper()
	for _, d := range []string{r.tmp, r.shortTmp} {
		if d != "" {
			_ = os.RemoveAll(d)
		}
	}
	r.t.Fatalf("e2e: "+format, args...)
}

func (r *liveRun) run() {
	t := r.t
	// §3.4 item 1: op and docker, resolved again with the PATH of the relays
	// and checked against the paths that the user approved in this run.
	r.base = RelayEnv(RelayPath(r.cfg.OpPath, r.cfg.DockerPath), r.home, "", "")
	var err error
	if r.opPath, err = e2e.CheckApproved("op", r.cfg.OpPath, r.base, r.worktree); err != nil {
		r.fail("op: %v", err)
	}
	requireNotTestDouble(t, "op", r.opPath, r.worktree)
	if r.dockerPath, err = e2e.CheckApproved("docker", r.cfg.DockerPath, r.base, r.worktree); err != nil {
		r.fail("docker: %v", err)
	}
	requireNotTestDouble(t, "docker", r.dockerPath, r.worktree)
	ref, err := e2e.ReadRefFile(r.cfg.OpRefFile, r.worktree)
	if err != nil {
		r.fail("%v", err)
	}
	if r.bin, err = relayBinary(r.cfg.Bin); err != nil {
		r.fail("%v", err)
	}
	userTmp := os.TempDir()
	release, err := RunLock(userTmp)
	if err != nil {
		r.fail("%v", err)
	}
	defer release()
	for _, p := range append(LeftTempFolders(userTmp), LeftTempFolders(shortTempBase)...) {
		say("a temporary folder of an earlier run is still there: %s (once its hub and container are stopped, README §7, remove it with: rm -rf %s)", p, ShellQuote(p))
	}

	template, ok := preset.Example(serverName)
	if !ok {
		r.fail("the github preset is missing")
	}
	image, digest, err := PresetImage(template)
	if err != nil {
		r.fail("%v", err)
	}
	if r.config, err = e2e.BuildConfig(template, ref); err != nil {
		r.fail("%v", err)
	}
	r.readVersions(digest)
	if _, code, err := runCommand(r.dockerPath, []string{"image", "inspect", "--format", "{{.Id}}", image}, r.base, CommandTimeout); err != nil || code != 0 {
		r.fail("docker image inspect of the image of the preset did not end with 0, with the Docker settings of your HOME (no DOCKER_* variable): " +
			"the image is not there, or that Docker does not answer (its daemon, its context). The E2E pulls nothing: pull the image first (README §5.2), " +
			"and check `docker context show` and `docker image inspect` in a shell without DOCKER_* variables")
	}

	r.makeTemp(userTmp)
	if _, err := e2e.SocketPath(r.env, r.root, serverName, r.config, hub.SocketPathLimit()); err != nil {
		// The socket does not fit below the TMPDIR of the user (§3.4 item 2):
		// the relays get a TMPDIR with a short name below /tmp for the
		// fallback socket, and nothing else.
		short, err := ShortTempDir()
		if err != nil {
			r.fail("a short temporary folder for the socket could not be made")
		}
		r.shortTmp = short
		say("temporary folder for the socket: %s", short)
		r.env = RelayEnv(RelayPath(r.opPath, r.dockerPath), r.home, short, filepath.Join(r.tmp, "s"))
		if _, err := e2e.SocketPath(r.env, r.root, serverName, r.config, hub.SocketPathLimit()); err != nil {
			r.fail("%v", err)
		}
	}

	j, err := e2e.CreateJournal(filepath.Join(r.worktree, "bin", "e2e-records"), time.Now)
	if err != nil {
		r.fail("%v", err)
	}

	// From here on, the first Ctrl-C ends the calls (the run goes on to its
	// recovery and cleanup); the second one ends the harness at once.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		say("interrupted: the run stops its calls, recovers what it made and stops the hub (Ctrl-C again ends at once, leaving them)")
		signal.Stop(sig)
		cancel()
	}()

	// The session takes the record now, so that a run whose relays do not
	// start (an approval denied, a hub that does not start) still ends its
	// record with an end line (interrupted; §3.9). The relays are set into
	// it once they have started.
	la, lb, lc := &lateRelay{}, &lateRelay{}, &lateRelay{}
	d, err := NewDriver(j, la, lb, lc, r.cfg.Plan, os.Stderr)
	if err != nil {
		_ = j.Close()
		r.fail("the session could not be made: %s", fixedError(err))
	}
	// From here on, every way out ends the record once (F-6): the normal end
	// and the abort below, and this defer for any other (a panic, which goes
	// on after it, an early return, t.Fatal). The temporary folder is removed
	// only by a cleanup whose checks all passed.
	ending := d.NewEnding(EndHooks{HubLogBytes: r.hubLogBytes, Cleanup: r.cleanup, Report: r.report}, r.versions)
	defer func() {
		if ending.Deferred() {
			t.Fail()
		}
	}()
	d.Recovery = func() e2e.Caller {
		if r.ra == nil || !r.ra.ended() {
			return nil
		}
		say("relay A has ended; a new relay is started for the recovery (approve the 1Password prompt if one opens)")
		rd, err := startRelay(context.Background(), r.bin, r.root, r.env)
		if err != nil {
			say("the relay for the recovery did not start: %s", fixedClientError(err))
			return nil
		}
		r.relays = append(r.relays, rd)
		return rd.client
	}

	if !r.startRelays(ctx, la, lb, lc) {
		r.fails(ending.Abort())
		t.Fatal("e2e: the relays did not start; nothing was called")
	}
	res := d.Run(ctx, context.Background())

	hubs := r.checkHubAtEnd()
	if len(r.cfg.Plan.Extras()) > 0 {
		if err := d.Stage(e2e.StageExtras); err != nil {
			say("the record could not take the stage extras")
		}
		if d.ExtrasAllowed(ctx, res) {
			r.extras(ctx, d)
		} else {
			d.ExtrasNotRun()
		}
	}
	approvals := -1
	if line, ok := r.prompt.Ask(ctx, "How many 1Password approval dialogs did you see in this run? Type the number and Enter: "); ok {
		approvals = ParseCount(line)
	}
	r.fails(ending.End(res, approvals, hubs, ctx.Err() != nil))
}

// fails writes what fails the run, and fails the test when anything does.
func (r *liveRun) fails(x RunExit) {
	for _, w := range x.Failed() {
		say("FAIL: %s", w)
	}
	if len(x.Failed()) > 0 {
		r.t.Fail()
	}
}

// readVersions reads the versions of the run (§3.10): the relay of this
// build, the digest of the preset, and what `docker version` and `op
// --version` print. A version that cannot be read is "unknown" in the
// record.
func (r *liveRun) readVersions(digest string) {
	r.versions.ImageDigest = digest
	if out, code, err := runCommand(r.bin, []string{"version"}, r.base, CommandTimeout); err == nil && code == 0 {
		r.versions.Relay = RelayVersion(out)
	}
	if out, code, err := runCommand(r.dockerPath, []string{"version", "--format", "{{.Server.Version}}"}, r.base, CommandTimeout); err == nil && code == 0 {
		r.versions.DockerServer = VersionLine(out)
	}
	if out, code, err := runCommand(r.opPath, []string{"--version"}, r.base, CommandTimeout); err == nil && code == 0 {
		r.versions.Op = VersionLine(out)
	}
}

// makeTemp makes the temporary folder (0700, outside the working tree) with
// the repo root, the state home and the TMPDIR of the relays, writes the
// server definition (0600) and reads it back (§3.3).
func (r *liveRun) makeTemp(userTmp string) {
	tmp, err := os.MkdirTemp(userTmp, TempPrefix)
	if err != nil {
		r.fail("the temporary folder could not be made")
	}
	r.tmp = tmp
	if err := e2e.CheckOutside(tmp, r.worktree); err != nil {
		r.fail("the temporary folder is inside the working tree")
	}
	say("temporary folder: %s", tmp)
	r.root = filepath.Join(tmp, "r")
	stateHome := filepath.Join(tmp, "s")
	relayTmp := filepath.Join(tmp, "t")
	confDir := filepath.Join(r.root, ".config", "mcp-repo-relay")
	for _, d := range []string{r.root, stateHome, relayTmp, filepath.Join(r.root, ".config"), confDir} {
		if err := os.Mkdir(d, 0o700); err != nil {
			r.fail("a folder of the temporary folder could not be made")
		}
	}
	path := filepath.Join(confDir, serverName+".toml")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		r.fail("the server definition could not be written")
	}
	_, werr := f.Write(r.config)
	if cerr := f.Close(); werr != nil || cerr != nil {
		r.fail("the server definition could not be written")
	}
	back, err := state.ReadConfig(path)
	if err != nil || string(back) != string(r.config) {
		r.fail("the server definition does not read back as it was written")
	}
	if _, err := config.Parse(back, serverName); err != nil {
		r.fail("the server definition does not parse")
	}
	r.env = RelayEnv(RelayPath(r.opPath, r.dockerPath), r.home, relayTmp, stateHome)
	resolved, err := state.ResolveRoot(r.root)
	if err != nil {
		r.fail("the temporary repo root cannot be resolved")
	}
	r.key = state.Key(resolved, serverName, r.config)
}

// startRelays starts relay A (the hub and its approval), then B and C, checks
// that they share one hub, and sets them into la, lb and lc. It returns false
// when a relay did not start or the hub was not one: then nothing was called.
func (r *liveRun) startRelays(ctx context.Context, la, lb, lc *lateRelay) bool {
	say("approve the 1Password prompt now")
	ra, err := startRelay(ctx, r.bin, r.root, r.env)
	if err != nil {
		say("relay A did not start: %s", fixedClientError(err))
		return false
	}
	r.ra = ra
	r.relays = append(r.relays, ra)
	first, err := r.readHub(ctx)
	if err != nil || first.Problem() != "" {
		say("the hub after relay A is not one hub of the key: %s", hubProblem(first, err))
		return false
	}
	r.firstHub = first
	var rb, rc *relayProc
	var errB, errC error
	both(func() { rb, errB = startRelay(ctx, r.bin, r.root, r.env) },
		func() { rc, errC = startRelay(ctx, r.bin, r.root, r.env) })
	for _, p := range []*relayProc{rb, rc} {
		if p != nil {
			r.relays = append(r.relays, p)
		}
	}
	if errB != nil || errC != nil {
		say("relay B or C did not start: %s / %s", fixedClientError(errB), fixedClientError(errC))
		return false
	}
	second, err := r.readHub(ctx)
	if err != nil || second.Problem() != "" || !SameHub(first, second) {
		say("relays B and C do not share the hub of relay A: %s", hubProblem(second, err))
		return false
	}
	la.set(ra.client)
	lb.set(rb.client)
	lc.set(rc.client)
	return true
}

// checkHubAtEnd reads the hub after the calls (§3.4 item 4) and returns the
// number of hubs that the run saw before its extra stage (-1 when a check
// could not be read). A hub that is not the one after relay A (SameHub: a
// pid used again has another start time) counts as a second hub.
func (r *liveRun) checkHubAtEnd() int {
	v, err := r.readHub(context.Background())
	if err != nil || v.Problem() != "" {
		say("the hub after the calls is not one hub of the key: %s", hubProblem(v, err))
		return -1
	}
	if !SameHub(r.firstHub, v) {
		say("the hub after the calls is not the hub of relay A: it started again")
		return max(2, len(r.hubs))
	}
	return len(r.hubs)
}

// hubProblem is the fixed word of a hub check that did not pass.
func hubProblem(v HubView, err error) string {
	if err != nil {
		return "it could not be read"
	}
	if p := v.Problem(); p != "" {
		return p
	}
	return "another hub"
}

// readHub reads meta.json of the state directory of the key, the health of
// its socket, and the number of state directories (§3.4 item 4). It adds
// the hub pid to the hubs that the run saw.
func (r *liveRun) readHub(ctx context.Context) (HubView, error) {
	home, err := state.Home(r.env)
	if err != nil {
		return HubView{}, err
	}
	dir, err := state.Lookup(home, r.key)
	if err != nil || dir == nil {
		return HubView{}, fmt.Errorf("no state directory")
	}
	meta, err := dir.ReadMeta()
	if err != nil || meta == nil {
		return HubView{}, fmt.Errorf("no meta.json")
	}
	entries, err := state.List(home)
	if err != nil {
		return HubView{}, err
	}
	v := HubView{Key: r.key, HubPID: meta.HubPID, Started: meta.Started, Container: meta.Upstream.Container, StateDirs: len(entries)}
	r.hubs[meta.HubPID] = true
	// The socket that the operation commands use (internal/ops: the one that
	// the hub recorded, or the one of the state directory).
	path, ok, err := dir.BoundSocketPath(hub.SocketPathLimit())
	if err != nil || !ok {
		return v, nil
	}
	h, err := health(ctx, path)
	if err != nil {
		return v, nil
	}
	v.HealthPID, v.HealthKey = h.PID, h.Key
	return v, nil
}

// health reads the health of the hub at the socket path, with the limits of
// internal/ops: one request of at most 5 s, no redirect, at most 64 KiB of
// the answer. Only 200 with the status ok counts.
func health(ctx context.Context, path string) (hub.Health, error) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dl net.Dialer
			return dl.DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://hub"+hub.HealthPath, http.NoBody)
	if err != nil {
		return hub.Health{}, err
	}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return hub.Health{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10+1))
	if err != nil || len(body) > 64<<10 || resp.StatusCode != http.StatusOK {
		return hub.Health{}, errHealth
	}
	var h hub.Health
	if err := json.Unmarshal(body, &h); err != nil || h.Status != hub.HealthOK {
		return hub.Health{}, errHealth
	}
	return h, nil
}

// errHealth: the health of the hub is not an answer of a hub that is ok.
var errHealth = errors.New("the health of the hub is not ok")

// extras runs the extra stage (§3.7), in its order: the port of the
// upstream, the idle wait (#52), and the kill of the upstream (#50). The
// details go to the terminal; the result of each extra that the flags asked
// for goes to the record (Session.RecordExtra: passed, failed or not-run).
// They are not part of the verdict, nor of the exit code.
func (r *liveRun) extras(ctx context.Context, d *Driver) {
	record := func(e e2e.Extra, res e2e.ExtraResult) {
		if err := d.RecordExtra(e, res); err != nil {
			say("the record could not take the result of the extra %s: %s", e, fixedError(err))
		}
	}
	if r.cfg.Plan.PauseForPort {
		record(e2e.ExtraPauseForPort, r.pauseForPort(ctx))
	}
	if r.cfg.Plan.WaitIdle {
		record(e2e.ExtraWaitIdle, r.waitIdle(ctx))
	}
	if r.cfg.Plan.KillUpstream {
		record(e2e.ExtraKillUpstream, r.killUpstream(ctx))
	}
}

// pauseForPort shows the upstream container and waits for the user, who
// looks at its port (§3.7). What the user sees is not checked: passed only
// says that the pause was made.
func (r *liveRun) pauseForPort(ctx context.Context) e2e.ExtraResult {
	if ctx.Err() != nil {
		return e2e.ExtraNotRun
	}
	v, err := r.readHub(ctx)
	if err != nil || !ValidContainerName(v.Container) {
		say("--pause-for-port: the container of the hub could not be read; not run")
		return e2e.ExtraNotRun
	}
	say("--pause-for-port: the upstream container is %s. In another terminal, run", v.Container)
	say("  docker port %s 8082/tcp", v.Container)
	say("  lsof -nP -iTCP:<that port> -sTCP:LISTEN")
	if _, ok := r.prompt.Ask(ctx, "Press Enter when done: "); !ok {
		return e2e.ExtraNotRun
	}
	return e2e.ExtraPassed
}

// waitIdle is #52 (§3.7): no request for 100 s, then tools/list through
// relay A, which passes when it is answered within CallTimeout.
func (r *liveRun) waitIdle(ctx context.Context) e2e.ExtraResult {
	if ctx.Err() != nil {
		return e2e.ExtraNotRun
	}
	say("--wait-idle: no request for 100 s (#52)")
	select {
	case <-time.After(100 * time.Second):
	case <-ctx.Done():
		return e2e.ExtraNotRun
	}
	start := time.Now()
	lctx, cancel := context.WithTimeout(ctx, CallTimeout)
	defer cancel()
	_, err := r.ra.client.ListTools(lctx)
	say("--wait-idle: tools/list after the wait: %s (%d ms)", answerWord(err), time.Since(start).Milliseconds())
	if err != nil {
		return e2e.ExtraFailed
	}
	return e2e.ExtraPassed
}

// answerWord is the fixed word of the result of a request of the extra
// stage.
func answerWord(err error) string {
	switch {
	case err == nil:
		return "answered"
	case errors.Is(err, errRPC):
		return "answered with an error"
	}
	return "no answer (" + fixedClientError(err) + ")"
}

// killUpstream is #50 (§3.7): it kills the upstream container of the hub,
// chosen by the name in meta.json and the key label, only when the docker
// context of the harness is the one of the user's shell and exactly one
// container, with its whole id, the name and the key label, matches (G-1);
// then relay A sends tools/list, and the relay starts the hub again (one more
// approval). It passes when tools/list is answered and a new hub of the key
// runs.
//
// The choice and the kill run the same docker, with the same environment
// (the settings of the user's HOME, no DOCKER_* variable): the same daemon,
// as long as those settings do not change in between. The name of the
// context alone does not show that it is the daemon of the user's shell (two
// settings may give one name to two endpoints); the label and the name of
// the container, which only this hub gives, are what tie it to the run.
func (r *liveRun) killUpstream(ctx context.Context) e2e.ExtraResult {
	if ctx.Err() != nil {
		return e2e.ExtraNotRun
	}
	out, code, err := runCommand(r.dockerPath, []string{"context", "show"}, r.env, CommandTimeout)
	if err != nil || code != 0 || VersionLine(out) == "" || VersionLine(out) != r.cfg.DockerContext {
		say("--kill-upstream: not run: the docker context of the harness is not the one of your shell")
		return e2e.ExtraNotRun
	}
	before, err := r.readHub(ctx)
	if err != nil || before.Problem() != "" || !ValidContainerName(before.Container) {
		say("--kill-upstream: not run: the hub and its container could not be read")
		return e2e.ExtraNotRun
	}
	out, code, err = runCommand(r.dockerPath, KillTargetArgs(r.key, before.Container), r.env, CommandTimeout)
	id, ok := KillTarget(out, before.Container, r.key)
	if err != nil || code != 0 || !ok {
		say("--kill-upstream: not run: not exactly one container has the whole id, the name and the key label")
		return e2e.ExtraNotRun
	}
	// The last look at the cancel, right before the kill (F-8).
	if ctx.Err() != nil {
		return e2e.ExtraNotRun
	}
	if _, code, err := runCommand(r.dockerPath, []string{"kill", id}, r.env, CommandTimeout); err != nil || code != 0 {
		say("--kill-upstream: docker kill did not end with 0 (or within its deadline)")
		r.killed = id
		return e2e.ExtraFailed
	}
	r.killed = id
	say("--kill-upstream: killed %s; approve the 1Password prompt now (the relay starts the hub again)", id)
	start := time.Now()
	_, lerr := r.ra.client.ListTools(ctx)
	say("--kill-upstream: tools/list after the kill: %s (%d ms)", answerWord(lerr), time.Since(start).Milliseconds())
	after, err := r.readHub(ctx)
	switch {
	case err != nil || after.Problem() != "":
		say("--kill-upstream: the hub after the kill is not one hub of the key: %s", hubProblem(after, err))
		return e2e.ExtraFailed
	case SameHub(before, after):
		say("--kill-upstream: the hub is the same as before the kill")
		return e2e.ExtraFailed
	}
	say("--kill-upstream: a new hub runs (see the respawns in `mcp-repo-relay ps` and hub.log on your screen)")
	if lerr != nil {
		return e2e.ExtraFailed
	}
	return e2e.ExtraPassed
}

// hubLogBytes is the size of hub.log of the state directory, -1 when it
// cannot be read.
func (r *liveRun) hubLogBytes() int64 {
	home, err := state.Home(r.env)
	if err != nil {
		return -1
	}
	dir, err := state.Lookup(home, r.key)
	if err != nil || dir == nil {
		return -1
	}
	info, err := os.Lstat(dir.LogPath())
	if err != nil || !info.Mode().IsRegular() {
		return -1
	}
	return info.Size()
}

// cleanup is the second half of §3.9: it ends the relays, stops the hub with
// `stop github --root`, checks hub.lock, the hub pids and the containers, and
// removes the temporary folder only when every check passed (and --keep is
// not given).
func (r *liveRun) cleanup() CleanupChecks {
	var c CleanupChecks
	if r.env == nil {
		return c
	}
	if _, err := r.readHub(context.Background()); err != nil {
		say("cleanup: the hub was not read before its stop")
	}
	// Each wait below has its deadline (F-6): a relay or a command that does
	// not end in time leaves its check not confirmed, and the folder kept.
	c.RelaysEnded = true
	for _, p := range r.relays {
		if !p.stop() {
			c.RelaysEnded = false
		}
	}
	_, code, err := runCommand(r.bin, []string{"stop", serverName, "--root", r.root}, r.env, StopTimeout)
	c.StopOK = err == nil && code == 0
	noStateDir := false
	if home, err := state.Home(r.env); err == nil {
		dir, err := state.Lookup(home, r.key)
		c.LockReleased = err == nil && (dir == nil || LockReleased(dir))
		noStateDir = err == nil && dir == nil
	}
	c.HubsGone = HubsGone(r.hubs, noStateDir, ProcessGone)
	c.NoContainer = r.noContainer("label=" + KeyLabel + "=" + r.key)
	if r.killed != "" && !r.noContainer("id="+r.killed) {
		c.NoContainer = false
	}
	if c.Confirmed() && !r.cfg.Plan.Keep {
		c.Removed = os.RemoveAll(r.tmp) == nil
		if r.shortTmp != "" && os.RemoveAll(r.shortTmp) != nil {
			c.Removed = false
		}
	}
	return c
}

// noContainer reports whether `docker ps -aq --filter <filter>` ended with
// 0 and printed nothing.
func (r *liveRun) noContainer(filter string) bool {
	out, code, err := runCommand(r.dockerPath, []string{"ps", "-aq", "--filter", filter}, r.env, CommandTimeout)
	if err != nil || code != 0 {
		return false
	}
	ids, ok := ContainerIDs(out)
	return ok && len(ids) == 0
}

// report writes the result of the cleanup and what is left.
func (r *liveRun) report(c CleanupChecks) {
	var list, quoted []string
	for _, d := range []string{r.tmp, r.shortTmp} {
		if d != "" {
			list, quoted = append(list, d), append(quoted, ShellQuote(d))
		}
	}
	folders, rm := strings.Join(list, " "), "rm -rf "+strings.Join(quoted, " ")
	switch {
	case !c.Confirmed():
		say("cleanup: not confirmed (%s). Left the temporary folders: %s", strings.Join(c.Failed(), ", "), folders)
		say("  stop the hub and its container as README §7 says (left upstreams), then remove them with: %s", rm)
	case c.Removed:
		say("cleanup: the hub is stopped and the temporary folders are removed")
	case !r.cfg.Plan.Keep:
		say("cleanup: the hub is stopped, but the temporary folders could not be removed: %s (remove them with: %s)", folders, rm)
	default:
		say("cleanup: the hub is stopped; the temporary folders are kept: %s (remove them with: %s)", folders, rm)
	}
}
