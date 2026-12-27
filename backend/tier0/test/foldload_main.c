#include <stdint.h>
extern int64_t product(int64_t, int64_t *, int64_t);
extern int64_t ordered(int64_t, int64_t *);
extern double weighted(double, double *);
int main(void) {
  int64_t x[] = {3, -7};
  double y[] = {1.5, -4};
  return product(6, x, 1) != -42 || ordered(4, x) != 36 || weighted(3, y) != 0.5;
}
