// The sweep a concurrent cycle leaves for after its second stop (gc.c,
// sweep_defer): while it waits (gc_sweep_hold keeps it from starting),
// allocations of a size class sweep that class's spans and reuse their free
// objects, so the heap takes no new span; runtime.GC and ReadMemStats wait
// for the sweep to end; finalizers queued by the cycle run once; the live
// objects stay intact.
// expect-stdout: ok
// env: MARMOT_GC_CONC=1 MARMOT_GC_VERIFY=1 GOMAXPROCS=4
// tsan: skip (the mark reads objects that goroutines write, by design)
// timeout: 120
// wasm: skip (threads)
#include <stdatomic.h>
#include "rtest.h"

const uint8_t rt_wb_kind = RT_WB_FLAG;

extern _Atomic int32_t gc_sweep_hold;
extern _Atomic _Bool sweep_deferred;
extern _Atomic uint64_t heap_live;
extern _Atomic uint64_t heap_inuse, heap_sys;

#define NLIVE 10000
#define OBJ 64
#define MAGIC ((uintptr_t)0x5eed0b5e5eed0b5eull)
static uintptr_t *live[NLIVE];  // global: a root
static uintptr_t *reach[10];    // reachable objects with finalizers
static _Atomic int stop, c_done, d_done, fin_dead, fin_reach;
static _Atomic _Bool d_deferred;
static rt_memstats st;
static void *volatile sink;

static void fin(void *obj) {
  uintptr_t *o = obj;
  CHECK(o[0] == MAGIC);  // not reused while its finalizer runs
  if (o[1] == 1) atomic_fetch_add(&fin_dead, 1); else atomic_fetch_add(&fin_reach, 1);
}

__attribute__((noinline)) static void setup(void) {
  for (int i = 0; i < NLIVE; i++) {
    uintptr_t *o = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);
    o[0] = MAGIC;
    o[1] = (uintptr_t)i;
    rt_wb((void **)&live[i], o);
    live[i] = o;
  }
  for (int i = 0; i < 20; i++) {  // 10 garbage, 10 reachable
    uintptr_t *o = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);
    o[0] = MAGIC;
    o[1] = i < 10 ? 1 : 2;
    rt_gc_set_finalizer(o, fin);
    if (i >= 10) {
      rt_wb((void **)&reach[i - 10], o);
      reach[i - 10] = (uintptr_t *)o;
    }
  }
}

static void garbage(void *arg) {  // allocates until a cycle starts here, then waits in it
  (void)arg;
  while (!atomic_load(&stop)) sink = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);
}

static void forced(void *arg) {
  (void)arg;
  rt_gc_collect();
  atomic_store(&c_done, 1);
}

static void stats(void *arg) {
  (void)arg;
  rt_gc_stats(&st);
  atomic_store(&d_deferred, atomic_load(&sweep_deferred));
  atomic_store(&d_done, 1);
}

void marmot_main(void) {
  void (*volatile setup_p)(void) = setup;
  setup_p();
  atomic_store(&gc_sweep_hold, 1);
  rt_go(garbage, 0);
  int64_t deadline = rt_nanotime() + 60 * (int64_t)1000000000;
  while (!atomic_load(&sweep_deferred)) {
    rt_sleep(100000);
    CHECK(rt_nanotime() < deadline);
  }
  // The cycle's second stop is over and nothing is swept. Allocate half of
  // its garbage again: every object must come from the unswept spans.
  uint64_t inuse0 = heap_inuse, sys0 = heap_sys, hl = atomic_load(&heap_live);
  uint64_t lb = (uint64_t)(NLIVE + 20) * OBJ;
  CHECK(hl > lb + (512u << 10));
  for (uint64_t n = (hl - lb) / 2 / OBJ; n > 0; n--) sink = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);
  CHECK(heap_inuse <= inuse0);
  CHECK(heap_sys == sys0);
  // runtime.GC and ReadMemStats wait for the sweep.
  rt_go(forced, 0);
  rt_go(stats, 0);
  rt_sleep(50000000);
  CHECK(!atomic_load(&c_done) && !atomic_load(&d_done));
  atomic_store(&stop, 1);
  atomic_store(&gc_sweep_hold, 0);
  while (!atomic_load(&c_done) || !atomic_load(&d_done)) {
    rt_sleep(100000);
    CHECK(rt_nanotime() < deadline);
  }
  CHECK(!atomic_load(&d_deferred));
  CHECK(st.heap_alloc < hl);
  // The garbage objects with finalizers run them once; the reachable ones not.
  for (int round = 0; round < 50 && atomic_load(&fin_dead) < 10; round++) {
    rt_gc_collect();
    rt_sleep(1000000);
  }
  CHECK(atomic_load(&fin_dead) == 10);
  CHECK(atomic_load(&fin_reach) == 0);
  for (int i = 0; i < NLIVE; i++) CHECK(live[i][0] == MAGIC && live[i][1] == (uintptr_t)i);
  for (int i = 0; i < 10; i++) CHECK(reach[i][0] == MAGIC);
  out("ok\n");
}
