package procenv

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrNotFound means that no usable entry of PATH has an executable file
	// with the given name. It is also returned when the name is empty, when
	// PATH is missing or empty, and when an absolute name is not an executable
	// file.
	ErrNotFound = errors.New("executable not found")
	// ErrRelativeName means that the name contains "/" but is not an absolute
	// path.
	ErrRelativeName = errors.New("executable name must be a bare name or an absolute path")
)

const (
	// pathVar is the name of the variable that holds the search path.
	pathVar = "PATH"
	// listSeparator separates the entries of PATH.
	listSeparator = ":"
)

// LookPath returns the absolute path of the executable name, searching only
// the PATH in env. It never runs anything and never looks at the environment
// or the working directory of its own process.
//
//   - A name that contains "/" must be an absolute path. It is checked and
//     returned as given, without looking at PATH. Any other name with "/"
//     fails with [ErrRelativeName].
//   - A name without "/" is searched in the entries of PATH, in order. PATH is
//     the last "PATH=" entry of env, as in [Get]. Entries that are empty or not
//     absolute are skipped; they do not stand for the working directory. The
//     result is the entry joined with name; symbolic links are not resolved.
//   - A file is executable when os.Stat succeeds (so symbolic links are
//     followed for the check), it is not a directory, and at least one execute
//     bit of its mode is set.
//
// Every other case fails with [ErrNotFound]: an empty name, a name without
// "/" when PATH is missing or empty, and a name that no usable entry has.
func LookPath(name string, env []string) (string, error) {
	if name == "" {
		return "", ErrNotFound
	}
	if strings.Contains(name, "/") {
		if !isAbs(name) {
			return "", ErrRelativeName
		}
		if !isExecutable(name) {
			return "", ErrNotFound
		}
		return name, nil
	}

	// A missing PATH and an empty PATH both yield a single empty entry, which
	// is skipped like any other empty entry.
	path, _ := Get(env, pathVar)
	for _, dir := range strings.Split(path, listSeparator) {
		if !isAbs(dir) {
			continue
		}
		candidate := filepath.Join(dir, name)
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	return "", ErrNotFound
}

// Get returns the value of key in env, a slice of "NAME=value" strings. When
// env has several entries for key, the last one wins, as in os/exec. Entries
// without "=" match no key.
func Get(env []string, key string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if name, value, ok := strings.Cut(env[i], "="); ok && name == key {
			return value, true
		}
	}
	return "", false
}

// CleanPath returns a copy of env in which PATH holds only the entries that
// [LookPath] would use: empty entries and entries that are not absolute are
// removed, and the remaining entries keep their order and their exact
// spelling. Nothing is added: when env has no PATH, clean has none either.
// When env has several "PATH=" entries, the last one is cleaned and stays at
// its position, and the earlier ones are dropped. When every entry is
// removed, an empty "PATH=" remains. All other variables are copied as they
// are, in the same order. clean is never nil and shares no memory with env.
//
// removed lists the removed entries of the PATH that was cleaned, in their
// original order and once per occurrence; an empty entry is "". It is nil when
// nothing was removed. CleanPath does not log; the caller reports removed.
func CleanPath(env []string) (clean, removed []string) {
	clean = make([]string, 0, len(env))

	last := -1
	for i, kv := range env {
		if isPathEntry(kv) {
			last = i
		}
	}

	for i, kv := range env {
		if !isPathEntry(kv) {
			clean = append(clean, kv)
			continue
		}
		if i != last {
			continue
		}
		_, value, _ := strings.Cut(kv, "=")
		dirs := strings.Split(value, listSeparator)
		kept := make([]string, 0, len(dirs))
		for _, dir := range dirs {
			if isAbs(dir) {
				kept = append(kept, dir)
			} else {
				removed = append(removed, dir)
			}
		}
		clean = append(clean, pathVar+"="+strings.Join(kept, listSeparator))
	}
	return clean, removed
}

// CompleteDirs returns the directories that relay mode and the hub subcommand
// add at the end of PATH with [CompletePath] (spec §5.1, D20), in their
// order. Each call returns a new slice. internal/cli takes its default from
// here, and the E2E harness (internal/e2e) resolves op and docker with the
// same list (docs/dev/design/m4-github-e2e/ §3.2): a different list would make
// that check meaningless.
func CompleteDirs() []string {
	return []string{"/opt/homebrew/bin", "/usr/local/bin"}
}

// CompletePath returns a copy of env in which PATH has each of dirs that is
// not already one of its entries appended at its end, in order (D20). It
// never removes or moves an entry. PATH is the last "PATH=" entry of env, as
// in Get; earlier ones are dropped, as CleanPath does. A missing PATH and an
// empty PATH become the dirs. env is not changed. With no dirs to add, a
// missing PATH stays missing.
//
// Each of dirs is one entry: it must not contain ":" (the directories are a
// fixed list of absolute paths); one that did would be split into several
// entries, and a second call would add it again. An entry is compared by its
// exact spelling ("/usr/local/bin/" is not "/usr/local/bin"), and a directory
// that appears twice in dirs is added once.
// An empty PATH has no entry, so it becomes the dirs without a leading ":".
// The "PATH=" entry stays at the position of the last one in env; a missing
// PATH is added at the end of the copy. When nothing is added, a missing PATH
// stays missing, as in CleanPath: an empty PATH that nobody asked for would
// change how a child searches. All other variables are copied as they
// are, in the same order. The result is never nil and shares no memory with
// env.
func CompletePath(env []string, dirs []string) []string {
	out := make([]string, 0, len(env)+1)

	last := -1
	for i, kv := range env {
		if isPathEntry(kv) {
			last = i
		}
	}

	var entries []string
	if last >= 0 {
		_, value, _ := strings.Cut(env[last], "=")
		if value != "" {
			entries = strings.Split(value, listSeparator)
		}
	}
	added := false
	for _, dir := range dirs {
		if !slices.Contains(entries, dir) {
			entries = append(entries, dir)
			added = true
		}
	}
	completed := pathVar + "=" + strings.Join(entries, listSeparator)

	for i, kv := range env {
		switch {
		case !isPathEntry(kv):
			out = append(out, kv)
		case i == last:
			out = append(out, completed)
		}
	}
	if last < 0 && added {
		out = append(out, completed)
	}
	return out
}

// isPathEntry reports whether kv is a "PATH=value" entry.
func isPathEntry(kv string) bool {
	name, _, ok := strings.Cut(kv, "=")
	return ok && name == pathVar
}

// isAbs reports whether p is an absolute path. The empty string is not.
func isAbs(p string) bool {
	return strings.HasPrefix(p, "/")
}

// isExecutable reports whether p is an existing file, not a directory, with
// at least one execute bit set. It follows symbolic links.
func isExecutable(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
}
