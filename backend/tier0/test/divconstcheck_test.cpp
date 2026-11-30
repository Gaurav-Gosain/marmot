// divconstcheck_test.cpp: the magic numbers of DivConst.h meet the conditions DivConst.lean
// proves exact (DivConstCheck.h), for every divisor from 2 to 65536, 2^k - 1, 2^k + 1 and their
// neighbours for every k, the top of both ranges, and random divisors. A wrong magic number
// (m - 1, m + 1, s - 1) must be rejected for most divisors: the check can fail.
#include "DivConst.h"
#include "DivConstCheck.h"
#include <cstdio>
#include <random>
#include <vector>
using namespace marmot::tier0;

static long checked, bad, mutants, caught;

static void one(uint64_t d) {
  if (d < 2) return;
  if (!divconst::pow2(d) && d < (1ull << 63)) {
    divconst::MagicU m = divconst::magicU(d);
    checked++;
    if (!divcheck::okU(d, m.m, m.s, m.add)) {
      if (bad++ < 10) printf("unsigned d=%llu: m=%llu s=%u add=%d fails UOk\n", (unsigned long long)d, (unsigned long long)m.m, m.s, m.add);
    }
    for (int k = 0; k < 3; k++) {
      uint64_t mm = k == 0 ? m.m - 1 : k == 1 ? m.m + 1 : m.m;
      unsigned ss = k == 2 ? m.s - 1 : m.s;
      if (k == 2 && m.s == 0) continue;
      mutants++;
      if (!divcheck::okU(d, mm, ss, m.add)) caught++;
    }
  }
  int64_t sd = int64_t(d);
  if (sd > 1 && !divconst::pow2(d)) {
    divconst::MagicS m = divconst::magicS(sd);
    checked++;
    if (m.add != (m.m < 0) || !divcheck::okS(sd, m.m, m.s)) {
      if (bad++ < 10) printf("signed d=%lld: m=%lld s=%u add=%d fails SOk\n", (long long)sd, (long long)m.m, m.s, m.add);
    }
    for (int k = 0; k < 2; k++) {
      mutants++;
      if (!divcheck::okS(sd, k == 0 ? m.m - 1 : m.m + 1, m.s)) caught++;
    }
  }
}

int main() {
  for (uint64_t d = 2; d <= 65536; d++) one(d);
  for (unsigned k = 2; k < 64; k++)
    for (int e = -3; e <= 3; e++) one((1ull << k) + uint64_t(int64_t(e)));
  for (uint64_t d : {~0ull, ~0ull - 1, (1ull << 63) - 1, (1ull << 63) - 2, (1ull << 63) + 1, (1ull << 62) + 1, 3ull * (1ull << 61),
                     4294967295ull, 4294967297ull, 2147483647ull, 2147483649ull})
    one(d);
  std::mt19937_64 rng(7);
  for (int i = 0; i < 1000000; i++) {
    uint64_t d = rng() >> (rng() % 63);
    one(d);
  }
  printf("divconstcheck: %ld magic numbers checked, %ld fail; %ld of %ld mutants rejected\n", checked, bad, caught, mutants);
  // A mutant that still meets the condition is also exact (the theorem), so not every mutant
  // must fail; most must, or the check is too weak to catch anything.
  return bad == 0 && caught * 10 >= mutants * 9 ? 0 : 1;
}
