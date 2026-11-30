// divconst_main.c: the functions of divconst.mlir against C division by volatile divisors
// (div and idiv), over edge dividends and random ones.
#include <stdint.h>
#include <stdio.h>
int64_t sdiv64_2(int64_t);
int64_t sdiv64_3(int64_t);
int64_t sdiv64_5(int64_t);
int64_t sdiv64_7(int64_t);
int64_t sdiv64_10(int64_t);
int64_t sdiv64_23(int64_t);
int64_t sdiv64_25(int64_t);
int64_t sdiv64_60(int64_t);
int64_t sdiv64_641(int64_t);
int64_t sdiv64_1000(int64_t);
int64_t sdiv64_65535(int64_t);
int64_t sdiv64_65536(int64_t);
int64_t sdiv64_2147483647(int64_t);
int64_t sdiv64_2147483648(int64_t);
int64_t sdiv64_2147483649(int64_t);
int64_t sdiv64_4294967297(int64_t);
int64_t sdiv64_4611686018427387904(int64_t);
int64_t sdiv64_4611686018427387907(int64_t);
int64_t sdiv64_9223372036854775807(int64_t);
uint64_t udiv64_2(uint64_t);
uint64_t udiv64_3(uint64_t);
uint64_t udiv64_5(uint64_t);
uint64_t udiv64_7(uint64_t);
uint64_t udiv64_10(uint64_t);
uint64_t udiv64_23(uint64_t);
uint64_t udiv64_25(uint64_t);
uint64_t udiv64_60(uint64_t);
uint64_t udiv64_641(uint64_t);
uint64_t udiv64_1000(uint64_t);
uint64_t udiv64_65535(uint64_t);
uint64_t udiv64_65536(uint64_t);
uint64_t udiv64_2147483647(uint64_t);
uint64_t udiv64_2147483648(uint64_t);
uint64_t udiv64_2147483649(uint64_t);
uint64_t udiv64_4294967297(uint64_t);
uint64_t udiv64_4611686018427387904(uint64_t);
uint64_t udiv64_4611686018427387907(uint64_t);
uint64_t udiv64_9223372036854775807(uint64_t);
uint64_t udiv64_9223372036854775813(uint64_t);
uint64_t udiv64_18446744073709551615(uint64_t);
uint64_t udiv64_9223372036854775808(uint64_t);
int64_t srem64_2(int64_t);
int64_t srem64_3(int64_t);
int64_t srem64_5(int64_t);
int64_t srem64_7(int64_t);
int64_t srem64_10(int64_t);
int64_t srem64_23(int64_t);
int64_t srem64_25(int64_t);
int64_t srem64_60(int64_t);
int64_t srem64_641(int64_t);
int64_t srem64_1000(int64_t);
int64_t srem64_65535(int64_t);
int64_t srem64_65536(int64_t);
int64_t srem64_2147483647(int64_t);
int64_t srem64_2147483648(int64_t);
int64_t srem64_2147483649(int64_t);
int64_t srem64_4294967297(int64_t);
int64_t srem64_4611686018427387904(int64_t);
int64_t srem64_4611686018427387907(int64_t);
int64_t srem64_9223372036854775807(int64_t);
uint64_t urem64_2(uint64_t);
uint64_t urem64_3(uint64_t);
uint64_t urem64_5(uint64_t);
uint64_t urem64_7(uint64_t);
uint64_t urem64_10(uint64_t);
uint64_t urem64_23(uint64_t);
uint64_t urem64_25(uint64_t);
uint64_t urem64_60(uint64_t);
uint64_t urem64_641(uint64_t);
uint64_t urem64_1000(uint64_t);
uint64_t urem64_65535(uint64_t);
uint64_t urem64_65536(uint64_t);
uint64_t urem64_2147483647(uint64_t);
uint64_t urem64_2147483648(uint64_t);
uint64_t urem64_2147483649(uint64_t);
uint64_t urem64_4294967297(uint64_t);
uint64_t urem64_4611686018427387904(uint64_t);
uint64_t urem64_4611686018427387907(uint64_t);
uint64_t urem64_9223372036854775807(uint64_t);
uint64_t urem64_9223372036854775813(uint64_t);
uint64_t urem64_18446744073709551615(uint64_t);
uint64_t urem64_9223372036854775808(uint64_t);
int32_t sdiv32_2(int32_t);
int32_t sdiv32_3(int32_t);
int32_t sdiv32_5(int32_t);
int32_t sdiv32_7(int32_t);
int32_t sdiv32_10(int32_t);
int32_t sdiv32_23(int32_t);
int32_t sdiv32_60(int32_t);
int32_t sdiv32_641(int32_t);
int32_t sdiv32_65536(int32_t);
int32_t sdiv32_2147483647(int32_t);
uint32_t udiv32_2(uint32_t);
uint32_t udiv32_3(uint32_t);
uint32_t udiv32_5(uint32_t);
uint32_t udiv32_7(uint32_t);
uint32_t udiv32_10(uint32_t);
uint32_t udiv32_23(uint32_t);
uint32_t udiv32_60(uint32_t);
uint32_t udiv32_641(uint32_t);
uint32_t udiv32_65536(uint32_t);
uint32_t udiv32_2147483647(uint32_t);
uint32_t udiv32_2147483649(uint32_t);
uint32_t udiv32_4294967295(uint32_t);
int32_t srem32_2(int32_t);
int32_t srem32_3(int32_t);
int32_t srem32_5(int32_t);
int32_t srem32_7(int32_t);
int32_t srem32_10(int32_t);
int32_t srem32_23(int32_t);
int32_t srem32_60(int32_t);
int32_t srem32_641(int32_t);
int32_t srem32_65536(int32_t);
int32_t srem32_2147483647(int32_t);
uint32_t urem32_2(uint32_t);
uint32_t urem32_3(uint32_t);
uint32_t urem32_5(uint32_t);
uint32_t urem32_7(uint32_t);
uint32_t urem32_10(uint32_t);
uint32_t urem32_23(uint32_t);
uint32_t urem32_60(uint32_t);
uint32_t urem32_641(uint32_t);
uint32_t urem32_65536(uint32_t);
uint32_t urem32_2147483647(uint32_t);
uint32_t urem32_2147483649(uint32_t);
uint32_t urem32_4294967295(uint32_t);
int16_t sdiv16_2(int16_t);
int16_t sdiv16_3(int16_t);
int16_t sdiv16_7(int16_t);
int16_t sdiv16_10(int16_t);
int16_t sdiv16_100(int16_t);
int16_t sdiv16_16384(int16_t);
int16_t sdiv16_32767(int16_t);
uint16_t udiv16_2(uint16_t);
uint16_t udiv16_3(uint16_t);
uint16_t udiv16_7(uint16_t);
uint16_t udiv16_10(uint16_t);
uint16_t udiv16_100(uint16_t);
uint16_t udiv16_16384(uint16_t);
uint16_t udiv16_32767(uint16_t);
uint16_t udiv16_40000(uint16_t);
uint16_t udiv16_65535(uint16_t);
int16_t srem16_2(int16_t);
int16_t srem16_3(int16_t);
int16_t srem16_7(int16_t);
int16_t srem16_10(int16_t);
int16_t srem16_100(int16_t);
int16_t srem16_16384(int16_t);
int16_t srem16_32767(int16_t);
uint16_t urem16_2(uint16_t);
uint16_t urem16_3(uint16_t);
uint16_t urem16_7(uint16_t);
uint16_t urem16_10(uint16_t);
uint16_t urem16_100(uint16_t);
uint16_t urem16_16384(uint16_t);
uint16_t urem16_32767(uint16_t);
uint16_t urem16_40000(uint16_t);
uint16_t urem16_65535(uint16_t);
int8_t sdiv8_2(int8_t);
int8_t sdiv8_3(int8_t);
int8_t sdiv8_7(int8_t);
int8_t sdiv8_10(int8_t);
int8_t sdiv8_100(int8_t);
int8_t sdiv8_127(int8_t);
uint8_t udiv8_2(uint8_t);
uint8_t udiv8_3(uint8_t);
uint8_t udiv8_7(uint8_t);
uint8_t udiv8_10(uint8_t);
uint8_t udiv8_100(uint8_t);
uint8_t udiv8_127(uint8_t);
uint8_t udiv8_200(uint8_t);
uint8_t udiv8_255(uint8_t);
int8_t srem8_2(int8_t);
int8_t srem8_3(int8_t);
int8_t srem8_7(int8_t);
int8_t srem8_10(int8_t);
int8_t srem8_100(int8_t);
int8_t srem8_127(int8_t);
uint8_t urem8_2(uint8_t);
uint8_t urem8_3(uint8_t);
uint8_t urem8_7(uint8_t);
uint8_t urem8_10(uint8_t);
uint8_t urem8_100(uint8_t);
uint8_t urem8_127(uint8_t);
uint8_t urem8_200(uint8_t);
uint8_t urem8_255(uint8_t);
static uint64_t rnd = 88172645463325252ull;
static uint64_t next(void) { rnd ^= rnd << 13; rnd ^= rnd >> 7; rnd ^= rnd << 17; return rnd; }
static int bad;
static const uint64_t edge[] = {0, 1, 2, 3, ~0ull, ~0ull - 1, 1ull << 63, (1ull << 63) - 1, (1ull << 63) + 1, 0x80, 0x7f, 0xff, 0x8000, 0x7fff,
  0xffff, 0x80000000u, 0x7fffffff, 0xffffffffu, 0xffffffffffffff80ull, 0xffffffffffff8000ull, 0xffffffff80000000ull, 1000000007, 641, 6700417};
static void chk_int8(const char *name, int8_t (*f)(int8_t), int8_t d, int rem) {
  volatile int8_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    int8_t xs[3] = {(int8_t)r, (int8_t)(r + d), (int8_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      int8_t x = xs[k];
      int8_t want = rem ? (int8_t)(x % vd) : (int8_t)(x / vd);
      int8_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_uint8(const char *name, uint8_t (*f)(uint8_t), uint8_t d, int rem) {
  volatile uint8_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    uint8_t xs[3] = {(uint8_t)r, (uint8_t)(r + d), (uint8_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      uint8_t x = xs[k];
      uint8_t want = rem ? (uint8_t)(x % vd) : (uint8_t)(x / vd);
      uint8_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_int16(const char *name, int16_t (*f)(int16_t), int16_t d, int rem) {
  volatile int16_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    int16_t xs[3] = {(int16_t)r, (int16_t)(r + d), (int16_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      int16_t x = xs[k];
      int16_t want = rem ? (int16_t)(x % vd) : (int16_t)(x / vd);
      int16_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_uint16(const char *name, uint16_t (*f)(uint16_t), uint16_t d, int rem) {
  volatile uint16_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    uint16_t xs[3] = {(uint16_t)r, (uint16_t)(r + d), (uint16_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      uint16_t x = xs[k];
      uint16_t want = rem ? (uint16_t)(x % vd) : (uint16_t)(x / vd);
      uint16_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_int32(const char *name, int32_t (*f)(int32_t), int32_t d, int rem) {
  volatile int32_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    int32_t xs[3] = {(int32_t)r, (int32_t)(r + d), (int32_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      int32_t x = xs[k];
      int32_t want = rem ? (int32_t)(x % vd) : (int32_t)(x / vd);
      int32_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_uint32(const char *name, uint32_t (*f)(uint32_t), uint32_t d, int rem) {
  volatile uint32_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    uint32_t xs[3] = {(uint32_t)r, (uint32_t)(r + d), (uint32_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      uint32_t x = xs[k];
      uint32_t want = rem ? (uint32_t)(x % vd) : (uint32_t)(x / vd);
      uint32_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_int64(const char *name, int64_t (*f)(int64_t), int64_t d, int rem) {
  volatile int64_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    int64_t xs[3] = {(int64_t)r, (int64_t)(r + d), (int64_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      int64_t x = xs[k];
      int64_t want = rem ? (int64_t)(x % vd) : (int64_t)(x / vd);
      int64_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
static void chk_uint64(const char *name, uint64_t (*f)(uint64_t), uint64_t d, int rem) {
  volatile uint64_t vd = d;
  for (int i = 0; i < (int)(sizeof edge / sizeof edge[0]) + 4000; i++) {
    uint64_t r = i < (int)(sizeof edge / sizeof edge[0]) ? edge[i] : next() >> (next() % 64);
    uint64_t xs[3] = {(uint64_t)r, (uint64_t)(r + d), (uint64_t)(r - d)};
    for (int k = 0; k < 3; k++) {
      uint64_t x = xs[k];
      uint64_t want = rem ? (uint64_t)(x % vd) : (uint64_t)(x / vd);
      uint64_t got = f(x);
      if (got != want) { if (bad++ < 10) printf("%s(%lld) = %lld, want %lld\n", name, (long long)x, (long long)got, (long long)want); }
    }
  }
}
int main(void) {
  chk_int64("sdiv64_2", sdiv64_2, (int64_t)2ull, 0);
  chk_int64("sdiv64_3", sdiv64_3, (int64_t)3ull, 0);
  chk_int64("sdiv64_5", sdiv64_5, (int64_t)5ull, 0);
  chk_int64("sdiv64_7", sdiv64_7, (int64_t)7ull, 0);
  chk_int64("sdiv64_10", sdiv64_10, (int64_t)10ull, 0);
  chk_int64("sdiv64_23", sdiv64_23, (int64_t)23ull, 0);
  chk_int64("sdiv64_25", sdiv64_25, (int64_t)25ull, 0);
  chk_int64("sdiv64_60", sdiv64_60, (int64_t)60ull, 0);
  chk_int64("sdiv64_641", sdiv64_641, (int64_t)641ull, 0);
  chk_int64("sdiv64_1000", sdiv64_1000, (int64_t)1000ull, 0);
  chk_int64("sdiv64_65535", sdiv64_65535, (int64_t)65535ull, 0);
  chk_int64("sdiv64_65536", sdiv64_65536, (int64_t)65536ull, 0);
  chk_int64("sdiv64_2147483647", sdiv64_2147483647, (int64_t)2147483647ull, 0);
  chk_int64("sdiv64_2147483648", sdiv64_2147483648, (int64_t)2147483648ull, 0);
  chk_int64("sdiv64_2147483649", sdiv64_2147483649, (int64_t)2147483649ull, 0);
  chk_int64("sdiv64_4294967297", sdiv64_4294967297, (int64_t)4294967297ull, 0);
  chk_int64("sdiv64_4611686018427387904", sdiv64_4611686018427387904, (int64_t)4611686018427387904ull, 0);
  chk_int64("sdiv64_4611686018427387907", sdiv64_4611686018427387907, (int64_t)4611686018427387907ull, 0);
  chk_int64("sdiv64_9223372036854775807", sdiv64_9223372036854775807, (int64_t)9223372036854775807ull, 0);
  chk_uint64("udiv64_2", udiv64_2, (uint64_t)2ull, 0);
  chk_uint64("udiv64_3", udiv64_3, (uint64_t)3ull, 0);
  chk_uint64("udiv64_5", udiv64_5, (uint64_t)5ull, 0);
  chk_uint64("udiv64_7", udiv64_7, (uint64_t)7ull, 0);
  chk_uint64("udiv64_10", udiv64_10, (uint64_t)10ull, 0);
  chk_uint64("udiv64_23", udiv64_23, (uint64_t)23ull, 0);
  chk_uint64("udiv64_25", udiv64_25, (uint64_t)25ull, 0);
  chk_uint64("udiv64_60", udiv64_60, (uint64_t)60ull, 0);
  chk_uint64("udiv64_641", udiv64_641, (uint64_t)641ull, 0);
  chk_uint64("udiv64_1000", udiv64_1000, (uint64_t)1000ull, 0);
  chk_uint64("udiv64_65535", udiv64_65535, (uint64_t)65535ull, 0);
  chk_uint64("udiv64_65536", udiv64_65536, (uint64_t)65536ull, 0);
  chk_uint64("udiv64_2147483647", udiv64_2147483647, (uint64_t)2147483647ull, 0);
  chk_uint64("udiv64_2147483648", udiv64_2147483648, (uint64_t)2147483648ull, 0);
  chk_uint64("udiv64_2147483649", udiv64_2147483649, (uint64_t)2147483649ull, 0);
  chk_uint64("udiv64_4294967297", udiv64_4294967297, (uint64_t)4294967297ull, 0);
  chk_uint64("udiv64_4611686018427387904", udiv64_4611686018427387904, (uint64_t)4611686018427387904ull, 0);
  chk_uint64("udiv64_4611686018427387907", udiv64_4611686018427387907, (uint64_t)4611686018427387907ull, 0);
  chk_uint64("udiv64_9223372036854775807", udiv64_9223372036854775807, (uint64_t)9223372036854775807ull, 0);
  chk_uint64("udiv64_9223372036854775813", udiv64_9223372036854775813, (uint64_t)9223372036854775813ull, 0);
  chk_uint64("udiv64_18446744073709551615", udiv64_18446744073709551615, (uint64_t)18446744073709551615ull, 0);
  chk_uint64("udiv64_9223372036854775808", udiv64_9223372036854775808, (uint64_t)9223372036854775808ull, 0);
  chk_int64("srem64_2", srem64_2, (int64_t)2ull, 1);
  chk_int64("srem64_3", srem64_3, (int64_t)3ull, 1);
  chk_int64("srem64_5", srem64_5, (int64_t)5ull, 1);
  chk_int64("srem64_7", srem64_7, (int64_t)7ull, 1);
  chk_int64("srem64_10", srem64_10, (int64_t)10ull, 1);
  chk_int64("srem64_23", srem64_23, (int64_t)23ull, 1);
  chk_int64("srem64_25", srem64_25, (int64_t)25ull, 1);
  chk_int64("srem64_60", srem64_60, (int64_t)60ull, 1);
  chk_int64("srem64_641", srem64_641, (int64_t)641ull, 1);
  chk_int64("srem64_1000", srem64_1000, (int64_t)1000ull, 1);
  chk_int64("srem64_65535", srem64_65535, (int64_t)65535ull, 1);
  chk_int64("srem64_65536", srem64_65536, (int64_t)65536ull, 1);
  chk_int64("srem64_2147483647", srem64_2147483647, (int64_t)2147483647ull, 1);
  chk_int64("srem64_2147483648", srem64_2147483648, (int64_t)2147483648ull, 1);
  chk_int64("srem64_2147483649", srem64_2147483649, (int64_t)2147483649ull, 1);
  chk_int64("srem64_4294967297", srem64_4294967297, (int64_t)4294967297ull, 1);
  chk_int64("srem64_4611686018427387904", srem64_4611686018427387904, (int64_t)4611686018427387904ull, 1);
  chk_int64("srem64_4611686018427387907", srem64_4611686018427387907, (int64_t)4611686018427387907ull, 1);
  chk_int64("srem64_9223372036854775807", srem64_9223372036854775807, (int64_t)9223372036854775807ull, 1);
  chk_uint64("urem64_2", urem64_2, (uint64_t)2ull, 1);
  chk_uint64("urem64_3", urem64_3, (uint64_t)3ull, 1);
  chk_uint64("urem64_5", urem64_5, (uint64_t)5ull, 1);
  chk_uint64("urem64_7", urem64_7, (uint64_t)7ull, 1);
  chk_uint64("urem64_10", urem64_10, (uint64_t)10ull, 1);
  chk_uint64("urem64_23", urem64_23, (uint64_t)23ull, 1);
  chk_uint64("urem64_25", urem64_25, (uint64_t)25ull, 1);
  chk_uint64("urem64_60", urem64_60, (uint64_t)60ull, 1);
  chk_uint64("urem64_641", urem64_641, (uint64_t)641ull, 1);
  chk_uint64("urem64_1000", urem64_1000, (uint64_t)1000ull, 1);
  chk_uint64("urem64_65535", urem64_65535, (uint64_t)65535ull, 1);
  chk_uint64("urem64_65536", urem64_65536, (uint64_t)65536ull, 1);
  chk_uint64("urem64_2147483647", urem64_2147483647, (uint64_t)2147483647ull, 1);
  chk_uint64("urem64_2147483648", urem64_2147483648, (uint64_t)2147483648ull, 1);
  chk_uint64("urem64_2147483649", urem64_2147483649, (uint64_t)2147483649ull, 1);
  chk_uint64("urem64_4294967297", urem64_4294967297, (uint64_t)4294967297ull, 1);
  chk_uint64("urem64_4611686018427387904", urem64_4611686018427387904, (uint64_t)4611686018427387904ull, 1);
  chk_uint64("urem64_4611686018427387907", urem64_4611686018427387907, (uint64_t)4611686018427387907ull, 1);
  chk_uint64("urem64_9223372036854775807", urem64_9223372036854775807, (uint64_t)9223372036854775807ull, 1);
  chk_uint64("urem64_9223372036854775813", urem64_9223372036854775813, (uint64_t)9223372036854775813ull, 1);
  chk_uint64("urem64_18446744073709551615", urem64_18446744073709551615, (uint64_t)18446744073709551615ull, 1);
  chk_uint64("urem64_9223372036854775808", urem64_9223372036854775808, (uint64_t)9223372036854775808ull, 1);
  chk_int32("sdiv32_2", sdiv32_2, (int32_t)2u, 0);
  chk_int32("sdiv32_3", sdiv32_3, (int32_t)3u, 0);
  chk_int32("sdiv32_5", sdiv32_5, (int32_t)5u, 0);
  chk_int32("sdiv32_7", sdiv32_7, (int32_t)7u, 0);
  chk_int32("sdiv32_10", sdiv32_10, (int32_t)10u, 0);
  chk_int32("sdiv32_23", sdiv32_23, (int32_t)23u, 0);
  chk_int32("sdiv32_60", sdiv32_60, (int32_t)60u, 0);
  chk_int32("sdiv32_641", sdiv32_641, (int32_t)641u, 0);
  chk_int32("sdiv32_65536", sdiv32_65536, (int32_t)65536u, 0);
  chk_int32("sdiv32_2147483647", sdiv32_2147483647, (int32_t)2147483647u, 0);
  chk_uint32("udiv32_2", udiv32_2, (uint32_t)2u, 0);
  chk_uint32("udiv32_3", udiv32_3, (uint32_t)3u, 0);
  chk_uint32("udiv32_5", udiv32_5, (uint32_t)5u, 0);
  chk_uint32("udiv32_7", udiv32_7, (uint32_t)7u, 0);
  chk_uint32("udiv32_10", udiv32_10, (uint32_t)10u, 0);
  chk_uint32("udiv32_23", udiv32_23, (uint32_t)23u, 0);
  chk_uint32("udiv32_60", udiv32_60, (uint32_t)60u, 0);
  chk_uint32("udiv32_641", udiv32_641, (uint32_t)641u, 0);
  chk_uint32("udiv32_65536", udiv32_65536, (uint32_t)65536u, 0);
  chk_uint32("udiv32_2147483647", udiv32_2147483647, (uint32_t)2147483647u, 0);
  chk_uint32("udiv32_2147483649", udiv32_2147483649, (uint32_t)2147483649u, 0);
  chk_uint32("udiv32_4294967295", udiv32_4294967295, (uint32_t)4294967295u, 0);
  chk_int32("srem32_2", srem32_2, (int32_t)2u, 1);
  chk_int32("srem32_3", srem32_3, (int32_t)3u, 1);
  chk_int32("srem32_5", srem32_5, (int32_t)5u, 1);
  chk_int32("srem32_7", srem32_7, (int32_t)7u, 1);
  chk_int32("srem32_10", srem32_10, (int32_t)10u, 1);
  chk_int32("srem32_23", srem32_23, (int32_t)23u, 1);
  chk_int32("srem32_60", srem32_60, (int32_t)60u, 1);
  chk_int32("srem32_641", srem32_641, (int32_t)641u, 1);
  chk_int32("srem32_65536", srem32_65536, (int32_t)65536u, 1);
  chk_int32("srem32_2147483647", srem32_2147483647, (int32_t)2147483647u, 1);
  chk_uint32("urem32_2", urem32_2, (uint32_t)2u, 1);
  chk_uint32("urem32_3", urem32_3, (uint32_t)3u, 1);
  chk_uint32("urem32_5", urem32_5, (uint32_t)5u, 1);
  chk_uint32("urem32_7", urem32_7, (uint32_t)7u, 1);
  chk_uint32("urem32_10", urem32_10, (uint32_t)10u, 1);
  chk_uint32("urem32_23", urem32_23, (uint32_t)23u, 1);
  chk_uint32("urem32_60", urem32_60, (uint32_t)60u, 1);
  chk_uint32("urem32_641", urem32_641, (uint32_t)641u, 1);
  chk_uint32("urem32_65536", urem32_65536, (uint32_t)65536u, 1);
  chk_uint32("urem32_2147483647", urem32_2147483647, (uint32_t)2147483647u, 1);
  chk_uint32("urem32_2147483649", urem32_2147483649, (uint32_t)2147483649u, 1);
  chk_uint32("urem32_4294967295", urem32_4294967295, (uint32_t)4294967295u, 1);
  chk_int16("sdiv16_2", sdiv16_2, (int16_t)2u, 0);
  chk_int16("sdiv16_3", sdiv16_3, (int16_t)3u, 0);
  chk_int16("sdiv16_7", sdiv16_7, (int16_t)7u, 0);
  chk_int16("sdiv16_10", sdiv16_10, (int16_t)10u, 0);
  chk_int16("sdiv16_100", sdiv16_100, (int16_t)100u, 0);
  chk_int16("sdiv16_16384", sdiv16_16384, (int16_t)16384u, 0);
  chk_int16("sdiv16_32767", sdiv16_32767, (int16_t)32767u, 0);
  chk_uint16("udiv16_2", udiv16_2, (uint16_t)2u, 0);
  chk_uint16("udiv16_3", udiv16_3, (uint16_t)3u, 0);
  chk_uint16("udiv16_7", udiv16_7, (uint16_t)7u, 0);
  chk_uint16("udiv16_10", udiv16_10, (uint16_t)10u, 0);
  chk_uint16("udiv16_100", udiv16_100, (uint16_t)100u, 0);
  chk_uint16("udiv16_16384", udiv16_16384, (uint16_t)16384u, 0);
  chk_uint16("udiv16_32767", udiv16_32767, (uint16_t)32767u, 0);
  chk_uint16("udiv16_40000", udiv16_40000, (uint16_t)40000u, 0);
  chk_uint16("udiv16_65535", udiv16_65535, (uint16_t)65535u, 0);
  chk_int16("srem16_2", srem16_2, (int16_t)2u, 1);
  chk_int16("srem16_3", srem16_3, (int16_t)3u, 1);
  chk_int16("srem16_7", srem16_7, (int16_t)7u, 1);
  chk_int16("srem16_10", srem16_10, (int16_t)10u, 1);
  chk_int16("srem16_100", srem16_100, (int16_t)100u, 1);
  chk_int16("srem16_16384", srem16_16384, (int16_t)16384u, 1);
  chk_int16("srem16_32767", srem16_32767, (int16_t)32767u, 1);
  chk_uint16("urem16_2", urem16_2, (uint16_t)2u, 1);
  chk_uint16("urem16_3", urem16_3, (uint16_t)3u, 1);
  chk_uint16("urem16_7", urem16_7, (uint16_t)7u, 1);
  chk_uint16("urem16_10", urem16_10, (uint16_t)10u, 1);
  chk_uint16("urem16_100", urem16_100, (uint16_t)100u, 1);
  chk_uint16("urem16_16384", urem16_16384, (uint16_t)16384u, 1);
  chk_uint16("urem16_32767", urem16_32767, (uint16_t)32767u, 1);
  chk_uint16("urem16_40000", urem16_40000, (uint16_t)40000u, 1);
  chk_uint16("urem16_65535", urem16_65535, (uint16_t)65535u, 1);
  chk_int8("sdiv8_2", sdiv8_2, (int8_t)2u, 0);
  chk_int8("sdiv8_3", sdiv8_3, (int8_t)3u, 0);
  chk_int8("sdiv8_7", sdiv8_7, (int8_t)7u, 0);
  chk_int8("sdiv8_10", sdiv8_10, (int8_t)10u, 0);
  chk_int8("sdiv8_100", sdiv8_100, (int8_t)100u, 0);
  chk_int8("sdiv8_127", sdiv8_127, (int8_t)127u, 0);
  chk_uint8("udiv8_2", udiv8_2, (uint8_t)2u, 0);
  chk_uint8("udiv8_3", udiv8_3, (uint8_t)3u, 0);
  chk_uint8("udiv8_7", udiv8_7, (uint8_t)7u, 0);
  chk_uint8("udiv8_10", udiv8_10, (uint8_t)10u, 0);
  chk_uint8("udiv8_100", udiv8_100, (uint8_t)100u, 0);
  chk_uint8("udiv8_127", udiv8_127, (uint8_t)127u, 0);
  chk_uint8("udiv8_200", udiv8_200, (uint8_t)200u, 0);
  chk_uint8("udiv8_255", udiv8_255, (uint8_t)255u, 0);
  chk_int8("srem8_2", srem8_2, (int8_t)2u, 1);
  chk_int8("srem8_3", srem8_3, (int8_t)3u, 1);
  chk_int8("srem8_7", srem8_7, (int8_t)7u, 1);
  chk_int8("srem8_10", srem8_10, (int8_t)10u, 1);
  chk_int8("srem8_100", srem8_100, (int8_t)100u, 1);
  chk_int8("srem8_127", srem8_127, (int8_t)127u, 1);
  chk_uint8("urem8_2", urem8_2, (uint8_t)2u, 1);
  chk_uint8("urem8_3", urem8_3, (uint8_t)3u, 1);
  chk_uint8("urem8_7", urem8_7, (uint8_t)7u, 1);
  chk_uint8("urem8_10", urem8_10, (uint8_t)10u, 1);
  chk_uint8("urem8_100", urem8_100, (uint8_t)100u, 1);
  chk_uint8("urem8_127", urem8_127, (uint8_t)127u, 1);
  chk_uint8("urem8_200", urem8_200, (uint8_t)200u, 1);
  chk_uint8("urem8_255", urem8_255, (uint8_t)255u, 1);
  printf("divconst: 186 functions, %d bad\n", bad);
  return bad != 0;
}
