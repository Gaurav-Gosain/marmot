#include <stdint.h>
extern void inc(uint64_t *, int64_t);
extern void plus(uint32_t *, uint32_t);
extern void different(uint64_t *, uint64_t *, int64_t);
int main(void) {
  uint64_t x[] = {5, UINT64_MAX};
  uint32_t y[] = {9, 42};
  inc(x, 1);
  inc(x, 1);
  plus(y, -10);
  if (x[0] != 5 || x[1] != 1 || y[0] != UINT32_MAX || y[1] != 42) return 1;
  different(x, x + 1, 4);
  return x[0] != 9 || x[1] != 9;
}
