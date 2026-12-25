package upstream

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// The owner check on Linux (docs/dev/design/m2-owner-check/ §3.2). It reads the
// TCP tables of the network namespace of this process (/proc/self/net/tcp and
// tcp6), the stat files of the processes, and the fd links of the processes
// of the group. It never reads comm, cmdline or environ. On top of the rows,
// a trial bind with SO_REUSEADDR and SO_REUSEPORT tells whether the listener
// has SO_REUSEPORT, which /proc does not show.

// ownerCheckSupported: the owner check works on this system.
const ownerCheckSupported = true

// soReusePort is SO_REUSEPORT on Linux (the syscall package does not have it
// on every architecture).
const soReusePort = 0xf

// tcpListenState is the state of a LISTEN row (TCP_LISTEN).
const tcpListenState = 0x0a

// ownerHooks are the points where the tests replace the system.
type ownerHooks struct {
	// readFile reads a file under /proc: the TCP tables and the stat files.
	readFile func(name string) ([]byte, error)
}

func defaultOwnerHooks() ownerHooks { return ownerHooks{readFile: os.ReadFile} }

// listenerID is the listener that was found: the inode of its socket.
type listenerID struct {
	inode uint64
}

// listenerIDsUsable is the part of the self-test that reads what the check
// remembers of two live listeners of this process: their inodes are set and
// differ.
func listenerIDsUsable(a, b listenerID) bool {
	return a.inode != 0 && b.inode != 0 && a.inode != b.inode
}

// tcpRow is a row of /proc/self/net/tcp or tcp6, as far as the check needs.
type tcpRow struct {
	v6    bool
	addr  [16]byte // v4 in the first 4 bytes
	port  int
	state int
	uid   int
	inode uint64
}

var (
	loopback4   = [4]byte{127, 0, 0, 1}
	mapped4     = [12]byte{10: 0xff, 11: 0xff}
	procTCPv4   = "/proc/self/net/tcp"
	procTCPv6   = "/proc/self/net/tcp6"
	procRootDir = "/proc"
)

// candidate reports whether the row is a listener on port that can receive
// connections to 127.0.0.1:port: 127.0.0.1 or 0.0.0.0 in tcp, their
// v4-mapped forms in tcp6. [::] is not counted: a dual-stack [::] cannot be
// bound next to 127.0.0.1 at all, and a v6only one does not receive those
// connections. Other loopback addresses do not receive them either.
func (r tcpRow) candidate(port int) bool {
	if r.state != tcpListenState || r.port != port {
		return false
	}
	var v4 [4]byte
	if r.v6 {
		if [12]byte(r.addr[:12]) != mapped4 {
			return false
		}
		v4 = [4]byte(r.addr[12:16])
	} else {
		v4 = [4]byte(r.addr[:4])
	}
	return v4 == loopback4 || v4 == [4]byte{}
}

// exactLoopback4 reports whether the row is an AF_INET socket on exactly
// 127.0.0.1 (rule R1).
func (r tcpRow) exactLoopback4() bool {
	return !r.v6 && [4]byte(r.addr[:4]) == loopback4
}

// candidates reads both tables and returns the candidate rows for port, one
// per inode. ok is false when a table cannot be read, a row does not parse,
// or a row with the inode of a candidate does not agree with it, candidate
// or not (a row that appears twice as it is, because the table changed while
// it was read, counts once).
func candidates(h ownerHooks, port int) (rows []tcpRow, ok bool) {
	seen := map[uint64]tcpRow{}
	var others []tcpRow
	for _, table := range []struct {
		name string
		v6   bool
	}{{procTCPv4, false}, {procTCPv6, true}} {
		data, err := h.readFile(table.name)
		if table.v6 && errors.Is(err, fs.ErrNotExist) {
			continue // a kernel without IPv6
		}
		if err != nil {
			return nil, false
		}
		all, parsed := parseTCPTable(data, table.v6)
		if !parsed {
			return nil, false
		}
		for _, row := range all {
			if !row.candidate(port) {
				if row.inode != 0 {
					others = append(others, row)
				}
				continue
			}
			if before, dup := seen[row.inode]; dup {
				if before != row {
					return nil, false
				}
				continue
			}
			seen[row.inode] = row
			rows = append(rows, row)
		}
	}
	// A row that is not a candidate but has the inode of one (another port,
	// address or state): the table contradicts itself.
	for _, row := range others {
		if _, dup := seen[row.inode]; dup {
			return nil, false
		}
	}
	return rows, true
}

// parseTCPTable parses a whole table. A table is a header line and then one
// row per line; the last line may be empty. Every row must parse: a row that
// is skipped could be the listener of somebody else.
func parseTCPTable(data []byte, v6 bool) ([]tcpRow, bool) {
	lines := bytes.Split(data, []byte("\n"))
	if len(lines) == 0 {
		return nil, false
	}
	header := bytes.Fields(lines[0])
	if len(header) == 0 || string(header[0]) != "sl" {
		return nil, false
	}
	var rows []tcpRow
	for i, line := range lines[1:] {
		if len(bytes.TrimSpace(line)) == 0 {
			if i == len(lines)-2 {
				break // the newline at the end
			}
			return nil, false
		}
		row, ok := parseTCPRow(line, v6)
		if !ok {
			return nil, false
		}
		rows = append(rows, row)
	}
	return rows, true
}

// parseTCPRow parses one row:
//
//	sl local_address rem_address st tx_queue:rx_queue tr:tm->when retrnsmt uid timeout inode ...
//
// The address is printed as 32-bit words in the byte order of the host.
func parseTCPRow(line []byte, v6 bool) (tcpRow, bool) {
	fields := bytes.Fields(line)
	if len(fields) < 10 {
		return tcpRow{}, false
	}
	number, ok := bytes.CutSuffix(fields[0], []byte(":"))
	if !ok {
		return tcpRow{}, false
	}
	if _, err := strconv.ParseUint(string(number), 10, 64); err != nil {
		return tcpRow{}, false
	}
	row := tcpRow{v6: v6}
	row.addr, row.port, ok = parseTCPAddress(fields[1], v6)
	if !ok {
		return tcpRow{}, false
	}
	// The remote address is not used, but must parse like the local one.
	if _, _, ok := parseTCPAddress(fields[2], v6); !ok {
		return tcpRow{}, false
	}
	state, err := strconv.ParseUint(string(fields[3]), 16, 8)
	if err != nil || len(fields[3]) != 2 {
		return tcpRow{}, false
	}
	uid, err := strconv.ParseUint(string(fields[7]), 10, 32)
	if err != nil {
		return tcpRow{}, false
	}
	inode, err := strconv.ParseUint(string(fields[9]), 10, 64)
	if err != nil {
		return tcpRow{}, false
	}
	row.state, row.uid, row.inode = int(state), int(uid), inode
	return row, true
}

// parseTCPAddress parses an address of a row, "<hex address>:<hex port>".
// The address is printed as 32-bit words in the byte order of the host.
func parseTCPAddress(field []byte, v6 bool) (addr [16]byte, port int, ok bool) {
	addrHex, portHex, found := bytes.Cut(field, []byte(":"))
	if !found || len(portHex) != 4 {
		return addr, 0, false
	}
	size := 4
	if v6 {
		size = 16
	}
	if len(addrHex) != 2*size {
		return addr, 0, false
	}
	raw := make([]byte, size)
	if _, err := hex.Decode(raw, addrHex); err != nil {
		return addr, 0, false
	}
	for i := 0; i < size; i += 4 {
		// The hex digits are the value of a native 32-bit word; writing that
		// value back in the native order gives the bytes of the address.
		binary.NativeEndian.PutUint32(addr[i:], binary.BigEndian.Uint32(raw[i:]))
	}
	p, err := strconv.ParseUint(string(portHex), 16, 16)
	if err != nil {
		return addr, 0, false
	}
	return addr, int(p), true
}

// findListener is the check at ready (and step (a) to (c) of the
// self-test): exactly one candidate row, on exactly 127.0.0.1 in tcp, whose
// socket belongs to the user of this process and whose inode is held by a
// process of the group pgid, and a trial bind that the system refuses. Last,
// the child has not been reaped (§3.2.2).
//
// The user of the socket must be that of this process because only sockets
// of the same user share a port by SO_REUSEPORT: the trial bind of this
// process cannot see SO_REUSEPORT on a socket of another user, while another
// process of that user could share the port. (Without privileges, the fds of
// another user cannot be read anyway; this matters when the check runs as
// root.) A socket of another user is unreadable.
func findListener(h ownerHooks, pgid, port int, alive func() bool) (listenerID, OwnerReason) {
	rows, ok := candidates(h, port)
	switch {
	case !ok:
		return listenerID{}, OwnerUnreadable
	case len(rows) == 0:
		return listenerID{}, OwnerNoListener
	case len(rows) > 1:
		return listenerID{}, OwnerOther
	case !rows[0].exactLoopback4():
		return listenerID{}, OwnerNoListener
	case rows[0].inode == 0:
		return listenerID{}, OwnerUnreadable
	}
	id := listenerID{inode: rows[0].inode}
	if reason := groupHolds(h, pgid, id.inode); reason != "" {
		return listenerID{}, reason
	}
	if rows[0].uid != os.Geteuid() {
		return listenerID{}, OwnerUnreadable
	}
	if reason := trialBindAfterRows(h, port, id); reason != "" {
		return listenerID{}, reason
	}
	if alive != nil && !alive() {
		return listenerID{}, OwnerNoListener
	}
	return id, ""
}

// recheckListener is the check before and after every dial: exactly one
// candidate row, with the inode found at ready, and a trial bind that the
// system refuses.
func recheckListener(h ownerHooks, port int, id listenerID) OwnerReason {
	if reason := rowsStill(h, port, id); reason != "" {
		return reason
	}
	return trialBindAfterRows(h, port, id)
}

// rowsStill reports whether the candidate rows are exactly one, with the
// inode of id.
func rowsStill(h ownerHooks, port int, id listenerID) OwnerReason {
	rows, ok := candidates(h, port)
	switch {
	case !ok:
		return OwnerUnreadable
	case len(rows) == 0:
		return OwnerNoListener
	case len(rows) > 1:
		return OwnerOther
	case rows[0].inode != id.inode:
		return OwnerChanged
	case rows[0].uid != os.Geteuid():
		return OwnerUnreadable
	}
	return ""
}

// trialBindAfterRows is the trial bind, made after the rows showed the
// listener id. A bind that works says SO_REUSEPORT only while that listener
// is still there: if it closed in between (and left connections in
// TIME_WAIT, which the trial bind may share the port with), the rows read
// again give the reason instead (§3.2.4).
func trialBindAfterRows(h ownerHooks, port int, id listenerID) OwnerReason {
	reason := trialBind(port)
	if reason != OwnerReusePort {
		return reason
	}
	if again := rowsStill(h, port, id); again != "" {
		return again
	}
	return OwnerReusePort
}

// groupHolds reports whether a process of the group pgid has a fd on the
// socket inode. A process counts only if its stat file, read again after its
// fds, shows the same group and the same start time: otherwise it may have
// exited in between and its pid gone to somebody else (§3.2.1). A process
// whose fds cannot be read does not count.
func groupHolds(h ownerHooks, pgid int, inode uint64) OwnerReason {
	entries, err := os.ReadDir(procRootDir)
	if err != nil {
		return OwnerUnreadable
	}
	want := "socket:[" + strconv.FormatUint(inode, 10) + "]"
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		dir := filepath.Join(procRootDir, entry.Name())
		group, start, reason, gone := readStat(h, dir)
		switch {
		case reason != "":
			return reason
		case gone || group != pgid:
			continue
		}
		if !holdsSocket(dir, want) {
			continue
		}
		groupAgain, startAgain, reason, gone := readStat(h, dir)
		switch {
		case gone:
			continue
		case reason != "":
			return reason
		case groupAgain == pgid && startAgain == start:
			return ""
		}
	}
	return OwnerNoListener
}

// readStat reads the group and the start time of a process from its stat
// file. gone: the process went away (the file is not there). A file that
// cannot be read for another reason, or does not parse, is unreadable.
func readStat(h ownerHooks, dir string) (group int, start uint64, reason OwnerReason, gone bool) {
	data, err := h.readFile(filepath.Join(dir, "stat"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return 0, 0, "", true
	}
	if err != nil {
		return 0, 0, OwnerUnreadable, false
	}
	group, start, ok := parseProcStatStart(data)
	if !ok {
		return 0, 0, OwnerUnreadable, false
	}
	return group, start, "", false
}

// parseProcStatStart reads the process group (field 5) and the start time
// (field 22, in clock ticks) from the contents of /proc/<pid>/stat. Like
// parseProcStat, it counts the fields from the last ")".
func parseProcStatStart(data []byte) (pgrp int, start uint64, ok bool) {
	_, pgrp, ok = parseProcStat(data)
	if !ok {
		return 0, 0, false
	}
	fields := bytes.Fields(data[bytes.LastIndexByte(data, ')')+1:])
	if len(fields) < 20 {
		return 0, 0, false
	}
	start, err := strconv.ParseUint(string(fields[19]), 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return pgrp, start, true
}

// holdsSocket reports whether one of the fds of the process in dir links to
// want ("socket:[<inode>]").
func holdsSocket(dir, want string) bool {
	fdDir := filepath.Join(dir, "fd")
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if link, err := os.Readlink(filepath.Join(fdDir, fd.Name())); err == nil && link == want {
			return true
		}
	}
	return false
}

// trialBind binds (and never listens) an AF_INET socket with SO_REUSEADDR
// and SO_REUSEPORT to 127.0.0.1:port and closes it. The system refuses the
// bind (EADDRINUSE) when the listener there does not have SO_REUSEPORT; a
// bind that works means that it has, or that nothing listens. It is done
// after the rows: only then does a bind that works say SO_REUSEPORT
// (§3.2.4).
//
// The socket has the options that another process of the same user would
// set to share the port. With SO_REUSEPORT alone, a connection that the
// child accepted before it turned SO_REUSEPORT on (it has the port too, and
// no SO_REUSEPORT) makes the trial bind fail, while a socket that also has
// SO_REUSEADDR can share the port (it does not conflict with a socket that
// does not listen).
func trialBind(port int) OwnerReason {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return OwnerUnreadable
	}
	defer func() { _ = syscall.Close(fd) }()
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		return OwnerUnreadable
	}
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, soReusePort, 1); err != nil {
		return OwnerUnreadable
	}
	err = syscall.Bind(fd, &syscall.SockaddrInet4{Port: port, Addr: loopback4})
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return ""
	case err == nil:
		return OwnerReusePort
	default:
		return OwnerUnreadable
	}
}

// listenReusePort listens on 127.0.0.1:0 with SO_REUSEPORT (for the
// self-test).
func listenReusePort() (net.Listener, error) {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var optErr error
		if err := raw.Control(func(fd uintptr) {
			optErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, soReusePort, 1)
		}); err != nil {
			return err
		}
		return optErr
	}}
	return config.Listen(context.Background(), "tcp4", selfTestLoopbackListen)
}
