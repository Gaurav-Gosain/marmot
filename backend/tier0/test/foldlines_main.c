// Report the offset of the actual fault in inc on Linux x86-64.
#define _GNU_SOURCE
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <sys/mman.h>
#include <ucontext.h>
#include <unistd.h>

extern void inc(uint64_t *);
static sigjmp_buf resume;
static volatile sig_atomic_t offset, writeFault;

static void fault(int sig, siginfo_t *info, void *ctx) {
  greg_t *regs = ((ucontext_t *)ctx)->uc_mcontext.gregs;
  offset = regs[REG_RIP] - (uintptr_t)inc;
  writeFault = !!(regs[REG_ERR] & 2);
  siglongjmp(resume, 1);
}

int main(int argc, char **argv) {
  struct sigaction sa = {.sa_flags = SA_SIGINFO, .sa_sigaction = fault};
  if (sigaction(SIGSEGV, &sa, NULL)) return 1;
  int readonly = argv[1][0] == 'r';
  uint64_t *p = NULL;
  if (readonly) {
    p = mmap(NULL, getpagesize(), PROT_READ, MAP_ANONYMOUS | MAP_PRIVATE, -1, 0);
    if (p == MAP_FAILED) return 1;
  }
  if (!sigsetjmp(resume, 1)) {
    inc(p);
    return 1;
  }
  printf("%d\n", offset);
  return writeFault != readonly;
}
