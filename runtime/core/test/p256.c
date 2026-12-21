// P-256 field functions (p256.c) against a plain reference: word-by-word
// Montgomery reduction and limb loops for add and subtract.
// expect-stdout: ok
#include <string.h>
#include "rtest.h"

#if defined(__x86_64__) || defined(__aarch64__)
static const uint64_t P[4] = {0xffffffffffffffffull, 0x00000000ffffffffull, 0, 0xffffffff00000001ull};

// r >= P
static int geq_p(const uint64_t r[5]) {
  if (r[4]) return 1;
  for (int i = 3; i >= 0; i--) {
    if (r[i] > P[i]) return 1;
    if (r[i] < P[i]) return 0;
  }
  return 1;
}

static void sub_p(uint64_t r[5]) {
  unsigned __int128 b = 0;
  for (int i = 0; i < 4; i++) {
    unsigned __int128 d = (unsigned __int128)r[i] - P[i] - (uint64_t)b;
    r[i] = (uint64_t)d;
    b = (d >> 64) ? 1 : 0;
  }
  r[4] -= (uint64_t)b;
}

// a*b*2^-256 mod p. -p^-1 mod 2^64 is 1 for this p.
static void ref_mul(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t t[9] = {0};
  for (int i = 0; i < 4; i++) {
    unsigned __int128 c = 0;
    for (int j = 0; j < 4; j++) {
      c += (unsigned __int128)a[i] * b[j] + t[i + j];
      t[i + j] = (uint64_t)c;
      c >>= 64;
    }
    for (int k = i + 4; c; k++) {
      c += t[k];
      t[k] = (uint64_t)c;
      c >>= 64;
    }
  }
  for (int i = 0; i < 4; i++) {
    uint64_t m = t[i];
    unsigned __int128 c = 0;
    for (int j = 0; j < 4; j++) {
      c += (unsigned __int128)m * P[j] + t[i + j];
      t[i + j] = (uint64_t)c;
      c >>= 64;
    }
    for (int k = i + 4; c && k < 9; k++) {
      c += t[k];
      t[k] = (uint64_t)c;
      c >>= 64;
    }
  }
  uint64_t r[5] = {t[4], t[5], t[6], t[7], t[8]};
  while (geq_p(r)) sub_p(r);
  memcpy(out, r, 32);
}

static void ref_add(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t r[5];
  unsigned __int128 c = 0;
  for (int i = 0; i < 4; i++) {
    c += (unsigned __int128)a[i] + b[i];
    r[i] = (uint64_t)c;
    c >>= 64;
  }
  r[4] = (uint64_t)c;
  if (geq_p(r)) sub_p(r);
  memcpy(out, r, 32);
}

static void ref_sub(uint64_t out[4], const uint64_t a[4], const uint64_t b[4]) {
  uint64_t nb[4], z[4] = {0};
  // -b mod p = p - b for b != 0
  int bz = (b[0] | b[1] | b[2] | b[3]) == 0;
  unsigned __int128 br = 0;
  for (int i = 0; i < 4; i++) {
    unsigned __int128 d = (unsigned __int128)P[i] - b[i] - (uint64_t)br;
    nb[i] = (uint64_t)d;
    br = (d >> 64) ? 1 : 0;
  }
  ref_add(out, a, bz ? z : nb);
}

static uint64_t rs = 0x9E3779B97F4A7C15ull;
static uint64_t rnd(void) {
  rs ^= rs << 13;
  rs ^= rs >> 7;
  rs ^= rs << 17;
  return rs;
}

// A random element below p, or an edge value.
static void elem(uint64_t e[4], int k) {
  static const uint64_t edges[][4] = {
      {0, 0, 0, 0}, {1, 0, 0, 0},
      {0xfffffffffffffffeull, 0x00000000ffffffffull, 0, 0xffffffff00000001ull},  // p-1
      {0xffffffffffffffffull, 0x00000000fffffffeull, 0, 0xffffffff00000001ull},
      {0, 0, 0, 0x8000000000000000ull}, {0xffffffffffffffffull, 0xffffffffffffffffull, 0xffffffffffffffffull, 0xffffffff00000000ull},
  };
  if (k < 6) {
    memcpy(e, edges[k], 32);
    return;
  }
  do {
    for (int i = 0; i < 4; i++) e[i] = rnd();
    uint64_t r[5] = {e[0], e[1], e[2], e[3], 0};
    if (!geq_p(r)) return;
  } while (1);
}
#endif

void marmot_main(void) {
#if defined(__x86_64__) || defined(__aarch64__)
  for (int it = 0; it < 200000; it++) {
    uint64_t a[4], b[4], x[4], y[4];
    elem(a, it < 36 ? it / 6 : 6);
    elem(b, it < 36 ? it % 6 : 6);
    rt_p256_mul(x, a, b);
    ref_mul(y, a, b);
    CHECK(memcmp(x, y, 32) == 0);
    rt_p256_sqr(x, a);
    ref_mul(y, a, a);
    CHECK(memcmp(x, y, 32) == 0);
    rt_p256_add(x, a, b);
    ref_add(y, a, b);
    CHECK(memcmp(x, y, 32) == 0);
    rt_p256_sub(x, a, b);
    ref_sub(y, a, b);
    CHECK(memcmp(x, y, 32) == 0);
    // In place, as the Go methods call them (e.Mul(e, t)).
    memcpy(x, a, 32);
    rt_p256_mul(x, x, b);
    ref_mul(y, a, b);
    CHECK(memcmp(x, y, 32) == 0);
  }
#endif
  out("ok\n");
}
