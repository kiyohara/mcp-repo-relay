package upstream

import (
	"context"
	"encoding/binary"
	"net"
	"syscall"
	"time"
)

// The owner check on macOS (docs/dev/design/m2-owner-check/ §3.3), with
// libproc (libproc_darwin.go): the pids of the group (proc_listpgrppids),
// their fds (PROC_PIDLISTFDS), the socket behind a fd (PROC_PIDFDSOCKETINFO,
// struct socket_fdinfo) and the group and start time of a process
// (PROC_PIDTBSDINFO, struct proc_bsdinfo). struct socket_fdinfo shows the
// socket options, so no trial bind is needed (and one would make
// connections to the child time out while it lasts).

// ownerCheckSupported: the owner check works on this system.
const ownerCheckSupported = true

// soReusePort is SO_REUSEPORT on macOS.
const soReusePort = 0x200

const (
	procPIDListFDs       = 1 // proc_pidinfo flavor: struct proc_fdinfo[]
	procPIDTBSDInfo      = 3 // proc_pidinfo flavor: struct proc_bsdinfo
	procPIDFDSocketInfo  = 3 // proc_pidfdinfo flavor: struct socket_fdinfo
	proxFDTypeSocket     = 2 // proc_fdinfo.proc_fdtype of a socket
	procFDInfoSize       = 8 // struct proc_fdinfo: int32 fd, uint32 type
	socketFDInfoSize     = 792
	bsdInfoSize          = 136
	sockInfoKindTCP      = 2   // SOCKINFO_TCP
	inVFlagIPv4          = 0x1 // INI_IPV4
	tcpStateListen       = 1   // TSI_S_LISTEN
	soAcceptConn         = 0x2 // SO_ACCEPTCONN
	ownerBufferInitial   = 4 << 10
	ownerBufferLimit     = 1 << 20
	pidSize              = 4
	sockInfoAddrIPv4Size = 4
)

// sockOffsets are the offsets of the fields of struct socket_fdinfo that the
// check reads (arm64 and amd64 alike; macOS 27.2.1). The self-test checks
// them on every start of the hub.
type sockOffsets struct {
	so       int // uint64 soi_so: the kernel address of the socket, its identity
	family   int // int32 soi_family
	options  int // int16 soi_options
	kind     int // int32 soi_kind
	lport    int // int32 insi_lport, network order in the low 16 bits
	vflag    int // uint8 insi_vflag
	laddr4   int // in_addr of insi_laddr
	tcpState int // int32 tcpsi_state
}

// bsdOffsets are the offsets of the fields of struct proc_bsdinfo that the
// check reads.
type bsdOffsets struct {
	pgid      int // uint32 pbi_pgid
	startSec  int // uint64 pbi_start_tvsec
	startUsec int // uint64 pbi_start_tvusec
}

var (
	defaultSockOffsets = sockOffsets{so: 0xa0, family: 0xb8, options: 0xbc, kind: 0x100, lport: 0x10c, vflag: 0x120, laddr4: 0x144, tcpState: 0x158}
	defaultBSDOffsets  = bsdOffsets{pgid: 0x64, startSec: 0x78, startUsec: 0x80}
)

// ownerHooks are the points where the tests replace the system.
type ownerHooks struct {
	sock sockOffsets
	bsd  bsdOffsets
	// initialBuffer is the first size of the buffers of the lists (pids of
	// the group, fds of a process); they double up to bufferLimit.
	initialBuffer int
	bufferLimit   int
	// bsdInfo is proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, buf).
	bsdInfo func(pid int, buf []byte) int
}

func defaultOwnerHooks() ownerHooks {
	return ownerHooks{
		sock:          defaultSockOffsets,
		bsd:           defaultBSDOffsets,
		initialBuffer: ownerBufferInitial,
		bufferLimit:   ownerBufferLimit,
		bsdInfo: func(pid int, buf []byte) int {
			return procPidinfo(pid, procPIDTBSDInfo, 0, buf)
		},
	}
}

// procStamp is what tells a process apart from a later one with the same
// pid: its group and its start time.
type procStamp struct {
	pgid                int
	startSec, startUsec uint64
}

// before reports whether the process of s started before that of o.
func (s procStamp) before(o procStamp) bool {
	if s.startSec != o.startSec {
		return s.startSec < o.startSec
	}
	return s.startUsec < o.startUsec
}

// listenerID is the listener that was found: the fd of a process, the
// socket behind it, and the process.
type listenerID struct {
	pid, fd int
	so      uint64
	stamp   procStamp
}

// startTimeFloor is 2020-01-01 UTC: no process started before it.
const startTimeFloor = 1577836800

// listenerIDsUsable is the part of the self-test that reads what the check
// remembers of two live listeners of this process: an offset that is wrong
// but still inside the struct would read a field that is the same for every
// listener (the recheck would then compare a value with itself), or one
// that is not a start time. soi_so must be set and differ, and the start
// times must be times of the past.
func listenerIDsUsable(a, b listenerID) bool {
	return a.so != 0 && b.so != 0 && a.so != b.so && plausibleStart(a.stamp) && plausibleStart(b.stamp)
}

func plausibleStart(s procStamp) bool {
	now := uint64(time.Now().Unix())
	return s.startSec >= startTimeFloor && s.startSec <= now+1 && s.startUsec < 1_000_000
}

// sockFacts are what the check reads from struct socket_fdinfo.
type sockFacts struct {
	so          uint64
	tcpListen   bool
	inet4       bool
	port        int
	laddr       [4]byte
	reusePort   bool
	acceptConns bool
}

// target reports whether the socket listens on exactly 127.0.0.1:port over
// TCP and AF_INET.
func (f sockFacts) target(port int) bool {
	return f.tcpListen && f.acceptConns && f.inet4 && f.port == port && f.laddr == loopback4
}

var loopback4 = [4]byte{127, 0, 0, 1}

// readSock reads the socket behind fd of pid. ok is false when libproc did
// not answer with a whole struct socket_fdinfo (the fd is gone, is not a
// socket, the process is not readable, or the struct changed).
func readSock(h ownerHooks, pid, fd int) (sockFacts, bool) {
	buf := make([]byte, socketFDInfoSize)
	if procPidfdinfo(pid, fd, procPIDFDSocketInfo, buf) != socketFDInfoSize {
		return sockFacts{}, false
	}
	o := h.sock
	so, ok1 := le64(buf, o.so)
	family, ok2 := le32(buf, o.family)
	options, ok3 := le16(buf, o.options)
	kind, ok4 := le32(buf, o.kind)
	lport, ok5 := be16(buf, o.lport)
	vflag, ok6 := byteAt(buf, o.vflag)
	laddr, ok7 := bytes4(buf, o.laddr4)
	state, ok8 := le32(buf, o.tcpState)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 {
		return sockFacts{}, false
	}
	return sockFacts{
		so:          so,
		tcpListen:   kind == sockInfoKindTCP && state == tcpStateListen,
		inet4:       family == syscall.AF_INET && vflag&inVFlagIPv4 != 0,
		port:        int(lport),
		laddr:       laddr,
		reusePort:   options&soReusePort != 0,
		acceptConns: options&soAcceptConn != 0,
	}, true
}

// readStamp reads the group and the start time of pid.
func readStamp(h ownerHooks, pid int) (procStamp, bool) {
	buf := make([]byte, bsdInfoSize)
	if h.bsdInfo(pid, buf) != bsdInfoSize {
		return procStamp{}, false
	}
	pgid, ok1 := le32(buf, h.bsd.pgid)
	sec, ok2 := le64(buf, h.bsd.startSec)
	usec, ok3 := le64(buf, h.bsd.startUsec)
	if !ok1 || !ok2 || !ok3 {
		return procStamp{}, false
	}
	return procStamp{pgid: int(pgid), startSec: sec, startUsec: usec}, true
}

// readList calls list with a buffer that doubles until the answer fits with
// room for one more element (libproc cuts a list to the buffer without
// saying so, §3.3.3). It returns the bytes of the answer; ok is false when
// the list does not fit into limit. An answer of 0 or less is an empty list
// (libproc does not tell a failure apart).
func readList(initial, limit, elem int, list func(buf []byte) (bytes int)) (data []byte, ok bool) {
	size := max(initial, elem)
	for {
		buf := make([]byte, size)
		n := list(buf)
		if n <= 0 {
			return nil, true
		}
		if n <= size-elem {
			return buf[:n], true
		}
		if size >= limit {
			return nil, false
		}
		size = min(size*2, limit)
	}
}

// groupPids returns the pids of the group pgid.
func groupPids(h ownerHooks, pgid int) ([]int, bool) {
	data, ok := readList(h.initialBuffer, h.bufferLimit, pidSize, func(buf []byte) int {
		return procListpgrppids(pgid, buf) * pidSize
	})
	if !ok {
		return nil, false
	}
	pids := make([]int, 0, len(data)/pidSize)
	for i := 0; i+pidSize <= len(data); i += pidSize {
		if pid := int(int32(binary.LittleEndian.Uint32(data[i:]))); pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids, true
}

// socketFDs returns the fds of pid that are sockets.
func socketFDs(h ownerHooks, pid int) ([]int, bool) {
	data, ok := readList(h.initialBuffer, h.bufferLimit, procFDInfoSize, func(buf []byte) int {
		return procPidinfo(pid, procPIDListFDs, 0, buf)
	})
	if !ok {
		return nil, false
	}
	var fds []int
	for i := 0; i+procFDInfoSize <= len(data); i += procFDInfoSize {
		if binary.LittleEndian.Uint32(data[i+4:]) == proxFDTypeSocket {
			fds = append(fds, int(int32(binary.LittleEndian.Uint32(data[i:]))))
		}
	}
	return fds, true
}

// findListener is the check at ready (and step (a) to (c) of the
// self-test): a socket of a process of the group pgid that listens on
// exactly 127.0.0.1:port over TCP and AF_INET, without SO_REUSEPORT. A
// process counts only if its group and start time are the same before and
// after its fds are read (§3.3.5).
func findListener(h ownerHooks, pgid, port int, alive func() bool) (listenerID, OwnerReason) {
	pids, ok := groupPids(h, pgid)
	if !ok {
		return listenerID{}, OwnerUnreadable
	}
	// More than one process may hold the listener: a process that was just
	// forked holds a copy of every fd of its parent until it calls exec (or
	// setsid), and is gone soon after. The one that started first is
	// remembered: the recheck reads that process again, and a copy that goes
	// away would make it fail with changed.
	found, reason := listenerID{}, OwnerNoListener
	for _, pid := range pids {
		id, r := findInProcess(h, pgid, pid, port)
		switch {
		case r == OwnerNoListener:
			continue
		case r != "":
			return listenerID{}, r
		case reason != "" || id.stamp.before(found.stamp):
			found, reason = id, ""
		}
	}
	if reason != "" {
		return listenerID{}, reason
	}
	if alive != nil && !alive() {
		return listenerID{}, OwnerNoListener
	}
	return found, ""
}

// findInProcess looks for the listener among the fds of one process of the
// group.
func findInProcess(h ownerHooks, pgid, pid, port int) (listenerID, OwnerReason) {
	before, ok := readStamp(h, pid)
	if !ok || before.pgid != pgid {
		return listenerID{}, OwnerNoListener // gone, or left the group
	}
	fds, ok := socketFDs(h, pid)
	if !ok {
		return listenerID{}, OwnerUnreadable
	}
	for _, fd := range fds {
		facts, ok := readSock(h, pid, fd)
		if !ok || !facts.target(port) {
			continue
		}
		after, ok := readStamp(h, pid)
		if !ok || after != before {
			return listenerID{}, OwnerNoListener // the pid may be somebody else's now
		}
		if facts.reusePort {
			return listenerID{}, OwnerReusePort
		}
		return listenerID{pid: pid, fd: fd, so: facts.so, stamp: before}, ""
	}
	return listenerID{}, OwnerNoListener
}

// recheckListener is the check before and after every dial: the fd found at
// ready still holds the same socket, which still listens on exactly
// 127.0.0.1:port without SO_REUSEPORT, and the process is still the same.
func recheckListener(h ownerHooks, port int, id listenerID) OwnerReason {
	facts, ok := readSock(h, id.pid, id.fd)
	switch {
	case !ok, facts.so != id.so, !facts.target(port):
		return OwnerChanged
	case facts.reusePort:
		return OwnerReusePort
	}
	if stamp, ok := readStamp(h, id.pid); !ok || stamp != id.stamp {
		return OwnerChanged
	}
	return ""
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

func le16(b []byte, off int) (uint16, bool) {
	if off < 0 || off+2 > len(b) {
		return 0, false
	}
	return binary.LittleEndian.Uint16(b[off:]), true
}

func le32(b []byte, off int) (uint32, bool) {
	if off < 0 || off+4 > len(b) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b[off:]), true
}

func le64(b []byte, off int) (uint64, bool) {
	if off < 0 || off+8 > len(b) {
		return 0, false
	}
	return binary.LittleEndian.Uint64(b[off:]), true
}

func be16(b []byte, off int) (uint16, bool) {
	if off < 0 || off+2 > len(b) {
		return 0, false
	}
	return binary.BigEndian.Uint16(b[off:]), true
}

func byteAt(b []byte, off int) (byte, bool) {
	if off < 0 || off >= len(b) {
		return 0, false
	}
	return b[off], true
}

func bytes4(b []byte, off int) ([4]byte, bool) {
	if off < 0 || off+sockInfoAddrIPv4Size > len(b) {
		return [4]byte{}, false
	}
	return [4]byte(b[off : off+sockInfoAddrIPv4Size]), true
}
