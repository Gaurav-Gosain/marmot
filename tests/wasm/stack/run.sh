#!/bin/sh
# run.sh: the stack limit checks on wasip1/wasm. Builds tests/wasm/stack/overflow
# with marmot in each mode and runs it under Node's WASI (tests/wasm/run.mjs):
# the overflow cases must stop with gc's report ("goroutine stack exceeds",
# "fatal error: stack overflow") and exit status 2, and the ok and bigframe
# cases must print their results with no report. Every case runs with 64 KiB stacks, the main
# goroutine's too. deepgc and deepblock (goroutines thousands of calls deep
# that the collector or a channel unwinds) must print their results. engine
# (a goroutine that recurses until the engine's call stack ends) must stop
# with a message on stderr and a non-zero status under node, and under
# wasmtime when it is on PATH; the message each engine gives is printed.
# Exit status 0 when every case passes.
#
#   sh tests/wasm/stack/run.sh [MODE...]   modes: dev (default), O2, release
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
for mode in $modes; do
	case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
	w=$work/$mode.wasm
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target wasip1/wasm $flags -o "$w" ./tests/wasm/stack/overflow > "$work/$mode.build" 2>&1; then
		echo "FAIL $mode: marmot build"
		cat "$work/$mode.build"
		fail=1
		continue
	fi
	for c in main goroutine; do
		o=$work/$mode-$c.out
		MARMOT_STACKSIZE=64k MARMOT_MAINSTACKSIZE=64k "$NODE" tests/wasm/run.mjs "$w" $c > "$o" 2>&1
		st=$?
		if [ $st = 2 ] && grep -q '^runtime: goroutine stack exceeds 65536-byte limit$' "$o" && grep -q '^fatal error: stack overflow$' "$o"; then
			echo "ok   $mode $c"
		else
			echo "FAIL $mode $c: exit $st, want 2 and the stack overflow report"
			head -20 "$o"
			fail=1
		fi
	done
	# The smallest stack the runtime takes (16 KiB, MARMOT_STACKSIZE) under the node host and the
	# /play page's WASI host: the report still comes out whole.
	for host in node browser; do
		for c in main goroutine; do
			o=$work/$mode-$c-16k-$host.out
			MARMOT_WASM_HOST=$host MARMOT_STACKSIZE=16k MARMOT_MAINSTACKSIZE=16k "$NODE" tests/wasm/run.mjs "$w" $c > "$o" 2>&1
			st=$?
			if [ $st = 2 ] && grep -q '^runtime: goroutine stack exceeds 16384-byte limit$' "$o" && grep -q '^fatal error: stack overflow$' "$o"; then
				echo "ok   $mode $c 16k $host"
			else
				echo "FAIL $mode $c 16k $host: exit $st, want 2 and the stack overflow report"
				head -20 "$o"
				fail=1
			fi
		done
	done
	# bigframe: the 48 KiB local goes to the heap (codegen keeps at most 4 KiB
	# per value and 7 KiB per frame on wasm), so no frame outgrows even the
	# smallest stack.
	for ss in 64k 16k; do
		o=$work/$mode-bigframe-$ss.out
		MARMOT_STACKSIZE=$ss MARMOT_MAINSTACKSIZE=$ss "$NODE" tests/wasm/run.mjs "$w" bigframe > "$o" 2>&1
		st=$?
		if [ $st = 0 ] && grep -qx 16 "$o" && ! grep -q 'stack' "$o"; then
			echo "ok   $mode bigframe $ss"
		else
			echo "FAIL $mode bigframe $ss: exit $st, want 0 and 16"
			head -20 "$o"
			fail=1
		fi
	done
	for c in deepgc deepblock; do
		o=$work/$mode-$c.out
		want="$c 629476"
		[ $c = deepblock ] && want="$c 3007"
		MARMOT_STACKSIZE=64k MARMOT_MAINSTACKSIZE=64k "$NODE" tests/wasm/run.mjs "$w" $c > "$o" 2>&1
		st=$?
		if [ $st = 0 ] && grep -qx "$want" "$o"; then
			echo "ok   $mode $c"
		else
			echo "FAIL $mode $c: exit $st, want 0 and \"$want\""
			head -20 "$o"
			fail=1
		fi
	done
	runners="node"
	command -v wasmtime > /dev/null 2>&1 && runners="$runners wasmtime"
	for r in $runners; do
		o=$work/$mode-engine-$r.out
		e=$work/$mode-engine-$r.err
		if [ $r = node ]; then
			timeout 300 env MARMOT_STACKSIZE=64k "$NODE" tests/wasm/run.mjs "$w" engine > "$o" 2> "$e"
		else
			timeout 300 wasmtime run --env MARMOT_STACKSIZE=64k "$w" engine > "$o" 2> "$e"
		fi
		st=$?
		# 124: timeout stopped it (the recursion became a loop).
		msg=$(grep -m1 -i -E 'stack|exhaust|exceed|overflow' "$e")
		[ $st = 124 ] && msg=
		if [ $st != 0 ] && [ -n "$msg" ]; then
			echo "ok   $mode engine $r: exit $st: $msg"
		else
			echo "FAIL $mode engine $r: exit $st, want non-zero and a stack message on stderr"
			head -20 "$e"
			fail=1
		fi
	done
	command -v wasmtime > /dev/null 2>&1 || echo "note $mode engine: no wasmtime on PATH, node only"
	o=$work/$mode-ok.out
	MARMOT_STACKSIZE=64k MARMOT_MAINSTACKSIZE=64k "$NODE" tests/wasm/run.mjs "$w" ok > "$o" 2>&1
	st=$?
	if [ $st = 0 ] && grep -q '^ok [0-9]' "$o" && ! grep -q 'stack' "$o"; then
		echo "ok   $mode ok"
	else
		echo "FAIL $mode ok: exit $st"
		head -20 "$o"
		fail=1
	fi
done
exit $fail
