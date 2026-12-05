package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Event names of the log.
const (
	eventStart = "start" // the process started; carries startInfo
	eventRecv  = "recv"  // one line arrived on stdin; carries messageInfo
	eventSend  = "send"  // one reply was written to stdout; carries replyInfo
	eventExit  = "exit"  // the process is about to exit; carries exitInfo
	// eventSelfExit is written when the probe has decided to end on its own
	// (--exit-after, --exit-on-tool-call), before it answers or exits. It is
	// what --exit-max counts, so a host that kills the probe right after the
	// decision still adds to the count. Carries selfExitRecord.
	eventSelfExit = "self_exit"
	// eventStop is written when the host stops a probe that lingers
	// (--linger): stdin ended or the first signal arrived. Carries exitInfo in
	// Stop. The exit record follows when the linger time is over.
	eventStop = "stop"
	// eventHeartbeat is written every heartbeatInterval while the probe
	// lingers, so that the time of a SIGKILL, which leaves no record, lies
	// between the last heartbeat and the next one. Carries afterStopInfo.
	eventHeartbeat = "heartbeat"
	// eventAfterStop is a signal or the end of stdin that arrives while the
	// probe lingers. Carries afterStopInfo.
	eventAfterStop = "after_stop"
	// eventDelayHeartbeat is written every delayHeartbeatInterval while the
	// reply to "initialize" is held back (--initialize-delay), so that the
	// time of a SIGKILL lies between the last record and the next heartbeat.
	// Carries delayHeartbeatInfo.
	eventDelayHeartbeat = "delay_heartbeat"
)

// event is one line of the log (JSON Lines).
type event struct {
	Time string `json:"time"` // UTC, RFC 3339 with nanoseconds
	// Run identifies one probe process: "<pid>@<start time>". A host may start
	// the probe several times, and several probes may share one log.
	Run       string              `json:"run"`
	PID       int                 `json:"pid"`
	Label     string              `json:"label,omitempty"`
	Seq       int                 `json:"seq"` // 1, 2, 3, ... within the run
	Event     string              `json:"event"`
	Start     *startInfo          `json:"start,omitempty"`
	Message   *messageInfo        `json:"message,omitempty"`
	Reply     *replyInfo          `json:"reply,omitempty"`
	SelfExit  *selfExitRecord     `json:"self_exit,omitempty"`
	Stop      *exitInfo           `json:"stop,omitempty"`
	AfterStop *afterStopInfo      `json:"after_stop,omitempty"`
	Delay     *delayHeartbeatInfo `json:"delay,omitempty"`
	Exit      *exitInfo           `json:"exit,omitempty"`
}

// startInfo describes how the host started the process.
type startInfo struct {
	Argv       []string `json:"argv"`
	Executable string   `json:"executable,omitempty"`
	PPID       int      `json:"ppid"`
	// Cwd is the working directory (os.Getwd). The relay derives the
	// repository from it (README §4.2, §11-2).
	Cwd      string `json:"cwd"`
	CwdError string `json:"cwd_error,omitempty"`
	// RepoRootFromCwd is the nearest directory at or above Cwd that has a
	// ".git" entry, found without running git. Empty when there is none.
	RepoRootFromCwd string `json:"repo_root_from_cwd"`
	// Env holds the values of the allowlisted variables that are set. No other
	// value is ever recorded.
	Env map[string]string `json:"env"`
	// EnvNames lists the names of all variables, sorted. Names only.
	EnvNames []string `json:"env_names"`
	// Lookup tells where the commands the relay and the hub need would
	// resolve. Nothing is executed.
	Lookup map[string]lookupInfo `json:"lookup"`
	// Stdio tells what stdin, stdout and stderr are: "pipe", "tty", "file",
	// "socket", "other" or "unknown".
	Stdio   map[string]string `json:"stdio"`
	Options optionsInfo       `json:"options"`
	// SelfExit tells whether this run may end on its own. Present only when
	// --exit-after or --exit-on-tool-call is given.
	SelfExit *selfExitState `json:"self_exit,omitempty"`
}

// selfExitState is the decision, at start, whether the run may end on its
// own (--exit-max).
type selfExitState struct {
	// Armed is true when the run may end on its own.
	Armed bool `json:"armed"`
	// Before is the number of self_exit records with the same label that the
	// log held when this run started.
	Before int `json:"before"`
	Max    int `json:"max"`
	// Problem says why the log could not be counted. The run is then not
	// armed: without a count, the chain of restarts would have no bound.
	Problem string `json:"problem,omitempty"`
}

// selfExitRecord is the decision to end on its own.
type selfExitRecord struct {
	// Trigger is "exit-after" or "exit-on-tool-call".
	Trigger  string `json:"trigger"`
	ExitCode int    `json:"exit_code"`
}

// delayHeartbeatInfo is a heartbeat written while the reply to "initialize"
// is held back.
type delayHeartbeatInfo struct {
	// N numbers the heartbeats of the run: 1, 2, 3, ...
	N int `json:"n"`
	// SinceRequestMS is the time since the "initialize" request.
	SinceRequestMS int64 `json:"since_request_ms"`
}

// afterStopInfo describes a heartbeat, or a signal or the end of stdin that
// arrived while the probe lingered after the host stopped it.
type afterStopInfo struct {
	// What is "signal: <name>", "stdin_eof" or "stdin_error"; empty for a
	// heartbeat.
	What string `json:"what,omitempty"`
	// N numbers the heartbeats of the run: 1, 2, 3, ...
	N int `json:"n,omitempty"`
	// AfterStopMS is the time since the stop record.
	AfterStopMS int64 `json:"after_stop_ms"`
}

// lookupInfo is the result of resolving one command name.
type lookupInfo struct {
	// Path is where the name resolves in PATH as the host passed it. Empty
	// when it is not found.
	Path string `json:"path"`
	// WithSupplement is where it resolves after appending the directories of
	// README §5.1 (D20) that are not in PATH yet.
	WithSupplement string `json:"with_supplement"`
}

// optionsInfo repeats the response options the process was started with, so
// that each run in the log explains its own replies.
type optionsInfo struct {
	DiscoverErrorCode    int             `json:"discover_error_code"`
	DiscoverErrorMessage string          `json:"discover_error_message"`
	DiscoverErrorData    json.RawMessage `json:"discover_error_data,omitempty"`
	InitializeVersion    string          `json:"initialize_version,omitempty"`
	RecordEnv            []string        `json:"record_env,omitempty"`
	InitializeDelayMS    int64           `json:"initialize_delay_ms,omitempty"`
	ExitAfterMS          int64           `json:"exit_after_ms,omitempty"`
	ExitOnToolCall       bool            `json:"exit_on_tool_call,omitempty"`
	// ExitCode and ExitMax are recorded only when the run may end on its own.
	ExitCode            *int  `json:"exit_code,omitempty"`
	ExitMax             int   `json:"exit_max,omitempty"`
	LingerMS            int64 `json:"linger_ms,omitempty"`
	HeartbeatIntervalMS int64 `json:"heartbeat_interval_ms,omitempty"`
	// DelayHeartbeatIntervalMS is recorded with --initialize-delay.
	DelayHeartbeatIntervalMS int64 `json:"delay_heartbeat_interval_ms,omitempty"`
}

// messageInfo describes one line received on stdin. It holds names and
// protocol metadata, never the full body: tool arguments and other parameter
// values are not recorded.
type messageInfo struct {
	Bytes int    `json:"bytes"`
	Kind  string `json:"kind"`
	// Problem says why Kind is "invalid".
	Problem   string          `json:"problem,omitempty"`
	BatchSize int             `json:"batch_size,omitempty"`
	ID        json.RawMessage `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	ParamKeys []string        `json:"param_keys,omitempty"`
	// ProtocolVersion is params.protocolVersion of "initialize".
	ProtocolVersion string `json:"protocol_version,omitempty"`
	// MetaKeys are the names in params._meta. MetaProtocolVersion is the value
	// of the per-request protocol version that 2026-07-28 puts there.
	MetaKeys            []string `json:"meta_keys,omitempty"`
	MetaProtocolVersion string   `json:"meta_protocol_version,omitempty"`
	// ClientInfo and Capabilities come from the "initialize" parameters or,
	// for 2026-07-28, from params._meta.
	ClientInfo   json.RawMessage `json:"client_info,omitempty"`
	Capabilities json.RawMessage `json:"capabilities,omitempty"`
	// ToolName and ArgumentKeys describe "tools/call". Argument values are not
	// recorded.
	ToolName     string   `json:"tool_name,omitempty"`
	ArgumentKeys []string `json:"argument_keys,omitempty"`
}

// replyInfo describes one reply written to stdout.
type replyInfo struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method,omitempty"` // the method being answered
	// ProtocolVersion is the version in the "initialize" result.
	ProtocolVersion string `json:"protocol_version,omitempty"`
	ErrorCode       *int   `json:"error_code,omitempty"`
	ErrorMessage    string `json:"error_message,omitempty"`
	// HeldMS is how long the request waited for its reply because of
	// --initialize-delay. Absent for a reply written at once.
	HeldMS *int64 `json:"held_ms,omitempty"`
}

// exitInfo describes why the process ends (the exit record), or why the
// host stopped a lingering probe (the stop record).
type exitInfo struct {
	// Reason is "stdin_eof", "signal: <name>", "error: <text>", or, when the
	// probe ends on its own, selfExitPrefix and the trigger
	// ("self: exit-after", "self: exit-on-tool-call").
	Reason   string `json:"reason"`
	UptimeMS int64  `json:"uptime_ms"`
	// ExitCode is the exit status the process is about to return. Only on the
	// exit record.
	ExitCode *int `json:"exit_code,omitempty"`
	// InitializePendingMS is set when the host stopped the probe while the
	// reply to "initialize" was held back (--initialize-delay): how long the
	// request had waited.
	InitializePendingMS *int64 `json:"initialize_pending_ms,omitempty"`
	// HeldUnanswered counts the messages, "initialize" included, that were
	// held back and never answered.
	HeldUnanswered int `json:"held_unanswered,omitempty"`
	// LingeredMS is the time from the stop record to the exit (--linger).
	// Only on the exit record.
	LingeredMS *int64 `json:"lingered_ms,omitempty"`
}

// envValueAllowlist names the variables whose values are recorded. They are
// paths and identifiers that decide where the relay would look for the
// repository, its state directory and its helper commands; none of them
// carries a credential. Everything else is recorded by name only, unless
// --record-env names it and its value passes recordableValue.
var envValueAllowlist = []string{
	"PATH",
	"PWD",
	"HOME",
	"TMPDIR",
	"SHELL",
	"LANG",
	"TERM",
	"TERM_PROGRAM",
	"__CFBundleIdentifier", // the macOS app that started the process tree
	"XDG_STATE_HOME",
	"XDG_CONFIG_HOME",
	"XDG_RUNTIME_DIR",
	"CLAUDE_PROJECT_DIR",
}

// summaryEnvNames are the variables whose values the summary prints: the
// ones that decide where the relay puts its state directory and its socket
// (C6 of the M2 relay design), and the project directory Claude Code
// passes. Every name must be in envValueAllowlist (a test checks it). The
// summary looks values up by these names only, so a value recorded through
// --record-env never reaches it.
var summaryEnvNames = []string{"HOME", "TMPDIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR", "CLAUDE_PROJECT_DIR"}

// --record-env is guarded twice, because a value that reaches the log cannot
// be taken back: the name must not look like a credential (looksSecret), and
// the value must look like a path or a short word (recordableValue). Both
// rules are deliberately broad. A refused harmless value costs one more look
// at the name list; a recorded token does not have a cheap fix.

// secretNameParts are refused anywhere in the upper-cased name. They cover
// credentials (TOKEN, PASS as in PASSWORD and PGPASS, KEY, SESSION as in
// OP_SESSION_*) and values that often embed one (URL and DSN as in
// DATABASE_URL, CONN as in a connection string).
var secretNameParts = []string{
	"TOKEN", "SECRET", "PASS", "KEY", "CRED", "AUTH", "COOKIE", "SESSION",
	"PRIVATE", "CERT", "SIGN", "JWT", "BEARER", "OTP", "NONCE", "SALT", "SEED",
	"URL", "URI", "DSN", "CONN", "LOGIN", "API", "WEBHOOK",
}

// secretNameWords are refused only as a whole word of the name, where words
// are separated by anything that is not a letter or a digit. They are too
// short to match anywhere: PAT (GITHUB_PAT, GH_PAT) is also the start of PATH.
var secretNameWords = []string{"PAT", "PIN", "PW", "PWD", "PSK", "SAS", "SIG"}

// looksSecret reports whether an environment variable name suggests that its
// value is, or contains, a credential.
func looksSecret(name string) bool {
	if name == "PWD" { // the working directory, not a password (MYSQL_PWD is one)
		return false
	}
	upper := strings.ToUpper(name)
	for _, part := range secretNameParts {
		if strings.Contains(upper, part) {
			return true
		}
	}
	words := strings.FieldsFunc(upper, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
	for _, word := range words {
		if slices.Contains(secretNameWords, word) {
			return true
		}
	}
	return false
}

// credentialValuePrefixes start well-known token formats.
var credentialValuePrefixes = []string{
	"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "sk-",
	"xox", "AKIA", "ASIA", "ops_", "eyJ", "AIza", "npm_", "pypi-", "hf_",
}

// maxShortWordBytes bounds what recordableValue accepts as a short word.
const maxShortWordBytes = 12

// recordableValue reports whether a value named by --record-env may be
// copied into the log. What the probe is after are directories (a workspace
// or project folder) and switches ("1", "auto", "v2"), so only those shapes
// pass:
//
//   - a path, or a list of paths separated by ":", in which every element is
//     absolute and starts with a top-level directory that exists on this
//     machine (so that an opaque string that merely begins with "/" fails);
//   - a word of at most maxShortWordBytes letters, digits, ".", and "-".
//
// Anything else, and anything that starts like a known token format, is
// withheld.
func recordableValue(value string) bool {
	if value == "" {
		return true
	}
	for _, prefix := range credentialValuePrefixes {
		if strings.HasPrefix(value, prefix) {
			return false
		}
	}
	if strings.HasPrefix(value, "/") {
		for _, element := range strings.Split(value, ":") {
			if !startsWithExistingTopLevelDir(element) {
				return false
			}
		}
		return true
	}
	if len(value) > maxShortWordBytes {
		return false
	}
	for _, r := range value {
		isWordRune := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-'
		if !isWordRune {
			return false
		}
	}
	return true
}

// startsWithExistingTopLevelDir reports whether path is "/" or begins with
// "/<name>" where /<name> exists. It only looks at file metadata.
func startsWithExistingTopLevelDir(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "\n\r\x00") {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimLeft(path, "/"), "/")
	if first == "" {
		return true
	}
	_, err := os.Lstat("/" + first)
	return err == nil
}

// maxEnvValueBytes bounds a recorded environment value.
const maxEnvValueBytes = 8 * 1024

// boundedValue replaces an oversized value with a placeholder.
func boundedValue(value string) string {
	if len(value) > maxEnvValueBytes {
		return fmt.Sprintf("<omitted: %d bytes>", len(value))
	}
	return value
}

// lookupNames are the commands whose resolution is recorded: the relay
// itself, and what the relay and the hub start (README §5.1).
var lookupNames = []string{"mcp-repo-relay", "git", "op", "docker"}

// recorder appends events to the log file. It is used from one goroutine.
type recorder struct {
	file  *os.File
	run   string
	pid   int
	label string
	seq   int
	now   func() time.Time
}

// openRecorder opens the log for appending. The directory must exist: a
// mistyped path should fail instead of creating directories somewhere.
func openRecorder(path, label string, pid int, start time.Time, now func() time.Time) (*recorder, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cannot open the log: %w", err)
	}
	return &recorder{
		file:  file,
		run:   fmt.Sprintf("%d@%s", pid, start.UTC().Format(time.RFC3339Nano)),
		pid:   pid,
		label: label,
		now:   now,
	}, nil
}

// write appends one event as a single line with a single write call, so that
// lines of several probe processes sharing the log do not interleave.
func (r *recorder) write(e event) error {
	r.seq++
	e.Time = r.now().UTC().Format(time.RFC3339Nano)
	e.Run, e.PID, e.Label, e.Seq = r.run, r.pid, r.label, r.seq
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("cannot encode a log record: %w", err)
	}
	if _, err := r.file.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("cannot write the log: %w", err)
	}
	return nil
}

func (r *recorder) close() error {
	return r.file.Close()
}

// collectStart gathers the start record. It reads the environment and the
// file system but runs nothing.
func collectStart(p *process, opts *serveOptions) *startInfo {
	info := &startInfo{
		Argv:   p.args,
		PPID:   os.Getppid(),
		Env:    map[string]string{},
		Lookup: map[string]lookupInfo{},
		Stdio: map[string]string{
			"stdin":  describeStream(p.stdin),
			"stdout": describeStream(p.stdout),
			"stderr": describeStream(p.stderr),
		},
		Options: optionsInfo{
			DiscoverErrorCode:    opts.discoverCode,
			DiscoverErrorMessage: opts.discoverMessage,
			DiscoverErrorData:    opts.discoverData,
			InitializeVersion:    opts.initializeVersion,
			RecordEnv:            opts.recordEnv,
			InitializeDelayMS:    opts.initializeDelay.Milliseconds(),
			ExitAfterMS:          opts.exitAfter.Milliseconds(),
			ExitOnToolCall:       opts.exitOnToolCall,
			LingerMS:             opts.linger.Milliseconds(),
		},
	}
	if opts.selfExitRequested() {
		code := opts.exitCode
		info.Options.ExitCode = &code
		info.Options.ExitMax = opts.exitMax
	}
	if opts.linger > 0 {
		info.Options.HeartbeatIntervalMS = heartbeatInterval.Milliseconds()
	}
	if opts.initializeDelay > 0 {
		info.Options.DelayHeartbeatIntervalMS = delayHeartbeatInterval.Milliseconds()
	}
	if exe, err := os.Executable(); err == nil {
		info.Executable = exe
	}
	cwd, err := p.getwd()
	if err != nil {
		info.CwdError = err.Error()
	} else {
		info.Cwd = cwd
		info.RepoRootFromCwd = repoRootFrom(cwd)
	}

	env := map[string]string{}
	for _, entry := range p.environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" {
			continue
		}
		env[name] = value
		info.EnvNames = append(info.EnvNames, name)
	}
	sort.Strings(info.EnvNames)
	for _, name := range envValueAllowlist {
		if value, ok := env[name]; ok {
			info.Env[name] = boundedValue(value)
		}
	}
	for _, name := range opts.recordEnv {
		value, ok := env[name]
		if !ok || slices.Contains(envValueAllowlist, name) {
			continue
		}
		if !recordableValue(value) {
			info.Env[name] = fmt.Sprintf("<withheld: %d bytes; --record-env keeps only paths and short words>", len(value))
			continue
		}
		info.Env[name] = boundedValue(value)
	}

	pathList := env["PATH"]
	supplemented := supplementPath(pathList, p.supplementDirs)
	for _, name := range lookupNames {
		info.Lookup[name] = lookupInfo{
			Path:           findInPath(pathList, name),
			WithSupplement: findInPath(supplemented, name),
		}
	}
	return info
}

// describeStream classifies a standard stream without reading from it.
func describeStream(stream any) string {
	statter, ok := stream.(interface{ Stat() (os.FileInfo, error) })
	if !ok {
		return "other"
	}
	info, err := statter.Stat()
	if err != nil {
		return "unknown"
	}
	mode := info.Mode()
	switch {
	case mode&os.ModeNamedPipe != 0:
		return "pipe"
	case mode&os.ModeSocket != 0:
		return "socket"
	case mode&os.ModeCharDevice != 0:
		return "tty"
	case mode.IsRegular():
		return "file"
	default:
		return "other"
	}
}

// repoRootFrom returns the nearest directory at or above dir that contains a
// ".git" entry (a directory in a normal checkout, a file in a git worktree),
// or "" when there is none. It approximates `git rev-parse --show-toplevel`
// without running git.
func repoRootFrom(dir string) string {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// supplementPath appends the directories that are not in pathList yet, in the
// given order (README §5.1, D20).
func supplementPath(pathList string, dirs []string) string {
	present := map[string]bool{}
	for _, dir := range filepath.SplitList(pathList) {
		present[dir] = true
	}
	result := pathList
	for _, dir := range dirs {
		if present[dir] {
			continue
		}
		present[dir] = true
		if result != "" {
			result += string(os.PathListSeparator)
		}
		result += dir
	}
	return result
}

// findInPath returns the first executable regular file called name in the
// absolute directories of pathList, or "". It only inspects file metadata; it
// never runs what it finds. Relative and empty PATH elements are skipped,
// because what they resolve to depends on the working directory.
func findInPath(pathList, name string) string {
	for _, dir := range filepath.SplitList(pathList) {
		if !filepath.IsAbs(dir) {
			continue
		}
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate
	}
	return ""
}

// countSelfExits counts the self_exit records with the given label in the
// log at path. Lines that are not records are skipped: they cannot be self
// exits of a probe, and every probe adds its own record whole.
func countSelfExits(path, label string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = file.Close() }()
	reader := bufio.NewReader(file)
	count := 0
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Event string `json:"event"`
				Label string `json:"label"`
			}
			if json.Unmarshal(line, &e) == nil && e.Event == eventSelfExit && e.Label == label {
				count++
			}
		}
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return 0, err
		}
	}
}

// readEvents decodes a log. It fails on the first line that is not a record.
func readEvents(r io.Reader) ([]event, error) {
	decoder := json.NewDecoder(r)
	var events []event
	for {
		var e event
		err := decoder.Decode(&e)
		if errors.Is(err, io.EOF) {
			return events, nil
		}
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", len(events)+1, err)
		}
		events = append(events, e)
	}
}
