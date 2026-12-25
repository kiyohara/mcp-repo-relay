package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kiyohara/mcp-repo-relay/internal/config"
	"github.com/kiyohara/mcp-repo-relay/internal/procenv"
	"github.com/kiyohara/mcp-repo-relay/internal/state"
)

// The exit codes of the operation commands (docs/dev/design/m3-lifecycle/ §7.6).
// When there are several targets, the strongest wins: ExitIncomplete over
// ExitOK.
const (
	// ExitOK: what was asked is done. What may be left is told in lines.
	ExitOK = 0
	// ExitError: a mistake before anything was done (the command line, no
	// repo root, no usable state home). Nothing was done.
	ExitError = 1
	// ExitIncomplete: not done (stop: see Stop; doctor: an error line; logs:
	// no target, or it cannot be opened, or a current definition could not
	// be read; ps: an unknown row).
	ExitIncomplete = 2
)

// errorPrefix starts every line that a command writes to stderr, as in the
// rest of the cli.
const errorPrefix = "mcp-repo-relay: "

// gitTimeout bounds git rev-parse --show-toplevel, as in relay mode
// (internal/cli's gitTimeout; docs/dev/design/m3-lifecycle/ §7.5).
const gitTimeout = 10 * time.Second

// Options are what every command gets from the cli.
type Options struct {
	// Env is the whole environment that the command uses: the cli's
	// procenv.CompletePath(os.Environ(), completeDirs), passed through
	// procenv.CleanPath (§7.1). git and docker are looked up in its PATH, the
	// state home comes from it, and the children get it. Nothing else is
	// read.
	Env []string
	// Dir is the working directory, in which git rev-parse runs. Only the
	// commands that find a repo without --root use it.
	Dir string
	// Stdout gets the result (the table of ps, the log, the lines of
	// doctor), and Stderr the rest.
	Stdout io.Writer
	Stderr io.Writer
}

// Selection says which state directories a command is about (§7.1).
type Selection struct {
	// Root is the value of --root; "" finds the repo root with git rev-parse
	// --show-toplevel in Options.Dir. Not used with All.
	Root string
	// Name is a server name (it passed state.ValidName); "" means every
	// server of the repo.
	Name string
	// All selects every state directory of the state home, without a repo
	// (stop --all). git is not run.
	All bool
}

// Targets are the state directories that a selection found, and what was
// found on the way.
type Targets struct {
	// Root is the repo root (resolved); "" with All.
	Root string
	// Home is the state home (state.Home of Options.Env).
	Home string
	// List holds one entry per state directory, in the order of the keys.
	List []Target
	// Unassigned are the state directories that the selection could not
	// assign (not with All): their directory cannot be used (Err), or their
	// meta.json cannot be used (MetaErr), and no current definition has
	// their key. Nothing is done to them; the commands tell them, with their
	// key and path, as directories that may be of the selection (§7.1).
	Unassigned []Target
	// Configs are the current server definitions of the repo that the
	// selection read: the one of Name, or every .toml file of
	// <root>/.config/mcp-repo-relay with a server name. Empty with All.
	Configs []Config
	// Ignored are the names of the .toml files of
	// <root>/.config/mcp-repo-relay that are not server names (a reserved
	// name, say). Only when Name is "".
	Ignored []string
}

// ConfigFailed reports whether a current definition could not be read or
// parsed (logs and stop then end with ExitIncomplete, §7.6).
func (t *Targets) ConfigFailed() bool {
	return slices.ContainsFunc(t.Configs, func(c Config) bool { return c.Problems != nil })
}

// Config is one current server definition of the repo.
type Config struct {
	// Name is the server name and Path the file (state.ConfigPath).
	Name string
	Path string
	// Config is the parsed definition and Key its key; both are set only
	// when the file could be read and parsed.
	Config *config.Config
	Key    string
	// Problems are the lines that say why the definition cannot be used: a
	// fixed class when it cannot be read, or the lines of a *config.Error
	// (which hold no value of the file). Nil when it can be used. Write each
	// line in the %q form.
	Problems []string
}

// Target is one state directory that a selection found. P7b's Stop gets a
// list of them.
type Target struct {
	// Key is the key and Path the path of the state directory
	// (<home>/mcp-repo-relay/<key>), also when it does not exist.
	Key  string
	Path string
	// Dir is the state directory; nil when it does not exist, or when Err is
	// set.
	Dir *state.Dir
	// Err is why the directory cannot be used (from state.List). Show only
	// errorClass(Err), never its text.
	Err error
	// Name is the server name: of the current definition, or else of the
	// record; "" when neither is known.
	Name string
	// Current is the current definition whose key this is; nil when the
	// directory was selected by its record only.
	Current *Config
	// Meta is the meta.json that the selection read; nil when there is none
	// or it could not be used, and always with All (which does not need the
	// records to select). Commands that report the records read them again
	// (readView), in the order of §5.4.
	Meta *state.Meta
	// MetaErr is why the meta.json that the selection read cannot be used
	// (state.ReadMeta); nil when it is missing (no record) or could be used.
	// Show only recordClass(MetaErr).
	MetaErr error
}

// recordNote tells, for a line about a selected directory, that it has no
// record or one that cannot be used (§7.1); "" otherwise.
func (t *Target) recordNote() string {
	switch {
	case t.Dir == nil:
		return ""
	case t.MetaErr != nil:
		return " (its meta.json cannot be used: " + recordClass(t.MetaErr) + ")"
	case t.Meta == nil:
		return " (no record)"
	}
	return ""
}

// unassignedText tells why u (one of Targets.Unassigned) could not be
// assigned, in fixed words.
func unassignedText(u Target) string {
	if u.Err != nil {
		return fmt.Sprintf("the state directory %q (key %s) cannot be used: %s; it cannot be told whose it is", u.Path, u.Key, errorClass(u.Err))
	}
	return fmt.Sprintf("the meta.json of the state directory %q (key %s) cannot be used: %s; it cannot be told whose it is", u.Path, u.Key, recordClass(u.MetaErr))
}

// Select finds the targets of a command (§7.1): with All, every state
// directory of the state home; otherwise the union of the directories whose
// meta.json has the repo root (and Name, when it is set) and those of the
// keys of the current definitions. A current definition that cannot be read
// does not stop the selection: its lines are in Targets.Configs. A directory
// without a usable meta.json is selected only by the key of a current
// definition; one of those keys whose directory does not exist is a Target
// with a nil Dir. A directory that cannot be used, or whose meta.json cannot
// be used, and that no current key selects, is in Targets.Unassigned.
//
// A failure is a line for stderr (without the prefix), and the command ends
// with ExitError: no repo root, or no usable state home.
func Select(ctx context.Context, o Options, s Selection) (*Targets, string) {
	t := &Targets{}
	if !s.All {
		root, problem := FindRoot(ctx, o, s.Root)
		if problem != nil {
			return nil, problem.withRootFlag()
		}
		t.Root = root
		t.Configs, t.Ignored = ReadConfigs(root, s.Name)
	}
	home, err := state.Home(o.Env)
	if err != nil {
		return nil, "cannot place the state home: neither XDG_STATE_HOME nor HOME is an absolute path"
	}
	t.Home = home
	entries, err := state.List(home)
	if err != nil {
		return nil, fmt.Sprintf("cannot use the state home %q: %s", home, errorClass(err))
	}
	selectDirs(t, entries, s)
	return t, ""
}

// RootProblem is why FindRoot found no repo root. It holds the reason only.
// What to do about it depends on the command, so the caller asks for the
// line with the advice: withRootFlag for a command that has --root (stop,
// logs), withoutRootFlag for one that has not (init, doctor).
type RootProblem struct {
	reason string
	kind   rootProblemKind
}

// rootProblemKind is what the advice depends on.
type rootProblemKind int

const (
	// rootUnusable: the value of --root cannot be used. The reason says why,
	// and no advice follows.
	rootUnusable rootProblemKind = iota
	// rootNoGit: git is not in PATH.
	rootNoGit
	// rootNoDir: the working directory is not known.
	rootNoDir
	// rootGitSlow: git did not finish in time.
	rootGitSlow
	// rootNotFound: git gave no usable root (outside a repository, say).
	rootNotFound
)

// withRootFlag is the line for stderr (without the prefix) of a command that
// has --root.
func (p *RootProblem) withRootFlag() string {
	switch p.kind {
	case rootUnusable:
		return p.reason
	case rootNotFound:
		return p.reason + "; run inside a git repository or use --root"
	default:
		return p.reason + "; use --root"
	}
}

// withoutRootFlag is the line for stderr (without the prefix) of a command
// that has no --root.
func (p *RootProblem) withoutRootFlag() string {
	switch p.kind {
	case rootUnusable:
		return p.reason
	case rootNoGit:
		return p.reason + "; install git or fix PATH"
	default:
		return p.reason + "; run inside a git repository"
	}
}

// FindRoot returns the repo root: root (the value of --root) resolved with
// state.ResolveRoot, or, when it is "", the output of git rev-parse
// --show-toplevel in o.Dir, with git looked up in the PATH of o.Env. A
// failure has a fixed reason: the error of internal/state is not shown, only
// its class (§10.2).
func FindRoot(ctx context.Context, o Options, root string) (string, *RootProblem) {
	if root != "" {
		r, err := state.ResolveRoot(root)
		if err != nil {
			return "", &RootProblem{kind: rootUnusable, reason: fmt.Sprintf("cannot use the root %q: %s", root, errorClass(err))}
		}
		return r, nil
	}
	if o.Dir == "" {
		return "", &RootProblem{kind: rootNoDir, reason: "cannot find the working directory to look for the repository root"}
	}
	gitCtx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	r, err := state.RepoRoot(gitCtx, o.Dir, o.Env)
	switch {
	case err == nil:
		return r, nil
	case errors.Is(err, procenv.ErrNotFound):
		return "", &RootProblem{kind: rootNoGit, reason: "git is not in PATH"}
	case errors.Is(err, context.DeadlineExceeded):
		return "", &RootProblem{kind: rootGitSlow, reason: "git rev-parse --show-toplevel did not finish in time"}
	}
	return "", &RootProblem{kind: rootNotFound, reason: "the repository root could not be found with git rev-parse --show-toplevel"}
}

// configDirName is the folder of the server definitions below the repo root
// (state.ConfigPath).
var configDirName = filepath.Join(".config", "mcp-repo-relay")

// ReadConfigs reads the current definitions of the repo at root: the one of
// name, or, when name is "", every <name>.toml of <root>/.config/mcp-repo-relay
// whose name is a server name. ignored lists the other .toml files there (a
// reserved name, M2-21; a name that is not a server name). A missing folder
// has no definitions, and a missing <name>.toml is no definition of name.
func ReadConfigs(root, name string) (configs []Config, ignored []string) {
	names := []string{name}
	if name == "" {
		names = nil
		entries, err := os.ReadDir(filepath.Join(root, configDirName))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// The folder cannot be listed: one entry that says so.
			return []Config{{Path: filepath.Join(root, configDirName), Problems: []string{"cannot list the server definitions: " + errorClass(err)}}}, nil
		}
		for _, e := range entries {
			// Every entry whose name ends in .toml, whatever its type: one
			// that is not a regular file (a folder, a link to nothing) is a
			// definition that cannot be read, not silently skipped (§7.5, 2).
			base, ok := strings.CutSuffix(e.Name(), ".toml")
			if !ok {
				continue
			}
			if state.ValidName(base) {
				names = append(names, base)
			} else {
				ignored = append(ignored, e.Name())
			}
		}
	}
	for _, n := range names {
		if c, found := readConfig(root, n); found {
			configs = append(configs, c)
		}
	}
	return configs, ignored
}

// readConfig reads and parses the definition of name. found is false when
// there is no entry <name>.toml (Lstat tells ENOENT): the server has no
// current definition (its hubs are still found by their records), which is
// not a problem. An entry that is there but cannot be read (a symbolic link
// to nothing, a folder, a file that cannot be opened) is a definition with a
// problem.
func readConfig(root, name string) (c Config, found bool) {
	c = Config{Name: name, Path: state.ConfigPath(root, name)}
	data, err := state.ReadConfig(c.Path)
	if errors.Is(err, fs.ErrNotExist) {
		_, lerr := os.Lstat(c.Path)
		switch {
		case errors.Is(lerr, fs.ErrNotExist):
			return Config{}, false
		case lerr == nil:
			c.Problems = []string{"cannot read the server definition: it is there, but what it points to does not exist"}
		default:
			c.Problems = []string{"cannot read the server definition: " + errorClass(lerr)}
		}
		return c, true
	}
	if err != nil {
		c.Problems = []string{"cannot read the server definition: " + errorClass(err)}
		return c, true
	}
	cfg, err := config.Parse(data, c.Path)
	if err != nil {
		var ce *config.Error
		if errors.As(err, &ce) {
			c.Problems = problemLines(ce)
		} else {
			c.Problems = []string{fmt.Sprintf("the server definition cannot be used (%T)", err)}
		}
		return c, true
	}
	c.Config = cfg
	c.Key = state.Key(root, name, data)
	return c, true
}

// problemLines are the lines of the problems of ce, built from its fields
// (none holds a value of the file; the path is shown apart): "<key>:
// <message>", "line <n>: <message>" for a syntax error, or the message.
func problemLines(ce *config.Error) []string {
	var lines []string
	for _, p := range ce.Problems {
		switch {
		case p.Key != "":
			lines = append(lines, p.Key+": "+p.Message)
		case p.Line > 0:
			lines = append(lines, fmt.Sprintf("line %d: %s", p.Line, p.Message))
		default:
			lines = append(lines, p.Message)
		}
	}
	if len(lines) == 0 {
		lines = []string{"the server definition is not valid"}
	}
	return lines
}

// selectDirs picks the entries of List for t and s: it sets t.List and
// t.Unassigned.
func selectDirs(t *Targets, entries []state.ListEntry, s Selection) {
	current := map[string]*Config{}
	for i := range t.Configs {
		if c := &t.Configs[i]; c.Key != "" {
			current[c.Key] = c
		}
	}
	var list []Target
	seen := map[string]bool{}
	for _, e := range entries {
		target := Target{Key: e.Key, Path: e.Path, Dir: e.Dir, Err: e.Err, Current: current[e.Key]}
		if s.All {
			// Every directory; the records are not needed to select.
			seen[e.Key] = true
			list = append(list, target)
			continue
		}
		if e.Dir != nil {
			target.Meta, target.MetaErr = e.Dir.ReadMeta()
		}
		switch {
		case target.Current != nil:
		case target.Meta != nil && target.Meta.Root == t.Root && (s.Name == "" || target.Meta.Name == s.Name):
		case target.Err != nil || target.MetaErr != nil:
			t.Unassigned = append(t.Unassigned, target)
			continue
		default:
			continue
		}
		switch {
		case target.Current != nil:
			target.Name = target.Current.Name
		case target.Meta != nil:
			target.Name = target.Meta.Name
		}
		seen[e.Key] = true
		list = append(list, target)
	}
	for key, c := range current {
		if !seen[key] {
			list = append(list, Target{
				Key:     key,
				Path:    filepath.Join(t.Home, "mcp-repo-relay", key),
				Name:    c.Name,
				Current: c,
			})
		}
	}
	slices.SortFunc(list, func(a, b Target) int { return strings.Compare(a.Key, b.Key) })
	t.List = list
}
