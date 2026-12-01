// split-typelinks.mlir: every function returns the address of the one
// descriptor, and the type link section lists that address.
extern void *__start_marmot_tlinks[] __attribute__((weak));
extern void *__stop_marmot_tlinks[] __attribute__((weak));
void *f0(void) __asm__("main.f0");
void *f1(void) __asm__("main.f1");
void *f2(void) __asm__("main.f2");
void *f3(void) __asm__("main.f3");
void *f4(void) __asm__("main.f4");
void *f5(void) __asm__("main.f5");

int main(void) {
  void *want = f0();
  void *all[] = {f1(), f2(), f3(), f4(), f5()};
  for (unsigned i = 0; i < sizeof all / sizeof all[0]; i++)
    if (all[i] != want)
      return 2; // two descriptors
  for (void **p = __start_marmot_tlinks; p && p < __stop_marmot_tlinks; p++)
    if (*p == want)
      return 42;
  return 3; // the entry was dropped
}
