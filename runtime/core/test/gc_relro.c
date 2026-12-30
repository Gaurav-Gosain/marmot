// The collector takes no roots from memory that cannot hold a heap pointer:
// the part of the data segment that the loader makes read-only after
// relocation, and pages of the file that were read and never written.
// expect-stdout: ok
// wasm: skip
#include "rtest.h"
#include <unistd.h>

void os_data_segments(void (*fn)(void *start, void *end));

#ifdef __linux__
static int target;
__attribute__((used, section(".data.rel.ro"))) static void *const constants[4096] = {&target, &target};
#endif

#define PAGES 64
#define PAGE_MAX_SIZE 65536
static unsigned char filed[PAGES * PAGE_MAX_SIZE] = {[0 ... PAGES * PAGE_MAX_SIZE - 1] = 1};

static uintptr_t probe;
static int found;

static void visit(void *start, void *end) {
  if (probe >= (uintptr_t)start && probe < (uintptr_t)end) found = 1;
}

static int scanned(const volatile void *p) {
  probe = (uintptr_t)p;
  found = 0;
  os_data_segments(visit);
  return found;
}

void marmot_main(void) {
#ifdef __linux__
  const volatile unsigned char *read_only = filed + 16 * PAGE_MAX_SIZE;
  volatile unsigned char *written = filed + 48 * PAGE_MAX_SIZE;
  CHECK(*read_only == 1);
  *written = 2;
  CHECK(scanned(written));
  CHECK(!scanned(read_only));
  CHECK(*(void *const volatile *)&constants[1] == &target);
  CHECK(!scanned(&constants[0]));
  CHECK(!scanned(&constants[4095]));
#else
  (void)filed, (void)scanned;
#endif
  out("ok\n");
}
