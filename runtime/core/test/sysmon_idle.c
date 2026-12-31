// sysmon sleeps as soon as it has nothing to watch, as gc's does. A goroutine
// that wakes for a moment and makes a system call kicks sysmon. Before this
// was the default on Linux, each such kick cost 50 more timed waits before
// sysmon slept again: 40 wakeups a second in an idle program with one timer.
// The hook counts the turns of sysmon's loop while the only goroutine sleeps,
// makes a call and sleeps again.
// expect-stdout: ok
// wasm: skip (no sysmon)
#include "rtest.h"
#include <stdatomic.h>

void rt_entersyscall(void);
void rt_exitsyscall(void);

static _Atomic int turns;
void sysmon_test_point(int where, uint32_t w, int64_t at) {
  (void)w, (void)at;
  if (where == 0) atomic_fetch_add(&turns, 1);
}

void marmot_main(void) {
#if defined(__linux__)
  rt_gc_collect();
  rt_sleep(200000000);
  atomic_store(&turns, 0);
  for (int i = 0; i < 40; i++) {
    rt_entersyscall();
    rt_exitsyscall();
    rt_sleep(20000000);
  }
  int n = atomic_load(&turns);
  if (n > 1000) {
    out("sysmon turned "), outu(n), out(" times in 40 short wakeups, want fewer than 1000\n");
    return;
  }
#endif
  out("ok\n");
}
