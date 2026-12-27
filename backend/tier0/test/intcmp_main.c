#include <stdint.h>
#include <assert.h>
extern int32_t smin(int32_t, int32_t), guarded(int32_t, int32_t, int32_t *);
extern uint64_t umax(uint64_t, uint64_t);
extern int64_t maximum(int64_t *, uint64_t, int64_t);
int main(void) {
  int64_t a[] = {-9, 5, -1, 13, 10};
  assert(maximum(a, 5, -11) == 13 && maximum(a, 0, 41) == 41);
  int32_t v = 0;
  assert(smin(INT32_MIN, 1) == INT32_MIN);
  assert(smin(1, -1) == -1);
  assert(smin(1, 1) == 1);
  assert(umax(UINT64_MAX, 2) == 0);
  assert(umax(2, UINT64_MAX) == UINT64_MAX - 2);
  assert(guarded(1, -1, 0) == -1);
  assert(guarded(-1, 1, &v) == -1 && v == -1);
}
