package fakedocker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// The state of the fake is one file per container, <state dir>/<name>.json.
//
// Whether a container is running is not decided by its pid: a pid can be
// reused by an unrelated process, and a process that has exited but was not
// reaped yet still has one. Instead the container process holds an exclusive
// flock on its state file for as long as it lives. The kernel drops the lock
// when the process ends, however it ends. The other commands probe the lock
// with a shared, non-blocking request: if they get it, the container is gone
// and the file is a leftover. Only a pid whose lock is held is ever
// signalled.

// Container is what the container process records about itself.
type Container struct {
	// Name is the value of --name.
	Name string `json:"name"`
	// ID is the id of the container: 64 hexadecimal digits, new for every
	// container. `docker ps` shows the first 12 unless --no-trunc is given.
	ID string `json:"id"`
	// PID is the process id of the container: a process of its own, in a
	// process group of its own, apart from the `docker run` CLI. It is what
	// `docker stop` and `docker rm -f` signal.
	PID int `json:"pid"`
	// CLIPID is the process id of the `docker run` CLI that started the
	// container. The container does not end with the CLI: when the CLI is
	// killed, the container goes on (as with Docker).
	CLIPID int `json:"cli_pid"`
	// HostPort is the port on 127.0.0.1 that `docker port` reports.
	HostPort int `json:"host_port"`
	// ContainerPort is the port from -p 127.0.0.1::<port>.
	ContainerPort int `json:"container_port"`
	// Image is the image argument.
	Image string `json:"image"`
}

// stateRecord is the content of a state file: the container and its labels
// (--label). The labels are kept out of Container so that a Container stays
// comparable with ==; `docker ps` shows and filters them.
type stateRecord struct {
	Container
	Labels map[string]string `json:"labels"`
}

// containerName is what Docker accepts as a container name. It also makes the
// name safe to use as a file name.
var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

const (
	stateSuffix = ".json"
	// pollInterval is how often a command looks whether a process has gone.
	pollInterval = 10 * time.Millisecond
	// killWait is how long a command waits for a process to go after SIGKILL
	// before it gives up and reports an error.
	killWait = 10 * time.Second
)

var (
	errNoSuchContainer = errors.New("no such container")
	errNameInUse       = errors.New("container name is already in use")
)

func statePath(dir, name string) string { return filepath.Join(dir, name+stateSuffix) }

// flock calls flock(2) and retries when a signal interrupts it.
func flock(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// lockHeld reports whether another process holds the exclusive lock on f,
// that is, whether the container that wrote f is still running.
func lockHeld(f *os.File) (bool, error) {
	err := flock(f, syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		_ = flock(f, syscall.LOCK_UN)
		return false, nil
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err
}

// waitReleased waits until the lock on f is no longer held, for at most
// timeout. It reports whether the lock was released.
func waitReleased(f *os.File, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		held, err := lockHeld(f)
		if err == nil && !held {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(pollInterval)
	}
}

// ownedState is the state file of the running container process. The file
// must stay open, and therefore referenced, until the process ends: closing
// it would release the lock.
type ownedState struct {
	dir  string
	name string
	file *os.File
}

// publishState makes the container visible to the other commands. It returns
// errNameInUse when a running container already has the name.
//
// The file is written and locked under a temporary name and then linked to
// its final name, so that whoever can open <name>.json sees complete content
// and a held lock.
func publishState(dir string, rec stateRecord) (*ownedState, error) {
	c := rec.Container
	data, err := json.Marshal(rec)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*ownedState, error) {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := flock(tmp, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fail(err)
	}
	final := statePath(dir, c.Name)
	for attempt := 0; ; attempt++ {
		err := os.Link(tmp.Name(), final)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) || attempt > 0 {
			return fail(err)
		}
		// The name exists. A leftover of a dead container is replaced; a
		// running one keeps the name.
		_, lock, err := openContainer(dir, c.Name)
		if err == nil {
			_ = lock.Close()
			return fail(errNameInUse)
		}
		if !errors.Is(err, errNoSuchContainer) {
			return fail(err)
		}
	}
	_ = os.Remove(tmp.Name())
	return &ownedState{dir: dir, name: c.Name, file: tmp}, nil
}

// remove takes the container out of the state directory, like --rm does when
// a container exits. The lock stays held until the process ends.
func (s *ownedState) remove() {
	removeState(s.dir, s.name, s.file)
}

// removeState removes the state file of name if it still is the file that f
// has open (and not the file of a newer container with the same name).
func removeState(dir, name string, f *os.File) {
	path := statePath(dir, name)
	mine, err := f.Stat()
	if err != nil {
		return
	}
	current, err := os.Stat(path)
	if err != nil || !os.SameFile(mine, current) {
		return
	}
	_ = os.Remove(path)
}

// openContainer returns the running container called name and its open state
// file, on which the caller can wait with waitReleased. It returns
// errNoSuchContainer when there is none; a leftover file of a container whose
// process is gone is removed on the way.
func openContainer(dir, name string) (Container, *os.File, error) {
	rec, f, err := openRecord(dir, name)
	return rec.Container, f, err
}

// openRecord is openContainer with the labels.
func openRecord(dir, name string) (stateRecord, *os.File, error) {
	var none stateRecord
	if !containerName.MatchString(name) {
		return none, nil, errNoSuchContainer
	}
	f, err := os.Open(statePath(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return none, nil, errNoSuchContainer
	}
	if err != nil {
		return none, nil, err
	}
	held, err := lockHeld(f)
	if err != nil {
		_ = f.Close()
		return none, nil, err
	}
	if !held {
		removeState(dir, name, f)
		_ = f.Close()
		return none, nil, errNoSuchContainer
	}
	data, err := io.ReadAll(f)
	if err != nil {
		_ = f.Close()
		return none, nil, err
	}
	var rec stateRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		_ = f.Close()
		return none, nil, fmt.Errorf("state file of %s: %w", name, err)
	}
	// A pid of 0, 1 or below would address a process group, init or every
	// process. Never pass such a value to kill(2).
	if rec.Name != name || rec.PID <= 1 {
		_ = f.Close()
		return none, nil, fmt.Errorf("state file of %s is not valid", name)
	}
	return rec, f, nil
}

// listContainers returns the running containers in dir, sorted by name.
func listContainers(dir string) ([]Container, error) {
	records, err := listRecords(dir)
	if err != nil {
		return nil, err
	}
	containers := make([]Container, 0, len(records))
	for _, rec := range records {
		containers = append(containers, rec.Container)
	}
	return containers, nil
}

// listRecords is listContainers with the labels.
func listRecords(dir string) ([]stateRecord, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var records []stateRecord
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), stateSuffix)
		if !ok || !containerName.MatchString(name) {
			continue
		}
		rec, lock, err := openRecord(dir, name)
		if errors.Is(err, errNoSuchContainer) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_ = lock.Close()
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Name < records[j].Name })
	return records, nil
}

// signalContainer sends sig to the process of c. A process that is already
// gone is not an error.
func signalContainer(c Container, sig syscall.Signal) error {
	if c.PID <= 1 {
		return fmt.Errorf("refusing to signal pid %d", c.PID)
	}
	if err := syscall.Kill(c.PID, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
