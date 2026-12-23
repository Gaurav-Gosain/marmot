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
# weakmake makes weak pointers, unique handles and pins from many goroutines:
# the runtime's own map operations under its locks must not count as races.
# usermap, usermapclone and usermapreflect must report their map race (exit
# 66): plain map operations, maps.Clone and reflect stay annotated.
# chanzero receives from a full channel of zero-size elements: each later
# send must see every earlier receive. chanzerogap holds a send between its
# position change and its release (a runtime test hook): the receive must
# still see the send's history. chanzerorace must report its race (exit 66):
# such a channel orders no more than gc's.
# exitcode, exitpanic, exitrace, chanzerorace and the usermap programs check the exit status (want.status): os.Exit(3)
# exits 3, an uncaught panic 2, a found race 66. For them the output must
# start with want.txt.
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
	want_st=0
	[ -f "$dir/want.status" ] && want_st=$(cat "$dir/want.status")
	bad=0
	i=0
	while [ $i -lt "$runs" ]; do
		i=$((i + 1))
		timeout 120 "$work/$prog" > "$work/$prog.out" 2>&1
		st=$?
		if [ -f "$dir/want.status" ]; then
			head -n "$(wc -l < "$dir/want.txt")" "$work/$prog.out" > "$work/$prog.head"
		else
			cp "$work/$prog.out" "$work/$prog.head"
		fi
		if [ $st -ne "$want_st" ] || ! cmp -s "$dir/want.txt" "$work/$prog.head"; then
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
