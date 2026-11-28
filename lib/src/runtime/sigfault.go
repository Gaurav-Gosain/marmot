//go:build marmot_sigline

package runtime

import (
	"internal/goarch"
	"unsafe"
)

// MARMOT_SIGLINE=1 builds (the driver adds the marmot_sigline tag): the
// fault behind a panic, for gc's "[signal ...]" line under the panic message
// (fatalpanic). sigpanic records a real fault (recordSig), nilFault the fault
// that gc takes where marmot checks for nil explicitly. The record is cleared
// when a recovery leaves no panic running, as in gc. sigline_off.go has the
// empty versions.

// sigInfo is the fault of the running panic: sig is 0 when it did not come
// from a fault; code is si_code, addr the fault address.
type sigInfo struct {
	sig        uint32
	code, addr uintptr
	pc         uintptr
}

const (
	_SIGSEGV     = 11
	_SEGV_MAPERR = 1
)

// sigbus is SIGBUS on this OS.
func sigbus() uint32 {
	if GOOS == "darwin" || GOOS == "ios" {
		return 10
	}
	return 7
}

// nilFault records, for an explicit nil check that failed, the load from
// address 0 that gc takes there. fp is the frame of panicmem or panicnil;
// its frame record holds the return address into the failed check.
func nilFault(fp uintptr) {
	gp := getg()
	gp.sigf.sig = _SIGSEGV
	gp.sigf.code = _SEGV_MAPERR
	gp.sigf.addr = 0
	gp.sigf.pc = 0
	if fp != 0 {
		gp.sigf.pc = *(*uintptr)(unsafe.Pointer(fp + goarch.PtrSize))
	}
}

// printsig prints gc's "[signal ...]" line for the fault recorded on gp.
func printsig(gp *g) {
	if gp.sigf.sig == 0 {
		return
	}
	switch gp.sigf.sig {
	case _SIGSEGV:
		printstring("[signal SIGSEGV: segmentation violation")
	case sigbus():
		printstring("[signal SIGBUS: bus error")
	default:
		printstring("[signal ")
		printhex(uint64(gp.sigf.sig))
	}
	printstring(" code=")
	printhex(uint64(gp.sigf.code))
	printstring(" addr=")
	printhex(uint64(gp.sigf.addr))
	printstring(" pc=")
	printhex(uint64(gp.sigf.pc))
	printstring("]\n")
}

// recordSig records a real fault for the panic that sigpanic starts.
func recordSig(sig, code int32, addr, pc uintptr) {
	gp := getg()
	gp.sigf = sigInfo{sig: uint32(sig), code: uintptr(code), addr: addr, pc: pc}
}

// clearSig drops the record once no panic runs on gp.
func clearSig(gp *g) { gp.sigf.sig = 0 }
