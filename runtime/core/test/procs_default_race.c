// Both first SetDefaultGOMAXPROCS calls must reach the barrier before
// either starts. The old runtime could create two updater goroutines.
// expect-stdout: ok
// env: GOMAXPROCS=2
// timeout: 15
// wasm: skip (one thread)
#include "rtest.h"
#include <stdatomic.h>
#include <stdbool.h>

int32_t os_ncpu(void);
int32_t os_cgroup_cpu_limit(void);
void stop_the_world(void);
void start_the_world(void);
void sched_each_g(rt_g *, bool, void (*)(rt_g *, uint32_t, const uintptr_t *, int32_t));

static waitgroup wg;
static _Atomic int arrived;
static int count;

static void count_g(rt_g *g, uint32_t state, const uintptr_t *pcs, int32_t n) {
  (void)g;
  (void)state;
  (void)pcs;
  (void)n;
  count++;
}

// NumGoroutine omits system goroutines. Count the difference in a single
// snapshot so a caller finishing after wg_done cannot affect the result.
static int system_count(void) {
  stop_the_world();
  count = 0;
  sched_each_g(NULL, true, count_g);
  int all = count;
  count = 0;
  sched_each_g(NULL, false, count_g);
  int system = all - count;
  start_the_world();
  return system;
}

static void caller(void *arg) {
  (void)arg;
  atomic_fetch_add(&arrived, 1);
  while (atomic_load(&arrived) != 2) {}
  rt_set_default_gomaxprocs();
  wg_done(&wg);
}

void marmot_main(void) {
  CHECK(rt_gomaxprocs(0) == 2);
  int before = system_count();
  rt_maxprocs_config(1, 1);
  CHECK(rt_gomaxprocs(0) == 2);
  CHECK(system_count() == before);  // the environment override is still active

  wg_add(&wg, 2);
  rt_go(caller, NULL);
  caller(NULL);
  wg_wait(&wg);

  // Read the quota only after the race. An earlier lookup in the test
  // would initialize the old runtime's unsynchronized cgroup cache.
  int32_t want = os_ncpu(), limit = os_cgroup_cpu_limit();
  if (limit == 1) limit = 2;
  if (limit > 0 && limit < want) want = limit;
  if (want > 256) want = 256;
  CHECK(rt_gomaxprocs(0) == want);
  CHECK(system_count() == before + 1);

  // Serial resets must restore the default and reuse the same updater.
  rt_gomaxprocs(want == 1 ? 2 : 1);
  rt_set_default_gomaxprocs();
  CHECK(rt_gomaxprocs(0) == want);
  rt_set_default_gomaxprocs();
  CHECK(rt_gomaxprocs(0) == want);
  CHECK(system_count() == before + 1);
  out("ok\n");
}
