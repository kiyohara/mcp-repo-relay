package ops

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/kiyohara/mcp-repo-relay/internal/preset"
)

// InitRequest is what init is asked: the name of a preset.
type InitRequest struct {
	Preset string
}

// The seams of the tests (package variables, as ownerSupport is). The
// defaults are what init does.
var (
	// initWrite writes data to the new temporary file and syncs it.
	initWrite = func(f *os.File, data []byte) error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		return f.Sync()
	}
	// initClose closes the temporary file.
	initClose = func(f *os.File) error { return f.Close() }
	// initRemove removes the temporary file name from the folder d.
	initRemove = func(d *os.Root, name string) error { return d.Remove(name) }
	// initBeforeLink, when set, runs just before the temporary file is put
	// in place.
	initBeforeLink func()
	// initBeforeOpen, when set, runs after the folder rel (relative to the
	// repo root) was looked at, and before it is opened.
	initBeforeOpen func(rel string)
)

// initFolders are the folders of the templates below the repo root, one
// level at a time.
var initFolders = []string{".config", "mcp-repo-relay"}

// Init writes <preset>.toml.example into .config/mcp-repo-relay/ of the repo
// of o.Dir. It never overwrites a file, writes nothing else, and starts
// nothing but git rev-parse --show-toplevel.
//
// The way it writes (docs/design/m4-github-e2e.md §2.2): every step is done
// on an *os.Root of the repo root, so nothing is written outside of it. The
// folders .config and mcp-repo-relay are looked at with Lstat (a symbolic
// link, or what is not a folder, is refused), created when missing, opened,
// and pinned: the opened folder must be the one that Lstat saw. The file is
// written to a temporary name in the last folder (O_EXCL), synced and
// closed, then put in place with a hard link, which fails when the final name
// exists and so never replaces it, and the temporary name is removed. A run
// that stops on the way leaves no partial file under the final name. The
// folder of the templates is trusted: another process that can write there
// can still swap the names in it between the steps.
//
// The exit codes are those of the operation commands (D87):
//   - ExitOK: written, or a regular file with the same content is there
//     already ("already present"); the next steps are on o.Stdout.
//   - ExitError: nothing was changed: an unknown preset, no repo root, a
//     folder that is a symbolic link or not a folder (or that changed while
//     it was opened), or a final name that holds another content or what is
//     not a regular file (a symbolic link is refused even when it points to
//     the same content).
//   - ExitIncomplete: not done: the folders could not be created or opened,
//     or the temporary file could not be created, written, synced, closed or
//     put in place (nothing is left under the final name). Also when the file
//     was put in place, but its temporary name could not be removed, or the
//     next steps could not be written to o.Stdout.
func Init(ctx context.Context, o Options, r InitRequest) int {
	data, ok := preset.Example(r.Preset)
	if !ok {
		errLine(o.Stderr, "init: %q is not a preset; the presets are: %s", r.Preset, strings.Join(preset.Names(), ", "))
		return ExitError
	}
	root, problem := FindRoot(ctx, o, "")
	if problem != "" {
		errLine(o.Stderr, "init: %s", problem)
		return ExitError
	}
	w := &initRun{o: o, root: root, preset: r.Preset, data: data}
	code := w.run()
	if code != ExitOK && !w.placed {
		for _, c := range w.created {
			errLine(o.Stderr, "init: the folder %q was created by init and is left there (it may be empty)", c)
		}
	}
	return code
}

// initRun is one run of Init.
type initRun struct {
	o       Options
	root    string
	preset  string
	data    []byte
	created []string // the folders that this run created, as paths
	// placed is set once the template is under the final name (written by
	// this run, or found there): the folders that it created then hold it,
	// and are not told.
	placed bool
}

// relPath returns the path of name in the folder of the templates, relative
// to the repo root.
func relPath(name string) string {
	return filepath.Join(slices.Concat(initFolders, []string{name})...)
}

// path returns the path of name in the folder of the templates.
func (w *initRun) path(name string) string {
	return filepath.Join(w.root, relPath(name))
}

func (w *initRun) run() int {
	rootDir, err := os.OpenRoot(w.root)
	if err != nil {
		errLine(w.o.Stderr, "init: cannot open the repository root %q: %s", w.root, errorClass(err))
		return ExitError
	}
	defer func() { _ = rootDir.Close() }()

	dir := rootDir
	rel := ""
	for _, name := range initFolders {
		rel = filepath.Join(rel, name)
		next, code := w.openFolder(dir, rel, name)
		if dir != rootDir {
			_ = dir.Close()
		}
		if code != ExitOK {
			return code
		}
		dir = next
	}
	defer func() { _ = dir.Close() }()

	final := w.preset + ".toml.example"
	// Before anything is written: a file under the final name ends the run.
	if code, found := w.compare(dir, final); found {
		return code
	}
	return w.write(dir, final)
}

// openFolder looks at the folder name of parent (rel is its path relative to
// the repo root), creates it when it is missing, opens it, and checks that
// the opened folder is the one that was looked at. The caller closes the
// returned Root.
func (w *initRun) openFolder(parent *os.Root, rel, name string) (*os.Root, int) {
	path := filepath.Join(w.root, rel)
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		err = parent.Mkdir(name, 0o755)
		switch {
		case err == nil:
			w.created = append(w.created, path)
		case errors.Is(err, fs.ErrExist):
			// Another run created it in the meantime: look at it again.
		default:
			errLine(w.o.Stderr, "init: cannot create the folder %q: %s", path, errorClass(err))
			return nil, ExitIncomplete
		}
		info, err = parent.Lstat(name)
	}
	if err != nil {
		errLine(w.o.Stderr, "init: cannot look at the folder %q: %s", path, errorClass(err))
		return nil, ExitIncomplete
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		errLine(w.o.Stderr, "init: %q is a symbolic link; init writes into a real folder only, and changed nothing", path)
		return nil, ExitError
	case !info.IsDir():
		errLine(w.o.Stderr, "init: %q is not a folder; init changed nothing", path)
		return nil, ExitError
	}
	if initBeforeOpen != nil {
		initBeforeOpen(rel)
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		errLine(w.o.Stderr, "init: cannot open the folder %q: %s", path, errorClass(err))
		return nil, ExitIncomplete
	}
	opened, err := sub.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = sub.Close()
		errLine(w.o.Stderr, "init: the folder %q changed while it was opened; init changed nothing", path)
		return nil, ExitError
	}
	return sub, ExitOK
}

// compare looks at the final name in d. found is false when nothing is
// there. Otherwise code is ExitOK when it is a regular file with the content
// of the template (the next steps are written), and ExitError when it is
// anything else; a symbolic link is refused, whatever it points to.
//
// The name is looked at with Lstat, and only a regular file is opened: a
// Root follows a symbolic link that stays inside it even with O_NOFOLLOW
// (os/root_unix.go), so the link is caught before the open, and the opened
// file must be the one that Lstat saw (os.SameFile on the descriptor), and a
// regular file. Something that is not a regular file is never opened (a FIFO
// would block).
func (w *initRun) compare(d *os.Root, final string) (code int, found bool) {
	path := w.path(final)
	info, err := d.Lstat(final)
	if errors.Is(err, fs.ErrNotExist) {
		return ExitOK, false
	}
	refuse := func(why string) (int, bool) {
		errLine(w.o.Stderr, "init: %q is already there and %s; init does not replace it: remove it, and run init again", path, why)
		return ExitError, true
	}
	if err != nil {
		return refuse("cannot be looked at (" + errorClass(err) + ")")
	}
	if !info.Mode().IsRegular() {
		if info.Mode()&fs.ModeSymlink != 0 {
			return refuse("is a symbolic link")
		}
		return refuse("is not a regular file")
	}
	// O_NONBLOCK: a FIFO put there after the Lstat does not block the open.
	f, err := d.OpenFile(final, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return refuse("cannot be read (" + errorClass(err) + ")")
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return refuse("changed while it was opened")
	}
	// One byte more than the template tells a longer file.
	content, err := io.ReadAll(io.LimitReader(f, int64(len(w.data))+1))
	if err != nil {
		return refuse("cannot be read (" + errorClass(err) + ")")
	}
	if !bytes.Equal(content, w.data) {
		return refuse("holds another content")
	}
	w.placed = true
	if !w.tell(fmt.Sprintf("%q is already present, with the content of the preset %s\n", path, w.preset)) {
		errLine(w.o.Stderr, "init: %q is already present, but the next steps could not be written to stdout", path)
		return ExitIncomplete, true
	}
	return ExitOK, true
}

// write writes the template to a temporary name in d, and puts it in place
// under final.
func (w *initRun) write(d *os.Root, final string) int {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		errLine(w.o.Stderr, "init: cannot choose a temporary name: %s", errorClass(err))
		return ExitIncomplete
	}
	temp := "." + final + ".tmp-" + hex.EncodeToString(random[:])
	f, err := d.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		errLine(w.o.Stderr, "init: cannot create the temporary file %q: %s", w.path(temp), errorClass(err))
		return ExitIncomplete
	}
	if err := initWrite(f, w.data); err != nil {
		_ = f.Close()
		errLine(w.o.Stderr, "init: cannot write the temporary file %q: %s; nothing was put under %q", w.path(temp), errorClass(err), w.path(final))
		w.removeTemp(d, temp, false)
		return ExitIncomplete
	}
	if err := initClose(f); err != nil {
		errLine(w.o.Stderr, "init: cannot close the temporary file %q: %s; it was not put in place, and nothing was put under %q", w.path(temp), errorClass(err), w.path(final))
		w.removeTemp(d, temp, false)
		return ExitIncomplete
	}
	if initBeforeLink != nil {
		initBeforeLink()
	}
	err = d.Link(temp, final)
	if err != nil {
		removed := w.removeTemp(d, temp, false)
		if errors.Is(err, fs.ErrExist) {
			// Put there since the first look (another init, say).
			code, found := w.compare(d, final)
			if !found {
				// And gone again.
				errLine(w.o.Stderr, "init: something was put under %q, and was gone again, while init put the file in place; nothing was put there: run init again", w.path(final))
				code = ExitIncomplete
			}
			if !removed {
				// The temporary file is left: not "nothing changed".
				code = ExitIncomplete
			}
			return code
		}
		errLine(w.o.Stderr, "init: cannot put the file in place under %q: %s; nothing was put there", w.path(final), errorClass(err))
		return ExitIncomplete
	}
	w.placed = true
	if !w.removeTemp(d, temp, true) {
		return ExitIncomplete
	}
	if !w.tell(fmt.Sprintf("wrote %q\n", w.path(final))) {
		errLine(w.o.Stderr, "init: %q was written, but the next steps could not be written to stdout", w.path(final))
		return ExitIncomplete
	}
	return ExitOK
}

// removeTemp removes the temporary name from d, and tells when it cannot:
// linked says whether the file is in place under its final name already. It
// reports whether the name was removed.
func (w *initRun) removeTemp(d *os.Root, temp string, linked bool) bool {
	err := initRemove(d, temp)
	if err == nil {
		return true
	}
	if linked {
		errLine(w.o.Stderr, "init: %q was written, but the temporary file %q could not be removed (%s); remove it", w.path(w.preset+".toml.example"), w.path(temp), errorClass(err))
	} else {
		errLine(w.o.Stderr, "init: the temporary file %q could not be removed (%s); remove it", w.path(temp), errorClass(err))
	}
	return false
}

// tell writes first, then the next steps, to stdout, and reports whether
// they were written.
func (w *initRun) tell(first string) bool {
	rel := relPath(w.preset + ".toml")
	text := first + "next steps:\n" +
		fmt.Sprintf("  1. copy it to %q, and there replace the op:// placeholder with the reference to your token (README section 5.2)\n", w.path(w.preset+".toml")) +
		fmt.Sprintf("  2. add %s to .gitignore (git check-ignore -v %s tells whether it is ignored already)\n", rel, rel) +
		"  3. for the settings of the MCP host, see the README (section 5.1)\n"
	_, err := io.WriteString(w.o.Stdout, text)
	return err == nil
}
