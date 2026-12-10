#!/bin/sh
# run.sh: build tests/wasm/callback (a reactor that the host calls back as
# a browser calls js.FuncOf functions) with marmot and run host.mjs under
# Node. Exit status 0 when every check passes in every mode.
#
#   sh tests/wasm/callback/run.sh [MODE...]   modes: dev (default), O2, release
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
	out=$work/$mode
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target wasip1/wasm -buildmode c-shared $flags -o "$out.wasm" ./tests/wasm/callback > "$out.build" 2>&1; then
		echo "FAIL $mode: marmot build"
		cat "$out.build"
		fail=1
		continue
	fi
	echo "== $mode"
	"$NODE" tests/wasm/callback/host.mjs "$out.wasm" || fail=1
done
exit $fail
