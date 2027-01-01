// internal.h: shared declarations for the runtime core. Not part of the contract.
//
// Thread switching rule: a goroutine can resume on a different OS thread after
// any call that may switch (park, gosched, syscall entry and exit, lock waits).
// Never cache the address of a thread-local variable across such a call. Use
// getm(), which is noinline, to read the current M.

#ifndef MARMOT_INTERNAL_H
#define MARMOT_INTERNAL_H

#include "rt.h"
#include <stdatomic.h>
#include <stdbool.h>

#define RT_API __attribute__((visibility("default")))
#define NOINLINE __attribute__((noinline))
#define INLINE static inline __attribute__((always_inline))
#define LIKELY(x) __builtin_expect(!!(x), 1)
#define UNLIKELY(x) __builtin_expect(!!(x), 0)
#define NORETURN __attribute__((noreturn))
// Init snapshot runner (snap.c, the build/lib/snap variant only): an input
// from outside the program while a package init runs.
#if RT_SNAP
void rt_snap_taint(const char *why);
#define SNAP_TAINT(why) rt_snap_taint(why)
// Set in the runner: noscan objects get their size-class slack cleared, so
// the dump holds no stale words (false integer-address cuts, unstable bytes).
extern bool rt_snap_clear_slack;
#define SNAP_SLACK rt_snap_clear_slack
// Graph mode: a span starts serving the package whose init runs.
void rt_snap_span(uintptr_t base, uintptr_t npages);
void rt_snap_flush_mcache(void);
#define SNAP_SPAN(s) rt_snap_span((s)->base, (s)->npages)
#else
#define SNAP_TAINT(why) ((void)0)
#define SNAP_SLACK 0
#define SNAP_SPAN(s) ((void)0)
#endif
// Conservative scanning reads arbitrary words (stack redzones, padding).
#define NO_SANITIZE __attribute__((no_sanitize("address", "thread", "undefined")))

// ThreadSanitizer needs to know about goroutine switches.
#if defined(__has_feature)
#if __has_feature(thread_sanitizer)
#define RT_TSAN 1
#endif
#endif
#ifdef RT_TSAN
void *__tsan_get_current_fiber(void);
void *__tsan_create_fiber(unsigned flags);
void __tsan_destroy_fiber(void *fiber);
void __tsan_switch_to_fiber(void *fiber, unsigned flags);
#endif

#if defined(__aarch64__)
#define RT_ARCH_ARM64 1
#elif defined(__x86_64__)
#define RT_ARCH_AMD64 1
#elif defined(__wasm32__)
#define RT_ARCH_WASM32 1
#else
#error "unsupported architecture"
#endif

// A Go uintptr in a record that Go code reads (runtime.Stack, the heap
// profile): 8 bytes on every target, also wasm32 where uintptr_t is 4.
#if UINTPTR_MAX == UINT64_MAX
typedef uintptr_t rt_gouintptr;
#else
typedef uint64_t rt_gouintptr;
#endif

#if defined(__APPLE__)
#define RT_OS_DARWIN 1
#elif defined(__linux__)
#define RT_OS_LINUX 1
#elif defined(__wasi__)
#define RT_OS_WASI 1  // one thread, WASI preview 1 imports, no libc (os_wasi.c)
#else
#error "unsupported OS"
#endif

// wasm: the collector scans the module's writable data for roots, and the
// heap starts at a low address, so the runtime's own counters (bytes
// allocated, the next heap profile sample) read as addresses inside heap
// objects and kept garbage alive (tests/run/gc/counter_not_root). So every
// writable runtime static carries one of these, and only RT_ROOT ones are
// scanned:
//   RT_ROOT    holds heap pointers (section marmot_rtroots, scanned)
//   RT_NOTPTR  has a pointer or pointer-sized integer type but holds no heap
//              pointer (section marmot_rtnoptr, not scanned)
//   RT_DATA    holds no pointer at all (section marmot_rtdata, not scanned)
// The wasm build checks this from the runtime's DWARF (verify/rtroots): a
// static with no marker, or an RT_DATA one whose type holds a pointer or a
// pointer-sized integer, fails it. Other targets keep the plain sections.
#if RT_OS_WASI
#define RT_ROOT __attribute__((section("marmot_rtroots")))
#define RT_NOTPTR __attribute__((section("marmot_rtnoptr")))
#define RT_DATA __attribute__((section("marmot_rtdata")))
#else
#define RT_ROOT
#define RT_NOTPTR
#define RT_DATA
#endif

// Everything declared below is internal to the static library: hidden
// visibility lets the compiler address globals directly instead of through
// the GOT (one load instead of two on every access).
#pragma GCC visibility push(hidden)

typedef struct rt_m rt_m;
typedef struct rt_p rt_p;
typedef struct mcache mcache;
typedef struct mspan mspan;
typedef struct rt_timer rt_timer;
#if RT_TRACE
typedef struct tv2buf tv2buf;
#endif

// ---- wakeup trace (trace.c, MARMOT_TRACE=wakeups=PATH) ----

enum { WAKE_TIMER = 1, WAKE_READY, WAKE_NETPOLL, WAKE_GC, WAKE_SIGNAL, WAKE_SCHED, WAKE_OTHER };
// Why an M woke: a cause, the goroutine made runnable, where it began.
#define TRACE_FRAMES 8
typedef struct trace_why {
  uint8_t cause;
  uint32_t goid;
  uint64_t pc[TRACE_FRAMES];
  uint64_t aux;
} trace_why;
extern int32_t trace_fd;  // -1: tracing off
void trace_init(void);
void trace_frames(void *fp, uint64_t pc[TRACE_FRAMES]);
// While a timer's function runs on the timer goroutine, the frames where
// that timer was made (else NULL): a ticker's re-arm and a goroutine its
// send readies point at the program's timer, not at the timer goroutine.
const uint64_t *timer_firing_frames(void);
bool timer_goroutine(rt_g *g);  // g runs timer functions (timerproc)
bool timer_ready_nowake(rt_g *g);  // rt_ready from g needs no other M, once (timerproc)
extern _Atomic bool cgo_called;    // a C call was made (checkdead)
void trace_wake_record(const trace_why *w);
static inline bool trace_on(void) { return __builtin_expect(trace_fd >= 0, 0); }
// The timer due first (its creation frames), for a wakeup by timeout.
void timers_due_why(trace_why *w);

// ---- OS layer (os_darwin.c, os_linux.c) ----

extern uintptr_t rt_pagesize;  // OS page size
void os_init(void);
// Reserve address space with no access. Returns NULL on failure.
void *os_reserve(uintptr_t n);
// Make reserved memory readable and writable. Returns false on failure.
bool os_commit(void *p, uintptr_t n);
// Map fresh zeroed read/write memory. Returns NULL on failure.
void *os_map(uintptr_t n);
void os_nohuge(void *p, uintptr_t n);  // no transparent huge pages here (Linux; no-op elsewhere)
void os_unmap(void *p, uintptr_t n);
// Tell the OS the whole pages inside [p, p+n) may be discarded; later reads
// see zero or old data.
void os_release(void *p, uintptr_t n);
// Before memory given back with os_release is used again. darwin (unless
// MARMOT_MADV_REUSE=0): madvise MADV_FREE_REUSE, so phys_footprint counts the
// pages again (without it the footprint reads low). Nothing elsewhere: the
// macro keeps Linux and wasm code as it was.
#if RT_OS_DARWIN
void os_reuse(void *p, uintptr_t n);
extern bool rt_madv_reuse;
#else
#define os_reuse(p, n) ((void)0)
#endif
void os_protect_none(void *p, uintptr_t n);
void os_protect_rw(void *p, uintptr_t n);
int32_t os_ncpu(void);
int32_t os_cgroup_cpu_limit(void);
bool os_has_dit(void);  // arm64 FEAT_DIT
NORETURN void os_thread_exit(void);
void prof_thread_exit(rt_m *m);  // CPU limit of the cgroup, rounded up; 0 for none
int64_t os_nanotime(void);
void os_walltime(int64_t *sec, int32_t *nsec);
void os_write_err(const void *buf, uintptr_t n);
void os_exit(int32_t code) NORETURN;
// Futex style wait: sleep while *addr == val, at most ns nanoseconds
// (ns < 0 means forever). Spurious wakeups are allowed.
void os_futex_wait(_Atomic uint32_t *addr, uint32_t val, int64_t ns);
void os_futex_wake(_Atomic uint32_t *addr, bool all);
void os_usleep(uint32_t us);
void os_yield(void);
// Iterate writable data segments of the main executable.
void os_data_segments_init(void);  // at startup: os_data_segments asks no loader
void os_data_segments(void (*fn)(void *start, void *end));
// The image's package variable records (gc.c, MARMOT_GCVARS=1 builds), or
// NULL; *bytes their size.
void *os_gcvars(uintptr_t *bytes);

// Calls scan for each piece of [lo, hi) outside the nex sorted, disjoint
// ranges ex (the package variables without pointers, which the collector
// skips: os_darwin.c, os_linux.c).
static inline void rt_ranges_minus(uintptr_t lo, uintptr_t hi, const uintptr_t (*ex)[2], int nex,
                                   void (*scan)(uintptr_t, uintptr_t, void (*)(void *, void *)),
                                   void (*fn)(void *, void *)) {
  for (int i = 0; i < nex && lo < hi; i++) {
    if (ex[i][1] <= lo || ex[i][0] >= hi) continue;
    if (ex[i][0] > lo) scan(lo, ex[i][0], fn);
    lo = ex[i][1];
  }
  if (lo < hi) scan(lo, hi, fn);
}
// Thread creation. The new thread runs fn(arg) and exits when it returns.
bool os_thread_create(void (*fn)(void *), void *arg, uintptr_t stacksize);
// Raw system call, returns -errno on failure.
intptr_t os_syscall6(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3,
                     uintptr_t a4, uintptr_t a5, uintptr_t a6);

// ---- Small utilities (util.c) ----

void rt_print(const char *s);
void rt_printn(const char *s, uintptr_t n);
void rt_printu(uint64_t v);
void rt_printi(int64_t v);
void rt_printx(uint64_t v);
NORETURN void rt_throw(const char *msg);

// rt_mulsize returns n * size, the bytes of n entries of size bytes, and
// stops the program when the product does not fit in a uintptr_t. A count
// that doubles (a growing table) can reach it on wasm32, where uintptr_t
// is 32 bits; a negative int count becomes a huge one and stops here too.
// verify/csize rejects a bare product in an os_map, persistent_alloc,
// malloc or realloc size.
static inline uintptr_t rt_mulsize(uintptr_t n, uintptr_t size) {
  uintptr_t r;
  if (__builtin_mul_overflow(n, size, &r)) rt_throw("out of memory: allocation size overflows");
  return r;
}
// Environment lookup over rt_envp. Returns NULL if unset.
const char *rt_getenv(const char *name);
int64_t rt_atoi(const char *s, bool *ok);
uint64_t rt_fastrand(void);
// Persistent allocation for runtime metadata (never freed, zeroed).
void *persistent_alloc(uintptr_t size, uintptr_t align);

// Fixed-size allocator for runtime structures (spans, Ms, Gs). Not GC managed.
typedef struct fixalloc {
  uintptr_t size;
  void *list;      // free list
  uint8_t *chunk;  // current chunk
  uintptr_t nchunk;
  uint32_t inuse;
} fixalloc;
void fixalloc_init(fixalloc *f, uintptr_t size);
void *fixalloc_alloc(fixalloc *f);  // zeroed
void fixalloc_free(fixalloc *f, void *p);

// ---- Internal locks (lock.c) ----

// Spin-then-futex lock for runtime internal state. While held, the M is in a
// runtime critical section (m->locks > 0) and cannot be stopped by a signal.
typedef struct rt_spin { _Atomic uint32_t v; } rt_spin;
void spin_lock(rt_spin *l);
void spin_unlock(rt_spin *l);
// An rt_mutex that m->rtlocks does not count (lock.c).
void rt_lock_nocount(rt_mutex *mu);
void rt_unlock_nocount(rt_mutex *mu);

// ---- Go execution trace (tracev2.c, runtime/trace) ----
// Only in the trace build of the runtime core (RT_TRACE=1, build/lib/tracev2),
// which the driver links when MARMOT_TRACE_V2=1 is set at build time. The
// default build has none of it: no hooks, no fields, the code of before.

#if RT_TRACE

enum {
  TV2_EV_EVENT_BATCH = 1,
  TV2_EV_PROC_START = 10,
  TV2_EV_PROC_STOP = 11,
  TV2_EV_PROC_STEAL = 12,
  TV2_EV_PROC_STATUS = 13,
  TV2_EV_GO_CREATE = 14,
  TV2_EV_GO_CREATE_SYSCALL = 15,
  TV2_EV_GO_START = 16,
  TV2_EV_GO_DESTROY = 17,
  TV2_EV_GO_STOP = 19,
  TV2_EV_GO_BLOCK = 20,
  TV2_EV_GO_UNBLOCK = 21,
  TV2_EV_GO_SYSCALL_BEGIN = 22,
  TV2_EV_GO_SYSCALL_END = 23,
  TV2_EV_GO_SYSCALL_END_BLOCKED = 24,
  TV2_EV_GO_STATUS = 25,
  TV2_EV_STW_BEGIN = 26,
  TV2_EV_STW_END = 27,
  TV2_EV_GC_ACTIVE = 28,
  TV2_EV_GC_BEGIN = 29,
  TV2_EV_GC_END = 30,
  TV2_EV_HEAP_ALLOC = 37,
  TV2_EV_HEAP_GOAL = 38,
  TV2_EV_USER_TASK_BEGIN = 40,
  TV2_EV_USER_TASK_END = 41,
  TV2_EV_USER_REGION_BEGIN = 42,
  TV2_EV_USER_REGION_END = 43,
  TV2_EV_USER_LOG = 44,
  TV2_EV_GO_STATUS_STACK = 48,
};
// Statuses (tracev2.GoStatus, tracev2.ProcStatus).
enum { TV2_G_RUNNABLE = 1, TV2_G_RUNNING, TV2_G_SYSCALL, TV2_G_WAITING };
enum { TV2_P_RUNNING = 1, TV2_P_IDLE, TV2_P_SYSCALL };
// String IDs the runtime core uses; trace_marmot.go writes their text.
// A block reason is TV2_STR_WAIT + the goroutine's WAIT_* reason.
// The strings of user annotations (tracev2.c) have IDs from TV2_STR_USER up.
// A stop the world kind is a string: TV2_STR_STW_* (TV2_STW_KIND before
// stop_the_world), TV2_STR_STW_OTHER when the caller names none.
enum {
  TV2_STR_WAIT = 1,
  TV2_STR_GOSCHED = 64,
  TV2_STR_YIELD,
  TV2_STR_STW_OTHER,
  TV2_STR_STW_SWEEPTERM,
  TV2_STR_STW_MARKTERM,
  TV2_STR_STW_GOMAXPROCS,
  TV2_STR_STW_MEMSTATS,
  TV2_STR_STW_STACKS,
  TV2_STR_FIRST_FREE = 128
};
#define TV2_STW_SKIP 255  // the stop of a generation switch: no STW events
#define TV2_STR_USER ((uint64_t)1 << 30)
#define TV2_NOM ((uint64_t)0x7fffffff)  // the M ID of a thread without an rt_m
#define TV2_FRAMES 32
#define TV2_EVMAX 64                   // the most bytes one event takes

struct tv2buf {
  tv2buf *next;
  uint64_t gen;
  uint64_t last;   // the time of the last event (trace clock)
  uint32_t len;    // bytes used in data
  uint32_t lenat;  // offset of the reserved batch length
  uint32_t start;  // offset of the first event
  uint8_t data[(64 << 10) - 40];
};

typedef struct tv2clock {
  uint64_t ts;
  int64_t mono;
  int64_t sec;
  int32_t nsec;
} tv2clock;

extern _Atomic uint32_t tv2_on;
#if RT_OS_WASI
static inline bool tv2_active(void) { return false; }
#else
static inline bool tv2_active(void) {
  return __builtin_expect(atomic_load_explicit(&tv2_on, memory_order_relaxed) != 0, 0);
}
#endif
extern _Atomic uint64_t tv2_gen;
extern rt_spin tv2_plock;
uint64_t tv2_now(void);
uint64_t tv2_mid(rt_m *m);
void tv2_ev(rt_m *m, uint8_t t, int n, uint64_t a0, uint64_t a1, uint64_t a2, uint64_t a3);
void tv2_close_m(rt_m *m);
tv2buf *tv2_take_full(void);
void tv2_table_reset(uint64_t gen);
uint64_t tv2_stack_id(const uintptr_t *pc, int32_t n);
int32_t tv2_walk(uintptr_t first, uintptr_t fp, uintptr_t lo, uintptr_t hi, uintptr_t *pc);
uint64_t tv2_stack_here(rt_g *g, void *fp);
uint64_t tv2_stack_parked(rt_g *g);
uint64_t tv2_stack_start(rt_g *g);
void tv2_clock_snapshot(void);
tv2clock tv2_clock(void);
// GC cycles (gc.c): GCBegin and GCEnd with the world stopped, GCActive at
// the start of a generation inside a cycle.
void tv2_gc_begin(rt_m *m, void *fp);
void tv2_gc_end(rt_m *m);
void tv2_gc_active(rt_m *m);
// Heap metrics (malloc.c, gc.c): HeapAlloc after an allocation takes a
// span; HeapAlloc and HeapGoal at a cycle's start and end and at the start
// of a generation.
void tv2_heap_alloc(rt_m *m);
void tv2_heap_stw(rt_m *m);
#define TV2_HEAP_ALLOC() tv2_heap_alloc(getm())
#define TV2_HEAP_STW() tv2_heap_stw(getm())
#define TV2_STW_KIND(k)              \
  do {                               \
    rt_m *m_ = getm();               \
    if (m_ && m_->curg) m_->curg->tv2_stwk = (k); \
  } while (0)
#define TV2_GC_BEGIN() tv2_gc_begin(getm(), __builtin_frame_address(0))
#define TV2_GC_END() tv2_gc_end(getm())
// What rt_tv2_switch hands to trace_marmot.go.
typedef struct rt_tv2_out {
  tv2buf *bufs;
  uint64_t gen;
  tv2clock clock;
} rt_tv2_out;
#else
#define TV2_STW_KIND(k) ((void)0)
#define TV2_GC_BEGIN() ((void)0)
#define TV2_GC_END() ((void)0)
#define TV2_HEAP_ALLOC() ((void)0)
#define TV2_HEAP_STW() ((void)0)
#endif  // RT_TRACE

// One-shot sleep/wakeup for an M. notesleep blocks the OS thread.
typedef struct note { _Atomic uint32_t key; } note;
void noteclear(note *n);
void notewakeup(note *n);
void notesleep(note *n);
// Returns true if woken, false on timeout.
bool notetsleep(note *n, int64_t ns);

// ---- Arch (arch_*.S) ----

// Save callee-saved registers on the current stack, store the stack pointer
// in *save, switch to stack pointer `to`, restore and return there.
void rt_ctx_switch(void **save, void *to);
intptr_t rt_vfork_raw(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, void *save, uintptr_t top);
// Build the initial frame of a new context on a stack whose top is `top`, so
// that switching to the returned sp calls fn(arg). fn must not return.
void *rt_ctx_init(void *top, void (*fn)(void *), void *arg);
// Spill callee-saved registers into buf (at least 24 words) and return the
// current stack pointer. Used before conservative scans of a stack.
void *rt_spill_regs(void *buf);
#if RT_ARCH_WASM32
// wasm (arch_wasm32.c): rt_ctx_init with the stack's bottom too, and the
// start of the first context on the program's stack (never returns).
void *rt_ctx_init_wasm(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg);
// The parts of a goroutine stack [lo, hi) saved at sp that hold roots.
void rt_ctx_scan_wasm(uintptr_t sp, uintptr_t lo, uintptr_t hi, void (*scan)(uintptr_t lo, uintptr_t hi));
void rt_ctx_start(void (*fn)(void *), void *arg) NORETURN;
// Call fn(arg) on the collector's own stack (gc_collect).
void rt_wasm_gc_stack(void (*fn)(void *), void *arg);
#endif

// ---- Goroutines and scheduler (sched.c) ----

// Why a goroutine waits (rt_set_waitreason; the Go runtime's names in
// runtime.Stack: "chan receive", ...).
enum {
  WAIT_NONE = 0,
  WAIT_CHAN_RECV,
  WAIT_CHAN_SEND,
  WAIT_SELECT,
  WAIT_SELECT_NO_CASES,
  WAIT_CHAN_RECV_NIL,
  WAIT_CHAN_SEND_NIL,
  WAIT_SLEEP,
  WAIT_SEMACQUIRE,
  WAIT_COND,
  WAIT_IO,
  WAIT_COROUTINE,
  WAIT_SYNCTEST,
  WAIT_SYNC_MUTEX_LOCK,
  WAIT_SYNC_RWMUTEX_RLOCK,
  WAIT_SYNC_RWMUTEX_LOCK,
  WAIT_SYNC_WAITGROUP_WAIT,
};

enum {
  G_IDLE = 0,   // on a free list
  G_RUNNABLE,
  G_RUNNING,
  G_WAITING,
  G_SYSCALL,
  G_DEAD,
};

struct rt_g {
  void *sp;               // saved stack pointer while not running
  uintptr_t stack_lo;     // lowest usable address (above the guard page)
  uintptr_t stack_hi;     // top of stack
  uintptr_t map_base;     // start of the mapping (guard page)
  uintptr_t map_size;
  _Atomic uint32_t status;
  bool system;            // runtime goroutine, not counted, not in deadlock check
  bool dit_wanted;        // crypto/subtle.WithDataIndependentTiming: run with PSTATE.DIT (arm64)
  uint32_t lock_ext;      // runtime.LockOSThread calls not yet undone (lock_to_m while > 0)
  bool preempt;           // yield at the next scheduling point
  bool async_parked;      // parked by asynchronous preemption (preempt.c), between calls
  int64_t id;
  void *gopc;             // the go statement's return address in the creator (runtime.Stack's "created by")
  int64_t parent_id;      // the creating goroutine's id (0: none)
  void (*fn)(void *);
  void *arg;              // GC root until the goroutine starts
  void *slot;             // rt_gslot, GC root
  void *param;            // rt_gparam, GC root
  rt_m *m;                // M running this G, or NULL
  rt_g *schedlink;        // run queue and free list link
  uint32_t gidx;          // index in the goroutine table
  void *tsan_fiber;       // ThreadSanitizer builds only
  void *syscallsp;        // sp saved at rt_entersyscall
  void *syscallregs[24];  // callee-saved registers at rt_entersyscall
  rt_timer *sleeptimer;   // rt_sleep, allocated on first use (not GC memory)
  uint8_t waitreason;     // why it waits (WAIT_*), for runtime.Stack; set before a park
  uint8_t sysnest;        // rt_entersyscall calls inside the outermost one (syscall.Syscall
                          // brackets rt_syscall, which brackets itself)
  uint8_t dumped;         // the SIGQUIT dump printed it from its M (fatal.c)
  struct rt_group *group; // rt_group_join: counted in this group, NULL if none
  _Atomic bool durable;   // parked with rt_park_durable (not counted as running)
  int32_t cgo_errno;      // errno after the last C call (cgo.c)
  rt_m *lockedm;          // runs only on this M (a cgo callback is in progress), or NULL
#if RT_TRACE
  uint64_t tv2_seq;       // tracev2: the sequence number of its last GoStart or GoUnblock
  rt_m *tv2_sm;           // tracev2: the M of its last syscall
  uint8_t tv2_stwk;       // tracev2: the kind of its next stop the world (TV2_STW_KIND)
  bool tv2_stw;           // tracev2: its STWBegin is written, STWEnd is due
#endif
};

// Request from a goroutine to its M's scheduler after switching to g0.
enum {
  REQ_NONE = 0,
  REQ_PARK,
  REQ_GOSCHED,
  REQ_EXIT,
  REQ_EXITSYSCALL,  // exitsyscall found no P: queue the goroutine globally
  REQ_HANDOFF,      // park and run m->handoff_g next on this M
  REQ_YIELD,        // requeue at the tail of this P's run queue
};

enum {
  P_IDLE = 0,
  P_RUNNING,
  P_SYSCALL,
  P_GCSTOP,
  P_DEAD,      // beyond GOMAXPROCS after a shrink
};

#define RUNQ_SIZE 256

struct rt_p {
  int32_t id;
  _Atomic uint32_t status;
  rt_m *m;                       // owner while running
  rt_p *link;                    // idle list
  _Atomic uint32_t runqhead;
  _Atomic uint32_t runqtail;
  rt_g *_Atomic runnext;
  int64_t chain_since;   // first runnext pick of the current chain while others waited, 0: none (runqget)
  rt_g *_Atomic runq[RUNQ_SIZE];  // relaxed atomics: stealers read slots racily
  mcache *mcache;
  _Atomic uint32_t syscalltick;  // incremented on each syscall entry
  uint32_t stop_gen;   // the stop the world (worldgen + 1) that counted this P stopped
  uint8_t stop_site;   // where (stop_count)
  uint32_t sysmon_tick;          // last tick seen by sysmon
  int64_t sysmon_when;
  _Atomic uint32_t schedtick;
  uint32_t sysmon_schedtick;
  int64_t sysmon_schedwhen;
  int64_t preempt_sent;          // when sysmon last sent this P's M a preemption signal (preempt.c)
  _Atomic int64_t ngo;           // goroutines started minus exited on this P (relaxed, owner writes)
  int64_t goidnext, goidend;     // cached block of goroutine ids
  rt_g *gfree;                   // local free goroutines (no stacks)
  int32_t ngfree;
  uintptr_t stackcache[32];      // free stacks: mapping base addresses
  int32_t nstackcache;
#if RT_TRACE
  uint64_t tv2_seq;              // tracev2: the sequence number of its last ProcStart, ProcSteal or syscall
  uint64_t tv2_sysm;             // tracev2: the M of its last syscall
#endif
};

struct rt_m {
  rt_g g0;                  // scheduler context on the thread stack
  rt_g *curg;               // running goroutine or NULL
  rt_p *p;                  // attached P
  mcache *mcache;           // p->mcache, cached for the allocation fast path
  void *rcache;             // region.c per-thread caches
  rt_p *nextp;              // P handed over before wakeup
  rt_m *alllink;
  rt_m *idlelink;
  int64_t id;
  volatile int32_t locks;   // >0: runtime critical section, no async stop (only this thread and its signal handler touch it)
  int32_t rtlocks;          // rt_mutexes held or waited for (lock.c): not stopped, starts no GC while > 0
  trace_why wake;           // why this M was woken (set by the waker, MARMOT_TRACE)
  trace_why wake_next;      // why the M this thread wakes next is woken
  bool spinning;            // looking for work
  bool ready_nowake;        // the next rt_ready starts no M: this M runs that goroutine next (timers_check)
  bool in_park;             // running a parking goroutine's unlock function
  bool idle;                // on the idle M list
  bool dit_on;              // the thread has PSTATE.DIT set (arm64; dit_switch)
  bool exited;              // the thread ended (a locked goroutine exited); the rt_m stays on allm
  uint64_t ncgocall;        // C calls made on this M (runtime.NumCgoCall); written only by its thread
  note park;
  // Scheduling request from curg.
  int32_t req;
  rt_g *handoff_g;          // REQ_HANDOFF target, then the next goroutine to run
  bool park_durable;        // the pending REQ_PARK is rt_park_durable
  void (*unlockf)(void *);
  void *unlockarg;
  // Stop-the-world state.
  _Atomic int32_t stop_ack;  // set when stopped for GC, with stop_sp valid
  void *stop_sp;             // stack pointer at the stop point
  void *stop_fp;             // a frame of the call chain to the stop point, NULL when stopped by
                             // a signal (frames there may be mid-instruction: no stack maps)
  bool stop_sig;             // stopped by signal, between calls (sched_any_sigstop)
  uintptr_t stop_hi;         // top of the stack stop_sp is on
  struct wbuf *wbq;          // objects the write barrier shaded, not yet handed to the mark
  void *thread;              // pthread_t: atomic, see m_thread
  uint64_t fastrand;
  uintptr_t sigstack;        // alternate signal stack
  int32_t tid;               // kernel thread id (linux), for per-thread profile timers
  void *prof_timer;          // linux: this thread's CPU profile timer (timer_t), or NULL
  uintptr_t sched_lo, sched_hi;  // memory that is mapped on the stack of g0, for sigprof
  volatile int32_t incgo;    // C calls of cgo packages this M is in (cgo.c)
  // The frame record and the return pc of the Go code that made the last C
  // call of a cgo package (cgo.c), where a fatal report goes on when C frames
  // without frame pointers hide the Go ones (fatal.c). A callback into Go
  // that makes C calls of its own replaces them.
  uintptr_t cgo_fp, cgo_pc;
  // cgo callbacks (C calling Go, sched.c): while lockedg is set the M runs
  // only that goroutine. lockedn counts nested callbacks; locked_ready: the
  // M holds a P and lockedg is runnable on it. A foreign M was created for a
  // C thread unknown to the runtime; foreign_g is its goroutine and
  // g0stack the top of its scheduler stack.
  rt_g *lockedg;
  int32_t lockedn;
  // The frame address of each nested callback's bracket (rt_cgo_callback_enter),
  // cb_sp[lockedn - 1] the innermost: a recovered panic that resumes Go code
  // above them unwinds the ones below the resume point (rt_cgo_unwind_to).
  // cb_sp is cb_inline, or mapped memory once callbacks nest deeper.
  uintptr_t *cb_sp;
  int32_t cb_cap;
  uintptr_t cb_inline[16];
  bool locked_ready;
  bool foreign;
  rt_g *foreign_g;
  uintptr_t g0stack;
  // MARMOT_DEADLOCK_DEBUG: SIGURG deliveries, stops, and why the last one
  // did not stop (sigurg's checks, in order: 1 no gcwaiting, 2 locks, 3 no
  // curg, 4 no P, 5 P not running, 6 P owned by another M, 7 not on the
  // goroutine stack).
  _Atomic uint32_t nsigurg, nsigstop;
  _Atomic int32_t sigurg_why;
  _Atomic uint32_t preempt_req;  // sysmon asks the next SIGURG to preempt (preempt.c)
#if RT_TRACE
  tv2buf *tv2b;              // tracev2: the open batch
  uint64_t tv2_ts;           // tracev2: the time of its last event
#endif
};

// m->thread (pthread_t) is written by the M's own thread when it starts
// (mstart, a cgo callback's new M, m0) and cleared when it exits, and other
// threads read it to signal the M (preemption, SIGQUIT dump, profile
// timers). Every access is atomic, and a reader loads it once.
static inline void *m_thread(rt_m *m) { return __atomic_load_n(&m->thread, __ATOMIC_ACQUIRE); }

// Current M. The thread pointer is read with volatile asm on every call, so
// the compiler never reuses a value across a goroutine switch that moved the
// goroutine to another thread (which a plain _Thread_local access allows).
// darwin: a pthread TSD slot (rt_m_tlsoff = key * 8); linux: offset of
// rt_tls_m from the thread pointer.
extern uintptr_t rt_m_tlsoff;
extern _Thread_local rt_m *rt_tls_m;
INLINE rt_m *getm(void) {
#if RT_OS_DARWIN && RT_ARCH_ARM64
  uintptr_t tp;
  __asm__ volatile("mrs %0, tpidrro_el0" : "=r"(tp));
  return *(rt_m **)((tp & ~(uintptr_t)7) + rt_m_tlsoff);
#elif RT_OS_DARWIN && RT_ARCH_AMD64
  rt_m *m;
  __asm__ volatile("movq %%gs:(%1), %0" : "=r"(m) : "r"(rt_m_tlsoff));
  return m;
#elif RT_OS_LINUX && RT_ARCH_ARM64
  uintptr_t tp;
  __asm__ volatile("mrs %0, tpidr_el0" : "=r"(tp));
  return *(rt_m **)(tp + rt_m_tlsoff);
#elif RT_OS_LINUX && RT_ARCH_AMD64
  uintptr_t tp;
  __asm__ volatile("movq %%fs:0, %0" : "=r"(tp));
  return *(rt_m **)(tp + rt_m_tlsoff);
#elif RT_OS_WASI
  extern rt_m *rt_wasi_m;  // one thread (os_wasi.c)
  return *(rt_m *volatile *)&rt_wasi_m;
#endif
}
// Set the current thread's M. tls_init must run first (os_init does it).
void setm(rt_m *m);
void tls_init(void);

typedef struct schedt {
  rt_spin lock;
  rt_g *runqhead, *runqtail;  // global run queue
  _Atomic int32_t runqsize;   // written under lock, read without it
  rt_p *pidle;
  _Atomic int32_t npidle;
  rt_m *midle;
  int32_t nmidle;
  _Atomic int32_t nmspinning;
  int32_t mcount;             // Ms created
  int32_t nmsys;              // Ms not counted for deadlock (sysmon)
  int32_t nmidlelocked;       // Ms asleep until their locked goroutine runs (lockedm_wait)
  rt_m *allm;
  // MAXPROCS. Each slot is atomic: procs_set swaps two slots with the
  // world stopped, and sysmon (retake), the watchdog (sched_progress) and
  // Ms without a P read them without sched.lock.
  rt_p *_Atomic allp[256];
  _Atomic int32_t nallp;      // allocated Ps
  _Atomic int32_t nprocs;     // GOMAXPROCS
  rt_m *_Atomic timer_m;      // idle M sleeping until the next timer
  int64_t timer_until;
  rt_g *gfree;                // global free goroutines
  int32_t ngfree;
  // Stop the world.
  _Atomic int32_t gcwaiting;
  int32_t stopwait;
  note stopnote;
  _Atomic uint32_t worldgen;  // bumped by start-the-world; Ms wait on it
  // Goroutine accounting.
  rt_spin glock;              // protects the goroutine table (sched.c)
  _Atomic int64_t ngoroutines; // user goroutines alive
  _Atomic int64_t goidgen;
  bool main_exited;           // main goroutine called rt_goexit
} schedt;
extern schedt sched;

// MARMOT_DEADLOCK_DEBUG (watchdog.c): print every M, P and G (sched.c).
void sched_dump(void);
void watchdog_start(void);
uint32_t gc_mu_state(void);
extern rt_g *rt_main_g;

void sched_init(void);
void sched_start_main(void) NORETURN;
// Stop and restart the world. Called on a goroutine stack, with no
// runtime locks held. The caller keeps its P.
void stop_the_world(void);
void start_the_world(void);
// Safepoint for STW: call where it is safe to stop (no runtime locks).
void rt_safepoint(void);
// util.c: runtime/debug.SetCrashOutput (os_write_err mirrors a fatal report).
extern int rt_crash_fd;
extern _Atomic bool rt_crashing;
RT_API void rt_crash_begin(void);
// Called by an M that sees gcwaiting set (from a safepoint or signal).
void sched_stop_self(void *sp, uintptr_t hi, void *fp);
void wakep(void);
// Another goroutine is running or waits in a run queue (gc.c: the floor of
// back-to-back forced cycles).
bool sched_others_busy(void);
// Like rt_go for runtime goroutines: not counted, ignored by deadlock checks.
// Iterate goroutines and Ms for the GC. World must be stopped.
void sched_scan_roots(void (*scan)(uintptr_t lo, uintptr_t hi));
rt_g *new_system_g(void (*fn)(void *), void *arg);
// signal.c
void signal_init(void);
void signal_init_thread(rt_m *m);
// prof.c: called on every new M thread; starts its profile timer when
// profiling is on (linux).
void prof_thread_start(rt_m *m);
void signal_preempt(rt_m *m);
// preempt.c: asynchronous preemption (MARMOT_ASYNCPREEMPT=1).
extern bool preempt_on;
extern _Atomic uint64_t preempt_sent, preempt_done, preempt_refused[8];  // preempt.c counters
void preempt_init(void);
void preempt_sysmon(int64_t now);
bool preempt_signal(rt_m *m, void *ctx);
void preempt_report(void);       // MARMOT_PREEMPT_STATS=1: counters and top refused functions at exit
void preempt_resume(void *ctx);  // linux/arm64: SIGURG at the stub's resume point (preempt.c)
void preempt_kept(uintptr_t ra);  // rt_alloc_slow: yield for a refused request (preempt.c)
bool preempt_trap(void *ctx);
// fatal.c: the report of a fatal signal (signal line, then the faulting
// goroutine's frames from the context; exits 2).
extern RT_DATA int fatal_traceback;
void fatal_init(void);
void fatal_install(void);
void fatal_install_quit(void);
void fatal_signal_line(int sig, int code, uintptr_t addr, uintptr_t pc);
void fatal_report(int sig, void *ctx) NORETURN;
#define FATAL_DUMP_FRAMES 100
void sched_each_g(rt_g *self, bool system, void (*fn)(rt_g *g, uint32_t st, const uintptr_t *pc, int32_t n));
uint64_t sched_stack_bytes(void);
void sched_each_running_m(rt_m *self, bool system, void (*fn)(rt_m *m, rt_g *g));
bool sched_any_async_parked(void);
void signal_raise_sigpipe(void);
// Ready the goroutine in rt_signal_recv if signals are pending (sysmon).
bool signal_deliver(void);
// A goroutine is parked in rt_signal_recv.
bool signal_waiting(void);
void signal_check_stuck(void);
void sysmon_start(void);
void sysmon_kick(void);
// gc.c: the idle collection, started by sysmon.
bool gc_idle_wanted(void);
int64_t gc_idle_delay(void);
void gc_root_goroutine(rt_g *g);  // MARMOT_GCTRACE=3: the stack scanned next
void gc_idle_init(void);
void gc_idle_start(void);
// netpoll.c
bool netpoll_inited(void);
int32_t netpoll(int64_t ns);  // ns < 0 blocks; returns events handled
void netpoll_break(void);
extern _Atomic int32_t netpoll_waiters;
extern _Atomic int32_t netpoll_blocked;
extern _Atomic int64_t netpoll_last;

// Optional subsystems. The scheduler and the GC reach timers, the poller and
// sysmon only through these hooks, which the subsystems install on first
// use (a timer added, a descriptor opened, a goroutine started), so
// programs that never use them do not link them (dead stripping).
extern int64_t (*hook_timers_check)(int64_t now);
extern void (*hook_timers_scan)(void (*scan)(uintptr_t lo, uintptr_t hi));
extern int32_t (*hook_netpoll)(int64_t ns);
extern void (*hook_netpoll_break)(void);
extern void (*hook_sysmon_start)(void);
void gc_parallel_enable(void);
void sched_multi(void);  // first goroutine beyond main: sysmon and parallel GC hooks

// ---- Timers (timer.c) ----

// Run due timers. Returns the next deadline or -1. Called on g0 with a P.
int64_t timers_check(int64_t now);
int64_t timers_next(void);
void timers_scan_roots(void (*scan)(uintptr_t lo, uintptr_t hi));
extern _Atomic int64_t timer_next_when;  // INT64_MAX when no timers
// Internal timers (not GC memory). fn runs inside timers_check on whichever
// M checks timers: it must be short and only take spin locks or rt_ready.
rt_timer *itimer_new(void);
void itimer_start(rt_timer *t, int64_t when, void (*fn)(void *), void *arg);
bool itimer_stop(rt_timer *t);  // true if stopped before firing
// Called by timer code after adding a timer that fires at when.
void sched_timer_added(int64_t when);

// ---- Regions (region.c) ----
void regions_scan_roots(void (*scan)(uintptr_t lo, uintptr_t hi));
void regions_trim(void);

// ---- Memory (malloc.c, gc.c) ----

void malloc_init(void);
void mcache_flush_all(void);
mcache *mcache_new(void);
void mcache_free(mcache *c);
void gc_init(void);
void gc_scan_range(uintptr_t lo, uintptr_t hi);
// Called by the allocator slow path when the heap reaches the trigger.
void gc_maybe_start(void);
extern int64_t rt_gcstress;  // collect every N allocations, 0 off

// pcln.c: stack maps of the running binary (pc table version 4).
bool pcln_has_stackmaps(void);
uint32_t pcln_stackmap(uintptr_t pc, const uint8_t **bits);
uint32_t pcln_frameinfo(uintptr_t pc, const uint8_t **bits, rt_saved_reg *saved, uint32_t *nsaved,
                        const uint8_t **cbits, uint32_t *cn);
// MARMOT_STACKMAPS_CHECK (sched.c records, gc.c reports).
typedef struct {
  uintptr_t val, pc, fpoff;
  uint8_t rule;  // 1: not in the frame's map, 2: in a save area skipped by the caller's map
} sm_excl;
// The goroutines' slot values, world stopped (sched.c).
void sched_each_slot(void (*f)(void *v));
// World stopped: some running thread stopped by signal, not at a call.
bool sched_any_sigstop(void);
extern bool sm_check;
extern bool sm_poison;
extern sm_excl *sm_ex;
extern uint32_t sm_nex;

#pragma GCC visibility pop


#if RT_RACE
// Race builds (race.c): the heap arena lies where TSan's Go mapping wants it,
// 0xc000000000 on linux/amd64. At the end of the header: declarations earlier
// would shift the source offsets that inline assembly records in the bitcode.
void *os_reserve_at(uintptr_t addr, uintptr_t n);
void race_init(void);
void race_go_start(rt_g *child, void *pc);
void race_go_end(rt_g *g);
void race_malloc(void *p, uintptr_t size, void *pc);
void race_free(void *p, uintptr_t size);
int race_fini(void);
#endif

#if !RT_OS_WASI
// rt_write_full writes all n bytes of p to fd (io.c). It loops on short
// counts and EINTR. On EAGAIN, a full non-blocking pipe, it waits with poll
// for the fd to take more, and gives up after 10 s without progress so that
// a crash report never hangs on a reader that stopped. It returns the bytes
// written, or -errno when the first write failed. Async-signal-safe: write
// and poll only, no locks.
intptr_t rt_write_full(int fd, const void *p, uintptr_t n);
#endif

#endif
