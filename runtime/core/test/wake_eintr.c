// A wake that the system interrupts (EINTR) is retried. The caller has
// already changed the wait word, so a lost wake leaves the sleeper asleep for
// good. macOS's __ulock_wake can return EINTR (libplatform retries it there).
// The test makes the first wake of one note fail that way and requires the
// sleeper to wake.
// expect-stdout: ok
// wasm: skip (no threads)
#include "rtest.h"
#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stdarg.h>
#include <stdatomic.h>
#include <unistd.h>

// The runtime's notes (internal.h).
typedef struct note {
  _Atomic uint32_t key;
} note;
void noteclear(note *n);
void notewakeup(note *n);
void notesleep(note *n);

static note n;
static _Atomic int fail_next;  // the next wake of n fails with EINTR, once
static _Atomic int failed, sleeping, woke;
static _Atomic int wakes;  // wake calls on n: the failed one and the retry

#if defined(__linux__)
#include <linux/futex.h>
#include <stdlib.h>
#include <sys/syscall.h>
static long (*real_syscall)(long, ...);
// Linked into the program, this definition replaces libc's syscall for the
// runtime's calls. It reads exactly the arguments each call passes: the
// runtime's C code makes only these three calls (signal.c, preempt.c,
// os_linux.c). Any other number stops the test.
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
      r = real_syscall(nr, addr, op, val, tsp, a5, a6);
    } else if ((op & FUTEX_CMD_MASK) == FUTEX_WAKE) {
      int cnt = va_arg(ap, int);
      void *a4 = va_arg(ap, void *), *a5 = va_arg(ap, void *);
      int a6 = va_arg(ap, int);
      if (addr == (void *)&n.key) {
        atomic_fetch_add(&wakes, 1);
        if (atomic_exchange(&fail_next, 0)) {
          va_end(ap);
          atomic_store(&failed, 1);
          errno = EINTR;
          return -1;
        }
      }
      r = real_syscall(nr, addr, op, cnt, a4, a5, a6);
    } else {
      static const char m[] = "wake_eintr: unexpected futex operation\n";
      (void)write(2, m, sizeof m - 1);
      abort();
    }
  } else {
    static const char m[] = "wake_eintr: unexpected syscall number\n";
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
static int (*real_wake)(uint32_t, void *, uint64_t);
__attribute__((constructor)) static void find_real(void) {
  real_wake = (int (*)(uint32_t, void *, uint64_t))dlsym(RTLD_NEXT, "__ulock_wake");
}
// Linked into the program, this definition replaces the system's for the
// runtime's calls.
int __ulock_wake(uint32_t op, void *addr, uint64_t wake_value) {
  if (addr == (void *)&n.key) {
    atomic_fetch_add(&wakes, 1);
    if (atomic_exchange(&fail_next, 0)) {
      atomic_store(&failed, 1);
      return -EINTR;  // ULF_NO_ERRNO: the error comes back negated
    }
  }
  return real_wake(op, addr, wake_value);
}
#endif

static void *sleeper(void *arg) {
  (void)arg;
  atomic_store(&sleeping, 1);
  notesleep(&n);
  atomic_store(&woke, 1);
  return 0;
}

void marmot_main(void) {
  noteclear(&n);
  pthread_t t;
  CHECK(pthread_create(&t, 0, sleeper, 0) == 0);
  while (!atomic_load(&sleeping)) usleep(1000);
  usleep(200000);  // the sleeper is in its wait by now
  atomic_store(&fail_next, 1);
  notewakeup(&n);
  for (int i = 0; i < 3000 && !atomic_load(&woke); i++) usleep(1000);
  CHECK(atomic_load(&failed));
  // The sleeper can also wake without a wake call (a signal interrupts its
  // wait, and it finds the word changed): only a second wake call shows the
  // retry.
  if (atomic_load(&wakes) < 2) {
    out("no retry after the failed wake\n");
    return;
  }
  if (!atomic_load(&woke)) {
    out("sleeper stranded\n");
    return;
  }
  CHECK(pthread_join(t, 0) == 0);
  out("ok\n");
}
