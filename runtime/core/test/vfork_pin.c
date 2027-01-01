// The PIDFD probe runs outside the fork bracket. It needs a private stack.
// expect-stdout: ok
// wasm: skip
#include "rtest.h"
#ifdef __linux__
#include <errno.h>
#include <sys/syscall.h>
#endif

void marmot_main(void) {
#ifdef __linux__
  // A harmless syscall distinguishes a raw call from a request for fallback.
  CHECK(rt_vfork(SYS_getpid, 0, 0, 0, NULL) == -ENOSYS);
#endif
  out("ok\n");
}
