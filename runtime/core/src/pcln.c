// pcln.c: find the marmot pc table in the running binary.
// Safe to call while panicking with a corrupted heap: no heap allocation,
// one static initialization (system calls only), result cached.

#include "internal.h"

#if RT_OS_DARWIN
#include <mach-o/getsect.h>
#include <mach-o/ldsyms.h>
#elif RT_OS_LINUX
#include <elf.h>
#include <fcntl.h>
#include <link.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

RT_DATA static int pcln_state;  // 0 not tried, 1 in progress, 2 done
RT_ROOT static const uint8_t *pcln_table;
RT_NOTPTR static intptr_t pcln_len;
static uintptr_t pcln_base;

#if RT_OS_DARWIN
static void pcln_find(void) {
  const struct mach_header_64 *mh = &_mh_execute_header;
  unsigned long size = 0;
  uint8_t *p = getsectiondata(mh, "__TEXT", "__marmot_pcln", &size);
  if (!p || !size) p = getsectiondata(mh, "__MARMOT", "__pcln", &size);
  if (!p || !size) return;
  pcln_table = p;
  pcln_len = (intptr_t)size;
  pcln_base = (uintptr_t)mh;  // __TEXT vmaddr + slide
}
#elif RT_OS_LINUX
static int base_cb(struct dl_phdr_info *info, size_t size, void *data) {
  (void)size;
  uintptr_t lo = UINTPTR_MAX;
  for (int i = 0; i < info->dlpi_phnum; i++) {
    const ElfW(Phdr) *ph = &info->dlpi_phdr[i];
    if (ph->p_type == PT_LOAD && ph->p_vaddr < lo) lo = ph->p_vaddr;
  }
  *(uintptr_t *)data = info->dlpi_addr + (lo == UINTPTR_MAX ? 0 : lo);
  return 1;  // the main program only
}

static void pcln_find(void) {
  int fd = open("/proc/self/exe", O_RDONLY | O_CLOEXEC);
  if (fd < 0) return;
  struct stat st;
  if (fstat(fd, &st) != 0 || st.st_size < (off_t)sizeof(ElfW(Ehdr))) {
    close(fd);
    return;
  }
  uintptr_t fsize = (uintptr_t)st.st_size;
  const uint8_t *f = mmap(NULL, fsize, PROT_READ, MAP_PRIVATE, fd, 0);
  close(fd);
  if (f == MAP_FAILED) return;
  const ElfW(Ehdr) *eh = (const ElfW(Ehdr) *)f;
  bool ok = eh->e_ident[0] == 0x7f && eh->e_ident[1] == 'E' && eh->e_shoff &&
            eh->e_shentsize == sizeof(ElfW(Shdr)) && eh->e_shstrndx < eh->e_shnum &&
            eh->e_shoff + (uintptr_t)eh->e_shnum * sizeof(ElfW(Shdr)) <= fsize;
  if (ok) {
    const ElfW(Shdr) *sh = (const ElfW(Shdr) *)(f + eh->e_shoff);
    const ElfW(Shdr) *strs = &sh[eh->e_shstrndx];
    static const char want[] = ".marmot_pcln";
    for (int i = 0; ok && i < eh->e_shnum; i++) {
      uintptr_t no = strs->sh_offset + sh[i].sh_name;
      if (no + sizeof want > fsize || __builtin_memcmp(f + no, want, sizeof want) != 0) continue;
      if (sh[i].sh_type == SHT_NOBITS || sh[i].sh_offset + sh[i].sh_size > fsize) break;
      uintptr_t base = 0;
      dl_iterate_phdr(base_cb, &base);
      pcln_table = f + sh[i].sh_offset;
      pcln_len = (intptr_t)sh[i].sh_size;
      pcln_base = base;
      return;  // keep the file mapped for the life of the process
    }
  }
  munmap((void *)f, fsize);
}
#elif RT_ARCH_WASM32
// wasm: the table is the module's ".marmot_pcln" custom section, which is
// not in linear memory. A host that offers it (the browser playground:
// wasm-callers.o, linked with MARMOT_WASM_HOSTCALLERS=1, imports
// marmot.pcln and marmot.callers) copies it in on the first lookup. The
// section starts with "MPCW" and the module offset of the code section's
// payload, which the table's offsets are relative to.
extern int32_t rt_wasm_host_pcln(void *ptr, int32_t cap) __attribute__((weak));
extern int32_t rt_wasm_host_callers(uint32_t *buf, int32_t max) __attribute__((weak));
RT_DATA static uint32_t wasm_code_start;

static void pcln_find(void) {
  if (!rt_wasm_host_pcln) return;
  int32_t n = rt_wasm_host_pcln(NULL, 0);
  if (n <= 8) return;
  uint8_t *p = os_map((uintptr_t)n);
  if (!p || rt_wasm_host_pcln(p, n) != n || p[0] != 'M' || p[1] != 'P' || p[2] != 'C' || p[3] != 'W') return;
  wasm_code_start = (uint32_t)p[4] | (uint32_t)p[5] << 8 | (uint32_t)p[6] << 16 | (uint32_t)p[7] << 24;
  pcln_table = p + 8;
  pcln_len = n - 8;
  pcln_base = 0;
}

// The return pcs of the wasm frames on the stack, innermost first, as
// offsets into the code section plus 1 (the host reports the call's own
// offset; lookups use pc-1). 0 without a host that reports frames. pc is
// 64-bit: a Go uintptr on wasm (32-bit uintptr_t here).
RT_API int32_t rt_wasm_callers(uint64_t *pc, int32_t max) {
  if (!rt_wasm_host_callers || max <= 0) return 0;
  const uint8_t *t;
  int64_t len;
  uintptr_t base;
  rt_pcln(&t, &len, &base);  // sets wasm_code_start
  // The host's offsets go in the upper half of pc (max words of 4 bytes),
  // and each pc goes to the front: pc[k] (k <= i) ends at or below
  // buf[i+1], so it never overwrites an offset still to be read.
  uint32_t *buf = (uint32_t *)pc + max;
  int32_t n = rt_wasm_host_callers(buf, max);
  int32_t k = 0;
  for (int32_t i = 0; i < n; i++) {
    uint32_t off = buf[i];
    if (off >= wasm_code_start) pc[k++] = (uint64_t)(off - wasm_code_start) + 1;
  }
  return k;
}
#else
static void pcln_find(void) {}
#endif

RT_API int32_t rt_pcln(const uint8_t **table, int64_t *len, uintptr_t *base) {
  int s = __atomic_load_n(&pcln_state, __ATOMIC_ACQUIRE);
  if (s != 2) {
    int z = 0;
    if (__atomic_compare_exchange_n(&pcln_state, &z, 1, false, __ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
      pcln_find();
      __atomic_store_n(&pcln_state, 2, __ATOMIC_RELEASE);
    } else {
      while (__atomic_load_n(&pcln_state, __ATOMIC_ACQUIRE) != 2) os_yield();
    }
  }
  if (!pcln_table) return 0;
  *table = pcln_table;
  *len = pcln_len;
  *base = pcln_base;
  return 1;
}

// ---- type links (reflect type identity) ----

RT_API void *rt_typeindex(void) {
#if RT_OS_LINUX
  extern uint32_t marmot_tindex_start[] __attribute__((weak, visibility("hidden")));
  return marmot_tindex_start;
#else
  return NULL;
#endif
}

#if RT_OS_DARWIN
RT_API void **rt_typelinks(int64_t *n) {
  unsigned long size = 0;
  uint8_t *p = getsectiondata(&_mh_execute_header, "__DATA", "__marmot_tlinks", &size);
  if (!p || size < sizeof(void *)) {
    *n = 0;
    return NULL;
  }
  *n = (int64_t)(size / sizeof(void *));
  return (void **)p;
}
#elif RT_OS_LINUX || RT_OS_WASI
// The linker defines these for a section named like a C identifier. The
// link uses -z start-stop-gc, so these references keep no entry alive. On
// wasm the driver links the table from the live descriptors (linkTypeLinks
// in internal/driver/wasm.go); without it the symbols are null.
extern void *__start_marmot_tlinks[] __attribute__((weak, visibility("hidden")));
extern void *__stop_marmot_tlinks[] __attribute__((weak, visibility("hidden")));
RT_API void **rt_typelinks(int64_t *n) {
  if (!__start_marmot_tlinks || !__stop_marmot_tlinks || __stop_marmot_tlinks <= __start_marmot_tlinks) {
    *n = 0;
    return NULL;
  }
  *n = __stop_marmot_tlinks - __start_marmot_tlinks;
  return __start_marmot_tlinks;
}
#else
RT_API void **rt_typelinks(int64_t *n) {
  *n = 0;
  return NULL;
}
#endif

// ---- stack maps (pc table versions 4, 5 and 6) ----
//
// Version 5 starts each function's blob with the callee-saved registers
// its prologue saves: uvarint nsaved, then per register uvarint reg (DWARF
// number) and uvarint word (the slot at fp - 8*(word+1)); the rest is as
// version 4.
//
// Version 4 adds, after the version 3 header fields, nsm, smIdxOff and
// smOff: nsm pairs of u32 (function index, offset into the blob at smOff),
// sorted by function index. A function's blob: uvarint nmaps; per map
// uvarint nwords and ceil(nwords/8) bytes, bit i (LSB first) set when the
// word at fp - 8*(i+1) may hold a pointer; uvarint nsites; per site, sorted
// by pc, uvarint delta of the return pc offset (from the function start for
// the first site) and uvarint map id. Every read is bounds checked: a bad
// table means no map (the frame is scanned conservatively).
//
// Version 6 is version 4 with a third uvarint per site: 0, or 1 + the id of
// a map whose set bits are the frame's candidate words at that site (stack
// objects the code reaches after the call only through a pointer). The site's
// own map leaves them out; the frame scan scans them only when a word it keeps
// points into them (sched.c, scan_frames).

static uint32_t rd32(const uint8_t *t, uintptr_t off) {
  return (uint32_t)t[off] | (uint32_t)t[off + 1] << 8 | (uint32_t)t[off + 2] << 16 | (uint32_t)t[off + 3] << 24;
}

// The uvarint at *off (below end), advancing *off; false past end or too long.
static bool rdvar(const uint8_t *t, uintptr_t end, uintptr_t *off, uint32_t *v) {
  uint32_t x = 0;
  for (unsigned s = 0; s < 35; s += 7) {
    if (*off >= end) return false;
    uint8_t c = t[(*off)++];
    x |= (uint32_t)(c & 0x7f) << s;
    if (c < 0x80) {
      *v = x;
      return true;
    }
  }
  return false;
}

// The map of the frame suspended at return address pc in table t (len
// bytes, offsets from base): its word count, with *bits its bitmap; 0 when
// pc has none.
// With saved (version 5, when not NULL): the registers the function
// containing pc saves, at most RT_MAX_SAVED, and *nsaved their number;
// *nsaved is RT_SAVED_UNKNOWN when the table records none for it.
// With cbits (version 6, when not NULL): the candidate map at pc, *cn its
// word count (0: none).
RT_API uint32_t rt_pcln_frameinfo_c(const uint8_t *t, intptr_t len, uintptr_t base, uintptr_t pc,
                                    const uint8_t **bits, rt_saved_reg *saved, uint32_t *nsaved,
                                    const uint8_t **cbits, uint32_t *cn) {
  uintptr_t n = (uintptr_t)len;
  if (nsaved) *nsaved = RT_SAVED_UNKNOWN;
  if (cn) *cn = 0;
  if (!t || n < 84 || __builtin_memcmp(t, "MRMTPCLN", 8) != 0) return 0;
  uint32_t version = rd32(t, 8);
  if (version < 4 || version > 6) return 0;
  uint32_t nfuncs = rd32(t, 12), text_end = rd32(t, 32), func_off = rd32(t, 36);
  uint32_t nsm = rd32(t, 72), idx_off = rd32(t, 76), sm_off = rd32(t, 80);
  if (!nfuncs || !nsm || (uintptr_t)func_off + (uintptr_t)nfuncs * 12 > n ||
      (uintptr_t)idx_off + (uintptr_t)nsm * 8 > n || sm_off >= n)
    return 0;
  if (pc < base || pc - base >= text_end) return 0;
  uint32_t off = (uint32_t)(pc - base);
  if (off < rd32(t, func_off)) return 0;
  uint32_t lo = 0, hi = nfuncs;  // start(lo) <= off < start(hi)
  while (hi - lo > 1) {
    uint32_t mid = lo + (hi - lo) / 2;
    if (rd32(t, func_off + 12 * (uintptr_t)mid) <= off) lo = mid;
    else hi = mid;
  }
  uint32_t fn = lo, foff = off - rd32(t, func_off + 12 * (uintptr_t)fn);
  uint32_t a = 0, b = nsm;
  while (a < b) {
    uint32_t mid = a + (b - a) / 2;
    uint32_t k = rd32(t, idx_off + 8 * (uintptr_t)mid);
    if (k == fn) {
      a = mid;
      b = mid + 1;
      break;
    }
    if (k < fn) a = mid + 1;
    else b = mid;
  }
  if (a >= nsm || rd32(t, idx_off + 8 * (uintptr_t)a) != fn) return 0;
  uintptr_t p = (uintptr_t)sm_off + rd32(t, idx_off + 8 * (uintptr_t)a + 4);
  uint32_t nmaps, nw, nsites, d, id, cid = 0;
  if (version == 5) {
    uint32_t ns, reg, word;
    if (p >= n || !rdvar(t, n, &p, &ns)) return 0;
    for (uint32_t i = 0; i < ns; i++) {
      if (!rdvar(t, n, &p, &reg) || !rdvar(t, n, &p, &word)) return 0;
      if (saved && i < RT_MAX_SAVED) saved[i] = (rt_saved_reg){reg, word};
    }
    if (nsaved) *nsaved = ns <= RT_MAX_SAVED ? ns : RT_SAVED_UNKNOWN;
  }
  if (p >= n || !rdvar(t, n, &p, &nmaps)) return 0;
  uintptr_t maps = p;
  for (uint32_t i = 0; i < nmaps; i++) {
    if (!rdvar(t, n, &p, &nw)) return 0;
    p += ((uintptr_t)nw + 7) / 8;
    if (p > n) return 0;
  }
  if (!rdvar(t, n, &p, &nsites)) return 0;
  uint32_t at = 0;
  for (uint32_t i = 0; i < nsites; i++) {
    if (!rdvar(t, n, &p, &d) || !rdvar(t, n, &p, &id)) return 0;
    if (version == 6 && !rdvar(t, n, &p, &cid)) return 0;
    at += d;
    if (at > foff) return 0;  // sorted: no site at foff
    if (at < foff) continue;
    if (id >= nmaps || cid > nmaps) return 0;
    uint32_t words = 0;
    p = maps;
    for (uint32_t m = 0; m < nmaps; m++) {
      if (!rdvar(t, n, &p, &nw)) return 0;
      if (p + ((uintptr_t)nw + 7) / 8 > n) return 0;
      if (m == id) {
        *bits = t + p;
        words = nw;
      }
      if (cid && m == cid - 1 && cbits && cn) {
        *cbits = t + p;
        *cn = nw;
      }
      p += ((uintptr_t)nw + 7) / 8;
    }
    return words;
  }
  return 0;
}

RT_API uint32_t rt_pcln_frameinfo(const uint8_t *t, intptr_t len, uintptr_t base, uintptr_t pc,
                                  const uint8_t **bits, rt_saved_reg *saved, uint32_t *nsaved) {
  return rt_pcln_frameinfo_c(t, len, base, pc, bits, saved, nsaved, NULL, NULL);
}

RT_API uint32_t rt_pcln_stackmap(const uint8_t *t, intptr_t len, uintptr_t base, uintptr_t pc,
                                 const uint8_t **bits) {
  return rt_pcln_frameinfo(t, len, base, pc, bits, NULL, NULL);
}

// The running binary's table, when it has stack maps (version 4, 5 or 6).
RT_DATA static int sm_state;  // 0 not looked, 1 no maps, 2 maps
RT_ROOT static const uint8_t *sm_t;
RT_NOTPTR static intptr_t sm_len;
RT_NOTPTR static uintptr_t sm_base;

bool pcln_has_stackmaps(void) {
  int s = __atomic_load_n(&sm_state, __ATOMIC_ACQUIRE);
  if (!s) {
    const uint8_t *t;
    int64_t len;
    uintptr_t base;
    s = 1;
    if (rt_pcln(&t, &len, &base) && len >= 84 && rd32(t, 8) >= 4 && rd32(t, 8) <= 6) {
      sm_t = t, sm_len = len, sm_base = base;
      s = 2;
    }
    __atomic_store_n(&sm_state, s, __ATOMIC_RELEASE);
  }
  return s == 2;
}

// The map at pc in the running binary (0: none). pcln_has_stackmaps first.
uint32_t pcln_stackmap(uintptr_t pc, const uint8_t **bits) {
  return rt_pcln_frameinfo(sm_t, sm_len, sm_base, pc, bits, NULL, NULL);
}

// Tests: use table t as the running binary's.
void pcln_test_set(const uint8_t *t, intptr_t len, uintptr_t base) {
  sm_t = t, sm_len = len, sm_base = base;
  __atomic_store_n(&sm_state, 2, __ATOMIC_RELEASE);
}

uint32_t pcln_frameinfo(uintptr_t pc, const uint8_t **bits, rt_saved_reg *saved, uint32_t *nsaved,
                        const uint8_t **cbits, uint32_t *cn) {
  return rt_pcln_frameinfo_c(sm_t, sm_len, sm_base, pc, bits, saved, nsaved, cbits, cn);
}
