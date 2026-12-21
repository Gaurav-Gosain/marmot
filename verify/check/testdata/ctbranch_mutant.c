// Mutants for verify/check/ctbranch.sh -selftest: each function must fail.
#include <stdint.h>

// A loop whose trip count is a secret: a conditional branch.
void rt_p256_mutant_loop(uint64_t out[4], uint64_t a) {
  for (uint64_t i = 0; i < a; i++) out[i & 3] += i * 0x9E3779B97F4A7C15ull;
}

uint64_t rt_p256_mutant_ext(uint64_t a, uint64_t b);

// A call to code the check cannot see.
void rt_p256_mutant_call(uint64_t out[4], uint64_t a, uint64_t b) { out[0] = rt_p256_mutant_ext(a, b) + 1; }
