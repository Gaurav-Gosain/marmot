// wpo-import-tlinks.mlir: both modules see one descriptor, and the type
// link section lists it.
extern void *__start_marmot_tlinks[] __attribute__((weak));
extern void *__stop_marmot_tlinks[] __attribute__((weak));
void *get_a(void);
void *get_b(void);

int main(void) {
  void *want = get_a();
  if (get_b() != want)
    return 2; // two descriptors
  for (void **p = __start_marmot_tlinks; p && p < __stop_marmot_tlinks; p++)
    if (*p == want)
      return 42;
  return 3; // the entry was dropped
}
