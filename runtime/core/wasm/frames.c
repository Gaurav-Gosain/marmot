// wasm-frames.o: the runtime half of the wasm frame stack (the backend's
// WasmFrames.cpp, MARMOT_WASM_FRAMES), linked only with the switch. It
// defines the wasm globals __marmot_ftop and __marmot_fsite, the push and
// the segments of the frame stack, the goroutine switch wrappers, and the
// two hooks that pcln.c calls when they are linked (weak references), so the
// runtime finds frames and names on any wasm host, with no host import:
//
//   rt_wasm_host_callers(buf, max): the sites on the frame stack, innermost
//     first, as offsets from the start of the "marmot_sites" section: the
//     block plus the site index (pcln.c adds 1; lookups use pc-1).
//   rt_wasm_host_pcln(ptr, cap): a pc table (MPCW: "MPCW", the code start 0,
//     then a version 2 MRMTPCLN table) whose "code" is that section: each
//     function covers its site block, one quantum (1) per site.
//     Built from the blocks on the first call.
//
// The frame stack is a list of segments of FRAMES_SEG bytes, aligned to
// their size. A segment starts with four words: the top below it (0: none),
// a cached next segment, and (the first segment of a goroutine) the
// goroutine's entry and argument. Slots of two words start after them. A
// goroutine's first segment is the bottom of its stack
// (__wrap_rt_ctx_init_wasm); later ones come from the heap. Each goroutine
// switch keeps the switching goroutine's top and site in locals of
// __wrap_rt_ctx_switch, which Asyncify saves.
#include <stdint.h>

#include "../src/internal.h"

#if RT_ARCH_WASM32

#define FRAMES_SEG 2048u
#define FRAMES_MASK (FRAMES_SEG - 1)
#define FRAMES_HDR 16u

__asm__(".globl __marmot_ftop\n.globaltype __marmot_ftop, i32\n__marmot_ftop:\n");
__asm__(".globl __marmot_fsite\n.globaltype __marmot_fsite, i32\n__marmot_fsite:\n");

static inline uintptr_t get_ftop(void) {
  uintptr_t v;
  __asm__ volatile("global.get __marmot_ftop\n\tlocal.set %0" : "=r"(v));
  return v;
}

static inline void set_ftop(uintptr_t v) {
  __asm__ volatile("local.get %0\n\tglobal.set __marmot_ftop" ::"r"(v));
}

static inline uint32_t get_fsite(void) {
  uint32_t v;
  __asm__ volatile("global.get __marmot_fsite\n\tlocal.set %0" : "=r"(v));
  return v;
}

static inline void set_fsite(uint32_t v) {
  __asm__ volatile("local.get %0\n\tglobal.set __marmot_fsite" ::"r"(v));
}

static uint32_t *seg_alloc(void) {
  // os_map returns page-aligned memory: aligned to FRAMES_SEG too.
  uint32_t *s = os_map(FRAMES_SEG);
  if (!s) rt_throw("out of memory allocating the frame stack");
  s[1] = 0;
  return s;
}

static uint32_t *g0_seg;

// The slot for a push at top t, a segment boundary or 0: the first slot of
// the next segment (the cached one, or a new one).
uintptr_t __marmot_frames_grow(uintptr_t t) {
  uint32_t *s;
  if (t) {
    uint32_t *full = (uint32_t *)(t - FRAMES_SEG);
    if (!full[1]) full[1] = (uint32_t)(uintptr_t)seg_alloc();
    s = (uint32_t *)(uintptr_t)full[1];
  } else {
    if (!g0_seg) g0_seg = seg_alloc();
    s = g0_seg;
  }
  s[0] = (uint32_t)t;
  return (uintptr_t)s + FRAMES_HDR;
}

// The entry of every function with frames: a slot {block, the caller's
// site index} on top; returns the slot.
uintptr_t __marmot_frames_push(const uint32_t *block) {
  uintptr_t t = get_ftop();
  if (!(t & FRAMES_MASK)) t = __marmot_frames_grow(t);
  uint32_t *s = (uint32_t *)t;
  s[0] = (uint32_t)(uintptr_t)block;
  s[1] = get_fsite();
  set_ftop(t + 8);
  return t;
}

void __real_rt_ctx_switch(void **save, void *to);
void *__real_rt_ctx_init_wasm(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg);

NOINLINE void __wrap_rt_ctx_switch(void **save, void *to) {
  uintptr_t t = get_ftop();
  uint32_t site = get_fsite();
  __real_rt_ctx_switch(save, to);
  set_ftop(t);  // resumed
  set_fsite(site);
}

// A goroutine's entry: its frame stack starts at its first segment.
static void frames_start(void *p) {
  uint32_t *s = p;
  void (*fn)(void *) = (void (*)(void *))(uintptr_t)s[2];
  void *arg = (void *)(uintptr_t)s[3];
  set_ftop((uintptr_t)s + FRAMES_HDR);
  set_fsite(0);
  fn(arg);
}

void *__wrap_rt_ctx_init_wasm(uintptr_t lo, uintptr_t hi, void (*fn)(void *), void *arg) {
  uintptr_t seg = (lo + FRAMES_MASK) & ~(uintptr_t)FRAMES_MASK;
  if (seg + 2 * FRAMES_SEG > hi) rt_throw("wasm frames: goroutine stack too small for the frame stack");
  uint32_t *s = (uint32_t *)seg;
  s[0] = 0;
  s[1] = 0;
  s[2] = (uint32_t)(uintptr_t)fn;
  s[3] = (uint32_t)(uintptr_t)arg;
  return __real_rt_ctx_init_wasm(seg + FRAMES_SEG, hi, frames_start, s);
}

// The site blocks (wasm-ld's encapsulation symbols of the section).
extern const uint8_t __start_marmot_sites[] __attribute__((weak));
extern const uint8_t __stop_marmot_sites[] __attribute__((weak));

static uint32_t get_uvarint(const uint8_t **pp, const uint8_t *end) {
  const uint8_t *p = *pp;
  uint32_t v = 0;
  for (int s = 0; p < end && s < 35; s += 7) {
    uint8_t c = *p++;
    v |= (uint32_t)(c & 0x7f) << s;
    if (c < 0x80) break;
  }
  *pp = p;
  return v;
}

int32_t rt_wasm_host_callers(uint32_t *buf, int32_t max) {
  if (!__start_marmot_sites) return 0;
  uintptr_t base = (uintptr_t)__start_marmot_sites, end = (uintptr_t)__stop_marmot_sites;
  int32_t n = 0;
  uintptr_t cur = get_ftop();
  uint32_t i = get_fsite();  // the innermost frame's site
  for (int steps = 0; cur && !(cur & 3) && n < max && steps < 1 << 20; steps++) {
    if ((cur & FRAMES_MASK) == FRAMES_HDR) {
      cur = *(uint32_t *)(cur - FRAMES_HDR);  // the segment below
      continue;
    }
    cur -= 8;  // a slot: the site block, the caller's site index
    uintptr_t blk = *(uint32_t *)cur;
    uint32_t si = i;
    i = *(uint32_t *)(cur + 4);  // the site of the next frame out
    if (blk < base || blk >= end) continue;
    const uint8_t *p = (const uint8_t *)blk;
    uint32_t nsites = get_uvarint(&p, (const uint8_t *)end);
    if (nsites == 0) continue;
    if (si >= nsites) si = 0;  // fn mode, or no call yet
    buf[n++] = (uint32_t)(blk + si - base);
  }
  return n;
}

// ---- the pc table ----

typedef struct {
  uint8_t *p;
  uint32_t n, cap;  // cap 0: count only
} wbuf;

static void put(wbuf *w, const void *s, uint32_t k) {
  if (w->cap && w->n + k <= w->cap) __builtin_memcpy(w->p + w->n, s, k);
  w->n += k;
}
static void put32(wbuf *w, uint32_t v) {
  uint8_t b[4] = {(uint8_t)v, (uint8_t)(v >> 8), (uint8_t)(v >> 16), (uint8_t)(v >> 24)};
  put(w, b, 4);
}
static void uvarint(wbuf *w, uint32_t v) {
  while (v >= 0x80) {
    uint8_t c = (uint8_t)(v | 0x80);
    put(w, &c, 1);
    v >>= 7;
  }
  uint8_t c = (uint8_t)v;
  put(w, &c, 1);
}
static void svarint(wbuf *w, int32_t v) { uvarint(w, ((uint32_t)v << 1) ^ (uint32_t)(v >> 31)); }
static uint32_t slen(const char *s) {
  uint32_t n = 0;
  while (s && s[n]) n++;
  return n;
}

// A decoded site block.
typedef struct {
  const uint8_t *at, *lines, *next;  // the block, its first delta, the next block
  uint32_t nsites, line0;
  const char *prefix, *file, *tail;
} block;

static const uint8_t *skip_pad(const uint8_t *p, const uint8_t *end) {
  while (p < end && !*p) p++;  // no block starts with 0 (nsites >= 1)
  return p;
}

// Decodes the block at p (inside the section) into b.
static void read_block(const uint8_t *p, const uint8_t *end, block *b) {
  b->at = p;
  b->nsites = get_uvarint(&p, end);
  uint32_t ctx = (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
  p += 4;
  const uint32_t *c = (const uint32_t *)(uintptr_t)ctx;
  b->prefix = (const char *)(uintptr_t)c[0];
  b->file = (const char *)(uintptr_t)c[1];
  b->line0 = get_uvarint(&p, end);
  b->tail = (const char *)p;
  while (p < end && *p) p++;
  p++;
  b->lines = p;
  for (uint32_t i = 1; i < b->nsites; i++) get_uvarint(&p, end);
  b->next = skip_pad(p, end);
}

#define FOR_BLOCKS(b)                                                                  \
  for (const uint8_t *p_ = skip_pad(__start_marmot_sites, __stop_marmot_sites);        \
       p_ < __stop_marmot_sites && (read_block(p_, __stop_marmot_sites, &b), 1); p_ = b.next)

// Interned strings (files, package prefixes): pointer equality first, then
// the text, since each object has its own copy.
typedef struct {
  const char **s;
  uint32_t n, cap;
} strset;

static uint32_t intern(strset *t, const char *f, int add) {
  for (uint32_t i = 0; i < t->n; i++)
    if (t->s[i] == f) return i;
  uint32_t fl = slen(f);
  for (uint32_t i = 0; i < t->n; i++)
    if (slen(t->s[i]) == fl && !__builtin_memcmp(t->s[i], f, fl)) return i;
  if (!add) return 0;
  if (t->n == t->cap) {
    uint32_t nc = t->cap ? 2 * t->cap : 64;
    const char **nf = os_map(nc * sizeof *nf);
    if (!nf) return 0;
    if (t->s) __builtin_memcpy(nf, t->s, t->n * sizeof *nf);
    t->s = nf, t->cap = nc;
  }
  t->s[t->n] = f;
  return t->n++;
}

static strset files, pkgs;

// The line program of b: one row per site whose line differs from the one
// before it.
static void line_program(wbuf *w, const block *b) {
  const uint8_t *p = b->lines, *end = __stop_marmot_sites;
  uint32_t rows = 0;
  for (uint32_t i = 1; i < b->nsites; i++) rows += get_uvarint(&p, end) != 0;
  uvarint(w, rows);
  uvarint(w, b->line0);
  uvarint(w, intern(&files, b->file, 0));
  p = b->lines;
  uint32_t prev = 0;
  for (uint32_t i = 1; i < b->nsites; i++) {
    uint32_t z = get_uvarint(&p, end);
    if (!z) continue;
    int32_t d = (int32_t)(z >> 1) ^ -(int32_t)(z & 1);
    uvarint(w, i - prev);
    svarint(w, d * 2);
    prev = i;
  }
}

// The table in w (a version 2 MRMTPCLN table behind the MPCW header): the
// "code" is the section, each function covers its block, one quantum (1)
// per site.
static void encode(wbuf *w) {
  const uint8_t *start = __start_marmot_sites;
  uint32_t nfuncs = 0, linesz = 0;
  block b;
  wbuf cnt = {0};
  FOR_BLOCKS(b) {
    nfuncs++;
    intern(&files, b.file, 1);
    intern(&pkgs, b.prefix, 1);
  }
  FOR_BLOCKS(b) {
    cnt.n = 0;
    line_program(&cnt, &b);
    linesz += cnt.n;
  }
  const uint32_t hdr = 8 + 4 * 13;
  uint32_t funcOff = hdr, fileOff = funcOff + 12 * nfuncs, dirOff = fileOff + 4 * files.n, pkgOff = dirOff + 4,
           lineOff = pkgOff + 4 * pkgs.n, strOff = lineOff + linesz;
  put(w, "MPCW", 4);
  put32(w, 0);
  put(w, "MRMTPCLN", 8);
  put32(w, 2);
  put32(w, nfuncs);
  put32(w, files.n);
  put32(w, 1);  // one directory prefix: ""
  put32(w, pkgs.n);
  put32(w, 1);  // quantum: a site
  put32(w, (uint32_t)(__stop_marmot_sites - start));
  put32(w, funcOff);
  put32(w, fileOff);
  put32(w, dirOff);
  put32(w, pkgOff);
  put32(w, lineOff);
  put32(w, strOff);
  // Strings: "" at 0, the package prefixes, the file records (directory
  // prefix 1: ""), the name records (their package prefix).
  uint32_t pkgStr = 1, fileStr = pkgStr;
  for (uint32_t i = 0; i < pkgs.n; i++) fileStr += slen(pkgs.s[i]) + 1;
  uint32_t nameStr = fileStr;
  for (uint32_t i = 0; i < files.n; i++) nameStr += 1 + slen(files.s[i]) + 1;
  // Functions: start, name record, line program offset.
  uint32_t s = nameStr, lo = 0;
  FOR_BLOCKS(b) {
    put32(w, (uint32_t)(b.at - start));
    put32(w, s);
    put32(w, lo);
    cnt.n = 0;
    uvarint(&cnt, intern(&pkgs, b.prefix, 0) + 1);
    s += cnt.n + slen(b.tail) + 1;
    cnt.n = 0;
    line_program(&cnt, &b);
    lo += cnt.n;
  }
  for (uint32_t i = 0, fs = fileStr; i < files.n; i++) {
    put32(w, fs);
    fs += 1 + slen(files.s[i]) + 1;
  }
  put32(w, 0);  // the directory prefix: "" at 0
  for (uint32_t i = 0, ps = pkgStr; i < pkgs.n; i++) {
    put32(w, ps);
    ps += slen(pkgs.s[i]) + 1;
  }
  FOR_BLOCKS(b) line_program(w, &b);
  uint8_t z = 0, one = 1;
  put(w, &z, 1);
  for (uint32_t i = 0; i < pkgs.n; i++) put(w, pkgs.s[i], slen(pkgs.s[i]) + 1);
  for (uint32_t i = 0; i < files.n; i++) {
    put(w, &one, 1);
    put(w, files.s[i], slen(files.s[i]) + 1);
  }
  FOR_BLOCKS(b) {
    uvarint(w, intern(&pkgs, b.prefix, 0) + 1);
    put(w, b.tail, slen(b.tail) + 1);
  }
}

static uint8_t *table;
static uint32_t tablelen;

int32_t rt_wasm_host_pcln(void *ptr, int32_t cap) {
  if (!__start_marmot_sites) return 0;
  if (!table) {
    wbuf c = {0};
    encode(&c);
    uint8_t *t = os_map(c.n);
    if (!t) return 0;
    wbuf w = {t, 0, c.n};
    encode(&w);
    if (w.n != c.n) return 0;
    table = t, tablelen = c.n;
  }
  if (cap >= (int32_t)tablelen && ptr) __builtin_memcpy(ptr, table, tablelen);
  return (int32_t)tablelen;
}

#endif
