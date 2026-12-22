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
//
// The second half has the point functions of Go's assembly path, for the
// nistec overlay (lib/src/crypto/internal/fips140/nistec).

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

INLINE void fe_mul(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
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

INLINE void fe_sqr(uint64_t out1[4], const uint64_t arg1[4]) {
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

INLINE void fe_add(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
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

INLINE void fe_sub(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) {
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


// The field functions are always inlined into the point functions below, so
// those have no calls: ctbranch.sh fails on any call.
RT_API void rt_p256_mul(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) { fe_mul(out1, arg1, arg2); }
RT_API void rt_p256_sqr(uint64_t out1[4], const uint64_t arg1[4]) { fe_sqr(out1, arg1); }
RT_API void rt_p256_add(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) { fe_add(out1, arg1, arg2); }
RT_API void rt_p256_sub(uint64_t out1[4], const uint64_t arg1[4], const uint64_t arg2[4]) { fe_sub(out1, arg1, arg2); }

// The functions below are the leaf functions of Go's assembly P-256 path
// (crypto/internal/fips140/nistec/p256_asm.go), which the marmot overlay of
// nistec runs on linux/amd64, linux/arm64 and darwin/arm64. Each one has the
// contract of its p256_asm_*.s counterpart. The formulas are the ones the
// assembly uses (s390x states them in its comments): Jacobian coordinates,
// x = X/Z^2 and y = Y/Z^3, with Z = 0 for the point at infinity. Every
// element is fully reduced, so the result is the same as the assembly's
// whatever the order of the steps. A result may share memory with an input.

// All ones if x == 0, else 0. The barrier keeps the mask a mask.
INLINE uint64_t p256_zmask(uint64_t x) {
  uint64_t m = ((x | (0 - x)) >> 63) - 1;
  __asm__("" : "+r"(m));
  return m;
}

INLINE void fe_copy(uint64_t r[4], const uint64_t a[4]) {
  r[0] = a[0];
  r[1] = a[1];
  r[2] = a[2];
  r[3] = a[3];
}

// r = m ? a : r, for a mask m.
INLINE void fe_cmov(uint64_t r[4], const uint64_t a[4], uint64_t m) {
  r[0] = (a[0] & m) | (r[0] & ~m);
  r[1] = (a[1] & m) | (r[1] & ~m);
  r[2] = (a[2] & m) | (r[2] & ~m);
  r[3] = (a[3] & m) | (r[3] & ~m);
}

INLINE uint64_t fe_iszero(const uint64_t a[4]) { return p256_zmask(a[0] | a[1] | a[2] | a[3]); }

// r = a/2 mod p: add p when a is odd, then shift the 257-bit sum right.
INLINE void fe_half(uint64_t r[4], const uint64_t a[4]) {
  uint64_t m = 0 - (a[0] & 1);
  __asm__("" : "+r"(m));
  uint64_t s0, s1, s2, s3, c;
  p256_adc(&s0, &c, a[0], P256_P0 & m, 0);
  p256_adc(&s1, &c, a[1], P256_P1 & m, c);
  p256_adc(&s2, &c, a[2], 0, c);
  p256_adc(&s3, &c, a[3], P256_P3 & m, c);
  r[0] = (s0 >> 1) | (s1 << 63);
  r[1] = (s1 >> 1) | (s2 << 63);
  r[2] = (s2 >> 1) | (s3 << 63);
  r[3] = (s3 >> 1) | (c << 63);
}

static const uint64_t p256_one[4] = {0x0000000000000001ull, 0xffffffff00000000ull, 0xffffffffffffffffull,
                                     0x00000000fffffffeull};

// p256FromMont: res = in * R^-1 (out of the Montgomery domain).
RT_API void rt_p256_from_mont(uint64_t res[4], const uint64_t in[4]) {
  static const uint64_t one[4] = {1, 0, 0, 0};
  fe_mul(res, in, one);
}

// p256NegCond: if cond != 0, val = -val mod p.
RT_API void rt_p256_neg_cond(uint64_t val[4], int64_t cond) {
  static const uint64_t zero[4] = {0, 0, 0, 0};
  uint64_t n[4];
  fe_sub(n, zero, val);
  fe_cmov(val, n, ~p256_zmask((uint64_t)cond));
}

// p256MovCond: res = cond == 0 ? b : a. A point is 12 limbs: x, y, z.
RT_API void rt_p256_mov_cond(uint64_t res[12], const uint64_t a[12], const uint64_t b[12], int64_t cond) {
  uint64_t m = ~p256_zmask((uint64_t)cond);
  uint64_t t[12];
  _Pragma("clang loop unroll(full)") for (int i = 0; i < 12; i++) t[i] = (a[i] & m) | (b[i] & ~m);
  _Pragma("clang loop unroll(full)") for (int i = 0; i < 12; i++) res[i] = t[i];
}

// p256Select: res = idx == 0 ? all zero : table[idx-1], for 16 points. It
// reads every entry, whatever idx is.
RT_API void rt_p256_select(uint64_t res[12], const uint64_t table[16][12], int64_t idx) {
  uint64_t t[12] = {0};
#pragma clang loop unroll(full)
  for (int i = 0; i < 16; i++) {
    uint64_t m = p256_zmask((uint64_t)(i + 1) ^ (uint64_t)idx);
#pragma clang loop unroll(full)
    for (int j = 0; j < 12; j++) t[j] |= table[i][j] & m;
  }
  _Pragma("clang loop unroll(full)") for (int j = 0; j < 12; j++) res[j] = t[j];
}

// p256SelectAffine: the same for 32 affine points of 8 limbs: x, y.
RT_API void rt_p256_select_affine(uint64_t res[8], const uint64_t table[32][8], int64_t idx) {
  uint64_t t[8] = {0};
#pragma clang loop unroll(full)
  for (int i = 0; i < 32; i++) {
    uint64_t m = p256_zmask((uint64_t)(i + 1) ^ (uint64_t)idx);
#pragma clang loop unroll(full)
    for (int j = 0; j < 8; j++) t[j] |= table[i][j] & m;
  }
  _Pragma("clang loop unroll(full)") for (int j = 0; j < 8; j++) res[j] = t[j];
}

// p256PointDoubleAsm: res = in + in (dbl-2007-bl with a = -3). Z = 0 in gives
// Z = 0 out.
RT_API void rt_p256_point_double(uint64_t res[12], const uint64_t in[12]) {
  uint64_t x1[4], y1[4], z1[4], t1[4], t2[4], t3[4], x3[4], y3[4], z3[4];
  fe_copy(x1, in);
  fe_copy(y1, in + 4);
  fe_copy(z1, in + 8);
  fe_sqr(t1, z1);      // T1 = Z1^2
  fe_sub(t2, x1, t1);  // T2 = X1 - T1
  fe_add(t1, x1, t1);  // T1 = X1 + T1
  fe_mul(t2, t2, t1);  // T2 = T2 * T1
  fe_add(t3, t2, t2);
  fe_add(t2, t3, t2);  // T2 = 3 * T2
  fe_add(y3, y1, y1);  // Y3 = 2 * Y1
  fe_mul(z3, y3, z1);  // Z3 = Y3 * Z1
  fe_sqr(y3, y3);      // Y3 = Y3^2
  fe_mul(t3, y3, x1);  // T3 = Y3 * X1
  fe_sqr(y3, y3);      // Y3 = Y3^2
  fe_half(y3, y3);     // Y3 = Y3 / 2
  fe_sqr(x3, t2);      // X3 = T2^2
  fe_add(t1, t3, t3);  // T1 = 2 * T3
  fe_sub(x3, x3, t1);  // X3 = X3 - T1
  fe_sub(t1, t3, x3);  // T1 = T3 - X3
  fe_mul(t1, t1, t2);  // T1 = T1 * T2
  fe_sub(y3, t1, y3);  // Y3 = T1 - Y3
  fe_copy(res, x3);
  fe_copy(res + 4, y3);
  fe_copy(res + 8, z3);
}

// p256PointAddAsm: res = in1 + in2 (add-1998-cmo-2). It returns 1 when the
// two points are equal (H = 0 and R = 0), else 0. The result is not valid
// when the points are equal or either one is the point at infinity: the Go
// caller selects the right value with p256MovCond.
RT_API int64_t rt_p256_point_add(uint64_t res[12], const uint64_t in1[12], const uint64_t in2[12]) {
  uint64_t x1[4], y1[4], z1[4], x2[4], y2[4], z2[4];
  uint64_t t1[4], t2[4], r[4], h[4], s1[4], u1[4], x3[4], y3[4], z3[4];
  fe_copy(x1, in1);
  fe_copy(y1, in1 + 4);
  fe_copy(z1, in1 + 8);
  fe_copy(x2, in2);
  fe_copy(y2, in2 + 4);
  fe_copy(z2, in2 + 8);
  fe_sqr(t1, z1);      // T1 = Z1^2
  fe_mul(r, z1, t1);   // R = Z1 * T1
  fe_mul(h, x2, t1);   // H = X2 * T1
  fe_sqr(t2, z2);      // T2 = Z2^2
  fe_mul(s1, z2, t2);  // S1 = Z2 * T2
  fe_mul(u1, x1, t2);  // U1 = X1 * T2
  fe_sub(h, h, u1);    // H = H - U1
  fe_mul(z3, z1, z2);  // Z3 = Z1 * Z2
  fe_mul(z3, z3, h);   // Z3 = Z3 * H
  fe_mul(s1, y1, s1);  // S1 = Y1 * S1
  fe_mul(r, y2, r);    // R = Y2 * R
  fe_sub(r, r, s1);    // R = R - S1
  uint64_t eq = fe_iszero(h) & fe_iszero(r);
  fe_sqr(t1, h);       // T1 = H^2
  fe_mul(t2, h, t1);   // T2 = H * T1
  fe_mul(u1, u1, t1);  // U1 = U1 * T1
  fe_sqr(x3, r);       // X3 = R^2
  fe_sub(x3, x3, t2);  // X3 = X3 - T2
  fe_add(t1, u1, u1);  // T1 = 2 * U1
  fe_sub(x3, x3, t1);  // X3 = X3 - T1
  fe_sub(y3, u1, x3);  // Y3 = U1 - X3
  fe_mul(y3, r, y3);   // Y3 = R * Y3
  fe_mul(t2, s1, t2);  // T2 = S1 * T2
  fe_sub(y3, y3, t2);  // Y3 = Y3 - T2
  fe_copy(res, x3);
  fe_copy(res + 4, y3);
  fe_copy(res + 8, z3);
  return (int64_t)(eq & 1);
}

// p256PointAddAffineAsm: res = in1 + in2, or in1 - in2 if sign != 0, with in2
// affine (Z = 1, madd-2004-hmv). If sel == 0, res = in1. If zero == 0, res =
// in2 (negated if sign != 0) with Z = 1. zero wins over sel.
RT_API void rt_p256_point_add_affine(uint64_t res[12], const uint64_t in1[12], const uint64_t in2[8], int64_t sign,
                                     int64_t sel, int64_t zero) {
  static const uint64_t zero4[4] = {0, 0, 0, 0};
  uint64_t x1[4], y1[4], z1[4], x2[4], y2[4], ny2[4];
  uint64_t t1[4], t2[4], t3[4], t4[4], x3[4], y3[4], z3[4];
  fe_copy(x1, in1);
  fe_copy(y1, in1 + 4);
  fe_copy(z1, in1 + 8);
  fe_copy(x2, in2);
  fe_copy(y2, in2 + 4);
  fe_sub(ny2, zero4, y2);
  fe_cmov(y2, ny2, ~p256_zmask((uint64_t)sign));
  fe_sqr(t1, z1);      // T1 = Z1^2
  fe_mul(t2, t1, z1);  // T2 = T1 * Z1
  fe_mul(t1, t1, x2);  // T1 = T1 * X2
  fe_mul(t2, t2, y2);  // T2 = T2 * Y2
  fe_sub(t2, t2, y1);  // T2 = T2 - Y1
  fe_sub(t1, t1, x1);  // T1 = T1 - X1
  fe_mul(z3, z1, t1);  // Z3 = Z1 * T1
  fe_sqr(t3, t1);      // T3 = T1^2
  fe_mul(t4, t3, t1);  // T4 = T3 * T1
  fe_mul(t3, t3, x1);  // T3 = T3 * X1
  fe_add(t1, t3, t3);  // T1 = T3 + T3
  fe_sqr(x3, t2);      // X3 = T2^2
  fe_sub(x3, x3, t1);  // X3 = X3 - T1
  fe_sub(x3, x3, t4);  // X3 = X3 - T4
  fe_sub(t3, t3, x3);  // T3 = T3 - X3
  fe_mul(t3, t3, t2);  // T3 = T3 * T2
  fe_mul(t4, t4, y1);  // T4 = T4 * Y1
  fe_sub(y3, t3, t4);  // Y3 = T3 - T4
  uint64_t keep = p256_zmask((uint64_t)sel);  // sel == 0: res = in1
  fe_cmov(x3, x1, keep);
  fe_cmov(y3, y1, keep);
  fe_cmov(z3, z1, keep);
  uint64_t first = p256_zmask((uint64_t)zero);  // zero == 0: res = in2
  fe_cmov(x3, x2, first);
  fe_cmov(y3, y2, first);
  fe_cmov(z3, p256_one, first);
  fe_copy(res, x3);
  fe_copy(res + 4, y3);
  fe_copy(res + 8, z3);
}

#endif
