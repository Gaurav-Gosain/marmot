// divconst_test.cpp: the models of the division-by-constant sequences
// (DivConst.h, the steps MirX64 emits with MARMOT_TIER0_DIVCONST=1) against
// the hardware divide (div and idiv through volatile divisors), for every
// divisor from 2 to 65536 with edge dividends, for random 64-bit pairs, and
// for divisors near 2^31, 2^32, 2^62 and 2^63.
#include "DivConst.h"
#include <cstdio>
#include <initializer_list>
#include <random>
#include <vector>
using namespace marmot::tier0::divconst;

static volatile uint64_t vdu;
static volatile int64_t vds;
static long checks, bad;

static void one(uint64_t x, uint64_t d) {
  vdu = d;
  uint64_t qu = x / vdu, ru = x % vdu;
  if (udiv(x, d) != qu || urem(x, d) != ru) {
    if (bad++ < 10) printf("unsigned %llu / %llu: %llu r %llu, want %llu r %llu\n", (unsigned long long)x, (unsigned long long)d,
                           (unsigned long long)udiv(x, d), (unsigned long long)urem(x, d), (unsigned long long)qu, (unsigned long long)ru);
  }
  checks++;
  if (int64_t(d) > 1) {
    int64_t sx = int64_t(x), sd = int64_t(d);
    vds = sd;
    int64_t qs = sx / vds, rs = sx % vds;
    if (sdiv(sx, sd) != qs || srem(sx, sd) != rs) {
      if (bad++ < 10) printf("signed %lld / %lld: %lld r %lld, want %lld r %lld\n", (long long)sx, (long long)sd,
                             (long long)sdiv(sx, sd), (long long)srem(sx, sd), (long long)qs, (long long)rs);
    }
    checks++;
  }
}

static void edges(uint64_t d, std::vector<uint64_t> &xs) {
  xs.clear();
  const uint64_t mn = 1ull << 63, mx = mn - 1;
  for (uint64_t v : std::initializer_list<uint64_t>{0ull, 1ull, ~0ull, mn, mx, mn + 1, mx - 1, d, d - 1, d + 1, 0 - d, 1 - d, ~d, 2 * d, 2 * d - 1,
                     uint64_t(int64_t(-128)), uint64_t(int64_t(-32768)), 127ull, 32767ull, 255ull, 65535ull,
                     uint64_t(int64_t(-2147483647 - 1)), 2147483647ull, 4294967295ull})
    xs.push_back(v);
  // Multiples of d and their neighbours near the top of both ranges.
  for (uint64_t base : std::initializer_list<uint64_t>{mx / d * d, ~0ull / d * d, (mn / d) * d})
    for (int k = -2; k <= 2; k++) xs.push_back(base + uint64_t(int64_t(k)));
  for (uint64_t base : std::initializer_list<uint64_t>{mx / d * d, (mn / d) * d})
    for (int k = -2; k <= 2; k++) xs.push_back(0 - base + uint64_t(int64_t(k)));
}

int main() {
  std::vector<uint64_t> xs;
  for (uint64_t d = 2; d <= 65536; d++) {
    edges(d, xs);
    for (uint64_t x : xs) one(x, d);
  }
  std::mt19937_64 rng(1);
  std::vector<uint64_t> ds;
  for (unsigned k = 2; k < 64; k++)
    for (int e = -3; e <= 3; e++) ds.push_back((1ull << k) + uint64_t(int64_t(e)));
  for (uint64_t d : ds) {
    if (d < 2) continue;
    edges(d, xs);
    for (uint64_t x : xs) one(x, d);
    for (int i = 0; i < 2000; i++) one(rng(), d);
  }
  for (int i = 0; i < 2000000; i++) {
    uint64_t d = rng() >> (rng() % 64);
    if (d < 2) continue;
    one(rng(), d);
    one(rng() >> (rng() % 64), d);
  }
  printf("divconst: %ld checks, %ld bad\n", checks, bad);
  return bad != 0;
}
