// Declarations of the C runtime core (runtime/core/include/rt.h).
//
// Each function is body-less and bound to its C symbol with //go:linkname,
// so the compiler emits a plain external declaration with the C calling
// convention. Type mapping: int32_t is int32, intptr_t is int, uintptr_t is
// uintptr, any pointer is unsafe.Pointer. A C function pointer parameter is
// passed as unsafe.Pointer holding a code address (see funcPC).
//
// This file is compiled only by marmot. lib/hosttest does not include it.

package runtime

import "unsafe"

// rtMutex matches rt_mutex. The zero value is unlocked.
type rtMutex struct{ state uint32 }

// rtMemstats matches rt_memstats.
type rtMemstats struct {
	heapAlloc    uint64
	heapSys      uint64
	totalAlloc   uint64
	mallocs      uint64
	frees        uint64
	numGC        uint64
	pauseTotalNs uint64
	lastLive     uint64 // heap marked live by the last collection
	heapReleased uint64 // part of heapSys returned to the OS
	numForcedGC  uint64 // collections forced by runtime.GC or debug.FreeOSMemory
	heapGoal     uint64 // the heap size the next cycle aims at (max uint64 with GOGC=off)
	gcPercent    int64  // GOGC, -1 for off
	heapInuse    uint64 // bytes of spans that hold objects, free slots included
}

// Allocation kinds for rt_alloc.
const (
	rtAllocNoscan       = 0
	rtAllocConservative = 1
	rtAllocPrecise      = 2
)

const rtJmpbufWords = 32

// Process.

//go:linkname rt_exit rt_exit
func rt_exit(code int32)

//go:linkname rt_fatal rt_fatal
//go:noescape
func rt_fatal(msg unsafe.Pointer, n uintptr)

//go:linkname rt_argc rt_argc
func rt_argc() int32

//go:linkname rt_argv rt_argv
func rt_argv() unsafe.Pointer

//go:linkname rt_envp rt_envp
func rt_envp() unsafe.Pointer

// Memory.

// keeps: ptrmap, in the span of a large object.
//
//go:linkname rt_alloc rt_alloc
func rt_alloc(size uintptr, kind uint32, ptrmap unsafe.Pointer, elemsize uintptr) unsafe.Pointer

//go:linkname rt_gc_collect rt_gc_collect
func rt_gc_collect()

// keeps: fn, called at each collection.
//
//go:linkname rt_gc_set_poolcleanup rt_gc_set_poolcleanup
func rt_gc_set_poolcleanup(fn unsafe.Pointer)

//go:linkname rt_cgo_unwind_to rt_cgo_unwind_to
//go:noescape
func rt_cgo_unwind_to(target unsafe.Pointer)

//go:linkname rt_procpin rt_procpin
func rt_procpin() int32

//go:linkname rt_procunpin rt_procunpin
func rt_procunpin()

//go:linkname rt_gc_free_os_memory rt_gc_free_os_memory
func rt_gc_free_os_memory()

// keeps: start and end, as a root range.
//
//go:linkname rt_gc_add_roots rt_gc_add_roots
func rt_gc_add_roots(start, end unsafe.Pointer)

// keeps: obj and fn, in the finalizer table.
//
//go:linkname rt_gc_set_finalizer rt_gc_set_finalizer
func rt_gc_set_finalizer(obj unsafe.Pointer, fn unsafe.Pointer)

// keeps: obj and fn, in the finalizer table.
//
//go:linkname rt_gc_set_cleanup rt_gc_set_cleanup
func rt_gc_set_cleanup(obj unsafe.Pointer, fn unsafe.Pointer)

//go:linkname rt_gc_stats rt_gc_stats
//go:noescape
func rt_gc_stats(out *rtMemstats)

//go:linkname rt_gc_set_percent rt_gc_set_percent
func rt_gc_set_percent(percent int32) int32

//go:linkname rt_gc_set_memory_limit rt_gc_set_memory_limit
func rt_gc_set_memory_limit(limit int64) int64

// runtime/debug settings and fatal reports in the C core.

//go:linkname rt_set_max_threads rt_set_max_threads
func rt_set_max_threads(n int32) int32

//go:linkname rt_set_max_stack rt_set_max_stack
func rt_set_max_stack(n uintptr) uintptr

//go:linkname rt_set_traceback rt_set_traceback
func rt_set_traceback(level int32)

//go:linkname rt_traceback_level rt_traceback_level
func rt_traceback_level() int32

//go:linkname rt_set_crash_fd rt_set_crash_fd
func rt_set_crash_fd(fd uintptr) uintptr

//go:linkname rt_crash_begin rt_crash_begin
func rt_crash_begin()

//go:linkname rt_dump_others rt_dump_others
func rt_dump_others()

//go:linkname rt_maxprocs_config rt_maxprocs_config
func rt_maxprocs_config(container, update int32)

//go:linkname rt_set_default_gomaxprocs rt_set_default_gomaxprocs
func rt_set_default_gomaxprocs()

//go:linkname rt_dit_config rt_dit_config
func rt_dit_config(all int32)

//go:linkname rt_dit_set rt_dit_set
func rt_dit_set(on int32) int32

// Goroutines.

// keeps: fn and arg, for the new goroutine.
//
//go:linkname rt_go rt_go
func rt_go(fn unsafe.Pointer, arg unsafe.Pointer)

// rt_go with the go statement's pc in the creator (runtime.Stack's
// "created by").
//
// keeps: fn and arg, for the new goroutine.
//
//go:linkname rt_go_at rt_go_at
func rt_go_at(fn unsafe.Pointer, arg unsafe.Pointer, gopc uintptr)

// rt_gcreator returns the running goroutine's go statement pc (0: unknown)
// and stores the creating goroutine's id in parent, which it keeps nothing of.
//
//go:linkname rt_gcreator rt_gcreator
//go:noescape
func rt_gcreator(parent *int64) uintptr

//go:linkname rt_current rt_current
func rt_current() unsafe.Pointer

//go:linkname rt_gosched rt_gosched
func rt_gosched()

//go:linkname rt_yield rt_yield
func rt_yield()

//go:linkname rt_can_spin rt_can_spin
func rt_can_spin(iter int32) int32

//go:linkname rt_procyield rt_procyield
func rt_procyield(n int32)

// keeps: lock, until the unlock callback runs on g0.
//
//go:linkname rt_park rt_park
func rt_park(unlock unsafe.Pointer, lock unsafe.Pointer)

// keeps: g, on a run queue.
//
//go:linkname rt_ready rt_ready
func rt_ready(g unsafe.Pointer)

//go:linkname rt_goexit rt_goexit
func rt_goexit()

//go:linkname rt_gslot rt_gslot
func rt_gslot() *unsafe.Pointer

//go:linkname rt_getg_cached rt_getg_cached
func rt_getg_cached() unsafe.Pointer

//go:linkname rt_gc_sudogs rt_gc_sudogs
func rt_gc_sudogs(gcache, gwaiting, snext, swaitlink uintptr)

// keeps: g, in the result.
//
//go:linkname rt_gparam rt_gparam
func rt_gparam(g unsafe.Pointer) *unsafe.Pointer

//go:linkname rt_goid rt_goid
func rt_goid() int64

//go:linkname rt_numgoroutine rt_numgoroutine
func rt_numgoroutine() int

//go:linkname rt_gomaxprocs rt_gomaxprocs
func rt_gomaxprocs(n int32) int32

//go:linkname rt_numcpu rt_numcpu
func rt_numcpu() int32

// Locks.

//go:linkname rt_lock rt_lock
//go:noescape
func rt_lock(m *rtMutex)

//go:linkname rt_unlock rt_unlock
//go:noescape
func rt_unlock(m *rtMutex)

// Time.

//go:linkname rt_nanotime rt_nanotime
func rt_nanotime() int64

//go:linkname rt_walltime rt_walltime
//go:noescape
func rt_walltime(sec *int64, nsec *int32)

//go:linkname rt_sleep rt_sleep
func rt_sleep(ns int64)

// keeps: fn and arg, in the timer.
//
//go:linkname rt_timer_start rt_timer_start
func rt_timer_start(when int64, fn unsafe.Pointer, arg unsafe.Pointer) unsafe.Pointer

// keeps: h, fn and arg, in the timer.
//
//go:linkname rt_timer_reset rt_timer_reset
func rt_timer_reset(h unsafe.Pointer, when int64, fn unsafe.Pointer, arg unsafe.Pointer, seq uintptr) unsafe.Pointer

//go:linkname rt_timer_stop rt_timer_stop
//go:noescape
func rt_timer_stop(timer unsafe.Pointer) int32

// Raw I/O.

//go:linkname rt_write rt_write
//go:noescape
func rt_write(fd int32, buf unsafe.Pointer, n uintptr) int

//go:linkname rt_read rt_read
//go:noescape
func rt_read(fd int32, buf unsafe.Pointer, n uintptr) int

//go:linkname rt_open rt_open
//go:noescape
func rt_open(path unsafe.Pointer, flags int32, mode uint32) int

//go:linkname rt_close rt_close
func rt_close(fd int32) int

//go:linkname rt_syscall rt_syscall
func rt_syscall(num, a1, a2, a3, a4, a5, a6 uintptr) int

//go:linkname rt_rawsyscall rt_rawsyscall
func rt_rawsyscall(num, a1, a2, a3, a4, a5, a6 uintptr) int

//go:linkname rt_entersyscall rt_entersyscall
func rt_entersyscall()

//go:linkname rt_entersyscallblock rt_entersyscallblock
func rt_entersyscallblock()

//go:linkname rt_exitsyscall rt_exitsyscall
func rt_exitsyscall()

// Panic support.

// keeps: buf, until the matching rt_longjmp.
//
//go:linkname rt_setjmp rt_setjmp
func rt_setjmp(buf unsafe.Pointer) int32

// keeps: buf, in a static on wasm (arch_wasm32.c).
//
//go:linkname rt_longjmp rt_longjmp
func rt_longjmp(buf unsafe.Pointer, val int32)

// Faults.

// keeps: fn, in a global.
//
//go:linkname rt_set_sigpanic rt_set_sigpanic
func rt_set_sigpanic(fn unsafe.Pointer)

// keeps: fn, in a global.
//
//go:linkname rt_set_main_exit rt_set_main_exit
func rt_set_main_exit(fn unsafe.Pointer)

// Signals for os/signal.

//go:linkname rt_signal_enable rt_signal_enable
func rt_signal_enable(sig int32) int32

//go:linkname rt_signal_disable rt_signal_disable
func rt_signal_disable(sig int32) int32

//go:linkname rt_signal_ignore rt_signal_ignore
func rt_signal_ignore(sig int32) int32

//go:linkname rt_signal_ignored rt_signal_ignored
func rt_signal_ignored(sig int32) int32

//go:linkname rt_signal_recv rt_signal_recv
func rt_signal_recv() int32

// C library functions. LLVM knows these by name and expands small constant
// sized calls inline.

// rt_wbmove is memmove for memory that may hold pointers: it marks the
// cards of dst for the concurrent collector (runtime/core/include/rt.h).
//
//go:linkname rt_wbmove rt_wbmove
//go:noescape
func rt_wbmove(dst, src unsafe.Pointer, n uintptr)

//go:linkname rt_wb_kind_get rt_wb_kind_get
func rt_wb_kind_get() int32

//go:linkname libc_memmove memmove
//go:noescape
func libc_memmove(dst, src unsafe.Pointer, n uintptr) unsafe.Pointer

//go:linkname libc_memset memset
//go:noescape
func libc_memset(p unsafe.Pointer, c int32, n uintptr) unsafe.Pointer

//go:linkname libc_memcmp memcmp
//go:noescape
func libc_memcmp(a, b unsafe.Pointer, n uintptr) int32

// dlInfo is the C library's Dl_info.
type dlInfo struct {
	fname unsafe.Pointer // file of the image
	fbase uintptr
	sname unsafe.Pointer // nearest symbol, or nil
	saddr uintptr
}

// cSymbol names a code address outside the pc table that lies in a shared
// library (a C library function such as memmove) from the dynamic linker's
// symbol tables, or returns "". Addresses in the executable itself get no
// name: it exports only main, which dladdr would give for all of them.
func cSymbol(pc uintptr) string {
	var info dlInfo
	if libc_dladdr(pc, &info) == 0 || info.sname == nil || info.fbase == exeBase() {
		return ""
	}
	return cstring(info.sname)
}

var exeBaseCache uintptr

// exeBase is the load address of the executable.
func exeBase() uintptr {
	if exeBaseCache == 0 {
		f := cSymbol
		var info dlInfo
		if libc_dladdr(uintptr(funcPC(unsafe.Pointer(&f))), &info) != 0 {
			exeBaseCache = info.fbase
		}
	}
	return exeBaseCache
}

// funcPC returns the code address of the func value stored at fv: the first
// word of the closure object. Use it only on top-level functions whose
// signature is C compatible (pointer and integer parameters), so that a C
// caller can call the code address without the hidden closure parameter.
//
//	f := gostart
//	rt_go(funcPC(unsafe.Pointer(&f)), arg)
func funcPC(fv unsafe.Pointer) unsafe.Pointer {
	return **(**unsafe.Pointer)(fv)
}

// cfuncPC is the code address abi.FuncPCABI0 gives for a top-level
// function, as a pointer for the C core. It is the function itself, not the
// wrapper of its func value (which takes the hidden closure parameter): wasm
// checks the signature of an indirect call, so the C core must call a
// function with exactly the parameters it passes.
func cfuncPC(pc uintptr) unsafe.Pointer {
	return unsafe.Pointer(pc)
}

//go:linkname rt_pcln rt_pcln
//go:noescape
func rt_pcln(table *unsafe.Pointer, n *int, base *uintptr) int32
