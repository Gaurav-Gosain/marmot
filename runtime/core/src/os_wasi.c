// os_wasi.c: the OS layer on WASI preview 1 (wasip1/wasm), without a libc.
//
// One thread: there is one M, no signals, no sysmon and no other threads.
// Memory is the module's linear memory, which only grows (memory.grow) and
// arrives zeroed: os_map, os_reserve and os_commit grow it, os_unmap and
// os_release keep the pages (the runtime's own free lists reuse them).
// Clocks, sleeping, output and exit go through the wasi_snapshot_preview1
// imports.

#include "internal.h"

#if RT_OS_WASI

#include <stddef.h>

size_t strlen(const char *s);

#define WASI(name) __attribute__((import_module("wasi_snapshot_preview1"), import_name(#name)))

typedef struct {
  const void *buf;
  uint32_t len;
} wasi_ciovec;

WASI(fd_write) int32_t wasi_fd_write(int32_t fd, const wasi_ciovec *iovs, uint32_t n, uint32_t *written);
WASI(clock_time_get) int32_t wasi_clock_time_get(uint32_t id, uint64_t precision, uint64_t *time);
WASI(poll_oneoff) int32_t wasi_poll_oneoff(const void *in, void *out, uint32_t n, uint32_t *nevents);
WASI(proc_exit) void wasi_proc_exit(int32_t code) NORETURN;

enum { CLOCK_REALTIME = 0, CLOCK_MONOTONIC = 1 };
// WASI errno values (preview 1), negated in results as elsewhere.
enum { WASI_EBADF = 8, WASI_EINTR = 27, WASI_ENOSYS = 52, WASI_ENOTTY = 59 };

typedef struct {
  void *buf;
  uint32_t len;
} wasi_iovec;
WASI(fd_read) int32_t wasi_fd_read(int32_t fd, const wasi_iovec *iovs, uint32_t n, uint32_t *nread);
WASI(fd_close) int32_t wasi_fd_close(int32_t fd);
typedef struct {
  uint8_t filetype;
  uint8_t pad;
  uint16_t flags;
  uint8_t pad2[4];
  uint64_t rights_base;
  uint64_t rights_inheriting;
} wasi_fdstat;
WASI(fd_fdstat_get) int32_t wasi_fd_fdstat_get(int32_t fd, wasi_fdstat *st);

WASI(args_sizes_get) int32_t wasi_args_sizes_get(uint32_t *argc, uint32_t *size);
WASI(args_get) int32_t wasi_args_get(char **argv, char *buf);
WASI(environ_sizes_get) int32_t wasi_environ_sizes_get(uint32_t *n, uint32_t *size);
WASI(environ_get) int32_t wasi_environ_get(char **env, char *buf);

// The runtime's page: memory is handed out in these (a wasm page is 64 KiB,
// too coarse for stacks and tables).
RT_NOTPTR uintptr_t rt_pagesize = 4096;
RT_DATA int32_t trace_fd = -1;  // no wakeup trace on WASI
void trace_init(void) {}
void trace_frames(void *fp, uint64_t pc[TRACE_FRAMES]) { __builtin_memset(pc, 0, 8 * TRACE_FRAMES); }
void trace_wake_record(const trace_why *w) {}
RT_ROOT rt_m *rt_wasi_m;  // the current M (one thread)

void setm(rt_m *m) { rt_wasi_m = m; }

void os_init(void) {}

// Memory handed out so far ends at brk_cur; linear memory ends at brk_end.
RT_NOTPTR static uintptr_t brk_cur, brk_end;

// n bytes (rounded up to pages) of new zeroed memory, or NULL: what is left
// of linear memory, grown in wasm pages as needed.
static void *grow(uintptr_t n) {
  uintptr_t mem = __builtin_wasm_memory_size(0) << 16;
  if (mem != brk_end) brk_cur = brk_end = mem;  // first call
  if (n > ((uintptr_t)3 << 30)) return NULL;
  n = (n + 4095) & ~(uintptr_t)4095;
  if (n > brk_end - brk_cur) {
    uintptr_t pages = (n - (brk_end - brk_cur) + 65535) >> 16;
    if ((brk_end >> 16) + pages > 65535) return NULL;  // past 4 GiB - 64 KiB
    if (__builtin_wasm_memory_grow(0, pages) == (uintptr_t)-1) return NULL;
    brk_end += pages << 16;
  }
  void *p = (void *)brk_cur;
  brk_cur += n;
  return p;
}

void *os_reserve(uintptr_t n) { return grow(n); }
bool os_commit(void *p, uintptr_t n) { return true; }
void *os_map(uintptr_t n) { return grow(n); }
void os_unmap(void *p, uintptr_t n) {}
void os_release(void *p, uintptr_t n) {}
void os_protect_none(void *p, uintptr_t n) {}
void os_protect_rw(void *p, uintptr_t n) {}

int32_t os_ncpu(void) { return 1; }
int32_t os_cgroup_cpu_limit(void) { return 0; }
bool os_has_dit(void) { return false; }

int64_t os_nanotime(void) {
  uint64_t t = 0;
  wasi_clock_time_get(CLOCK_MONOTONIC, 1, &t);
  return (int64_t)t;
}

void os_walltime(int64_t *sec, int32_t *nsec) {
  uint64_t t = 0;
  wasi_clock_time_get(CLOCK_REALTIME, 1, &t);
  *sec = (int64_t)(t / 1000000000);
  *nsec = (int32_t)(t % 1000000000);
}

void os_write_err(const void *buf, uintptr_t n) {
  wasi_ciovec iov = {buf, (uint32_t)n};
  uint32_t w;
  wasi_fd_write(2, &iov, 1, &w);
}

void os_exit(int32_t code) { wasi_proc_exit(code); }

// A relative clock subscription (poll_oneoff's layout for wasm32).
typedef struct {
  uint64_t userdata;
  uint8_t tag;  // 0: clock
  uint8_t pad[7];
  uint32_t id;
  uint32_t pad2;
  uint64_t timeout;
  uint64_t precision;
  uint16_t flags;  // 0: relative
  uint8_t pad3[6];
} wasi_subscription;

typedef struct {
  uint64_t userdata;
  uint16_t error;
  uint8_t type;
  uint8_t pad[5];
  uint64_t nbytes;
  uint16_t flags;
  uint8_t pad2[6];
} wasi_event;

static void sleep_ns(int64_t ns) {
  if (ns <= 0) return;
  wasi_subscription s;
  __builtin_memset(&s, 0, sizeof s);
  s.tag = 0;
  s.id = CLOCK_MONOTONIC;
  s.timeout = (uint64_t)ns;
  wasi_event e;
  uint32_t n;
  wasi_poll_oneoff(&s, &e, 1, &n);
}

// With one thread nothing else can change *addr while we wait: a wait
// with a timeout sleeps (the scheduler waits for its next timer this way);
// one without returns at once, as a spurious wakeup.
void os_futex_wait(_Atomic uint32_t *addr, uint32_t val, int64_t ns) {
  if (atomic_load(addr) != val) return;
  if (ns > 0) sleep_ns(ns);
}

void os_futex_wake(_Atomic uint32_t *addr, bool all) {}

void os_usleep(uint32_t us) { sleep_ns((int64_t)us * 1000); }

void os_yield(void) {}

// Data and bss: from the start of the data segment to the end of the data
// (wasm-ld's __global_base and __data_end).
extern char __global_base[] __attribute__((weak));
extern char __data_end[] __attribute__((weak));
void os_data_segments_init(void) {}

void *os_gcvars(uintptr_t *bytes) {
  *bytes = 0;
  return NULL;
}

// Package variables without pointers: codegen puts those with data in
// marmot_noptrdata (codegen/noptr.go). wasm-ld places this section, named as
// a C identifier, after .data and before .bss, and defines its bounds. Not
// scanned: the heap starts at a low address here, so small integers in
// these variables (a unicode table) read as heap addresses and kept garbage
// alive. Weak: a module without it has both bounds 0.
extern char __start_marmot_noptrdata[] __attribute__((weak));
extern char __stop_marmot_noptrdata[] __attribute__((weak));

// The runtime's own statics, but for RT_ROOT ones (internal.h): not
// scanned, so that its counters do not read as heap addresses.
extern char __start_marmot_rtdata[] __attribute__((weak));
extern char __stop_marmot_rtdata[] __attribute__((weak));
extern char __start_marmot_rtnoptr[] __attribute__((weak));
extern char __stop_marmot_rtnoptr[] __attribute__((weak));

// The bounds of .rodata, start and end, written into the linked module by
// the driver and by the /play build (wasmfile.RodataBounds, build.js
// rodataBounds): wasm-ld defines no symbol for the end of .rodata. Constant
// data holds no heap address, and in a low heap its bytes (string tails,
// small integers) read as heap addresses. The record is a tag ("marmotRO",
// so tests find it in a final module, whose segments wasm-opt may split
// and rename) and the bounds. Until a link writes them they are {1, 0}, an
// empty range, and the scan covers .rodata as before. volatile: a whole
// program build must not fold the initial value.
__attribute__((section("marmot_wasmlayout"), used, aligned(4)))
volatile uint32_t rt_wasmlayout[4] = {0x6d72616d, 0x4f52746f, 1, 0};

void os_data_segments(void (*fn)(void *start, void *end)) {
  if (!__data_end) return;
  // Addresses as integers: comparing pointers to different objects is
  // undefined in C, and the compiler may fold it.
  uintptr_t lo = __global_base ? (uintptr_t)__global_base : 1024, hi = (uintptr_t)__data_end;
  enum { NSKIP = 4 };
  uintptr_t skip[NSKIP][2] = {
      {(uintptr_t)__start_marmot_noptrdata, (uintptr_t)__stop_marmot_noptrdata},
      {rt_wasmlayout[2], rt_wasmlayout[3]},
      {(uintptr_t)__start_marmot_rtdata, (uintptr_t)__stop_marmot_rtdata},
      {(uintptr_t)__start_marmot_rtnoptr, (uintptr_t)__stop_marmot_rtnoptr},
  };
  __asm__("" : "+r"(lo), "+r"(hi));
  for (int i = 0; i < NSKIP; i++) __asm__("" : "+r"(skip[i][0]), "+r"(skip[i][1]));
  // The skipped ranges in address order.
  for (int i = 1; i < NSKIP; i++)
    for (int j = i; j > 0 && skip[j][0] < skip[j - 1][0]; j--) {
      uintptr_t t0 = skip[j][0], t1 = skip[j][1];
      skip[j][0] = skip[j - 1][0], skip[j][1] = skip[j - 1][1];
      skip[j - 1][0] = t0, skip[j - 1][1] = t1;
    }
  for (int i = 0; i < NSKIP; i++) {
    uintptr_t a = skip[i][0], b = skip[i][1];
    if (!a || b <= a || a >= hi || b <= lo) continue;
    if (a > lo) fn((void *)lo, (void *)a);
    if (b > lo) lo = b;
  }
  if (lo < hi) fn((void *)lo, (void *)hi);
}

bool os_thread_create(void (*fn)(void *), void *arg, uintptr_t stacksize) { return false; }
void os_thread_exit(void) { __builtin_trap(); }  // one thread: never ends

intptr_t os_syscall6(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, uintptr_t a4,
                     uintptr_t a5, uintptr_t a6) {
  return -WASI_ENOSYS;  // ENOSYS: no raw system calls on WASI
}

// ---- what signal.c and prof.c give other targets (netpoll.c has a WASI part) ----

static void (*sigpanic_fn)(uintptr_t addr, int32_t kind);
RT_API void rt_set_sigpanic(void (*fn)(uintptr_t addr, int32_t kind)) { sigpanic_fn = fn; }
void signal_init(void) {}
void signal_init_thread(rt_m *m) {}
void signal_preempt(rt_m *m) {}
void signal_check_stuck(void) {}
bool signal_waiting(void) { return false; }
bool signal_deliver(void) { return false; }
void signal_raise_sigpipe(void) {}
RT_API void rt_sigpipe(void) {}
RT_API void rt_before_fork(void) {}  // no fork on WASI
RT_API int32_t rt_signal_idle(void) { return 1; }
RT_API void rt_after_fork(void) {}
RT_API void rt_after_fork_in_child(void) {}
RT_API int32_t rt_signal_enable(int32_t sig) { return -WASI_ENOSYS; }
RT_API int32_t rt_signal_disable(int32_t sig) { return -WASI_ENOSYS; }
RT_API int32_t rt_signal_ignore(int32_t sig) { return -WASI_ENOSYS; }
RT_API int32_t rt_signal_ignored(int32_t sig) { return 0; }
// No signal ever arrives: the receiving goroutine waits forever.
RT_API int32_t rt_signal_recv(void) {
  for (;;) rt_park(0, 0);
}

void prof_thread_start(rt_m *m) {}
RT_API int32_t rt_prof_start(int32_t hz) { return -WASI_ENOSYS; }
RT_API void rt_prof_stop(void) {}
RT_API void *rt_prof_take_tag(intptr_t i) { return NULL; }
RT_API intptr_t rt_prof_read(uint64_t *buf, intptr_t n, int64_t *ntagsp) {
  *ntagsp = 0;
  return -1;
}
RT_API void rt_prof_set_labels_offset(intptr_t off) {}

// ---- what io.c and libcall.c give other targets ----

RT_API intptr_t rt_write(int32_t fd, const void *buf, uintptr_t n) {
  wasi_ciovec iov = {buf, (uint32_t)n};
  uint32_t w = 0;
  int32_t e = wasi_fd_write(fd, &iov, 1, &w);
  return e ? -(intptr_t)e : (intptr_t)w;
}

RT_API intptr_t rt_read(int32_t fd, void *buf, uintptr_t n) {
  wasi_iovec iov = {buf, (uint32_t)n};
  uint32_t r = 0;
  int32_t e = wasi_fd_read(fd, &iov, 1, &r);
  return e ? -(intptr_t)e : (intptr_t)r;
}

// A character device (filetype 2) is the closest WASI has to a terminal.
RT_API int32_t rt_isatty(int32_t fd) {
  wasi_fdstat st;
  return wasi_fd_fdstat_get(fd, &st) == 0 && st.filetype == 2;
}

// ---- files: WASI opens a path relative to a preopened directory ----

typedef struct {
  uint8_t tag;  // 0: directory
  uint8_t pad[3];
  uint32_t len;  // of its name
} wasi_prestat;
WASI(fd_prestat_get) int32_t wasi_fd_prestat_get(int32_t fd, wasi_prestat *st);
WASI(fd_prestat_dir_name) int32_t wasi_fd_prestat_dir_name(int32_t fd, char *buf, uint32_t len);
WASI(path_open)
int32_t wasi_path_open(int32_t dirfd, uint32_t lookup, const char *path, uint32_t len, uint32_t oflags,
                       uint64_t rights, uint64_t inheriting, uint32_t fdflags, int32_t *fd);

enum { WASI_ENOENT = 44 };

// The preopened directory (fds from 3 up) that holds path, with *rel set to
// the rest of path: the longest name that is a prefix of an absolute path,
// or "." for a relative one. -1 if none.
static int32_t preopen_find(const char *path, const char **rel) {
  int32_t best = -1;
  uint32_t bestlen = 0;
  for (int32_t fd = 3;; fd++) {
    wasi_prestat st;
    if (wasi_fd_prestat_get(fd, &st) != 0) break;
    char name[256];
    if (st.tag != 0 || st.len >= sizeof name || wasi_fd_prestat_dir_name(fd, name, st.len) != 0) continue;
    uint32_t n = st.len;
    while (n > 1 && name[n - 1] == '/') n--;
    if (path[0] != '/') {
      if ((n == 1 && name[0] == '.') || n == 0) {
        *rel = path;
        return fd;
      }
      continue;
    }
    if (n == 1 && name[0] == '/') n = 0;  // the root: every absolute path
    uint32_t i = 0;
    while (i < n && path[i] == name[i]) i++;
    if (i < n || (path[n] != '/' && path[n] != 0)) continue;
    if (best < 0 || n > bestlen) {
      best = fd;
      bestlen = n;
    }
  }
  if (best >= 0) {
    const char *r = path + bestlen;
    while (*r == '/') r++;
    *rel = *r ? r : ".";
  }
  return best;
}

// flags as on Linux (O_WRONLY 1, O_RDWR 2, O_CREAT 0100, O_EXCL 0200,
// O_TRUNC 01000, O_APPEND 02000); mode is ignored (WASI has none).
RT_API intptr_t rt_open(const char *path, int32_t flags, uint32_t mode) {
  const char *rel;
  int32_t dir = preopen_find(path, &rel);
  if (dir < 0) return -WASI_ENOENT;
  uint32_t oflags = (flags & 0100 ? 1 : 0) | (flags & 0200 ? 4 : 0) | (flags & 01000 ? 8 : 0);
  uint32_t fdflags = flags & 02000 ? 1 : 0;
  uint64_t read = (1ull << 1) | (1ull << 2) | (1ull << 21);  // fd_read, fd_seek, fd_filestat_get
  uint64_t write = (1ull << 6) | (1ull << 2) | (1ull << 21);  // fd_write, fd_seek, fd_filestat_get
  uint64_t rights = (flags & 3) == 0 ? read : (flags & 3) == 1 ? write : read | write;
  int32_t fd = -1;
  int32_t e = wasi_path_open(dir, 1 /* follow symlinks */, rel, (uint32_t)strlen(rel), oflags, rights, 0,
                             fdflags, &fd);
  return e ? -(intptr_t)e : fd;
}

RT_API intptr_t rt_close(int32_t fd) {
  int32_t e = wasi_fd_close(fd);
  return e ? -(intptr_t)e : 0;
}

RT_API intptr_t rt_syscall(uintptr_t num, uintptr_t a1, uintptr_t a2, uintptr_t a3, uintptr_t a4,
                           uintptr_t a5, uintptr_t a6) {
  return -WASI_ENOSYS;
}

RT_API int64_t rt_nanotime(void) { return os_nanotime(); }
RT_API void rt_walltime(int64_t *sec, int32_t *nsec) { os_walltime(sec, nsec); }

RT_API intptr_t rt_libcall_raw(void *fn, const uintptr_t *args, int32_t nargs, int32_t nfixed,
                               int32_t *err) {
  *err = WASI_ENOSYS;
  return -1;
}
RT_API intptr_t rt_libcall(void *fn, const uintptr_t *args, int32_t nargs, int32_t nfixed,
                           int32_t *err) {
  *err = WASI_ENOSYS;
  return -1;
}
RT_API intptr_t rt_libcall_f64(void *fn, const uintptr_t *args, double f0, int32_t *err) {
  *err = WASI_ENOSYS;
  return -1;
}

// ---- program entry ----

void rt_wasi_main(int argc, char **argv, char **envp);

static void wasi_main(void *arg) {
  uint32_t argc = 0, asize = 0, envc = 0, esize = 0;
  wasi_args_sizes_get(&argc, &asize);
  wasi_environ_sizes_get(&envc, &esize);
  char **argv = grow((argc + 1 + envc + 1) * sizeof(char *) + asize + esize);
  if (!argv) os_exit(2);
  char **envp = argv + argc + 1;
  char *abuf = (char *)(envp + envc + 1);
  wasi_args_get(argv, abuf);
  wasi_environ_get(envp, abuf + asize);
  argv[argc] = NULL;
  envp[envc] = NULL;
  rt_wasi_main((int)argc, argv, envp);
}

// The module's entry: every context runs on top of rt_ctx_start's loop.
RT_API void _start(void) { rt_ctx_start(wasi_main, NULL); }

#if !RT_WASM_JSPI
extern bool rt_wasm_reactor;
void rt_ctx_start_host(void (*fn)(void *), void *arg, uintptr_t lo, uintptr_t hi);

// The entry of a reactor (-buildmode=c-shared, wasmhost.c): start the
// runtime and run the package initializers, then return to the host. The
// scheduler gets a stack of its own: the host's stack holds the frames of
// the exported calls that resume it.
#define HOST_G0_STACK ((uintptr_t)256 << 10)
RT_API void _initialize(void) {
  if (rt_wasm_reactor) return;
  rt_wasm_reactor = true;
  char *st = grow(HOST_G0_STACK);
  if (!st) os_exit(2);
  rt_ctx_start_host(wasi_main, NULL, (uintptr_t)st, (uintptr_t)st + HOST_G0_STACK);
}
#endif

// ---- the C library functions the compiler calls (no libc here) ----
// memory.copy and memory.fill (bulk memory) do the work; the loops are
// kept from being turned back into calls of themselves.
#define NOBUILTIN __attribute__((no_builtin))

RT_API void *memcpy(void *restrict d, const void *restrict s, size_t n) {
  __builtin_memcpy(d, s, n);
  return d;
}

RT_API void *memmove(void *d, const void *s, size_t n) {
  __builtin_memmove(d, s, n);
  return d;
}

RT_API void *memset(void *d, int c, size_t n) {
  __builtin_memset(d, c, n);
  return d;
}

NOBUILTIN RT_API int memcmp(const void *a, const void *b, size_t n) {
  const unsigned char *x = a, *y = b;
  for (size_t i = 0; i < n; i++)
    if (x[i] != y[i]) return x[i] < y[i] ? -1 : 1;
  return 0;
}

RT_API int bcmp(const void *a, const void *b, size_t n) { return memcmp(a, b, n); }

// 128-bit multiply (compiler-rt's; there is no builtins library here).
typedef unsigned __int128 u128;
RT_API u128 __multi3(u128 a, u128 b) {
  uint64_t al = (uint64_t)a, ah = (uint64_t)(a >> 64), bl = (uint64_t)b, bh = (uint64_t)(b >> 64);
  uint64_t a0 = al & 0xffffffff, a1 = al >> 32, b0 = bl & 0xffffffff, b1 = bl >> 32;
  uint64_t p00 = a0 * b0, p01 = a0 * b1, p10 = a1 * b0, p11 = a1 * b1;
  uint64_t mid = (p00 >> 32) + (uint32_t)p01 + (uint32_t)p10;
  uint64_t lo = (mid << 32) | (uint32_t)p00;
  uint64_t hi = p11 + (p01 >> 32) + (p10 >> 32) + (mid >> 32) + al * bh + ah * bl;
  return ((u128)hi << 64) | lo;
}

NOBUILTIN RT_API size_t strlen(const char *s) {
  size_t n = 0;
  while (s[n]) n++;
  return n;
}

NOBUILTIN RT_API int strcmp(const char *a, const char *b) {
  while (*a && *a == *b) a++, b++;
  return (unsigned char)*a - (unsigned char)*b;
}

NOBUILTIN RT_API int strncmp(const char *a, const char *b, size_t n) {
  for (; n; n--, a++, b++) {
    if (*a != *b) return (unsigned char)*a - (unsigned char)*b;
    if (!*a) return 0;
  }
  return 0;
}

void os_nohuge(void *p, uintptr_t n) {
  (void)p;
  (void)n;
}

#endif
