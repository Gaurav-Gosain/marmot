// arch_wasm32.c: contexts (goroutine switching) on wasm32 with Asyncify,
// or with JSPI in the wasip1-wasm-jspi library (RT_WASM_JSPI, below).
//
// WebAssembly has no way to switch stacks: the call stack of the engine
// is not memory. Binaryen's Asyncify pass (wasm-opt --asyncify, run at
// link time) rewrites the program so that a call chain can unwind into a
// buffer and later rewind from it. A context is such a buffer plus a
// shadow stack (the part of the C stack in linear memory, whose pointer is
// the __stack_pointer global).
//
// Every context runs on top of ctx_run, the base of the engine's stack.
// rt_ctx_switch records where the next context is, saves the shadow stack
// pointer and starts an unwind: the frames of the current context save
// their locals in its buffer and return, down to ctx_run. ctx_run then
// rewinds the next context: it calls that context's entry function again,
// and the frames restore their locals from the buffer, back to the point
// where that context switched away.
//
// Link flags (wasm-opt), as the driver and the tests use them, before any
// optimization pass (an optimizer may inline ctx_run first):
//   --asyncify --pass-arg=asyncify-imports@asyncify.start_unwind
//   --pass-arg=asyncify-removelist@ctx_run
// Only calls that may reach rt_ctx_switch (direct, or through an indirect
// call) are instrumented.
//
// The stack of a goroutine [lo, hi) holds the context near its top and
// the shadow stack below it, all the way down. An unwind writes into one
// shared scratch buffer (SCRATCH, 4 MiB, os_map'd on first use), which
// the context then copies into an unwind buffer of its own, sized to fit
// (a power of two from 256 bytes, kept and reused while the stack is, so a
// switch allocates nothing in the steady state). Before, the buffer was
// the upper half of the 64 KiB stack: a goroutine about 2000 calls deep
// filled it, and Asyncify trapped with no message
// (tests/run/audit/probe_esc_deep_recursion: the collector unwinds the
// goroutine that allocates, to scan it). The scratch is larger than the
// engines' own call stacks (node about 1 MB, wasmtime 512 KiB), so the
// engine's stack overflow, with the engine's message, comes first. The
// saved stack pointer points to a word holding the context, below
// everything that is live. A conservative scan reads the shadow stack
// [saved sp, context) and the part of the unwind buffer that the last
// unwind wrote, [start, top) (rt_ctx_scan_wasm).
//
// The stack limit: WASI has no guard pages, so a frame below the bottom of
// the stack would overwrite the memory there. The wasm global
// __marmot_stack_limit holds the lowest stack pointer the running context
// allows: the bottom of its shadow stack plus RT_WASM_STACK_MARGIN. Every
// compiled function with a frame compares its stack pointer with it after
// its prologue and calls rt_stack_overflow below it (the backend,
// WasmStackCheck.cpp). Each switch to another stack sets the global first.
// The margin holds the frames that have no check: leaves with small frames
// (at most 512 bytes) and, in dev builds, the C runtime's.

#include "internal.h"

#if RT_ARCH_WASM32

#define RT_WASM_STACK_MARGIN ((uintptr_t)4 << 10)

__asm__(".globl __marmot_stack_limit\n.globaltype __marmot_stack_limit, i32\n__marmot_stack_limit:\n");

__attribute__((unused)) static inline uintptr_t get_limit(void) {
  uintptr_t v;
  __asm__ volatile("global.get __marmot_stack_limit\n\tlocal.set %0" : "=r"(v));
  return v;
}

static inline void set_limit(uintptr_t v) {
  __asm__ volatile("local.get %0\n\tglobal.set __marmot_stack_limit" ::"r"(v));
}

// The limit of a stack [lo, ...).
static inline uintptr_t limit_of(uintptr_t lo) { return lo + RT_WASM_STACK_MARGIN; }

// The bottom of the program's own stack (wasm-ld).
extern char __stack_low[];

// ---- the collector's stack ----
//
// A collection runs on a stack of its own, as gc runs it on the system
// stack: the collector's call chain is the deepest in the runtime, and it
// would otherwise have to fit in the margin of the goroutine that
// allocated (the C runtime has no stack checks). The stack comes from
// os_map, outside the data segment, so the collector's stale frames are
// never scanned as roots. A collection does not switch goroutines; a
// switch while gc_stack_on is set throws (rt_ctx_switch), since the
// goroutine would resume on the collector's stack.
// make stack-depth checks the depth of each chain (test/wasm/stackdepth.mjs).
#define GC_STACK ((uintptr_t)16 << 10)
RT_NOTPTR static uintptr_t gc_stack_lo;
RT_DATA static bool gc_stack_on;

void rt_wasm_gc_stack(void (*fn)(void *), void *arg);

#if !RT_WASM_JSPI

#define ASYNCIFY(name) __attribute__((import_module("asyncify"), import_name(#name)))
ASYNCIFY(start_unwind) void asyncify_start_unwind(void *data);
ASYNCIFY(stop_unwind) void asyncify_stop_unwind(void);
ASYNCIFY(start_rewind) void asyncify_start_rewind(void *data);
ASYNCIFY(stop_rewind) void asyncify_stop_rewind(void);

typedef struct wctx {
  uintptr_t cur, end;  // Asyncify's data: next free byte and end of the buffer (first)
  uintptr_t start;     // start of the unwind buffer (buf, or the scratch while unwinding)
  uintptr_t top;       // end of what the last unwind wrote
  void *sp;            // shadow stack pointer to resume with
  void (*fn)(void *);  // entry, called again to rewind
  void *arg;
  uint32_t started;
  uint32_t magic;      // WCTX_MAGIC: buf and cap are this stack's
  uintptr_t limit;     // the stack limit while it runs
  uintptr_t buf, cap;  // the unwind buffer (0: none yet) and its size class
} wctx;

#define WCTX_MAGIC 0x6d775831u

// The context of the stack [lo, hi): below the stack cache's link word at
// hi - 16 (sched.c stack_link), so a cached stack keeps its buffer.
static wctx *ctx_at(uintptr_t hi) { return (wctx *)((hi - 16 - sizeof(wctx)) & ~(uintptr_t)15); }

// ---- unwind buffers ----
#define SCRATCH ((uintptr_t)4 << 20)
#define BUF_MIN_SHIFT 8  // 256 bytes
#define BUF_CLASSES 15   // up to 4 MiB
RT_NOTPTR static uintptr_t scratch_lo;
RT_NOTPTR static fixalloc buf_alloc[BUF_CLASSES];  // runtime memory (persistent_alloc), not the heap

static uintptr_t scratch(void) {
  if (!scratch_lo) {
    uint8_t *p = os_map(SCRATCH);
    if (!p) rt_throw("wasm: out of memory for the unwind scratch buffer");
    scratch_lo = (uintptr_t)p;
  }
  return scratch_lo;
}

static int buf_class(uintptr_t n) {
  int k = 0;
  while (((uintptr_t)1 << (BUF_MIN_SHIFT + k)) < n) k++;
  return k;
}

static void buf_free(wctx *c) {
  if (!c->buf) return;
  fixalloc_free(&buf_alloc[buf_class(c->cap)], (void *)c->buf);
  c->buf = c->cap = 0;
}

// Copy what the last unwind wrote to the scratch into c's own buffer.
static void unwind_keep(wctx *c) {
  uintptr_t n = c->cur - scratch_lo;
  if (n > c->cap) {
    int k = buf_class(n);
    if (k >= BUF_CLASSES) rt_throw("wasm: unwind buffer over 4 MiB");
    buf_free(c);
    fixalloc *f = &buf_alloc[k];
    if (!f->size) fixalloc_init(f, (uintptr_t)1 << (BUF_MIN_SHIFT + k));
    c->buf = (uintptr_t)fixalloc_alloc(f);
    c->cap = (uintptr_t)1 << (BUF_MIN_SHIFT + k);
  }
  __builtin_memcpy((void *)c->buf, (void *)scratch_lo, n);
  c->start = c->buf;
  c->top = c->cur = c->buf + n;  // a rewind reads back down from cur
  c->end = c->buf + c->cap;
}

// The stack [lo, hi) goes back to the system (sched.c): its context's
// buffer goes back to the free lists.
void rt_ctx_release_wasm(uintptr_t lo, uintptr_t hi) {
  wctx *c = ctx_at(hi);
  if (c->magic == WCTX_MAGIC) buf_free(c);
  c->magic = 0;
}

RT_ROOT static wctx *cur;    // running
RT_ROOT static wctx *next;   // to run after the unwind in progress
RT_DATA static uint32_t rewinding;

// The shadow stack pointer, a wasm global the linker defines.
__asm__(".globaltype __stack_pointer, i32");

static inline void *get_sp(void) {
  void *sp;
  __asm__ volatile("global.get __stack_pointer\n\tlocal.set %0" : "=r"(sp));
  return sp;
}

static inline void set_sp(void *sp) {
  __asm__ volatile("local.get %0\n\tglobal.set __stack_pointer" ::"r"(sp));
}

// The saved stack pointer: a word below sp holding the context (the
// context resumes with sp). Only ctx_run runs on that stack before the
// switch back, and it uses no shadow stack.
static void *saved_sp(wctx *c, void *sp) {
  wctx **slot = (wctx **)(((uintptr_t)sp - 16) & ~(uintptr_t)15);
  *slot = c;
  c->sp = sp;
  return slot;
}

static wctx *ctx_of(void *saved) { return *(wctx **)saved; }

void *rt_ctx_init_wasm(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg) {
  wctx *c = ctx_at(hi);
  if (c->magic != WCTX_MAGIC) c->buf = c->cap = 0;  // a new stack (a reused one keeps its buffer)
  c->magic = WCTX_MAGIC;
  c->start = c->cur = c->top = c->buf;
  c->end = c->buf + c->cap;
  c->fn = fn;
  c->arg = arg;
  c->started = 0;
  c->limit = limit_of(lo);
  return saved_sp(c, (void *)c);
}

// The parts of the stack [lo, hi) that a conservative scan reads, for a
// context saved at sp: the shadow stack [sp, context) and the part of its
// unwind buffer that the last unwind wrote, [start, top). The rest of the
// buffer, [top, end), holds stale words of earlier unwinds or of an
// earlier goroutine on the same stack. A stack that holds no context made
// by rt_ctx_init_wasm at its top is read whole.
void rt_ctx_scan_wasm(uintptr_t sp, uintptr_t lo, uintptr_t hi, void (*scan)(uintptr_t lo, uintptr_t hi)) {
  wctx *c = ctx_at(hi);
  if (c->magic != WCTX_MAGIC || sp < lo || sp > (uintptr_t)c) {
    scan(sp, hi);
    return;
  }
  scan(sp, (uintptr_t)c);
  if (c->buf && c->start == c->buf && c->top >= c->start && c->top <= c->buf + c->cap) scan(c->start, c->top);
}

// Other targets get only the top; on wasm every caller knows the bottom
// (sched.c calls rt_ctx_init_wasm).
void *rt_ctx_init(void *top, void (*fn)(void *), void *arg) {
  rt_throw("rt_ctx_init on wasm needs the stack bottom");
}

// Unwind the current context (its c->sp set) to ctx_run, which then runs
// to.
static NOINLINE void unwind_to(wctx *to) {
  wctx *c = cur;
  c->start = c->cur = scratch();
  c->end = scratch_lo + SCRATCH;
  next = to;
  asyncify_start_unwind(c);
}

NOINLINE void rt_ctx_switch(void **save, void *to) {
  if (rewinding) {  // resumed
    rewinding = 0;
    asyncify_stop_rewind();
    return;
  }
  if (UNLIKELY(gc_stack_on)) rt_throw("wasm: a goroutine switch on the collector's stack");
  *save = saved_sp(cur, get_sp());
  unwind_to(ctx_of(to));
}

// Unwind and rewind the current context, so that the locals of every frame
// are in its buffer, above the returned pointer, for a conservative scan.
// The pointer is the caller's stack pointer (this function has no shadow
// frame), as on the other targets: memory below it belongs to the frames
// the caller calls next, and the collector's frames change while it marks.
NOINLINE void *rt_spill_regs(void *buf) {
  if (rewinding) {
    rewinding = 0;
    asyncify_stop_rewind();
    return get_sp();
  }
  if (UNLIKELY(gc_stack_on)) rt_throw("wasm: an unwind on the collector's stack");
  saved_sp(cur, get_sp());
  unwind_to(cur);
  return NULL;  // unwinding: not seen
}

// The base of the engine's stack (not instrumented). Runs c, then whatever
// each unwind names, for ever: an entry function never returns.
NOINLINE NORETURN void ctx_run(wctx *c) {
  for (;;) {
    cur = c;
    set_limit(c->limit);
    set_sp(c->sp);
    if (c->started) {
      rewinding = 1;
      asyncify_start_rewind(c);
    }
    c->started = 1;
    c->fn(c->arg);
    asyncify_stop_unwind();
    // The scan reads [start, top) of c's own buffer: what this unwind
    // wrote, nothing an earlier, deeper one left.
    unwind_keep(c);
    c = next;
  }
}

#else // RT_WASM_JSPI

// ---- JSPI (RT_WASM_JSPI=1, the wasip1-wasm-jspi library) ----
//
// With JavaScript Promise Integration the engine switches stacks: every
// goroutine runs on a stack of its own, entered through the export
// marmot_gorun, which the host wraps with WebAssembly.promising. A switch is
// a call to the import marmot.switch(from, to), which the host wraps with
// WebAssembly.Suspending: it suspends the calling stack (from) and starts or
// resumes to. The program's _start must be wrapped with promising too (the
// scheduler and the main goroutine run on its stack). No Asyncify pass.
//
// Host contract (test/wasm/jspi.mjs has one):
//   switch(from, to, fresh): remember how to resume from; if fresh, drop
//     any stack held for to and call marmot_gorun(to) on a new one, else
//     resume to's stack; return a promise that settles when some stack
//     switches back to from.
//   marmot_gorun(ctx) never returns: a goroutine's entry ends in a switch.
//
// Engine stacks are pooled: a new engine stack costs about 10 us, a
// switch well under 1. When a goroutine exits (REQ_EXIT), its engine stack
// suspends under its estack record, not its context, and waits in a pool.
// A goroutine that has not run yet takes a pooled stack when there is one:
// the stack resumes in the exit switch and longjmps to its loop
// (jspi_gorun_loop), which runs the new context. The longjmp unwinds the
// frames of the exited goroutine; their handlers test only the target
// buffer (in the estack), so they read none of the shadow stack memory,
// which may be another goroutine's by then.
//
// The suspended stacks are invisible to a scan, so every pointer that is
// live across a call must be in linear memory: the program is linked, then
// rewritten with wasm-opt --spill-pointers (each frame stores its pointer
// locals to its shadow stack frame before a call). The collector scans each
// goroutine's shadow stack [saved sp, hi), as with Asyncify, minus the
// buffer: the whole stack is shadow stack.

struct estack;
NORETURN void __wasm_longjmp(void *env, int32_t val);
// src/jspi_wasm32.c: setjmp(jb), then run(); run never returns.
void jspi_gorun_loop(void *jb, void (*run)(void));

typedef struct wctx {
  void *sp;            // shadow stack pointer to resume with
  void (*fn)(void *);  // entry
  void *arg;
  uint32_t started;    // 0 until an engine stack runs it
  struct estack *es;   // the engine stack it runs on (NULL: _start's)
  uintptr_t limit;     // the stack limit while it runs
} wctx;

// One engine stack entered through marmot_gorun. Never freed: there are at
// most as many as goroutines ever ran at once.
typedef struct estack {
  void *jb[4];                 // jspi_gorun_loop's setjmp buffer
  wctx *next;                  // the context to run next on this stack
  struct estack *link;         // pool
  uint8_t frame[256];          // jspi_gorun_loop's shadow stack frame
} estack;

#define ESTACK_POOL_MAX 256
RT_ROOT static estack *es_pool;
RT_DATA static int32_t es_npool;
RT_ROOT static estack *es_run;  // the engine stack whose loop runs its next context
RT_ROOT static wctx *cur;       // running

// fresh: to has not run yet. A context at the address of an exited
// goroutine's (stacks are reused) is a new one, and the host drops the old
// suspended stack.
__attribute__((import_module("marmot"), import_name("switch"))) void jspi_switch(wctx *from, wctx *to, uint32_t fresh);

__asm__(".globaltype __stack_pointer, i32");

static inline void *get_sp(void) {
  void *sp;
  __asm__ volatile("global.get __stack_pointer\n\tlocal.set %0" : "=r"(sp));
  return sp;
}

static inline void set_sp(void *sp) {
  __asm__ volatile("local.get %0\n\tglobal.set __stack_pointer" ::"r"(sp));
}

// As with Asyncify: a word below sp holds the context.
static void *saved_sp(wctx *c, void *sp) {
  wctx **slot = (wctx **)(((uintptr_t)sp - 16) & ~(uintptr_t)15);
  *slot = c;
  c->sp = sp;
  return slot;
}

static wctx *ctx_of(void *saved) { return *(wctx **)saved; }

void *rt_ctx_init_wasm(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg) {
  wctx *c = (wctx *)((hi - sizeof(wctx)) & ~(uintptr_t)15);
  c->fn = fn;
  c->arg = arg;
  c->started = 0;
  c->es = NULL;
  c->limit = limit_of(lo);
  return saved_sp(c, (void *)((uintptr_t)c & ~(uintptr_t)15));
}

// The whole stack is shadow stack.
void rt_ctx_scan_wasm(uintptr_t sp, uintptr_t lo, uintptr_t hi, void (*scan)(uintptr_t lo, uintptr_t hi)) {
  scan(sp, hi);
}

void *rt_ctx_init(void *top, void (*fn)(void *), void *arg) {
  rt_throw("rt_ctx_init on wasm needs the stack bottom");
}

// Suspend the current engine stack under key and run t: resume it, or
// start it on a pooled engine stack, or on a new one. exiting, when not
// NULL, joins the pool once a pooled stack has been taken for t.
static void run_ctx(wctx *key, wctx *t, estack *exiting) {
  uint32_t fresh = 0;
  wctx *to = t;
  if (!t->started) {
    t->started = 1;
    estack *es = es_pool;
    if (es) {
      es_pool = es->link;
      es_npool--;
      to = (wctx *)es;  // resumed in the exit switch below
    } else {
      es = persistent_alloc(sizeof(estack), 16);
      fresh = 1;  // the host calls marmot_gorun(t)
    }
    es->next = t;
    t->es = es;
  }
  if (exiting) {
    exiting->link = es_pool;
    es_pool = exiting;
    es_npool++;
  }
  jspi_switch(key, to, fresh);
}

NOINLINE void rt_ctx_switch(void **save, void *to) {
  if (UNLIKELY(gc_stack_on)) rt_throw("wasm: a goroutine switch on the collector's stack");
  wctx *c = cur;
  void *slot = saved_sp(c, get_sp());
  *save = slot;
  // What runs on this engine stack until it suspends (the host's start of
  // another stack's marmot_gorun) allocates below the slot.
  set_sp(slot);
  wctx *t = ctx_of(to);
  estack *es = c->es;
  if (es && getm()->req == REQ_EXIT && es_npool < ESTACK_POOL_MAX) {
    // c is done: its engine stack waits in the pool under es.
    c->es = NULL;
    run_ctx((wctx *)es, t, es);
    // Taken for a new context: back to the loop of this stack.
    set_limit((uintptr_t)es->frame);
    es_run = es;
    __wasm_longjmp(es->jb, 1);
  }
  run_ctx(c, t, NULL);
  // Resumed: other stacks ran and moved the stack pointer and the limit.
  cur = c;
  set_limit(c->limit);
  set_sp(c->sp);
}

// The body of the loop of engine stack es_run: run its next context.
static NORETURN void gorun_next(void) {
  wctx *c = es_run->next;
  cur = c;
  set_limit(c->limit);
  set_sp(c->sp);
  c->fn(c->arg);
  rt_throw("goroutine entry returned");
}

// A new engine stack for c (the host calls it, wrapped with promising).
// Nothing is live across the call, so --spill-pointers gives it no frame on
// the stack it was entered from. The loop's shadow frame is es->frame:
// goroutine stacks are reused when their goroutines exit, the loop stays.
__attribute__((export_name("marmot_gorun"))) NORETURN void marmot_gorun(wctx *c) {
  estack *es = c->es;
  es_run = es;
  set_limit((uintptr_t)es->frame);
  set_sp(es->frame + sizeof es->frame);
  jspi_gorun_loop(es->jb, gorun_next);
  rt_throw("goroutine loop returned");
}

// The pointers of every frame are on the shadow stack already
// (--spill-pointers), above the caller's stack pointer, which is returned
// (see the Asyncify version).
NOINLINE void *rt_spill_regs(void *buf) { return get_sp(); }

#endif // RT_WASM_JSPI

// ---- stack overflow ----
//
// A compiled function whose frame passed the limit calls rt_stack_overflow
// after its prologue. Its frame lies anywhere below the limit, so the
// report runs on a stack of its own. rt_stack_overflow has no frame (the
// backend gives it no check, and the drivers keep it out of Asyncify's
// rewrite): it reads the stack pointer and moves to that stack before
// anything else.

RT_DATA static uint8_t overflow_stack[16 << 10] __attribute__((aligned(16)));

NOINLINE NORETURN void rt_stack_overflow_report(uintptr_t sp);  // sched.c

RT_API NOINLINE NORETURN void rt_stack_overflow(void) {
  uintptr_t sp = (uintptr_t)get_sp();
  set_limit(0);
  set_sp(overflow_stack + sizeof overflow_stack);
  rt_stack_overflow_report(sp);
}

// gc_collect's switch to the collector's stack (above). fn runs with the
// stack pointer at the top of that stack and the limit at its bottom plus
// the margin; both come back after it. The pointers live across the call
// are wasm locals, and with JSPI's --spill-pointers in this function's
// frame on the goroutine's stack, which the switch does not touch.
NOINLINE void rt_wasm_gc_stack(void (*fn)(void *), void *arg) {
  if (UNLIKELY(gc_stack_on)) rt_throw("wasm: a collection started on the collector's stack");
  if (!gc_stack_lo) {
    uint8_t *p = os_map(GC_STACK);
    if (!p) rt_throw("wasm: out of memory for the collector's stack");
    gc_stack_lo = ((uintptr_t)p + 15) & ~(uintptr_t)15;
  }
  void *sp = get_sp();
  uintptr_t limit = get_limit();
  gc_stack_on = true;
  set_limit(limit_of(gc_stack_lo));
  set_sp((void *)((gc_stack_lo + GC_STACK - 16) & ~(uintptr_t)15));
  fn(arg);
  set_sp(sp);
  set_limit(limit);
  gc_stack_on = false;
}

// ---- setjmp and longjmp (defer frames, panics) ----
//
// The compiler lowers setjmp with wasm exceptions (llc -wasm-enable-sjlj,
// legacy encoding: wasm-opt's Asyncify does not take the new one yet): a
// function that calls setjmp catches the __c_longjmp exception, and these
// helpers (as in wasi-libc) record and test which setjmp call a buffer
// belongs to. rt_setjmp is that setjmp on wasm (rt.h).

__asm__(".globl __c_longjmp\n.tagtype __c_longjmp i32\n__c_longjmp:\n");

typedef struct {
  void *fid;  // the setjmp caller's invocation
  uint32_t label;
} jmp_env;

typedef struct {
  jmp_env *env;
  int32_t val;
} jmp_arg;

RT_API void __wasm_setjmp(void *env, uint32_t label, void *fid) {
  jmp_env *e = env;
  e->fid = fid;
  e->label = label;
}

RT_API uint32_t __wasm_setjmp_test(void *env, void *fid) {
  jmp_env *e = env;
  return e->fid == fid ? e->label : 0;
}

__attribute__((target("exception-handling"))) RT_API NORETURN void __wasm_longjmp(void *env, int32_t val) {
  RT_NOTPTR static jmp_arg arg;  // one thread; read by the catch at once (a jmp_buf on the C stack)
  arg.env = env;
  arg.val = val ? val : 1;
  __builtin_wasm_throw(1, &arg);
  __builtin_unreachable();
}

RT_API void rt_longjmp(void *buf, int32_t val) { __wasm_longjmp(buf, val); }

#if !RT_WASM_JSPI

// The first context: the program's own stack (the scheduler runs on it as
// m0's g0). Its unwind buffer comes from the free lists at its first
// unwind, as a goroutine's does.
RT_ROOT static wctx main_ctx;

void rt_ctx_start(void (*fn)(void *), void *arg) {
  main_ctx.limit = limit_of((uintptr_t)__stack_low);
  saved_sp(&main_ctx, get_sp());
  main_ctx.fn = fn;
  main_ctx.arg = arg;
  ctx_run(&main_ctx);
}

// ---- entries from the host (wasmhost.c) ----
//
// A call from the host into Go (a //go:wasmexport function, or a reactor's
// _initialize) runs contexts on top of ctx_run_host, which takes ctx_run's
// place as the base of the engine's stack for that call. It runs contexts
// as ctx_run does, from c, and returns when an unwind names no next
// context (rt_ctx_host_return: the scheduler hands control back to the
// host) or when target, a context made for a nested call
// (rt_ctx_host_nested), finishes its entry. The driver keeps ctx_run_host
// out of Asyncify's rewrite, as ctx_run. Nothing here is reached from a
// program without exports, so wasm-ld drops it there.

RT_ROOT static wctx *host_done;  // the nested call context whose entry returned

NOINLINE void ctx_run_host(wctx *c, wctx *target) {
  for (;;) {
    cur = c;
    set_limit(c->limit);
    set_sp(c->sp);
    if (c->started) {
      rewinding = 1;
      asyncify_start_rewind(c);
    }
    c->started = 1;
    c->fn(c->arg);
    if (host_done) {
      // A normal return, not an unwind: a nested call finished.
      if (host_done != target) rt_throw("wasm: a host call returned while a later host call still runs");
      host_done = NULL;
      return;
    }
    asyncify_stop_unwind();
    unwind_keep(c);  // as in ctx_run
    c = next;
    if (!c) return;
  }
}

// Run the context saved at saved (and whatever it switches to) for the
// host, then restore the state of the code that called the host.
void rt_ctx_host_run(void *saved, void *target) {
  wctx *c0 = cur, *n0 = next;
  void *sp = get_sp();
  uintptr_t limit = get_limit();
  ctx_run_host(ctx_of(saved), target);
  cur = c0;
  next = n0;
  set_sp(sp);
  set_limit(limit);
}

// Save the current context (g0) at *save and return to the host: the
// unwind ends ctx_run_host. Returns when rt_ctx_host_run resumes it.
NOINLINE void rt_ctx_host_return(void **save) {
  if (rewinding) {  // resumed
    rewinding = 0;
    asyncify_stop_rewind();
    return;
  }
  *save = saved_sp(cur, get_sp());
  unwind_to(NULL);
}

// A context for a host call made while Go runs (the host called an export
// from inside an import): it runs fn(arg) on the stack [lo, hi), which
// wasmhost.c gives each such call. Returns the saved pointer for
// rt_ctx_host_run; the entry must end with rt_ctx_host_done.
void *rt_ctx_host_nested(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg) {
  return rt_ctx_init_wasm(lo, hi, fn, arg);
}

void rt_ctx_host_done(void) { host_done = cur; }

// The first context of a reactor (_initialize): as rt_ctx_start, on the
// stack [lo, hi), and back to the host when the scheduler hands control
// back. The host's own stack stays for the frames of later calls from the
// host.
void rt_ctx_start_host(void (*fn)(void *), void *arg, uintptr_t lo, uintptr_t hi) {
  wctx *c0 = cur, *n0 = next;
  void *sp = get_sp();
  uintptr_t limit = get_limit();
  main_ctx.limit = limit_of(lo);
  saved_sp(&main_ctx, (void *)hi);
  main_ctx.fn = fn;
  main_ctx.arg = arg;
  ctx_run_host(&main_ctx, NULL);
  cur = c0;
  next = n0;
  set_sp(sp);
  set_limit(limit);
}

#else

// The first context: the program's own stack, _start's.
RT_ROOT static wctx main_ctx;

void rt_ctx_start(void (*fn)(void *), void *arg) {
  main_ctx.limit = limit_of((uintptr_t)__stack_low);
  set_limit(main_ctx.limit);
  saved_sp(&main_ctx, get_sp());
  main_ctx.fn = fn;
  main_ctx.arg = arg;
  main_ctx.started = 1;
  cur = &main_ctx;
  fn(arg);
  rt_throw("main context entry returned");
}

#endif

// rt_cword_trap stops the program when Go code passes a C runtime function
// an int, uint or uintptr that does not fit in 32 bits (the wrapper of
// codegen's cWordWrapper checks it). Cut to 32 bits, such a value is wrong:
// a size of 4 GiB or more made rt_alloc return a smaller object.
NORETURN void rt_cword_trap(void) {
  rt_throw("a value passed to the C runtime does not fit in 32 bits");
}

#endif
