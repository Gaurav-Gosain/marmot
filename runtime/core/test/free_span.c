// rt_free keeps an object for reuse only while its span is the one the P
// allocates from. An object of a span that left the P's cache waits for
// the sweep: that span may be cached by another P, which writes the heap
// bits of its neighbours without a lock.
// expect-stdout: ok
// env: GOGC=off
#include "rtest.h"

void marmot_main(void) {
  void *a = rt_alloc(144, RT_ALLOC_NOSCAN, 0, 0);
  // Enough objects of the class to move the cache past the span of a.
  for (int i = 0; i < 4096; i++) rt_alloc(144, RT_ALLOC_NOSCAN, 0, 0);
  rt_free(a, 144);
  void *b = rt_alloc(144, RT_ALLOC_NOSCAN, 0, 0);
  CHECK(b != a);
  // An object of the cached span is still reused at once.
  rt_free(b, 144);
  CHECK(rt_alloc(144, RT_ALLOC_NOSCAN, 0, 0) == b);
  out("ok\n");
}
