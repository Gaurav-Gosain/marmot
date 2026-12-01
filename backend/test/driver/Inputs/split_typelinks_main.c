// split-typelinks.mlir: every function returns the address of the one
// descriptor (or variable), and its section lists that address.
extern void *__start_marmot_tlinks[] __attribute__((weak));
extern void *__stop_marmot_tlinks[] __attribute__((weak));
struct gcvar { void *var; long n; void *bits; };
extern struct gcvar __start_marmot_gcvars[] __attribute__((weak));
extern struct gcvar __stop_marmot_gcvars[] __attribute__((weak));
void *f0(void) __asm__("main.f0");
void *f1(void) __asm__("main.f1");
void *f2(void) __asm__("main.f2");
void *f3(void) __asm__("main.f3");
void *f4(void) __asm__("main.f4");
void *f5(void) __asm__("main.f5");
void *g0(void) __asm__("main.g0");
void *g1(void) __asm__("main.g1");
void *g2(void) __asm__("main.g2");
void *g3(void) __asm__("main.g3");
void *g4(void) __asm__("main.g4");
void *g5(void) __asm__("main.g5");

int main(void) {
  void *want = f0();
  void *all[] = {f1(), f2(), f3(), f4(), f5()};
  for (unsigned i = 0; i < sizeof all / sizeof all[0]; i++)
    if (all[i] != want)
      return 2; // two descriptors
  void *lv = g0();
  void *vars[] = {g1(), g2(), g3(), g4(), g5()};
  for (unsigned i = 0; i < sizeof vars / sizeof vars[0]; i++)
    if (vars[i] != lv)
      return 4; // two variables
  int found = 0;
  for (void **p = __start_marmot_tlinks; p && p < __stop_marmot_tlinks; p++)
    if (*p == want)
      found |= 1;
  for (struct gcvar *r = __start_marmot_gcvars; r && r < __stop_marmot_gcvars; r++)
    if (r->var == lv)
      found |= 2;
  if (found != 3)
    return 10 + found; // 10: both dropped, 11: the scan record, 12: the type link
  return 42;
}
