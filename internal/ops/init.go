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
	// initWrite writes data to the new temporary file.
	initWrite = func(f *os.File, data []byte) error {
		_, err := f.Write(data)
		return err
	}
	// initSync syncs the temporary file.
	initSync = func(f *os.File) error { return f.Sync() }
	// initClose closes the temporary file.
	initClose = func(f *os.File) error { return f.Close() }
	// initLink puts the temporary file oldname of d in place under newname.
	initLink = func(d *os.Root, oldname, newname string) error { return d.Link(oldname, newname) }
	// initRemove removes the temporary file name from the folder d.
	initRemove = func(d *os.Root, name string) error { return d.Remove(name) }
	// initBeforeLink, when set, runs just before the temporary file is put
	// in place.
	initBeforeLink func()
	// initBeforeOpen, when set, runs after the folder rel (relative to the
	// repo root) was looked at, and before it is opened.
	initBeforeOpen func(rel string)
	// initBeforeFinalOpen, when set, runs after the final name was looked
	// at, and before it is opened to be compared.
	initBeforeFinalOpen func()
)

// initFolders are the folders of the templates below the repo root, one
// level at a time.
var initFolders = []string{".config", "mcp-repo-relay"}

// Init writes <preset>.toml.example into .config/mcp-repo-relay/ of the repo
// of o.Dir. It never overwrites a file, writes nothing else, and starts
// nothing but git rev-parse --show-toplevel.
//
// The way it writes (docs/dev/design/m4-github-e2e/ §2.2): every step that
// creates or looks at a folder is done on an *os.Root of the repo root, so,
// in a repository that does not move while init runs, nothing is written
// outside of it. The folders .config and mcp-repo-relay
// are looked at with Lstat (a symbolic link, or what is not a folder, is
// refused), created when missing, opened, and pinned: the opened folder must
// be the one that Lstat saw. The file is written to a temporary name in the
// last folder (O_EXCL), written, synced and closed, then put in place with a
// hard link, which fails when the final name exists and so never replaces
// it, and the temporary name is removed. A run that stops on the way leaves
// no partial file under the final name.
//
// What init guards against is the state of the repository that does not move
// (a symbolic link, a FIFO, a file of another content, put there before), and
// other runs of init at the same time. It adds nothing against another
// process of the same user that swaps or moves the folders or the files while
// init runs. Then, the writes of init are made relative to the folder that it
// opened: an opened folder that is moved, even out of the repository, takes
// them with it (the root pins the folder, not its place). Even then, init
// never replaces a file, and, as far as it can notice, never says that it
// wrote when the path it tells does not lead to the file (see write).
//
// The exit codes are those of the operation commands (D87), with one rule
// for 1: ExitError only when this run changed nothing. Once it has created a
// folder or its temporary file, a refusal ends with ExitIncomplete, and the
// folders that it created are told.
//   - ExitOK: written, or a regular file with the same content is there
//     already ("already present"); the next steps are on o.Stdout.
//   - ExitError: nothing was changed: an unknown preset, no repo root, a
//     folder that is there and is a symbolic link, not a folder, cannot be
//     looked at or opened, or changed while it was opened, or a final name
//     that holds another content or what is not a regular file (a symbolic
//     link is refused even when it points to the same content), that changed
//     while init looked at it, or that init cannot look at or read, before
//     anything was created.
//   - ExitIncomplete: not done: a folder could not be created, the temporary
//     file could not be created, written, synced, closed or put in place
//     (nothing is left under the final name), or a refusal after this run
//     created something. Also when the file was put in place, but its
//     temporary name could not be removed, the path that init tells no longer
//     leads to it (or cannot be looked at again to check that), or the next
//     steps could not be written to o.Stdout.
func Init(ctx context.Context, o Options, r InitRequest) int {
	data, ok := preset.Example(r.Preset)
	if !ok {
		// The argument is not repeated: it may be anything that was pasted.
		errLine(o.Stderr, "init: unknown preset; the presets are: %s", strings.Join(preset.Names(), ", "))
		return ExitError
	}
	root, problem := FindRoot(ctx, o, "")
	if problem != nil {
		errLine(o.Stderr, "init: %s", problem.withoutRootFlag())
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
	// tempMade is set once this run has created its temporary file (also
	// when it was removed again).
	tempMade bool
	// placed is set once the template is under the final name (written by
	// this run, or found there): the folders that it created then hold it,
	// and are not told.
	placed bool
}

// changed reports whether this run has created anything.
func (w *initRun) changed() bool { return len(w.created) > 0 || w.tempMade }

// refusal is the exit code of a refusal: ExitError when this run changed
// nothing, ExitIncomplete otherwise.
func (w *initRun) refusal() int {
	if w.changed() {
		return ExitIncomplete
	}
	return ExitError
}

// unchanged ends a line of a refusal: it says that nothing was changed, only
// when that is true.
func (w *initRun) unchanged() string {
	if w.changed() {
		return ""
	}
	return "; init changed nothing"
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
			// A write that failed: not a refusal of what is there.
			errLine(w.o.Stderr, "init: cannot create the folder %q: %s", path, errorClass(err))
			return nil, ExitIncomplete
		}
		info, err = parent.Lstat(name)
	}
	if err != nil {
		errLine(w.o.Stderr, "init: cannot look at the folder %q: %s%s", path, errorClass(err), w.unchanged())
		return nil, w.refusal()
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		errLine(w.o.Stderr, "init: %q is a symbolic link; init writes into a real folder only%s", path, w.unchanged())
		return nil, w.refusal()
	case !info.IsDir():
		errLine(w.o.Stderr, "init: %q is not a folder%s", path, w.unchanged())
		return nil, w.refusal()
	}
	if initBeforeOpen != nil {
		initBeforeOpen(rel)
	}
	sub, err := parent.OpenRoot(name)
	if err != nil {
		errLine(w.o.Stderr, "init: cannot open the folder %q: %s%s", path, errorClass(err), w.unchanged())
		return nil, w.refusal()
	}
	opened, err := sub.Stat(".")
	if err != nil {
		_ = sub.Close()
		errLine(w.o.Stderr, "init: cannot look at the opened folder %q: %s%s", path, errorClass(err), w.unchanged())
		return nil, w.refusal()
	}
	if !os.SameFile(info, opened) {
		_ = sub.Close()
		errLine(w.o.Stderr, "init: the folder %q changed while it was opened%s", path, w.unchanged())
		return nil, w.refusal()
	}
	return sub, ExitOK
}

// compare looks at the final name in d. found is false when nothing is
// there. Otherwise code is ExitOK when it is a regular file with the content
// of the template (the next steps are written), and w.refusal() when it is
// anything else; a symbolic link is refused, whatever it points to.
//
// The name is looked at with Lstat in d; what is not a regular file is
// refused and never opened. A regular file is opened by its path with
// O_NOFOLLOW (the kernel refuses a symbolic link at the last element: an
// os.Root would follow one that stays inside it, even with O_NOFOLLOW;
// TestRootOpenFollowsLinks) and O_NONBLOCK (a FIFO put there in between does
// not block), and the opened file must be a regular file, and the one that
// Lstat saw in d (os.SameFile): so the path that init tells leads to it.
//
// The refusals are of three kinds, told apart: what is there is not the file
// of the preset (refuse: the only one that advises to remove it), what init
// looked at changed while it looked (changed), and init could not look
// (unchecked: the class of the error, and nothing about what is there).
func (w *initRun) compare(d *os.Root, final string) (code int, found bool) {
	path := w.path(final)
	info, err := d.Lstat(final)
	if errors.Is(err, fs.ErrNotExist) {
		return ExitOK, false
	}
	refuse := func(why string) (int, bool) {
		errLine(w.o.Stderr, "init: %q is already there and %s; init does not replace it: remove it, and run init again", path, why)
		return w.refusal(), true
	}
	changed := func() (int, bool) {
		errLine(w.o.Stderr, "init: %q changed while init looked at it; init does not replace it: run init again", path)
		return w.refusal(), true
	}
	unchecked := func(what string, err error) (int, bool) {
		errLine(w.o.Stderr, "init: cannot %s %q (%s); init does not write there", what, path, errorClass(err))
		return w.refusal(), true
	}
	if err != nil {
		return unchecked("look at", err)
	}
	if !info.Mode().IsRegular() {
		if info.Mode()&fs.ModeSymlink != 0 {
			return refuse("is a symbolic link")
		}
		return refuse("is not a regular file")
	}
	if initBeforeFinalOpen != nil {
		initBeforeFinalOpen()
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, syscall.ELOOP):
		return refuse("is a symbolic link")
	case errors.Is(err, fs.ErrNotExist):
		// Lstat saw it, and it is gone.
		return changed()
	case err != nil:
		return unchecked("open", err)
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return unchecked("look at the file opened at", err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return changed()
	}
	// One byte more than the template tells a longer file.
	content, err := io.ReadAll(io.LimitReader(f, int64(len(w.data))+1))
	if err != nil {
		return unchecked("read", err)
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
	w.tempMade = true
	notPlaced := func(what string, err error) int {
		errLine(w.o.Stderr, "init: cannot %s the temporary file %q: %s; it was not put in place, and nothing was put under %q", what, w.path(temp), errorClass(err), w.path(final))
		w.removeTemp(d, temp, false)
		return ExitIncomplete
	}
	// The file that is put in place: the final name must lead to it at the
	// end.
	written, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return notPlaced("look at", err)
	}
	if err := initWrite(f, w.data); err != nil {
		_ = f.Close()
		return notPlaced("write", err)
	}
	if err := initSync(f); err != nil {
		_ = f.Close()
		return notPlaced("sync", err)
	}
	if err := initClose(f); err != nil {
		return notPlaced("close", err)
	}
	if initBeforeLink != nil {
		initBeforeLink()
	}
	err = initLink(d, temp, final)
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
	// The file went into the folder that init opened. The path that init
	// tells is looked at again from the repo root, by name: if a folder on
	// the way was swapped while init ran, it no longer leads to the file.
	// This is a check to notice that, not a guarantee where the file is: it
	// holds when the repository and the folders above it do not move while
	// init runs.
	//
	// On these two ends the folders that init created are not told (w.placed
	// is set): the file was put in place, and the list of the folders is for
	// a run that put nothing anywhere.
	now, err := os.Lstat(w.path(final))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errLine(w.o.Stderr, "init: the file was put in the folder that init opened, but %q cannot be looked at again (%s) to check that it leads to the file; look at %q", w.path(final), errorClass(err), filepath.Join(w.root, initFolders[0]))
		return ExitIncomplete
	}
	if err != nil || !os.SameFile(now, written) {
		errLine(w.o.Stderr, "init: the file was put in the folder that init opened, but %q no longer leads to it: a folder on the way changed while init ran; look at %q", w.path(final), filepath.Join(w.root, initFolders[0]))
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
// all of it was written.
func (w *initRun) tell(first string) bool {
	rel := relPath(w.preset + ".toml")
	text := first + "next steps:\n" +
		fmt.Sprintf("  1. copy it to %q, and there replace the op:// placeholder with the reference to your token (see the README, section \"Set up GitHub\")\n", w.path(w.preset+".toml")) +
		fmt.Sprintf("  2. add %s to .gitignore (to see whether it is ignored already, run git check-ignore -v %s in the root of the repository)\n", rel, rel) +
		"  3. for the settings of the MCP host, see the README (section \"Set up the MCP host\")\n"
	n, err := io.WriteString(w.o.Stdout, text)
	return err == nil && n == len(text)
}
