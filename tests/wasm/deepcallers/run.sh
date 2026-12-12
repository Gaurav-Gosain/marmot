#!/bin/sh
# run.sh: build tests/run/std/runtime/callers_deep.go and callers_allocs.go
# for wasip1/wasm with marmot (dev) and the host stack imports
# (MARMOT_WASM_HOSTCALLERS=1), and run them under
# runtime/core/test/wasm/callers.mjs. The frames of callers_deep must equal
# callers_deep.out, the output of gc: the same functions, the same number of
# frames and the same "frames elided" line. The output of callers_allocs
# must equal callers_allocs.out. Exit status 0 when all match.
#
# The comparison leaves out line numbers. The host stack path takes lines
# from the source map of wasm-opt, which moves the debug location of a call
# that Asyncify rewrites. -release is not run: the source map has no inline
# tree, so the frames of functions that wasm-opt inlines are lost.
#
#   sh tests/wasm/deepcallers/run.sh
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
if ! MARMOT_WASM_HOSTCALLERS=1 "$MARMOT" build -target wasip1/wasm -o "$work/dev.wasm" tests/run/std/runtime/callers_deep.go > "$work/build" 2>&1; then
	echo "FAIL deepcallers: marmot build"
	cat "$work/build"
	exit 1
fi
if ! "$NODE" runtime/core/test/wasm/callers.mjs "$work/dev.wasm" > "$work/out" 2> "$work/err"; then
	echo "FAIL deepcallers: the program failed"
	cat "$work/out" "$work/err"
	exit 1
fi
# "callers_deep.go:N" becomes "callers_deep.go"
sed 's/callers_deep\.go:[0-9]*/callers_deep.go/' tests/run/std/runtime/callers_deep.out > "$work/want"
sed 's/callers_deep\.go:[0-9]*/callers_deep.go/' "$work/out" > "$work/got"
if ! diff -u "$work/want" "$work/got" > "$work/diff"; then
	echo "FAIL deepcallers: frames differ from gc's (callers_deep.out)"
	head -40 "$work/diff"
	exit 1
fi
echo "ok deepcallers"
if ! MARMOT_WASM_HOSTCALLERS=1 "$MARMOT" build -target wasip1/wasm -o "$work/allocs.wasm" tests/run/std/runtime/callers_allocs.go > "$work/build" 2>&1; then
	echo "FAIL callers_allocs: marmot build"
	cat "$work/build"
	exit 1
fi
"$NODE" runtime/core/test/wasm/callers.mjs "$work/allocs.wasm" > "$work/allocs" 2> "$work/err"
if ! diff -u tests/run/std/runtime/callers_allocs.out "$work/allocs" > "$work/diff"; then
	echo "FAIL callers_allocs: output differs from callers_allocs.out"
	cat "$work/diff" "$work/err"
	exit 1
fi
echo "ok callers_allocs"
