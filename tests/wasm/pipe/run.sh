#!/bin/sh
# run.sh: a wasip1 program must write all of its standard output to a pipe
# that fills, under every host we use. main.go writes 16 MiB of UTF-8 text
# in writes that split runes; reader.mjs reads it slowly and checks every
# byte. Hosts: Node's WASI (tests/wasm/run.mjs),
# the same with a non-blocking stdout pipe (nonblock.mjs), the play page's
# WASI host (MARMOT_WASM_HOST=browser) and wasmtime when it is on PATH; the
# program is built with gc (GOOS=wasip1 GOARCH=wasm) and with marmot. A
# marmot -target js/wasm build runs under lib/wasm/wasm_exec_node.js (marmot
# run and marmot test), with and without the non-blocking pipe. Exit
# status 0 when every run passes.
#
#   sh tests/wasm/pipe/run.sh [MODE...]   modes: dev (default), O2, release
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

# check NAME HOST WASM: run WASM under HOST into reader.mjs.
check() {
	case $2 in
	node) set -- "$1" "$2" "$3" "$NODE" --no-warnings tests/wasm/run.mjs "$3" ;;
	nonblock) set -- "$1" "$2" "$3" "$NODE" --no-warnings --import ./tests/wasm/pipe/nonblock.mjs tests/wasm/run.mjs "$3" ;;
	browser) set -- "$1" "$2" "$3" env MARMOT_WASM_HOST=browser "$NODE" --no-warnings tests/wasm/run.mjs "$3" ;;
	js) set -- "$1" "$2" "$3" "$NODE" lib/wasm/wasm_exec_node.js "$3" ;;
	jsnonblock) set -- "$1" "$2" "$3" "$NODE" --import ./tests/wasm/pipe/nonblock.mjs lib/wasm/wasm_exec_node.js "$3" ;;
	wasmtime) set -- "$1" "$2" "$3" wasmtime run "$3" ;;
	esac
	name=$1 host=$2
	shift 3
	r=$( { "$@" 2> "$work/$name-$host.err"; echo $? > "$work/$name-$host.status"; } | "$NODE" tests/wasm/pipe/reader.mjs)
	st=$(cat "$work/$name-$host.status")
	if [ "${r#ok }" != "$r" ] && [ "$st" = 0 ]; then
		echo "ok   pipe $name $host"
	else
		echo "FAIL pipe $name $host: reader: $r; writer exit $st: $(head -c 300 "$work/$name-$host.err")"
		fail=1
	fi
}

hosts="node nonblock browser"
command -v wasmtime > /dev/null && hosts="$hosts wasmtime"
if GOOS=wasip1 GOARCH=wasm "$GO" build -o "$work/gc.wasm" ./tests/wasm/pipe; then
	for h in $hosts; do check gc $h "$work/gc.wasm"; done
else
	echo "FAIL pipe: gc build"
	fail=1
fi
for mode in $modes; do
	case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target wasip1/wasm $flags -o "$work/m-$mode.wasm" ./tests/wasm/pipe > "$work/m-$mode.build" 2>&1; then
		echo "FAIL pipe $mode: marmot build"
		tail -5 "$work/m-$mode.build"
		fail=1
		continue
	fi
	for h in $hosts; do check "$mode" $h "$work/m-$mode.wasm"; done
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target js/wasm $flags -o "$work/js-$mode.wasm" ./tests/wasm/pipe > "$work/js-$mode.build" 2>&1; then
		echo "FAIL pipe js $mode: marmot build"
		tail -5 "$work/js-$mode.build"
		fail=1
		continue
	fi
	for h in js jsnonblock; do check "js-$mode" $h "$work/js-$mode.wasm"; done
done
exit $fail
