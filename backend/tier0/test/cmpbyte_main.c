#include <stdint.h>
extern int64_t match(uint8_t *, int64_t, uint8_t);
extern int64_t changed(uint8_t *);
int main(void) {
  uint8_t x[] = {0, 128, 255};
  return !match(x, 1, 128) || match(x, 2, 0) || !changed(x) || changed(x);
}
