// A kick of sysmon (a P runs again) starts the second of idleness before
// the idle collection again, wherever it lands in sysmon's loop. A kick
// between sysmon's check of its wait word and its next look at the word
// was missed: the next look took the kicked value as its start, and the
// collection kept the old deadline.
// The test interrupts sysmon's first wait before the idle collection, then
// kicks sysmon from sysmon_test_point at the top of the next iteration, in
// that window, once the clock is past the time the old deadline was set.
// The idle wait of the same iteration, with the word one past the old one,
// must have a deadline a second or more after the kick, and the collection
// must come no earlier. A round where another kick or a busy iteration
// comes between is run again.
// expect-stdout: ok
// env: MARMOT_SYSMON_EAGER=1
// wasm: skip (no signals)
#include "rtest.h"
#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stdarg.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <time.h>
#include <unistd.h>

static _Atomic uintptr_t sysmon_thread;  // pthread_self of the sysmon thread
static _Atomic int interrupt_next;       // the sysmon thread's next timed wait returns EINTR
static _Atomic int interrupted;          // the last idle wait returned EINTR (the test made it)

// The runtime's sysmon thread, at a timed wait the test marked.
static bool interrupt_this_wait(void) {
  if (atomic_load(&sysmon_thread) != (uintptr_t)pthread_self()) return false;
  if (!atomic_exchange(&interrupt_next, 0)) return false;
  atomic_store(&interrupted, 1);
  return true;
}

void sysmon_kick(void);

// One round: from armed until the verdict. Outcomes: 0 pending, 1 ok,
// 2 failed (bad says why), 3 inconclusive (another kick or a busy loop
// iteration came between: the main goroutine tries another round).
static _Atomic int armed;
static _Atomic int outcome;
static const char *_Atomic bad;
// 0: no idle wait yet. 1: an idle wait interrupted, the next event must be
// the top of the loop. 2: kicked there, the next event must be the idle
// wait of the same iteration. 3: checked, until the collection.
static _Atomic int phase;
static _Atomic uint32_t old_w;   // the word of the interrupted wait
static _Atomic int64_t old_at;   // its deadline
static _Atomic int64_t kicked_at;

static void finish(int o, const char *why) {
  int z = 0;
  if (atomic_compare_exchange_strong(&outcome, &z, o) && why) atomic_store(&bad, why);
}

void sysmon_test_point(int where, uint32_t w, int64_t at) {
  atomic_store(&sysmon_thread, (uintptr_t)pthread_self());
  if (!atomic_load(&armed) || atomic_load(&outcome)) return;
  switch (atomic_load(&phase)) {
  case 0:
    if (where == 1) {
      atomic_store(&old_w, w), atomic_store(&old_at, at);
      atomic_store(&interrupt_next, 1);
      atomic_store(&phase, 1);
    }
    break;
  case 1:
    // The interrupted wait's word was unchanged, so the old deadline is
    // still set here, at the top of the next iteration.
    if (where != 0 || !atomic_exchange(&interrupted, 0)) {
      finish(3, NULL);
      break;
    }
    // A deadline set after the kick must differ from the old one: wait
    // until the clock is past the time the old deadline was set.
    while (rt_nanotime() <= atomic_load(&old_at) - 1000000000 + 10000000) {
    }
    atomic_store(&kicked_at, rt_nanotime());
    sysmon_kick();
    atomic_store(&phase, 2);
    break;
  case 2:
    // The same iteration must reach the idle wait, with this kick the only
    // one since the interrupted wait.
    if (where != 1 || w != atomic_load(&old_w) + 1) {
      finish(3, NULL);
      break;
    }
    if (at < atomic_load(&kicked_at) + 1000000000) {
      finish(2, "idle collection kept the deadline from before the kick\n");
      break;
    }
    atomic_store(&phase, 3);
    break;
  case 3:
    if (where == 2) {
      if (at < atomic_load(&kicked_at) + 1000000000)
        finish(2, "idle collection less than a second after the kick\n");
      else
        finish(1, NULL);
    }
    break;
  }
}

#if defined(__linux__)
#include <linux/futex.h>
#include <stdlib.h>
#include <sys/syscall.h>
static long (*real_syscall)(long, ...);
// Linked into the program, this definition replaces libc's syscall for the
// runtime's calls. It reads exactly the arguments each call passes: the
// runtime's C code makes only these three calls. Any other number stops
// the test.
long syscall(long nr, ...) {
  va_list ap;
  va_start(ap, nr);
  long r;
  if (nr == SYS_gettid) {
    r = real_syscall(nr);
  } else if (nr == SYS_tgkill) {
    int a0 = va_arg(ap, int), a1 = va_arg(ap, int), a2 = va_arg(ap, int);  // pid, tid, signal
    r = real_syscall(nr, a0, a1, a2);
  } else if (nr == SYS_futex) {
    // The runtime's two futex calls (os_linux.c), each read with the types
    // it passes: wait (addr, op, uint32_t, struct timespec *, NULL, 0) and
    // wake (addr, op, int, NULL, NULL, 0).
    void *addr = va_arg(ap, void *);
    int op = va_arg(ap, int);
    if ((op & FUTEX_CMD_MASK) == FUTEX_WAIT) {
      uint32_t val = va_arg(ap, uint32_t);
      struct timespec *tsp = va_arg(ap, struct timespec *);
      void *a5 = va_arg(ap, void *);
      int a6 = va_arg(ap, int);
      if (tsp && interrupt_this_wait()) {
        va_end(ap);
        errno = EINTR;
        return -1;
      }
      r = real_syscall(nr, addr, op, val, tsp, a5, a6);
    } else if ((op & FUTEX_CMD_MASK) == FUTEX_WAKE) {
      int cnt = va_arg(ap, int);
      void *a4 = va_arg(ap, void *), *a5 = va_arg(ap, void *);
      int a6 = va_arg(ap, int);
      r = real_syscall(nr, addr, op, cnt, a4, a5, a6);
    } else {
      static const char m[] = "idle_gc_kick: unexpected futex operation\n";
      (void)write(2, m, sizeof m - 1);
      abort();
    }
  } else {
    static const char m[] = "idle_gc_kick: unexpected syscall number\n";
    (void)write(2, m, sizeof m - 1);
    abort();
  }
  va_end(ap);
  return r;
}
// Looked up before main: the runtime also calls syscall in signal handlers,
// where dlsym is not safe.
__attribute__((constructor)) static void find_real(void) {
  real_syscall = (long (*)(long, ...))dlsym(RTLD_NEXT, "syscall");
}
#elif defined(__APPLE__)
static int (*real_wait)(uint32_t, void *, uint64_t, uint64_t, uint64_t);
__attribute__((constructor)) static void find_real(void) {
  real_wait = (int (*)(uint32_t, void *, uint64_t, uint64_t, uint64_t))dlsym(RTLD_NEXT, "__ulock_wait2");
}
// Linked into the program, this definition replaces the system's for the
// runtime's calls.
int __ulock_wait2(uint32_t op, void *addr, uint64_t value, uint64_t timeout_ns, uint64_t value2) {
  if (timeout_ns && interrupt_this_wait()) return -EINTR;  // ULF_NO_ERRNO: the error comes back negated
  return real_wait(op, addr, value, timeout_ns, value2);
}
#endif

static void reset_round(void) {
  atomic_store(&outcome, 0), atomic_store(&bad, NULL), atomic_store(&phase, 0);
  atomic_store(&interrupted, 0), atomic_store(&interrupt_next, 0);
}

static uint64_t num_gc(void) {
  rt_memstats st;
  rt_gc_stats(&st);
  return st.num_gc;
}

void marmot_main(void) {
  rt_gc_collect();
  for (int round = 0; round < 4; round++) {
    reset_round();
    // Garbage over the idle collection's threshold (1 MiB), under the heap goal.
    for (int i = 0; i < 32; i++) (void)rt_alloc(64 << 10, RT_ALLOC_NOSCAN, 0, 0);
    uint64_t gc0 = num_gc();
    atomic_store(&armed, 1);
    // The sleeps only give sysmon time; the verdict is the states the hook
    // saw. A wake of this goroutine kicks sysmon and starts the idle second
    // again, so each sleep is one long stretch.
    for (int i = 0; i < 3 && !atomic_load(&outcome); i++) rt_sleep(3000000000);
    atomic_store(&armed, 0);
    int o = atomic_load(&outcome);
    if (o == 2) {
      out(atomic_load(&bad));
      return;
    }
    if (o == 1) {
      if (num_gc() == gc0) {
        out("the hook saw an idle collection that did not happen\n");
        return;
      }
      out("ok\n");
      return;
    }
  }
  out("idle_gc_kick: no round ran the events in the order the check needs\n");
}
