// wasm-frames.o: the runtime half of the wasm frame stack (the backend's
// WasmFrames.cpp, MARMOT_WASM_FRAMES), linked only with the switch. It
// defines the wasm globals __marmot_ftop and __marmot_fsite, the push and
// the segments of the frame stack, the goroutine switch wrappers, and the
// two hooks that pcln.c calls when they are linked (weak references), so the
// runtime finds frames and names on any wasm host, with no host import:
//
//   rt_wasm_host_callers(buf, max): the sites on the frame stack, innermost
//     first, as offsets from the start of the "marmot_sites" section (pcln.c
//     adds 1; lookups use pc-1, the site itself).
//   rt_wasm_host_pcln(ptr, cap): a pc table (MPCW: "MPCW", the code start 0,
//     then a version 2 MRMTPCLN table) whose "code" is that section: each
//     function covers its site block's line words, one quantum (4) per site.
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
extern const uint32_t __start_marmot_sites[] __attribute__((weak));
extern const uint32_t __stop_marmot_sites[] __attribute__((weak));

#define FRAMES_MAGIC 0x3152464du  // "MFR1"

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
    if (blk < base || blk + 16 > end || ((uint32_t *)blk)[0] != FRAMES_MAGIC) continue;
    uint32_t nsites = ((uint32_t *)blk)[1];
    if (nsites == 0 || blk + 16 + 4 * (uintptr_t)nsites > end) continue;
    if (si >= nsites) si = 0;  // fn mode, or no call yet
    buf[n++] = (uint32_t)(blk + 16 + 4 * si - base);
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

// The next block at or after p (the linker may pad between blocks).
static const uint32_t *next_block(const uint32_t *p, const uint32_t *end) {
  while (p + 4 <= end && p[0] != FRAMES_MAGIC) p++;
  return p + 4 <= end ? p : end;
}

// Files: the distinct file strings, by first use (pointer equality first,
// then the text: each object has its own copy of a name).
static const char **files;
static uint32_t nfiles, filecap;

static uint32_t file_id(const char *f, int add) {
  for (uint32_t i = 0; i < nfiles; i++)
    if (files[i] == f) return i;
  uint32_t fl = slen(f);
  for (uint32_t i = 0; i < nfiles; i++)
    if (slen(files[i]) == fl && !__builtin_memcmp(files[i], f, fl)) return i;
  if (!add) return 0;
  if (nfiles == filecap) {
    uint32_t nc = filecap ? 2 * filecap : 64;
    const char **nf = os_map(nc * sizeof *nf);
    if (!nf) return 0;
    if (files) __builtin_memcpy(nf, files, nfiles * sizeof *nf);
    files = nf, filecap = nc;
  }
  files[nfiles] = f;
  return nfiles++;
}

// The table in w: two passes over the blocks, the first counts sizes.
static void encode(wbuf *w) {
  const uint32_t *start = __start_marmot_sites, *end = __stop_marmot_sites;
  uint32_t nfuncs = 0, linesz = 0, strsz = 1, textEnd = 0;  // strs: "" first
  wbuf cnt = {0};
  for (const uint32_t *b = next_block(start, end); b < end; b = next_block(b + 4 + b[1], end)) {
    uint32_t ns = b[1];
    const char *name = (const char *)(uintptr_t)b[2], *file = (const char *)(uintptr_t)b[3];
    nfuncs++;
    strsz += 1 + slen(name) + 1;
    uint32_t f = file_id(file, 1);
    (void)f;
    textEnd = (uint32_t)((uintptr_t)(b + 4 + ns) - (uintptr_t)start);
  }
  for (uint32_t i = 0; i < nfiles; i++) strsz += 1 + slen(files[i]) + 1;
  // Line programs: one row per site that changes the line.
  for (const uint32_t *b = next_block(start, end); b < end; b = next_block(b + 4 + b[1], end)) {
    uint32_t ns = b[1], rows = 0;
    for (uint32_t i = 1; i < ns; i++) rows += b[4 + i] != b[3 + i];
    cnt.n = 0;
    uvarint(&cnt, rows);
    uvarint(&cnt, ns ? b[4] : 0);
    uvarint(&cnt, file_id((const char *)(uintptr_t)b[3], 0));
    uint32_t prev = 0;
    for (uint32_t i = 1; i < ns; i++)
      if (b[4 + i] != b[3 + i]) {
        uvarint(&cnt, i - prev);
        svarint(&cnt, (int32_t)(b[4 + i] - b[3 + i]) * 2);
        prev = i;
      }
    linesz += cnt.n;
  }
  const uint32_t hdr = 8 + 4 * 13;
  uint32_t funcOff = hdr, fileOff = funcOff + 12 * nfuncs, dirOff = fileOff + 4 * nfiles, pkgOff = dirOff + 4,
           lineOff = pkgOff + 4, strOff = lineOff + linesz;
  // MPCW header.
  put(w, "MPCW", 4);
  put32(w, 0);
  put(w, "MRMTPCLN", 8);
  put32(w, 2);
  put32(w, nfuncs);
  put32(w, nfiles);
  put32(w, 1);  // one directory prefix: ""
  put32(w, 1);  // one package prefix: ""
  put32(w, 4);  // quantum: a site
  put32(w, textEnd);
  put32(w, funcOff);
  put32(w, fileOff);
  put32(w, dirOff);
  put32(w, pkgOff);
  put32(w, lineOff);
  put32(w, strOff);
  // Functions: start, name record, line program offset. Names follow the
  // file records in the strings: "" at 0, then the files, then the names.
  uint32_t s = 1;
  for (uint32_t i = 0; i < nfiles; i++) s += 1 + slen(files[i]) + 1;
  uint32_t lo = 0;
  for (const uint32_t *b = next_block(start, end); b < end; b = next_block(b + 4 + b[1], end)) {
    put32(w, (uint32_t)((uintptr_t)(b + 4) - (uintptr_t)start));
    put32(w, s);
    put32(w, lo);
    s += 1 + slen((const char *)(uintptr_t)b[2]) + 1;
    uint32_t ns = b[1], rows = 0;
    for (uint32_t i = 1; i < ns; i++) rows += b[4 + i] != b[3 + i];
    cnt.n = 0;
    uvarint(&cnt, rows);
    uvarint(&cnt, ns ? b[4] : 0);
    uvarint(&cnt, file_id((const char *)(uintptr_t)b[3], 0));
    uint32_t prev = 0;
    for (uint32_t i = 1; i < ns; i++)
      if (b[4 + i] != b[3 + i]) {
        uvarint(&cnt, i - prev);
        svarint(&cnt, (int32_t)(b[4 + i] - b[3 + i]) * 2);
        prev = i;
      }
    lo += cnt.n;
  }
  // Files: record offsets.
  uint32_t fs = 1;
  for (uint32_t i = 0; i < nfiles; i++) {
    put32(w, fs);
    fs += 1 + slen(files[i]) + 1;
  }
  put32(w, 0);  // the directory prefix: "" at 0
  put32(w, 0);  // the package prefix: "" at 0
  // Line programs.
  for (const uint32_t *b = next_block(start, end); b < end; b = next_block(b + 4 + b[1], end)) {
    uint32_t ns = b[1], rows = 0;
    for (uint32_t i = 1; i < ns; i++) rows += b[4 + i] != b[3 + i];
    uvarint(w, rows);
    uvarint(w, ns ? b[4] : 0);
    uvarint(w, file_id((const char *)(uintptr_t)b[3], 0));
    uint32_t prev = 0;
    for (uint32_t i = 1; i < ns; i++)
      if (b[4 + i] != b[3 + i]) {
        uvarint(w, i - prev);
        svarint(w, (int32_t)(b[4 + i] - b[3 + i]) * 2);
        prev = i;
      }
  }
  // Strings: "", the file records, the name records (prefix index 1: "").
  uint8_t z = 0, one = 1;
  put(w, &z, 1);
  for (uint32_t i = 0; i < nfiles; i++) {
    put(w, &one, 1);
    put(w, files[i], slen(files[i]));
    put(w, &z, 1);
  }
  for (const uint32_t *b = next_block(start, end); b < end; b = next_block(b + 4 + b[1], end)) {
    const char *name = (const char *)(uintptr_t)b[2];
    put(w, &one, 1);
    put(w, name, slen(name));
    put(w, &z, 1);
  }
  (void)strsz;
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
