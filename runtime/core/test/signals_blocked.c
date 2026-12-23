// The runtime unblocks the six fault and preemption signals below.
// A parent can start the program with SIGSEGV blocked (the signal mask
// survives exec). A blocked fault signal kills the process at once, without
// the runtime's report. Check the initial thread and a new scheduler
// thread before forcing the fault. An unrelated fatal error also exits 2.
// expect-stdout: ok
// expect-stderr: panic: runtime error: invalid memory address or nil pointer dereference
// env: GOMAXPROCS=1
// wasm: skip (no signals)
#include "rtest.h"
#include <limits.h>
#include <pthread.h>
#include <signal.h>
#include <spawn.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <sys/wait.h>
#include <unistd.h>
#if defined(__APPLE__)
#include <mach-o/dyld.h>
#endif

extern char **environ;
static const int sigs[] = {SIGSEGV, SIGBUS, SIGFPE, SIGILL, SIGTRAP, SIGURG};
#define NSIGS (int)(sizeof sigs / sizeof sigs[0])

static void check_mask(void) {
  sigset_t cur;
  CHECK(pthread_sigmask(SIG_BLOCK, NULL, &cur) == 0);
  for (int i = 0; i < NSIGS; i++) CHECK(sigismember(&cur, sigs[i]) == 0);
}

static pthread_t initial;
static _Atomic int checked;

static void worker(void *arg) {
  (void)arg;
  CHECK(!pthread_equal(initial, pthread_self()));
  check_mask();
  atomic_store(&checked, 1);
}

void marmot_main(void) {
  sigset_t mask;
  sigemptyset(&mask);
  for (int i = 0; i < NSIGS; i++) sigaddset(&mask, sigs[i]);
  if (getenv("RTEST_BLOCKED_CHILD")) {
    // Second guard after the runner's group kill: a runtime that leaves
    // SIGSEGV blocked faults again on the same store forever. SIGALRM is not
    // in the blocked set, so the child dies after 20 s at the latest.
    alarm(20);
    check_mask();
    // Force the new thread to inherit a blocked mask. With one P at
    // startup there is no idle scheduler thread for rt_go to reuse.
    initial = pthread_self();
    sigset_t saved;
    CHECK(pthread_sigmask(SIG_BLOCK, &mask, &saved) == 0);
    CHECK(rt_gomaxprocs(2) == 1);
    rt_go(worker, NULL);
    while (!atomic_load(&checked)) {}
    CHECK(pthread_sigmask(SIG_SETMASK, &saved, NULL) == 0);
    *(volatile int *)8 = 1;  // the runtime reports it and exits 2
    return;
  }
  char path[PATH_MAX];
#if defined(__APPLE__)
  uint32_t size = sizeof path;
  CHECK(_NSGetExecutablePath(path, &size) == 0);
#else
  ssize_t k = readlink("/proc/self/exe", path, sizeof path - 1);
  CHECK(k > 0);
  path[k] = 0;
#endif
  int ne = 0;
  while (environ[ne]) ne++;
  char **envp = malloc((size_t)(ne + 2) * sizeof *envp);
  CHECK(envp);
  for (int i = 0; i < ne; i++) envp[i] = environ[i];
  envp[ne] = "RTEST_BLOCKED_CHILD=1";
  envp[ne + 1] = 0;
  posix_spawnattr_t at;
  CHECK(posix_spawnattr_init(&at) == 0);
  CHECK(posix_spawnattr_setsigmask(&at, &mask) == 0);
  CHECK(posix_spawnattr_setflags(&at, POSIX_SPAWN_SETSIGMASK) == 0);
  char *argv[] = {path, 0};
  pid_t pid;
  CHECK(posix_spawn(&pid, path, 0, &at, argv, envp) == 0);
  int st = 0;
  rt_entersyscall();
  pid_t w = waitpid(pid, &st, 0);
  rt_exitsyscall();
  CHECK(w == pid);
  if (WIFSIGNALED(st)) {
    out("child killed by signal ");
    outu((unsigned long long)WTERMSIG(st));
    out("\n");
    return;
  }
  CHECK(WIFEXITED(st) && WEXITSTATUS(st) == 2);
  out("ok\n");
}
