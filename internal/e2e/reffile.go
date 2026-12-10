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
// neither the path nor anything of the file (docs/design/m4-github-e2e.md
// §3.3).
type RefFileError struct {
	// Step is the fixed word of the step: "open", "not-regular", "owner",
	// "mode", "inside-worktree", "read", "not-one-line" or "form".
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
//     current user with no bits for the group or others (0600 or 0400), as
//     state.OpenPrivate does. Only that file is read after.
//  2. It checks that the path, made absolute and with its symbolic links
//     resolved, is not inside worktree (the root of the working tree that
//     runs the script, resolved the same way). Other worktrees and clones are
//     a rule for the user, not checked here.
//  3. It reads the file: one line (a newline at its end is dropped) that
//     secret.OpProvider.Check accepts.
//
// The reference is returned to the caller, which passes it only to
// BuildConfig. No error shows it.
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
	if info.Mode().Perm()&0o077 != 0 {
		return "", refFileError("mode")
	}

	if err := CheckOutside(path, worktree); err != nil {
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

// CheckOutside fails unless path, made absolute and with its symbolic links
// resolved (filepath.EvalSymlinks), is outside worktree, resolved the same
// way. A path that cannot be resolved fails too. The harness checks the
// reference file and its temporary folder with it (§3.3). Its error quotes
// no path.
func CheckOutside(path, worktree string) error {
	p, err := resolvePath(path)
	if err != nil {
		return errInside
	}
	root, err := resolvePath(worktree)
	if err != nil {
		return errInside
	}
	if within(root, p) {
		return errInside
	}
	return nil
}

// resolvePath makes p absolute and resolves its symbolic links.
func resolvePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// within reports whether p is root or below it. Both are clean absolute
// paths; "/repo-x" is not within "/repo".
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
