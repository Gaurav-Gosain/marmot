// os_linux.c: OS layer for linux (amd64 and arm64).
// Status: linux/amd64 tested on a remote machine; linux/arm64 compile-checked only.

#include "internal.h"


#if RT_OS_LINUX

#include <setjmp.h>

#include <errno.h>
#include <fcntl.h>
#include <link.h>
#ifdef __GLIBC__
// From glibc malloc.h (the runtime's own malloc.h shadows it on -Isrc).
int mallopt(int param, int value);
#define M_ARENA_MAX (-8)
#endif
#include <linux/futex.h>
#include <pthread.h>
#include <sched.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/auxv.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

uintptr_t rt_pagesize;
uintptr_t rt_m_tlsoff;
// Static TLS: its offset from the thread pointer is the same in every thread.
__attribute__((tls_model("initial-exec"))) _Thread_local rt_m *rt_tls_m;

static uintptr_t thread_pointer(void) {
  uintptr_t tp;
#if RT_ARCH_AMD64
  __asm__ volatile("movq %%fs:0, %0" : "=r"(tp));
#else
  __asm__ volatile("mrs %0, tpidr_el0" : "=r"(tp));
#endif
  return tp;
}

void tls_init(void) {
  rt_m_tlsoff = (uintptr_t)&rt_tls_m - thread_pointer();
  rt_tls_m = NULL;
  if (getm() != NULL) {
    static const char msg[] = "fatal error: unexpected TLS layout\n";
    os_write_err(msg, sizeof msg - 1);
    os_exit(2);
  }
}

void setm(rt_m *m) { rt_tls_m = m; }

void os_init(void) {
  tls_init();
#ifdef __GLIBC__
  // One malloc arena: every thread that calls into libc malloc would get its
  // own 64 MiB arena, and with transparent huge pages on its first touch
  // commits 2 MiB. The runtime itself does not use malloc.
  mallopt(M_ARENA_MAX, 1);
#endif
  long ps = sysconf(_SC_PAGESIZE);
  rt_pagesize = ps > 0 ? (uintptr_t)ps : 4096;
}

void *os_reserve(uintptr_t n) {
  void *p = mmap(NULL, n, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
  return p == MAP_FAILED ? NULL : p;
}

bool os_commit(void *p, uintptr_t n) { return mprotect(p, n, PROT_READ | PROT_WRITE) == 0; }

void *os_map(uintptr_t n) {
  void *p = mmap(NULL, n, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1,
                 0);
  return p == MAP_FAILED ? NULL : p;
}

void os_unmap(void *p, uintptr_t n) { munmap(p, n); }

// With transparent huge pages on, touching one page of a large mapping can
// commit a whole 2 MiB page: a goroutine stack that uses a few KiB would
// cost 2 MiB.
void os_nohuge(void *p, uintptr_t n) { madvise(p, n, MADV_NOHUGEPAGE); }

// Only whole pages inside [p, p+n). Reads afterwards return zero.
void os_release(void *p, uintptr_t n) {
  uintptr_t lo = ((uintptr_t)p + rt_pagesize - 1) & ~(rt_pagesize - 1);
  uintptr_t hi = ((uintptr_t)p + n) & ~(rt_pagesize - 1);
  if (hi > lo) madvise((void *)lo, hi - lo, MADV_DONTNEED);
}

#if RT_RACE
void *os_reserve_at(uintptr_t addr, uintptr_t n) {
  void *p = mmap((void *)addr, n, PROT_NONE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE | MAP_FIXED_NOREPLACE, -1, 0);
  return p == (void *)addr ? p : NULL;
}
#endif

void os_protect_none(void *p, uintptr_t n) { mprotect(p, n, PROT_NONE); }
void os_protect_rw(void *p, uintptr_t n) { mprotect(p, n, PROT_READ | PROT_WRITE); }

int32_t os_ncpu(void) {
  cpu_set_t set;
  if (sched_getaffinity(0, sizeof set, &set) == 0) {
    int n = CPU_COUNT(&set);
    if (n > 0) return n;
  }
  long n = sysconf(_SC_NPROCESSORS_ONLN);
  return n > 0 ? (int32_t)n : 1;
}

// ---- cgroup CPU limit (GOMAXPROCS default, as gc's internal/runtime/cgroup) ----

// The limit files of the process's own (leaf) cgroup, found once: the cpu
// controller of cgroup v1 if there is one, else cgroup v2.
static char cg_quota[512], cg_period[512];  // v1: two files; v2: cpu.max in cg_quota
static int cg_state;                        // 0 not looked, 1 v2, 2 v1, -1 none

// Reads fd line by line into line (cut at its size); returns the length, or
// -1 at the end. buf/pos/len are the caller's read buffer.
typedef struct { int fd; char buf[1024]; int pos, len; } cg_reader;

static int cg_line(cg_reader *r, char *line, int cap) {
  int n = 0;
  for (;;) {
    if (r->pos == r->len) {
      ssize_t k = read(r->fd, r->buf, sizeof r->buf);
      if (k <= 0) return n ? n : -1;
      r->pos = 0;
      r->len = (int)k;
    }
    char c = r->buf[r->pos++];
    if (c == '\n') break;
    if (n < cap - 1) line[n++] = c;
  }
  line[n] = 0;
  return n;
}

static bool cg_streq(const char *a, const char *b) {
  while (*a && *a == *b) a++, b++;
  return *a == *b;
}

// Whether the comma list s (up to end) has the item w.
static bool cg_has(const char *s, const char *end, const char *w) {
  while (s < end) {
    const char *e = s;
    while (e < end && *e != ',') e++;
    const char *p = s, *q = w;
    while (p < e && *q && *p == *q) p++, q++;
    if (p == e && !*q) return true;
    s = e + 1;
  }
  return false;
}

// dst = mount + (path relative to root); false if path is outside root.
static bool cg_join(char *dst, int cap, const char *mount, const char *root, const char *path) {
  int rl = 0;
  while (root[rl]) rl++;
  if (!(rl == 1 && root[0] == '/')) {
    for (int i = 0; i < rl; i++)
      if (path[i] != root[i]) return false;
    if (path[rl] != 0 && path[rl] != '/') return false;
    path += rl;
  }
  int n = 0;
  for (const char *s = mount; *s && n < cap - 1; s++) dst[n++] = *s;
  for (const char *s = path; *s && n < cap - 1; s++) dst[n++] = *s;
  dst[n] = 0;
  return n < cap - 64;
}

static void cg_find(void) {
  static char line[1024], v1path[512], v2path[512];
  bool v1 = false, v2 = false;
  cg_reader r = {.fd = open("/proc/self/cgroup", O_RDONLY | O_CLOEXEC)};
  if (r.fd < 0) return;
  while (cg_line(&r, line, sizeof line) >= 0) {
    char *a = line;
    while (*a && *a != ':') a++;
    if (!*a) continue;
    char *b = a + 1;
    while (*b && *b != ':') b++;
    if (!*b) continue;
    if (b == a + 1 && line[0] == '0' && a == line + 1) {
      int i = 0;
      for (char *s = b + 1; *s && i < (int)sizeof v2path - 1; s++) v2path[i++] = *s;
      v2path[i] = 0;
      v2 = true;
    } else if (cg_has(a + 1, b, "cpu")) {
      int i = 0;
      for (char *s = b + 1; *s && i < (int)sizeof v1path - 1; s++) v1path[i++] = *s;
      v1path[i] = 0;
      v1 = true;
    }
  }
  close(r.fd);
  if (!v1 && !v2) return;
  r = (cg_reader){.fd = open("/proc/self/mountinfo", O_RDONLY | O_CLOEXEC)};
  if (r.fd < 0) return;
  while (cg_line(&r, line, sizeof line) >= 0) {
    // id parent major:minor root mount options [optional...] - fstype source superoptions
    char *f[6];
    int nf = 0;
    char *s = line;
    while (nf < 6 && *s) {
      f[nf++] = s;
      while (*s && *s != ' ') s++;
      if (*s) *s++ = 0;
    }
    if (nf < 6) continue;
    char *dash = s;
    while (*dash && !(dash[0] == '-' && dash[1] == ' ' && dash[-1] == ' ')) dash++;
    if (!*dash) continue;
    char *fstype = dash + 2, *e = fstype;
    while (*e && *e != ' ') e++;
    if (!*e) continue;
    *e = 0;
    char *src = e + 1;
    while (*src && *src != ' ') src++;
    char *super = *src ? src + 1 : src, *superend = super;
    while (*superend) superend++;
    if (v1 && cg_streq(fstype, "cgroup") && cg_has(super, superend, "cpu")) {
      if (cg_join(cg_quota, sizeof cg_quota, f[4], f[3], v1path) &&
          cg_join(cg_period, sizeof cg_period, f[4], f[3], v1path)) {
        char *q = cg_quota, *p = cg_period;
        while (*q) q++;
        while (*p) p++;
        const char *qa = "/cpu.cfs_quota_us", *pa = "/cpu.cfs_period_us";
        while ((*q++ = *qa++)) {
        }
        while ((*p++ = *pa++)) {
        }
        cg_state = 2;
        break;
      }
    } else if (v2 && !v1 && cg_streq(fstype, "cgroup2")) {
      if (cg_join(cg_quota, sizeof cg_quota, f[4], f[3], v2path)) {
        char *q = cg_quota;
        while (*q) q++;
        const char *qa = "/cpu.max";
        while ((*q++ = *qa++)) {
        }
        cg_state = 1;
        break;
      }
    }
  }
  close(r.fd);
}

// Reads one or two decimal numbers from a file; "max" or a negative number
// reads as -1. Returns how many it read.
static int cg_nums(const char *path, int64_t *a, int64_t *b) {
  char buf[64];
  int fd = open(path, O_RDONLY | O_CLOEXEC);
  if (fd < 0) return 0;
  ssize_t k = read(fd, buf, sizeof buf - 1);
  close(fd);
  if (k <= 0) return 0;
  buf[k] = 0;
  int got = 0;
  const char *s = buf;
  int64_t *out[2] = {a, b};
  while (got < 2 && *s) {
    while (*s == ' ' || *s == '\n') s++;
    if (!*s) break;
    int64_t v = 0;
    if (s[0] == 'm' && s[1] == 'a' && s[2] == 'x') {
      v = -1;
      s += 3;
    } else {
      bool neg = *s == '-';
      if (neg) s++;
      if (*s < '0' || *s > '9') break;
      while (*s >= '0' && *s <= '9') v = v * 10 + (*s++ - '0');
      if (neg) v = -1;
    }
    if (out[got]) *out[got] = v;
    got++;
  }
  return got;
}

// The CPU limit of the process's cgroup (quota/period rounded up), or 0 for
// none: the leaf cgroup only, found at the first call, as in gc.
int32_t os_cgroup_cpu_limit(void) {
  if (cg_state == 0) {
    cg_state = -1;
    cg_find();
  }
  int64_t q = -1, p = 0;
  if (cg_state == 1) {
    if (cg_nums(cg_quota, &q, &p) < 2) return 0;
  } else if (cg_state == 2) {
    if (cg_nums(cg_quota, &q, NULL) < 1 || cg_nums(cg_period, &p, NULL) < 1) return 0;
  } else {
    return 0;
  }
  if (q <= 0 || p <= 0) return 0;
  int64_t n = (q + p - 1) / p;
  return n > 1 << 20 ? 1 << 20 : (int32_t)n;
}

bool os_has_dit(void) {
#if defined(__aarch64__)
  return (getauxval(AT_HWCAP) & (1ul << 24)) != 0;  // HWCAP_DIT
#else
  return false;
#endif
}

int64_t os_nanotime(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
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
  struct timespec ts, *tsp = NULL;
  if (ns >= 0) {
    ts.tv_sec = ns / 1000000000;
    ts.tv_nsec = ns % 1000000000;
    tsp = &ts;
  }
  syscall(SYS_futex, (void *)addr, FUTEX_WAIT_PRIVATE, val, tsp, NULL, 0);
}

// Every wake must reach the sleepers: the caller has already changed the
// word, so a lost wake leaves them asleep for good. An interrupted call is
// retried, and any other failure stops the program with a report instead of
// hanging it. errno is kept: a signal handler can wake.
void os_futex_wake(_Atomic uint32_t *addr, bool all) {
  int e = errno;
  while (syscall(SYS_futex, (void *)addr, FUTEX_WAKE_PRIVATE, all ? INT32_MAX : 1, NULL, NULL, 0) < 0) {
    if (errno != EINTR) rt_throw("runtime: futex wake failed");
  }
  errno = e;
}

void os_usleep(uint32_t us) { usleep(us); }

void os_yield(void) { sched_yield(); }

// The main program's writable segments, found once at startup. A
// collection must not call dl_iterate_phdr: it runs with the world stopped,
// and a thread stopped by a signal inside dlopen holds the loader lock.
static struct {
  uintptr_t start, end;
} data_segs[16];
static int ndata_segs;

static int phdr_cb(struct dl_phdr_info *info, size_t size, void *data) {
  // The first object is the main program.
  for (int i = 0; i < info->dlpi_phnum; i++) {
    const ElfW(Phdr) *ph = &info->dlpi_phdr[i];
    if (ph->p_type == PT_LOAD && (ph->p_flags & PF_W)) {
      if (ndata_segs == (int)(sizeof data_segs / sizeof data_segs[0]))
        rt_throw("os_data_segments_init: too many writable segments");
      uintptr_t start = info->dlpi_addr + ph->p_vaddr;
      data_segs[ndata_segs].start = start;
      data_segs[ndata_segs].end = start + ph->p_memsz;
      ndata_segs++;
    }
  }
  // The loader makes the RELRO part read-only once it has relocated it. It
  // holds the compiler's constants (type descriptors, itabs, tables) and the
  // GOT, never a heap pointer.
  for (int i = 0; i < info->dlpi_phnum; i++) {
    const ElfW(Phdr) *ph = &info->dlpi_phdr[i];
    if (ph->p_type != PT_GNU_RELRO) continue;
    uintptr_t lo = info->dlpi_addr + ph->p_vaddr, hi = lo + ph->p_memsz;
    for (int j = 0; j < ndata_segs; j++)
      if (data_segs[j].start >= lo && data_segs[j].start < hi)
        data_segs[j].start = hi < data_segs[j].end ? hi : data_segs[j].end;
  }
  return 1;  // stop after the main program
}

// Package variables without pointers (MARMOT_NOPTR=1 builds): the driver's
// linker script gathers them between these symbols, and the collector skips
// them, as gc skips noptrdata and noptrbss. Weak: a program linked without
// the script has none.
extern char marmot_noptrdata_start[] __attribute__((weak));
extern char marmot_noptrdata_end[] __attribute__((weak));
extern char marmot_noptrbss_start[] __attribute__((weak));
extern char marmot_noptrbss_end[] __attribute__((weak));
static uintptr_t noptr[2][2];  // sorted by start
static int nnoptr;

// Addresses as integers: comparing pointers to two different objects is
// undefined in C, and the compiler may fold it.
static void noptr_add(uintptr_t a, uintptr_t b) {
  __asm__("" : "+r"(a), "+r"(b));
  if (!a || !b || b <= a) return;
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

extern char __start_marmot_gcvars[] __attribute__((weak));
extern char __stop_marmot_gcvars[] __attribute__((weak));

void *os_gcvars(uintptr_t *bytes) {
  uintptr_t a = (uintptr_t)__start_marmot_gcvars, b = (uintptr_t)__stop_marmot_gcvars;
  __asm__("" : "+r"(a), "+r"(b));
  if (!a || b <= a) return NULL;
  *bytes = b - a;
  return (void *)a;
}

void os_data_segments_init(void) {
  dl_iterate_phdr(phdr_cb, NULL);
  noptr_add((uintptr_t)marmot_noptrdata_start, (uintptr_t)marmot_noptrdata_end);
  noptr_add((uintptr_t)marmot_noptrbss_start, (uintptr_t)marmot_noptrbss_end);
}

// The runs of pages in [lo, hi) that can hold a heap pointer, from
// /proc/self/pagemap: present (bit 63) and not a page of the file (bit 61),
// or swapped (bit 62). A bss page
// nobody wrote is neither and holds zeros. A data page anyone wrote (the
// program, or the loader relocating it) is private anonymous memory, so
// present or swapped. A data page that was only read holds its link-time
// contents, which point into the image, never into the heap. So a 32 MB
// pointer-free bss array nobody uses costs nothing, as on darwin. Without
// pagemap (no /proc), everything is scanned.
static void touched_ranges(uintptr_t lo, uintptr_t hi, void (*fn)(void *start, void *end)) {
  uintptr_t ps = rt_pagesize, start = lo;  // runs begin at start, not before it
  lo &= ~(ps - 1);
  int fd = open("/proc/self/pagemap", O_RDONLY | O_CLOEXEC);
  if (fd < 0) {
    fn((void *)lo, (void *)hi);
    return;
  }
  uint64_t vec[512];
  uintptr_t run = 0;  // start of the current run of touched pages, 0: none
  for (uintptr_t at = lo; at < hi;) {
    uintptr_t n = (hi - at + ps - 1) / ps;
    if (n > sizeof vec / sizeof vec[0]) n = sizeof vec / sizeof vec[0];
    ssize_t r = pread(fd, vec, n * sizeof vec[0], (off_t)(at / ps * sizeof vec[0]));
    if (r < (ssize_t)sizeof vec[0]) {
      // Cannot tell: scan everything left.
      if (!run) run = at > start ? at : start;
      break;
    }
    n = (uintptr_t)r / sizeof vec[0];
    for (uintptr_t i = 0; i < n; i++, at += ps) {
      if ((vec[i] >> 62 & 1) || (vec[i] >> 61 & 5) == 4) {
        if (!run) run = at > start ? at : start;
      } else if (run) {
        fn((void *)run, (void *)at);
        run = 0;
      }
    }
  }
  close(fd);
  if (run) fn((void *)run, (void *)hi);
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

intptr_t os_syscall6(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, uintptr_t a4,
                     uintptr_t a5, uintptr_t a6) {
  long r = syscall((long)num, a1, a2, a3, a4, a5, a6);
  if (r == -1) return -(intptr_t)errno;
  return (intptr_t)r;
}

#endif
