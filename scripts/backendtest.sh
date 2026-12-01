#!/bin/sh
# scripts/backendtest.sh [tests or dirs]: the backend suite (backend/test/run.py, default all of
# backend/test) judged against backend/test/known_failures.txt, as tests/known_failures.txt works
# for conform. Exit 0 when the tests that fail are the known failures among the tests run; exit 1
# with "new failure: T" or "known failure now passes: T" lines otherwise.
#
# No wall clock limits, so a queue job running it can be frozen: run.py's per-RUN timeout is off
# (MARMOT_TEST_TIMEOUT=0) and so is the backend's watchdog, whose no-CPU check would end a backend
# frozen for more than 10 minutes (MARMOT_MAX_SECONDS=0). Set either to keep it.
# BACKENDTEST_LOG names the file for run.py's full output (default $TMPDIR/backendtest.log).
export MARMOT_TEST_TIMEOUT="${MARMOT_TEST_TIMEOUT:-0}" MARMOT_MAX_SECONDS="${MARMOT_MAX_SECONDS:-0}"
log=${BACKENDTEST_LOG:-${TMPDIR:-/tmp}/backendtest.log}
python3 backend/test/run.py -v "$@" > "$log" 2>&1
st=$?
grep -E '^[0-9]+/[0-9]+ passed' "$log" || { echo "backendtest: run.py exit $st and no summary line; see $log"; exit 2; }
ran=$(grep -E '^(PASS|FAIL|SKIP) ' "$log" | cut -d' ' -f2 | sort -u)
fails=$(grep -E '^FAIL ' "$log" | cut -d' ' -f2 | sort -u)
known=$(grep -vE '^[[:space:]]*(#|$)' backend/test/known_failures.txt 2>/dev/null | cut -d' ' -f1 | sort -u)
bad=0
for t in $fails; do
	if printf '%s\n' $known | grep -qxF "$t"; then echo "known failure: $t"; else echo "new failure: $t"; bad=1; fi
done
for t in $known; do
	printf '%s\n' $ran | grep -qxF "$t" || continue
	printf '%s\n' $fails | grep -qxF "$t" || { echo "known failure now passes: $t"; bad=1; }
done
grep -E '^SKIP ' "$log"
[ $bad = 0 ] && [ $st != 0 ] && [ -z "$fails" ] && { echo "backendtest: run.py exit $st without a FAIL line; see $log"; exit 2; }
exit $bad
