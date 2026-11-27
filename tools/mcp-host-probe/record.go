package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
)

// event is one line of the log (JSON Lines).
type event struct {
	Time string `json:"time"` // UTC, RFC 3339 with nanoseconds
	// Run identifies one probe process: "<pid>@<start time>". A host may start
	// the probe several times, and several probes may share one log.
	Run     string       `json:"run"`
	PID     int          `json:"pid"`
	Label   string       `json:"label,omitempty"`
	Seq     int          `json:"seq"` // 1, 2, 3, ... within the run
	Event   string       `json:"event"`
	Start   *startInfo   `json:"start,omitempty"`
	Message *messageInfo `json:"message,omitempty"`
	Reply   *replyInfo   `json:"reply,omitempty"`
	Exit    *exitInfo    `json:"exit,omitempty"`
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
}

// exitInfo describes why the process ends.
type exitInfo struct {
	// Reason is "stdin_eof", "signal: <name>" or "error: <text>".
	Reason   string `json:"reason"`
	UptimeMS int64  `json:"uptime_ms"`
}

// envValueAllowlist names the variables whose values are recorded. They are
// paths and identifiers that decide where the relay would look for the
// repository, its state directory and its helper commands; none of them
// carries a credential. Everything else is recorded by name only.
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

// secretNameParts makes --record-env refuse names that look like credentials.
// The match is deliberately broad: a refused harmless name costs nothing, a
// recorded token does.
var secretNameParts = []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "KEY", "CREDENTIAL", "AUTH", "COOKIE"}

// looksSecret reports whether an environment variable name suggests that its
// value is a credential.
func looksSecret(name string) bool {
	upper := strings.ToUpper(name)
	for _, part := range secretNameParts {
		if strings.Contains(upper, part) {
			return true
		}
	}
	return false
}

// maxEnvValueBytes bounds a recorded environment value.
const maxEnvValueBytes = 8 * 1024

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
		},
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
	recorded := append(append([]string{}, envValueAllowlist...), opts.recordEnv...)
	for _, name := range recorded {
		value, ok := env[name]
		if !ok {
			continue
		}
		if len(value) > maxEnvValueBytes {
			value = fmt.Sprintf("<omitted: %d bytes>", len(value))
		}
		info.Env[name] = value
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
