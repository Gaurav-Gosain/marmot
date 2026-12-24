// Two goroutines stop the world at once, many times. The one that comes
// second sleeps on worldsema with its P running, and the first stops it
// with a signal (sigurg). TSan defers a signal that arrives in a call it
// does not intercept (the futex wait) until the next intercepted call, which
// never came: the TSan run hung.
// expect-stdout: ok
// env: GOMAXPROCS=2
// timeout: 60
// wasm: skip (one thread)
#include "rtest.h"
#include <stdatomic.h>

void stop_the_world(void);
void start_the_world(void);
void rt_safepoint(void);

enum { ROUNDS = 200 };

static waitgroup wg;
static _Atomic int arrived;

// Both callers leave the barrier together, then both stop the world. The
// wait stops at a safepoint, as the other caller's stop needs this P.
static void round_trip(int r) {
  atomic_fetch_add(&arrived, 1);
  while (atomic_load(&arrived) < 2 * (r + 1)) rt_safepoint();
  stop_the_world();
  start_the_world();
}

static void other(void *arg) {
  (void)arg;
  for (int r = 0; r < ROUNDS; r++) round_trip(r);
  wg_done(&wg);
}

void marmot_main(void) {
  wg_add(&wg, 1);
  rt_go(other, NULL);
  for (int r = 0; r < ROUNDS; r++) round_trip(r);
  wg_wait(&wg);
  out("ok\n");
}
