// A C thread's goroutine keeps its rt_gslot value between callbacks: the
// thread reuses the goroutine structure, so the slot stays a GC root while
// the goroutine is dead (the Go runtime's g and its sudog cache live there).
// expect-stdout: ok
// wasm: skip (needs libc headers)
#include "rtest.h"
#include <pthread.h>
#include <sched.h>
#include <stdatomic.h>

static int finalized;
static void fin(void *p) { finalized++; }
// The object's address, masked: a plain copy here would keep it alive.
#define MASK ((uintptr_t)0x5a5a5a5a5a5a5a5aull)
static uintptr_t set_x, seen_x;
static _Atomic int phase;

static void *foreign(void *arg) {
  int32_t tok = rt_cgo_callback_enter();
  void *obj = rt_alloc(64, RT_ALLOC_NOSCAN, 0, 0);
  rt_gc_set_finalizer(obj, fin);
  *rt_gslot() = obj;
  set_x = (uintptr_t)obj ^ MASK;
  obj = 0;
  rt_cgo_callback_exit(tok);
  atomic_store(&phase, 1);
  while (atomic_load(&phase) != 2) sched_yield();
  tok = rt_cgo_callback_enter();
  seen_x = (uintptr_t)*rt_gslot() ^ MASK;
  rt_cgo_callback_exit(tok);
  return 0;
}

void marmot_main(void) {
  pthread_t t;
  CHECK(pthread_create(&t, 0, foreign, 0) == 0);
  rt_cgo_enter();
  while (atomic_load(&phase) != 1) sched_yield();
  rt_cgo_exit();
  for (int i = 0; i < 5; i++) {
    rt_gc_collect();
    for (int k = 0; k < 10; k++) rt_gosched();
  }
  CHECK(finalized == 0);  // still referenced from the thread's dead goroutine
  atomic_store(&phase, 2);
  rt_cgo_enter();
  pthread_join(t, 0);
  rt_cgo_exit();
  CHECK(seen_x == set_x);
  out("ok\n");
}
