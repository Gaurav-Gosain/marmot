// Linked into sanitizer test builds (make test-asan, make test-tsan), which
// compile every runtime source into each test. purego.S calls into the Go
// side of purego; a test that defines the function (test/purego.c) wins
// over this weak definition.
#include <stdint.h>
#include <stdlib.h>

__attribute__((weak)) void rt_purego_go_callback(uintptr_t *args) {
  (void)args;
  abort();
}
