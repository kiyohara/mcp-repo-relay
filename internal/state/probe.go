package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// LockState is what ProbeLock saw of hub.lock.
type LockState int

// The states of hub.lock, as ProbeLock saw them at one moment.
const (
	LockMissing LockState = iota + 1 // no hub.lock was seen
	LockFree                         // it could be taken at that moment
	LockHeld                         // someone held it at that moment: a hub, a relay, another probe
	LockInvalid                      // hub.lock is not a regular file of the user
)

// ProbeLock looks at hub.lock without creating it (no O_CREATE): it tries
// the lock once and releases it at once. An error is none of the states.
//
// It opens hub.lock for reading, without waiting and without following a
// symbolic link, and checks the open file: a directory, a FIFO or a file of
// another user is LockInvalid, and nothing is tried on it. When the open
// fails, it looks at hub.lock itself with Lstat: nothing there is
// LockMissing; a symbolic link (with or without a target), a socket,
// anything else that is not a regular file, and a regular file of another
// user are LockInvalid. It is an error when it cannot tell: the Lstat fails
// (a directory on the way is missing a permission, is not a directory, or
// loops), the owner cannot be read, or hub.lock is a regular file of the
// user that could not be opened.
//
// The lock is taken only for the moment of the try (LOCK_EX|LOCK_NB), and
// released by closing the file. A relay that comes in that moment sees the
// lock held, says once that it waits, and goes on at its next try
// (docs/dev/design/m3-lifecycle/ §3.1); that does no harm. LockFree and
// LockHeld tell only what was true at that moment.
func (d *Dir) ProbeLock() (LockState, error) {
	path := d.LockPath()
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return classifyUnopenedLock(path, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return 0, pathError("check the lock file", path, err)
	}
	if !info.Mode().IsRegular() {
		return LockInvalid, nil
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		return LockInvalid, nil
	}
	locked, err := flockNB(f)
	if err != nil {
		return 0, pathError("try the lock", path, err)
	}
	if !locked {
		return LockHeld, nil
	}
	// The deferred close releases the lock: this is the only descriptor of
	// this open file description (close-on-exec, never handed over).
	return LockFree, nil
}

// classifyUnopenedLock is ProbeLock for a hub.lock at path that could not be
// opened (openErr): it looks at the last name with Lstat.
func classifyUnopenedLock(path string, openErr error) (LockState, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && errors.Is(openErr, fs.ErrNotExist):
		return LockMissing, nil
	case err != nil:
		return 0, pathError("check the lock file", path, err)
	case !info.Mode().IsRegular():
		return LockInvalid, nil
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return 0, fmt.Errorf("cannot tell the owner of %q", path)
	case int(stat.Uid) != os.Geteuid():
		return LockInvalid, nil
	}
	return 0, pathError("check the lock file", path, openErr)
}

// List returns an entry per directory below <home>/mcp-repo-relay whose name
// is a key. It creates nothing; a missing <home>/mcp-repo-relay is an empty
// list. A directory that fails its own checks, or disappears, is an entry
// with Err set; it still has Key and Path, and the others are listed.
//
// <home>/mcp-repo-relay gets the checks of [Open]; when they fail, the
// error is List's, and there is no list. A name is a key when it is what
// [Key] gives: 16 lowercase hexadecimal digits. Below it, a directory gets
// the checks of Open for a state directory (with Lstat: a directory of the
// current user with no bits for the group or others). A symbolic link with
// a key's name is listed as an entry with Err set, as Open refuses it,
// wherever it points; other entries that are not directories (a regular
// file, say) are not listed. The entries are in the order of their names.
func List(home string) ([]ListEntry, error) {
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the state home %q is not an absolute path", home)
	}
	app := filepath.Join(home, appName)
	found, err := lookupApp(app)
	if err != nil || !found {
		return nil, err
	}
	names, err := readNames(app)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var entries []ListEntry
	for _, name := range names {
		if !isKey(name) {
			continue
		}
		if listHook != nil {
			listHook(name)
		}
		path := filepath.Join(app, name)
		info, err := os.Lstat(path)
		switch {
		case err != nil:
			entries = append(entries, ListEntry{Key: name, Path: path, Err: pathError("check the state directory", path, err)})
		case info.IsDir() || info.Mode().Type() == fs.ModeSymlink:
			if err := checkPrivateRealDir(path, info); err != nil {
				entries = append(entries, ListEntry{Key: name, Path: path, Err: err})
				continue
			}
			entries = append(entries, ListEntry{Key: name, Path: path, Dir: &Dir{Path: path, Key: name}})
		}
	}
	return entries, nil
}

// ListEntry is one state directory that List found.
type ListEntry struct {
	Key  string
	Path string
	Dir  *Dir // nil when Err is set
	Err  error
}

// Lookup is Open without creating: a missing directory is (nil, nil).
//
// It makes the checks of [Open] on what exists: home and key, the names on
// the way to <home>/mcp-repo-relay, that directory, and the state directory
// (with Lstat). A missing <home>/mcp-repo-relay is a missing directory too.
func Lookup(home, key string) (*Dir, error) {
	if !filepath.IsAbs(home) {
		return nil, fmt.Errorf("the state home %q is not an absolute path", home)
	}
	if err := checkKey(key); err != nil {
		return nil, err
	}
	app := filepath.Join(home, appName)
	found, err := lookupApp(app)
	if err != nil || !found {
		return nil, err
	}
	path := filepath.Join(app, key)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, pathError("check the state directory", path, err)
	}
	if err := checkPrivateRealDir(path, info); err != nil {
		return nil, err
	}
	return &Dir{Path: path, Key: key}, nil
}

// listHook is nil except in tests: a seam to change the tree while List
// runs. List calls it with each key's name, after it has read the names and
// before it looks at that one.
var listHook func(name string)

// lookupApp makes the checks of Open on app, <home>/mcp-repo-relay, without
// creating anything. found is false, with no error, when it is missing. As
// Open does, it checks the whole way again once app is there: the first
// check stops without an error at the first name that is missing, which may
// appear before app is looked at.
func lookupApp(app string) (found bool, err error) {
	if err := checkNotReplaceable(app, placeCheck{what: "check the state directory"}); err != nil {
		return false, err
	}
	// The first Stat only tells whether app is there; the one after the
	// check of the whole way is what is checked, as in Open.
	if _, err := os.Stat(app); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, pathError("check the state directory", app, err)
	}
	if err := checkNotReplaceable(app, placeCheck{what: "check the state directory", mustExist: true}); err != nil {
		return false, err
	}
	info, err := os.Stat(app)
	if err != nil {
		return false, pathError("check the state directory", app, err)
	}
	if err := checkOwnedDir(app, info, 0o022); err != nil {
		return false, err
	}
	return true, nil
}

// readNames lists the names in dir. It opens dir as a directory, without
// waiting (O_DIRECTORY|O_NONBLOCK: a FIFO in its place fails the open), and
// checks the open directory as Open checks <home>/mcp-repo-relay (owned by
// the current user, not writable by the group or others) before it reads.
// A symbolic link at dir is followed, as Open follows one there. A missing
// dir gives an error that is fs.ErrNotExist.
func readNames(dir string) ([]string, error) {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, pathError("list the state directories", dir, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, pathError("list the state directories", dir, err)
	}
	if err := checkOwnedDir(dir, info, 0o022); err != nil {
		return nil, err
	}
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, pathError("list the state directories", dir, err)
	}
	return names, nil
}

// keyLen is the length of a key: 16 hexadecimal digits.
const keyLen = 16

// isKey reports whether name is a key, as [Key] gives it.
func isKey(name string) bool {
	if len(name) != keyLen {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !isLowerHex(name[i]) {
			return false
		}
	}
	return true
}
