package upstream

// libproc of libSystem without cgo, in the trampoline pattern of
// golang.org/x/sys/unix (docs/dev/design/m2-owner-check/ §3.3.1): the
// trampolines are in libproc_darwin_arm64.s and libproc_darwin_amd64.s, and
// the call goes through syscall.syscall6, which may be linked to from
// outside (see the comment on it in syscall_darwin.go of the standard
// library). The names, flavors and structures are those of the public
// libproc.h and sys/proc_info.h.
//
// libproc reports a failure as 0 (or less) and sets no errno that
// syscall.syscall6 would read (it reads errno only for a result of -1), so a
// failure cannot be told apart from an empty answer: no permission, no such
// process and no such fd all look the same (§3.3.4). The callers treat every
// one of them as "not found" and refuse.

import (
	"runtime"
	"syscall"
	"unsafe"
)

// syscallSyscall6 takes the buffers as uintptr. go:uintptrescapes makes the
// compiler put every object whose address is converted to uintptr in a call
// to it on the heap (where nothing moves) and keep it alive until the call
// returns. Without it, such an object could be on the stack (the compiler
// only assumes the uintptr keeps it alive), and a stack that moved before
// the call would leave libproc with an old address.
//
//go:uintptrescapes
//go:linkname syscallSyscall6 syscall.syscall6
func syscallSyscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

var libcProcListpgrppidsTrampolineAddr uintptr

//go:cgo_import_dynamic libc_proc_listpgrppids proc_listpgrppids "/usr/lib/libSystem.B.dylib"

var libcProcPidinfoTrampolineAddr uintptr

//go:cgo_import_dynamic libc_proc_pidinfo proc_pidinfo "/usr/lib/libSystem.B.dylib"

var libcProcPidfdinfoTrampolineAddr uintptr

//go:cgo_import_dynamic libc_proc_pidfdinfo proc_pidfdinfo "/usr/lib/libSystem.B.dylib"

// bufferPointer returns the address of the first byte of buf, or nil.
func bufferPointer(buf []byte) unsafe.Pointer {
	if len(buf) == 0 {
		return nil
	}
	return unsafe.Pointer(&buf[0])
}

// procListpgrppids is proc_listpgrppids(pgid, buf, len(buf)): the number of
// pids of the group written to buf (cut to what fits), or 0 or less.
func procListpgrppids(pgid int, buf []byte) int {
	r, _, _ := syscallSyscall6(libcProcListpgrppidsTrampolineAddr,
		uintptr(pgid), uintptr(bufferPointer(buf)), uintptr(len(buf)), 0, 0, 0)
	runtime.KeepAlive(buf)
	return int(int32(r))
}

// procPidinfo is proc_pidinfo(pid, flavor, arg, buf, len(buf)): the number of
// bytes written to buf, or 0 or less.
func procPidinfo(pid, flavor int, arg uint64, buf []byte) int {
	r, _, _ := syscallSyscall6(libcProcPidinfoTrampolineAddr,
		uintptr(pid), uintptr(flavor), uintptr(arg), uintptr(bufferPointer(buf)), uintptr(len(buf)), 0)
	runtime.KeepAlive(buf)
	return int(int32(r))
}

// procPidfdinfo is proc_pidfdinfo(pid, fd, flavor, buf, len(buf)): the number
// of bytes written to buf, or 0 or less.
func procPidfdinfo(pid, fd, flavor int, buf []byte) int {
	r, _, _ := syscallSyscall6(libcProcPidfdinfoTrampolineAddr,
		uintptr(pid), uintptr(fd), uintptr(flavor), uintptr(bufferPointer(buf)), uintptr(len(buf)), 0)
	runtime.KeepAlive(buf)
	return int(int32(r))
}
