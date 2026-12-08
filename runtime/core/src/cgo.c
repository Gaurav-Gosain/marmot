// cgo.c: entry and exit of C calls from cgo packages (internal/cgo).
//
// A cgo call is a direct native call on the goroutine stack: the stack is
// large and committed on use, so C needs no stack switch. The generated C
// wrapper of each C function brackets the call:
//
//   rt_cgo_enter / rt_cgo_exit: rt_entersyscall and rt_exitsyscall, so a
//   C function that blocks does not hold its P, and m->incgo.
//   rt_cgo_enter_fast / rt_cgo_exit_fast: m->incgo only, for functions that
//   return quickly (libc leaf functions, #cgo noescape plus nocallback).
//   Stop the world still reaches such a call: SIGURG stops the thread at
//   any pc and the GC scans its stack, C frames included, conservatively.
//
// m->incgo counts the C calls the M is in; a fault while it is set is
// fatal, as in gc, instead of a Go panic unwinding through C frames.
// rt_cgo_exit_errno keeps errno in the goroutine before rt_exitsyscall,
// which may resume the goroutine on another thread.

#include "internal.h"

// The M's C call count for runtime.NumCgoCall: only the M's own thread
// writes it, NumCgoCall reads it from others.
#define cgo_count(m) __atomic_store_n(&(m)->ncgocall, (m)->ncgocall + 1, __ATOMIC_RELAXED)

// cgo_mark records the caller of a C call bracket (fatal.c): its frame
// record (the one saved in this function's own) and its return pc.
#if RT_ARCH_WASM32
#define cgo_mark(m) ((void)(m))  // no fatal report and no frame walk on wasm
#else
#define cgo_mark(m)                                                        \
  do {                                                                      \
    (m)->cgo_fp = ((uintptr_t *)__builtin_frame_address(0))[0];             \
    (m)->cgo_pc = (uintptr_t)__builtin_return_address(0);                   \
  } while (0)
#endif

// cgo_note: a C call was made, so C threads may call Go later (checkdead).
#define cgo_note()                                                          \
  do {                                                                      \
    if (UNLIKELY(!atomic_load_explicit(&cgo_called, memory_order_relaxed))) \
      atomic_store_explicit(&cgo_called, true, memory_order_relaxed);       \
  } while (0)

RT_API void rt_cgo_enter(void) {
  SNAP_TAINT("a cgo call");
  cgo_note();
  rt_entersyscall();
  rt_m *m = getm();
  if (m) {
    m->incgo++;
    cgo_count(m);
    cgo_mark(m);
  }
}

RT_API void rt_cgo_exit(void) {
  rt_m *m = getm();
  if (m) m->incgo--;
  rt_exitsyscall();
}

RT_API void rt_cgo_enter_fast(void) {
  SNAP_TAINT("a cgo call");
  cgo_note();
  rt_m *m = getm();
  if (m) {
    m->incgo++;
    cgo_count(m);
    cgo_mark(m);
  }
}

RT_API void rt_cgo_exit_fast(void) {
  rt_m *m = getm();
  if (m) m->incgo--;
}

// The quick bracket with one thread pointer read: the M cannot change
// during a quick call (it never switches goroutines).
RT_API void *rt_cgo_fast_enter(void) {
  SNAP_TAINT("a cgo call");
  cgo_note();
  rt_m *m = getm();
  if (m) {
    m->incgo++;
    cgo_count(m);
    cgo_mark(m);
  }
  return m;
}

RT_API void rt_cgo_fast_exit(void *mp) {
  rt_m *m = mp;
  if (m) m->incgo--;
}

RT_API void rt_cgo_exit_errno(int32_t e) {
  rt_m *m = getm();
  if (m) {
    m->incgo--;
    if (m->curg) m->curg->cgo_errno = e;
  }
  rt_exitsyscall();
}

// runtime.NumCgoCall: the C calls made on every M, as gc counts them.
RT_API int64_t rt_num_cgo_call(void) {
  uint64_t n = 0;
  for (rt_m *m = __atomic_load_n(&sched.allm, __ATOMIC_ACQUIRE); m; m = m->alllink)
    n += __atomic_load_n(&m->ncgocall, __ATOMIC_RELAXED);
  return (int64_t)n;
}

// rt_cgo_errno is errno after the last C call of the goroutine.
RT_API int32_t rt_cgo_errno(void) {
  rt_m *m = getm();
  return m && m->curg ? m->curg->cgo_errno : 0;
}

// rt_cgo_keep keeps a pointer argument of a C call live in the Go frame
// until the call returns: while a goroutine is in a bracketed C call the
// collector scans its stack above the entry point only, not the C frames.
RT_API __attribute__((noinline)) void rt_cgo_keep(void *p) { __asm__ volatile("" ::"r"(p) : "memory"); }
