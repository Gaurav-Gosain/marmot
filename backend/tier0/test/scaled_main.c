#include <assert.h>
#include <stdint.h>
extern uint64_t row(uint64_t *, int64_t), neighbors(uint64_t *, int64_t);
extern uint64_t large(uint64_t *, int64_t), narrow(uint64_t *, int32_t);
extern uint64_t shared(uint64_t *, int64_t);
extern uint64_t times(uint64_t), widefactor(uint64_t);
int main(void) {
  uint64_t a[] = {2, 3, 5, 7, 11, 13};
  assert(row(a, 1) == 31 && row(a + 3, -1) == 10);
  assert(neighbors(a, 2) == 3 && a[3] == 3);
  assert(shared(a, 3) == 7);
  assert(large(a, -268435454) == 5);
  assert(narrow(a + 1, 0) == 2);
  assert(times(UINT64_MAX) == 17 && widefactor(3) == UINT64_C(6442450944));
}
