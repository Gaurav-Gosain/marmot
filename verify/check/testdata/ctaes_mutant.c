// ctaes_mutant.c: functions that verify/check/ctaes.sh must reject.
#include <stdint.h>

static const uint8_t TABLE[256] = {0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5};

// A lookup indexed by data: the cache line it touches depends on the data.
void rt_aes_mutant_table(uint8_t *s, int n) {
  for (int i = 0; i < n; i++) s[i] = TABLE[s[i]];
}

typedef uint64_t v2 __attribute__((vector_size(16)));

// A branch on vector data: the data moves to a general register first.
int rt_aes_mutant_branch(const v2 *a, const v2 *b) {
  v2 x = *a ^ *b;
  if (x[0] | x[1]) return 1;
  return 0;
}
