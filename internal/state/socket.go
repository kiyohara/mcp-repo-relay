package state

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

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
// owned by the current user, with no bits for the group or others
// (otherwise the error wraps [ErrNotPrivate]). A record that does not start
// with "/", is not clean, or does not fit into limit is an error. When that
// directory does not exist (a temporary directory cleaned up since the
// record was written), no hub can listen there: path is "" and ok is false,
// as without a record, so that the relay that takes the lock chooses again.
//
// The caller calls it again on every round of its wait for the hub, because
// another relay may write the record meanwhile (docs/design/m2-relay.md
// §4.4, §5.5).
func (d *Dir) SocketPath(limit int) (path string, ok bool, err error) {
	if own := filepath.Join(d.Path, socketName); len(own) <= limit {
		return own, true, nil
	}
	data, err := d.readSmallFile(socketPathName, maxSocketPathRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the socket path record: %w", err)
	}
	recorded := string(bytes.TrimSuffix(data, []byte("\n")))
	if err := checkRecordedSocket(recorded, limit); err != nil {
		return "", false, fmt.Errorf("the socket path recorded in %s: %w", filepath.Join(d.Path, socketPathName), err)
	}
	dir := filepath.Dir(recorded)
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("check the socket directory: %w", err)
	}
	if err := checkPrivateRealDir(dir, info); err != nil {
		return "", false, err
	}
	return recorded, true, nil
}

// checkRecordedSocket checks the form of a recorded socket path.
func checkRecordedSocket(p string, limit int) error {
	switch {
	case p == "" || p[0] != '/':
		return errors.New("not an absolute path")
	case strings.ContainsAny(p, "\x00\n\r"):
		return errors.New("not a single path")
	case filepath.Clean(p) != p || filepath.Dir(p) == p:
		return errors.New("not a clean path of a file")
	case len(p) > limit:
		return fmt.Errorf("%d bytes, over the limit of %d", len(p), limit)
	}
	return nil
}

// ChooseFallbackSocket chooses the socket path for when <Path>/hub.sock is
// too long: <TMPDIR or /tmp>/mcp-repo-relay-<uid>/<key>.sock. TMPDIR is
// read from env, and only an absolute value counts. It creates that
// directory with mode 0700 when it is missing, checks it with Lstat as
// [Dir.SocketPath] does (an existing directory is checked the same way, and
// a symbolic link is refused even when it points to a private directory),
// and records the path in <Path>/socket-path (mode 0600, replaced with a
// rename). A path that does not fit into limit is an error, and nothing is
// created then.
//
// Only a relay that holds the lock calls it.
func (d *Dir) ChooseFallbackSocket(env []string, limit int) (string, error) {
	dir := filepath.Join(fallbackSocketBase(env), fmt.Sprintf("%s-%d", appName, os.Geteuid()))
	path := filepath.Join(dir, d.Key+".sock")
	if len(path) > limit {
		return "", fmt.Errorf("the socket path %s is %d bytes, over the limit of %d; use a shorter XDG_STATE_HOME or TMPDIR", path, len(path), limit)
	}
	if err := os.Mkdir(dir, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("create the socket directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("check the socket directory: %w", err)
	}
	if err := checkPrivateRealDir(dir, info); err != nil {
		return "", err
	}
	if err := d.writeFileAtomic(socketPathName, []byte(path+"\n")); err != nil {
		return "", err
	}
	return path, nil
}

// fallbackSocketBase returns the directory below which the fallback socket
// directory is made: TMPDIR of env when it is an absolute path, and /tmp
// otherwise. Like [Home], it is one of the two places that decide where
// things live (docs/design/m2-relay.md §4.3, §4.4).
func fallbackSocketBase(env []string) string {
	if dir, _ := procenv.Get(env, "TMPDIR"); filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return defaultTempDir
}

// checkPrivateRealDir is checkPrivateDir for info from Lstat: a symbolic
// link is refused, wherever it points.
func checkPrivateRealDir(path string, info fs.FileInfo) error {
	if info.Mode().Type() == fs.ModeSymlink {
		return fmt.Errorf("%w: %s is a symbolic link", ErrNotPrivate, path)
	}
	return checkPrivateDir(path, info)
}

// RemoveStaleSocket removes path when it is a socket (looked at with
// Lstat). A symbolic link, a regular file or anything else that is not a
// socket is left in place and is an error. A missing path is not an error.
func RemoveStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check the stale socket: %w", err)
	}
	if info.Mode().Type() != fs.ModeSocket {
		return fmt.Errorf("%s is not a socket; it was left in place", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the stale socket: %w", err)
	}
	return nil
}
