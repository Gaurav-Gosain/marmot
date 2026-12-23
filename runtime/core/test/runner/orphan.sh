#!/bin/sh
# Catcher for test/run.sh: a test that runs past its timeout must not leave
# a process behind. test/runner/orphan.c starts a child that ignores SIGALRM
# and sleeps 30 s, and times out after 2 s. After the run, its child must be
# gone. The Makefile runs this before the native tests, with the same OUT,
# CC, CFLAGS and LIB variables as test/run.sh.
set -u
mkdir -p "$OUT"
pidf="$OUT/orphan.pid"
rm -f "$pidf"
RTEST_ORPHAN_PIDFILE="$pidf" sh test/run.sh test/runner/orphan.c || exit 1
[ -s "$pidf" ] || { echo "FAIL runner: the test did not start its child"; exit 1; }
pid=$(cat "$pidf")
# A killed child can stay a zombie for a moment until init reaps it.
i=0
while kill -0 "$pid" 2>/dev/null && [ $i -lt 20 ]; do
  sleep 0.1
  i=$((i+1))
done
if kill -0 "$pid" 2>/dev/null; then
  kill -9 "$pid" 2>/dev/null
  echo "FAIL runner: a test that timed out left process $pid running"
  exit 1
fi
echo "ok   runner: a test that timed out leaves no process"
