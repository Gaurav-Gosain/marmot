// io.c: raw I/O and the generic system call escape hatch. Every call that can
// block is bracketed by rt_entersyscall/rt_exitsyscall so the scheduler can
// hand the P to another thread.

#include "internal.h"

#if !RT_OS_WASI  // WASI: I/O through WASI imports (os_wasi.c)

#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <sys/mman.h>
#include <unistd.h>

intptr_t rt_write_full(int fd, const void *p, uintptr_t n) {
  const char *b = p;
  uintptr_t done = 0;
  while (done < n) {
    ssize_t r = write(fd, b + done, n - done);
    if (r > 0) {
      done += (uintptr_t)r;
      continue;
    }
    if (r < 0 && errno == EINTR) continue;
    if (r < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
      // The fd is non-blocking (a parent such as node set O_NONBLOCK on a
      // shared pipe) and the pipe is full: wait until the reader takes
      // some, as the netpoller does for os.File.
      struct pollfd pf = {.fd = fd, .events = POLLOUT};
      int k;
      do {
        k = poll(&pf, 1, 10000);
      } while (k < 0 && errno == EINTR);
      if (k > 0) continue;
      errno = EAGAIN;
    }
    if (done > 0) return (intptr_t)done;
    return r < 0 ? -(intptr_t)errno : 0;
  }
  return (intptr_t)done;
}

RT_API intptr_t rt_write(int32_t fd, const void *buf, uintptr_t n) {
  // Under an rt_mutex (print's printMu, the CPU profiler's lock) the write
  // keeps its P, as gc's raw write of print does: the M must not stop in
  // rt_exitsyscall while it holds the mutex, since its waiters cannot stop
  // (lock.c).
  rt_m *m = getm();
  bool bracket = !m || m->rtlocks == 0;
  if (bracket) rt_entersyscall();
  // Whole writes: print and panic text to a full non-blocking pipe are not
  // cut short (gc's write1 drops the rest there).
  intptr_t r = rt_write_full(fd, buf, n);
  if (bracket) rt_exitsyscall();
  // runtime/debug.SetCrashOutput: a fatal report that Go code prints (an
  // unrecovered panic) goes to the crash file too, as os_write_err does
  // for the C core's reports.
  if (fd == 2 && r > 0 && UNLIKELY(atomic_load(&rt_crashing)) && rt_crash_fd >= 0) {
    const char *p = buf;
    for (intptr_t left = r; left > 0;) {
      intptr_t w = write(rt_crash_fd, p, (size_t)left);
      if (w < 0 && errno == EINTR) continue;
      if (w <= 0) break;
      p += w;
      left -= w;
    }
  }
  if (r == -EPIPE && (fd == 1 || fd == 2)) signal_raise_sigpipe();
  return r;
}

RT_API int32_t rt_isatty(int32_t fd) { return isatty(fd) == 1; }

RT_API intptr_t rt_read(int32_t fd, void *buf, uintptr_t n) {
  rt_entersyscall();
  intptr_t r;
  do {
    r = read(fd, buf, n);
  } while (r < 0 && errno == EINTR);
  if (r < 0) r = -(intptr_t)errno;
  rt_exitsyscall();
  return r;
}

RT_API intptr_t rt_open(const char *path, int32_t flags, uint32_t mode) {
  rt_entersyscall();
  intptr_t r;
  do {
    r = open(path, flags | O_CLOEXEC, (int)mode);
  } while (r < 0 && errno == EINTR);
  if (r < 0) r = -(intptr_t)errno;
  rt_exitsyscall();
  return r;
}

RT_API intptr_t rt_close(int32_t fd) {
  intptr_t r = close(fd);
  if (r < 0) r = -(intptr_t)errno;
  return r;
}

RT_API intptr_t rt_syscall(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3,
                           uintptr_t a4, uintptr_t a5, uintptr_t a6) {
  SNAP_TAINT("a system call");
  rt_entersyscall();
  intptr_t r = os_syscall6(num, a1, a2, a3, a4, a5, a6);
  rt_exitsyscall();
  return r;
}

// The raw system calls of package syscall (RawSyscall, rawSyscallNoError,
// rawVforkSyscall), as gc's: no scheduler bracket. A clone without
// CLONE_VM leaves the child one thread and a copy of the scheduler as it
// was at the clone. Bracketed, the child would leave each call through
// rt_exitsyscall: when the parent's P had been retaken (sysmon) or a stop
// the world was pending at the copy, the child waits for a P that no
// thread of it will ever release, and the parent waits for the child.
RT_API intptr_t rt_rawsyscall(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3,
                              uintptr_t a4, uintptr_t a5, uintptr_t a6) {
  SNAP_TAINT("a system call");
  return os_syscall6(num, a1, a2, a3, a4, a5, a6);
}

// rt_vfork runs clone or clone3 with CLONE_VM and CLONE_VFORK for package
// syscall, as gc's rawVforkSyscall: the child shares the memory, so the
// kernel copies no page tables, and the parent waits until the child runs
// its program or exits. pidfd is where the kernel puts the CLONE_PIDFD
// descriptor (in clone3's argument, or the third argument of clone), an
// address as clone3's argument holds it; the
// caller's variable is in the part of the stack that is put back, so the
// kernel writes it beside the copy and the parent moves it over. The child
// takes no signal and m->locks keeps a stop of the world away from it
// (rt_before_fork). It returns -ENOSYS where a plain clone must do.
#define VFORK_STACK ((uintptr_t)16 << 10)

RT_API intptr_t rt_vfork(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, uint64_t *pidfd) {
#if defined(__linux__) && (defined(__x86_64__) || defined(__aarch64__)) && !RT_RACE
  rt_m *m = getm();
  uintptr_t here = (uintptr_t)__builtin_frame_address(0);
  // The PIDFD probe calls rawVforkSyscall without BeforeFork. A collector
  // could scan the shared stack while that child changes it.
  if (!m || !m->locks || !m->curg || here < m->curg->stack_lo || here >= m->curg->stack_hi) return -ENOSYS;
  // The assembly checks the actual stack pointer against the limit.
  uintptr_t top = m->curg->stack_hi;
  if (top - here > VFORK_STACK) return -ENOSYS;
  uintptr_t size = VFORK_STACK + rt_pagesize;
  char *save = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (save == MAP_FAILED) return -ENOSYS;
  int32_t *fd = (int32_t *)(save + VFORK_STACK), *to = pidfd ? (int32_t *)(uintptr_t)*pidfd : NULL;
  if (to) {
    *fd = *to;
    if (a3 == (uintptr_t)to) a3 = (uintptr_t)fd;
    *pidfd = (uintptr_t)fd;
  }
  intptr_t r = rt_vfork_raw(num, a1, a2, a3, save, top);
  if (r == 0) return 0;
  if (to) *to = *fd, *pidfd = (uintptr_t)to;
  munmap(save, size);
  return r;
#else
  (void)num, (void)a1, (void)a2, (void)a3, (void)pidfd;
  return -ENOSYS;
#endif
}

// ---- time ----

RT_API int64_t rt_nanotime(void) {
  SNAP_TAINT("the clock");
  return os_nanotime();
}

RT_API void rt_walltime(int64_t *sec, int32_t *nsec) {
  SNAP_TAINT("the clock");
  os_walltime(sec, nsec);
}

#endif  // !RT_OS_WASI
