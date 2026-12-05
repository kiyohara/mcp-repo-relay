package state

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
)

// MaxConfigBytes is the largest config file that [ReadConfig] reads.
const MaxConfigBytes = 1 << 20

// ErrNotPrivate means that a directory of the state, or the directory of a
// fallback socket, is owned by another user or lets the group or others in.
// Nothing is changed in that case: no chmod.
var ErrNotPrivate = errors.New("state directory must be owned by the current user and not accessible to others")

// Reserved lists the names that cannot be server names because they are, or
// may become, subcommands (docs/design/m2-relay.md §3.5). The comparison is
// exact, as the subcommands are matched.
var Reserved = []string{
	"ps", "stop", "logs", "doctor", "init", "hub", "version", "help",
	"run", "relay", "status",
}

const (
	// gitOutputLimit is how much of the output of git rev-parse is read.
	gitOutputLimit = 4 << 10
	// gitWaitDelay bounds the wait for the output of git after it has exited
	// or has been killed, in case something it started holds the pipe.
	gitWaitDelay = time.Second
	// maxNameLen is the longest server name.
	maxNameLen = 63
	// dirMode is the mode of the directories this package creates.
	dirMode fs.FileMode = 0o700
	// fileMode is the mode of the files this package writes.
	fileMode fs.FileMode = 0o600
	// appName names the directories of this tool.
	appName = "mcp-repo-relay"
)

// errGitOutput is returned when git exits with 0 but its output is not one
// absolute path.
var errGitOutput = errors.New("git rev-parse --show-toplevel printed no usable path; use --root")

// ResolveRoot makes dir, the value of --root, absolute and resolves its
// symbolic links (filepath.EvalSymlinks), so that the same folder always
// gives the same key (README §6.1). It fails when the result is not a
// directory. It does not run git. A relative dir is taken relative to the
// working directory of this process.
func ResolveRoot(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("the root directory must not be empty")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve the root directory: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve the root directory: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve the root directory: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the root %s is not a directory", resolved)
	}
	return resolved, nil
}

// RepoRoot runs `git rev-parse --show-toplevel` in dir and returns its
// output, passed through [ResolveRoot].
//
// git is looked up only in the PATH of env, with [procenv.LookPath] (the
// caller passes env after procenv.CleanPath). When it is not found the
// error wraps [procenv.ErrNotFound]. git gets env as its whole environment
// (GIT_* variables included, as the user set them), /dev/null as stdin, a
// buffer for the first 4 KiB of stdout, and nothing for stderr. ctx bounds the
// run (the caller gives it 10 seconds); when it ends, git is killed.
//
// The error never quotes what git printed. An exit status other than 0 only
// gives the status: git fails like that outside a repository, but also when
// safe.directory refuses the repository, or when /usr/bin/git on a Mac
// without the Command Line Tools asks to install them.
func RepoRoot(ctx context.Context, dir string, env []string) (string, error) {
	gitPath, err := procenv.LookPath("git", env)
	if err != nil {
		return "", fmt.Errorf("git is not in PATH (%w); use --root", err)
	}

	stdout := &limitedBuffer{limit: gitOutputLimit}
	cmd := exec.CommandContext(ctx, gitPath, "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	// Never nil: os/exec would pass the environment of this process.
	cmd.Env = append([]string{}, env...)
	// Stdin and Stderr stay nil, which os/exec turns into /dev/null.
	cmd.Stdout = stdout
	cmd.WaitDelay = gitWaitDelay

	runErr := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("git rev-parse --show-toplevel did not finish: %w", ctxErr)
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return "", fmt.Errorf("git rev-parse --show-toplevel failed (status %d); run inside a git repository or use --root", exitErr.ExitCode())
		}
		return "", fmt.Errorf("run git rev-parse --show-toplevel: %w", runErr)
	}

	if stdout.overflow {
		return "", errGitOutput
	}
	out, ok := bytes.CutSuffix(stdout.buf, []byte("\n"))
	if !ok || len(out) == 0 || !filepath.IsAbs(string(out)) || bytes.ContainsAny(out, "\x00\n") {
		return "", errGitOutput
	}
	return ResolveRoot(string(out))
}

// limitedBuffer keeps the first limit bytes written to it and notes whether
// more came. It never fails a write, so that the writer is not stopped by a
// broken pipe.
type limitedBuffer struct {
	buf      []byte
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	room := b.limit - len(b.buf)
	if len(p) > room {
		b.overflow = true
		b.buf = append(b.buf, p[:max(room, 0)]...)
	} else {
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}

// Key returns the key of a server: the first 16 hexadecimal digits of
// sha256(root + "\x00" + name + "\x00" + config). root is the result of
// [ResolveRoot] or [RepoRoot], and config is the content of the config file
// as read, not as parsed (README §6.1).
func Key(root, name string, config []byte) string {
	data := make([]byte, 0, len(root)+len(name)+len(config)+2)
	data = append(data, root...)
	data = append(data, 0)
	data = append(data, name...)
	data = append(data, 0)
	data = append(data, config...)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

// ConfigPath returns the default config file of a server:
// <root>/.config/mcp-repo-relay/<name>.toml.
func ConfigPath(root, name string) string {
	return filepath.Join(root, ".config", appName, name+".toml")
}

// ReadConfig reads the file at path. A file larger than [MaxConfigBytes]
// is an error, which does not show the content.
func ReadConfig(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read the config file: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read the config file: %w", err)
	}
	if len(data) > MaxConfigBytes {
		return nil, fmt.Errorf("the config file %s is larger than %d bytes", path, MaxConfigBytes)
	}
	return data, nil
}

// ValidName reports whether name can be a server name: it matches
// [A-Za-z0-9][A-Za-z0-9_.-]{0,62}, the form that `hub --name` accepts, and it
// is not in [Reserved].
func ValidName(name string) bool {
	if name == "" || len(name) > maxNameLen {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		case i > 0 && (c == '_' || c == '.' || c == '-'):
		default:
			return false
		}
	}
	return !slices.Contains(Reserved, name)
}

// Home returns the directory below which the state directories are kept:
// XDG_STATE_HOME of env when it is an absolute path, and <HOME>/.local/state
// otherwise. It fails when neither gives an absolute path. It reads env only,
// never the environment of this process.
//
// This is the one place that decides where the state lives; what the MCP
// hosts pass to the relay may change it (docs/design/m2-relay.md §4.3).
func Home(env []string) (string, error) {
	if dir, _ := procenv.Get(env, "XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Clean(dir), nil
	}
	if home, _ := procenv.Get(env, "HOME"); filepath.IsAbs(home) {
		return filepath.Join(home, ".local", "state"), nil
	}
	return "", errors.New("cannot place the state directory: neither XDG_STATE_HOME nor HOME is an absolute path")
}

// Dir is the state directory of one key: <Home>/mcp-repo-relay/<key>/.
type Dir struct {
	// Path is the absolute path of the directory.
	Path string
	// Key is the key whose directory this is.
	Key string
}

// Open creates the state directory of key below home when it is missing,
// with mode 0700 (and its missing parents with 0700 too). It then checks
// that the directory belongs to the current user and that its mode has no
// bits for the group or others, the rule of the hub for the directory of its
// socket (README §10 D33); otherwise the error wraps [ErrNotPrivate]. It
// does not chmod anything.
func Open(home, key string) (*Dir, error) {
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the state home %q is not an absolute path", home)
	}
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, "/\x00") {
		return nil, fmt.Errorf("invalid key %q", key)
	}
	path := filepath.Join(home, appName, key)
	if err := os.MkdirAll(path, dirMode); err != nil {
		return nil, fmt.Errorf("create the state directory: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("check the state directory: %w", err)
	}
	if err := checkPrivateDir(path, info); err != nil {
		return nil, err
	}
	return &Dir{Path: path, Key: key}, nil
}

// checkPrivateDir checks what the hub checks for the directory of its
// socket: info is a directory, it belongs to the current user and its mode
// has no bits for the group or others.
func checkPrivateDir(path string, info fs.FileInfo) error {
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("cannot tell the owner of %s", path)
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %s is owned by another user", ErrNotPrivate, path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%w: %s has mode %04o", ErrNotPrivate, path, perm)
	}
	return nil
}

// LockPath returns <Path>/hub.lock.
func (d *Dir) LockPath() string { return filepath.Join(d.Path, "hub.lock") }

// LogPath returns <Path>/hub.log.
func (d *Dir) LogPath() string { return filepath.Join(d.Path, "hub.log") }

// writeFileAtomic replaces the file name in d with data, mode 0600: it
// writes a new file next to it and renames it over the old one, so that a
// reader sees either the old content or the new one.
func (d *Dir) writeFileAtomic(name string, data []byte) error {
	tmp, err := os.CreateTemp(d.Path, "."+name+".tmp-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	// CreateTemp makes the file with mode 0600 already; the chmod keeps it
	// so whatever the umask is.
	if err := tmp.Chmod(fileMode); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if err := os.Rename(tmpPath, filepath.Join(d.Path, name)); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	ok = true
	return nil
}

// readSmallFile reads the file name in d, up to limit bytes. A larger file
// is an error. A missing file gives an error that is fs.ErrNotExist.
func (d *Dir) readSmallFile(name string, limit int) ([]byte, error) {
	f, err := os.Open(filepath.Join(d.Path, name))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s in %s is larger than %d bytes", name, d.Path, limit)
	}
	return data, nil
}
