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
// The other checks keep another user from replacing the checked directory
// afterwards (the returned path is used again by TryLock and the records):
//
//   - The state directory must not be a symbolic link (looked at with
//     Lstat).
//   - <home>/mcp-repo-relay, the directory that holds it, must belong to the
//     current user, and the group and others must not be able to write it
//     (0700 and 0755 pass; 0775 and 0757 do not). A link in its place is
//     followed.
//   - No other user may be able to replace a name on the way to
//     <home>/mcp-repo-relay: each directory in which a name is looked up,
//     from "/" and through the targets of symbolic links, belongs to the
//     current user or root, and either the group and others cannot write it,
//     or it has the sticky bit (like /tmp) and the entry looked up belongs to
//     the current user or root.
//
// So the usual ~/.local/state passes, as does an XDG_STATE_HOME of the
// current user with mode 0700 or 0755, and a HOME or XDG_STATE_HOME reached
// through a symbolic link (macOS's /var to /private/var, say), and a
// directory of the current user in /tmp. A state home or a directory above
// it that the group or others can write without the sticky bit is refused
// (mode 0777, 0770, and also 0775, which a umask of 002 gives), and so is a
// directory of another user on the way, or a link of another user in /tmp.
// When the check fails before anything is created, nothing is created.
// After the creation it is made again, and then a name on the way that is
// missing is an error too.
func Open(home, key string) (*Dir, error) {
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the state home %q is not an absolute path", home)
	}
	if err := checkKey(key); err != nil {
		return nil, err
	}
	app := filepath.Join(home, appName)
	// Before anything is created, and again after (another user may have
	// made a missing name first, in a directory with the sticky bit); after,
	// every name on the way must exist.
	if err := checkNotReplaceable(app, placeCheck{what: "check the state directory"}); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(app, dirMode); err != nil {
		return nil, pathError("create the state directory", app, err)
	}
	if openHook != nil {
		openHook("created")
	}
	if err := checkNotReplaceable(app, placeCheck{what: "check the state directory", mustExist: true}); err != nil {
		return nil, err
	}
	if openHook != nil {
		openHook("checked")
	}
	info, err := os.Stat(app)
	if err != nil {
		return nil, pathError("check the state directory", app, err)
	}
	if err := checkOwnedDir(app, info, 0o022); err != nil {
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

// checkKey refuses a key that cannot be the name of one directory below
// <home>/mcp-repo-relay.
func checkKey(key string) error {
	if key == "" || key == "." || key == ".." || strings.ContainsAny(key, "/\x00") {
		return fmt.Errorf("invalid key %q", key)
	}
	return nil
}

// openHook is nil except in tests: a seam to change the tree while Open
// runs. Open calls it with "created" after it has created the missing
// directories of the state home, and with "checked" after it has checked
// them again.
var openHook func(step string)

// maxLinks is the number of symbolic links that checkNotReplaceable follows
// before it gives up (Linux's limit for one lookup).
const maxLinks = 40

// checkNotReplaceable checks that no other user can replace a name on the
// way to path, an absolute path without "." or ".." (as filepath.Join gives).
// It looks the path up one name at a time, following symbolic links as the
// kernel does (an absolute target starts again at "/", a relative one goes
// on from the directory that holds the link, ".." goes to the parent of the
// real directory). Each directory in which a name is looked up must belong
// to the current user or root, and either others and the group cannot write
// it, or it has the sticky bit and the entry looked up belongs to the
// current user or root (in such a directory only the owner of an entry can
// rename or remove it). Before Open creates anything, it stops without an
// error at the first name that does not exist (Open creates the rest, with
// mode 0700); after, with c.mustExist, a missing name is an error that
// wraps [ErrNotPrivate] (someone removed it meanwhile).
//
// Only a part of path is shown in its errors: the target of a link, which
// whoever made the link chose, is not. With c.subject, path is not shown
// either (it came from a record).
func checkNotReplaceable(path string, c placeCheck) error {
	uid := os.Geteuid()
	trusted := func(info fs.FileInfo) bool {
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && (int(stat.Uid) == uid || stat.Uid == 0)
	}
	subject := c.subject
	if subject == "" {
		subject = fmt.Sprintf("%q", path)
	}
	fail := func(err error) error {
		return &fsError{msg: fmt.Sprintf("%s %s: %s", c.what, subject, errorClass(err)), err: err}
	}
	// shown names the directory in an error: dir while no link has been
	// followed (then it is a part of path), and "" after that or with
	// c.subject.
	refuse := func(shown, why string) error {
		if shown == "" {
			return fmt.Errorf("%w: %s is reached through a directory that %s", ErrNotPrivate, subject, why)
		}
		return fmt.Errorf("%w: %s is below %q, which %s", ErrNotPrivate, subject, shown, why)
	}

	dir := "/"
	names := strings.Split(path, "/")
	links := 0
	for len(names) > 0 {
		name := names[0]
		names = names[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			dir = filepath.Dir(dir)
			continue
		}

		dirInfo, err := os.Lstat(dir)
		if err != nil {
			return fail(err)
		}
		if !dirInfo.IsDir() {
			return fail(syscall.ENOTDIR)
		}
		shown := ""
		if links == 0 && c.subject == "" {
			shown = dir
		}
		if !trusted(dirInfo) {
			return refuse(shown, "is owned by another user")
		}
		next := filepath.Join(dir, name)
		info, err := os.Lstat(next)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail(err)
		}
		if perm := dirInfo.Mode().Perm(); perm&0o022 != 0 {
			if dirInfo.Mode()&fs.ModeSticky == 0 {
				return refuse(shown, fmt.Sprintf("the group or others can write (mode %04o); remove their write permission from that directory (chmod g-w, or chmod go-w)", perm))
			}
			if info != nil && !trusted(info) {
				return refuse(shown, "others can write, and the entry in it on the way belongs to another user")
			}
		}
		if info == nil {
			if c.mustExist {
				return fmt.Errorf("%w: a directory on the way to %s went missing after it was created; something else is changing it", ErrNotPrivate, subject)
			}
			return nil
		}

		if info.Mode().Type() == fs.ModeSymlink {
			links++
			if links > maxLinks {
				return fail(syscall.ELOOP)
			}
			target, err := os.Readlink(next)
			if err != nil {
				return fail(err)
			}
			if filepath.IsAbs(target) {
				dir = "/"
			}
			names = append(strings.Split(target, "/"), names...)
			continue
		}
		if !info.IsDir() {
			return fail(syscall.ENOTDIR)
		}
		dir = next
	}
	return nil
}

// placeCheck tells checkNotReplaceable how to check and how to report.
type placeCheck struct {
	// what is what is being done, for errors of the operating system
	// ("check the state directory").
	what string
	// mustExist makes a missing name an error.
	mustExist bool
	// subject, when set, names the path in errors instead of the path
	// itself, and no directory on the way is named.
	subject string
}

// checkOwnedDir checks that info is a directory, that it belongs to the
// current user, and that its mode has none of the bits of mask.
func checkOwnedDir(path string, info fs.FileInfo, mask fs.FileMode) error {
	return dirError(fmt.Sprintf("%q", path), info, mask)
}

// checkPrivateRealDir checks what the hub checks for the directory of its
// socket (README §10 D33), with info from Lstat: info is a directory, not a
// symbolic link (wherever it points), it belongs to the current user and
// its mode has no bits for the group or others.
func checkPrivateRealDir(path string, info fs.FileInfo) error {
	return realDirError(fmt.Sprintf("%q", path), info)
}

// realDirError is dirError with mask 0077 for info from Lstat: a symbolic
// link is refused, wherever it points.
func realDirError(subject string, info fs.FileInfo) error {
	if info.Mode().Type() == fs.ModeSymlink {
		return fmt.Errorf("%w: %s is a symbolic link", ErrNotPrivate, subject)
	}
	return dirError(subject, info, 0o077)
}

// dirError checks that info is a directory that belongs to the current user
// and whose mode has none of the bits of mask. Its errors start with
// subject, the words that name the directory (a quoted path, or words
// for a path that may not be shown).
func dirError(subject string, info fs.FileInfo, mask fs.FileMode) error {
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", subject)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("cannot tell the owner of %s", subject)
	}
	if int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%w: %s is owned by another user", ErrNotPrivate, subject)
	}
	if perm := info.Mode().Perm(); perm&mask != 0 {
		hint := "remove the permissions of the group and others from it (chmod go-rwx)"
		if mask == 0o022 {
			hint = "remove the write permission of the group and others from it (chmod g-w, or chmod go-w)"
		}
		return fmt.Errorf("%w: %s has mode %04o; %s", ErrNotPrivate, subject, perm, hint)
	}
	return nil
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

// readSmallFile reads the file name in d, up to limit bytes, opened with
// [OpenPrivate]. A larger file is an error. A missing file gives an error
// that is fs.ErrNotExist; anything that OpenPrivate refuses (a symbolic link,
// a FIFO, a file of another user or one with bits for the group or others)
// is an error too, and the file is left as it is.
func (d *Dir) readSmallFile(name string, limit int) ([]byte, error) {
	path := filepath.Join(d.Path, name)
	f, err := OpenPrivate(path)
	if err != nil {
		return nil, err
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
