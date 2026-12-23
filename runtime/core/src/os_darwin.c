// os_darwin.c: OS layer for darwin (arm64 tested, amd64 written and untested).

#include "internal.h"


#if RT_OS_DARWIN

#include <setjmp.h>

#include <errno.h>
#include <stdlib.h>
#include <mach-o/dyld.h>
#include <mach-o/getsect.h>
#include <mach-o/loader.h>
#include <mach/mach_time.h>
#include <pthread.h>
#include <sched.h>
#include <sys/mman.h>
#include <sys/sysctl.h>
#include <time.h>
#include <unistd.h>

// Private but stable since macOS 11; used by libc++ and Swift.
extern int __ulock_wait2(uint32_t op, void *addr, uint64_t value, uint64_t timeout_ns,
                         uint64_t value2);
extern int __ulock_wake(uint32_t op, void *addr, uint64_t wake_value);
#define UL_COMPARE_AND_WAIT 1
#define ULF_WAKE_ALL 0x00000100
#define ULF_NO_ERRNO 0x01000000

uintptr_t rt_pagesize;
static uint32_t tb_numer, tb_denom;

uintptr_t rt_m_tlsoff;
_Thread_local rt_m *rt_tls_m;  // unused on darwin
static pthread_key_t m_key;

void tls_init(void) {
  if (pthread_key_create(&m_key, NULL) != 0) os_exit(2);
  rt_m_tlsoff = (uintptr_t)m_key * sizeof(void *);
  // The fast path reads the slot directly; make sure that matches.
  pthread_setspecific(m_key, (void *)&m_key);
  if ((void *)getm() != (void *)&m_key) {
    static const char msg[] = "fatal error: unexpected TSD layout\n";
    os_write_err(msg, sizeof msg - 1);
    os_exit(2);
  }
  pthread_setspecific(m_key, NULL);
}

void setm(rt_m *m) { pthread_setspecific(m_key, m); }

void os_init(void) {
  tls_init();
  rt_pagesize = (uintptr_t)getpagesize();
  mach_timebase_info_data_t tb;
  mach_timebase_info(&tb);
  tb_numer = tb.numer;
  tb_denom = tb.denom;
}

void *os_reserve(uintptr_t n) {
  void *p = mmap(NULL, n, PROT_NONE, MAP_PRIVATE | MAP_ANON, -1, 0);
  return p == MAP_FAILED ? NULL : p;
}

bool os_commit(void *p, uintptr_t n) {
  return mprotect(p, n, PROT_READ | PROT_WRITE) == 0;
}

void *os_map(uintptr_t n) {
  void *p = mmap(NULL, n, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
  return p == MAP_FAILED ? NULL : p;
}

void os_unmap(void *p, uintptr_t n) { munmap(p, n); }

// Only whole OS pages inside [p, p+n) are released: the kernel would round a
// partial page outward and discard live neighbors.
void os_release(void *p, uintptr_t n) {
  uintptr_t lo = ((uintptr_t)p + rt_pagesize - 1) & ~(rt_pagesize - 1);
  uintptr_t hi = ((uintptr_t)p + n) & ~(rt_pagesize - 1);
  if (hi > lo) madvise((void *)lo, hi - lo, MADV_FREE_REUSABLE);
}

void os_reuse(void *p, uintptr_t n) {
  if (!rt_madv_reuse) return;
  uintptr_t lo = ((uintptr_t)p + rt_pagesize - 1) & ~(rt_pagesize - 1);
  uintptr_t hi = ((uintptr_t)p + n) & ~(rt_pagesize - 1);
  if (hi > lo) madvise((void *)lo, hi - lo, MADV_FREE_REUSE);
}

void os_protect_none(void *p, uintptr_t n) { mprotect(p, n, PROT_NONE); }
void os_protect_rw(void *p, uintptr_t n) { mprotect(p, n, PROT_READ | PROT_WRITE); }

int32_t os_cgroup_cpu_limit(void) { return 0; }  // no cgroups

bool os_has_dit(void) {
#if defined(__aarch64__)
  int v = 0;
  size_t len = sizeof v;
  return sysctlbyname("hw.optional.arm.FEAT_DIT", &v, &len, NULL, 0) == 0 && v;
#else
  return false;
#endif
}

int32_t os_ncpu(void) {
  int n = 0;
  size_t len = sizeof n;
  if (sysctlbyname("hw.activecpu", &n, &len, NULL, 0) != 0 || n < 1) n = 1;
  return n;
}

int64_t os_nanotime(void) {
  uint64_t t = mach_absolute_time();
  if (tb_numer == tb_denom) return (int64_t)t;
  // Apple silicon is 125/3; split to avoid overflow.
  return (int64_t)((t / tb_denom) * tb_numer + (t % tb_denom) * tb_numer / tb_denom);
}

void os_walltime(int64_t *sec, int32_t *nsec) {
  struct timespec ts;
  clock_gettime(CLOCK_REALTIME, &ts);
  *sec = ts.tv_sec;
  *nsec = (int32_t)ts.tv_nsec;
}

static void write_all(int fd, const char *p, uintptr_t n);

void os_write_err(const void *buf, uintptr_t n) {
  write_all(2, buf, n);
  if (atomic_load_explicit(&rt_crashing, memory_order_relaxed)) {
    int fd = __atomic_load_n(&rt_crash_fd, __ATOMIC_ACQUIRE);
    if (fd >= 0) write_all(fd, buf, n);
  }
}

static void write_all(int fd, const char *p, uintptr_t n) { (void)rt_write_full(fd, p, n); }

// PGO: an instrumented build links the LLVM profile runtime, whose strong
// __llvm_profile_write_file replaces this weak no-op; it normally writes the
// profile from atexit, which _exit skips, so write it here. Normal builds
// call the no-op.
__attribute__((weak)) int __llvm_profile_write_file(void) { return 0; }

void os_exit(int32_t code) {
  __llvm_profile_write_file();
  _exit(code);
}

void os_futex_wait(_Atomic uint32_t *addr, uint32_t val, int64_t ns) {
  uint64_t timeout = ns < 0 ? 0 : (ns == 0 ? 1 : (uint64_t)ns);
  __ulock_wait2(UL_COMPARE_AND_WAIT | ULF_NO_ERRNO, (void *)addr, val, timeout, 0);
}

// Every wake must reach the sleepers: the caller has already changed the
// word, so a lost wake leaves them asleep for good. __ulock_wake can return
// EINTR (libplatform's unfair lock retries it); ENOENT means no thread
// waits. Any other failure stops the program with a report instead of
// hanging it.
void os_futex_wake(_Atomic uint32_t *addr, bool all) {
  for (;;) {
    int r = __ulock_wake(UL_COMPARE_AND_WAIT | ULF_NO_ERRNO | (all ? ULF_WAKE_ALL : 0), (void *)addr, 0);
    if (r >= 0 || r == -ENOENT) return;
    if (r != -EINTR) rt_throw("runtime: ulock wake failed");
  }
}

void os_usleep(uint32_t us) { usleep(us); }

void os_yield(void) { sched_yield(); }

// The runs of pages in [lo, hi) the program has touched, to fn. A page it
// never touched is still all zeros (bss) or as the file has it (data): it
// holds no heap pointer. Skipping it matters: on macOS reading a zero fill
// page makes it resident, so scanning a 36 MB bss array nobody uses would
// cost 36 MB. mincore marks touched pages (in core, referenced, modified),
// also paged out ones (MINCORE_PAGED_OUT), which are scanned.
static void touched_ranges(uintptr_t lo, uintptr_t hi, void (*fn)(void *start, void *end)) {
  uintptr_t ps = rt_pagesize, start = lo;  // runs begin at start, not before it
  lo &= ~(ps - 1);
  unsigned char vec[1024];  // unsigned: the flags are tested as bits
  uintptr_t run = 0;  // start of the current run of touched pages, 0: none
  for (uintptr_t at = lo; at < hi;) {
    uintptr_t n = (hi - at + ps - 1) / ps;
    if (n > sizeof vec) n = sizeof vec;
    if (mincore((void *)at, n * ps, (char *)vec) != 0) {
      // Cannot tell: scan everything left.
      if (!run) run = at > start ? at : start;
      break;
    }
    for (uintptr_t i = 0; i < n; i++, at += ps) {
      if (vec[i] & (unsigned char)~MINCORE_ANONYMOUS) {  // an untouched anonymous page reports only that bit
        if (!run) run = at > start ? at : start;
      } else if (run) {
        fn((void *)run, (void *)at);
        run = 0;
      }
    }
  }
  if (run) fn((void *)run, (void *)hi);
}

// The main image's writable segments, found once at startup. A collection
// must not ask dyld: it runs with the world stopped, and a thread stopped
// by a signal inside dlopen holds dyld's loader lock (_dyld_get_image_header
// then waited for it forever).
static struct {
  uintptr_t start, end;
} data_segs[16];
static int ndata_segs;

// Package variables without pointers (MARMOT_NOPTR=1 builds) are in
// __DATA,__noptrdata and __DATA,__noptrbss; the collector skips them, as gc
// skips noptrdata and noptrbss.
static uintptr_t noptr[2][2];  // sorted by start
static int nnoptr;

static void noptr_add(const struct mach_header_64 *mh, const char *sect) {
  unsigned long size = 0;
  uint8_t *p = getsectiondata(mh, "__DATA", sect, &size);
  if (!p || !size) return;
  uintptr_t a = (uintptr_t)p, b = a + size;
  if (nnoptr == 1 && noptr[0][0] > a) {
    noptr[1][0] = noptr[0][0];
    noptr[1][1] = noptr[0][1];
    noptr[0][0] = a;
    noptr[0][1] = b;
  } else {
    noptr[nnoptr][0] = a;
    noptr[nnoptr][1] = b;
  }
  nnoptr++;
}

static void *gcvars;
static unsigned long gcvars_size;

void *os_gcvars(uintptr_t *bytes) {
  *bytes = gcvars_size;
  return gcvars_size ? gcvars : NULL;
}

void os_data_segments_init(void) {
  const struct mach_header_64 *mh = (const struct mach_header_64 *)_dyld_get_image_header(0);
  gcvars = getsectiondata(mh, "__DATA", "__marmot_gcvars", &gcvars_size);
  noptr_add(mh, "__noptrdata");
  noptr_add(mh, "__noptrbss");
  intptr_t slide = _dyld_get_image_vmaddr_slide(0);
  const struct load_command *lc = (const struct load_command *)(mh + 1);
  for (uint32_t i = 0; i < mh->ncmds; i++) {
    if (lc->cmd == LC_SEGMENT_64) {
      const struct segment_command_64 *seg = (const struct segment_command_64 *)lc;
      // __DATA, __DATA_DIRTY and friends: writable segments. __DATA_CONST
      // holds only link-time constants and is skipped.
      if ((seg->initprot & VM_PROT_WRITE) && seg->vmsize > 0 &&
          __builtin_strcmp(seg->segname, "__DATA_CONST") != 0) {
        if (ndata_segs == (int)(sizeof data_segs / sizeof data_segs[0]))
          rt_throw("os_data_segments_init: too many writable segments");
        uintptr_t start = (uintptr_t)seg->vmaddr + (uintptr_t)slide;
        data_segs[ndata_segs].start = start;
        data_segs[ndata_segs].end = start + seg->vmsize;
        ndata_segs++;
      }
    }
    lc = (const struct load_command *)((const char *)lc + lc->cmdsize);
  }
}

void os_data_segments(void (*fn)(void *start, void *end)) {
  for (int i = 0; i < ndata_segs; i++)
    rt_ranges_minus(data_segs[i].start, data_segs[i].end, (const uintptr_t (*)[2])noptr, nnoptr, touched_ranges, fn);
}

typedef struct {
  void (*fn)(void *);
  void *arg;
} thread_start;

// os_thread_exit returns from thread_entry by longjmp: the runtime has no
// unwind tables, so pthread_exit's forced unwind (glibc) cannot walk its
// frames. Returning runs the thread's key destructors as pthread_exit does.
static __thread jmp_buf *thread_exit_jb;

static void *thread_entry(void *p) {
  thread_start ts = *(thread_start *)p;
  free(p);
  jmp_buf jb;
  if (setjmp(jb) == 0) {
    thread_exit_jb = &jb;
    ts.fn(ts.arg);
  }
  return NULL;
}

void os_thread_exit(void) {
  if (thread_exit_jb) longjmp(*thread_exit_jb, 1);
  pthread_exit(NULL);  // not a runtime thread
}

bool os_thread_create(void (*fn)(void *), void *arg, uintptr_t stacksize) {
  pthread_attr_t attr;
  pthread_attr_init(&attr);
  pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
  if (stacksize) pthread_attr_setstacksize(&attr, stacksize);
  thread_start *ts = malloc(sizeof *ts);
  if (!ts) return false;
  ts->fn = fn;
  ts->arg = arg;
  pthread_t t;
  int r = pthread_create(&t, &attr, thread_entry, ts);
  pthread_attr_destroy(&attr);
  if (r != 0) {
    free(ts);
    return false;
  }
  return true;
}

#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
intptr_t os_syscall6(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, uintptr_t a4,
                     uintptr_t a5, uintptr_t a6) {
  // Darwin has no stable raw syscall ABI; libc syscall() is the supported path.
  extern int syscall(int, ...);
  errno = 0;
  long r = syscall((int)num, a1, a2, a3, a4, a5, a6);
  if (r == -1 && errno != 0) return -(intptr_t)errno;
  return (intptr_t)r;
}
#pragma clang diagnostic pop

void os_nohuge(void *p, uintptr_t n) {
  (void)p;
  (void)n;
}

#endif
