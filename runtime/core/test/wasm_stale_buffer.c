// wasm (Asyncify): the scan of a parked goroutine reads its shadow stack
// and the part of its Asyncify buffer that the last unwind wrote, not the
// rest of the buffer. Before, it read everything from the stack pointer to
// the top of the stack: words that no unwind of this goroutine wrote (an
// earlier goroutine's, on a reused stack) kept dead objects alive, and a
// collection read megabytes of buffer. Here a word in the unwritten part of
// a parked goroutine's buffer points to an object that nothing else
// references: the object must be finalized.
// expect-stdout: ok
// env: GOMAXPROCS=1 MARMOT_STACKSIZE=64k
#include "rtest.h"

#if defined(__wasm__) && !RT_WASM_JSPI

static int finalized;
static void fin(void *obj) { finalized++; }

typedef struct { uintptr_t tag; void *ptr; } obj;
static const uint8_t obj_map[1] = {0x2};

// A word in the parked goroutine's buffer, above what its unwind wrote: with
// 64 KiB stacks the shadow stack is the lower half and the buffer the upper
// one, and a shallow park writes far less than 16 KiB of buffer.
static uintptr_t *volatile slot;
static volatile int parked;

static void parker(void *arg) {
  volatile char here = 0;
  slot = (uintptr_t *)((((uintptr_t)&here) & ~(uintptr_t)15) + (16 << 10));
  parked = 1;
  rt_sleep((int64_t)60 * 1000000000);  // the program ends first
  (void)here;
}

__attribute__((noinline)) static void plant(void) {
  obj *o = rt_alloc(sizeof(obj), RT_ALLOC_PRECISE, obj_map, sizeof(obj));
  o->tag = 1;
  rt_gc_set_finalizer(o, fin);
  *slot = (uintptr_t)o;
}

__attribute__((noinline)) static void clobber_stack(void) {
  volatile uintptr_t junk[512];
  for (int i = 0; i < 512; i++) junk[i] = 0;
}

void marmot_main(void) {
  rt_go(parker, 0);
  while (!parked) rt_gosched();
  rt_gosched();
  // Through pointers: wasm-opt inlines across noinline, and Asyncify saves
  // every local of a frame, dead or not.
  void (*volatile plant_p)(void) = plant, (*volatile clobber_p)(void) = clobber_stack;
  plant_p();
  clobber_p();
  for (int round = 0; round < 6 && !finalized; round++) {
    rt_gc_collect();
    for (int i = 0; i < 20; i++) rt_gosched();  // let the finalizer goroutine run
  }
  CHECK(finalized == 1);
  out("ok\n");
}

#else

void marmot_main(void) { out("ok\n"); }

#endif
