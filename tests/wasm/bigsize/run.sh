#!/bin/sh
# run.sh: on wasip1/wasm, linear memory holds at most 4 GiB. A make, append,
# make(chan) or reflect.MakeSlice of just over 4 GiB must panic as in gc, and
# a make(map) hint that large must be ignored. The size went to the C
# allocator cut to 32 bits, so such a make returned a small object under a
# slice of the full length. Builds main.go at dev and -release, runs each
# under run.mjs (Node's WASI) and compares the output with main.out (the
# output of gc's wasip1/wasm build). exact/ makes exactly 4 GiB, which
# passes makeslice but not the C runtime's 32-bit size: it must stop with
# "out of memory", as gc does. trap/ passes a length of 4 GiB + 16 to a C
# runtime function: it must stop with "does not fit in 32 bits". Exit
# status 0 when all pass.
#
#   sh tests/wasm/bigsize/run.sh
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
for m in dev release; do
	case $m in release) f=-release ;; *) f= ;; esac
	if ! "$MARMOT" build -target wasip1/wasm $f -o "$work/$m.wasm" ./tests/wasm/bigsize > "$work/$m.build" 2>&1; then
		echo "FAIL $m: marmot build"
		cat "$work/$m.build"
		fail=1
		continue
	fi
	"$NODE" tests/wasm/run.mjs "$work/$m.wasm" > "$work/$m.out" 2>&1
	r=$?
	if [ $r = 0 ] && cmp -s tests/wasm/bigsize/main.out "$work/$m.out"; then
		echo "ok   $m"
	else
		echo "FAIL $m: exit $r, output differs from main.out"
		diff tests/wasm/bigsize/main.out "$work/$m.out" | sed 's/^/	/' | head -20
		fail=1
	fi
	if ! "$MARMOT" build -target wasip1/wasm $f -o "$work/$m-exact.wasm" ./tests/wasm/bigsize/exact > "$work/$m-exact.build" 2>&1; then
		echo "FAIL $m exact: marmot build"
		cat "$work/$m-exact.build"
		fail=1
		continue
	fi
	"$NODE" tests/wasm/run.mjs "$work/$m-exact.wasm" > "$work/$m-exact.out" 2>&1
	r=$?
	if [ $r != 0 ] && grep -qF "out of memory" "$work/$m-exact.out"; then
		echo "ok   $m exact"
	else
		echo "FAIL $m exact: exit $r, want a stop with \"out of memory\""
		sed 's/^/	/' "$work/$m-exact.out" | head -10
		fail=1
	fi
	if ! "$MARMOT" build -target wasip1/wasm $f -o "$work/$m-trap.wasm" ./tests/wasm/bigsize/trap > "$work/$m-trap.build" 2>&1; then
		echo "FAIL $m trap: marmot build"
		cat "$work/$m-trap.build"
		fail=1
		continue
	fi
	"$NODE" tests/wasm/run.mjs "$work/$m-trap.wasm" > "$work/$m-trap.out" 2>&1
	r=$?
	if [ $r != 0 ] && grep -qF "does not fit in 32 bits" "$work/$m-trap.out"; then
		echo "ok   $m trap"
	else
		echo "FAIL $m trap: exit $r, want a stop with \"does not fit in 32 bits\""
		sed 's/^/	/' "$work/$m-trap.out" | head -10
		fail=1
	fi
done
exit $fail
