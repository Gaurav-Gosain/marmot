// A wait that a signal handler interrupts does not start the idle
// collection early. sysmon sleeps one second before the idle collection.
// A handler that runs on its thread ends that wait with EINTR and the word
// unchanged (Linux and macOS), for example macOS's process-wide SIGPROF
// while profiling. Before, sysmon took that as a second of idleness and
// collected at once.
// The test makes sysmon's waits before the idle collection return EINTR
// and checks through sysmon_test_point: after an interrupted wait, with no
// kick (the same word), sysmon waits for the same deadline. A round passes
// only after at least one such retry was seen, and the collection starts
// no earlier than the last deadline sysmon gave. A round whose events do
// not allow the check is run again.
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

// One round: from armed until the idle collection. Outcomes: 0 pending,
// 1 ok, 2 failed (bad says why), 3 inconclusive (the events did not run in
// the order the check needs: the main goroutine tries another round).
static _Atomic int armed;
static _Atomic int outcome;
static const char *_Atomic bad;
static _Atomic int attempts;  // waits the test interrupted this round
static _Atomic int checked;   // same-word waits after an interrupted one, deadline compared
static _Atomic uint32_t last_w;
static _Atomic int64_t last_at;
static _Atomic int have_last;

static void finish(int o, const char *why) {
  int z = 0;
  if (atomic_compare_exchange_strong(&outcome, &z, o) && why) atomic_store(&bad, why);
}

void sysmon_test_point(int where, uint32_t w, int64_t at) {
  atomic_store(&sysmon_thread, (uintptr_t)pthread_self());
  if (!atomic_load(&armed) || atomic_load(&outcome)) return;
  if (where == 1) {
    bool was = atomic_exchange(&interrupted, 0);
    if (was && atomic_load(&have_last) && w == atomic_load(&last_w)) {
      // Interrupted, and no kick since: the same deadline.
      if (at != atomic_load(&last_at)) {
        finish(2, "the deadline moved after an interrupted wait\n");
        return;
      }
      atomic_fetch_add(&checked, 1);
    }
    atomic_store(&last_w, w), atomic_store(&last_at, at), atomic_store(&have_last, 1);
    if (atomic_load(&checked) < 3 && atomic_fetch_add(&attempts, 1) < 20) atomic_store(&interrupt_next, 1);
  } else if (where == 2) {
    if (atomic_load(&have_last) && at < atomic_load(&last_at)) {
      finish(2, "idle collection before its deadline\n");
    } else if (atomic_load(&checked) >= 1) {
      finish(1, NULL);
    } else {
      // A collection at or after the deadline with no checked retry: the
      // unfixed code also does this when sysmon is late. Try again.
      finish(3, NULL);
    }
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
      static const char m[] = "idle_gc_eintr: unexpected futex operation\n";
      (void)write(2, m, sizeof m - 1);
      abort();
    }
  } else {
    static const char m[] = "idle_gc_eintr: unexpected syscall number\n";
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
  atomic_store(&outcome, 0), atomic_store(&bad, NULL), atomic_store(&attempts, 0), atomic_store(&checked, 0);
  atomic_store(&have_last, 0), atomic_store(&interrupted, 0), atomic_store(&interrupt_next, 0);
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
  out("idle_gc_eintr: no round ran the events in the order the check needs\n");
}
