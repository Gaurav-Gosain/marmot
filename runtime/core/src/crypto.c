// crypto.c: SHA-1, SHA-256 and SHA-512 block functions for crypto/sha1,
// crypto/sha256 and crypto/sha512. ARMv8 instructions on arm64; SHA-NI or
// AVX2 on x86-64 when the CPU has them; portable C otherwise. The interface matches the Go
// block functions: state h, then n bytes (a multiple of the block size;
// any remainder is ignored), processed in order.

#include "internal.h"

#if defined(__aarch64__)
#include <arm_neon.h>
#elif defined(__x86_64__)
#include <cpuid.h>
#include <immintrin.h>
#endif

static const uint32_t K256[64] = {
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
};

static const uint64_t K512[80] = {
    0x428a2f98d728ae22ull, 0x7137449123ef65cdull, 0xb5c0fbcfec4d3b2full, 0xe9b5dba58189dbbcull,
    0x3956c25bf348b538ull, 0x59f111f1b605d019ull, 0x923f82a4af194f9bull, 0xab1c5ed5da6d8118ull,
    0xd807aa98a3030242ull, 0x12835b0145706fbeull, 0x243185be4ee4b28cull, 0x550c7dc3d5ffb4e2ull,
    0x72be5d74f27b896full, 0x80deb1fe3b1696b1ull, 0x9bdc06a725c71235ull, 0xc19bf174cf692694ull,
    0xe49b69c19ef14ad2ull, 0xefbe4786384f25e3ull, 0x0fc19dc68b8cd5b5ull, 0x240ca1cc77ac9c65ull,
    0x2de92c6f592b0275ull, 0x4a7484aa6ea6e483ull, 0x5cb0a9dcbd41fbd4ull, 0x76f988da831153b5ull,
    0x983e5152ee66dfabull, 0xa831c66d2db43210ull, 0xb00327c898fb213full, 0xbf597fc7beef0ee4ull,
    0xc6e00bf33da88fc2ull, 0xd5a79147930aa725ull, 0x06ca6351e003826full, 0x142929670a0e6e70ull,
    0x27b70a8546d22ffcull, 0x2e1b21385c26c926ull, 0x4d2c6dfc5ac42aedull, 0x53380d139d95b3dfull,
    0x650a73548baf63deull, 0x766a0abb3c77b2a8ull, 0x81c2c92e47edaee6ull, 0x92722c851482353bull,
    0xa2bfe8a14cf10364ull, 0xa81a664bbc423001ull, 0xc24b8b70d0f89791ull, 0xc76c51a30654be30ull,
    0xd192e819d6ef5218ull, 0xd69906245565a910ull, 0xf40e35855771202aull, 0x106aa07032bbd1b8ull,
    0x19a4c116b8d2d0c8ull, 0x1e376c085141ab53ull, 0x2748774cdf8eeb99ull, 0x34b0bcb5e19b48a8ull,
    0x391c0cb3c5c95a63ull, 0x4ed8aa4ae3418acbull, 0x5b9cca4f7763e373ull, 0x682e6ff3d6b2b8a3ull,
    0x748f82ee5defb2fcull, 0x78a5636f43172f60ull, 0x84c87814a1f0ab72ull, 0x8cc702081a6439ecull,
    0x90befffa23631e28ull, 0xa4506cebde82bde9ull, 0xbef9a3f7b2c67915ull, 0xc67178f2e372532bull,
    0xca273eceea26619cull, 0xd186b8c721c0c207ull, 0xeada7dd6cde0eb1eull, 0xf57d4f7fee6ed178ull,
    0x06f067aa72176fbaull, 0x0a637dc5a2c898a6ull, 0x113f9804bef90daeull, 0x1b710b35131c471bull,
    0x28db77f523047d84ull, 0x32caab7b40c72493ull, 0x3c9ebe0a15c9bebcull, 0x431d67c49c100d4cull,
    0x4cc5d4becb3e42b6ull, 0x597f299cfc657e2aull, 0x5fcb6fab3ad6faecull, 0x6c44198c4a475817ull,
};

#define ROR32(x, n) (((x) >> (n)) | ((x) << (32 - (n))))
#define ROL32(x, n) (((x) << (n)) | ((x) >> (32 - (n))))
#define ROR64(x, n) (((x) >> (n)) | ((x) << (64 - (n))))

INLINE uint32_t be32(const uint8_t *p) {
  return (uint32_t)p[0] << 24 | (uint32_t)p[1] << 16 | (uint32_t)p[2] << 8 | p[3];
}

INLINE uint64_t be64(const uint8_t *p) { return (uint64_t)be32(p) << 32 | be32(p + 4); }

// ---- portable ----

void sha256_block_generic(uint32_t h[8], const uint8_t *p, intptr_t n) {
  uint32_t w[64];
  for (; n >= 64; n -= 64, p += 64) {
    for (int i = 0; i < 16; i++) w[i] = be32(p + 4 * i);
    for (int i = 16; i < 64; i++) {
      uint32_t s0 = ROR32(w[i - 15], 7) ^ ROR32(w[i - 15], 18) ^ (w[i - 15] >> 3);
      uint32_t s1 = ROR32(w[i - 2], 17) ^ ROR32(w[i - 2], 19) ^ (w[i - 2] >> 10);
      w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7];
    for (int i = 0; i < 64; i++) {
      uint32_t t1 = hh + (ROR32(e, 6) ^ ROR32(e, 11) ^ ROR32(e, 25)) + ((e & f) ^ (~e & g)) + K256[i] + w[i];
      uint32_t t2 = (ROR32(a, 2) ^ ROR32(a, 13) ^ ROR32(a, 22)) + ((a & b) ^ (a & c) ^ (b & c));
      hh = g;
      g = f;
      f = e;
      e = d + t1;
      d = c;
      c = b;
      b = a;
      a = t1 + t2;
    }
    h[0] += a;
    h[1] += b;
    h[2] += c;
    h[3] += d;
    h[4] += e;
    h[5] += f;
    h[6] += g;
    h[7] += hh;
  }
}

#define S512_ROUND(a, b, c, d, e, f, g, h, i)                                                  \
  do {                                                                                     \
    uint64_t t1 = h + (ROR64(e, 14) ^ ROR64(e, 18) ^ ROR64(e, 41)) + ((e & f) ^ (~e & g)) + \
                  K512[i] + w[i];                                                          \
    uint64_t t2 = (ROR64(a, 28) ^ ROR64(a, 34) ^ ROR64(a, 39)) + ((a & b) ^ (a & c) ^ (b & c)); \
    d += t1;                                                                               \
    h = t1 + t2;                                                                           \
  } while (0)

void sha512_block_generic(uint64_t hs[8], const uint8_t *p, intptr_t n) {
  uint64_t w[80];
  for (; n >= 128; n -= 128, p += 128) {
    for (int i = 0; i < 16; i++) w[i] = be64(p + 8 * i);
    for (int i = 16; i < 80; i++) {
      uint64_t s0 = ROR64(w[i - 15], 1) ^ ROR64(w[i - 15], 8) ^ (w[i - 15] >> 7);
      uint64_t s1 = ROR64(w[i - 2], 19) ^ ROR64(w[i - 2], 61) ^ (w[i - 2] >> 6);
      w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    uint64_t a = hs[0], b = hs[1], c = hs[2], d = hs[3], e = hs[4], f = hs[5], g = hs[6], h = hs[7];
    for (int i = 0; i < 80; i += 8) {
      S512_ROUND(a, b, c, d, e, f, g, h, i);
      S512_ROUND(h, a, b, c, d, e, f, g, i + 1);
      S512_ROUND(g, h, a, b, c, d, e, f, i + 2);
      S512_ROUND(f, g, h, a, b, c, d, e, i + 3);
      S512_ROUND(e, f, g, h, a, b, c, d, i + 4);
      S512_ROUND(d, e, f, g, h, a, b, c, i + 5);
      S512_ROUND(c, d, e, f, g, h, a, b, i + 6);
      S512_ROUND(b, c, d, e, f, g, h, a, i + 7);
    }
    hs[0] += a;
    hs[1] += b;
    hs[2] += c;
    hs[3] += d;
    hs[4] += e;
    hs[5] += f;
    hs[6] += g;
    hs[7] += h;
  }
}

// ---- ARMv8 SHA2 ----

#if defined(__aarch64__)
__attribute__((target("sha2"))) static void sha256_block_arm(uint32_t h[8], const uint8_t *p,
                                                              intptr_t n) {
  uint32x4_t s0 = vld1q_u32(h), s1 = vld1q_u32(h + 4);
  for (; n >= 64; n -= 64, p += 64) {
    uint32x4_t a0 = s0, a1 = s1;
    uint32x4_t m[4];
#pragma clang loop unroll(full)
    for (int i = 0; i < 4; i++) m[i] = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 16 * i)));
#pragma clang loop unroll(full)
    for (int i = 0; i < 16; i++) {
      uint32x4_t t = vaddq_u32(m[i & 3], vld1q_u32(K256 + 4 * i));
      if (i < 12)
        m[i & 3] = vsha256su1q_u32(vsha256su0q_u32(m[i & 3], m[(i + 1) & 3]), m[(i + 2) & 3],
                                   m[(i + 3) & 3]);
      uint32x4_t prev = s0;
      s0 = vsha256hq_u32(s0, s1, t);
      s1 = vsha256h2q_u32(s1, prev, t);
    }
    s0 = vaddq_u32(s0, a0);
    s1 = vaddq_u32(s1, a1);
  }
  vst1q_u32(h, s0);
  vst1q_u32(h + 4, s1);
}

// ARMv8.2 SHA512: 40 double rounds over five rotating state registers, as
// in the Linux kernel's sha512-ce-core.S.
__attribute__((target("sha3"))) static void sha512_block_arm(uint64_t h[8], const uint8_t *p,
                                                             intptr_t n) {
  static const uint8_t rot[5][5] = {{0, 1, 2, 3, 4}, {3, 0, 4, 2, 1}, {2, 3, 1, 4, 0},
                                    {4, 2, 0, 1, 3}, {1, 4, 3, 0, 2}};
  uint64x2_t st0 = vld1q_u64(h), st1 = vld1q_u64(h + 2), st2 = vld1q_u64(h + 4),
             st3 = vld1q_u64(h + 6);
  for (; n >= 128; n -= 128, p += 128) {
    uint64x2_t s[5] = {st0, st1, st2, st3, st3};
    uint64x2_t m[8];
#pragma clang loop unroll(full)
    for (int i = 0; i < 8; i++) m[i] = vreinterpretq_u64_u8(vrev64q_u8(vld1q_u8(p + 16 * i)));
#pragma clang loop unroll(full)
    for (int k = 0; k < 40; k++) {
      const int i0 = rot[k % 5][0], i1 = rot[k % 5][1], i2 = rot[k % 5][2], i3 = rot[k % 5][3],
                i4 = rot[k % 5][4];
      uint64x2_t t5 = vaddq_u64(vld1q_u64(K512 + 2 * k), m[k & 7]);
      uint64x2_t t6 = vextq_u64(s[i2], s[i3], 1);
      t5 = vextq_u64(t5, t5, 1);
      uint64x2_t t7 = vextq_u64(s[i1], s[i2], 1);
      s[i3] = vaddq_u64(s[i3], t5);
      uint64x2_t t8 = vdupq_n_u64(0);
      if (k < 32) {
        t8 = vextq_u64(m[(k + 4) & 7], m[(k + 5) & 7], 1);
        m[k & 7] = vsha512su0q_u64(m[k & 7], m[(k + 1) & 7]);
      }
      s[i3] = vsha512hq_u64(s[i3], t6, t7);
      if (k < 32) m[k & 7] = vsha512su1q_u64(m[k & 7], m[(k + 7) & 7], t8);
      s[i4] = vaddq_u64(s[i1], s[i3]);
      s[i3] = vsha512h2q_u64(s[i3], s[i1], s[i0]);
    }
    st0 = vaddq_u64(st0, s[0]);
    st1 = vaddq_u64(st1, s[1]);
    st2 = vaddq_u64(st2, s[2]);
    st3 = vaddq_u64(st3, s[3]);
  }
  vst1q_u64(h, st0);
  vst1q_u64(h + 2, st1);
  vst1q_u64(h + 4, st2);
  vst1q_u64(h + 6, st3);
}
#endif

// ---- x86 SHA-NI ----

#if defined(__x86_64__)
static int shani_state;  // 0 unknown, 1 yes, 2 no

static bool have_shani(void) {
  int s = __atomic_load_n(&shani_state, __ATOMIC_RELAXED);
  if (!s) {
    unsigned a, b, c, d;
    bool yes = __get_cpuid_count(7, 0, &a, &b, &c, &d) && (b & (1u << 29));
    if (yes && __get_cpuid(1, &a, &b, &c, &d)) yes = (c & (1u << 19)) && (c & (1u << 9));
    s = yes ? 1 : 2;
    __atomic_store_n(&shani_state, s, __ATOMIC_RELAXED);
  }
  return s == 1;
}

// Intel's reference schedule for SHA-NI.
__attribute__((target("sha,sse4.1,ssse3"))) static void sha256_block_shani(uint32_t h[8],
                                                                        const uint8_t *p,
                                                                        intptr_t n) {
  const __m128i mask = _mm_set_epi64x(0x0c0d0e0f08090a0bull, 0x0405060700010203ull);
  __m128i tmp = _mm_loadu_si128((const __m128i *)h);
  __m128i st1 = _mm_loadu_si128((const __m128i *)(h + 4));
  tmp = _mm_shuffle_epi32(tmp, 0xB1);          // CDAB
  st1 = _mm_shuffle_epi32(st1, 0x1B);          // EFGH
  __m128i st0 = _mm_alignr_epi8(tmp, st1, 8);  // ABEF
  st1 = _mm_blend_epi16(st1, tmp, 0xF0);       // CDGH
  for (; n >= 64; n -= 64, p += 64) {
    __m128i a0 = st0, a1 = st1;
    __m128i m[4];
#pragma clang loop unroll(full)
    for (int i = 0; i < 4; i++)
      m[i] = _mm_shuffle_epi8(_mm_loadu_si128((const __m128i *)(p + 16 * i)), mask);
#pragma clang loop unroll(full)
    for (int i = 0; i < 16; i++) {
      __m128i msg = _mm_add_epi32(m[i & 3], _mm_loadu_si128((const __m128i *)(K256 + 4 * i)));
      st1 = _mm_sha256rnds2_epu32(st1, st0, msg);
      if (i >= 3 && i < 15) {
        // m[(i+1)&3] for 4 rounds later: finish its schedule.
        __m128i t = _mm_alignr_epi8(m[i & 3], m[(i + 3) & 3], 4);
        m[(i + 1) & 3] = _mm_sha256msg2_epu32(_mm_add_epi32(m[(i + 1) & 3], t), m[i & 3]);
      }
      msg = _mm_shuffle_epi32(msg, 0x0E);
      st0 = _mm_sha256rnds2_epu32(st0, st1, msg);
      if (i >= 1 && i < 13) m[(i + 3) & 3] = _mm_sha256msg1_epu32(m[(i + 3) & 3], m[i & 3]);
    }
    st0 = _mm_add_epi32(st0, a0);
    st1 = _mm_add_epi32(st1, a1);
  }
  tmp = _mm_shuffle_epi32(st0, 0x1B);          // FEBA
  st1 = _mm_shuffle_epi32(st1, 0xB1);          // DCHG
  st0 = _mm_blend_epi16(tmp, st1, 0xF0);       // DCBA
  st1 = _mm_alignr_epi8(st1, tmp, 8);          // ABEF -> HGFE
  _mm_storeu_si128((__m128i *)h, st0);
  _mm_storeu_si128((__m128i *)(h + 4), st1);
}
#endif

// ---- x86 AVX2 + BMI2 (no SHA-NI: Intel before Ice Lake, e.g. Comet Lake) ----
//
// As gc's sha256block_amd64 AVX2 path: the message schedule of two blocks
// at once in 256-bit vectors (block A in the low 128 bits, block B in the
// high; every operation used is per 128-bit lane), W+K stored to the stack,
// then the rounds of A and of B as scalar code with rorx/andn.

#if defined(__x86_64__)
#define SR(x, n) _mm256_or_si256(_mm256_srli_epi32(x, n), _mm256_slli_epi32(x, 32 - (n)))
#define SIG0V(x) _mm256_xor_si256(_mm256_xor_si256(SR(x, 7), SR(x, 18)), _mm256_srli_epi32(x, 3))
#define SIG1V(x) _mm256_xor_si256(_mm256_xor_si256(SR(x, 17), SR(x, 19)), _mm256_srli_epi32(x, 10))

// wk[blk][t] = W[t] + K[t] for blocks a (wk[0]) and b (wk[1]).
__attribute__((target("avx2"))) static void sha256_sched2(const uint8_t *a, const uint8_t *b,
                                                          uint32_t wk[2][64]) {
  const __m256i bswap = _mm256_set_epi64x(0x0c0d0e0f08090a0bull, 0x0405060700010203ull,
                                          0x0c0d0e0f08090a0bull, 0x0405060700010203ull);
  __m256i s[16];
#pragma clang loop unroll(full)
  for (int g = 0; g < 4; g++) {
    __m256i v = _mm256_inserti128_si256(
        _mm256_castsi128_si256(_mm_loadu_si128((const __m128i *)(a + 16 * g))),
        _mm_loadu_si128((const __m128i *)(b + 16 * g)), 1);
    s[g] = _mm256_shuffle_epi8(v, bswap);
  }
#pragma clang loop unroll(full)
  for (int g = 4; g < 16; g++) {
    __m256i w16 = s[g - 4];
    __m256i w15 = _mm256_alignr_epi8(s[g - 3], s[g - 4], 4);
    __m256i w7 = _mm256_alignr_epi8(s[g - 1], s[g - 2], 4);
    __m256i x = _mm256_add_epi32(_mm256_add_epi32(w16, SIG0V(w15)), w7);
    // sigma1 of W[t-2], W[t-1] for words 0 and 1, then of the new W[t],
    // W[t+1] for words 2 and 3.
    __m256i lo = _mm256_shuffle_epi32(s[g - 1], 0xFE);  // words 2,3 -> 0,1
    lo = _mm256_and_si256(SIG1V(lo), _mm256_set_epi32(0, 0, -1, -1, 0, 0, -1, -1));
    x = _mm256_add_epi32(x, lo);
    __m256i hi = _mm256_shuffle_epi32(x, 0x40);  // words 0,1 -> 2,3
    hi = _mm256_and_si256(SIG1V(hi), _mm256_set_epi32(-1, -1, 0, 0, -1, -1, 0, 0));
    s[g] = _mm256_add_epi32(x, hi);
  }
#pragma clang loop unroll(full)
  for (int g = 0; g < 16; g++) {
    __m256i k = _mm256_broadcastsi128_si256(_mm_loadu_si128((const __m128i *)(K256 + 4 * g)));
    __m256i v = _mm256_add_epi32(s[g], k);
    _mm_storeu_si128((__m128i *)&wk[0][4 * g], _mm256_castsi256_si128(v));
    _mm_storeu_si128((__m128i *)&wk[1][4 * g], _mm256_extracti128_si256(v, 1));
  }
}

#define R256(a, b, c, d, e, f, g, h, i)                                                     \
  do {                                                                                     \
    uint32_t t1 = h + (ROR32(e, 6) ^ ROR32(e, 11) ^ ROR32(e, 25)) + ((e & f) ^ (~e & g)) + wk[i]; \
    uint32_t t2 = (ROR32(a, 2) ^ ROR32(a, 13) ^ ROR32(a, 22)) + ((a & b) ^ (c & (a ^ b)));  \
    d += t1;                                                                               \
    h = t1 + t2;                                                                           \
  } while (0)

__attribute__((target("bmi2"))) static inline void sha256_rounds(uint32_t hs[8], const uint32_t *wk) {
  uint32_t a = hs[0], b = hs[1], c = hs[2], d = hs[3], e = hs[4], f = hs[5], g = hs[6], h = hs[7];
#pragma clang loop unroll(full)
  for (int i = 0; i < 64; i += 8) {
    R256(a, b, c, d, e, f, g, h, i);
    R256(h, a, b, c, d, e, f, g, i + 1);
    R256(g, h, a, b, c, d, e, f, i + 2);
    R256(f, g, h, a, b, c, d, e, i + 3);
    R256(e, f, g, h, a, b, c, d, i + 4);
    R256(d, e, f, g, h, a, b, c, i + 5);
    R256(c, d, e, f, g, h, a, b, i + 6);
    R256(b, c, d, e, f, g, h, a, i + 7);
  }
  hs[0] += a;
  hs[1] += b;
  hs[2] += c;
  hs[3] += d;
  hs[4] += e;
  hs[5] += f;
  hs[6] += g;
  hs[7] += h;
}

__attribute__((target("avx2,bmi2"))) static void sha256_block_avx2(uint32_t h[8], const uint8_t *p,
                                                                  intptr_t n) {
  uint32_t wk[2][64] __attribute__((aligned(32)));
  for (; n >= 128; n -= 128, p += 128) {
    sha256_sched2(p, p + 64, wk);
    sha256_rounds(h, wk[0]);
    sha256_rounds(h, wk[1]);
  }
  if (n >= 64) {
    sha256_sched2(p, p, wk);
    sha256_rounds(h, wk[0]);
  }
}
#endif

RT_API void rt_sha256_block(uint32_t h[8], const uint8_t *p, intptr_t n) {
#if defined(__aarch64__)
  sha256_block_arm(h, p, n);
#elif defined(__x86_64__)
  if (have_shani())
    sha256_block_shani(h, p, n);
  else if (rt_x86_level() >= 3)
    sha256_block_avx2(h, p, n);
  else
    sha256_block_generic(h, p, n);
#else
  sha256_block_generic(h, p, n);
#endif
}

// ---- MD5 (crypto/md5) ----
//
// Portable C on every target: gc's assembly is scalar too (MD5 has no vector
// form for one stream). Running the four 16-step rounds inside a non-unrolled
// 4-iteration loop over MD5_K keeps round constants as memory loads scheduled
// before F/G/H/I (avoiding x86 DAGCombiner sinking immediate adds onto the
// critical path) and keeps per-round loads from p local (avoiding spilling all
// 16 message words across 64 steps). Pipelining the next round's step-0 sum
// (t0) and round 3's c^d across each round boundary keeps step 0's loads off
// the critical path too.

static const uint32_t MD5_K[64] = {
    0xd76aa478u, 0xe8c7b756u, 0x242070dbu, 0xc1bdceeeu, 0xf57c0fafu, 0x4787c62au, 0xa8304613u, 0xfd469501u,
    0x698098d8u, 0x8b44f7afu, 0xffff5bb1u, 0x895cd7beu, 0x6b901122u, 0xfd987193u, 0xa679438eu, 0x49b40821u,
    0xf61e2562u, 0xc040b340u, 0x265e5a51u, 0xe9b6c7aau, 0xd62f105du, 0x02441453u, 0xd8a1e681u, 0xe7d3fbc8u,
    0x21e1cde6u, 0xc33707d6u, 0xf4d50d87u, 0x455a14edu, 0xa9e3e905u, 0xfcefa3f8u, 0x676f02d9u, 0x8d2a4c8au,
    0xfffa3942u, 0x8771f681u, 0x6d9d6122u, 0xfde5380cu, 0xa4beea44u, 0x4bdecfa9u, 0xf6bb4b60u, 0xbebfbc70u,
    0x289b7ec6u, 0xeaa127fau, 0xd4ef3085u, 0x04881d05u, 0xd9d4d039u, 0xe6db99e5u, 0x1fa27cf8u, 0xc4ac5665u,
    0xf4292244u, 0x432aff97u, 0xab9423a7u, 0xfc93a039u, 0x655b59c3u, 0x8f0ccc92u, 0xffeff47du, 0x85845dd1u,
    0x6fa87e4fu, 0xfe2ce6e0u, 0xa3014314u, 0x4e0811a1u, 0xf7537e82u, 0xbd3af235u, 0x2ad7d2bbu, 0xeb86d391u,
};

#define MD5_F(b, c, d) ((d) ^ ((b) & ((c) ^ (d))))
#define MD5_I(b, c, d) ((c) ^ ((b) | ~(d)))
#define MD5_STEP(F, a, b, c, d, x, t, s) \
  do {                                   \
    a = (a + (x) + (t)) + F(b, c, d);    \
    a = ROL32(a, s) + b;                 \
  } while (0)
// Round 2: (b & d) and (c & ~d) have disjoint bits, so their OR equals their
// sum. Adding (c & ~d) off the critical path leaves only (b & d) dependent on b.
#define MD5_STEP_G(a, b, c, d, x, t, s)               \
  do {                                                \
    a = (a + (x) + (t) + ((c) & ~(d))) + ((b) & (d)); \
    a = ROL32(a, s) + b;                              \
  } while (0)
// Round 3: reuse h3 = b ^ c ^ d from the prior step; XORing out old d gives
// new c ^ d off the critical path, leaving one XOR on late operand b.
#define MD5_STEP_H(a, b, c, d, x, t, s) \
  do {                                  \
    h3 ^= (a);                          \
    h3 ^= (b);                          \
    a = (a + (x) + (t)) + h3;           \
    a = ROL32(a, s) + b;                \
  } while (0)

INLINE uint32_t le32(const uint8_t *p) {
  uint32_t v;
  __builtin_memcpy(&v, p, 4);  // every target is little-endian
  return v;
}

RT_API void rt_md5_block(uint32_t h[4], const uint8_t *p, intptr_t n) {
  if (n < 64) return;
  const uint8_t *end = p + (n & ~(intptr_t)63);
  uint32_t a = h[0], b = h[1], c = h[2], d = h[3];
  for (; p < end; p += 64) {
    uint32_t a0 = a, b0 = b, c0 = c, d0 = d;
    const uint32_t *k = MD5_K;
    uint32_t t0 = a + le32(p + 0) + k[0];
    uint32_t h3 = 0;
#pragma clang loop unroll(disable)
    for (int r = 0; r < 4; r++, k += 16) {
      if (r < 2) {
        if (r == 0) {
          uint32_t t1 = d + k[1] + le32(p + 4);
          a = ROL32(t0 + MD5_F(b, c, d), 7) + b;
          d = ROL32(t1 + MD5_F(a, b, c), 12) + a;
          MD5_STEP(MD5_F, c, d, a, b, le32(p + 8), k[2], 17);
          MD5_STEP(MD5_F, b, c, d, a, le32(p + 12), k[3], 22);
          MD5_STEP(MD5_F, a, b, c, d, le32(p + 16), k[4], 7);
          MD5_STEP(MD5_F, d, a, b, c, le32(p + 20), k[5], 12);
          MD5_STEP(MD5_F, c, d, a, b, le32(p + 24), k[6], 17);
          MD5_STEP(MD5_F, b, c, d, a, le32(p + 28), k[7], 22);
          MD5_STEP(MD5_F, a, b, c, d, le32(p + 32), k[8], 7);
          MD5_STEP(MD5_F, d, a, b, c, le32(p + 36), k[9], 12);
          MD5_STEP(MD5_F, c, d, a, b, le32(p + 40), k[10], 17);
          MD5_STEP(MD5_F, b, c, d, a, le32(p + 44), k[11], 22);
          MD5_STEP(MD5_F, a, b, c, d, le32(p + 48), k[12], 7);
          MD5_STEP(MD5_F, d, a, b, c, le32(p + 52), k[13], 12);
          MD5_STEP(MD5_F, c, d, a, b, le32(p + 56), k[14], 17);
          t0 = a + le32(p + 4) + k[16] + (c & ~d);
          MD5_STEP(MD5_F, b, c, d, a, le32(p + 60), k[15], 22);
        } else {
          uint32_t t1 = d + k[1] + le32(p + 24) + (b & ~c);
          a = ROL32(t0 + (b & d), 5) + b;
          d = ROL32(t1 + (a & c), 9) + a;
          MD5_STEP_G(c, d, a, b, le32(p + 44), k[2], 14);
          MD5_STEP_G(b, c, d, a, le32(p + 0), k[3], 20);
          MD5_STEP_G(a, b, c, d, le32(p + 20), k[4], 5);
          MD5_STEP_G(d, a, b, c, le32(p + 40), k[5], 9);
          MD5_STEP_G(c, d, a, b, le32(p + 60), k[6], 14);
          MD5_STEP_G(b, c, d, a, le32(p + 16), k[7], 20);
          MD5_STEP_G(a, b, c, d, le32(p + 36), k[8], 5);
          MD5_STEP_G(d, a, b, c, le32(p + 56), k[9], 9);
          MD5_STEP_G(c, d, a, b, le32(p + 12), k[10], 14);
          MD5_STEP_G(b, c, d, a, le32(p + 32), k[11], 20);
          MD5_STEP_G(a, b, c, d, le32(p + 52), k[12], 5);
          MD5_STEP_G(d, a, b, c, le32(p + 8), k[13], 9);
          MD5_STEP_G(c, d, a, b, le32(p + 28), k[14], 14);
          t0 = a + le32(p + 20) + k[16];
          h3 = c ^ d;
          MD5_STEP_G(b, c, d, a, le32(p + 48), k[15], 20);
        }
      } else if (r == 2) {
        uint32_t t1 = d + k[1] + le32(p + 32);
        h3 ^= b;
        a = ROL32(t0 + h3, 4) + b;
        h3 ^= d;
        h3 ^= a;
        d = ROL32(t1 + h3, 11) + a;
        MD5_STEP_H(c, d, a, b, le32(p + 44), k[2], 16);
        MD5_STEP_H(b, c, d, a, le32(p + 56), k[3], 23);
        MD5_STEP_H(a, b, c, d, le32(p + 4), k[4], 4);
        MD5_STEP_H(d, a, b, c, le32(p + 16), k[5], 11);
        MD5_STEP_H(c, d, a, b, le32(p + 28), k[6], 16);
        MD5_STEP_H(b, c, d, a, le32(p + 40), k[7], 23);
        MD5_STEP_H(a, b, c, d, le32(p + 52), k[8], 4);
        MD5_STEP_H(d, a, b, c, le32(p + 0), k[9], 11);
        MD5_STEP_H(c, d, a, b, le32(p + 12), k[10], 16);
        MD5_STEP_H(b, c, d, a, le32(p + 24), k[11], 23);
        MD5_STEP_H(a, b, c, d, le32(p + 36), k[12], 4);
        MD5_STEP_H(d, a, b, c, le32(p + 48), k[13], 11);
        MD5_STEP_H(c, d, a, b, le32(p + 60), k[14], 16);
        t0 = a + le32(p + 0) + k[16];
        MD5_STEP_H(b, c, d, a, le32(p + 8), k[15], 23);
      } else {
        uint32_t t1 = d + k[1] + le32(p + 28);
        a = ROL32(t0 + MD5_I(b, c, d), 6) + b;
        d = ROL32(t1 + MD5_I(a, b, c), 10) + a;
        MD5_STEP(MD5_I, c, d, a, b, le32(p + 56), k[2], 15);
        MD5_STEP(MD5_I, b, c, d, a, le32(p + 20), k[3], 21);
        MD5_STEP(MD5_I, a, b, c, d, le32(p + 48), k[4], 6);
        MD5_STEP(MD5_I, d, a, b, c, le32(p + 12), k[5], 10);
        MD5_STEP(MD5_I, c, d, a, b, le32(p + 40), k[6], 15);
        MD5_STEP(MD5_I, b, c, d, a, le32(p + 4), k[7], 21);
        MD5_STEP(MD5_I, a, b, c, d, le32(p + 32), k[8], 6);
        MD5_STEP(MD5_I, d, a, b, c, le32(p + 60), k[9], 10);
        MD5_STEP(MD5_I, c, d, a, b, le32(p + 24), k[10], 15);
        MD5_STEP(MD5_I, b, c, d, a, le32(p + 52), k[11], 21);
        MD5_STEP(MD5_I, a, b, c, d, le32(p + 16), k[12], 6);
        MD5_STEP(MD5_I, d, a, b, c, le32(p + 44), k[13], 10);
        MD5_STEP(MD5_I, c, d, a, b, le32(p + 8), k[14], 15);
        MD5_STEP(MD5_I, b, c, d, a, le32(p + 36), k[15], 21);
      }
    }
    a += a0, b += b0, c += c0, d += d0;
  }
  h[0] = a, h[1] = b, h[2] = c, h[3] = d;
}

// ---- SHA-1 (crypto/sha1) ----
//
// Portable C with the rounds unrolled; on x86-64 with AVX2 and BMI2 the
// schedule of two blocks at once in vectors and scalar rounds, as gc's
// blockAVX2; on arm64 the ARMv8 SHA1 instructions.

static const uint32_t K160[4] = {0x5A827999, 0x6ED9EBA1, 0x8F1BBCDC, 0xCA62C1D6};

#define SHA1_F0(b, c, d) ((((c) ^ (d)) & (b)) ^ (d))
#define SHA1_F1(b, c, d) ((b) ^ (c) ^ (d))
#define SHA1_F2(b, c, d) (((b) & (c)) | (((b) | (c)) & (d)))
// One round with W[t]+K in wk; the variables rotate by renaming.
#define SHA1_R(F, a, b, c, d, e, wk)              \
  do {                                            \
    e += ROL32(a, 5) + F(b, c, d) + (wk);         \
    b = ROL32(b, 30);                             \
  } while (0)
#define SHA1_R5(F, i, W)                          \
  do {                                            \
    SHA1_R(F, a, b, c, d, e, W(i));               \
    SHA1_R(F, e, a, b, c, d, W(i + 1));           \
    SHA1_R(F, d, e, a, b, c, W(i + 2));           \
    SHA1_R(F, c, d, e, a, b, W(i + 3));           \
    SHA1_R(F, b, c, d, e, a, W(i + 4));           \
  } while (0)

void sha1_block_generic(uint32_t h[5], const uint8_t *p, intptr_t n) {
  uint32_t w[80];
  for (; n >= 64; n -= 64, p += 64) {
    for (int t = 0; t < 16; t++) w[t] = be32(p + 4 * t);
    for (int t = 16; t < 80; t++) w[t] = ROL32(w[t - 3] ^ w[t - 8] ^ w[t - 14] ^ w[t - 16], 1);
    uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
#define WG(i) (w[i] + K160[(i) / 20])
    for (int i = 0; i < 20; i += 5) SHA1_R5(SHA1_F0, i, WG);
    for (int i = 20; i < 40; i += 5) SHA1_R5(SHA1_F1, i, WG);
    for (int i = 40; i < 60; i += 5) SHA1_R5(SHA1_F2, i, WG);
    for (int i = 60; i < 80; i += 5) SHA1_R5(SHA1_F1, i, WG);
#undef WG
    h[0] += a, h[1] += b, h[2] += c, h[3] += d, h[4] += e;
  }
}

#if defined(__aarch64__)
// ARMv8 SHA1: four rounds per instruction; the schedule of group i+4 comes
// from groups i..i+3 (sha1su0, sha1su1).
__attribute__((target("sha2"))) static void sha1_block_arm(uint32_t h[5], const uint8_t *p, intptr_t n) {
  uint32x4_t abcd = vld1q_u32(h);
  uint32_t e0 = h[4];
  for (; n >= 64; n -= 64, p += 64) {
    uint32x4_t abcd0 = abcd;
    uint32_t e00 = e0;
    uint32x4_t m[4];
#pragma clang loop unroll(full)
    for (int i = 0; i < 4; i++) m[i] = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 16 * i)));
#pragma clang loop unroll(full)
    for (int i = 0; i < 20; i++) {
      uint32x4_t wk = vaddq_u32(m[i & 3], vdupq_n_u32(K160[i / 5]));
      uint32_t e1 = vsha1h_u32(vgetq_lane_u32(abcd, 0));
      if (i < 5)
        abcd = vsha1cq_u32(abcd, e0, wk);
      else if (i >= 10 && i < 15)
        abcd = vsha1mq_u32(abcd, e0, wk);
      else
        abcd = vsha1pq_u32(abcd, e0, wk);
      e0 = e1;
      if (i < 16) m[i & 3] = vsha1su1q_u32(vsha1su0q_u32(m[i & 3], m[(i + 1) & 3], m[(i + 2) & 3]), m[(i + 3) & 3]);
    }
    abcd = vaddq_u32(abcd, abcd0);
    e0 += e00;
  }
  vst1q_u32(h, abcd);
  h[4] = e0;
}
#endif

#if defined(__x86_64__)
#define ROL1V(x) _mm256_or_si256(_mm256_slli_epi32(x, 1), _mm256_srli_epi32(x, 31))

// wk[blk][t] = W[t] + K for blocks a (wk[0]) and b (wk[1]). W[t+3] needs
// W[t] of the same group: it is computed without it, then fixed.
__attribute__((target("avx2"))) static void sha1_sched2(const uint8_t *a, const uint8_t *b, uint32_t wk[2][80]) {
  const __m256i bswap = _mm256_set_epi64x(0x0c0d0e0f08090a0bull, 0x0405060700010203ull,
                                          0x0c0d0e0f08090a0bull, 0x0405060700010203ull);
  __m256i s[20];
#pragma clang loop unroll(full)
  for (int g = 0; g < 4; g++) {
    __m256i v = _mm256_inserti128_si256(_mm256_castsi128_si256(_mm_loadu_si128((const __m128i *)(a + 16 * g))),
                                        _mm_loadu_si128((const __m128i *)(b + 16 * g)), 1);
    s[g] = _mm256_shuffle_epi8(v, bswap);
  }
#pragma clang loop unroll(full)
  for (int g = 4; g < 20; g++) {
    __m256i x = _mm256_xor_si256(_mm256_xor_si256(s[g - 4], _mm256_alignr_epi8(s[g - 3], s[g - 4], 8)),
                                 _mm256_xor_si256(s[g - 2], _mm256_bsrli_epi128(s[g - 1], 4)));
    __m256i r = ROL1V(x);
    s[g] = _mm256_xor_si256(r, ROL1V(_mm256_bslli_epi128(r, 12)));
  }
#pragma clang loop unroll(full)
  for (int g = 0; g < 20; g++) {
    __m256i v = _mm256_add_epi32(s[g], _mm256_set1_epi32((int)K160[g / 5]));
    _mm_storeu_si128((__m128i *)&wk[0][4 * g], _mm256_castsi256_si128(v));
    _mm_storeu_si128((__m128i *)&wk[1][4 * g], _mm256_extracti128_si256(v, 1));
  }
}

__attribute__((target("bmi2"))) static inline void sha1_rounds(uint32_t h[5], const uint32_t *wk) {
  uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
#define WK(i) wk[i]
#pragma clang loop unroll(full)
  for (int i = 0; i < 20; i += 5) SHA1_R5(SHA1_F0, i, WK);
#pragma clang loop unroll(full)
  for (int i = 20; i < 40; i += 5) SHA1_R5(SHA1_F1, i, WK);
#pragma clang loop unroll(full)
  for (int i = 40; i < 60; i += 5) SHA1_R5(SHA1_F2, i, WK);
#pragma clang loop unroll(full)
  for (int i = 60; i < 80; i += 5) SHA1_R5(SHA1_F1, i, WK);
#undef WK
  h[0] += a, h[1] += b, h[2] += c, h[3] += d, h[4] += e;
}

// The schedule of the next pair of blocks is interleaved with the rounds of
// this pair, as gc's blockAVX2: run one after the other, the schedule adds a
// third to the time (0.89 against 1.20 ns per byte on the timing host).
__attribute__((target("avx2,bmi2"))) static void sha1_block_avx2(uint32_t h[5], const uint8_t *p, intptr_t n) {
  uint32_t wk[2][2][80] __attribute__((aligned(32)));
  const __m256i bswap = _mm256_set_epi64x(0x0c0d0e0f08090a0bull, 0x0405060700010203ull,
                                          0x0c0d0e0f08090a0bull, 0x0405060700010203ull);
  int cur = 0;
  if (n >= 128) sha1_sched2(p, p + 64, wk[0]);
  for (; n >= 128; n -= 128, p += 128) {
    const uint8_t *q = n >= 256 ? p + 128 : p;  // the last pair schedules itself again
    uint32_t(*wn)[80] = wk[cur ^ 1];
    __m256i s[20];
#pragma clang loop unroll(full)
    for (int blk = 0; blk < 2; blk++) {
      const uint32_t *w = wk[cur][blk];
      uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
#define WK(i) w[i]
#pragma clang loop unroll(full)
      for (int k = 0; k < 16; k++) {
        if (k < 4)
          SHA1_R5(SHA1_F0, 5 * k, WK);
        else if (k < 8)
          SHA1_R5(SHA1_F1, 5 * k, WK);
        else if (k < 12)
          SHA1_R5(SHA1_F2, 5 * k, WK);
        else
          SHA1_R5(SHA1_F1, 5 * k, WK);
        if (k < 10) {  // schedule group g of the next pair
          int g = blk * 10 + k;
          if (g < 4) {
            __m256i v = _mm256_inserti128_si256(_mm256_castsi128_si256(_mm_loadu_si128((const __m128i *)(q + 16 * g))),
                                                _mm_loadu_si128((const __m128i *)(q + 64 + 16 * g)), 1);
            s[g] = _mm256_shuffle_epi8(v, bswap);
          } else {
            __m256i x = _mm256_xor_si256(_mm256_xor_si256(s[g - 4], _mm256_alignr_epi8(s[g - 3], s[g - 4], 8)),
                                         _mm256_xor_si256(s[g - 2], _mm256_bsrli_epi128(s[g - 1], 4)));
            __m256i r = ROL1V(x);
            s[g] = _mm256_xor_si256(r, ROL1V(_mm256_bslli_epi128(r, 12)));
          }
          __m256i v = _mm256_add_epi32(s[g], _mm256_set1_epi32((int)K160[g / 5]));
          _mm_storeu_si128((__m128i *)&wn[0][4 * g], _mm256_castsi256_si128(v));
          _mm_storeu_si128((__m128i *)&wn[1][4 * g], _mm256_extracti128_si256(v, 1));
        }
      }
#undef WK
      h[0] += a, h[1] += b, h[2] += c, h[3] += d, h[4] += e;
    }
    cur ^= 1;
  }
  if (n >= 64) {
    sha1_sched2(p, p, wk[0]);
    sha1_rounds(h, wk[0][0]);
  }
}
#endif

RT_API void rt_sha1_block(uint32_t h[5], const uint8_t *p, intptr_t n) {
#if defined(__aarch64__)
  sha1_block_arm(h, p, n);  // every Apple silicon and ARMv8 server core
#elif defined(__x86_64__)
  // No SHA-NI path yet: no test host has it. SHA-NI CPUs have AVX2.
  if (rt_x86_level() >= 3)
    sha1_block_avx2(h, p, n);
  else
    sha1_block_generic(h, p, n);
#else
  sha1_block_generic(h, p, n);
#endif
}

#if defined(__x86_64__)
// ---- x86 AVX2 + BMI2 for SHA-512 ----
//
// One block's message schedule, four 64-bit words per 256-bit vector, runs
// between the rounds of the block before it (as gc's blockAVX2 does); the
// rounds are scalar with rorx. W[t] needs sigma1 of W[t-2], so words 2 and
// 3 of a group wait for words 0 and 1.

#define SR64(x, n) _mm256_or_si256(_mm256_srli_epi64(x, n), _mm256_slli_epi64(x, 64 - (n)))
#define S512_0V(x) _mm256_xor_si256(_mm256_xor_si256(SR64(x, 1), SR64(x, 8)), _mm256_srli_epi64(x, 7))
#define S512_1V(x) _mm256_xor_si256(_mm256_xor_si256(SR64(x, 19), SR64(x, 61)), _mm256_srli_epi64(x, 6))

// Words 1..3 of a and word 0 of b.
__attribute__((target("avx2"))) static inline __m256i s512_next1(__m256i a, __m256i b) {
  return _mm256_alignr_epi8(_mm256_permute2x128_si256(a, b, 0x21), a, 8);
}

__attribute__((target("avx2"))) static inline __m256i s512_group(const __m256i *s, int g) {
  __m256i x = _mm256_add_epi64(_mm256_add_epi64(s[g - 4], S512_0V(s512_next1(s[g - 4], s[g - 3]))),
                               s512_next1(s[g - 2], s[g - 1]));
  const __m256i lo = _mm256_set_epi64x(0, 0, -1, -1), hi = _mm256_set_epi64x(-1, -1, 0, 0);
  x = _mm256_add_epi64(x, _mm256_and_si256(S512_1V(_mm256_permute4x64_epi64(s[g - 1], 0xEE)), lo));
  return _mm256_add_epi64(x, _mm256_and_si256(S512_1V(_mm256_permute4x64_epi64(x, 0x44)), hi));
}

__attribute__((target("avx2"))) static inline __m256i s512_load(const uint8_t *p, int g) {
  const __m256i bswap = _mm256_set_epi64x(0x08090a0b0c0d0e0full, 0x0001020304050607ull,
                                          0x08090a0b0c0d0e0full, 0x0001020304050607ull);
  return _mm256_shuffle_epi8(_mm256_loadu_si256((const __m256i *)(p + 32 * g)), bswap);
}

#define R512(a, b, c, d, e, f, g, h, i)                                                        \
  do {                                                                                        \
    uint64_t t1 = h + (ROR64(e, 14) ^ ROR64(e, 18) ^ ROR64(e, 41)) + ((e & f) ^ (~e & g)) + wk[i]; \
    uint64_t t2 = (ROR64(a, 28) ^ ROR64(a, 34) ^ ROR64(a, 39)) + ((a & b) ^ (c & (a ^ b)));   \
    d += t1;                                                                                  \
    h = t1 + t2;                                                                              \
  } while (0)

__attribute__((target("avx2,bmi2"))) static void sha512_block_avx2(uint64_t hs[8], const uint8_t *p, intptr_t n) {
  uint64_t wkb[2][80] __attribute__((aligned(32)));
  int cur = 0;
  __m256i s[20];
  if (n >= 128) {
#pragma clang loop unroll(full)
    for (int g = 0; g < 20; g++) {
      s[g] = g < 4 ? s512_load(p, g) : s512_group(s, g);
      _mm256_store_si256((__m256i *)&wkb[0][4 * g],
                         _mm256_add_epi64(s[g], _mm256_loadu_si256((const __m256i *)(K512 + 4 * g))));
    }
  }
  for (; n >= 128; n -= 128, p += 128) {
    const uint8_t *q = n >= 256 ? p + 128 : p;  // the last block schedules itself again
    const uint64_t *wk = wkb[cur];
    uint64_t *wn = wkb[cur ^ 1];
    uint64_t a = hs[0], b = hs[1], c = hs[2], d = hs[3], e = hs[4], f = hs[5], g = hs[6], h = hs[7];
#pragma clang loop unroll(full)
    for (int i = 0; i < 80; i += 8) {
      R512(a, b, c, d, e, f, g, h, i);
      R512(h, a, b, c, d, e, f, g, i + 1);
      R512(g, h, a, b, c, d, e, f, i + 2);
      R512(f, g, h, a, b, c, d, e, i + 3);
#pragma clang loop unroll(full)
      for (int k = 0; k < 2; k++) {  // schedule groups i/4 and i/4+1 of the next block
        int gi = i / 4 + k;
        s[gi] = gi < 4 ? s512_load(q, gi) : s512_group(s, gi);
        _mm256_store_si256((__m256i *)&wn[4 * gi],
                           _mm256_add_epi64(s[gi], _mm256_loadu_si256((const __m256i *)(K512 + 4 * gi))));
      }
      R512(e, f, g, h, a, b, c, d, i + 4);
      R512(d, e, f, g, h, a, b, c, i + 5);
      R512(c, d, e, f, g, h, a, b, i + 6);
      R512(b, c, d, e, f, g, h, a, i + 7);
    }
    hs[0] += a, hs[1] += b, hs[2] += c, hs[3] += d, hs[4] += e, hs[5] += f, hs[6] += g, hs[7] += h;
    cur ^= 1;
  }
}
#endif

RT_API void rt_sha512_block(uint64_t h[8], const uint8_t *p, intptr_t n) {
#if defined(__aarch64__)
  sha512_block_arm(h, p, n);  // every Apple silicon and ARMv8.2+ server core
#elif defined(__x86_64__)
  if (rt_x86_level() >= 3)
    sha512_block_avx2(h, p, n);
  else
    sha512_block_generic(h, p, n);
#else
  sha512_block_generic(h, p, n);
#endif
}

// ---- CRC32 (hash/crc32) ----

RT_DATA static uint32_t crc_table[2][256];
RT_DATA static _Atomic int crc_table_ready;

static void crc_tables(void) {
  const uint32_t poly[2] = {0xEDB88320u, 0x82F63B78u};  // IEEE, Castagnoli (reflected)
  for (int k = 0; k < 2; k++)
    for (uint32_t i = 0; i < 256; i++) {
      uint32_t c = i;
      for (int j = 0; j < 8; j++) c = c & 1 ? (c >> 1) ^ poly[k] : c >> 1;
      crc_table[k][i] = c;
    }
  atomic_store(&crc_table_ready, 1);
}

uint32_t crc32_generic(uint32_t crc, const uint8_t *p, intptr_t n, int kind) {
  if (!atomic_load(&crc_table_ready)) crc_tables();
  const uint32_t *t = crc_table[kind ? 1 : 0];
  for (intptr_t i = 0; i < n; i++) crc = t[(crc ^ p[i]) & 0xFF] ^ (crc >> 8);
  return crc;
}

#if defined(__aarch64__)
#include <arm_acle.h>
__attribute__((target("crc"))) static uint32_t crc32_arm(uint32_t crc, const uint8_t *p, intptr_t n,
                                                         int kind) {
  intptr_t i = 0;
  if (kind) {
    for (; i + 8 <= n; i += 8) {
      uint64_t v;
      __builtin_memcpy(&v, p + i, 8);
      crc = __crc32cd(crc, v);
    }
    for (; i < n; i++) crc = __crc32cb(crc, p[i]);
  } else {
    for (; i + 8 <= n; i += 8) {
      uint64_t v;
      __builtin_memcpy(&v, p + i, 8);
      crc = __crc32d(crc, v);
    }
    for (; i < n; i++) crc = __crc32b(crc, p[i]);
  }
  return crc;
}
#endif

// hash/crc32 Update: crc is the public (non-inverted) value; kind 0 is IEEE,
// 1 is Castagnoli.
#if defined(__x86_64__)
// x86-64: carry-less multiply folding (Intel, "Fast CRC Computation for
// Generic Polynomials Using PCLMULQDQ"), as gc's ieeeCLMUL, for both
// polynomials. The constants are reflect32(x^n mod P) << 1 for n = 544, 480
// (fold by 64 bytes), 160, 96 (fold by 16 bytes) and 64 (to 64 bits), then P
// and floor(x^64 / P) reflected to 33 bits for the Barrett reduction. The IEEE
// set equals gc's (crc32_amd64.s); the Castagnoli set comes from the same
// formula. Castagnoli tails use the SSE4.2 crc32 instruction.
static const uint64_t CRC_FOLD[2][7] = {
    {0x154442bd4, 0x1c6e41596, 0x1751997d0, 0x0ccaa009e, 0x163cd6124, 0x1db710641, 0x1f7011641},
    {0x0740eef02, 0x09e4addf8, 0x0f20c0dfe, 0x14cd00bd6, 0x0dd45aab8, 0x105ec76f1, 0x0dea713f1},
};

RT_DATA static int crc_x86_state;  // 0 unknown; else 1 | 2 (PCLMULQDQ and SSE4.1) | 4 (SSE4.2)

static int crc_x86(void) {
  int s = __atomic_load_n(&crc_x86_state, __ATOMIC_RELAXED);
  if (!s) {
    unsigned a, b, c, d;
    s = 1;
    if (__get_cpuid(1, &a, &b, &c, &d)) {
      if ((c & (1u << 1)) && (c & (1u << 19))) s |= 2;
      if (c & (1u << 20)) s |= 4;
    }
    __atomic_store_n(&crc_x86_state, s, __ATOMIC_RELAXED);
  }
  return s;
}

#define CRC_CLMUL __attribute__((target("pclmul,sse4.1")))

CRC_CLMUL static inline __m128i crc_fold(__m128i a, __m128i k, __m128i d) {
  return _mm_xor_si128(_mm_xor_si128(_mm_clmulepi64_si128(a, k, 0x00), _mm_clmulepi64_si128(a, k, 0x11)), d);
}

// crc32_clmul: n >= 64 and a multiple of 16; crc is the inverted state, as
// crc32_generic takes it.
CRC_CLMUL static uint32_t crc32_clmul(uint32_t crc, const uint8_t *p, intptr_t n, int kind) {
  const uint64_t *k = CRC_FOLD[kind ? 1 : 0];
  __m128i x1 = _mm_xor_si128(_mm_loadu_si128((const __m128i *)p), _mm_cvtsi32_si128((int)crc));
  __m128i x2 = _mm_loadu_si128((const __m128i *)(p + 16));
  __m128i x3 = _mm_loadu_si128((const __m128i *)(p + 32));
  __m128i x4 = _mm_loadu_si128((const __m128i *)(p + 48));
  p += 64, n -= 64;
  const __m128i k12 = _mm_set_epi64x((long long)k[1], (long long)k[0]);
  for (; n >= 64; p += 64, n -= 64) {
    x1 = crc_fold(x1, k12, _mm_loadu_si128((const __m128i *)p));
    x2 = crc_fold(x2, k12, _mm_loadu_si128((const __m128i *)(p + 16)));
    x3 = crc_fold(x3, k12, _mm_loadu_si128((const __m128i *)(p + 32)));
    x4 = crc_fold(x4, k12, _mm_loadu_si128((const __m128i *)(p + 48)));
  }
  const __m128i k34 = _mm_set_epi64x((long long)k[3], (long long)k[2]);
  x1 = crc_fold(x1, k34, x2);
  x1 = crc_fold(x1, k34, x3);
  x1 = crc_fold(x1, k34, x4);
  for (; n >= 16; p += 16, n -= 16) x1 = crc_fold(x1, k34, _mm_loadu_si128((const __m128i *)p));
  // 128 bits to 64, then the Barrett reduction to 32.
  const __m128i mask = _mm_set_epi32(0, -1, 0, -1);
  x1 = _mm_xor_si128(_mm_srli_si128(x1, 8), _mm_clmulepi64_si128(k34, x1, 0x01));
  __m128i x2r = _mm_srli_si128(x1, 4);
  x1 = _mm_xor_si128(_mm_clmulepi64_si128(_mm_and_si128(x1, mask), _mm_set_epi64x(0, (long long)k[4]), 0x00), x2r);
  const __m128i pu = _mm_set_epi64x((long long)k[6], (long long)k[5]);
  __m128i t = _mm_and_si128(_mm_clmulepi64_si128(_mm_and_si128(x1, mask), pu, 0x10), mask);
  t = _mm_xor_si128(_mm_clmulepi64_si128(t, pu, 0x00), x1);
  return (uint32_t)_mm_extract_epi32(t, 1);
}

__attribute__((target("sse4.2"))) static uint32_t crc32c_sse42(uint32_t crc, const uint8_t *p, intptr_t n) {
  uint64_t c = crc;
  for (; n >= 8; p += 8, n -= 8) {
    uint64_t v;
    __builtin_memcpy(&v, p, 8);
    c = _mm_crc32_u64(c, v);
  }
  uint32_t c32 = (uint32_t)c;
  for (; n > 0; p++, n--) c32 = _mm_crc32_u8(c32, *p);
  return c32;
}
#endif

RT_API uint32_t rt_crc32_update(uint32_t crc, const uint8_t *p, intptr_t n, int32_t kind) {
#if defined(__aarch64__)
  return ~crc32_arm(~crc, p, n, kind);
#elif defined(__x86_64__)
  uint32_t c = ~crc;
  int f = crc_x86();
  if (n >= 64 && (f & 2)) {
    intptr_t m = n & ~(intptr_t)15;
    c = crc32_clmul(c, p, m, kind);
    p += m, n -= m;
  }
  if (kind && (f & 4)) return ~crc32c_sse42(c, p, n);
  return ~crc32_generic(c, p, n, kind);
#else
  return ~crc32_generic(~crc, p, n, kind);
#endif
}
