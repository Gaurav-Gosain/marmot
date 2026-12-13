// io.c: raw I/O and the generic system call escape hatch. Every call that can
// block is bracketed by rt_entersyscall/rt_exitsyscall so the scheduler can
// hand the P to another thread.

#include "internal.h"

#if !RT_OS_WASI  // WASI: I/O through WASI imports (os_wasi.c)

#include <errno.h>
#include <fcntl.h>
#include <poll.h>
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
