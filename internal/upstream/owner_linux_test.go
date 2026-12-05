package upstream

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// Tests of the owner check that only Linux has (docs/design/m2-owner-check.md
// §8.2): the rows of /proc/self/net/tcp{,6}, and the stat files.

// getsid returns the session id of this process (the syscall package has no
// Getsid on Linux).
func getsid() (int, error) {
	sid, _, errno := syscall.RawSyscall(syscall.SYS_GETSID, 0, 0, 0)
	if errno != 0 {
		return 0, errno
	}
	return int(sid), nil
}

// TestOwnerTrialBindAfterClose: the listener closes between the rows and the
// trial bind, and leaves a connection in TIME_WAIT on its port. The trial
// bind (with SO_REUSEADDR) shares the port with it and works, which alone
// would read as SO_REUSEPORT; the rows read again give no_listener (§3.2.4).
func TestOwnerTrialBindAfterClose(t *testing.T) {
	t.Parallel()
	h := defaultOwnerHooks()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")
	client, server := acceptOne(t, child, port)
	timeWait(t, client, server)
	_ = child.Close()

	requireReason(t, "trial bind alone", trialBind(port), OwnerReusePort)
	requireReason(t, "trial bind after the rows", trialBindAfterRows(h, port, id), OwnerNoListener)
}

// TestOwnerRowsNarrow: a v6only [::] listener of the same user next to the
// 127.0.0.1 one adds a LISTEN row on the port, but cannot receive connections
// to 127.0.0.1: it does not count, and the check still passes (the DoS of
// §3.2.2).
func TestOwnerRowsNarrow(t *testing.T) {
	t.Parallel()
	h := defaultOwnerHooks()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	mustListen(t, modeV6Only, port, false)

	data, err := os.ReadFile(procTCPv6)
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := parseTCPTable(data, true)
	if !ok {
		t.Fatal("tcp6 does not parse")
	}
	listening := 0
	for _, row := range rows {
		if row.state == tcpListenState && row.port == port {
			listening++
		}
	}
	if listening != 1 {
		t.Fatalf("LISTEN rows of the port in tcp6 = %d, want 1 (the v6only listener)", listening)
	}

	id, reason := findListener(h, ownGroup(), port, nil)
	requireReason(t, "find", reason, "")
	requireReason(t, "recheck", recheckListener(h, port, id), "")
}

// overrideFile returns hooks whose readFile answers name with replace(the
// real contents).
func overrideFile(name string, replace func([]byte) []byte) ownerHooks {
	return ownerHooks{readFile: func(path string) ([]byte, error) {
		data, err := os.ReadFile(path)
		if err != nil || path != name {
			return data, err
		}
		return replace(data), nil
	}}
}

// TestOwnerRowsStrict: a row that does not parse makes the check fail as
// unreadable, instead of being skipped; a row that appears twice (the table
// changed while it was read) counts once.
func TestOwnerRowsStrict(t *testing.T) {
	t.Parallel()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(defaultOwnerHooks(), ownGroup(), port, nil)
	requireReason(t, "find", reason, "")

	broken := map[string]func([]byte) []byte{
		"a short row": func(data []byte) []byte { return append(data, "  99: 0100007F:1F90\n"...) },
		"an address that is not hex": func(data []byte) []byte {
			return append(data, "  99: 0100007G:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n"...)
		},
		"an empty line in the middle": func(data []byte) []byte {
			lines := bytes.SplitAfter(data, []byte("\n"))
			return bytes.Join(append(lines[:1], append([][]byte{[]byte("\n")}, lines[1:]...)...), nil)
		},
		"no header": func(data []byte) []byte {
			_, rest, _ := bytes.Cut(data, []byte("\n"))
			return rest
		},
		"a state that is not hex": func(data []byte) []byte {
			return append(data, "  99: 0100007F:1F90 00000000:0000 ZZ 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n"...)
		},
	}
	for name, replace := range broken {
		h := overrideFile(procTCPv4, replace)
		_, reason := findListener(h, ownGroup(), port, nil)
		requireReason(t, "find with "+name, reason, OwnerUnreadable)
		requireReason(t, "recheck with "+name, recheckListener(h, port, id), OwnerUnreadable)
	}

	twice := overrideFile(procTCPv4, func(data []byte) []byte {
		inode := " " + strconv.FormatUint(id.inode, 10) + " "
		for line := range bytes.Lines(data) {
			if bytes.Contains(line, []byte(inode)) {
				return append(data, line...)
			}
		}
		t.Error("the row of the listener is not in the table")
		return data
	})
	found, reason := findListener(twice, ownGroup(), port, nil)
	requireReason(t, "find with the row twice", reason, "")
	requireReason(t, "recheck with the row twice", recheckListener(twice, port, found), "")
}

// TestParseTCPRow reads rows written the way the kernel writes them on a
// little-endian host (amd64, arm64).
func TestParseTCPRow(t *testing.T) {
	t.Parallel()
	table := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 111 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 222 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 0200007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 333 1 0000000000000000 100 0 0 10 0\n" +
		"   3: 0100007F:1F90 0100007F:9C40 01 00000000:00000000 00:00000000 00000000     0        0 444 1 0000000000000000 100 0 0 10 0\n"
	rows, ok := parseTCPTable([]byte(table), false)
	if !ok || len(rows) != 4 {
		t.Fatalf("parse: ok=%v rows=%d", ok, len(rows))
	}
	if !rows[0].exactLoopback4() || rows[0].port != 8080 || rows[0].uid != 1000 || rows[0].inode != 111 {
		t.Fatalf("row 0 = %+v", rows[0])
	}
	var got []uint64
	for _, row := range rows {
		if row.candidate(8080) {
			got = append(got, row.inode)
		}
	}
	if len(got) != 2 || got[0] != 111 || got[1] != 222 {
		t.Fatalf("candidates = %v, want [111 222] (127.0.0.1 and 0.0.0.0 that listen)", got)
	}

	table6 := "  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 0000000000000000FFFF00000100007F:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 555 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 0000000000000000FFFF000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 666 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 777 1 0000000000000000 100 0 0 10 0\n" +
		"   3: 00000000000000000000000001000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 888 1 0000000000000000 100 0 0 10 0\n"
	rows, ok = parseTCPTable([]byte(table6), true)
	if !ok || len(rows) != 4 {
		t.Fatalf("parse tcp6: ok=%v rows=%d", ok, len(rows))
	}
	got = nil
	for _, row := range rows {
		if row.candidate(8080) {
			got = append(got, row.inode)
		}
	}
	if len(got) != 2 || got[0] != 555 || got[1] != 666 {
		t.Fatalf("tcp6 candidates = %v, want [555 666] (the v4-mapped ones; not [::] nor [::1])", got)
	}
	if rows[0].exactLoopback4() {
		t.Fatal("a v4-mapped row counts as AF_INET 127.0.0.1")
	}
}

// replaceStatField returns the stat contents with field (5 = pgrp, 22 =
// starttime) set to value.
func replaceStatField(data []byte, field int, value string) []byte {
	end := bytes.LastIndexByte(data, ')')
	fields := strings.Fields(string(data[end+1:]))
	fields[field-3] = value
	return append(append([]byte{}, data[:end+1]...), (" " + strings.Join(fields, " ") + "\n")...)
}

// TestOwnerPidReuse: a process whose stat file, read again after its fds,
// shows another group or another start time does not count (its pid may
// belong to somebody else by then), and the check fails. A child that has
// been reaped fails it too.
func TestOwnerPidReuse(t *testing.T) {
	t.Parallel()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	self := filepath.Join(procRootDir, strconv.Itoa(os.Getpid()), "stat")

	for _, tc := range []struct {
		name  string
		field int
		value string
	}{
		{"another start time", 22, "1"},
		{"another group", 5, strconv.Itoa(ownGroup() + 1)},
	} {
		var mu sync.Mutex
		reads := 0
		h := ownerHooks{readFile: func(path string) ([]byte, error) {
			data, err := os.ReadFile(path)
			if err != nil || path != self {
				return data, err
			}
			mu.Lock()
			reads++
			n := reads
			mu.Unlock()
			if n < 2 {
				return data, nil
			}
			return replaceStatField(data, tc.field, tc.value), nil
		}}
		_, reason := findListener(h, ownGroup(), port, nil)
		requireReason(t, tc.name+" on the second read", reason, OwnerNoListener)
		if reads < 2 {
			t.Fatalf("%s: the stat file of the process was read %d times, want 2", tc.name, reads)
		}
	}

	_, reason := findListener(defaultOwnerHooks(), ownGroup(), port, func() bool { return false })
	requireReason(t, "a reaped child", reason, OwnerNoListener)
	_, reason = findListener(defaultOwnerHooks(), ownGroup(), port, nil)
	requireReason(t, "unchanged", reason, "")
}

func TestParseProcStatStart(t *testing.T) {
	t.Parallel()
	data := []byte("123 (a b) c) S 1 456 456 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 98765 1000 10\n")
	pgrp, start, ok := parseProcStatStart(data)
	if !ok || pgrp != 456 || start != 98765 {
		t.Fatalf("parseProcStatStart = %d, %d, %v; want 456, 98765, true", pgrp, start, ok)
	}
	if _, _, ok := parseProcStatStart([]byte("123 (x) S 1 456 456")); ok {
		t.Fatal("a short stat parsed")
	}
}
