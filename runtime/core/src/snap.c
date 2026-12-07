// Build-time init snapshot (MARMOT_INIT_SNAPSHOT=1 builds). Compiled into
// the runtime variant build/lib/snap only (make snap, RT_SNAP=1); the
// default runtime has none of this.
//
// A snapshot build links the program twice. B0 runs at build time in runner
// mode (MARMOT_SNAPSHOT_RUN=FILE): the package inits run with taint hooks,
// and at the cut the runner writes the init heap to FILE (dump format
// below). The driver turns the dump into snap.o and links B1, whose
// rt_snap_main copies the package variables into place and leaves the
// objects where they are, in the executable's data.
//
// marmot_main of a snapshot build:
//   runtime init; rt_snap_main(table, n, marmot_snapdata, &runtime.zerobase,
//   &runtime.hashkey, &os.Args or NULL);
//   init of every start package (in init order); main.init; rt_snap_done();
//   main.main
// Each package init calls rt_snap_enter(guard) after its imports' inits and
// rt_snap_leave(guard) before it returns.

#include "internal.h"

#if RT_SNAP

#include <signal.h>
#include <sys/mman.h>

#include "malloc.h"

#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#if defined(__linux__)
#include <link.h>
#include <sys/auxv.h>
#elif defined(__APPLE__)
#include <mach-o/dyld.h>
#include <mach-o/getsect.h>
#include <mach-o/ldsyms.h>
#endif

// One package variable: address, size in bytes, pointer bitmap (bit i of
// byte i/8 set when word i may hold a pointer; NULL: no pointer words).
typedef struct {
  void *addr;
  uint64_t size;
  const uint8_t *bits;
} snap_glob;

enum { SNAP_START = 1 };  // a start package: its init always runs at start

// One package, in init order (codegen GenerateMain).
typedef struct {
  void *guard;
  const char *name;
  int64_t namelen;
  int64_t flags;
  const snap_glob *globs;
  int64_t nglobs;
} snap_pkg;

// The snapshot of B1 (driver snap.s).
typedef struct {
  uint64_t image_off;
  uint64_t size;
  const void *src;
} snap_gent;

#define SNAP_MAGIC 0x31764e414e534d4dull  // "MMSNANv1"

enum { SNAP_NFEAT = 6 };

typedef struct {
  uint64_t magic;
  uint64_t nglobs;
  const snap_gent *globs;
  uint64_t nmaps;
  void *const *maps;
  uintptr_t lo, hi;  // the snapshot objects
  uint64_t feat[SNAP_NFEAT];  // CPU features of the build machine
  uint64_t hashkey;           // runtime.hashkey of the runner
  uint64_t ninputs;
  const struct snap_input *inputs;  // the environment the inits read
  uint64_t nargv0;
  uintptr_t *const *argv0;  // string headers that hold os.Args[0] (patch slots)
} snap_data;

// An environment variable that a snapshot init read (syscall.Getenv, and
// GODEBUG for internal/godebug lookups): the snapshot holds only when its
// value at start hashes the same (env_hash; 0: not set).
typedef struct snap_input {
  uint64_t keylen;
  const char *key;
  uint64_t hash;
} snap_input;

// The CPU features an init may have read (internal/cpu): state derived
// from them is in the snapshot, so a CPU without one of them runs every
// init instead (apply).
static void cpu_features(uint64_t f[SNAP_NFEAT]) {
  for (int i = 0; i < SNAP_NFEAT; i++) f[i] = 0;
#if defined(__x86_64__)
  uint32_t a, b, c, d;
  __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(1), "c"(0));
  f[0] = ((uint64_t)c << 32) | d;
  __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(7), "c"(0));
  f[1] = ((uint64_t)c << 32) | b;
  f[2] = d;
  __asm__ volatile("cpuid" : "=a"(a), "=b"(b), "=c"(c), "=d"(d) : "a"(0x80000001), "c"(0));
  f[3] = ((uint64_t)c << 32) | d;
  if (f[0] & (1ull << (32 + 27))) {  // OSXSAVE: the enabled register states
    uint32_t lo, hi;
    __asm__ volatile("xgetbv" : "=a"(lo), "=d"(hi) : "c"(0));
    f[4] = ((uint64_t)hi << 32) | lo;
  }
#elif defined(__aarch64__) && defined(__linux__)
  f[0] = getauxval(AT_HWCAP);
  f[1] = getauxval(AT_HWCAP2);
#endif
}

static const snap_pkg *tab;
static int64_t ntab;
static bool runner;
// Survey mode (MARMOT_SNAPSHOT_SURVEY=path, a diagnosis aid): the runner
// writes the first taint and the first violation of each package to path
// and does not cut, so one run lists every reason. The result is a cut
// before the first package: the build keeps no snapshot.
static int survey_fd = -1;
static uint8_t *survey_seen;  // bit 0: taint written, bit 1: violation written
static void survey_note(int64_t i, int bit, const char *kind, const char *why);

// Recorded inputs (runner): the environment keys that snapshot inits read,
// and the depth of input functions on the stack (a touch inside one is the
// read being recorded, not a cut).
enum { SNAP_MAXINPUTS = 256, SNAP_MAXKEY = 128 };
static struct {
  char key[SNAP_MAXKEY];
  uint64_t keylen;
  uint64_t hash;
} rinputs[SNAP_MAXINPUTS];
static int nrinputs;
static int input_depth;

// The runner's argv[0] (the driver passes it): a string header that points
// at it is a patch slot that apply fills with this run's os.Args[0]. A
// pointer into its middle, a header with another length, or a copy of 6 of
// its bytes (in any case) cuts the snapshot. It is not a clean path, has a
// directory, an extension, letters of both cases and a leading space, so
// that filepath.Base, Dir, Clean, Ext, strings.TrimSuffix, TrimSpace,
// ToLower and ToUpper give a substring or a copy, never the same string.
static const char SNAP_ARGV0[] = " ./x100//Snap.Argv0_Sentinel-v1/prog.exe";
enum { SNAP_ARGV0_LEN = sizeof SNAP_ARGV0 - 1, SNAP_ARGV0_WIN = 6 };

static bool heap_object(uintptr_t p, uintptr_t *base, uintptr_t *size, uint8_t *kind);

// The argv[0] trap (runner). When the first snapshot package's init starts,
// os.Args[0] moves to a page of its own that no one may read: storing or
// copying the string header still works, but a read of its bytes (compare,
// hash, copy, filepath.Base) faults, and the handler cuts the snapshot
// before the package whose init runs. A start package may read it: the
// page opens, and closes again at the next snapshot package's entry.
static uintptr_t *os_args;  // &os.Args (NULL: os not linked)
static void *argv0_page;
static size_t argv0_pagesz;
static bool argv0_open;
static struct sigaction old_segv, old_bus;

// Whether v is the data pointer of os.Args[0] in the runner: the start of a
// heap object (runtime goargs copies argv) that holds the sentinel. A copy
// made with strings.Clone matches too, and gets the same value.
static bool is_argv0(uintptr_t v) {
  uintptr_t b, s;
  uint8_t k;
  if (runner && argv0_page && v == (uintptr_t)argv0_page) return true;  // compare the pointer only: the page faults
  return runner && heap_object(v, &b, &s, &k) && v == b && s >= SNAP_ARGV0_LEN &&
         !memcmp((const void *)v, SNAP_ARGV0, SNAP_ARGV0_LEN);
}

static uint8_t lower(uint8_t b) { return b >= 'A' && b <= 'Z' ? (uint8_t)(b + 32) : b; }

// Whether data holds a run of SNAP_ARGV0_WIN bytes of the sentinel, in any
// letter case.
static bool has_argv0_copy(const uint8_t *data, uintptr_t n) {
  static uint8_t first[256];
  static bool init;
  if (!init) {
    for (int k = 0; k + SNAP_ARGV0_WIN <= SNAP_ARGV0_LEN; k++) first[lower((uint8_t)SNAP_ARGV0[k])] = 1;
    init = true;
  }
  for (uintptr_t i = 0; i + SNAP_ARGV0_WIN <= n; i++) {
    if (!first[lower(data[i])]) continue;
    for (int k = 0; k + SNAP_ARGV0_WIN <= SNAP_ARGV0_LEN; k++) {
      int j = 0;
      while (j < SNAP_ARGV0_WIN && lower(data[i + j]) == lower((uint8_t)SNAP_ARGV0[k + j])) j++;
      if (j == SNAP_ARGV0_WIN) return true;
    }
  }
  return false;
}

static uint64_t env_hash(const char *v) {
  if (!v) return 0;
  uint64_t h = 0xcbf29ce484222325ull;  // FNV-1a
  for (; *v; v++) h = (h ^ (uint8_t)*v) * 0x100000001b3ull;
  return h ? h : 1;
}
bool rt_snap_clear_slack;
static int64_t cut = -1;  // runner: dump at rt_snap_enter of this package
static const char *outpath;
static int32_t stack[512];
static int32_t sp;
static uint8_t *done;     // per package: its init finished
static int32_t *order;    // per package: enter sequence number (0: never)
static int32_t nentered;
static uintptr_t snap_lo, snap_hi;  // B1: the snapshot objects
// runtime/map.go key kinds (hmap.keyKind).
enum { MAP_KEY_GENERIC = 0, MAP_KEY_STRING = 3 };
static uintptr_t *hashkey;  // &runtime.hashkey

// The snapshot maps of this run, sorted, and whether each has its seed of
// this run yet (apply, rt_snap_map_assign).
static uintptr_t *smaps;
static uint8_t *smaps_fresh;
static int64_t nsmaps;

static int addr_cmp(const void *a, const void *b) {
  uintptr_t x = *(const uintptr_t *)a, y = *(const uintptr_t *)b;
  return x < y ? -1 : x > y;
}

static uintptr_t image_base;

static uintptr_t get_image_base(void) {
#if defined(__linux__)
  extern char __ehdr_start[] __attribute__((weak));
  return (uintptr_t)__ehdr_start;
#elif defined(__APPLE__)
  return (uintptr_t)&_mh_execute_header;
#else
  return 0;
#endif
}

// Whether the executable loads at a different address each run (PIE): an
// integer that holds an image address is then stale at start. A fixed
// position executable keeps every image address (the layout check).
static bool image_slides(void) {
#if defined(__linux__)
  uintptr_t b = get_image_base();
  return b && *(const uint16_t *)(b + 16) == 3;  // e_type ET_DYN
#else
  return true;
#endif
}

static int64_t pkg_index(void *guard) {
  for (int64_t i = 0; i < ntab; i++)
    if (tab[i].guard == guard) return i;
  return -1;
}

static void snap_fail(const char *msg) {
  rt_print("marmot: snapshot runner: ");
  rt_print(msg);
  rt_print("\n");
  _exit(5);
}

// ---- apply (B1) ----

static void apply(const snap_data *d) {
  uint64_t f[SNAP_NFEAT];
  cpu_features(f);
  for (int i = 0; i < SNAP_NFEAT; i++)
    if ((f[i] & d->feat[i]) != d->feat[i]) return;  // every init runs, as without a snapshot
  for (uint64_t i = 0; i < d->ninputs; i++) {
    char k[SNAP_MAXKEY];
    const snap_input *in = &d->inputs[i];
    if (in->keylen >= SNAP_MAXKEY) return;
    memcpy(k, in->key, in->keylen);
    k[in->keylen] = 0;
    if (env_hash(rt_getenv(k)) != in->hash) return;  // the environment differs: every init runs
  }
  // os.Args[0] of this run into its patch slots (in the snapshot section:
  // the copies of variables below then carry it).
  // The runner had one argument; an init that tested len(os.Args) == 0
  // decided for a non-empty os.Args (codegen snapArgv0Read).
  char **av = rt_argv();
  if (rt_argc() < 1 || !av || !av[0]) return;  // every init runs
  const char *a0 = av[0];
  for (uint64_t i = 0; i < d->nargv0; i++) {
    d->argv0[i][0] = (uintptr_t)a0;
    d->argv0[i][1] = (uintptr_t)strlen(a0);
  }
  uintptr_t base = get_image_base();
  for (uint64_t i = 0; i < d->nglobs; i++) {
    const snap_gent *e = &d->globs[i];
    __builtin_memcpy((void *)(base + e->image_off), e->src, e->size);
  }
  // The maps the snapshot holds keep their build-time layout while only
  // read; the first insert gives one a seed of this run
  // (rt_snap_map_assign). A new iteration count makes range order differ
  // from run to run, as in gc; it is never 0, so resize never frees a
  // snapshot group array.
  nsmaps = (int64_t)d->nmaps;
  smaps = nsmaps ? malloc((size_t)nsmaps * sizeof(uintptr_t)) : NULL;
  smaps_fresh = nsmaps ? calloc((size_t)nsmaps, 1) : NULL;
  if (nsmaps && (!smaps || !smaps_fresh)) nsmaps = 0;
  for (int64_t i = 0; i < nsmaps; i++) {
    uint8_t *m = (uint8_t *)d->maps[i];
    smaps[i] = (uintptr_t)m;
    // String keys hash with seed^hashkey: keep that value under this run's
    // hashkey, so the stored layout still holds.
    if (m[56] == MAP_KEY_STRING) *(uint64_t *)(m + 8) ^= d->hashkey ^ *hashkey;
    *(uint32_t *)(m + 52) = (uint32_t)rt_fastrand() | 1;  // hmap.iterSeq
  }
  if (nsmaps) qsort(smaps, (size_t)nsmaps, sizeof(uintptr_t), addr_cmp);
  snap_lo = d->lo;
  snap_hi = d->hi;
}


static int64_t smap_index(uintptr_t m) {
  int64_t lo = 0, hi = nsmaps;
  while (lo < hi) {
    int64_t mid = (lo + hi) / 2;
    if (smaps[mid] < m)
      lo = mid + 1;
    else
      hi = mid;
  }
  return lo < nsmaps && smaps[lo] == m ? lo : -1;
}

static void **runner_maps;
static int64_t nrunner_maps, caprunner_maps;

// Called by the injected hook at the start of runtime.mapassign and the
// (*hmap).assign methods, before the key is hashed. resize is
// runtime.(*hmap).resize.
//
// B1: the first insert into a snapshot map gives it a seed of this run and
// rehashes it at its size, so hash flooding cannot aim at a seed it read
// from the binary. Lookups before that keep the build-time layout.
//
// Runner: a new map (no entries) gets its seed from a counter, so its
// layout is the same from build to build; the map is recorded for the dump.
RT_API void rt_snap_map_assign(void *m, void (*resize)(void *, uintptr_t)) {
  uintptr_t p = (uintptr_t)m;
  uint8_t *h = (uint8_t *)m;
  if (nsmaps && p - snap_lo < snap_hi - snap_lo) {
    int64_t i = smap_index(p);
    if (i < 0 || smaps_fresh[i]) return;
    smaps_fresh[i] = 1;
    *(uint64_t *)(h + 8) = rt_fastrand();  // hmap.seed
    if (*(void **)(h + 16)) resize(m, *(uintptr_t *)(h + 24) + 1);  // hmap.groups, hmap.mask
    return;
  }
  if (!runner) return;
  for (int64_t i = nrunner_maps; i-- > 0;)
    if (runner_maps[i] == m) return;
  if (nrunner_maps == caprunner_maps) {
    caprunner_maps = caprunner_maps ? caprunner_maps * 2 : 256;
    runner_maps = realloc(runner_maps, (size_t)caprunner_maps * sizeof(void *));
    if (!runner_maps) snap_fail("out of memory");
  }
  runner_maps[nrunner_maps++] = m;
  if (*(int64_t *)h != 0) return;  // hmap.count: made before the runner started
  // String keys hash with seed^hashkey: the hashkey part cancels, and the
  // effective key is the counter value.
  static uint64_t ctr = 0x243f6a8885a308d3ull;
  ctr += 0x9e3779b97f4a7c15ull;
  uint64_t s = ctr ^ (ctr >> 29);
  if (h[56] == MAP_KEY_STRING) s ^= *hashkey;
  *(uint64_t *)(h + 8) = s;  // hmap.seed
}

// ---- runner ----

static int image_kind(uintptr_t v);

// write_cut ends the run with a cut before package idx: "cut IDX WHY in
// package NAME [image+0xOFF]" (the offset of the target the check found,
// for the driver to name; 0 when there is none).
static void write_cut_at(int64_t idx, const char *why, uintptr_t target, int code) {
  int fd = open(outpath, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0644);
  if (fd < 0) snap_fail("cannot write the result");
  char buf[512];
  bool img = target && image_kind(target);
  int n = snprintf(buf, sizeof buf, "cut %lld %s in package %.*s [%s0x%llx]\n", (long long)idx, why,
                   (int)tab[idx].namelen, tab[idx].name, img ? "image+" : "value ",
                   (unsigned long long)(img ? target - image_base : target));
  if (n > (int)sizeof buf - 1) n = (int)sizeof buf - 1;
  (void)!write(fd, buf, (size_t)n);
  close(fd);
  _exit(code);
}

static void write_cut(int64_t idx, const char *why, int code) { write_cut_at(idx, why, 0, code); }

static void survey_note(int64_t i, int bit, const char *kind, const char *why) {
  if (survey_seen[i] & bit) return;
  survey_seen[i] |= (uint8_t)bit;
  char buf[384];
  int n = snprintf(buf, sizeof buf, "%s %.*s: %s\n", kind, (int)tab[i].namelen, tab[i].name, why);
  if (n > (int)sizeof buf - 1) n = (int)sizeof buf - 1;
  (void)!write(survey_fd, buf, (size_t)n);
}

RT_API void rt_snap_taint(const char *why) {
  if (!runner || sp == 0) return;
  int32_t i = stack[sp - 1];
  if (tab[i].flags & SNAP_START) return;
  if (survey_fd >= 0) {
    survey_note(i, 1, "taint", why);
    return;
  }
  write_cut(i, why, 3);
}

RT_API void rt_snap_touch(void) {
  if (input_depth > 0) return;  // the read an input function records
  rt_snap_taint("a mutable variable of a start package");
}

// Called at the entry of an input function (codegen snapEntry): records
// that the running snapshot init reads environment variable key.
RT_API void rt_snap_input_env(const char *k, int64_t n) {
  if (!runner) return;
  input_depth++;
  if (sp == 0 || (tab[stack[sp - 1]].flags & SNAP_START)) return;
  if (n < 0 || n >= SNAP_MAXKEY) {
    rt_snap_taint("an environment key too long to record");
    return;
  }
  for (int i = 0; i < nrinputs; i++)
    if (rinputs[i].keylen == (uint64_t)n && !memcmp(rinputs[i].key, k, (size_t)n)) return;
  if (nrinputs == SNAP_MAXINPUTS) {
    rt_snap_taint("too many environment inputs");
    return;
  }
  memcpy(rinputs[nrinputs].key, k, (size_t)n);
  rinputs[nrinputs].key[n] = 0;
  rinputs[nrinputs].keylen = (uint64_t)n;
  rinputs[nrinputs].hash = env_hash(rt_getenv(rinputs[nrinputs].key));
  nrinputs++;
}

RT_API void rt_snap_input_godebug(void) { rt_snap_input_env("GODEBUG", 7); }

// Called before each return of an input function.
RT_API void rt_snap_input_end(void) {
  if (runner && input_depth > 0) input_depth--;
}

// A runtime function that hands out an input (codegen snapEntry).
RT_API void rt_snap_taint_name(const char *p, int64_t n) {
  if (!runner || sp == 0) return;
  static char buf[96] = "a call of runtime.";
  size_t k = strlen("a call of runtime.");
  if (n > (int64_t)(sizeof buf - k - 1)) n = (int64_t)(sizeof buf - k - 1);
  __builtin_memcpy(buf + k, p, (size_t)n);
  buf[k + (size_t)n] = 0;
  rt_snap_taint(buf);
}

static void dump(void);

// ---- graph mode (MARMOT_SNAPSHOT_GRAPH=path, linux/amd64) ----
//
// A survey run (no cuts) that also records which package's init reads or
// writes the state of which other package (design note, per-package rerun).
// When a non-start package's init ends, the pages of its state are mapped
// PROT_NONE: the heap spans it allocated from (each init starts on fresh
// spans, and the runner runs without a GC) and the pages of its variables.
// A fault records "Q reads R" or "Q writes R" for the running init Q and the
// owner R of the address, then opens the page: PROT_READ after a read, RW
// after a write, until Q ends. A page that holds the variables of several
// packages is opened for one instruction only (the trap flag), and the
// owner comes from the exact address. Pages that hold variables of a start
// package stay open (the runtime uses them all the time).
enum { GP_NONE = 0, GP_READ = 1, GP_RW = 2, GP_MULTI = -2 };
typedef struct {
  uintptr_t page;  // 0: empty
  int32_t pkg;     // owner, GP_MULTI for shared variable pages
  int8_t prot;     // GP_*
  bool start;      // holds variables of a start package: never protected
} gpage;
static int graph_fd = -1;
static bool graph_on;
static gpage *gpages;
static uint64_t gpcap, gpn;
static uintptr_t *gopened;  // pages opened during the running init
static uint64_t ngopened, capgopened;
static uint64_t *gedges;    // (q << 33) | (r << 1) | write, +1 so 0 is empty
static uint64_t gecap, gen;
static __thread uintptr_t gstep;  // the page opened for one instruction
static struct sigaction old_trap;
static size_t gps;  // page size

static gpage *gp_find(uintptr_t page, bool add) {
  if (!gpcap) {
    if (!add) return NULL;
    gpcap = 1 << 16;
    gpages = calloc(gpcap, sizeof(gpage));
    if (!gpages) snap_fail("out of memory");
  }
  if (add && gpn * 2 >= gpcap) {
    gpage *old = gpages;
    uint64_t oc = gpcap;
    gpcap *= 2;
    gpages = calloc(gpcap, sizeof(gpage));
    if (!gpages) snap_fail("out of memory");
    gpn = 0;
    for (uint64_t i = 0; i < oc; i++)
      if (old[i].page) {
        gpage *n = gp_find(old[i].page, true);
        *n = old[i];
      }
    free(old);
  }
  uint64_t h = ((page / gps) * 0x9e3779b97f4a7c15ull) & (gpcap - 1);
  while (gpages[h].page) {
    if (gpages[h].page == page) return &gpages[h];
    h = (h + 1) & (gpcap - 1);
  }
  if (!add) return NULL;
  gpages[h].page = page;
  gpages[h].pkg = -1;
  gpn++;
  return &gpages[h];
}

static void gp_own(uintptr_t page, int32_t pkg, bool start) {
  gpage *g = gp_find(page, true);
  g->prot = GP_RW;
  if (g->pkg == -1) g->pkg = pkg;
  else if (g->pkg != pkg) g->pkg = GP_MULTI;
  if (start) g->start = true;
}

// A span starts serving the running init (malloc.c SNAP_SPAN).
// Span pages are page-aligned and hold one span, so the new owner takes
// them (a span freed by its old owner, as a map's old table, can be reused).
void rt_snap_span(uintptr_t base, uintptr_t npages) {
  if (!graph_on || sp == 0) return;
  int32_t q = stack[sp - 1];
  bool st = tab[q].flags & SNAP_START;
  uintptr_t lo = base & ~(gps - 1), hi = base + npages * PAGE_SIZE;
  for (uintptr_t p = lo; p < hi; p += gps) {
    gpage *g = gp_find(p, true);
    g->pkg = q;
    g->start = st;
    if (g->prot != GP_RW) mprotect((void *)p, gps, PROT_READ | PROT_WRITE);
    g->prot = GP_RW;
  }
}

static void gedge(int32_t q, int32_t r, bool write) {
  uint64_t k = (((uint64_t)q << 33) | ((uint64_t)r << 1) | (write ? 1 : 0)) + 1;
  if (gen * 2 >= gecap) {
    uint64_t *old = gedges, oc = gecap;
    gecap = gecap ? gecap * 2 : 1 << 14;
    gedges = calloc(gecap, sizeof(uint64_t));
    if (!gedges) snap_fail("out of memory");
    gen = 0;
    for (uint64_t i = 0; i < oc; i++)
      if (old[i]) gedge((int32_t)((old[i] - 1) >> 33), (int32_t)(((old[i] - 1) >> 1) & 0xffffffff), (old[i] - 1) & 1);
    free(old);
  }
  uint64_t h = (k * 0x9e3779b97f4a7c15ull) & (gecap - 1);
  while (gedges[h]) {
    if (gedges[h] == k) return;
    h = (h + 1) & (gecap - 1);
  }
  gedges[h] = k;
  gen++;
}

static int64_t var_owner(uintptr_t v);

// Protects the pages of package p's state (its init has ended).
static void graph_close_pkg(int32_t p) {
  for (uint64_t i = 0; i < gpcap; i++) {
    gpage *g = &gpages[i];
    if (!g->page || g->start) continue;
    bool mine = g->pkg == p;
    if (!mine && g->pkg == GP_MULTI) {
      const snap_pkg *t = &tab[p];
      for (int64_t k = 0; k < t->nglobs && !mine; k++) {
        uintptr_t a = (uintptr_t)t->globs[k].addr, z = a + t->globs[k].size;
        mine = a < g->page + gps && z > g->page;
      }
    }
    if (mine && g->prot != GP_NONE) {
      mprotect((void *)g->page, gps, PROT_NONE);
      g->prot = GP_NONE;
    }
  }
}

// Called at each snapshot package's entry: the pages the previous init
// opened close again.
static void graph_enter(void) {
  rt_snap_flush_mcache();
  for (uint64_t i = 0; i < ngopened; i++) {
    gpage *g = gp_find(gopened[i], false);
    if (g && g->prot != GP_NONE) {
      mprotect((void *)g->page, gps, PROT_NONE);
      g->prot = GP_NONE;
    }
  }
  ngopened = 0;
}

#if defined(__linux__) && defined(__x86_64__)
#include <ucontext.h>
static bool graph_fault(void *addr, void *ctx) {
  uintptr_t a = (uintptr_t)addr, page = a & ~(gps - 1);
  gpage *g = gp_find(page, false);
  if (!g || g->prot == GP_RW) return false;
  ucontext_t *uc = ctx;
  bool write = (uc->uc_mcontext.gregs[REG_ERR] & 2) != 0;
  int32_t q = sp > 0 ? stack[sp - 1] : -1;
  int32_t r = g->pkg == GP_MULTI ? (int32_t)var_owner(a) : g->pkg;
  if (q >= 0 && r >= 0 && r != q && !(tab[q].flags & SNAP_START) && !(tab[r].flags & SNAP_START)) gedge(q, r, write);
  if (g->pkg == GP_MULTI) {
    mprotect((void *)page, gps, PROT_READ | PROT_WRITE);
    gstep = page;
    uc->uc_mcontext.gregs[REG_EFL] |= 0x100;  // trap after one instruction
    return true;
  }
  int8_t np = write ? GP_RW : GP_READ;
  mprotect((void *)page, gps, np == GP_RW ? PROT_READ | PROT_WRITE : PROT_READ);
  if (g->prot == GP_NONE) {
    if (ngopened == capgopened) {
      capgopened = capgopened ? capgopened * 2 : 1024;
      gopened = realloc(gopened, capgopened * sizeof(uintptr_t));
      if (!gopened) snap_fail("out of memory");
    }
    gopened[ngopened++] = page;
  }
  g->prot = np;
  return true;
}

static void graph_trap(int sig, siginfo_t *info, void *ctx) {
  ucontext_t *uc = ctx;
  if (gstep) {
    mprotect((void *)gstep, gps, PROT_NONE);
    gstep = 0;
    uc->uc_mcontext.gregs[REG_EFL] &= ~0x100;
    return;
  }
  if ((old_trap.sa_flags & SA_SIGINFO) && old_trap.sa_sigaction) old_trap.sa_sigaction(sig, info, ctx);
}
#define GRAPH_SUPPORTED 1
#else
static bool graph_fault(void *addr, void *ctx) { return false; }
#define GRAPH_SUPPORTED 0
#endif

static void snap_fault(int sig, siginfo_t *info, void *ctx) {
  uintptr_t a = (uintptr_t)info->si_addr, p = (uintptr_t)argv0_page;
  if (argv0_page && a - p < argv0_pagesz) {
    int32_t i = sp > 0 ? stack[sp - 1] : -1;
    if (i >= 0 && !(tab[i].flags & SNAP_START)) {
      if (survey_fd < 0) write_cut(i, "a read of the bytes of os.Args[0]", 3);
      survey_note(i, 1, "taint", "a read of the bytes of os.Args[0]");
    }
    mprotect(argv0_page, argv0_pagesz, PROT_READ);
    argv0_open = true;
    return;
  }
  if (graph_on && graph_fault(info->si_addr, ctx)) return;
  struct sigaction *old = sig == SIGBUS ? &old_bus : &old_segv;
  if ((old->sa_flags & SA_SIGINFO) && old->sa_sigaction) {
    old->sa_sigaction(sig, info, ctx);
  } else if (old->sa_handler == SIG_DFL || old->sa_handler == SIG_IGN) {
    sigaction(sig, old, NULL);  // the fault repeats under the old handler
  } else {
    old->sa_handler(sig);
  }
}

static bool fault_installed;
static void install_fault(void) {
  if (fault_installed) return;
  fault_installed = true;
  struct sigaction sa;
  memset(&sa, 0, sizeof sa);
  sa.sa_sigaction = snap_fault;
  sa.sa_flags = SA_SIGINFO | SA_ONSTACK;
  sigemptyset(&sa.sa_mask);
  sigaction(SIGSEGV, &sa, &old_segv);
  sigaction(SIGBUS, &sa, &old_bus);
}

// Starts graph mode (runner): owners of the variable pages, the handlers.
static void graph_start(const char *path) {
#if GRAPH_SUPPORTED
  graph_fd = open(path, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0644);
  if (graph_fd < 0) return;
  gps = (size_t)sysconf(_SC_PAGESIZE);
  for (int64_t i = 0; i < ntab; i++)
    for (int64_t k = 0; k < tab[i].nglobs; k++) {
      uintptr_t a = (uintptr_t)tab[i].globs[k].addr, z = a + tab[i].globs[k].size;
      if (z <= a) continue;
      for (uintptr_t p = a & ~(gps - 1); p < z; p += gps) gp_own(p, (int32_t)i, tab[i].flags & SNAP_START);
    }
  install_fault();
  struct sigaction sa;
  memset(&sa, 0, sizeof sa);
  sa.sa_sigaction = graph_trap;
  sa.sa_flags = SA_SIGINFO | SA_ONSTACK;
  sigemptyset(&sa.sa_mask);
  sigaction(SIGTRAP, &sa, &old_trap);
  graph_on = true;
#else
  (void)path;
#endif
}

// Ends graph mode before the dump reads every page; writes the edges.
static void graph_finish(void) {
  if (!graph_on) return;
  graph_on = false;
  for (uint64_t i = 0; i < gpcap; i++)
    if (gpages[i].page && gpages[i].prot != GP_RW) mprotect((void *)gpages[i].page, gps, PROT_READ | PROT_WRITE);
  char buf[512];
  for (int64_t i = 0; i < ntab; i++) {
    int n = snprintf(buf, sizeof buf, "pkg %.*s %d %s\n", (int)tab[i].namelen, tab[i].name, order[i],
                     (tab[i].flags & SNAP_START) ? "start" : "init");
    (void)!write(graph_fd, buf, (size_t)n);
  }
  for (uint64_t i = 0; i < gecap; i++) {
    if (!gedges[i]) continue;
    uint64_t k = gedges[i] - 1;
    int32_t q = (int32_t)(k >> 33), r = (int32_t)((k >> 1) & 0xffffffff);
    int n = snprintf(buf, sizeof buf, "edge %s %.*s %.*s\n", (k & 1) ? "write" : "read", (int)tab[q].namelen,
                     tab[q].name, (int)tab[r].namelen, tab[r].name);
    if (n > (int)sizeof buf - 1) n = (int)sizeof buf - 1;
    (void)!write(graph_fd, buf, (size_t)n);
  }
}

// Called at the entry of each snapshot package's init.
static void argv0_arm(void) {
  if (argv0_page) {
    if (argv0_open) {
      mprotect(argv0_page, argv0_pagesz, PROT_NONE);
      argv0_open = false;
    }
    return;
  }
  if (!os_args || !os_args[0] || os_args[1] < 1) return;
  uintptr_t *s0 = (uintptr_t *)os_args[0];  // &os.Args[0]: {data, len}
  if (s0[1] != SNAP_ARGV0_LEN || memcmp((const void *)s0[0], SNAP_ARGV0, SNAP_ARGV0_LEN)) return;
  argv0_pagesz = (size_t)sysconf(_SC_PAGESIZE);
  void *pg = mmap(NULL, argv0_pagesz, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (pg == MAP_FAILED) snap_fail("cannot map the argv[0] page");
  memcpy(pg, SNAP_ARGV0, SNAP_ARGV0_LEN);
  install_fault();
  s0[0] = (uintptr_t)pg;
  argv0_page = pg;
  mprotect(pg, argv0_pagesz, PROT_NONE);
}

RT_API void rt_snap_enter(void *guard) {
  if (!runner) return;
  int64_t i = pkg_index(guard);
  if (i < 0) {
    static char msg[96];
    snprintf(msg, sizeof msg, "an init without a table entry: guard image+0x%llx",
             (unsigned long long)((uintptr_t)guard - get_image_base()));
    snap_fail(msg);
  }
  if (i == cut) dump();
  if (!(tab[i].flags & SNAP_START)) argv0_arm();
  if (graph_on) graph_enter();
  // Debugging: MARMOT_SNAPSHOT_CUTPKG=path cuts before that package.
  static const char *cutpkg;
  static bool cutpkg_read;
  if (!cutpkg_read) {
    cutpkg = rt_getenv("MARMOT_SNAPSHOT_CUTPKG");
    cutpkg_read = true;
  }
  if (cutpkg && *cutpkg && (int64_t)strlen(cutpkg) == tab[i].namelen && !memcmp(cutpkg, tab[i].name, (size_t)tab[i].namelen)) {
    cut = i;
    dump();
  }
  if (sp == (int32_t)(sizeof stack / sizeof stack[0])) snap_fail("init nesting too deep");
  stack[sp++] = (int32_t)i;
  order[i] = ++nentered;
}

RT_API void rt_snap_leave(void *guard) {
  if (!runner || sp == 0) return;
  int32_t i = stack[sp - 1];
  if (tab[i].guard != guard) return;  // the guard was set: the init did not run
  sp--;
  done[i] = 1;
  if (graph_on && !(tab[i].flags & SNAP_START)) graph_close_pkg(i);
}

RT_API void rt_snap_done(void) {
  if (runner) dump();
}

RT_API void rt_snap_main(const snap_pkg *t, int64_t n, const snap_data *d, void *gozero, uintptr_t *hk,
                         uintptr_t *args) {
  hashkey = hk;
  os_args = args;
  tab = t;
  (void)gozero;
  ntab = n;
  image_base = get_image_base();
  if (d && d->magic == SNAP_MAGIC) {
    apply(d);
    return;
  }
  const char *out = rt_getenv("MARMOT_SNAPSHOT_RUN");
  if (!out || !*out) return;
  outpath = out;
  runner = true;
  rt_snap_clear_slack = true;
  const char *sv = rt_getenv("MARMOT_SNAPSHOT_SURVEY");
  if (sv && *sv) {
    survey_fd = open(sv, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0644);
    survey_seen = calloc((size_t)(n > 0 ? n : 1), 1);
    if (!survey_seen) survey_fd = -1;
  }
  // Graph mode needs survey mode (no cuts) and no GC (the GC reads every
  // object, and a collection would free and reuse pages).
  const char *gpath = rt_getenv("MARMOT_SNAPSHOT_GRAPH");
  if (gpath && *gpath && survey_fd >= 0) {
    rt_gc_set_percent(-1);
    graph_start(gpath);
  }
  // The runner's random numbers come from a fixed state, so the snapshot
  // (map seeds and layouts) is the same from build to build. The Go g of
  // the main goroutine: rand is its fourth word (runtime/g.go).
  uint64_t *gp = rt_getg_cached();
  if (gp) gp[3] = 0x6a09e667f3bcc909ull;
  const char *c = rt_getenv("MARMOT_SNAPSHOT_CUT");
  if (c && *c) cut = atoll(c);
  done = calloc((size_t)n, 1);
  order = calloc((size_t)n, sizeof(int32_t));
  if (!done || !order) snap_fail("out of memory");
  // No collection while the inits run: objects keep their addresses and
  // the dump sees every allocation.
  extern int32_t gc_percent;
  gc_percent = -1;
}

// ---- the dump ----
//
// Little endian. Header: "MSNAPv1\0", u64 image_base, u64 feat[6] (CPU
// features), u64 hashkey. Then records:
//   'G' u32 pkg, u64 image_off, u64 size, bytes (size rounded up to 8),
//       u32 nrel, rel[nrel]
//   'O' u32 id, u64 size, u8 noscan, bytes (size), u32 nrel, rel[nrel]
//   'M' u32 id                 a map header (offset 0 of object id)
//   'E'
// rel: u32 word, u8 kind (1: object, 2: image), u64 target (object id or
// image offset), u64 addend (offset in the object).
// The runner exits 0 after a dump, 3 with "cut I WHY" when package I
// tainted, 4 with "cut I WHY" when the dump found a value it cannot move
// in package I's state (the driver then runs again with that cut).

typedef struct {
  uintptr_t base, size;
  uint32_t owner;  // package whose state first reached it
  uint8_t kind;    // RT_ALLOC_*
} sobj;

static sobj *objs;
static uint32_t nobjs, capobjs;
static uint32_t *ohash;  // open addressing: object index + 1
static uint32_t ohcap;
static uint32_t *queue;
static uint32_t qhead, qlen;

typedef struct {
  uintptr_t lo, hi;
  bool writable;
} seg;
static seg segs[16];
static int nsegs;
static uintptr_t relro_lo, relro_hi;

#if defined(__linux__)
static int seg_cb(struct dl_phdr_info *info, size_t size, void *data) {
  for (int i = 0; i < info->dlpi_phnum; i++) {
    const ElfW(Phdr) *ph = &info->dlpi_phdr[i];
    uintptr_t lo = info->dlpi_addr + ph->p_vaddr, hi = lo + ph->p_memsz;
    if (ph->p_type == PT_GNU_RELRO) {
      relro_lo = lo;
      relro_hi = hi;
    }
    if (ph->p_type != PT_LOAD || nsegs == 16) continue;
    segs[nsegs].lo = lo;
    segs[nsegs].hi = hi;
    segs[nsegs].writable = (ph->p_flags & PF_W) != 0;
    nsegs++;
  }
  return 1;
}
#endif

static void find_segments(void) {
#if defined(__linux__)
  dl_iterate_phdr(seg_cb, NULL);
#elif defined(__APPLE__)
  const struct mach_header_64 *mh = (const struct mach_header_64 *)&_mh_execute_header;
  intptr_t slide = 0;
  const struct load_command *lc = (const struct load_command *)(mh + 1);
  for (uint32_t i = 0; i < mh->ncmds; i++) {
    if (lc->cmd == LC_SEGMENT_64 && !strcmp(((const struct segment_command_64 *)lc)->segname, "__TEXT"))
      slide = (intptr_t)image_base - (intptr_t)((const struct segment_command_64 *)lc)->vmaddr;
    lc = (const struct load_command *)((const char *)lc + lc->cmdsize);
  }
  lc = (const struct load_command *)(mh + 1);
  for (uint32_t i = 0; i < mh->ncmds && nsegs < 16; i++) {
    if (lc->cmd == LC_SEGMENT_64) {
      const struct segment_command_64 *sc = (const struct segment_command_64 *)lc;
      if (sc->vmsize && strcmp(sc->segname, "__PAGEZERO") && strcmp(sc->segname, "__LINKEDIT")) {
        segs[nsegs].lo = (uintptr_t)(sc->vmaddr + slide);
        segs[nsegs].hi = segs[nsegs].lo + sc->vmsize;
        // __DATA_CONST is read-only once dyld has bound it.
        segs[nsegs].writable = (sc->initprot & 2) && strcmp(sc->segname, "__DATA_CONST");
        nsegs++;
      }
    }
    lc = (const struct load_command *)((const char *)lc + lc->cmdsize);
  }
#endif
}

// 0: not in the image, 1: read-only, 2: writable
static int image_kind(uintptr_t v) {
  for (int i = 0; i < nsegs; i++)
    if (v >= segs[i].lo && v < segs[i].hi) {
      if (!segs[i].writable || (v >= relro_lo && v < relro_hi)) return 1;
      return 2;
    }
  return 0;
}

static bool in_heap(uintptr_t v) { return v - rt_arena_start < rt_arena_used - rt_arena_start; }

// The object containing p: base, size and kind. No alloc bit test: no
// collection ran, and a pointer into a free slot would be a bug anyway.
static bool heap_object(uintptr_t p, uintptr_t *base, uintptr_t *size, uint8_t *kind) {
  if (!in_heap(p)) return false;
  mspan *s = rt_pagemap[(p - rt_arena_start) >> PAGE_SHIFT];
  if (!s || s->state != SPAN_INUSE || p < s->base || p >= s->limit) return false;
  uintptr_t idx = s->cls ? (uintptr_t)(((uint64_t)(p - s->base) * s->divmul) >> 32) : 0;
  if (idx >= s->nelems) return false;
  *base = s->base + idx * s->elemsize;
  *size = s->cls ? s->elemsize : s->limit - s->base;
  *kind = s->kind;
  return true;
}

// Whether word i of object o may hold a pointer.
static bool obj_ptr_word(const sobj *o, uintptr_t i) {
  if (o->kind == RT_ALLOC_NOSCAN) return false;
  if (o->kind == RT_ALLOC_CONSERVATIVE) return true;
  mspan *s = rt_pagemap[(o->base - rt_arena_start) >> PAGE_SHIFT];
  if (s->cls) {
    uintptr_t wd = (o->base - rt_arena_start) / WORDSZ + i;
    return (rt_heapbits[wd / 64] >> (wd % 64)) & 1;
  }
  uintptr_t ew = s->ptrelem / WORDSZ;
  if (!ew || i / ew >= s->ptrcount) return false;
  uintptr_t k = i % ew;
  return (s->ptrmap[k / 8] >> (k % 8)) & 1;
}

static uint32_t obj_find_or_add(uintptr_t base, uintptr_t size, uint8_t kind, uint32_t owner) {
  if (nobjs * 2 >= ohcap) {
    uint32_t nc = ohcap ? ohcap * 2 : 1u << 16;
    uint32_t *nh = calloc(nc, sizeof(uint32_t));
    if (!nh) snap_fail("out of memory");
    for (uint32_t i = 0; i < nobjs; i++) {
      uint32_t h = (uint32_t)((objs[i].base >> 4) * 0x9e3779b1u) & (nc - 1);
      while (nh[h]) h = (h + 1) & (nc - 1);
      nh[h] = i + 1;
    }
    free(ohash);
    ohash = nh;
    ohcap = nc;
  }
  uint32_t h = (uint32_t)((base >> 4) * 0x9e3779b1u) & (ohcap - 1);
  while (ohash[h]) {
    if (objs[ohash[h] - 1].base == base) return ohash[h] - 1;
    h = (h + 1) & (ohcap - 1);
  }
  if (nobjs == capobjs) {
    capobjs = capobjs ? capobjs * 2 : 4096;
    objs = realloc(objs, capobjs * sizeof(sobj));
    queue = realloc(queue, capobjs * sizeof(uint32_t));
    if (!objs || !queue) snap_fail("out of memory");
  }
  objs[nobjs] = (sobj){base, size, owner, kind};
  ohash[h] = nobjs + 1;
  queue[qlen++] = nobjs;
  return nobjs++;
}

// Output buffer.
static uint8_t *ob;
static size_t olen, ocap;

static void put(const void *p, size_t n) {
  if (olen + n > ocap) {
    while (olen + n > ocap) ocap = ocap ? ocap * 2 : 1 << 20;
    ob = realloc(ob, ocap);
    if (!ob) snap_fail("out of memory");
  }
  __builtin_memcpy(ob + olen, p, n);
  olen += n;
}
static void put8(uint8_t v) { put(&v, 1); }
static void put32(uint32_t v) { put(&v, 4); }
static void put64(uint64_t v) { put(&v, 8); }

typedef struct {
  uint32_t word;
  uint8_t kind;
  uint64_t target, addend;
} srel;
static srel *rels;
static uint32_t nrels, caprels;

static int32_t bad_owner = -1;
static const char *bad_why;

static uintptr_t bad_target;

static void violation_at(uint32_t owner, const char *why, uintptr_t target) {
  if (survey_fd >= 0) survey_note(owner, 2, "violation", why);
  if (bad_owner < 0 || order[owner] < order[bad_owner]) {
    bad_owner = (int32_t)owner;
    bad_why = why;
    bad_target = target;
  }
}

static void violation(uint32_t owner, const char *why) { violation_at(owner, why, 0); }

// The variables of every package in the table, sorted, to tell which
// package owns a writable executable address (trace mode).
typedef struct {
  uintptr_t lo, hi;
  int64_t pkg;
} vrange;
static vrange *vranges;
static int64_t nvranges;

static int vrange_cmp(const void *a, const void *b) {
  uintptr_t x = ((const vrange *)a)->lo, y = ((const vrange *)b)->lo;
  return x < y ? -1 : x > y;
}

static void vranges_init(void) {
  int64_t n = 0;
  for (int64_t i = 0; i < ntab; i++) n += tab[i].nglobs;
  vranges = malloc((size_t)(n ? n : 1) * sizeof(vrange));
  if (!vranges) snap_fail("out of memory");
  for (int64_t i = 0; i < ntab; i++)
    for (int64_t g = 0; g < tab[i].nglobs; g++)
      vranges[nvranges++] = (vrange){(uintptr_t)tab[i].globs[g].addr, (uintptr_t)tab[i].globs[g].addr + tab[i].globs[g].size, i};
  qsort(vranges, (size_t)nvranges, sizeof(vrange), vrange_cmp);
}

// The table package that owns the variable at v, or -1.
static int64_t var_owner(uintptr_t v) {
  int64_t lo = 0, hi = nvranges;
  while (lo < hi) {
    int64_t mid = (lo + hi) / 2;
    if (vranges[mid].hi <= v)
      lo = mid + 1;
    else
      hi = mid;
  }
  return lo < nvranges && v >= vranges[lo].lo && v < vranges[lo].hi ? vranges[lo].pkg : -1;
}

// Trace mode (MARMOT_SNAPSHOT_TRACE): one line per writable executable
// address outside every package variable that the snapshot points to.
static int snap_trace_fd = -1;
static void trace_target(uint32_t owner, uintptr_t v) {
  if (snap_trace_fd < 0 || var_owner(v) >= 0) return;
  static uintptr_t seen[4096];
  static int nseen;
  for (int i = 0; i < nseen; i++)
    if (seen[i] == v) return;
  if (nseen < 4096) seen[nseen++] = v;
  char buf[256];
  int n = snprintf(buf, sizeof buf, "writable image+0x%llx from package %.*s\n", (unsigned long long)(v - image_base),
                   (int)tab[owner].namelen, tab[owner].name);
  (void)!write(snap_trace_fd, buf, (size_t)n);
}


static void add_rel(uint32_t word, uint8_t kind, uint64_t target, uint64_t addend) {
  if (nrels == caprels) {
    caprels = caprels ? caprels * 2 : 1024;
    rels = realloc(rels, caprels * sizeof(srel));
    if (!rels) snap_fail("out of memory");
  }
  rels[nrels++] = (srel){word, kind, target, addend};
}

// Classify word i (value v) of a variable or object owned by owner. ptr:
// the bitmap says it may hold a pointer; cons: the object is scanned
// conservatively (every word may, so a word that points nowhere known is
// an integer).
// A pointer to os.Args[0] must start a whole string header: the next word
// is its length. Anything else (a substring) cannot be patched.
static void argv0_header(bool ptr, const uintptr_t *w, uintptr_t i, uintptr_t nw, uint32_t owner) {
  if (!ptr || !is_argv0(w[i])) return;
  if (i + 1 >= nw || w[i + 1] != SNAP_ARGV0_LEN) violation(owner, "a part of os.Args[0]");
}

static void word(uint32_t i, uintptr_t v, bool ptr, bool cons, bool noscan, uint32_t owner) {
  if (v == 0) return;
  if (noscan) {
    // Data without pointers (bytes, numeric tables): only an integer that
    // points into a live heap object counts as an address. Image addresses
    // are not checked here: packed small integers look like Mach-O image
    // addresses (0x1_xxxxxxxx), and code addresses as integers (Callers,
    // FuncForPC) come from functions that taint the run.
    uintptr_t b, s;
    uint8_t k;
    if (heap_object(v, &b, &s, &k)) violation_at(owner, "an integer that holds a heap address (data)", v);
    return;
  }
  if (!ptr) {
    // An integer that holds an address cannot be moved with its object: stop
    // the snapshot before the package whose state has it.
    static int slides = -1;
    if (slides < 0) slides = image_slides();
    if (in_heap(v)) violation(owner, cons ? "an integer that holds a heap address (conservative object)" : "an integer that holds a heap address (typed word)");
    else if (slides && image_kind(v)) violation_at(owner, "an integer that holds an executable address", v);
    return;
  }
  uintptr_t base, size;
  uint8_t kind;
  if (is_argv0(v)) {
    add_rel(i, 3, 0, 0);  // apply writes this run's os.Args[0]
    return;
  }
  if (heap_object(v, &base, &size, &kind)) {
    uint32_t id = obj_find_or_add(base, size, kind, owner);
    add_rel(i, 1, id, v - base);
    return;
  }
  // Any address in the executable: the second link keeps every section
  // outside the snapshot's at its address with its contents (sameLayout).
  // A variable outside the snapshot gets its value at start from its own
  // init (start packages) or keeps its image value; reading the state of
  // a start package taints the reader (rt_snap_touch).
  if (image_kind(v)) {
    if (image_kind(v) == 2) trace_target(owner, v);
    add_rel(i, 2, v - image_base, 0);
    return;
  }
  if (cons) return;  // an integer in a conservatively scanned object
  violation(owner, "a pointer outside the heap and the executable");
}

static void put_rels(void) {
  put32(nrels);
  for (uint32_t i = 0; i < nrels; i++) {
    put32(rels[i].word);
    put8(rels[i].kind);
    put64(rels[i].target);
    put64(rels[i].addend);
  }
  nrels = 0;
}

static void dump_bytes(const uint8_t *p, uintptr_t size) {
  put(p, size);
  static const uint8_t z[8];
  if (size % 8) put(z, 8 - size % 8);
}

static void dump(void) {
  graph_finish();
  find_segments();
  vranges_init();
  const char *tr = rt_getenv("MARMOT_SNAPSHOT_TRACEFILE");
  if (tr && *tr) snap_trace_fd = open(tr, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0644);
  // Packages in the snapshot, in the order their inits ran.
  int64_t *pk = malloc((size_t)ntab * sizeof(int64_t));
  int64_t npk = 0;
  if (!pk) snap_fail("out of memory");
  for (int64_t i = 0; i < ntab; i++)
    if (done[i] && !(tab[i].flags & SNAP_START)) pk[npk++] = i;
  for (int64_t a = 1; a < npk; a++)
    for (int64_t b = a; b > 0 && order[pk[b]] < order[pk[b - 1]]; b--) {
      int64_t t = pk[b];
      pk[b] = pk[b - 1];
      pk[b - 1] = t;
    }

  if (snap_trace_fd >= 0) {
    // Per package: in the snapshot or not, and its variable count.
    for (int64_t i = 0; i < ntab; i++) {
      char buf[256];
      int n = snprintf(buf, sizeof buf, "package %.*s: %s, %lld variables, order %d\n", (int)tab[i].namelen, tab[i].name,
                       (tab[i].flags & SNAP_START) ? "start" : done[i] ? "snapshot" : "runs at start",
                       (long long)tab[i].nglobs, order[i]);
      (void)!write(snap_trace_fd, buf, (size_t)n);
    }
  }
  // String keys hash with seed^hashkey, and hashkey is random per process.
  // Store the effective key (seed^hashkey) and a hashkey of 0, so the dump
  // is the same from build to build; apply xors in this run's hashkey. The
  // maps are not used again: dump ends the process.
  for (int64_t i = 0; i < nrunner_maps; i++) {
    uint8_t *m = runner_maps[i];
    if (m[56] == MAP_KEY_STRING) *(uint64_t *)(m + 8) ^= *hashkey;  // hmap.seed
  }
  put("MSNAPv1", 8);
  put64(image_base);
  uint64_t feat[SNAP_NFEAT];
  cpu_features(feat);
  for (int i = 0; i < SNAP_NFEAT; i++) put64(feat[i]);
  put64(0);  // hashkey: the seeds above are effective keys
  for (int64_t a = 0; a < npk; a++) {
    uint32_t owner = (uint32_t)pk[a];
    const snap_pkg *p = &tab[owner];
    for (int64_t g = 0; g < p->nglobs; g++) {
      const snap_glob *gl = &p->globs[g];
      if (!gl->size) continue;
      const uint8_t *src = gl->addr;
      uintptr_t nw = gl->size / 8;
      for (uintptr_t i = 0; i < nw; i++) {
        bool ptr = gl->bits && ((gl->bits[i / 8] >> (i % 8)) & 1);
        argv0_header(ptr, (const uintptr_t *)src, i, nw, owner);
        word((uint32_t)i, ((const uintptr_t *)src)[i], ptr, false, false, owner);
      }
      if (has_argv0_copy(src, gl->size)) violation(owner, "a copy of os.Args[0]");
      put8('G');
      put32(owner);
      put64((uintptr_t)gl->addr - image_base);
      put64(gl->size);
      dump_bytes(src, gl->size);
      put_rels();
    }
    // The objects this package's state reaches first.
    while (qhead < qlen) {
      uint32_t id = queue[qhead++];
      sobj *o = &objs[id];
      uintptr_t base = o->base, size = o->size;
      uint8_t kind = o->kind;
      uint32_t ow = o->owner;
      for (uintptr_t i = 0; i < size / 8; i++) {
        bool ptr = obj_ptr_word(&objs[id], i);
        argv0_header(ptr, (const uintptr_t *)base, i, size / 8, ow);
        word((uint32_t)i, ((const uintptr_t *)base)[i], ptr, kind == RT_ALLOC_CONSERVATIVE, kind == RT_ALLOC_NOSCAN, ow);
      }
      if (has_argv0_copy((const uint8_t *)base, size)) violation(ow, "a copy of os.Args[0]");
      put8('O');
      put32(id);
      put64(size);
      put8(kind == RT_ALLOC_NOSCAN);
      dump_bytes((const uint8_t *)base, size);
      put_rels();
    }
  }
  // Maps in the snapshot. A key type that hashes addresses (anything with
  // pointers but a string) would need a rehash at start: not yet.
  for (int64_t i = 0; i < nrunner_maps; i++) {
    uintptr_t m = (uintptr_t)runner_maps[i];
    uint32_t h = (uint32_t)((m >> 4) * 0x9e3779b1u) & (ohcap ? ohcap - 1 : 0);
    if (!ohcap) break;
    uint32_t id = UINT32_MAX;
    while (ohash[h]) {
      if (objs[ohash[h] - 1].base == m) {
        id = ohash[h] - 1;
        break;
      }
      h = (h + 1) & (ohcap - 1);
    }
    if (id == UINT32_MAX) continue;
    const uint8_t *key = *(const uint8_t *const *)(m + 72);  // hmap.key
    uintptr_t ptrdata = *(const uintptr_t *)(key + 8);
    uint8_t kind = key[48];  // _type.kind
    if (ptrdata != 0 && kind != 24 /* string */) {
      violation(objs[id].owner, "a map whose keys hash addresses");
      continue;
    }
    // Generic keys chain hashes with hashkey inside: no seed keeps their
    // layout under another hashkey. An empty one is fine (its first insert
    // reseeds it).
    if (((const uint8_t *)m)[56] == MAP_KEY_GENERIC && *(const int64_t *)m != 0) {
      violation(objs[id].owner, "a map whose key type has no fast hash");
      continue;
    }
    put8('M');
    put32(id);
  }
  for (int i = 0; i < nrinputs; i++) {
    put8('I');
    put32((uint32_t)rinputs[i].keylen);
    for (uint64_t j = 0; j < rinputs[i].keylen; j++) put8((uint8_t)rinputs[i].key[j]);
    put64(rinputs[i].hash);
  }
  put8('E');
  if (survey_fd >= 0) write_cut(0, "survey mode", 4);
  if (bad_owner >= 0) write_cut_at(bad_owner, bad_why, bad_target, 4);
  int fd = open(outpath, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0644);
  if (fd < 0) snap_fail("cannot write the dump");
  for (size_t off = 0; off < olen;) {
    ssize_t w = write(fd, ob + off, olen - off);
    if (w <= 0) snap_fail("cannot write the dump");
    off += (size_t)w;
  }
  close(fd);
  _exit(0);
}

#endif  // RT_SNAP
