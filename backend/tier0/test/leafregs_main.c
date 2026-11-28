#include <stdint.h>
#include <stdio.h>
int64_t rot(int64_t, int64_t, int64_t, int64_t, int64_t, int64_t); int64_t many(int64_t, int64_t);
int64_t unused(int64_t, int64_t, int64_t, int64_t, int64_t, int64_t); int64_t five(int64_t *, int64_t);
uint8_t fshl8(uint8_t, uint8_t, uint8_t); uint16_t fshr16(uint16_t, uint16_t, uint16_t); uint32_t fshl32(uint32_t, uint32_t, uint32_t);
uint32_t fshl24(uint32_t, uint32_t, uint32_t);
static uint64_t fl(uint64_t a, uint64_t b, uint64_t c, unsigned w) {
  uint64_t m = w == 64 ? ~0ull : (1ull << w) - 1;
  a &= m; b &= m; c = (c & m) % w;
  if (c == 0) return a;
  return ((a << c) | (b >> (w - c))) & m;
}
static uint64_t fr(uint64_t a, uint64_t b, uint64_t c, unsigned w) {
  uint64_t m = (1ull << w) - 1;
  a &= m; b &= m; c = (c & m) % w;
  if (c == 0) return b;
  return ((b >> c) | (a << (w - c))) & m;
}
int main(void) {
  int bad = 0;
  for (int64_t n = 0; n < 20; n++) {
    int64_t x = 1, y = 2, z = 3, u = 4, v = 5;
    for (int64_t i = 0; i < n; i++) { int64_t t = x; x = y; y = z; z = t; t = u; u = v; v = t; }
    int64_t want = x + 10 * y + 100 * z + 1000 * u + 10000 * v;
    if (rot(n, 1, 2, 3, 4, 5) != want) { printf("rot(%lld) = %lld, want %lld\n", (long long)n, (long long)rot(n, 1, 2, 3, 4, 5), (long long)want); bad = 1; }
    int64_t d[12], s = 3 + n;
    d[0] = s; d[1] = s + 1;
    for (int k = 2; k < 12; k++) d[k] = s * k;
    for (int64_t i = 0; i < n; i++) { int64_t t = d[0]; for (int k = 0; k < 11; k++) d[k] = d[k + 1]; d[11] = t; }
    int64_t wm = ((((((d[0] * 13 + d[1]) * 13) + d[2]) * 13) + d[5]) * 13) + d[11];
    if (many(n, s) != wm) { printf("many(%lld) = %lld, want %lld\n", (long long)n, (long long)many(n, s), (long long)wm); bad = 1; }
  }
  if (unused(3, 99, 98, 5, 97, 96) != 26) { printf("unused: %lld\n", (long long)unused(3, 99, 98, 5, 97, 96)); bad = 1; }
  int64_t arr[10], w5 = 0;
  for (int i = 0; i < 10; i++) { arr[i] = i * i - 3; w5 += arr[i] * 7; }
  if (five(arr, 7) != w5) { printf("five: %lld want %lld\n", (long long)five(arr, 7), (long long)w5); bad = 1; }
  for (uint64_t a = 0; a < 300; a += 7)
    for (uint64_t c = 0; c < 70; c++) {
      uint64_t b = a * 2654435761u + c;
      if (fshl8(a, b, c) != (uint8_t)fl(a, b, c, 8)) { printf("fshl8 %llu %llu %llu\n", (unsigned long long)a, (unsigned long long)b, (unsigned long long)c); bad = 1; }
      if (fshr16(a * 977, b, c) != (uint16_t)fr(a * 977, b, c, 16)) { printf("fshr16 %llu\n", (unsigned long long)c); bad = 1; }
      if (fshl32(a * 0x9e3779b9u, b, c) != (uint32_t)fl(a * 0x9e3779b9u, b, c, 32)) { printf("fshl32 %llu\n", (unsigned long long)c); bad = 1; }
      if ((fshl24(a * 40503, b, c) & 0xffffff) != (uint32_t)fl(a * 40503, b, c, 24)) { printf("fshl24 %llu: %x want %x\n", (unsigned long long)c, fshl24(a * 40503, b, c) & 0xffffff, (uint32_t)fl(a * 40503, b, c, 24)); bad = 1; }
    }
  return bad;
}
