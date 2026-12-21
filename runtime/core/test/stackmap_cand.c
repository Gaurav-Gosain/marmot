// Stack object candidates (pc table version 6). The decoder returns a site's
// candidate map. The frame scan scans a candidate only when a word it scans
// points into it: a kept word of its own frame, a word of a frame further in
// (as a callee's save slot), or a word of another candidate it scans (a
// chain). With more candidates than its array holds, or when the goroutine
// has records the rule does not follow, it scans every candidate.
// Frames F (innermost, no map), B (at a site with a map and candidates) and
// A (no map), on a stack the test builds.
// wasm: skip (the frame scan reads 8-byte words; wasm has no frame chain)
// expect-stdout: ok
#include "rtest.h"
#include <stdbool.h>
#include <string.h>

extern void pcln_test_set(const uint8_t *t, intptr_t len, uintptr_t base);
extern void sched_test_scan_frames(uintptr_t lo, uintptr_t hi, uintptr_t fp, uintptr_t pc,
                                   void (*scan)(uintptr_t lo, uintptr_t hi));
extern void sched_test_scan_frames_keep(uintptr_t lo, uintptr_t hi, uintptr_t fp, uintptr_t pc,
                                        void (*scan)(uintptr_t lo, uintptr_t hi));
extern void sched_test_cand_max(uint32_t n);

static void put32(uint8_t *p, uint32_t v) {
  p[0] = (uint8_t)v, p[1] = (uint8_t)(v >> 8), p[2] = (uint8_t)(v >> 16), p[3] = (uint8_t)(v >> 24);
}
static uint8_t tab[512];
static uint32_t tn;
static void var(uint32_t v) {
  while (v >= 0x80) tab[tn++] = (uint8_t)(v | 0x80), v >>= 7;
  tab[tn++] = (uint8_t)v;
}

// Functions A, B, F at 0x100, 0x200, 0x300. B's site at 0x210 has map 0
// (8 words, all scanned but 2, 3 and 5) and candidate map 1 (words 2-3: X,
// word 5: Y).
#define MAP 0xd3
#define CAND 0x2c
static void build(void) {
  memset(tab, 0, sizeof tab);
  memcpy(tab, "MRMTPCLN", 8);
  put32(tab + 8, 6);
  put32(tab + 12, 3);
  put32(tab + 28, 1);
  put32(tab + 32, 0x400);
  put32(tab + 36, 84);
  tn = 84;
  for (uint32_t f = 0; f < 3; f++, tn += 12) put32(tab + tn, 0x100 * (f + 1));
  put32(tab + 72, 1);
  put32(tab + 76, tn);
  put32(tab + tn, 1);  // B
  put32(tab + tn + 4, 0);
  tn += 8;
  put32(tab + 80, tn);
  var(2);
  var(8), tab[tn++] = MAP;
  var(8), tab[tn++] = CAND;
  var(1), var(0x10), var(0), var(2);
}

static void decoder(void) {
  uintptr_t base = 0x10000;
  const uint8_t *bits = 0, *cbits = 0;
  uint32_t cn = 0;
  CHECK(rt_pcln_frameinfo_c(tab, tn, base, base + 0x210, &bits, NULL, NULL, &cbits, &cn) == 8);
  CHECK(bits[0] == MAP && cn == 8 && cbits[0] == CAND);
  CHECK(rt_pcln_stackmap(tab, tn, base, base + 0x210, &bits) == 8 && bits[0] == MAP);
  CHECK(rt_pcln_frameinfo_c(tab, tn, base, base + 0x214, &bits, NULL, NULL, &cbits, &cn) == 0 && cn == 0);
  for (uint32_t cut = 0; cut < tn; cut++) {  // truncated: whole maps or none
    cn = 0;
    uint32_t n = rt_pcln_frameinfo_c(tab, cut, base, base + 0x210, &bits, NULL, NULL, &cbits, &cn);
    CHECK(n == 0 || (n == 8 && bits + 1 <= tab + cut));
    CHECK(cn == 0 || (cn == 8 && cbits + 1 <= tab + cut));
  }
}

static uintptr_t stack[128];
static int nscan;
static uintptr_t scanned[64][2];
static void rec(uintptr_t lo, uintptr_t hi) {
  CHECK(nscan < 64);
  scanned[nscan][0] = lo, scanned[nscan][1] = hi;
  nscan++;
}
static bool was_scanned(uintptr_t *p) {
  uintptr_t a = (uintptr_t)p;
  for (int i = 0; i < nscan; i++)
    if (a >= scanned[i][0] && a + 8 <= scanned[i][1]) return true;
  return false;
}

// F at stack[16], B at stack[48], A at stack[80]. B's word i is at
// stack[47 - i]: X is stack[44..45], Y is stack[42].
#define X (&stack[44])
#define Y (&stack[42])
static uintptr_t frames(uintptr_t base) {
  memset(stack, 0, sizeof stack);
  stack[16] = (uintptr_t)&stack[48], stack[17] = base + 0x210;  // F's record: caller B at its site
  stack[48] = (uintptr_t)&stack[80], stack[49] = base + 0x110;  // B's record: caller A
  stack[80] = 0, stack[81] = 0;
  return (uintptr_t)&stack[16];
}

typedef void (*scanner)(uintptr_t, uintptr_t, uintptr_t, uintptr_t, void (*)(uintptr_t, uintptr_t));
static uintptr_t base = 0x100000;
static void walk(scanner f) {
  nscan = 0;
  f((uintptr_t)&stack[0], (uintptr_t)&stack[128], (uintptr_t)&stack[16], base + 0x310, rec);
}

static void scan(void) {
  pcln_test_set(tab, tn, base);
  // Nothing points into X or Y: neither is scanned; the map's words are.
  frames(base);
  walk(sched_test_scan_frames);
  CHECK(!was_scanned(&X[0]) && !was_scanned(&X[1]) && !was_scanned(Y));
  CHECK(was_scanned(&stack[47]) && was_scanned(&stack[43]) && was_scanned(&stack[40]));
  // A kept word of B (word 0) points inside X: X is scanned, Y is not.
  frames(base);
  stack[47] = (uintptr_t)&X[1] + 4;
  walk(sched_test_scan_frames);
  CHECK(was_scanned(&X[0]) && was_scanned(&X[1]) && !was_scanned(Y));
  // A word of F (a callee's save slot) points at Y.
  frames(base);
  stack[20] = (uintptr_t)Y;
  walk(sched_test_scan_frames);
  CHECK(!was_scanned(&X[0]) && was_scanned(Y));
  // A chain: B's word 0 points at X, X points at Y.
  frames(base);
  stack[47] = (uintptr_t)X;
  X[1] = (uintptr_t)Y;
  walk(sched_test_scan_frames);
  CHECK(was_scanned(&X[0]) && was_scanned(Y));
  // The end of X is not inside X.
  frames(base);
  stack[47] = (uintptr_t)&X[2];
  walk(sched_test_scan_frames);
  CHECK(!was_scanned(&X[0]));
  // Room for one candidate range: every candidate is scanned.
  frames(base);
  sched_test_cand_max(1);
  walk(sched_test_scan_frames);
  sched_test_cand_max(0);
  CHECK(was_scanned(&X[0]) && was_scanned(&X[1]) && was_scanned(Y));
  // A goroutine with records the rule does not follow: every candidate.
  frames(base);
  walk(sched_test_scan_frames_keep);
  CHECK(was_scanned(&X[0]) && was_scanned(&X[1]) && was_scanned(Y));
}

void marmot_main(void) {
  build();
  decoder();
  scan();
  out("ok\n");
}
