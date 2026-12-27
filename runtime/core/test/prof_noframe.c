// CPU profile samples of threads that run no goroutine. The frame pointer is
// any number in C code without frame pointers, and must be read only inside
// the stack the thread is on: the scheduler's, or that of a foreign thread
// between two callbacks. A valid frame there gives its caller.
// expect-stdout: ok
// wasm: skip (needs libc headers)
#if defined(__linux__) && (defined(__x86_64__) || defined(__aarch64__))
#include "../src/internal.h"
#include "rtest.h"
#include <pthread.h>
#include <time.h>

// spin_fp(fp) counts down with fp in the frame pointer.
void spin_fp(uintptr_t fp);
extern const char spin_loop[], spin_end[];
#ifdef __x86_64__
__asm__(".text\n.globl spin_fp, spin_loop, spin_end\n"
        "spin_fp: push %rbp\n mov %rdi, %rbp\n mov $1000000, %ecx\n"
        "spin_loop: dec %ecx\n jnz spin_loop\n"
        "spin_end: pop %rbp\n ret\n");
#else
__asm__(".text\n.globl spin_fp, spin_loop, spin_end\n"
        "spin_fp: mov x9, x29\n mov x29, x0\n mov w10, #0xf0000\n"
        "spin_loop: subs w10, w10, #1\n b.ne spin_loop\n"
        "spin_end: mov x29, x9\n ret\n");
#endif

#define CALLER ((uintptr_t)0x1234567)

static int64_t cpu_ns(void) {
  struct timespec ts;
  clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
  return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}

static void spin(bool valid) {
  volatile uintptr_t frame[2] = {0, CALLER};
  int64_t end = cpu_ns() + 100000000;
  while (cpu_ns() < end) spin_fp(valid ? (uintptr_t)frame : 0x30);
}

// stop ends the profile. Every sample in the loop has the caller, or none has.
static void stop(bool caller, int line) {
  rt_prof_stop();
  static uint64_t buf[1 << 16];
  int with = 0, without = 0;
  for (;;) {
    int64_t ntags;
    intptr_t k = rt_prof_read(buf, sizeof buf / sizeof buf[0], &ntags);
    if (k < 0) break;
    for (intptr_t i = 0; i < k; i += (intptr_t)buf[i]) {
      if (buf[i + 2] != 1 || buf[i + 3] < (uintptr_t)spin_loop || buf[i + 3] >= (uintptr_t)spin_end) continue;
      if (buf[i] == 5 && buf[i + 4] == CALLER) with++;
      else without++;
    }
  }
  if ((caller ? with : without) > 5 && (caller ? without : with) == 0) return;
  out("line "); outu((unsigned long long)line);
  out(": samples with the caller "); outu((unsigned long long)with);
  out(", without "); outu((unsigned long long)without);
  out("\n");
  rt_exit(1);
}

typedef struct {
  rt_g *g;
  bool valid, nobounds;
} job;

// Runs on the scheduler's stack.
static void on_sched(void *p) {
  job *j = p;
  rt_m *m = getm();
  CHECK(!m->curg);
  uintptr_t hi = m->sched_hi;
  if (j->nobounds) __atomic_store_n(&m->sched_hi, 0, __ATOMIC_SEQ_CST);
  spin(j->valid);
  __atomic_store_n(&m->sched_hi, hi, __ATOMIC_SEQ_CST);
  rt_ready(j->g);
}

static void sched_case(bool valid, bool nobounds, int line) {
  job j = {rt_current(), valid, nobounds};
  CHECK(rt_prof_start(1000) == 0);
  rt_park(on_sched, &j);
  stop(valid && !nobounds, line);
}

static void *foreign(void *arg) {
  (void)arg;
  for (int valid = 0; valid < 2; valid++) {
    int32_t tok = rt_cgo_callback_enter();
    CHECK(rt_prof_start(1000) == 0);
    rt_cgo_callback_exit(tok);
    CHECK(!getm()->curg);
    spin(valid);
    tok = rt_cgo_callback_enter();
    stop(valid, __LINE__);
    rt_cgo_callback_exit(tok);
  }
  return 0;
}

static void sched_cases(void *wg) {
  sched_case(false, false, __LINE__);
  sched_case(true, false, __LINE__);
  sched_case(true, true, __LINE__);
  wg_done(wg);
}

void marmot_main(void) {
  sched_cases(&(waitgroup){.n = 1});
  // Again on another thread.
  waitgroup wg = {0};
  wg_add(&wg, 1);
  rt_go(sched_cases, &wg);
  wg_wait(&wg);
  pthread_t t;
  CHECK(pthread_create(&t, 0, foreign, 0) == 0);
  rt_cgo_enter();
  pthread_join(t, 0);
  rt_cgo_exit();
  out("ok\n");
}
#else
#include "rtest.h"
void marmot_main(void) { out("ok\n"); }  // the ABI of darwin keeps the frame pointer
#endif
