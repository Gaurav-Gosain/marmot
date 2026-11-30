// Division by a constant: the magic numbers and an exact model of the
// sequences MirX64 emits (MARMOT_TIER0_DIVCONST=1), which divconst_test.cpp
// checks against the hardware divide. Operands are 64-bit: the emitter
// widens narrower ones first (sign or zero extension).
//
// Magic numbers: Granlund and Montgomery, "Division by invariant integers
// using multiplication" (PLDI 1994), as in Hacker's Delight 10-1 (signed)
// and 10-10 (unsigned).
#pragma once
#include <cstdint>

namespace marmot {
namespace tier0 {
namespace divconst {

inline bool pow2(uint64_t d) { return d && !(d & (d - 1)); }
inline unsigned log2u(uint64_t d) { return 63 - __builtin_clzll(d); }

struct MagicS {
  int64_t m;  // multiplier
  unsigned s; // shift after the high product
  bool add;   // m < 0: add the dividend to the high product
};

// Signed magic for 2 <= d < 2^63 (Hacker's Delight figure 10-1).
inline MagicS magicS(int64_t d) {
  const uint64_t two63 = 1ull << 63;
  uint64_t ad = uint64_t(d);
  uint64_t t = two63;
  uint64_t anc = t - 1 - t % ad;
  unsigned p = 63;
  uint64_t q1 = two63 / anc, r1 = two63 - q1 * anc;
  uint64_t q2 = two63 / ad, r2 = two63 - q2 * ad;
  uint64_t delta;
  do {
    p++;
    q1 *= 2;
    r1 *= 2;
    if (r1 >= anc) { q1++; r1 -= anc; }
    q2 *= 2;
    r2 *= 2;
    if (r2 >= ad) { q2++; r2 -= ad; }
    delta = ad - r2;
  } while (q1 < delta || (q1 == delta && r1 == 0));
  MagicS m;
  m.m = int64_t(q2 + 1);
  m.s = p - 64;
  m.add = m.m < 0;
  return m;
}

struct MagicU {
  uint64_t m;
  unsigned s;
  bool add; // the multiplier needs 65 bits: the add fixup
};

// Unsigned magic for 2 <= d < 2^63, not a power of two (Hacker's Delight
// figure 10-2, magicu2).
inline MagicU magicU(uint64_t d) {
  const uint64_t two63 = 1ull << 63;
  bool a = false;
  uint64_t nc = ~0ull - (0 - d) % d;
  unsigned p = 63;
  uint64_t q1 = two63 / nc, r1 = two63 - q1 * nc;
  uint64_t q2 = (two63 - 1) / d, r2 = (two63 - 1) - q2 * d;
  uint64_t delta;
  do {
    p++;
    if (r1 >= nc - r1) { q1 = 2 * q1 + 1; r1 = 2 * r1 - nc; }
    else { q1 = 2 * q1; r1 = 2 * r1; }
    if (r2 + 1 >= d - r2) {
      if (q2 >= two63 - 1) a = true;
      q2 = 2 * q2 + 1;
      r2 = 2 * r2 + 1 - d;
    } else {
      if (q2 >= two63) a = true;
      q2 = 2 * q2;
      r2 = 2 * r2 + 1;
    }
    delta = d - 1 - r2;
  } while (p < 128 && (q1 < delta || (q1 == delta && r1 == 0)));
  MagicU m;
  m.m = q2 + 1;
  m.s = p - 64;
  m.add = a;
  return m;
}

// Whether the emitter lowers a constant divisor: signed d > 1, any unsigned
// d > 1 (as 64-bit values after widening).
inline bool lowersS(int64_t d) { return d > 1; }
inline bool lowersU(uint64_t d) { return d > 1; }

// Models of the emitted sequences, step by step as the instructions do them.
inline uint64_t mulhu(uint64_t a, uint64_t b) { return uint64_t((unsigned __int128)a * b >> 64); }
inline int64_t mulhs(int64_t a, int64_t b) { return int64_t((__int128)a * b >> 64); }

inline uint64_t udiv(uint64_t x, uint64_t d) {
  if (pow2(d)) return x >> log2u(d);
  if (d >> 63) return x >= d ? 1 : 0; // cmp, setae
  MagicU m = magicU(d);
  uint64_t h = mulhu(x, m.m);
  if (!m.add) return h >> m.s;
  return (((x - h) >> 1) + h) >> (m.s - 1);
}

inline uint64_t urem(uint64_t x, uint64_t d) {
  if (pow2(d)) return x & (d - 1);
  return x - udiv(x, d) * d;
}

inline int64_t sdiv(int64_t x, int64_t d) {
  if (pow2(uint64_t(d))) {
    unsigned k = log2u(uint64_t(d));
    uint64_t t = uint64_t(x >> 63) >> (64 - k); // sar 63, shr 64-k
    return int64_t(uint64_t(x) + t) >> k;       // add, sar k
  }
  MagicS m = magicS(d);
  int64_t h = mulhs(x, m.m);
  if (m.add) h = int64_t(uint64_t(h) + uint64_t(x));
  return (h >> m.s) + int64_t(uint64_t(x) >> 63);
}

inline int64_t srem(int64_t x, int64_t d) {
  return int64_t(uint64_t(x) - uint64_t(sdiv(x, d)) * uint64_t(d));
}

} // namespace divconst
} // namespace tier0
} // namespace marmot
