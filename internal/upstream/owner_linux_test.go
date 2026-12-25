package upstream

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// Tests of the owner check that only Linux has (docs/dev/design/m2-owner-check/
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

// cancelInFind returns h with a hook that calls cancel when the check reads
// its first file (the owner check is running).
func cancelInFind(h ownerHooks, cancel func()) ownerHooks {
	read := h.readFile
	h.readFile = func(name string) ([]byte, error) {
		cancel()
		return read(name)
	}
	return h
}

// failInFind returns h with a hook that calls cancel and fails the read of
// the tables, so that the check fails as unreadable.
func failInFind(h ownerHooks, cancel func()) ownerHooks {
	h.readFile = func(string) ([]byte, error) {
		cancel()
		return nil, errors.New("the read fails in the test")
	}
	return h
}

// TestOwnerTrialBindAfterClose: the listener closes between the rows and the
// trial bind, and leaves a connection in TIME_WAIT on its port. The trial
// bind (with SO_REUSEADDR) shares the port with it and works, which alone
// would read as SO_REUSEPORT; the rows read again give no_listener (§3.2.4).
//
// Not parallel: see ownGroup.
func TestOwnerTrialBindAfterClose(t *testing.T) {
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
//
// Not parallel: see ownGroup.
func TestOwnerRowsNarrow(t *testing.T) {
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

// portHex is port as the tables print it.
func portHex(port int) string { return fmt.Sprintf("%04X", port) }

// TestOwnerRowsStrict: a row that does not parse makes the check fail as
// unreadable, instead of being skipped, and so do two rows of one inode that
// do not agree; a row that appears twice as it is (the table changed while it
// was read) counts once.
//
// Not parallel: see ownGroup.
func TestOwnerRowsStrict(t *testing.T) {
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
		"a row number that is not a number": func(data []byte) []byte {
			return append(data, "  x9: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n"...)
		},
		"a remote address that does not parse": func(data []byte) []byte {
			return append(data, "  99: 0100007F:1F90 0000000G:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n"...)
		},
		"a remote address without a port": func(data []byte) []byte {
			return append(data, "  99: 0100007F:1F90 00000000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0\n"...)
		},
		// The row of the listener again, with the same inode and another
		// address or uid: the table contradicts itself.
		"the inode of the listener on another address": func(data []byte) []byte {
			return append(data, ("  99: 00000000:" + portHex(port) + " 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 " + strconv.FormatUint(id.inode, 10) + " 1 0\n")...)
		},
		"the inode of the listener with another uid": func(data []byte) []byte {
			// The uid of the row of the listener is the effective uid (the
			// find passed), so this one differs from it.
			return append(data, ("  99: 0100007F:" + portHex(port) + " 00000000:0000 0A 00000000:00000000 00:00000000 00000000 " + strconv.Itoa(os.Geteuid()+1) + "        0 " + strconv.FormatUint(id.inode, 10) + " 1 0\n")...)
		},
		// The same inode in a row that is not a candidate: the table
		// contradicts itself as well.
		"the inode of the listener on another port": func(data []byte) []byte {
			return append(data, ("  99: 0100007F:" + portHex(port^1) + " 00000000:0000 0A 00000000:00000000 00:00000000 00000000 " + strconv.Itoa(os.Geteuid()) + "        0 " + strconv.FormatUint(id.inode, 10) + " 1 0\n")...)
		},
		"the inode of the listener on 127.0.0.2": func(data []byte) []byte {
			return append(data, ("  99: 0200007F:" + portHex(port) + " 00000000:0000 0A 00000000:00000000 00:00000000 00000000 " + strconv.Itoa(os.Geteuid()) + "        0 " + strconv.FormatUint(id.inode, 10) + " 1 0\n")...)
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

// TestOwnerRowOtherUID: the row of the listener says that its socket belongs
// to another user than the one of the check. The trial bind cannot see
// SO_REUSEPORT on such a socket (only sockets of the same user share a port
// by SO_REUSEPORT; TestOwnerOtherUIDListener measures it as root), so the
// check refuses, at ready and in the recheck. Here the table is rewritten:
// the socket is the test's own.
//
// Not parallel: see ownGroup.
func TestOwnerRowOtherUID(t *testing.T) {
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	id, reason := findListener(defaultOwnerHooks(), ownGroup(), port, nil)
	requireReason(t, "find", reason, "")

	inode := " " + strconv.FormatUint(id.inode, 10) + " "
	other := overrideFile(procTCPv4, func(data []byte) []byte {
		var out []byte
		for line := range bytes.Lines(data) {
			if bytes.Contains(line, []byte(inode)) {
				fields := strings.Fields(string(line))
				fields[7] = strconv.Itoa(os.Geteuid() + 1)
				line = []byte(strings.Join(fields, " ") + "\n")
			}
			out = append(out, line...)
		}
		return out
	})
	_, reason = findListener(other, ownGroup(), port, nil)
	requireReason(t, "find with the socket of another user", reason, OwnerUnreadable)
	requireReason(t, "recheck with the socket of another user", recheckListener(other, port, id), OwnerUnreadable)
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
//
// Not parallel: see ownGroup.
func TestOwnerPidReuse(t *testing.T) {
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
