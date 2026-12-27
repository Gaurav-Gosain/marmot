#include <stdint.h>
extern void transfer(int64_t *, int64_t *);
int main(void) {
  int64_t x[12], y[12];
  for (int i = 0; i < 12; ++i) x[i] = 11 * i - 7;
  transfer(x, y);
  for (int i = 0; i < 12; ++i)
    if (y[i] != x[i ? i : 11]) return 1;
  return 0;
}
