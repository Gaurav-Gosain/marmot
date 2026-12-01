// pctab.c: the pc table, read in C without allocation or locks (pctab.h).
// Every read is bounds checked against the table size: a bad offset reads 0.

#include "pctab.h"

#if !RT_ARCH_WASM32 && (RT_ARCH_AMD64 || RT_ARCH_ARM64) && (RT_OS_LINUX || RT_OS_DARWIN)

const uint8_t *pt;
uintptr_t pt_len, pt_base;
uint32_t pt_nfuncs, pt_nfiles, pt_ndirs, pt_npkgs, pt_quantum, pt_text_end;
uint32_t pt_func_off, pt_file_off, pt_dir_off, pt_pkg_off, pt_line_off, pt_str_off;
uint32_t pt_ninl, pt_inl_idx, pt_inl_off;
static _Atomic int pt_state;  // 0 not read, 1 read and valid, 2 no table

uint32_t pt_u32(uint32_t off) {
  if ((uintptr_t)off + 4 > pt_len) return 0;
  const uint8_t *p = pt + off;
  return (uint32_t)p[0] | (uint32_t)p[1] << 8 | (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

uint32_t pt_uvar(uint32_t *off) {
  uint32_t v = 0;
  for (unsigned s = 0; s < 35; s += 7) {
    if (*off >= pt_len) return v;
    uint8_t c = pt[(*off)++];
    v |= (uint32_t)(c & 0x7f) << s;
    if (c < 0x80) break;
  }
  return v;
}

static bool header(void) {
  const uint8_t *t;
  intptr_t len;
  uintptr_t base;
  if (!rt_pcln(&t, &len, &base) || len < 72 || __builtin_memcmp(t, "MRMTPCLN", 8) != 0) return false;
  pt = t, pt_len = (uintptr_t)len, pt_base = base;
  uint32_t version = pt_u32(8);
  if (version < 2 || version > 5) return false;
  pt_nfuncs = pt_u32(12), pt_nfiles = pt_u32(16), pt_ndirs = pt_u32(20), pt_npkgs = pt_u32(24);
  pt_quantum = pt_u32(28), pt_text_end = pt_u32(32), pt_func_off = pt_u32(36), pt_file_off = pt_u32(40);
  pt_dir_off = pt_u32(44), pt_pkg_off = pt_u32(48), pt_line_off = pt_u32(52), pt_str_off = pt_u32(56);
  if (version >= 3) pt_ninl = pt_u32(60), pt_inl_idx = pt_u32(64), pt_inl_off = pt_u32(68);
  if (!pt_quantum) pt_quantum = 1;
  return (uintptr_t)pt_func_off + (uintptr_t)pt_nfuncs * 12 <= pt_len && pt_str_off <= pt_len && pt_nfuncs;
}

// Called at startup (signal_init, preempt_init), before any handler reads
// the table; a second call returns the first answer.
bool pt_init(void) {
  int s = atomic_load(&pt_state);
  if (s == 0) {
    s = header() ? 1 : 2;
    if (s == 2) pt = NULL, pt_len = 0;
    atomic_store(&pt_state, s);
  }
  return s == 1;
}

// The prefix of the string record at off (its table entry tab[idx-1]), and
// the rest of the record.
void pt_record(uint32_t off, uint32_t tab, uint32_t ntab, const char **prefix, const char **rest) {
  uint32_t i = pt_str_off + off;
  if (i >= pt_len) {
    *prefix = "", *rest = "?";
    return;
  }
  uint32_t idx = pt_uvar(&i);
  *rest = (const char *)pt + i;
  *prefix = "";
  if (idx >= 1 && idx <= ntab) {
    uint32_t p = pt_str_off + pt_u32(tab + 4 * (idx - 1));
    if (p < pt_len) *prefix = (const char *)pt + p;
  }
}

bool pt_contains(uintptr_t pc) {
  if (!pt || pc < pt_base || pc - pt_base >= pt_text_end) return false;
  return (uint32_t)(pc - pt_base) >= pt_u32(pt_func_off);
}

static void file_of(uint32_t f, pt_frame *fr) {
  if (f < pt_nfiles) pt_record(pt_u32(pt_file_off + 4 * f), pt_dir_off, pt_ndirs, &fr->dir, &fr->file);
  else fr->dir = "", fr->file = "?";
}

int pt_frames(uintptr_t pc, pt_frame *out, int max) {
  if (max <= 0 || !pt_contains(pc)) return 0;
  uint32_t off = (uint32_t)(pc - pt_base);
  uint32_t lo = 0, hi = pt_nfuncs;
  while (hi - lo > 1) {
    uint32_t mid = lo + (hi - lo) / 2;
    if (pt_u32(pt_func_off + 12 * mid) <= off) lo = mid;
    else hi = mid;
  }
  uint32_t k = lo, start = pt_u32(pt_func_off + 12 * k);
  uintptr_t entry = pt_base + start;
  const char *fpre, *fname;
  pt_record(pt_u32(pt_func_off + 12 * k + 4), pt_pkg_off, pt_npkgs, &fpre, &fname);
  // The line row at off: line 0 is a function without lines (C code).
  uint32_t i = pt_line_off + pt_u32(pt_func_off + 12 * k + 8);
  uint32_t n = pt_uvar(&i), line = pt_uvar(&i), file = pt_uvar(&i);
  uint32_t at = start, l = line, f = file;
  for (; n > 0; n--) {
    uint32_t d = pt_uvar(&i), z = pt_uvar(&i);
    int32_t v = (int32_t)(z >> 1) ^ -(int32_t)(z & 1);
    int32_t changed = v & 1;
    at += d * pt_quantum;
    l = (uint32_t)((int32_t)l + (v - changed) / 2);
    if (changed) f = pt_uvar(&i);
    if (at > off) break;
    line = l, file = f;
  }
  pt_frame cur = {fpre, fname, "", "", line, entry};
  if (line != 0) file_of(file, &cur);
  int got = 0;
  // Calls inlined at off, innermost first.
  if (pt_ninl) {
    uint32_t a = 0, b = pt_ninl, tree = 0;
    bool found = false;
    while (a < b) {
      uint32_t mid = a + (b - a) / 2, fk = pt_u32(pt_inl_idx + 8 * mid);
      if (fk == k) {
        tree = pt_inl_off + pt_u32(pt_inl_idx + 8 * mid + 4);
        found = true;
        break;
      }
      if (fk < k) a = mid + 1;
      else b = mid;
    }
    if (found) {
      uint32_t j = tree, nn = pt_uvar(&j), nodes = j;
      for (uint32_t x = 0; x < nn; x++)
        for (int q = 0; q < 4; q++) pt_uvar(&j);
      uint32_t nr = pt_uvar(&j), pos = start, node = 0;
      for (uint32_t x = 0; x < nr; x++) {
        uint32_t gap = pt_uvar(&j), len = pt_uvar(&j), nd = pt_uvar(&j);
        uint32_t rlo = pos + gap * pt_quantum;
        pos = rlo + len * pt_quantum;
        if (off < rlo) break;
        if (off < pos) {
          node = nd;
          break;
        }
      }
      while (node != 0 && node <= nn && got < max) {
        uint32_t c = nodes, parent = 0, rec = 0, nfile = 0, nline = 0;
        for (uint32_t x = 0; x < node; x++) {
          parent = pt_uvar(&c), rec = pt_uvar(&c);
          nfile = pt_uvar(&c), nline = pt_uvar(&c);
        }
        pt_record(rec, pt_pkg_off, pt_npkgs, &cur.pkg, &cur.name);
        out[got++] = cur;
        // The caller's frame: its line is the call site.
        cur.pkg = fpre, cur.name = fname, cur.line = nline;
        file_of(nfile, &cur);
        node = parent;
      }
    }
  }
  if (got < max) out[got++] = cur;
  return got;
}

#endif
