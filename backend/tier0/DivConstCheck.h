// Independent check of the magic numbers for division by a constant: the exact conditions under
// which verify/lean/DivConst.lean proves that the sequences of DivConst.h (the steps MirX64 emits)
// give the quotient for every dividend. The conditions are recomputed here in exact 256-bit
// integers from the divisor and the magic number alone; nothing is shared with magicU and
// magicS, so a wrong magic number from them is caught here.
//
// Unsigned (UOk in DivConst.lean), M = m or 2^64 + m (add), P = 2^(64+s):
//   M*d >= P, nc*(M*d - P) < P with nc = 2^64 - 1 - 2^64 mod d, and add implies s >= 1.
// Signed (SOk), Mn = m read as unsigned (m < 0 is the add case), P = 2^(64+s), 2 <= d < 2^63:
//   0 < Mn, Mn*d > P, nc63*(Mn*d - P) < P with nc63 = 2^63 - 1 - 2^63 mod d,
//   and 2^63*(Mn*d - P) <= (d - 2^63 mod d)*P (the dividend -2^63).
// Powers of two and unsigned divisors of 2^63 and more need no condition (udiv_pow2, udiv_big,
// sdiv_pow2 for 2^1 to 2^62).
#pragma once
#include <cstdint>

namespace marmot {
namespace tier0 {
namespace divcheck {

// u256: four 64-bit words, least significant first. Only what the conditions need.
struct U256 {
  uint64_t w[4] = {0, 0, 0, 0};
};

inline U256 u256(uint64_t lo, uint64_t hi = 0) {
  U256 r;
  r.w[0] = lo;
  r.w[1] = hi;
  return r;
}

inline U256 pow2(unsigned k) { // k < 256
  U256 r;
  r.w[k / 64] = 1ull << (k % 64);
  return r;
}

inline int cmp(const U256 &a, const U256 &b) {
  for (int i = 3; i >= 0; i--)
    if (a.w[i] != b.w[i]) return a.w[i] < b.w[i] ? -1 : 1;
  return 0;
}

// a - b, for a >= b
inline U256 sub(const U256 &a, const U256 &b) {
  U256 r;
  uint64_t borrow = 0;
  for (int i = 0; i < 4; i++) {
    unsigned __int128 t = (unsigned __int128)a.w[i] - b.w[i] - borrow;
    r.w[i] = uint64_t(t);
    borrow = (t >> 64) ? 1 : 0;
  }
  return r;
}

// a * b; overflow sets *ovf (the conditions never need more than 256 bits)
inline U256 mul(const U256 &a, const U256 &b, bool *ovf) {
  uint64_t r[8] = {0, 0, 0, 0, 0, 0, 0, 0};
  for (int i = 0; i < 4; i++) {
    unsigned __int128 carry = 0;
    for (int j = 0; j < 4; j++) {
      unsigned __int128 t = (unsigned __int128)a.w[i] * b.w[j] + r[i + j] + carry;
      r[i + j] = uint64_t(t);
      carry = t >> 64;
    }
    for (int k = i + 4; carry && k < 8; k++) {
      unsigned __int128 t = (unsigned __int128)r[k] + carry;
      r[k] = uint64_t(t);
      carry = t >> 64;
    }
  }
  if (r[4] | r[5] | r[6] | r[7]) *ovf = true;
  U256 o;
  for (int i = 0; i < 4; i++) o.w[i] = r[i];
  return o;
}

// UOk: the unsigned sequence with multiplier m, shift s and the add fixup is exact for d.
inline bool okU(uint64_t d, uint64_t m, unsigned s, bool add) {
  if (d < 2 || s > 64 || (add && s < 1)) return false;
  bool ovf = false;
  U256 M = add ? u256(m, 1) : u256(m);
  U256 P = pow2(64 + s);
  U256 MD = mul(M, u256(d), &ovf);
  if (cmp(MD, P) < 0) return false;
  U256 e = sub(MD, P);
  uint64_t t = (0 - d) % d; // 2^64 mod d
  uint64_t nc = ~0ull - t;  // 2^64 - 1 - 2^64 mod d
  U256 lhs = mul(u256(nc), e, &ovf);
  return !ovf && cmp(lhs, P) < 0;
}

// SOk: the signed sequence with the int64 multiplier m and shift s is exact for d.
inline bool okS(int64_t d, int64_t m, unsigned s) {
  const uint64_t two63 = 1ull << 63;
  if (d < 2 || s > 63) return false;
  uint64_t ud = uint64_t(d), Mn = uint64_t(m);
  if (Mn == 0) return false;
  bool ovf = false;
  U256 P = pow2(64 + s);
  U256 MD = mul(u256(Mn), u256(ud), &ovf);
  if (cmp(MD, P) <= 0) return false;
  U256 e = sub(MD, P);
  uint64_t t = two63 % ud;
  uint64_t nc = two63 - 1 - t;
  if (cmp(mul(u256(nc), e, &ovf), P) >= 0) return false;
  U256 lhs = mul(u256(two63), e, &ovf);
  U256 rhs = mul(u256(ud - t), P, &ovf);
  return !ovf && cmp(lhs, rhs) <= 0;
}

} // namespace divcheck
} // namespace tier0
} // namespace marmot
