// fma.c: rt_fma, x*y+z with one rounding, for x86-64 code without the FMA
// instruction (before x86-64 v3) and for wasm, which has none. The compiler calls it for math.FMA in
// baseline and v2 functions (backend CpuOps.cpp FmaCallPass, tier 0
// MirX64.cpp and EmitX64.cpp); v3 copies use VFMADD. LLVM would call the C
// library's fma, and builds do not link libm. A port of Go's math.FMA
// (math/fma.go), which gc calls behind the same CPU check.

#include "internal.h"

#if RT_ARCH_AMD64 || RT_ARCH_WASM32

static const uint64_t uvinf = 0x7FF0000000000000ull;
static const uint64_t frac_mask = (1ull << 52) - 1;
static const int32_t bias = 1023;

static inline uint64_t f2b(double x) {
  uint64_t b;
  __builtin_memcpy(&b, &x, sizeof b);
  return b;
}

static inline double b2f(uint64_t b) {
  double x;
  __builtin_memcpy(&x, &b, sizeof x);
  return x;
}

// Go's shifts: a count of 64 or more gives 0.
static inline uint64_t sl(uint64_t x, unsigned n) { return n < 64 ? x << n : 0; }
static inline uint64_t sr(uint64_t x, unsigned n) { return n < 64 ? x >> n : 0; }
static inline uint64_t nonzero(uint64_t x) { return x != 0; }
static inline uint64_t zero(uint64_t x) { return x == 0; }
static inline int32_t lz64(uint64_t x) { return x ? __builtin_clzll(x) : 64; }

static inline void shl(uint64_t *u1, uint64_t *u2, unsigned n) {
  uint64_t a = *u1, b = *u2;
  *u1 = sl(a, n) | sr(b, 64 - n) | sl(b, n - 64);
  *u2 = sl(b, n);
}

static inline void shr(uint64_t *u1, uint64_t *u2, unsigned n) {
  uint64_t a = *u1, b = *u2;
  *u2 = sr(b, n) | sl(a, 64 - n) | sr(a, n - 64);
  *u1 = sr(a, n);
}

// shrcompress shifts u1:u2 right by n and ORs the bits shifted out into
// bit 0.
static inline void shrcompress(uint64_t *u1, uint64_t *u2, unsigned n) {
  uint64_t a = *u1, b = *u2;
  if (n == 0) return;
  if (n == 64) {
    *u1 = 0;
    *u2 = a | nonzero(b);
    return;
  }
  if (n >= 128) {
    *u1 = 0;
    *u2 = nonzero(a | b);
    return;
  }
  shr(u1, u2, n);
  if (n < 64)
    *u2 |= nonzero(b & (sl(1, n) - 1));
  else
    *u2 |= nonzero((a & (sl(1, n - 64) - 1)) | b);
}

static inline int32_t lz(uint64_t u1, uint64_t u2) {
  int32_t l = lz64(u1);
  if (l == 64) l += lz64(u2);
  return l;
}

// split: sign, biased exponent and mantissa with the implicit bit;
// subnormals are normalized. b is not zero.
static inline void split(uint64_t b, uint32_t *sign, int32_t *exp, uint64_t *mant) {
  *sign = (uint32_t)(b >> 63);
  *exp = (int32_t)(b >> 52) & 0x7FF;
  *mant = b & frac_mask;
  if (*exp == 0) {
    unsigned shift = (unsigned)(lz64(*mant) - 11);
    *mant <<= shift;
    *exp = 1 - (int32_t)shift;
  } else {
    *mant |= 1ull << 52;
  }
}

// mul64: the 128-bit product of x and y (Go's bits.Mul64).
static inline void mul64(uint64_t x, uint64_t y, uint64_t *hi, uint64_t *lo) {
  const uint64_t m32 = 0xFFFFFFFFull;
  uint64_t x0 = x & m32, x1 = x >> 32, y0 = y & m32, y1 = y >> 32;
  uint64_t w0 = x0 * y0;
  uint64_t t = x1 * y0 + (w0 >> 32);
  uint64_t w1 = t & m32, w2 = t >> 32;
  w1 += x0 * y1;
  *hi = x1 * y1 + w2 + (w1 >> 32);
  *lo = x * y;
}

RT_API double rt_fma(double x, double y, double z) {
  uint64_t bx = f2b(x), by = f2b(y), bz = f2b(z);
  // A NaN operand: the first of x, y and z, made quiet, as gc gives it on
  // v1 (software) and v3 (VFMADD231SD). x*y+z alone would give the default
  // NaN for 0*Inf+NaN, and which NaN an add or a multiply returns depends
  // on the order of its operands.
  if (x != x) return x + x;
  if (y != y) return y + y;
  if (z != z) return z + z;
  // Inf or zero: at most one rounding.
  if (x == 0.0 || y == 0.0 || (bx & uvinf) == uvinf || (by & uvinf) == uvinf) return x * y + z;
  // z == 0: x*y, which keeps the sign of an underflowing negative product.
  if (z == 0.0) return x * y;
  // Finite x and y, infinite z.
  if ((bz & uvinf) == uvinf) return z;

  uint32_t xs, ys, zs;
  int32_t xe, ye, ze;
  uint64_t xm, ym, zm;
  split(bx, &xs, &xe, &xm);
  split(by, &ys, &ye, &ym);
  split(bz, &zs, &ze, &zm);

  int32_t pe = xe + ye - bias + 1;
  uint64_t pm1, pm2;
  mul64(xm << 10, ym << 11, &pm1, &pm2);
  uint64_t zm1 = zm << 10, zm2 = 0;
  uint32_t ps = xs ^ ys;

  // Normalize to bit 62.
  unsigned is62zero = (unsigned)((~pm1 >> 62) & 1);
  shl(&pm1, &pm2, is62zero);
  pe -= (int32_t)is62zero;

  // Swap so that |p| >= |z|.
  if (pe < ze || (pe == ze && pm1 < zm1)) {
    uint32_t ts = ps; ps = zs; zs = ts;
    int32_t te = pe; pe = ze; ze = te;
    uint64_t t1 = pm1; pm1 = zm1; zm1 = t1;
    uint64_t t2 = pm2; pm2 = zm2; zm2 = t2;
  }
  // p == -z: +0, since neither operand is zero.
  if (ps != zs && pe == ze && pm1 == zm1 && pm2 == zm2) return 0;

  shrcompress(&zm1, &zm2, (unsigned)(pe - ze));

  uint64_t m;
  if (ps == zs) {
    uint64_t s2 = pm2 + zm2;
    uint64_t c = s2 < pm2;
    pm1 = pm1 + zm1 + c;
    pm2 = s2;
    pe -= (int32_t)(~pm1 >> 63);
    shrcompress(&pm1, &pm2, (unsigned)(64 + (pm1 >> 63)));
    m = pm2;
  } else {
    uint64_t d2 = pm2 - zm2;
    uint64_t b = pm2 < zm2;
    pm1 = pm1 - zm1 - b;
    pm2 = d2;
    int32_t nz = lz(pm1, pm2);
    pe -= nz;
    shl(&pm1, &pm2, (unsigned)(nz - 1));
    m = pm1 | nonzero(pm2);
  }

  // Round, ties to even.
  if (pe > 1022 + bias || (pe == 1022 + bias && ((m + (1ull << 9)) >> 63) == 1))
    return b2f(((uint64_t)ps << 63) | uvinf);
  if (pe < 0) {
    unsigned n = (unsigned)(-pe);
    m = sr(m, n) | nonzero(m & (sl(1, n) - 1));
    pe = 0;
  }
  m = ((m + (1ull << 9)) >> 10) & ~zero((m & ((1ull << 10) - 1)) ^ (1ull << 9));
  pe &= -(int32_t)nonzero(m);
  return b2f(((uint64_t)ps << 63) + ((uint64_t)pe << 52) + m);
}

#endif
