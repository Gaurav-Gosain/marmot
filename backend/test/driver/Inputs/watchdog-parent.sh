#!/bin/sh
# watchdog-per-job.mlir: a backend whose parent dies goes too. Starts the
# backend with a job that sleeps 60 s from a shell that kills itself after
# 1 s, then checks that the backend is gone 3 s later.
# Usage: watchdog-parent.sh BACKEND JOBS CACHE PIDFILE
b=$1 jobs=$2 cache=$3 pidf=$4
sh -c 'MARMOT_DEBUG_WATCHDOG_SLEEP=a.mlir:60000 "$1" -O2 -j 1 -batch "$2" -cache-dir "$3" >/dev/null 2>&1 & echo $! > "$4"; sleep 1; kill -9 $$' sh "$b" "$jobs" "$cache" "$pidf"
sleep 3
if kill -0 "$(cat "$pidf")" 2>/dev/null; then
  kill -9 "$(cat "$pidf")"
  echo "backend still running after its parent died"
  exit 1
fi
echo "backend gone"
