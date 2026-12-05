// Trampolines into libproc of libSystem (see libproc_darwin.go), in the
// pattern of golang.org/x/sys/unix. The same text as libproc_darwin_amd64.s.

#include "textflag.h"

TEXT libc_proc_listpgrppids_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_proc_listpgrppids(SB)
GLOBL	·libcProcListpgrppidsTrampolineAddr(SB), RODATA, $8
DATA	·libcProcListpgrppidsTrampolineAddr(SB)/8, $libc_proc_listpgrppids_trampoline<>(SB)

TEXT libc_proc_pidinfo_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_proc_pidinfo(SB)
GLOBL	·libcProcPidinfoTrampolineAddr(SB), RODATA, $8
DATA	·libcProcPidinfoTrampolineAddr(SB)/8, $libc_proc_pidinfo_trampoline<>(SB)

TEXT libc_proc_pidfdinfo_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_proc_pidfdinfo(SB)
GLOBL	·libcProcPidfdinfoTrampolineAddr(SB), RODATA, $8
DATA	·libcProcPidfdinfoTrampolineAddr(SB)/8, $libc_proc_pidfdinfo_trampoline<>(SB)
