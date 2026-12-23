// A kick of sysmon (a P runs again) starts the second of idleness before
// the idle collection again, wherever it lands in sysmon's loop. A kick
// between sysmon's check of its wait word and its next look at the word
// was missed: the next look took the kicked value as its start, and the
// collection kept the old deadline.
// The test interrupts sysmon's first wait before the idle collection, then
// kicks sysmon from sysmon_test_point at the top of the loop, in that
// window. It checks through the hook: the next deadline sysmon gives is at
// least a second after the kick, and the collection starts no earlier.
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

static _Atomic int armed;        // the main goroutine is ready
static _Atomic int phase;        // 0: no idle wait yet; 1: interrupted, kick at the top; 2: kicked; 3: checked
static _Atomic int done;         // the idle collection started after the check
static const char *_Atomic bad;  // the first failure
static int64_t kicked_at;

void sysmon_test_point(int where, uint32_t w, int64_t at) {
  (void)w;
  atomic_store(&sysmon_thread, (uintptr_t)pthread_self());
  if (!atomic_load(&armed) || atomic_load(&done)) return;
  int ph = atomic_load(&phase);
  if (where == 0 && ph == 1 && atomic_load(&interrupted)) {
    // sysmon's clock (os_nanotime), read before the kick: a deadline set
    // after the kick is a second or more after this.
    kicked_at = rt_nanotime();
    sysmon_kick();
    atomic_store(&phase, 2);
  } else if (where == 1 && ph == 0) {
    atomic_store(&interrupt_next, 1);
    atomic_store(&phase, 1);
  } else if (where == 1 && ph == 2) {
    if (at < kicked_at + 1000000000 && !atomic_load(&bad))
      atomic_store(&bad, "idle collection kept the deadline from before the kick\n");
    atomic_store(&phase, 3);
  } else if (where == 2 && ph >= 2) {
    if (at < kicked_at + 1000000000 && !atomic_load(&bad))
      atomic_store(&bad, "idle collection less than a second after the kick\n");
    atomic_store(&done, 1);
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
    void *addr = va_arg(ap, void *);
    int op = va_arg(ap, int);
    uint32_t val = va_arg(ap, uint32_t);
    const struct timespec *tsp = va_arg(ap, const struct timespec *);
    void *uaddr2 = va_arg(ap, void *);
    uint32_t val3 = va_arg(ap, uint32_t);
    if ((op & FUTEX_CMD_MASK) == FUTEX_WAIT && tsp && interrupt_this_wait()) {
      va_end(ap);
      errno = EINTR;
      return -1;
    }
    r = real_syscall(nr, addr, op, val, tsp, uaddr2, val3);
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

static uint64_t num_gc(void) {
  rt_memstats st;
  rt_gc_stats(&st);
  return st.num_gc;
}

void marmot_main(void) {
  rt_gc_collect();
  // Garbage over the idle collection's threshold (1 MiB), under the heap goal.
  for (int i = 0; i < 32; i++) (void)rt_alloc(64 << 10, RT_ALLOC_NOSCAN, 0, 0);
  uint64_t gc0 = num_gc();
  atomic_store(&armed, 1);
  // The sleeps only give sysmon time; the verdict is the states the hook
  // saw. A wake of this goroutine kicks sysmon and starts the idle second
  // again, so each sleep is one long stretch.
  for (int i = 0; i < 4 && !atomic_load(&done); i++) rt_sleep(3000000000);
  atomic_store(&armed, 0);
  if (atomic_load(&bad)) {
    out(atomic_load(&bad));
    return;
  }
  if (!atomic_load(&done) || num_gc() == gc0) {
    out("the hook saw no idle collection after the test's events\n");
    return;
  }
  out("ok\n");
}
