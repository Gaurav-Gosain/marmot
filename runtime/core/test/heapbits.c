// The pointer bits of small precise objects: each word of each element, for
// maps of 1 to 200 words, arrays of them, and objects at any place in a word
// of the bitmap. The words past the last whole element hold no pointer.
// expect-stdout: ok
#include "rtest.h"

#define W sizeof(uintptr_t)

static uint32_t rnd = 12345;

static uint32_t next(void) {
  rnd = rnd * 1664525 + 1013904223;
  return rnd >> 8;
}

static void check(uintptr_t ew, uintptr_t count) {
  static uint8_t maps[4096][25];
  static uint32_t used_maps;
  uint8_t *m = maps[used_maps++ % 4096];
  for (uintptr_t i = 0; i < 25; i++) m[i] = (uint8_t)next();
  uintptr_t size = ew * count * W;
  char *p = rt_alloc(size, RT_ALLOC_PRECISE, m, ew * W);
  void *base = 0;
  uintptr_t sz = 0;
  CHECK(rt_heap_object_span(p, &base, &sz) == RT_HEAPOBJ_PRECISE);
  CHECK(base == p && sz >= size);
  for (uintptr_t i = 0; i < sz / W; i++) {
    uintptr_t e = i % ew;
    int want = i < ew * count && ((m[e / 8] >> (e % 8)) & 1);
    CHECK(rt_heap_ptr_word(base, i * W) == want);
  }
}

void marmot_main(void) {
  for (uintptr_t ew = 1; ew <= 200; ew++) {
    check(ew, 1);
    check(ew, 2);
    if (ew < 70) {
      check(ew, 3 + next() % 5);
      check(ew, 1 + next() % (2000 / ew));
    }
  }
  for (int i = 0; i < 3000; i++) check(1 + next() % 12, 1 + next() % 40);
  out("ok\n");
}
