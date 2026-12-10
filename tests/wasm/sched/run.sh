#!/bin/sh
# run.sh: build the wasm scheduling programs with marmot and with gc
# (GOOS=wasip1 GOARCH=wasm), run both under Node's WASI, and compare the
# output line by line. Exit status 0 when every program matches gc.
#
#   sh tests/wasm/sched/run.sh [MODE...]   modes: dev (default), O2, release
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node; need_go
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
for prog in spin; do
	if ! GOOS=wasip1 GOARCH=wasm "$GO" build -o "$work/gc-$prog.wasm" ./tests/wasm/sched/$prog; then
		echo "FAIL $prog: gc build"
		fail=1
		continue
	fi
	"$NODE" --no-warnings tests/wasm/sched/run.mjs "$work/gc-$prog.wasm" > "$work/gc-$prog.out" 2>&1
	for mode in $modes; do
		case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
		out=$work/m-$prog-$mode
		# shellcheck disable=SC2086
		if ! "$MARMOT" build -target wasip1/wasm $flags -o "$out.wasm" ./tests/wasm/sched/$prog > "$out.build" 2>&1; then
			echo "FAIL $prog $mode: marmot build"
			cat "$out.build"
			fail=1
			continue
		fi
		"$NODE" --no-warnings tests/wasm/sched/run.mjs "$out.wasm" > "$out.out" 2>&1
		if diff -u "$work/gc-$prog.out" "$out.out" > "$out.diff"; then
			echo "ok   $prog $mode"
		else
			echo "FAIL $prog $mode: output differs from gc"
			cat "$out.diff"
			fail=1
		fi
	done
done
exit $fail
