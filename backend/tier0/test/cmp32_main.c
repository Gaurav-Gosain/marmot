#include <stdint.h>
#include <stdio.h>

int32_t cmp32(int32_t a, int32_t b);

int main(void) {
  const int32_t v[] = {INT32_MIN, INT32_MIN + 1, -129, -128, -127, -1, 0, 1, 127, 128, INT32_MAX};
  for (size_t i = 0; i < sizeof v / sizeof *v; ++i) {
    for (size_t j = 0; j < sizeof v / sizeof *v; ++j) {
      int32_t a = v[i], b = v[j];
      int want = (a < b) + 2 * (a < 0) + 4 * (a <= -128) + 8 * ((uint32_t)a > (uint32_t)b);
      int got = cmp32(a, b);
      if (got != want) {
        fprintf(stderr, "cmp32(%d, %d) returned %d. Expected %d.\n", a, b, got, want);
        return 1;
      }
    }
  }
  return 0;
}
