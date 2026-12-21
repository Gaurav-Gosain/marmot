// SHA-256 and SHA-512 block functions: known vectors and the portable code.
// expect-stdout: ok
#include "rtest.h"

void sha256_block_generic(uint32_t h[8], const uint8_t *p, intptr_t n);
void sha512_block_generic(uint64_t h[8], const uint8_t *p, intptr_t n);
void sha1_block_generic(uint32_t h[5], const uint8_t *p, intptr_t n);

static void md5(const uint8_t *msg, size_t len, uint8_t out[16]) {
  uint32_t h[4] = {0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476};
  uint8_t buf[256];
  size_t full = len / 64 * 64;
  rt_md5_block(h, msg, (intptr_t)full);
  size_t rem = len - full;
  memcpy(buf, msg + full, rem);
  buf[rem] = 0x80;
  size_t pad = rem < 56 ? 64 : 128;
  memset(buf + rem + 1, 0, pad - rem - 1);
  uint64_t bits = (uint64_t)len * 8;
  for (int i = 0; i < 8; i++) buf[pad - 8 + i] = (uint8_t)(bits >> (8 * i));
  rt_md5_block(h, buf, (intptr_t)pad);
  for (int i = 0; i < 4; i++) for (int k = 0; k < 4; k++) out[4 * i + k] = (uint8_t)(h[i] >> (8 * k));
}

static void sha1(const uint8_t *msg, size_t len, uint8_t out[20], int generic) {
  uint32_t h[5] = {0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476, 0xC3D2E1F0};
  uint8_t buf[256];
  size_t full = len / 64 * 64;
  if (generic) sha1_block_generic(h, msg, (intptr_t)full); else rt_sha1_block(h, msg, (intptr_t)full);
  size_t rem = len - full;
  memcpy(buf, msg + full, rem);
  buf[rem] = 0x80;
  size_t pad = rem < 56 ? 64 : 128;
  memset(buf + rem + 1, 0, pad - rem - 1);
  uint64_t bits = (uint64_t)len * 8;
  for (int i = 0; i < 8; i++) buf[pad - 1 - i] = (uint8_t)(bits >> (8 * i));
  if (generic) sha1_block_generic(h, buf, (intptr_t)pad); else rt_sha1_block(h, buf, (intptr_t)pad);
  for (int i = 0; i < 5; i++) for (int k = 0; k < 4; k++) out[4 * i + k] = (uint8_t)(h[i] >> (24 - 8 * k));
}
uint32_t crc32_generic(uint32_t crc, const uint8_t *p, intptr_t n, int kind);

static void sha256(const uint8_t *msg, size_t len, uint8_t out[32], int generic) {
  uint32_t h[8] = {0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19};
  uint8_t buf[256];
  size_t full = len / 64 * 64;
  if (generic) sha256_block_generic(h, msg, (intptr_t)full); else rt_sha256_block(h, msg, (intptr_t)full);
  size_t rem = len - full;
  memcpy(buf, msg + full, rem);
  buf[rem] = 0x80;
  size_t pad = rem < 56 ? 64 : 128;
  memset(buf + rem + 1, 0, pad - rem - 1);
  uint64_t bits = (uint64_t)len * 8;
  for (int i = 0; i < 8; i++) buf[pad - 1 - i] = (uint8_t)(bits >> (8 * i));
  if (generic) sha256_block_generic(h, buf, (intptr_t)pad); else rt_sha256_block(h, buf, (intptr_t)pad);
  for (int i = 0; i < 8; i++) for (int k = 0; k < 4; k++) out[4 * i + k] = (uint8_t)(h[i] >> (24 - 8 * k));
}

static void sha512(const uint8_t *msg, size_t len, uint8_t out[64]) {
  uint64_t h[8] = {0x6a09e667f3bcc908ull, 0xbb67ae8584caa73bull, 0x3c6ef372fe94f82bull, 0xa54ff53a5f1d36f1ull,
                   0x510e527fade682d1ull, 0x9b05688c2b3e6c1full, 0x1f83d9abfb41bd6bull, 0x5be0cd19137e2179ull};
  uint8_t buf[256];
  size_t full = len / 128 * 128;
  rt_sha512_block(h, msg, (intptr_t)full);
  size_t rem = len - full;
  memcpy(buf, msg + full, rem);
  buf[rem] = 0x80;
  size_t pad = rem < 112 ? 128 : 256;
  memset(buf + rem + 1, 0, pad - rem - 1);
  uint64_t bits = (uint64_t)len * 8;
  for (int i = 0; i < 8; i++) buf[pad - 1 - i] = (uint8_t)(bits >> (8 * i));
  rt_sha512_block(h, buf, (intptr_t)pad);
  for (int i = 0; i < 8; i++) for (int k = 0; k < 8; k++) out[8 * i + k] = (uint8_t)(h[i] >> (56 - 8 * k));
}

static void hex(const uint8_t *b, int n, char *o) {
  for (int i = 0; i < n; i++) { o[2 * i] = "0123456789abcdef"[b[i] >> 4]; o[2 * i + 1] = "0123456789abcdef"[b[i] & 15]; }
  o[2 * n] = 0;
}

void marmot_main(void) {
  uint8_t d[64];
  char hx[129];
  sha256((const uint8_t *)"abc", 3, d, 0);
  hex(d, 32, hx);
  CHECK(strcmp(hx, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") == 0);
  sha256((const uint8_t *)"", 0, d, 0);
  hex(d, 32, hx);
  CHECK(strcmp(hx, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855") == 0);
  const char *m2 = "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq";
  sha256((const uint8_t *)m2, strlen(m2), d, 0);
  hex(d, 32, hx);
  CHECK(strcmp(hx, "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1") == 0);
  sha512((const uint8_t *)"abc", 3, d);
  hex(d, 64, hx);
  CHECK(strcmp(hx, "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f") == 0);
  // MD5 known answers (RFC 1321 test suite), at an odd offset too.
  {
    static const char *const in[] = {"", "a", "abc", "message digest", "abcdefghijklmnopqrstuvwxyz",
                                     "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789",
                                     "12345678901234567890123456789012345678901234567890123456789012345678901234567890"};
    static const char *const want[] = {"d41d8cd98f00b204e9800998ecf8427e", "0cc175b9c0f1b6a831c399e269772661",
                                       "900150983cd24fb0d6963f7d28e17f72", "f96b697d7cb7938d525a2f31aaf161d0",
                                       "c3fcd3d76192e4007dfb496cca67e13b", "d174ab98d277d9f5a5611c2c9f419d9f",
                                       "57edf4a22be3c955ac49da2e2107b67a"};
    static uint8_t odd[100];
    for (int i = 0; i < 7; i++) {
      size_t len = strlen(in[i]);
      memcpy(odd + 1, in[i], len);
      md5(odd + 1, len, d);
      hex(d, 16, hx);
      CHECK(strcmp(hx, want[i]) == 0);
    }
  }
  // SHA-1 known answers (FIPS 180-2 examples), accelerated and portable.
  for (int g = 0; g < 2; g++) {
    sha1((const uint8_t *)"abc", 3, d, g);
    hex(d, 20, hx);
    CHECK(strcmp(hx, "a9993e364706816aba3e25717850c26c9cd0d89d") == 0);
    sha1((const uint8_t *)m2, strlen(m2), d, g);
    hex(d, 20, hx);
    CHECK(strcmp(hx, "84983e441c3bd26ebaae4aa1f95129e5e54670f1") == 0);
  }
  // Random lengths: accelerated vs portable.
  static uint8_t big[10000];
  uint64_t rs = 99;
  for (int i = 0; i < 10000; i++) { rs ^= rs << 13; rs ^= rs >> 7; rs ^= rs << 17; big[i] = (uint8_t)rs; }
  for (size_t len = 0; len < 10000; len += 1 + len / 7) {
    uint8_t a[20], b[20];
    sha1(big, len, a, 0);
    sha1(big, len, b, 1);
    CHECK(memcmp(a, b, 20) == 0);
  }
  // Odd and even block counts (the two-block path and its single tail).
  for (intptr_t nb = 0; nb < 9; nb++) {
    uint32_t x[5] = {1, 2, 3, 4, 5}, y[5] = {1, 2, 3, 4, 5};
    rt_sha1_block(x, big + 3, nb * 64 + 17);
    sha1_block_generic(y, big + 3, nb * 64 + 17);
    CHECK(memcmp(x, y, 20) == 0);
  }
  for (size_t len = 0; len < 10000; len += 1 + len / 7) {
    uint8_t a[32], b[32];
    sha256(big, len, a, 0);
    sha256(big, len, b, 1);
    CHECK(memcmp(a, b, 32) == 0);
  }
  for (intptr_t nb = 0; nb < 70; nb++) {
    uint64_t x[8], y[8];
    for (int i = 0; i < 8; i++) x[i] = y[i] = 0x0123456789abcdefull * (uint64_t)(i + 1);
    rt_sha512_block(x, big + nb, nb * 128);
    sha512_block_generic(y, big + nb, nb * 128);
    CHECK(memcmp(x, y, 64) == 0);
    // A partial block at the end is ignored.
    rt_sha512_block(x, big + nb, nb * 128 + 40);
    sha512_block_generic(y, big + nb, nb * 128 + 40);
    CHECK(memcmp(x, y, 64) == 0);
  }
  // CRC32 check values and incremental updates.
  CHECK(rt_crc32_update(0, (const uint8_t *)"123456789", 9, 0) == 0xCBF43926u);
  CHECK(rt_crc32_update(0, (const uint8_t *)"123456789", 9, 1) == 0xE3069283u);
  for (int kind = 0; kind < 2; kind++)
    for (intptr_t len = 0; len < 3000; len += 1 + len / 5) {
      uint32_t a = rt_crc32_update(0, big, len / 2, kind);
      a = rt_crc32_update(a, big + len / 2, len - len / 2, kind);
      CHECK(a == ~crc32_generic(~0u, big, len, kind));
    }
  // Every alignment and the lengths around the 16- and 64-byte fold steps.
  for (int kind = 0; kind < 2; kind++)
    for (int off = 0; off < 16; off++)
      for (intptr_t len = 0; len < 400; len++)
        CHECK(rt_crc32_update(0x5a5a5a5au, big + off, len, kind) == ~crc32_generic(~0x5a5a5a5au, big + off, len, kind));
  out("ok\n");
}
