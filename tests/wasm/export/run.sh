#!/bin/sh
# run.sh: build the //go:wasmexport test programs with marmot and with gc
# (GOOS=wasip1 GOARCH=wasm), run both under host.mjs (Node's WASI), and
# compare the output. Exit status 0 when every program matches.
#
#   sh tests/wasm/export/run.sh [MODE...]   modes: dev (default), O2, release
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
for prog in reactor exe; do
	case $prog in reactor) bm=c-shared ;; *) bm=exe ;; esac
	if ! GOOS=wasip1 GOARCH=wasm "$GO" build -buildmode=$bm -o "$work/gc-$prog.wasm" ./tests/wasm/export/$prog; then
		echo "FAIL $prog: gc build"
		fail=1
		continue
	fi
	"$NODE" tests/wasm/export/host.mjs $prog "$work/gc-$prog.wasm" > "$work/gc-$prog.out" 2>&1
	for mode in $modes; do
		case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
		out=$work/m-$prog-$mode
		# shellcheck disable=SC2086
		if ! "$MARMOT" build -target wasip1/wasm -buildmode $bm $flags -o "$out.wasm" ./tests/wasm/export/$prog > "$out.build" 2>&1; then
			echo "FAIL $prog $mode: marmot build"
			cat "$out.build"
			fail=1
			continue
		fi
		# Every mode drops DWARF by default (MARMOT_WASM_DWARF=1 keeps it).
		if grep -q -a '\.debug_info' "$out.wasm"; then
			echo "FAIL $prog $mode: the module has DWARF without MARMOT_WASM_DWARF=1"
			fail=1
		fi
		"$NODE" tests/wasm/export/host.mjs $prog "$out.wasm" > "$out.out" 2>&1
		if diff -u "$work/gc-$prog.out" "$out.out" > "$out.diff"; then
			echo "ok   $prog $mode"
		else
			echo "FAIL $prog $mode: output differs from gc"
			cat "$out.diff"
			fail=1
		fi
	done
done
# MARMOT_WASM_DWARF=1 keeps DWARF.
if MARMOT_WASM_DWARF=1 "$MARMOT" build -target wasip1/wasm -buildmode c-shared -o "$work/dwarf.wasm" ./tests/wasm/export/reactor > "$work/dwarf.build" 2>&1 &&
	grep -q -a '\.debug_info' "$work/dwarf.wasm"; then
	echo "ok   reactor: DWARF with MARMOT_WASM_DWARF=1"
else
	echo "FAIL reactor: no DWARF with MARMOT_WASM_DWARF=1"
	cat "$work/dwarf.build"
	fail=1
fi
# Errors: the same messages at the same positions as gc.
msgs() { grep -o 'main.go:[0-9]*:[0-9]*: .*' "$1" | sort -u; }
for e in errors errmethod; do
	GOOS=wasip1 GOARCH=wasm "$GO" build -o "$work/gc-$e.wasm" ./tests/wasm/export/$e > "$work/gc-$e.log" 2>&1
	"$MARMOT" build -target wasip1/wasm -o "$work/m-$e.wasm" ./tests/wasm/export/$e > "$work/m-$e.log" 2>&1
	msgs "$work/gc-$e.log" > "$work/gc-$e.msgs"
	msgs "$work/m-$e.log" > "$work/m-$e.msgs"
	if [ -s "$work/gc-$e.msgs" ] && diff -u "$work/gc-$e.msgs" "$work/m-$e.msgs"; then
		echo "ok   $e"
	else
		echo "FAIL $e: marmot's messages differ from gc's"
		cat "$work/m-$e.log"
		fail=1
	fi
done
exit $fail
