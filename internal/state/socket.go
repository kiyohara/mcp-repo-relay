package state

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
)

const (
	// socketName is the socket in the state directory.
	socketName = "hub.sock"
	// socketPathName is the record of a socket outside the state directory.
	socketPathName = "socket-path"
	// maxSocketPathRecord bounds what is read of the record. A valid record
	// is far shorter: one path that fits into a socket address.
	maxSocketPathRecord = 4 << 10
	// defaultTempDir is used for the fallback socket when env has no
	// absolute TMPDIR.
	defaultTempDir = "/tmp"
)

// SocketPath returns the path of the hub's socket for this key.
//
// When <Path>/hub.sock fits into limit bytes, it is that path, whatever
// else exists. Otherwise it is the path recorded in <Path>/socket-path by
// the relay that chose a fallback (see [Dir.ChooseFallbackSocket]). Without
// a record, path is "" and ok is false.
//
// Each call reads the record again, and checks the directory of the
// recorded path with Lstat: it must be a directory, not a symbolic link,
// owned by the current user, with no bits for the group or others, and no
// other user may be able to replace a name on the way to it, by the rule of
// [Open] for the directories above the state directory (otherwise the error
// wraps [ErrNotPrivate]). A record that does not start
// with "/", is not clean, holds more than one line, or does not fit into
// limit is an error.
//
// One exception to "anything wrong is an error" (docs/dev/design/m2-relay/
// §3.1): when the directory of the recorded path does not exist (Lstat
// reports ENOENT; a temporary directory cleaned up since the record was
// written), path is "" and ok is false, as without a record, and there is
// no error. No hub can listen there. ok=false does not tell that the hub is
// gone: the caller keeps calling SocketPath on every round of its wait, and
// only a relay that has taken the lock chooses a new path.
//
// The caller calls it again on every round of its wait for the hub, because
// another relay may write the record meanwhile (§4.4, §5.5).
func (d *Dir) SocketPath(limit int) (path string, ok bool, err error) {
	return d.socketPath(limit, false)
}

// BoundSocketPath is SocketPath (M2) for the operation commands, with one
// more check: a recorded path counts only when its file name is this
// directory's fallback name (D75), which depends on Path. A recorded path
// with another name is an error. It creates nothing and does not read TMPDIR.
//
// The name is checked before the directory of the recorded path, so a
// record with another name is an error even when that directory is gone.
// The other rules, the exception for a directory that is gone included, are
// those of [Dir.SocketPath]. The errors do not quote the record.
func (d *Dir) BoundSocketPath(limit int) (path string, ok bool, err error) {
	return d.socketPath(limit, true)
}

// socketPath is SocketPath, and BoundSocketPath when bound is true.
func (d *Dir) socketPath(limit int, bound bool) (path string, ok bool, err error) {
	if own := filepath.Join(d.Path, socketName); len(own) <= limit {
		return own, true, nil
	}
	data, err := d.readSmallFile(socketPathName, maxSocketPathRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// The errors name the record, not what it holds: whatever wrote the
	// file chose that text.
	record := filepath.Join(d.Path, socketPathName)
	recorded := string(bytes.TrimSuffix(data, []byte("\n")))
	if err := checkRecordedSocket(recorded, limit); err != nil {
		return "", false, fmt.Errorf("the socket path recorded in %q: %w", record, err)
	}
	if bound && filepath.Base(recorded) != fallbackSocketName(d.Path) {
		return "", false, fmt.Errorf("the socket path recorded in %q does not have the name of this state directory's fallback socket", record)
	}
	dir := filepath.Dir(recorded)
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, &fsError{msg: fmt.Sprintf("check the directory of the socket path recorded in %q: %s", record, errorClass(err)), err: err}
	}
	subject := fmt.Sprintf("the directory of the socket path recorded in %q", record)
	if err := realDirError(subject, info); err != nil {
		return "", false, err
	}
	if err := checkNotReplaceable(dir, placeCheck{what: "check", mustExist: true, subject: subject}); err != nil {
		return "", false, err
	}
	return recorded, true, nil
}

// checkRecordedSocket checks the form of a socket path that is, or is to
// be, recorded. The errors do not quote the path.
func checkRecordedSocket(p string, limit int) error {
	switch {
	case p == "" || p[0] != '/':
		return errors.New("not an absolute path")
	case strings.ContainsAny(p, "\x00\n\r"):
		return errors.New("not a single line")
	case filepath.Clean(p) != p || filepath.Dir(p) == p:
		return errors.New("not a clean path of a file")
	case len(p) > limit:
		return fmt.Errorf("%d bytes, over the limit of %d", len(p), limit)
	}
	return nil
}

// ChooseFallbackSocket chooses the socket path for when <Path>/hub.sock is
// too long: <TMPDIR or /tmp>/mcp-repo-relay-<uid>/<hash>.sock, where <hash>
// is the first 16 hexadecimal digits of sha256("fallback-socket" + "\x00" +
// Path) (docs/dev/design/m2-relay/ §4.4). The name depends on the state
// directory, not only on the key: two state directories of one key (two
// XDG_STATE_HOME values, say) under one TMPDIR choose different paths, as
// their locks and records are different too. TMPDIR is read from env, and
// only an absolute value counts. The path must pass the
// checks that [Dir.SocketPath] makes on a record (one clean line that fits
// into limit); otherwise it is an error and nothing is created. It then
// creates the directory with mode 0700 when it is missing, checks it with
// Lstat as [Dir.SocketPath] does (an existing directory is checked the same
// way, and a symbolic link is refused even when it points to a private
// directory), and records the path in <Path>/socket-path (mode 0600,
// replaced with a rename). The directories above it get the check of
// [Open], before the directory is created (a TMPDIR that the group or
// others can write without the sticky bit is refused, and nothing is
// created) and again after.
//
// Only a relay that holds the lock calls it. It overwrites the record: a
// caller that has to clean up the socket of an earlier record reads that
// record with [Dir.SocketPath] first.
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error) {
	dir := filepath.Join(fallbackSocketBase(env), fmt.Sprintf("%s-%d", appName, os.Geteuid()))
	path := filepath.Join(dir, fallbackSocketName(d.Path))
	if len(path) > limit {
		return "", fmt.Errorf("the socket path %q is %d bytes, over the limit of %d; use a shorter XDG_STATE_HOME or TMPDIR", path, len(path), limit)
	}
	if err := checkRecordedSocket(path, limit); err != nil {
		return "", fmt.Errorf("cannot use TMPDIR for the socket (%w); use another XDG_STATE_HOME or TMPDIR", err)
	}
	// The directories above get the check of Open, before anything is
	// created and again after.
	if err := checkNotReplaceable(dir, placeCheck{what: "check the socket directory"}); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", pathError("create the socket directory", dir, err)
	}
	if err := checkNotReplaceable(dir, placeCheck{what: "check the socket directory", mustExist: true}); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", pathError("check the socket directory", dir, err)
	}
	if err := checkPrivateRealDir(dir, info); err != nil {
		return "", err
	}
	if err := d.writeFileAtomic(socketPathName, []byte(path+"\n"), time.Time{}); err != nil {
		return "", err
	}
	return path, nil
}

// CheckFallbackSocket tells, for the operation commands (doctor), whether
// [Dir.ChooseFallbackSocket] with env and limit would succeed, without
// creating, writing or changing anything. It returns the path that
// ChooseFallbackSocket would choose (also with an error) and makes the same
// checks, in the same order, on the same pieces: the form and length of the
// path, the check of [Open] for the directories above the fallback directory,
// and, when that directory exists, the check after its creation and the
// check that it is a private real directory of the current user. Where
// ChooseFallbackSocket would create the missing directory (one Mkdir, of the
// last name only), it checks instead that its parent exists, is a directory,
// and lets the process add an entry (access(2) with write and search, which
// looks at the real user id and is true for root, as Mkdir is).
//
// It does not tell whether the record socket-path could be written in Path:
// d may name a state directory that does not exist yet (only d.Path is used),
// and a relay creates it with [Open] before it chooses a fallback. It reads
// env only, as ChooseFallbackSocket does. Its errors are those of this
// package: show their class, not their text.
func (d *Dir) CheckFallbackSocket(env []string, limit int) (string, error) {
	dir := filepath.Join(fallbackSocketBase(env), fmt.Sprintf("%s-%d", appName, os.Geteuid()))
	path := filepath.Join(dir, fallbackSocketName(d.Path))
	if len(path) > limit {
		return path, fmt.Errorf("the socket path %q is %d bytes, over the limit of %d; use a shorter XDG_STATE_HOME or TMPDIR", path, len(path), limit)
	}
	if err := checkRecordedSocket(path, limit); err != nil {
		return path, fmt.Errorf("cannot use TMPDIR for the socket (%w); use another XDG_STATE_HOME or TMPDIR", err)
	}
	if err := checkNotReplaceable(dir, placeCheck{what: "check the socket directory"}); err != nil {
		return path, err
	}
	_, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// ChooseFallbackSocket would make it with os.Mkdir, which needs the
		// parent. A directory that it creates is private and passes the checks
		// after the creation.
		parent := filepath.Dir(dir)
		parentInfo, err := os.Stat(parent)
		if err != nil {
			return path, pathError("check the parent of the socket directory", parent, err)
		}
		if !parentInfo.IsDir() {
			return path, pathError("check the parent of the socket directory", parent, syscall.ENOTDIR)
		}
		if err := syscall.Access(parent, accessWrite|accessSearch); err != nil {
			return path, pathError("check the parent of the socket directory", parent, err)
		}
		return path, nil
	case err != nil:
		return path, pathError("check the socket directory", dir, err)
	}
	// An existing name: ChooseFallbackSocket's Mkdir would end with EEXIST,
	// and then come these checks, in its order: the directories above, and
	// then a new look at the directory itself.
	if err := checkNotReplaceable(dir, placeCheck{what: "check the socket directory", mustExist: true}); err != nil {
		return path, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return path, pathError("check the socket directory", dir, err)
	}
	if err := checkPrivateRealDir(dir, info); err != nil {
		return path, err
	}
	return path, nil
}

// The modes of access(2) that CheckFallbackSocket asks for (W_OK and X_OK,
// the same values on Linux and macOS).
const (
	accessWrite  = 0x2
	accessSearch = 0x1
)

// fallbackSocketPrefix keeps the hash of the fallback socket name apart
// from other hashes of a path.
const fallbackSocketPrefix = "fallback-socket"

// fallbackSocketName returns the name of the fallback socket of the state
// directory at path (an absolute path that holds the key): the first 16
// hexadecimal digits of sha256(fallbackSocketPrefix + "\x00" + path), and
// ".sock". It is as long as <key>.sock.
func fallbackSocketName(path string) string {
	data := make([]byte, 0, len(fallbackSocketPrefix)+1+len(path))
	data = append(data, fallbackSocketPrefix...)
	data = append(data, 0)
	data = append(data, path...)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16] + ".sock"
}

// fallbackSocketBase returns the directory below which the fallback socket
// directory is made: TMPDIR of env when it is an absolute path, and /tmp
// otherwise. Like [Home], it is one of the two places that decide where
// things live (docs/dev/design/m2-relay/ §4.3, §4.4).
func fallbackSocketBase(env []string) string {
	if dir, _ := procenv.Get(env, "TMPDIR"); filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return defaultTempDir
}

// RemoveStaleSocket removes path when it is a socket (looked at with
// Lstat). A symbolic link, a regular file or anything else that is not a
// socket is left in place and is an error. A missing path is not an error.
//
// The look and the removal are two steps. The caller holds the lock of the
// key, and path is below a directory that only the current user can write
// (the state directory, or the fallback directory checked by
// [Dir.SocketPath]), so nobody else can put something there in between.
func RemoveStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return pathError("check the stale socket", path, err)
	}
	if info.Mode().Type() != fs.ModeSocket {
		return fmt.Errorf("%q is not a socket; it was left in place", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pathError("remove the stale socket", path, err)
	}
	return nil
}
