#!/bin/sh
# run.sh: build each program under tests/race with marmot build -race, run
# it, and compare its output with the want.txt next to it. A race report,
# a crash or other output fails the program. Exit status 0 when every
# program matches.
#
#   sh tests/race/run.sh [RUNS]   runs of each program (default 1)
#
# casspin checks that a failed compare-and-swap does not count as done.
# condbarrier runs blocks of goroutines through a sync.Cond barrier.
# stwslots starts many more goroutines than TSan has slots while the
# collector stops the world often.
#
# The tree needs the race runtime (make -C runtime/core race). MARMOT_BIN
# names the marmot binary (default build/bin/marmot).
set -u
cd "$(dirname "$0")/../.."
MARMOT=${MARMOT_BIN:-build/bin/marmot}
runs=${1:-1}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
for dir in tests/race/*/; do
	prog=$(basename "$dir")
	[ -f "$dir/want.txt" ] || continue
	if ! "$MARMOT" build -race -o "$work/$prog" "./tests/race/$prog" > "$work/$prog.build" 2>&1; then
		echo "FAIL $prog: marmot build -race"
		cat "$work/$prog.build"
		fail=1
		continue
	fi
	bad=0
	i=0
	while [ $i -lt "$runs" ]; do
		i=$((i + 1))
		timeout 300 "$work/$prog" > "$work/$prog.out" 2>&1
		st=$?
		if [ $st -ne 0 ] || ! cmp -s "$dir/want.txt" "$work/$prog.out"; then
			[ $bad -eq 0 ] && { echo "--- $prog run $i: exit $st"; head -20 "$work/$prog.out"; }
			bad=$((bad + 1))
		fi
	done
	if [ $bad -eq 0 ]; then
		echo "ok   $prog ($runs runs)"
	else
		echo "FAIL $prog: $bad of $runs runs"
		fail=1
	fi
done
exit $fail
