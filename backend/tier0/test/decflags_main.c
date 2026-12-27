#include <stdint.h>
extern uint64_t dec(uint64_t);
extern uint64_t clobber(uint64_t, uint64_t *);
int main(void) {
  uint64_t v;
  return dec(1) != 1 || dec(0) != UINT64_MAX || dec(8) != 7 || clobber(1, &v) != 1 || v != 2;
}
