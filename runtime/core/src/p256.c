// p256.c: P-256 field arithmetic for crypto/internal/fips140/nistec/fiat
// on x86-64 and arm64. Elements are four 64-bit limbs, little-endian, in the
// Montgomery domain (R = 2^256), as fiat's p256MontgomeryDomainFieldElement,
// and every result is fully reduced (below p).
//
// Mul and square use the form of p = 2^256 - 2^224 + 2^192 + 2^96 - 1. Its
// low limb is 2^64 - 1, so -p^-1 mod 2^64 is 1 and the Montgomery factor of
// each reduction round is the limb itself. The two low limbs of p make
// 2^96 - 1, so m*p costs one 64-bit multiply (by the top limb) and shifts.
// Add and sub are a line-by-line translation of fiat-crypto's
// p256_fiat64.go (Go's copy).
//
// Everything is straight-line code with no branch or memory access that
// depends on the values: verify/check/ctbranch.sh checks the compiled code.
// Other targets keep the Go code.

#include "internal.h"

#if defined(__x86_64__) || defined(__aarch64__)

#define P256_P0 0xffffffffffffffffull
#define P256_P1 0x00000000ffffffffull
#define P256_P3 0xffffffff00000001ull

#define P256_MUL(hi, lo, a, b)                              \
  do {                                                      \
    unsigned __int128 t_ = (unsigned __int128)(a) * (b);    \
    hi = (uint64_t)(t_ >> 64);                              \
    lo = (uint64_t)t_;                                      \
  } while (0)

INLINE void p256_adc(uint64_t *s, uint64_t *c, uint64_t a, uint64_t b, uint64_t ci) {
  unsigned long long co;
  *s = __builtin_addcll(a, b, ci, &co);
  *c = co;
}

INLINE void p256_sbb(uint64_t *s, uint64_t *c, uint64_t a, uint64_t b, uint64_t ci) {
  unsigned long long co;
  *s = __builtin_subcll(a, b, ci, &co);
  *c = co;
}

// if c == 0 then a else b. The empty asm hides that c is 0 or 1, so the
// compiler keeps the mask and does not make a branch of it.
INLINE uint64_t p256_cmovznz(uint64_t c, uint64_t a, uint64_t b) {
  uint64_t m = 0 - c;
  __asm__("" : "+r"(m));
  return (m & b) | (~m & a);
}

RT_API void rt_p256_mul(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
  uint64_t a0 = arg1[0], a1 = arg1[1], a2 = arg1[2], a3 = arg1[3];
  uint64_t b0 = arg2[0], b1 = arg2[1], b2 = arg2[2], b3 = arg2[3];
  uint64_t t0, t1, t2, t3, t4, t5, t6, t7, c;
  unsigned __int128 y;
  // Schoolbook product, one row per limb of arg1. a*b + t + c fits in 128 bits.
  y = (unsigned __int128)a0 * b0; t0 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a0 * b1 + c; t1 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a0 * b2 + c; t2 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a0 * b3 + c; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  t4 = c;
  y = (unsigned __int128)a1 * b0 + t1; t1 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a1 * b1 + t2 + c; t2 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a1 * b2 + t3 + c; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a1 * b3 + t4 + c; t4 = (uint64_t)y; c = (uint64_t)(y >> 64);
  t5 = c;
  y = (unsigned __int128)a2 * b0 + t2; t2 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a2 * b1 + t3 + c; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a2 * b2 + t4 + c; t4 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a2 * b3 + t5 + c; t5 = (uint64_t)y; c = (uint64_t)(y >> 64);
  t6 = c;
  y = (unsigned __int128)a3 * b0 + t3; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a3 * b1 + t4 + c; t4 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a3 * b2 + t5 + c; t5 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a3 * b3 + t6 + c; t6 = (uint64_t)y; c = (uint64_t)(y >> 64);
  t7 = c;
  uint64_t t8 = 0, m, h, l;
  unsigned __int128 x;
  // Round 0: add m*p at limb 0, m = t0. t0 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t0;
  x = (unsigned __int128)t1 + (m << 32); t1 = (uint64_t)x;
  x = (unsigned __int128)t2 + (m >> 32) + (uint64_t)(x >> 64); t2 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t3 + l + (uint64_t)(x >> 64); t3 = (uint64_t)x;
  x = (unsigned __int128)t4 + h + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 1: add m*p at limb 1, m = t1. t1 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t1;
  x = (unsigned __int128)t2 + (m << 32); t2 = (uint64_t)x;
  x = (unsigned __int128)t3 + (m >> 32) + (uint64_t)(x >> 64); t3 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t4 + l + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + h + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 2: add m*p at limb 2, m = t2. t2 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t2;
  x = (unsigned __int128)t3 + (m << 32); t3 = (uint64_t)x;
  x = (unsigned __int128)t4 + (m >> 32) + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t5 + l + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + h + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 3: add m*p at limb 3, m = t3. t3 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t3;
  x = (unsigned __int128)t4 + (m << 32); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + (m >> 32) + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t6 + l + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + h + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // The result t4..t8 is below 2p: subtract p once, keep the difference if it does not borrow.
  uint64_t s0, s1, s2, s3, b;
  p256_sbb(&s0, &b, t4, P256_P0, 0);
  p256_sbb(&s1, &b, t5, P256_P1, b);
  p256_sbb(&s2, &b, t6, 0, b);
  p256_sbb(&s3, &b, t7, P256_P3, b);
  p256_sbb(&t8, &b, t8, 0, b);
  out1[0] = p256_cmovznz(b, s0, t4);
  out1[1] = p256_cmovznz(b, s1, t5);
  out1[2] = p256_cmovznz(b, s2, t6);
  out1[3] = p256_cmovznz(b, s3, t7);
}

RT_API void rt_p256_sqr(uint64_t out1[4], const uint64_t arg1[4]) {
  uint64_t a0 = arg1[0], a1 = arg1[1], a2 = arg1[2], a3 = arg1[3];
  uint64_t t0, t1, t2, t3, t4, t5, t6, t7, c;
  unsigned __int128 y;
  // Cross products a_i*a_j (i < j) in t1..t6.
  y = (unsigned __int128)a0 * a1; t1 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a0 * a2 + c; t2 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a0 * a3 + c; t3 = (uint64_t)y; t4 = (uint64_t)(y >> 64);
  y = (unsigned __int128)a1 * a2 + t3; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)a1 * a3 + t4 + c; t4 = (uint64_t)y; t5 = (uint64_t)(y >> 64);
  y = (unsigned __int128)a2 * a3 + t5; t5 = (uint64_t)y; t6 = (uint64_t)(y >> 64);
  // Double them.
  t7 = t6 >> 63;
  t6 = (t6 << 1) | (t5 >> 63);
  t5 = (t5 << 1) | (t4 >> 63);
  t4 = (t4 << 1) | (t3 >> 63);
  t3 = (t3 << 1) | (t2 >> 63);
  t2 = (t2 << 1) | (t1 >> 63);
  t1 = t1 << 1;
  // Add the squares a_i^2 at limb 2i.
  uint64_t sh, sl;
  P256_MUL(sh, t0, a0, a0);
  y = (unsigned __int128)t1 + sh; t1 = (uint64_t)y; c = (uint64_t)(y >> 64);
  P256_MUL(sh, sl, a1, a1);
  y = (unsigned __int128)t2 + sl + c; t2 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)t3 + sh + c; t3 = (uint64_t)y; c = (uint64_t)(y >> 64);
  P256_MUL(sh, sl, a2, a2);
  y = (unsigned __int128)t4 + sl + c; t4 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)t5 + sh + c; t5 = (uint64_t)y; c = (uint64_t)(y >> 64);
  P256_MUL(sh, sl, a3, a3);
  y = (unsigned __int128)t6 + sl + c; t6 = (uint64_t)y; c = (uint64_t)(y >> 64);
  y = (unsigned __int128)t7 + sh + c; t7 = (uint64_t)y; c = (uint64_t)(y >> 64);
  uint64_t t8 = 0, m, h, l;
  unsigned __int128 x;
  // Round 0: add m*p at limb 0, m = t0. t0 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t0;
  x = (unsigned __int128)t1 + (m << 32); t1 = (uint64_t)x;
  x = (unsigned __int128)t2 + (m >> 32) + (uint64_t)(x >> 64); t2 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t3 + l + (uint64_t)(x >> 64); t3 = (uint64_t)x;
  x = (unsigned __int128)t4 + h + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 1: add m*p at limb 1, m = t1. t1 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t1;
  x = (unsigned __int128)t2 + (m << 32); t2 = (uint64_t)x;
  x = (unsigned __int128)t3 + (m >> 32) + (uint64_t)(x >> 64); t3 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t4 + l + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + h + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 2: add m*p at limb 2, m = t2. t2 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t2;
  x = (unsigned __int128)t3 + (m << 32); t3 = (uint64_t)x;
  x = (unsigned __int128)t4 + (m >> 32) + (uint64_t)(x >> 64); t4 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t5 + l + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  x = (unsigned __int128)t6 + h + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // Round 3: add m*p at limb 3, m = t3. t3 - m is 0, so m*(2^96 - 1) adds m << 96.
  m = t3;
  x = (unsigned __int128)t4 + (m << 32); t4 = (uint64_t)x;
  x = (unsigned __int128)t5 + (m >> 32) + (uint64_t)(x >> 64); t5 = (uint64_t)x;
  P256_MUL(h, l, m, P256_P3);
  x = (unsigned __int128)t6 + l + (uint64_t)(x >> 64); t6 = (uint64_t)x;
  x = (unsigned __int128)t7 + h + (uint64_t)(x >> 64); t7 = (uint64_t)x;
  t8 += (uint64_t)(x >> 64);
  // The result t4..t8 is below 2p: subtract p once, keep the difference if it does not borrow.
  uint64_t s0, s1, s2, s3, b;
  p256_sbb(&s0, &b, t4, P256_P0, 0);
  p256_sbb(&s1, &b, t5, P256_P1, b);
  p256_sbb(&s2, &b, t6, 0, b);
  p256_sbb(&s3, &b, t7, P256_P3, b);
  p256_sbb(&t8, &b, t8, 0, b);
  out1[0] = p256_cmovznz(b, s0, t4);
  out1[1] = p256_cmovznz(b, s1, t5);
  out1[2] = p256_cmovznz(b, s2, t6);
  out1[3] = p256_cmovznz(b, s3, t7);
}

RT_API void rt_p256_add(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
  uint64_t x1;
  uint64_t x2;
  p256_adc(&x1, &x2, arg1[0], arg2[0], 0);
  uint64_t x3;
  uint64_t x4;
  p256_adc(&x3, &x4, arg1[1], arg2[1], x2);
  uint64_t x5;
  uint64_t x6;
  p256_adc(&x5, &x6, arg1[2], arg2[2], x4);
  uint64_t x7;
  uint64_t x8;
  p256_adc(&x7, &x8, arg1[3], arg2[3], x6);
  uint64_t x9;
  uint64_t x10;
  p256_sbb(&x9, &x10, x1, 0xffffffffffffffff, 0);
  uint64_t x11;
  uint64_t x12;
  p256_sbb(&x11, &x12, x3, 0xffffffff, x10);
  uint64_t x13;
  uint64_t x14;
  p256_sbb(&x13, &x14, x5, 0, x12);
  uint64_t x15;
  uint64_t x16;
  p256_sbb(&x15, &x16, x7, 0xffffffff00000001, x14);
  uint64_t x18;
  { uint64_t d_; p256_sbb(&d_, &x18, x8, 0, x16); }
  uint64_t x19;
  x19 = p256_cmovznz(x18, x9, x1);
  uint64_t x20;
  x20 = p256_cmovznz(x18, x11, x3);
  uint64_t x21;
  x21 = p256_cmovznz(x18, x13, x5);
  uint64_t x22;
  x22 = p256_cmovznz(x18, x15, x7);
  out1[0] = x19;
  out1[1] = x20;
  out1[2] = x21;
  out1[3] = x22;
}

RT_API void rt_p256_sub(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
  uint64_t x1;
  uint64_t x2;
  p256_sbb(&x1, &x2, arg1[0], arg2[0], 0);
  uint64_t x3;
  uint64_t x4;
  p256_sbb(&x3, &x4, arg1[1], arg2[1], x2);
  uint64_t x5;
  uint64_t x6;
  p256_sbb(&x5, &x6, arg1[2], arg2[2], x4);
  uint64_t x7;
  uint64_t x8;
  p256_sbb(&x7, &x8, arg1[3], arg2[3], x6);
  uint64_t x9;
  x9 = p256_cmovznz(x8, 0, 0xffffffffffffffff);
  uint64_t x10;
  uint64_t x11;
  p256_adc(&x10, &x11, x1, x9, 0);
  uint64_t x12;
  uint64_t x13;
  p256_adc(&x12, &x13, x3, (x9 & 0xffffffff), x11);
  uint64_t x14;
  uint64_t x15;
  p256_adc(&x14, &x15, x5, 0, x13);
  uint64_t x16;
  { uint64_t d_; p256_adc(&x16, &d_, x7, (x9 & 0xffffffff00000001), x15); }
  out1[0] = x10;
  out1[1] = x12;
  out1[2] = x14;
  out1[3] = x16;
}

#endif
