// On arm64 with asynchronous preemption, the preemption stub ends in a brk,
// so the runtime's SIGTRAP handler must stay installed through signal.Notify,
// Stop and Ignore. Before, rt_signal_enable put the queueing handler in its
// place and rt_signal_disable put SIG_DFL there, so the next preemption
// trapped forever or killed the process. A SIGTRAP sent by kill or
// pthread_kill reaches the Go side after Notify and is dropped after Ignore,
// also while the program switches between the two, and Stop keeps a SIG_IGN
// the program started with. tests/run/std/signal/notify_sigtrap.go runs the
// preemption itself. RTEST_RUN, when set, runs the child (qemu-user).
// expect-stdout: ok
// env: MARMOT_ASYNCPREEMPT=1
// wasm: skip (no signals)
// tsan: skip (TSan runs a sent SIGTRAP at once, as a synchronous signal, also inside its own atomics: the handler's instrumented loads then wait for the TSan slot lock that thread holds)
#include "rtest.h"
#include <limits.h>
#include <pthread.h>
#include <signal.h>
#include <spawn.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stdlib.h>
#include <sys/wait.h>
#include <unistd.h>
#if defined(__APPLE__)
#include <mach-o/dyld.h>
#endif

extern char **environ;
extern bool preempt_on;

#if defined(__aarch64__)
static void *trap_handler(void) {
  struct sigaction sa;
  CHECK(sigaction(SIGTRAP, NULL, &sa) == 0);
  return (void *)sa.sa_sigaction;
}

static _Atomic int stop_kill;

static void *killer(void *arg) {
  (void)arg;
  while (!atomic_load(&stop_kill)) kill(getpid(), SIGTRAP);
  return 0;
}

// Started with SIGTRAP ignored: Notify then Stop keeps it ignored.
static void child(void) {
  CHECK(preempt_on);
  CHECK(rt_signal_ignored(SIGTRAP) == 1);
  void *h = trap_handler();
  CHECK(h != (void *)SIG_DFL && h != (void *)SIG_IGN);
  CHECK(rt_signal_enable(SIGTRAP) == 0);
  CHECK(rt_signal_disable(SIGTRAP) == 0);
  CHECK(trap_handler() == h);
  CHECK(rt_signal_ignored(SIGTRAP) == 1);
  kill(getpid(), SIGTRAP);
  rt_sleep(20000000);
}

static void spawn_ignored(void) {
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
  envp[ne] = "RTEST_TRAP_CHILD=1";
  envp[ne + 1] = 0;
  char *run = getenv("RTEST_RUN");
  char *argv[3] = {path, 0, 0};
  if (run && run[0]) argv[0] = run, argv[1] = path;
  // The child inherits SIG_IGN. This program runs no preemption stub, so
  // the parent can go without its handler for the spawn.
  struct sigaction ign, old;
  memset(&ign, 0, sizeof ign);
  ign.sa_handler = SIG_IGN;
  CHECK(sigaction(SIGTRAP, &ign, &old) == 0);
  pid_t pid;
  int e = posix_spawn(&pid, argv[0], 0, 0, argv, envp);
  CHECK(sigaction(SIGTRAP, &old, NULL) == 0);
  CHECK(e == 0);
  int st = 0;
  rt_entersyscall();
  pid_t w = waitpid(pid, &st, 0);
  rt_exitsyscall();
  CHECK(w == pid);
  if (!WIFEXITED(st) || WEXITSTATUS(st) != 0) {
    out("child: ");
    outu(WIFSIGNALED(st) ? 128 + (unsigned)WTERMSIG(st) : (unsigned)WEXITSTATUS(st));
    out("\n");
  }
  CHECK(WIFEXITED(st) && WEXITSTATUS(st) == 0);
}
#endif

void marmot_main(void) {
#if defined(__aarch64__)
  if (getenv("RTEST_TRAP_CHILD")) {
    child();
    return;
  }
  CHECK(preempt_on);
  CHECK(rt_signal_ignored(SIGTRAP) == 0);
  void *h = trap_handler();
  CHECK(h != (void *)SIG_DFL && h != (void *)SIG_IGN);
  CHECK(rt_signal_enable(SIGTRAP) == 0);
  CHECK(trap_handler() == h);
  kill(getpid(), SIGTRAP);
  CHECK(rt_signal_recv() == SIGTRAP);
  pthread_kill(pthread_self(), SIGTRAP);
  CHECK(rt_signal_recv() == SIGTRAP);
  CHECK(rt_signal_disable(SIGTRAP) == 0);
  CHECK(trap_handler() == h);
  CHECK(rt_signal_ignore(SIGTRAP) == 0);
  CHECK(trap_handler() == h);
  kill(getpid(), SIGTRAP);  // dropped
  rt_sleep(20000000);
  // Notify to Ignore and back while another thread sends traps: no state in
  // between may take the default action.
  pthread_t t;
  CHECK(pthread_create(&t, 0, killer, 0) == 0);
  for (int i = 0; i < 20000; i++) {
    CHECK(rt_signal_enable(SIGTRAP) == 0);
    CHECK(rt_signal_ignore(SIGTRAP) == 0);
  }
  atomic_store(&stop_kill, 1);
  pthread_join(t, 0);
  CHECK(rt_signal_disable(SIGTRAP) == 0);
  CHECK(trap_handler() == h);
  spawn_ignored();
#endif
  out("ok\n");
}
