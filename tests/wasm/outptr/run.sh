#!/bin/sh
# run.sh: build tests/wasm/outptr for wasip1/wasm with marmot and run it under
# Node's WASI (tests/wasm/run.mjs). The program checks that C runtime
# functions write the whole Go int behind an out-pointer. Exit status 0 when
# it passes.
#
#   sh tests/wasm/outptr/run.sh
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
if ! "$MARMOT" build -target wasip1/wasm -o "$work/outptr.wasm" ./tests/wasm/outptr > "$work/build" 2>&1; then
	echo "FAIL outptr: marmot build"
	cat "$work/build"
	exit 1
fi
"$NODE" tests/wasm/run.mjs "$work/outptr.wasm"
