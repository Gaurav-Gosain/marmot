// wasmhost.c: calls from the wasm host into Go: //go:wasmexport functions
// and the reactor mode of -buildmode=c-shared (_initialize), as gc defines
// them for wasip1 (Go 1.24).
//
// A reactor's _initialize (os_wasi.c) starts the runtime as _start does,
// on a stack of its own, and runs the package initializers on the main
// goroutine; then the main goroutine parks (rt_wasm_reactor_park) and the
// scheduler hands control back to the host (rt_ctx_host_return), instead of
// running main.main. Each exported call then runs on the main goroutine,
// as in gc: the call readies it with the function to run and resumes the
// scheduler; the main goroutine runs the function and parks again, and the
// call returns to the host. Other goroutines run only while the exported
// function waits, and a deadlock inside it is fatal, as gc's checkdead
// says for wasm.
//
// A host may also call an export while Go runs, from inside an import (in
// a program with _start too). The call then runs as the goroutine that
// called the import, on a context of its own below that goroutine's stack
// pointer (rt_ctx_host_nested), until the function returns. The frames of
// that goroutine below the import are on the engine's stack, where a scan
// cannot see their locals, so collections wait until it returns (rt_gc_hold).
//
// Asyncify only: the JSPI library has no calls from the host yet.

#include "internal.h"

#if RT_ARCH_WASM32

void rt_gc_hold(void);
void rt_gc_release(void);

#if !RT_WASM_JSPI

void rt_ctx_host_run(void *saved, void *target);
void rt_ctx_host_return(void **save);
void *rt_ctx_host_nested(uintptr_t lo, void (*fn)(void *), void *arg);
void rt_ctx_host_done(void);

bool rt_wasm_reactor;           // _initialize started the runtime
static bool host_idle;          // reactor: the main goroutine waits for a call
static void (*call_fn)(void *);  // the call the main goroutine runs next
static void *call_arg;

// On g0, with the main goroutine parked: back to the host until the next
// call.
static void host_unlock(void *arg) {
  host_idle = true;
  rt_ctx_host_return(&getm()->g0.sp);
}

// The main goroutine of a reactor, after the package initializers: wait
// for calls from the host and run them.
RT_API void rt_wasm_reactor_park(void) {
  for (;;) {
    rt_park(host_unlock, NULL);
    call_fn(call_arg);
  }
}

typedef struct {
  void (*fn)(void *);
  void *arg;
} host_call;

static void nested_entry(void *a) {
  host_call *h = a;
  h->fn(h->arg);
  rt_ctx_host_done();
}

static NORETURN void not_initialized(void) {
  rt_print("runtime: wasmexport function called before runtime initialization\n");
  rt_print(rt_wasm_reactor ? "\tcall _initialize first\n" : "\tcall _start first\n");
  __builtin_trap();
}

// The body of every //go:wasmexport function (codegen's wasmExportWrapper):
// run fn(arg), Go code that reads its arguments from arg and writes its
// result there, and return when it is done.
RT_API void rt_wasm_export_call(void (*fn)(void *), void *arg) {
  if (!rt_main_g) not_initialized();
  rt_m *m = getm();
  if (rt_wasm_reactor && host_idle) {
    host_idle = false;
    call_fn = fn;
    call_arg = arg;
    rt_ready(rt_main_g);
    rt_ctx_host_run(m->g0.sp, NULL);
    if (!host_idle) rt_throw("wasm: the scheduler returned to the host during a call");
    return;
  }
  rt_g *g = m->curg;
  if (!g) rt_throw("wasmexport function called from the runtime");
  host_call h = {fn, arg};
  rt_gc_hold();
  void *saved = rt_ctx_host_nested(g->stack_lo, nested_entry, &h);
  rt_ctx_host_run(saved, *(void **)saved);
  rt_gc_release();
}

// ---- running until idle (the Workers target) ----
//
// rt_wasm_run_idle blocks the calling goroutine until no goroutine can run:
// every other goroutine waits (for a channel, a timer, or a reply from the
// host that an exported call will deliver later). It then returns the time
// until the next timer in nanoseconds, or -1 when no timer waits. An
// exported function calls it before it returns, so that the host gets
// control back only when Go has nothing left to do, and knows when to call
// again for the timers.
//
// The scheduler finds itself idle in findrunnable's poller path: while a
// goroutine is in rt_wasm_run_idle it counts as a poller waiter, so an idle
// scheduler calls the poller with the time until the next timer instead
// of sleeping or reporting a deadlock. host_poll, the poller hook, readies
// that goroutine and reports it. A poll that must not wait (ns 0) and the
// polls of other programs go to the hook that was there before.

static int32_t (*prev_netpoll)(int64_t ns);
static bool poll_hooked;
static rt_g *idle_g;     // the goroutine in rt_wasm_run_idle
static int64_t idle_ns;  // the time to the next timer when it was readied

static int32_t host_poll(int64_t ns) {
  if (ns == 0 || !idle_g) return prev_netpoll ? prev_netpoll(ns) : 0;
  rt_g *g = idle_g;
  idle_g = NULL;
  idle_ns = ns;
  atomic_fetch_sub(&netpoll_waiters, 1);
  rt_ready(g);
  return 1;
}

RT_API int64_t rt_wasm_run_idle(void) {
  if (!poll_hooked) {
    poll_hooked = true;
    prev_netpoll = hook_netpoll;
    hook_netpoll = host_poll;
  }
  if (idle_g) rt_throw("rt_wasm_run_idle: two goroutines wait for idle");
  idle_g = getm()->curg;
  atomic_fetch_add(&netpoll_waiters, 1);
  rt_park(NULL, NULL);
  return idle_ns;
}

#else  // RT_WASM_JSPI

bool rt_wasm_reactor;

RT_API int64_t rt_wasm_run_idle(void) {
  rt_throw("rt_wasm_run_idle needs the Asyncify runtime on wasm (not the JSPI one)");
}

RT_API void rt_wasm_reactor_park(void) {
  rt_throw("-buildmode=c-shared needs the Asyncify runtime on wasm (not the JSPI one)");
}

RT_API void rt_wasm_export_call(void (*fn)(void *), void *arg) {
  rt_throw("//go:wasmexport needs the Asyncify runtime on wasm (not the JSPI one)");
}

#endif

#endif
