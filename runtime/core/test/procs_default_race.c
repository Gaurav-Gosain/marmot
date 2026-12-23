// Two first runtime.SetDefaultGOMAXPROCS calls at once, with GOMAXPROCS
// set (so startup created no procs goroutine and read no cgroup files).
// Before, both callers read procs_g with no synchronization and could each
// create a procs goroutine: one leaked, both shared the parked flag, and
// sysmon could ready the one that was running. Both could also run the
// first cgroup lookup, which writes static buffers and cg_state with no
// synchronization; the second caller then saw "no limit". make test-tsan
// reports both on the old runtime; the plain run checks that the calls end
// and keep the count.
// expect-stdout: ok
// wasm: skip (one thread)
#include "rtest.h"
#include <stdatomic.h>

int32_t rt_gomaxprocs(int32_t n);
void rt_maxprocs_config(int32_t container, int32_t update);
void rt_set_default_gomaxprocs(void);

static waitgroup wg;
static _Atomic int start;

static void caller(void *arg) {
  (void)arg;
  while (!atomic_load(&start)) {
  }
  rt_set_default_gomaxprocs();
  wg_done(&wg);
}

void marmot_main(void) {
  int32_t n = rt_gomaxprocs(0);
  rt_gomaxprocs(n);          // GOMAXPROCS set: the count is the program's own
  rt_maxprocs_config(1, 1);  // container limits and updates on, as gc's default
  wg_add(&wg, 2);
  rt_go(caller, 0);
  rt_go(caller, 0);
  atomic_store(&start, 1);
  wg_wait(&wg);
  CHECK(rt_gomaxprocs(0) >= 1);
  out("ok\n");
}
