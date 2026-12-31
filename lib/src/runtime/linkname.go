// Functions that stock standard library packages declare without a body
// and expect the runtime to provide (//go:linkname push from here).
// Compiled only by marmot.

package runtime

import (
	"internal/abi"
	"internal/runtime/exithook"
	"unsafe"
)

// sync and internal/sync.

//go:linkname sync_runtime_Semacquire sync.runtime_Semacquire
func sync_runtime_Semacquire(addr *uint32) {
	semacquire1(addr, false, semaBlockProfile, waitReasonSemacquire)
}

//go:linkname sync_runtime_SemacquireWaitGroup sync.runtime_SemacquireWaitGroup
func sync_runtime_SemacquireWaitGroup(addr *uint32, synctestDurable bool) {
	gp := getg()
	gp.parkDurable = synctestDurable
	semacquire1(addr, false, semaBlockProfile, waitReasonSyncWaitGroupWait)
	gp.parkDurable = false
}

//go:linkname sync_runtime_SemacquireRWMutexR sync.runtime_SemacquireRWMutexR
func sync_runtime_SemacquireRWMutexR(addr *uint32, lifo bool, skipframes int) {
	semacquire1(addr, lifo, semaBlockProfile|semaMutexProfile, waitReasonSyncRWMutexRLock)
}

//go:linkname sync_runtime_SemacquireRWMutex sync.runtime_SemacquireRWMutex
func sync_runtime_SemacquireRWMutex(addr *uint32, lifo bool, skipframes int) {
	semacquire1(addr, lifo, semaBlockProfile|semaMutexProfile, waitReasonSyncRWMutexLock)
}

//go:linkname sync_runtime_Semrelease sync.runtime_Semrelease
func sync_runtime_Semrelease(addr *uint32, handoff bool, skipframes int) {
	if semrelease1(addr) && handoff {
		// Let the woken waiter run now (sync.Mutex starvation mode).
		rt_yield()
	}
}

//go:linkname internal_sync_runtime_SemacquireMutex internal/sync.runtime_SemacquireMutex
func internal_sync_runtime_SemacquireMutex(addr *uint32, lifo bool, skipframes int) {
	semacquire1(addr, lifo, semaBlockProfile|semaMutexProfile, waitReasonSyncMutexLock)
}

//go:linkname internal_sync_runtime_Semrelease internal/sync.runtime_Semrelease
func internal_sync_runtime_Semrelease(addr *uint32, handoff bool, skipframes int) {
	if semrelease1(addr) && handoff {
		rt_yield()
	}
}

// sync.Mutex spins briefly before parking when the C core says spinning
// can pay off (several threads, others running), as gc does.
//
//go:linkname internal_sync_runtime_canSpin internal/sync.runtime_canSpin
func internal_sync_runtime_canSpin(i int) bool { return rt_can_spin(int32(i)) != 0 }

//go:linkname internal_sync_runtime_doSpin internal/sync.runtime_doSpin
func internal_sync_runtime_doSpin() { rt_procyield(30) }

//go:linkname internal_sync_runtime_nanotime internal/sync.runtime_nanotime
func internal_sync_runtime_nanotime() int64 { return rt_nanotime() }

//go:linkname internal_sync_runtime_rand internal/sync.runtime_rand
func internal_sync_runtime_rand() uint64 { return cheaprand64() }

//go:linkname internal_sync_throw internal/sync.throw
func internal_sync_throw(s string) { throw(s) }

//go:linkname internal_sync_fatal internal/sync.fatal
func internal_sync_fatal(s string) { throw(s) }

//go:linkname sync_throw sync.throw
func sync_throw(s string) { throw(s) }

//go:linkname sync_fatal sync.fatal
func sync_fatal(s string) { throw(s) }

//go:linkname sync_runtime_notifyListAdd sync.runtime_notifyListAdd
func sync_runtime_notifyListAdd(l *notifyList) uint32 { return notifyListAdd(l) }

//go:linkname sync_runtime_notifyListWait sync.runtime_notifyListWait
func sync_runtime_notifyListWait(l *notifyList, t uint32) { notifyListWait(l, t) }

//go:linkname sync_runtime_notifyListNotifyAll sync.runtime_notifyListNotifyAll
func sync_runtime_notifyListNotifyAll(l *notifyList) { notifyListNotifyAll(l) }

//go:linkname sync_runtime_notifyListNotifyOne sync.runtime_notifyListNotifyOne
func sync_runtime_notifyListNotifyOne(l *notifyList) { notifyListNotifyOne(l) }

//go:linkname sync_runtime_notifyListCheck sync.runtime_notifyListCheck
func sync_runtime_notifyListCheck(size uintptr) { notifyListCheck(size) }

//go:linkname sync_runtime_randn sync.runtime_randn
func sync_runtime_randn(n uint32) uint32 { return cheaprandn(n) }

var poolCleanup func()

//go:linkname sync_runtime_registerPoolCleanup sync.runtime_registerPoolCleanup
func sync_runtime_registerPoolCleanup(cleanup func()) {
	poolCleanup = cleanup
	rt_gc_set_poolcleanup(cfuncPC(abi.FuncPCABI0(clearpool)))
}

// clearpool empties every sync.Pool, as gc's clearpool: the C core calls it
// at the start of each collection with the world stopped, before marking.
// Objects in a pool survive one collection in its victim cache and go at
// the next.
func clearpool() {
	if poolCleanup != nil {
		poolCleanup()
	}
}

// procPin pins the goroutine to its M and P for sync.Pool and atomic.Value,
// as gc's procPin (m.locks++): no preemption, no yield, no stop of the world
// and no collection start until procUnpin. Pins nest (TestPool pins, then
// Pool.Put pins again), and the result is the P's id. A global lock here
// deadlocked a nested pin; the goroutine looked running and used no CPU.
func procPin() int { return int(rt_procpin()) }

func procUnpin() { rt_procunpin() }

//go:linkname sync_runtime_procPin sync.runtime_procPin
func sync_runtime_procPin() int { return procPin() }

//go:linkname sync_runtime_procUnpin sync.runtime_procUnpin
func sync_runtime_procUnpin() { procUnpin() }

//go:linkname sync_atomic_runtime_procPin sync/atomic.runtime_procPin
func sync_atomic_runtime_procPin() int { return procPin() }

//go:linkname sync_atomic_runtime_procUnpin sync/atomic.runtime_procUnpin
func sync_atomic_runtime_procUnpin() { procUnpin() }

// internal/poll semaphores and clock. The poller hooks are in netpoll.go.

//go:linkname poll_runtime_Semacquire internal/poll.runtime_Semacquire
func poll_runtime_Semacquire(addr *uint32) { semacquire1(addr, false, 0, waitReasonSemacquire) }

//go:linkname poll_runtime_Semrelease internal/poll.runtime_Semrelease
func poll_runtime_Semrelease(addr *uint32) { semrelease1(addr) }

//go:linkname poll_runtimeNano internal/poll.runtimeNano
func poll_runtimeNano() int64 { return rt_nanotime() }

// os.

//go:linkname os_runtime_args os.runtime_args
func os_runtime_args() []string { return append([]string{}, goargs()...) }

//go:linkname os_runtime_beforeExit os.runtime_beforeExit
func os_runtime_beforeExit(exitCode int) { exithook.Run(exitCode) }

// os calls sigpipe when a write to standard output or error fails with
// EPIPE: like the gc runtime, die from SIGPIPE unless the program asked for
// it through os/signal or ignores it.
//
//go:linkname os_sigpipe os.sigpipe
func os_sigpipe() { rt_sigpipe() }

//go:linkname rt_sigpipe rt_sigpipe
func rt_sigpipe()

//go:linkname os_runtime_rand os.runtime_rand
func os_runtime_rand() uint64 { return cheaprand64() }

// syscall.

//go:linkname syscall_runtime_envs syscall.runtime_envs
func syscall_runtime_envs() []string { return append([]string{}, goenvs()...) }

// syscall.Setenv, Unsetenv and Clearenv tell the runtime about changes so
// that a new GODEBUG takes effect (internal/godebug settings).

//go:linkname syscall_runtimeSetenv syscall.runtimeSetenv
func syscall_runtimeSetenv(key, value string) {
	if key == "GODEBUG" {
		godebugNotify(value)
	}
}

//go:linkname syscall_runtimeUnsetenv syscall.runtimeUnsetenv
func syscall_runtimeUnsetenv(key string) {
	if key == "GODEBUG" {
		godebugNotify("")
	}
}

//go:linkname syscall_runtimeClearenv syscall.runtimeClearenv
func syscall_runtimeClearenv(env map[string]int) {
	if _, ok := env["GODEBUG"]; ok {
		godebugNotify("")
	}
}

//go:linkname syscall_Getpagesize syscall.Getpagesize
func syscall_Getpagesize() int { return physPageSize }

//go:linkname syscall_Exit syscall.Exit
func syscall_Exit(code int) { rt_exit(int32(code)) }

//go:linkname syscall_runtime_BeforeFork syscall.runtime_BeforeFork
func syscall_runtime_BeforeFork() { rt_before_fork() }

//go:linkname syscall_runtime_AfterFork syscall.runtime_AfterFork
func syscall_runtime_AfterFork() { rt_after_fork() }

//go:linkname syscall_runtime_AfterForkInChild syscall.runtime_AfterForkInChild
func syscall_runtime_AfterForkInChild() { rt_after_fork_in_child() }

//go:linkname rt_before_fork rt_before_fork
func rt_before_fork()

//go:linkname rt_after_fork rt_after_fork
func rt_after_fork()

//go:linkname rt_after_fork_in_child rt_after_fork_in_child
func rt_after_fork_in_child()

//go:linkname syscall_runtime_BeforeExec syscall.runtime_BeforeExec
func syscall_runtime_BeforeExec() {}

//go:linkname syscall_runtime_AfterExec syscall.runtime_AfterExec
func syscall_runtime_AfterExec() {}

// maps.

//go:linkname maps_clone maps.clone
func maps_clone(m any) any {
	e := efaceOf(&m)
	src := (*hmap)(e.data)
	t := (*maptype)(unsafe.Pointer(e.typ))
	dst := makemap(t, maplen(src))
	var it hiter
	for mapiterinit(t, src, &it); it.key != nil; mapiternext(&it) {
		typedmemmove(t.elem, mapassign(t, dst, it.key), it.elem)
	}
	e.data = unsafe.Pointer(dst)
	return m
}

// internal/bytealg.

//go:linkname bytealg_MakeNoZero internal/bytealg.MakeNoZero
func bytealg_MakeNoZero(len int) []byte {
	if uint(len) > maxAlloc {
		panicmakeslicelen()
	}
	c := roundupsize(uintptr(len), true)
	return unsafe.Slice((*byte)(mallocNoZero(c)), c)[:len]
}

// Functions that standard packages pull by their runtime name
// (//go:linkname local runtime.name).

func rand() uint64              { return cheaprand64() }
func randn(n uint32) uint32     { return cheaprandn(n) }
func fastrand() uint32          { return cheaprand() }
func fastrandn(n uint32) uint32 { return cheaprandn(n) }
func fastrand64() uint64        { return cheaprand64() }

// write is used by internal/godebug.
func write(fd uintptr, p unsafe.Pointer, n int32) int32 {
	return int32(rt_write(int32(fd), p, uintptr(n)))
}

// overflowError and divideError are used by math/bits.
var (
	overflowError = error(errorString("integer overflow"))
	divideError   = error(errorString("integer divide by zero"))
)

// internal/godebug.

// godebugUpdate is the *func(def, env string) internal/godebug registered;
// it is called with the new environment value whenever GODEBUG changes.
var godebugUpdate unsafe.Pointer

//go:linkname godebug_setUpdate internal/godebug.setUpdate
func godebug_setUpdate(update func(string, string)) {
	p := new(func(string, string))
	*p = update
	atomicStorep(&godebugUpdate, unsafe.Pointer(p))
	update(godebugDefault(), gogetenv("GODEBUG"))
}

func godebugNotify(env string) {
	if p := (*func(string, string))(atomicLoadp(&godebugUpdate)); p != nil {
		(*p)(godebugDefault(), env)
	}
}

// godebugDefault is the program's default GODEBUG: what its main module's
// go line, godebug lines and //go:debug lines set (panicnil=1 under go
// 1.20 and older, ...). The driver records it in the build info as the go
// command does (build DefaultGODEBUG=...); "" without build info. The
// linker passes it as runtime.godebugDefault in gc.
func godebugDefault() string { return godebugDefaultText }

// defaultGODEBUG finds the setting in the build info s.
func defaultGODEBUG(s string) string {
	const key = "\tDefaultGODEBUG="
	for i := 0; i+len(key) <= len(s); i++ {
		if s[i:i+len(key)] != key || i < len("\nbuild") || s[i-len("\nbuild"):i] != "\nbuild" {
			continue
		}
		v := s[i+len(key):]
		for j := 0; j < len(v); j++ {
			if v[j] == '\n' {
				return v[:j]
			}
		}
		return v
	}
	return ""
}

// godebugValue is the value of key in GODEBUG, else in the program's
// default GODEBUG, else "": the last key=value wins, as in gc.
func godebugValue(key string) string {
	if v, ok := godebugLookup(gogetenv("GODEBUG"), key); ok {
		return v
	}
	v, _ := godebugLookup(godebugDefault(), key)
	return v
}

func godebugLookup(list, key string) (string, bool) {
	val, found := "", false
	for len(list) > 0 {
		kv := list
		for i := 0; i < len(list); i++ {
			if list[i] == ',' {
				kv, list = list[:i], list[i+1:]
				break
			}
			if i == len(list)-1 {
				list = ""
			}
		}
		if len(kv) > len(key) && kv[:len(key)] == key && kv[len(key)] == '=' {
			val, found = kv[len(key)+1:], true
		}
	}
	return val, found
}

// godebugMetrics holds the counters internal/godebug registers, read by
// runtime/metrics as /godebug/non-default-behavior/NAME:events.
var (
	godebugMetricsMu mutex
	godebugMetrics   map[string]func() uint64
)

//go:linkname godebug_registerMetric internal/godebug.registerMetric
func godebug_registerMetric(name string, read func() uint64) {
	lock(&godebugMetricsMu)
	if godebugMetrics == nil {
		godebugMetrics = map[string]func() uint64{}
	}
	godebugMetrics[name] = read
	unlock(&godebugMetricsMu)
}

// godebugNewIncNonDefault is internal/godebug's newIncNonDefault, set once
// that package is initialized: the runtime counts its own non-default
// behaviors (runtime/metrics /godebug/non-default-behavior/NAME:events)
// through it, as gc does. godebugIncMu guards it and every godebugInc.
var (
	godebugIncMu            mutex
	godebugNewIncNonDefault func(string) func()
)

//go:linkname godebug_setNewIncNonDefault internal/godebug.setNewIncNonDefault
func godebug_setNewIncNonDefault(newIncNonDefault func(string) func()) {
	lock(&godebugIncMu)
	godebugNewIncNonDefault = newIncNonDefault
	unlock(&godebugIncMu)
	// The settings the runtime read at start, counted as gc counts them.
	// (gc's updatemaxprocs=0 count happens before this registration and is
	// dropped, so updatemaxprocs stays at 0 there; marmot does the same.)
	if godebugValue("containermaxprocs") == "0" && rt_cgroup_procs_differ() != 0 {
		containermaxprocsInc.IncNonDefault()
	}
}

//go:linkname rt_cgroup_procs_differ rt_cgroup_procs_differ
func rt_cgroup_procs_differ() int32

// A godebugInc counts the non-default uses of one GODEBUG setting; uses
// before internal/godebug registered itself are dropped, as in gc.
type godebugInc struct {
	name string
	inc  func()
}

func (d *godebugInc) IncNonDefault() {
	lock(&godebugIncMu)
	inc, newInc := d.inc, godebugNewIncNonDefault
	unlock(&godebugIncMu)
	if inc == nil {
		if newInc == nil {
			return
		}
		// Outside the lock: newIncNonDefault takes internal/godebug's own.
		inc = newInc(d.name)
		lock(&godebugIncMu)
		if d.inc == nil {
			d.inc = inc
		}
		inc = d.inc
		unlock(&godebugIncMu)
	}
	inc()
}

var (
	panicnilInc          = &godebugInc{name: "panicnil"}
	containermaxprocsInc = &godebugInc{name: "containermaxprocs"}
)

// runtime/debug.

//go:linkname debug_setGCPercent runtime/debug.setGCPercent
func debug_setGCPercent(in int32) int32 { return rt_gc_set_percent(in) }

//go:linkname debug_freeOSMemory runtime/debug.freeOSMemory
func debug_freeOSMemory() { rt_gc_free_os_memory() }

// debug_setMaxStack applies to goroutines started after the call (the C
// core puts a guard page at the limit); gc applies it at the next stack
// growth of any goroutine.
//
//go:linkname debug_setMaxStack runtime/debug.setMaxStack
func debug_setMaxStack(in int) int { return int(rt_set_max_stack(uintptr(in))) }

//go:linkname debug_setMaxThreads runtime/debug.setMaxThreads
func debug_setMaxThreads(in int) int {
	if in > 1<<31-1 {
		in = 1<<31 - 1
	}
	return int(rt_set_max_threads(int32(in)))
}

// debug_setPanicOnFault sets the flag of the calling goroutine only, as in
// gc: sigpanic reads it.
//
//go:linkname debug_setPanicOnFault runtime/debug.setPanicOnFault
func debug_setPanicOnFault(new bool) bool {
	gp := getg()
	old := gp.paniconfault
	gp.paniconfault = new
	return old
}

// debug_setMemoryLimit sets the soft heap limit of the C core's pacer
// (also from GOMEMLIMIT); a negative value only reads it.
//
//go:linkname debug_setMemoryLimit runtime/debug.setMemoryLimit
func debug_setMemoryLimit(in int64) int64 { return rt_gc_set_memory_limit(in) }

// debug_readGCStats fills the buffer as the gc runtime lays it out:
// pauses, pause end times, then the time of the last GC, the number of
// GCs and the total pause time. marmot records no individual pauses.
//
//go:linkname debug_readGCStats runtime/debug.readGCStats
func debug_readGCStats(pauses *[]int64) {
	var s rtMemstats
	rt_gc_stats(&s)
	p := (*pauses)[:0]
	p = append(p, 0, int64(s.numGC), int64(s.pauseTotalNs))
	*pauses = p
}

//go:linkname debug_modinfo runtime/debug.modinfo
func debug_modinfo() string { return modinfoText }

//go:linkname debug_WriteHeapDump runtime/debug.WriteHeapDump
func debug_WriteHeapDump(fd uintptr) {}

// debug_SetTraceback sets the level of fatal reports, never below
// GOTRACEBACK: none, single, all, system, crash (wer counts as crash).
//
//go:linkname debug_SetTraceback runtime/debug.SetTraceback
func debug_SetTraceback(level string) {
	var l int32
	switch level {
	case "none":
		l = 0
	case "single", "":
		l = 1
	case "all":
		l = 2
	case "system":
		l = 3
	case "crash", "wer":
		l = 4
	default:
		// A number N, as in gc: every goroutine at detail N (0 none).
		n := 0
		for i := 0; i < len(level); i++ {
			if level[i] < '0' || level[i] > '9' {
				throw("SetTraceback: unknown level " + level)
			}
			n = n*10 + int(level[i]-'0')
		}
		switch {
		case n == 0:
			l = 0
		case n == 1:
			l = 2
		default:
			l = 3
		}
	}
	rt_set_traceback(l)
}

// setCrashFD is pulled by runtime/debug (SetCrashOutput): the descriptor
// that a fatal report also goes to; ^0 for none. It returns the old one,
// which the caller closes.
func setCrashFD(fd uintptr) uintptr { return rt_set_crash_fd(fd) }

// os/signal, on the C core's signal queue.

//go:linkname signal_enable os/signal.signal_enable
func signal_enable(sig uint32) { rt_signal_enable(int32(sig)) }

//go:linkname signal_disable os/signal.signal_disable
func signal_disable(sig uint32) { rt_signal_disable(int32(sig)) }

//go:linkname signal_ignore os/signal.signal_ignore
func signal_ignore(sig uint32) { rt_signal_ignore(int32(sig)) }

//go:linkname signal_ignored os/signal.signal_ignored
func signal_ignored(sig uint32) bool { return rt_signal_ignored(int32(sig)) != 0 }

//go:linkname signal_recv os/signal.signal_recv
func signal_recv() uint32 { return uint32(rt_signal_recv()) }

//go:linkname signalWaitUntilIdle os/signal.signalWaitUntilIdle
func signalWaitUntilIdle() {
	for rt_signal_idle() == 0 {
		Gosched()
	}
}

//go:linkname rt_signal_idle rt_signal_idle
func rt_signal_idle() int32

// crypto. The FIPS service indicator and the bypass flag are
// per-goroutine state in gc; marmot keeps them in g.

//go:linkname fips_fatal crypto/internal/fips140.fatal
func fips_fatal(s string) { throw(s) }

//go:linkname fips_getIndicator crypto/internal/fips140.getIndicator
func fips_getIndicator() uint8 { return getg().fipsIndicator }

//go:linkname fips_setIndicator crypto/internal/fips140.setIndicator
func fips_setIndicator(indicator uint8) { getg().fipsIndicator = indicator }

//go:linkname fips140deps_time_monoTime crypto/internal/fips140deps/time.monoTime
func fips140deps_time_monoTime() int64 { return rt_nanotime() }

//go:linkname sysrand_fatal crypto/internal/sysrand.fatal
func sysrand_fatal(s string) { throw(s) }

//go:linkname fips140_setBypass crypto/fips140.setBypass
func fips140_setBypass() { getg().fipsOnlyBypass = true }

//go:linkname fips140_isBypassed crypto/fips140.isBypassed
func fips140_isBypassed() bool { return getg().fipsOnlyBypass }

//go:linkname fips140_unsetBypass crypto/fips140.unsetBypass
func fips140_unsetBypass() { getg().fipsOnlyBypass = false }

//go:linkname subtle_setDITEnabled crypto/subtle.setDITEnabled
func subtle_setDITEnabled() bool { return rt_dit_set(1) != 0 }

//go:linkname subtle_setDITDisabled crypto/subtle.setDITDisabled
func subtle_setDITDisabled() { rt_dit_set(0) }

// weak. A weak pointer is a handle: a word in pointer free memory that
// holds the object's address and that the collector zeroes, during the
// collection that finds the object unreachable (rt_gc_weak_register).
// Handles are unique per address, so weak pointers made from the same
// pointer compare equal. weakTable keys are inverted addresses so that
// the table does not keep objects alive; an entry whose handle was zeroed
// is replaced when its address is used again.

// keeps: slot, in the weak table.
//
//go:linkname rt_gc_weak_register rt_gc_weak_register
func rt_gc_weak_register(slot *uintptr)

var (
	weakLock  mutex
	weakTable map[uintptr]*uintptr
)

//go:linkname weak_runtime_registerWeakPointer weak.runtime_registerWeakPointer
func weak_runtime_registerWeakPointer(p unsafe.Pointer) unsafe.Pointer {
	key := ^uintptr(p)
	lock(&weakLock)
	defer unlock(&weakLock)
	if h := weakTable[key]; h != nil && atomicLoad64((*uint64)(unsafe.Pointer(h))) == uint64(uintptr(p)) {
		return unsafe.Pointer(h)
	}
	if weakTable == nil {
		weakTable = make(map[uintptr]*uintptr)
	}
	if len(weakTable) >= 1024 && len(weakTable)&(len(weakTable)-1) == 0 {
		// Drop entries of collected objects now and then.
		for k, h := range weakTable {
			if atomicLoad64((*uint64)(unsafe.Pointer(h))) == 0 {
				delete(weakTable, k)
			}
		}
	}
	h := (*uintptr)(mallocgc(unsafe.Sizeof(uintptr(0)), nil))
	*h = uintptr(p)
	// p is still referenced by the caller (weak.Make keeps it alive), so
	// no collection can free the object before it is registered.
	rt_gc_weak_register(h)
	weakTable[key] = h
	return unsafe.Pointer(h)
}

//go:linkname weak_runtime_makeStrongFromWeak weak.runtime_makeStrongFromWeak
func weak_runtime_makeStrongFromWeak(h unsafe.Pointer) unsafe.Pointer {
	return unsafe.Pointer(uintptr(atomicLoad64((*uint64)(h))))
}

// crypto/rand and crypto/internal/boring/bcache.

//go:linkname crypto_rand_fatal crypto/rand.fatal
func crypto_rand_fatal(s string) { throw(s) }

// bcache_registerCache would let the collector clear BoringCrypto caches;
// marmot has no BoringCrypto, so the caches are simply kept.
//
//go:linkname bcache_registerCache crypto/internal/boring/bcache.registerCache
func bcache_registerCache(p unsafe.Pointer) {}
