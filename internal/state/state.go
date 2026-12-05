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

// gitNotADirectory is the text of the error when git printed an absolute
// path that does not resolve to a directory. The path is not shown: it is
// what git printed.
const gitNotADirectory = "git rev-parse --show-toplevel printed a path that is not a usable directory; use --root"

// ResolveRoot makes dir, the value of --root, absolute and resolves its
// symbolic links (filepath.EvalSymlinks), so that the same folder always
// gives the same key (README §6.1). As realpath(3) does, a ".." after a
// symbolic link goes to the parent of the link's target: dir is not cleaned
// before the links are resolved. It fails when the result is not a
// directory. It does not run git. A relative dir is taken relative to the
// working directory of this process.
func ResolveRoot(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("the root directory must not be empty")
	}
	abs := dir
	if !filepath.IsAbs(dir) {
		wd, err := os.Getwd()
		if err != nil {
			return "", opError("resolve the root directory: find the working directory", err)
		}
		// Not filepath.Join, which would clean "link/.." away.
		abs = wd + string(filepath.Separator) + dir
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", pathError("resolve the root directory", dir, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", pathError("resolve the root directory", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the root %q is not a directory", resolved)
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
// The error never quotes what git printed, on stderr or on stdout. An exit
// status other than 0 only gives the status: git fails like that outside a
// repository, but also when safe.directory refuses the repository, or when
// /usr/bin/git on a Mac without the Command Line Tools asks to install
// them.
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
		return "", opError("git rev-parse --show-toplevel did not finish", ctxErr)
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return "", fmt.Errorf("git rev-parse --show-toplevel failed (status %d); run inside a git repository or use --root", exitErr.ExitCode())
		}
		return "", opError("run git rev-parse --show-toplevel", runErr)
	}

	if stdout.overflow {
		return "", errGitOutput
	}
	out, ok := bytes.CutSuffix(stdout.buf, []byte("\n"))
	if !ok || len(out) == 0 || !filepath.IsAbs(string(out)) || bytes.ContainsAny(out, "\x00\n") {
		return "", errGitOutput
	}
	root, err := ResolveRoot(string(out))
	if err != nil {
		return "", &fsError{msg: gitNotADirectory, err: err}
	}
	return root, nil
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
// is an error, which does not show the content. So is anything but a
// regular file: the file is opened without waiting (a FIFO without a writer
// would block an ordinary open) and checked before it is read.
func ReadConfig(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, pathError("read the config file", path, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, pathError("read the config file", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("the config file %q is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxConfigBytes+1))
	if err != nil {
		return nil, pathError("read the config file", path, err)
	}
	if len(data) > MaxConfigBytes {
		return nil, fmt.Errorf("the config file %q is larger than %d bytes", path, MaxConfigBytes)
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
//
// Two checks go beyond D33, so that the checked directory cannot be
// replaced by another user afterwards: the state directory must not be a
// symbolic link (looked at with Lstat), and <home>/mcp-repo-relay, the
// directory that holds it, must pass the same owner and mode check (a link
// in its place is followed). The directories above are not looked at.
func Open(home, key string) (*Dir, error) {
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the state home %q is not an absolute path", home)
	}
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, "/\x00") {
		return nil, fmt.Errorf("invalid key %q", key)
	}
	app := filepath.Join(home, appName)
	if err := os.MkdirAll(app, dirMode); err != nil {
		return nil, pathError("create the state directory", app, err)
	}
	info, err := os.Stat(app)
	if err != nil {
		return nil, pathError("check the state directory", app, err)
	}
	if err := checkPrivateDir(app, info); err != nil {
		return nil, err
	}

	path := filepath.Join(app, key)
	if err := os.Mkdir(path, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, pathError("create the state directory", path, err)
	}
	info, err = os.Lstat(path)
	if err != nil {
		return nil, pathError("check the state directory", path, err)
	}
	if err := checkPrivateRealDir(path, info); err != nil {
		return nil, err
	}
	return &Dir{Path: path, Key: key}, nil
}

// checkPrivateDir checks what the hub checks for the directory of its
// socket: info is a directory, it belongs to the current user and its mode
// has no bits for the group or others.
func checkPrivateDir(path string, info fs.FileInfo) error {
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("cannot tell the owner of %q", path)
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %q is owned by another user", ErrNotPrivate, path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%w: %q has mode %04o", ErrNotPrivate, path, perm)
	}
	return nil
}

// checkPrivateRealDir is checkPrivateDir for info from Lstat: a symbolic
// link is refused, wherever it points.
func checkPrivateRealDir(path string, info fs.FileInfo) error {
	if info.Mode().Type() == fs.ModeSymlink {
		return fmt.Errorf("%w: %q is a symbolic link", ErrNotPrivate, path)
	}
	return checkPrivateDir(path, info)
}

// LockPath returns <Path>/hub.lock.
func (d *Dir) LockPath() string { return filepath.Join(d.Path, "hub.lock") }

// LogPath returns <Path>/hub.log.
func (d *Dir) LogPath() string { return filepath.Join(d.Path, "hub.log") }

// writeFileAtomic replaces the file name in d with data, mode 0600: it
// writes a new file next to it and renames it over the old one, so that a
// reader sees either the old content or the new one. When mtime is not
// zero, the new file gets it as its modification time before the rename.
// A writer killed in the middle can leave the new file behind, named
// .<name>.tmp-<random>.
func (d *Dir) writeFileAtomic(name string, data []byte, mtime time.Time) error {
	target := filepath.Join(d.Path, name)
	tmp, err := os.CreateTemp(d.Path, "."+name+".tmp-*")
	if err != nil {
		return pathError("write", target, err)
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
		return pathError("write", target, err)
	}
	if _, err := tmp.Write(data); err != nil {
		return pathError("write", target, err)
	}
	if err := tmp.Sync(); err != nil {
		return pathError("write", target, err)
	}
	if err := tmp.Close(); err != nil {
		return pathError("write", target, err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(tmpPath, mtime, mtime); err != nil {
			return pathError("write", target, err)
		}
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return pathError("write", target, err)
	}
	ok = true
	return nil
}

// readSmallFile reads the file name in d, up to limit bytes. A larger file
// is an error. A missing file gives an error that is fs.ErrNotExist.
func (d *Dir) readSmallFile(name string, limit int) ([]byte, error) {
	path := filepath.Join(d.Path, name)
	f, err := os.Open(path)
	if err != nil {
		return nil, pathError("read", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, pathError("read", path, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%q is larger than %d bytes", path, limit)
	}
	return data, nil
}
