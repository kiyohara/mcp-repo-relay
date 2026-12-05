package upstream

import (
	"os"
	"sync"
	"syscall"
	"testing"
)

// Tests of the owner check that only macOS has (docs/design/m2-owner-check.md
// §8.2): the buffers of libproc, the offsets of the structs, and the start
// time in struct proc_bsdinfo.

// getsid returns the session id of this process.
func getsid() (int, error) { return syscall.Getsid(0) }

// TestOwnerBuffers: libproc cuts a list to the buffer without saying so. With
// a first buffer of 64 bytes, the check grows it until the list fits and
// finds the listener among 300 others; with a limit that the list does not
// fit into, it fails as unreadable.
func TestOwnerBuffers(t *testing.T) {
	t.Parallel()
	for range 300 {
		mustListen(t, modeLoopback4, 0, false)
	}
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)

	small := defaultOwnerHooks()
	small.initialBuffer = 64
	id, reason := findListener(small, ownGroup(), port, nil)
	requireReason(t, "find with a first buffer of 64 bytes", reason, "")
	requireReason(t, "recheck", recheckListener(small, port, id), "")

	limited := small
	limited.bufferLimit = 128
	_, reason = findListener(limited, ownGroup(), port, nil)
	requireReason(t, "find with a limit of 128 bytes", reason, OwnerUnreadable)
}

// TestOwnerOffsetsBroken: with an offset of the structs that is wrong (the
// layout changed in another version of macOS), the self-test fails instead
// of the check taking the wrong reading for "somebody else holds the port".
func TestOwnerOffsetsBroken(t *testing.T) {
	t.Parallel()
	if err := checkOwnerSupport(defaultOwnerHooks()); err != nil {
		t.Fatalf("self-test with the right offsets: %v", err)
	}
	for name, breakIt := range map[string]func(h *ownerHooks){
		"soi_so":           func(h *ownerHooks) { h.sock.so = 0x10000 },
		"soi_family":       func(h *ownerHooks) { h.sock.family += 4 },
		"soi_options":      func(h *ownerHooks) { h.sock.options += 2 },
		"soi_kind":         func(h *ownerHooks) { h.sock.kind += 4 },
		"insi_lport":       func(h *ownerHooks) { h.sock.lport += 2 },
		"insi_vflag":       func(h *ownerHooks) { h.sock.vflag++ },
		"insi_laddr":       func(h *ownerHooks) { h.sock.laddr4 += 4 },
		"tcpsi_state":      func(h *ownerHooks) { h.sock.tcpState += 4 },
		"pbi_pgid":         func(h *ownerHooks) { h.bsd.pgid += 4 },
		"pbi_start_tvsec":  func(h *ownerHooks) { h.bsd.startSec = 0x1000 },
		"pbi_start_tvusec": func(h *ownerHooks) { h.bsd.startUsec = -1 },
	} {
		h := defaultOwnerHooks()
		breakIt(&h)
		if err := checkOwnerSupport(h); err == nil {
			t.Errorf("self-test with a broken offset of %s passed", name)
		}
	}
}

// TestOwnerPidReuse: a process whose struct proc_bsdinfo, read again after
// its fds, shows another start time or another group does not count (its
// pid may belong to somebody else by then), and the check fails. A child
// that has been reaped fails it too.
func TestOwnerPidReuse(t *testing.T) {
	t.Parallel()
	child := mustListen(t, modeLoopback4, 0, false)
	port := listenerPort(child)
	self := os.Getpid()
	def := defaultOwnerHooks()

	for name, change := range map[string]func(buf []byte){
		"another start time": func(buf []byte) { buf[def.bsd.startUsec]++ },
		"another group":      func(buf []byte) { buf[def.bsd.pgid]++ },
	} {
		var mu sync.Mutex
		reads := 0
		h := def
		h.bsdInfo = func(pid int, buf []byte) int {
			n := def.bsdInfo(pid, buf)
			if pid != self || n != bsdInfoSize {
				return n
			}
			mu.Lock()
			reads++
			count := reads
			mu.Unlock()
			if count >= 2 {
				change(buf)
			}
			return n
		}
		_, reason := findListener(h, ownGroup(), port, nil)
		requireReason(t, name+" on the second read", reason, OwnerNoListener)
		if reads < 2 {
			t.Fatalf("%s: struct proc_bsdinfo of the process was read %d times, want 2", name, reads)
		}

		// The recheck reads it again too.
		id, reason := findListener(def, ownGroup(), port, nil)
		requireReason(t, "find", reason, "")
		mu.Lock()
		reads = 1
		mu.Unlock()
		requireReason(t, name+" in the recheck", recheckListener(h, port, id), OwnerChanged)
	}

	_, reason := findListener(def, ownGroup(), port, func() bool { return false })
	requireReason(t, "a reaped child", reason, OwnerNoListener)
}
