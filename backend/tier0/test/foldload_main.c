#include <stdint.h>
extern int64_t product(int64_t, int64_t *, int64_t);
extern int64_t ordered(int64_t, int64_t *);
extern double weighted(double, double *);
extern uint32_t product32(uint32_t, uint32_t *);
extern float scale32(float, float *);
extern int64_t snapshot(int64_t, int64_t *);
int main(void) {
  uint32_t a = UINT32_MAX;
  float b = 1.5f;
  int64_t c = 2;
  if (product32(3, &a) != UINT32_MAX - 2 || scale32(2, &b) != 3) return 1;
  if (snapshot(7, &c) != 14 || c != 7) return 1;
  int64_t x[] = {3, -7};
  double y[] = {1.5, -4};
  return product(6, x, 1) != -42 || ordered(4, x) != 36 || weighted(3, y) != 0.5;
}
