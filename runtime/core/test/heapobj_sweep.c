// rt_heap_object is lock free: cgocheck asks it about any pointer, while
// the background sweep (gc.c, sweep_span_running) rewrites the allocation
// words of the spans it sweeps. The sweep stores each word atomically, so
// the reader must load it atomically too: under make test-tsan a plain load
// is a data race report. A plain thread reads the words of live objects
// whose dead neighbours the sweep clears. Every live object must stay a heap
// object throughout.
// expect-stdout: ok
// env: MARMOT_GC_CONC=1 GOMAXPROCS=4
// timeout: 120
// wasm: skip (threads)
#include <pthread.h>
#include <stdatomic.h>
#include "rtest.h"

const uint8_t rt_wb_kind = RT_WB_FLAG;

extern _Atomic int32_t gc_sweep_hold;
extern _Atomic _Bool sweep_deferred;

#define N 20000
#define OBJ 48   // the live objects and their dead neighbours
#define JUNK 512 // the garbage that starts the cycle: another size class, so
                 // its allocations do not sweep the spans under test
static void *live[N];  // global: a root
static _Atomic int stop_alloc, stop_read;
static _Atomic long rounds, bad;
static void *volatile sink;

__attribute__((noinline)) static void setup(void) {
  for (int i = 0; i < N; i++) {
    void *o = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);
    rt_wb((void **)&live[i], o);
    live[i] = o;
    sink = rt_alloc(OBJ, RT_ALLOC_NOSCAN, 0, 0);  // dead, in the same words
  }
  sink = 0;
}

static void garbage(void *arg) {  // allocates until a cycle has started
  (void)arg;
  while (!atomic_load(&stop_alloc)) sink = rt_alloc(JUNK, RT_ALLOC_NOSCAN, 0, 0);
}

static void *reader(void *arg) {
  (void)arg;
  while (!atomic_load(&stop_read)) {
    for (int i = 0; i < N; i++)
      if (!rt_heap_object(live[i])) atomic_fetch_add(&bad, 1);
    atomic_fetch_add(&rounds, 1);
  }
  return 0;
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
  atomic_store(&stop_alloc, 1);
  pthread_t t;
  CHECK(pthread_create(&t, 0, reader, 0) == 0);
  while (atomic_load(&rounds) < 1) rt_sleep(100000);
  atomic_store(&gc_sweep_hold, 0);  // the sweep runs beside the reader
  while (atomic_load(&sweep_deferred)) {
    rt_sleep(100000);
    CHECK(rt_nanotime() < deadline);
  }
  long r = atomic_load(&rounds);
  while (atomic_load(&rounds) < r + 2) rt_sleep(100000);
  atomic_store(&stop_read, 1);
  CHECK(pthread_join(t, 0) == 0);
  CHECK(atomic_load(&bad) == 0);
  out("ok\n");
}
