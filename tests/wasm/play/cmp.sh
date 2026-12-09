#!/bin/sh
# cmp.sh: compare two output directories of run.sh (A, the base, and B).
# For each NAME-MODE in A, B must have the same status, and standard
# output must agree: the same bytes, or, for a run cut after 2 s, one
# output a prefix of the other (the runs got different amounts of time).
# A build that fails has no standard output: the status alone must agree.
#
# C, when given, is a second run.sh of the base. An example whose status
# or output in A and C does not agree (one that uses random numbers or the
# clock) compares by status only: the status in B must be the status in A
# or in C. It is listed as "status only".
# Prints one line per difference and a total. Exit status 0 when nothing
# differs.
#
#   sh tests/wasm/play/cmp.sh A B [C]
set -u
[ $# = 2 ] || [ $# = 3 ] || { echo "usage: sh tests/wasm/play/cmp.sh A B [C]" >&2; exit 2; }
a=$1 b=$2 c=${3:-}
n=0 bad=0 loose=0

# same STATUS X Y: the outputs X and Y agree for a run that ended with STATUS.
same() {
	[ -f "$2" ] || [ -f "$3" ] || return 0
	[ -f "$2" ] && [ -f "$3" ] || return 1
	cmp -s "$2" "$3" && return 0
	[ "$1" = cut ] || return 1
	lx=$(wc -c < "$2") ly=$(wc -c < "$3")
	m=$lx
	[ "$ly" -lt "$m" ] && m=$ly
	[ "$m" -gt 0 ] && cmp -s -n "$m" "$2" "$3"
}

for s in "$a"/*.status; do
	k=$(basename "$s" .status)
	n=$((n + 1))
	if [ ! -f "$b/$k.status" ]; then
		echo "DIFF $k: missing in $b"
		bad=$((bad + 1))
		continue
	fi
	sa=$(cat "$s") sb=$(cat "$b/$k.status") sc=
	unstable=no
	if [ -n "$c" ] && [ -f "$c/$k.status" ]; then
		sc=$(cat "$c/$k.status")
		if [ "$sc" != "$sa" ] || ! same "$sa" "$a/$k.out" "$c/$k.out"; then unstable=yes; fi
	fi
	if [ $unstable = yes ]; then
		if [ "$sb" = "$sa" ] || [ "$sb" = "$sc" ]; then
			echo "status only $k: the base changes from run to run"
			loose=$((loose + 1))
		else
			echo "DIFF $k: status $sa (and $sc), then $sb"
			bad=$((bad + 1))
		fi
		continue
	fi
	if [ "$sa" != "$sb" ]; then
		echo "DIFF $k: status $sa, then $sb"
		bad=$((bad + 1))
		continue
	fi
	same "$sa" "$a/$k.out" "$b/$k.out" && continue
	echo "DIFF $k: standard output differs (status $sa)"
	bad=$((bad + 1))
done
echo "compared $n runs, $bad differ, $loose by status only"
[ $bad = 0 ]
