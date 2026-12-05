// Allocation and goroutine entry points, and the public runtime API that
// sits directly on the C core. Compiled only by marmot.

package runtime

import (
	"internal/abi"
	"internal/runtime/exithook"
	"unsafe"
)

// init runs before every other package init (the compiler calls it
// first).
func init() {
	initParkPCs()
	var gz g
	var sz sudog
	rt_gc_sudogs(unsafe.Offsetof(gz.sudogcache), unsafe.Offsetof(gz.waiting), unsafe.Offsetof(sz.next), unsafe.Offsetof(sz.waitlink))
	hashkey ^= uintptr(rt_nanotime()) * 0x9e3779b97f4a7c15
	rt_set_sigpanic(cfuncPC(abi.FuncPCABI0(sigpanic)))
	// Exit hooks (internal/runtime/exithook: the coverage counters of a
	// -cover build) run when main returns and in os.Exit, as in gc.
	exithook.Gosched = Gosched
	exithook.Goid = func() uint64 { return uint64(getg().goid) }
	exithook.Throw = throw
	rt_set_main_exit(cfuncPC(abi.FuncPCABI0(mainExit)))
	// GOMAXPROCS follows the cgroup CPU limit unless GODEBUG or the
	// program's go.mod (before go 1.25) turns it off, as in gc.
	var container, update int32
	if godebugValue("containermaxprocs") != "0" {
		container = 1
	}
	if godebugValue("updatemaxprocs") != "0" {
		update = 1
	}
	rt_maxprocs_config(container, update)
	var dit int32
	if godebugValue("dataindependenttiming") == "1" {
		dit = 1
	}
	rt_dit_config(dit)
}

// mainExit is called by the C core on the main goroutine after main.main
// returns, before the process exits with status 0.
func mainExit() { exithook.Run(0) }

// sigpanic is called by the C core on the faulting goroutine for a memory
// fault in Go code, as if the faulting instruction had called it.
func sigpanic(addr uintptr, kind int32) {
	if kind == 1 {
		panicmem()
	}
	if getg().paniconfault {
		panicmemAddr(addr)
	}
	printlock()
	printstring("unexpected fault address ")
	printhex(uint64(addr))
	printstring("\n")
	printunlock()
	throw("fault")
}

// newobject implements new(T) and heap allocation of escaping variables.
func newobject(t *_type) unsafe.Pointer {
	return mallocgc(t.size, t)
}

// newarray allocates n elements of type t.
func newarray(t *_type, n int) unsafe.Pointer {
	if n == 1 {
		return mallocgc(t.size, t)
	}
	mem, overflow := mulUintptr(t.size, uintptr(n))
	if overflow || mem > maxAlloc || n < 0 {
		panic(plainError("runtime: allocation size out of range"))
	}
	return mallocgc(mem, t)
}

// newproc implements `go f(args)`. The compiler wraps the call in a func()
// closure and passes it here. Not inlined: its return address is the go
// statement's pc, which runtime.Stack prints as "created by".
//
//go:noinline
func newproc(fn func()) {
	// wasm has no frame records (getcallerfp is 0 there): no creator.
	var gopc uintptr
	if fp := getcallerfp(); fp != 0 {
		gopc = *(*uintptr)(unsafe.Pointer(fp + unsafe.Sizeof(uintptr(0))))
	}
	if fn == nil {
		panic(errorString("invalid memory address or nil pointer dereference"))
	}
	if gp := getg(); gp.bubble != nil || gp.bubbleStart != nil {
		if gp.bubble != nil {
			newprocBubble(fn, gp.bubble, false)
			if exploreEnabled {
				exploreYield(gp)
			}
		} else {
			newprocBubble(fn, gp.bubbleStart, true)
		}
		return
	}
	if l := getg().labels; l != nil {
		// A new goroutine inherits its creator's pprof labels, as in gc.
		s := &labeledStart{fn: fn, labels: l}
		rt_go_at(lazyPC(&gostartLabeledPC, gostartLabeledCode), unsafe.Pointer(s), gopc)
		return
	}
	rt_go_at(gostartPC, *(*unsafe.Pointer)(unsafe.Pointer(&fn)), gopc)
}

type labeledStart struct {
	fn     func()
	labels unsafe.Pointer
}

var gostartLabeledPC unsafe.Pointer

func gostartLabeledCode() unsafe.Pointer { return cfuncPC(abi.FuncPCABI0(gostartLabeled)) }

// gostartLabeled is gostart for a goroutine whose creator had pprof labels.
func gostartLabeled(arg unsafe.Pointer) {
	s := (*labeledStart)(arg)
	gp := getg()
	resetGoroutineState(gp)
	gp.labels = s.labels
	s.fn()
}

// gostart is the C entry of a new goroutine. arg is the closure object of
// the func() passed to newproc.
func gostart(arg unsafe.Pointer) {
	resetGoroutineState(getg())
	var fn func()
	*(*unsafe.Pointer)(unsafe.Pointer(&fn)) = arg
	fn()
}

// Gosched yields the processor, allowing other goroutines to run.
func Gosched() {
	rt_gosched()
}

// GC runs a garbage collection.
func GC() {
	rt_gc_collect()
}

// NumGoroutine returns the number of goroutines that currently exist.
func NumGoroutine() int {
	return rt_numgoroutine() + int(atomicLoad32(&corosUnstarted))
}

// GOMAXPROCS sets the maximum number of CPUs that can be executing
// simultaneously and returns the previous setting. n < 1 does not change it.
func GOMAXPROCS(n int) int {
	return int(rt_gomaxprocs(int32(n)))
}

// SetDefaultGOMAXPROCS sets GOMAXPROCS to the runtime default: the CPU
// count, lowered to the cgroup CPU limit. It undoes a GOMAXPROCS variable or
// call, and the runtime again follows changes of the limit.
func SetDefaultGOMAXPROCS() { rt_set_default_gomaxprocs() }

// NumCPU returns the number of logical CPUs usable by the current process.
func NumCPU() int {
	return int(rt_numcpu())
}

// KeepAlive marks its argument as currently reachable.
//
//go:noinline
func KeepAlive(x any) {
	keepAliveSink = x
	keepAliveSink = nil
}

var keepAliveSink any

// nanotime1 and walltime give the time package its clocks.
func walltime() (sec int64, nsec int32) {
	rt_walltime(&sec, &nsec)
	return
}
