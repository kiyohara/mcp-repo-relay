package e2e

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/secret"
)

// RefFileError is the error of ReadRefFile. Its text is "the reference file
// is not usable: " and the fixed word of the step that failed; it quotes
// neither the path nor anything of the file (docs/dev/design/m4-github-e2e/
// §3.3).
type RefFileError struct {
	// Step is the fixed word of the step: "open", "not-regular", "owner",
	// "mode", "resolve", "inside-worktree", "read", "not-one-line" or
	// "form".
	Step string
}

func (e *RefFileError) Error() string { return "the reference file is not usable: " + e.Step }

func refFileError(step string) error { return &RefFileError{Step: step} }

// maxRefFileBytes bounds what is read of the reference file: one reference
// and its newline.
const maxRefFileBytes = 4 << 10

// ReadRefFile reads the op:// reference of the E2E from the file at path,
// in the order of §3.3; when a step fails, nothing else is done:
//
//  1. It opens path as given with O_RDONLY|O_NONBLOCK|O_NOFOLLOW (a symbolic
//     link in the last name is refused here, and not followed to check its
//     target) and, on the open file, checks that it is a regular file of the
//     current user whose mode is exactly 0600 or 0400. Only that file is
//     read after.
//  2. It resolves path (resolvePath: made absolute without cleaning, then
//     its symbolic links resolved) and checks that the resolved path names
//     the open file (os.SameFile), so that the next check looks at the file
//     that is read.
//  3. It checks that no folder above the resolved path, nor the file itself,
//     is the folder worktree (os.SameFile: the same folder under another
//     name, or another case of the letters, is the same folder). Other
//     worktrees and clones are a rule for the user, not checked here.
//  4. It reads the file: one line (a newline at its end is dropped) that
//     secret.OpProvider.Check accepts.
//
// Steps 2 and 3 tell what the names were at that moment; a folder renamed
// after them is not seen. The reference is returned to the caller, which
// passes it only to BuildConfig. No error shows it.
func ReadRefFile(path, worktree string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", refFileError("open")
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", refFileError("open")
	}
	if !info.Mode().IsRegular() {
		return "", refFileError("not-regular")
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return "", refFileError("owner")
	}
	if m := info.Mode(); m&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 || (m.Perm() != 0o600 && m.Perm() != 0o400) {
		return "", refFileError("mode")
	}

	resolved, err := resolveRefPath(path)
	if err != nil {
		return "", refFileError("resolve")
	}
	rinfo, err := os.Lstat(resolved)
	if err != nil || !os.SameFile(info, rinfo) {
		return "", refFileError("resolve")
	}
	if err := checkOutsideResolved(resolved, worktree); err != nil {
		return "", refFileError("inside-worktree")
	}

	data, err := io.ReadAll(io.LimitReader(f, maxRefFileBytes+1))
	if err != nil || len(data) > maxRefFileBytes {
		return "", refFileError("read")
	}
	ref := strings.TrimSuffix(string(data), "\n")
	if strings.Contains(ref, "\n") {
		return "", refFileError("not-one-line")
	}
	if err := (&secret.OpProvider{}).Check(ref); err != nil {
		// The error of Check holds the reference: it is dropped here.
		return "", refFileError("form")
	}
	return ref, nil
}

// errInside is the error of CheckOutside.
var errInside = errors.New("the path is inside the working tree, or cannot be resolved")

// CheckOutside fails unless path, resolved (resolvePath), is outside
// worktree: neither it nor a folder above it is the folder worktree
// (os.SameFile). A path or a worktree that cannot be resolved fails too.
// The harness checks the reference file and its temporary folder with it
// (§3.3). It tells what the names were at that moment. Its error quotes no
// path.
func CheckOutside(path, worktree string) error {
	p, err := resolvePath(path)
	if err != nil {
		return errInside
	}
	return checkOutsideResolved(p, worktree)
}

func checkOutsideResolved(resolved, worktree string) error {
	root, err := os.Stat(worktree)
	if err != nil || !root.IsDir() {
		return errInside
	}
	inside, err := insideDir(resolved, root)
	if err != nil || inside {
		return errInside
	}
	return nil
}

// resolveRefPath is the resolution of step 2 of ReadRefFile: resolvePath. A
// test replaces it to make the resolved path name another file than the one
// opened (a name changed between the open and the resolution), which only
// the check on the open file (os.SameFile) refuses.
var resolveRefPath = resolvePath

// resolvePath makes p absolute and resolves its symbolic links, as
// state.ResolveRoot does: p is not cleaned before the links are resolved,
// so a ".." after a symbolic link goes to the parent of the link's target,
// as realpath(3) does. A relative p is taken relative to the working
// directory.
func resolvePath(p string) (string, error) {
	if p == "" {
		return "", errInside
	}
	abs := p
	if !filepath.IsAbs(p) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Not filepath.Join, which would clean "link/.." away.
		abs = wd + string(filepath.Separator) + p
	}
	return filepath.EvalSymlinks(abs)
}

// insideDir reports whether resolved (a path whose symbolic links are
// resolved) or one of the folders above it is the folder root, by identity
// (os.SameFile). A name on the way that cannot be read is an error.
func insideDir(resolved string, root os.FileInfo) (bool, error) {
	p := resolved
	for {
		info, err := os.Stat(p)
		if err != nil {
			return false, err
		}
		if os.SameFile(info, root) {
			return true, nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false, nil
		}
		p = parent
	}
}
