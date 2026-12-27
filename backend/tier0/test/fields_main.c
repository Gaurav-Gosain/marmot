#include <assert.h>
#include <stdint.h>
extern uint64_t fields(uint64_t, uint64_t), partial(uint64_t), escaped(uint64_t);
extern uint64_t repeat(uint64_t *), alias(uint64_t *, uint64_t *), barrier(uint64_t *);
extern uint64_t overlap(uint64_t, uint32_t), join(uint64_t, uint64_t);
extern uint64_t cross(uint64_t);
void observe(uint64_t v) { assert(v == 1); }
void change(uint64_t *p) { *p = 17; }
int main(void) {
  uint64_t x = 9;
  assert(fields(9, 5) == 4 && fields(1, 2) == UINT64_MAX);
  assert(partial(31) == 0 && escaped(23) == 17);
  assert(repeat(&x) == 18 && barrier(&x) == 18);
  assert(overlap(UINT64_MAX, 1) == UINT64_C(0xffffffff00000001));
  assert(join(3, 7) == 7 && join(9, 7) == 9);
  assert(cross(42) == 42);
  assert(alias(&x, &x) == 6 && x == 3);
}
