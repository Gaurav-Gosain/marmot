// System call glue for package syscall on linux. Compiled only by marmot.

package runtime

import "unsafe"

// entersyscall and exitsyscall are pulled by package syscall
// (runtime_entersyscall) around blocking system calls.
func entersyscall() { rt_entersyscall() }
func exitsyscall()  { rt_exitsyscall() }

// entersyscallblock starts a system call that is known to wait. Modules pull
// it by linkname (MyGo's poll of the GTK main loop).
func entersyscallblock() { rt_entersyscallblock() }

//go:linkname syscall_rawSyscallNoError syscall.rawSyscallNoError
func syscall_rawSyscallNoError(trap, a1, a2, a3 uintptr) (r1, r2 uintptr) {
	return uintptr(rt_rawsyscall(trap, a1, a2, a3, 0, 0, 0)), 0
}

const (
	_CLONE_VM    = 0x100
	_CLONE_PIDFD = 0x1000
	_CLONE_VFORK = 0x4000

	_ENOSYS = 38
)

//go:linkname rt_vfork rt_vfork
//go:noescape
func rt_vfork(num, a1, a2, a3 uintptr, pidfd *uintptr) int

// syscall_rawVforkSyscall runs clone/clone3 for os/exec. The child of a clone
// with CLONE_VM and CLONE_VFORK shares the parent's memory and stack until it
// runs its program. rt_vfork puts the parent's stack back after that. Where it
// cannot, and for a clone into a new user namespace, which gc makes without
// these flags, the child runs forkAndExecInChild1 (or the CLONE_PIDFD probe's
// exit) in its own copy of the memory. The clone is raw, as gc's: the child
// must not leave it through exitsyscall (rt_rawsyscall).
//
//go:linkname syscall_rawVforkSyscall syscall.rawVforkSyscall
func syscall_rawVforkSyscall(trap, a1, a2, a3 uintptr) (r1 uintptr, err uintptr) {
	r := -_ENOSYS
	if trap == _SYS_clone3 {
		args := (*[2]uint64)(unsafe.Pointer(a1)) // clone_args: flags, pidfd
		if args[0]&_CLONE_VM != 0 && args[0]&_CLONE_VFORK != 0 && ptrSize == 8 {
			var pidfd *uintptr
			if args[0]&_CLONE_PIDFD != 0 {
				pidfd = (*uintptr)(unsafe.Pointer(&args[1]))
			}
			r = rt_vfork(trap, a1, a2, a3, pidfd)
		}
		if r == -_ENOSYS {
			args[0] &^= _CLONE_VM | _CLONE_VFORK
		}
	} else {
		if a1&_CLONE_VM != 0 && a1&_CLONE_VFORK != 0 {
			var pidfd *uintptr
			at := a3
			if a1&_CLONE_PIDFD != 0 {
				pidfd = &at
			}
			r = rt_vfork(trap, a1, a2, a3, pidfd)
		}
		if r == -_ENOSYS {
			a1 &^= _CLONE_VM | _CLONE_VFORK
		}
	}
	if r == -_ENOSYS {
		r = rt_rawsyscall(trap, a1, a2, a3, 0, 0, 0)
	}
	if r < 0 && r > -4096 {
		return ^uintptr(0), uintptr(-r)
	}
	return uintptr(r), 0
}

// fcntl is pulled by internal/syscall/unix.
func fcntl(fd, cmd, arg int32) (ret int32, errno int32) {
	r := rt_syscall(_SYS_fcntl, uintptr(fd), uintptr(cmd), uintptr(arg), 0, 0, 0)
	if r < 0 && r > -4096 {
		return -1, int32(-r)
	}
	return int32(r), 0
}

// vgetrandom is pulled by internal/syscall/unix; marmot has no vDSO
// getrandom, so callers fall back to the getrandom system call.
func vgetrandom(p []byte, flags uint32) (ret int, supported bool) {
	return -1, false
}

//go:linkname rt_auxv rt_auxv
//go:noescape
func rt_auxv(n *int) unsafe.Pointer

// getAuxv is pulled by golang.org/x/sys/cpu (AT_HWCAP, AT_HWCAP2): the
// auxiliary vector the kernel passed, as (key, value) words.
func getAuxv() []uintptr {
	var n int
	p := rt_auxv(&n)
	if p == nil {
		return nil
	}
	return unsafe.Slice((*uintptr)(p), n)
}

// os probes pidfd support with a syscall that may raise SIGSYS under a
// seccomp filter, and ignores SIGSYS around the probe so that the default
// action (terminate) does not apply.

// kernelSigaction is struct sigaction as the rt_sigaction system call
// takes it (the same layout on amd64 and arm64).
type kernelSigaction struct {
	handler  uintptr
	flags    uint64
	restorer uintptr
	mask     uint64
}

const (
	_SIGSYS  = 31
	_SIG_IGN = 1
)

var sigsysSaved kernelSigaction

//go:linkname ignoreSIGSYS os.ignoreSIGSYS
func ignoreSIGSYS() {
	act := kernelSigaction{handler: _SIG_IGN}
	rt_syscall(_SYS_rt_sigaction, _SIGSYS, uintptr(unsafe.Pointer(&act)), uintptr(unsafe.Pointer(&sigsysSaved)), 8, 0, 0)
}

//go:linkname restoreSIGSYS os.restoreSIGSYS
func restoreSIGSYS() {
	rt_syscall(_SYS_rt_sigaction, _SIGSYS, uintptr(unsafe.Pointer(&sigsysSaved)), 0, 8, 0, 0)
}
