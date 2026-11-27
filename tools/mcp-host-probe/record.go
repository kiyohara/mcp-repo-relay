package main

import (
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
