// rt_sigpipe with SIGPIPE not taken by the Go side: the process dies from
// SIGPIPE (the shell reports 141), like gc after EPIPE on fd 1 or 2.
// expect-exit: 141
// wasm: skip (no signals)
#include "rtest.h"
#include <signal.h>

RTEST_SIGPIPE_DEFAULT

void marmot_main(void) {
  rt_sigpipe();
  out("survived\n");
}
