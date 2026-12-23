// Not a runtime test: the catcher for test/run.sh (test/runner/orphan.sh).
// It starts a child that ignores SIGALRM and sleeps past the timeout, then
// sleeps itself until the runner ends it. The runner must not leave the
// child running. The child's pid goes to the file RTEST_ORPHAN_PIDFILE names.
// timeout: 2
// expect-exit: 142
#include "../rtest.h"
#include <spawn.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/types.h>
#include <unistd.h>

extern char **environ;

void marmot_main(void) {
  const char *pf = getenv("RTEST_ORPHAN_PIDFILE");
  if (!pf) {
    out("RTEST_ORPHAN_PIDFILE is not set\n");
    return;
  }
  // The shell ignores SIGALRM, and sleep keeps that across exec.
  char *argv[] = {"/bin/sh", "-c", "trap '' ALRM; exec sleep 30", NULL};
  pid_t pid;
  if (posix_spawn(&pid, "/bin/sh", NULL, NULL, argv, environ) != 0) {
    out("posix_spawn failed\n");
    return;
  }
  FILE *f = fopen(pf, "w");
  if (!f) {
    out("cannot write the pid file\n");
    return;
  }
  fprintf(f, "%d\n", (int)pid);
  fclose(f);
  sleep(30);
}
