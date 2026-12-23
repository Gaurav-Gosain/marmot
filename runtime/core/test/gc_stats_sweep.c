// rt_gc_stats (ReadMemStats) waits for a background sweep, so its counts
// belong to one finished cycle. A cycle can reach its sweep after the check
// for one and before rt_gc_stats stops the world: gc_stats_test_point runs
// in that gap and starts such a cycle, with its sweep held. rt_gc_stats must
// not return while that sweep is pending: it would report the new num_gc
// with the old heap_alloc and frees.
// expect-stdout: ok
// env: MARMOT_GC_CONC=1 GOMAXPROCS=4
// tsan: skip (the mark reads objects that goroutines write, by design)
// timeout: 120
// wasm: skip (threads)
#include <stdatomic.h>
#include "rtest.h"

const uint8_t rt_wb_kind = RT_WB_FLAG;

extern _Atomic int32_t gc_sweep_hold;
extern _Atomic _Bool sweep_deferred;

static _Atomic int armed, hooked, stop_alloc, released;
static void *volatile sink;
static rt_memstats st;

static void garbage(void *arg) {  // allocates until a cycle has started
  (void)arg;
  while (!atomic_load(&stop_alloc)) sink = rt_alloc(256, RT_ALLOC_NOSCAN, 0, 0);
}

static void release(void *arg) {  // lets the held sweep run after 300 ms
  (void)arg;
  rt_sleep(300000000);
  atomic_store(&released, 1);
  atomic_store(&gc_sweep_hold, 0);
}

void gc_stats_test_point(void) {
  if (!atomic_load(&armed) || atomic_exchange(&hooked, 1)) return;  // the test's call only
  CHECK(!atomic_load(&sweep_deferred));
  atomic_store(&gc_sweep_hold, 1);
  rt_go(garbage, 0);
  int64_t deadline = rt_nanotime() + 60 * (int64_t)1000000000;
  while (!atomic_load(&sweep_deferred)) {
    rt_sleep(100000);
    CHECK(rt_nanotime() < deadline);
  }
  atomic_store(&stop_alloc, 1);
  rt_go(release, 0);
}

void marmot_main(void) {
  atomic_store(&armed, 1);
  rt_gc_stats(&st);
  CHECK(atomic_load(&hooked));
  if (atomic_load(&sweep_deferred)) {
    out("rt_gc_stats returned while a background sweep was pending\n");
    while (!atomic_load(&released)) rt_sleep(1000000);
    return;
  }
  CHECK(atomic_load(&released));
  CHECK(st.num_gc >= 1);
  out("ok\n");
}
