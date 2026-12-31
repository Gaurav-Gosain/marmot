// A heap near its goal is collected in the first gap of 2 ms in which every
// P is idle, not a second later and not by the next allocation. A heap
// under seven eighths of the growth to the goal waits for its goal.
// expect-stdout: far 0 near 1
// wasm: skip (no sysmon)
#include "rtest.h"
#include <stdio.h>

static uint64_t num_gc(void) {
  rt_memstats st;
  rt_gc_stats(&st);
  return st.num_gc;
}

static uint64_t after(int blocks) {
  rt_gc_collect();
  uint64_t n = num_gc();
  for (int i = 0; i < blocks; i++) (void)rt_alloc(64 << 10, RT_ALLOC_NOSCAN, 0, 0);
  rt_entersyscall();  // a system call wakes sysmon, as the read of an event does
  rt_exitsyscall();
  rt_sleep(200000000);
  return num_gc() - n;
}

void marmot_main(void) {
  // The goal of an empty heap is 4 MiB: 64 blocks.
  uint64_t far = after(40);
  uint64_t near = after(60);
  printf("far %d near %d\n", (int)far, (int)near);
  fflush(stdout);
}
