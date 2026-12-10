#!/bin/sh
# run.sh: a wasip1/wasm program starts and holds 24 MiB of heap when the
# host caps linear memory at 128 MiB (Cloudflare Workers allows 128 MB per
# isolate). The runtime reserved its heap arena by growing linear memory
# by at least 256 MiB at startup, so under such a cap it stopped with
# "cannot reserve heap arena". Builds main.go at dev and -release, runs
# each under run.mjs (Node's WASI) with MARMOT_WASM_MAXMEM=128 and without
# a cap. Exit status 0 when all pass.
#
#   sh tests/wasm/memcap/run.sh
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
want="memcap: 24 MiB live, sum"
for m in dev release; do
	case $m in release) f=-release ;; *) f= ;; esac
	if ! "$MARMOT" build -target wasip1/wasm $f -o "$work/$m.wasm" ./tests/wasm/memcap > "$work/$m.build" 2>&1; then
		echo "FAIL $m: marmot build"
		cat "$work/$m.build"
		fail=1
		continue
	fi
	for cap in 128 none; do
		case $cap in none) c= ;; *) c=$cap ;; esac
		MARMOT_WASM_MAXMEM=$c "$NODE" tests/wasm/run.mjs "$work/$m.wasm" > "$work/$m-$cap.out" 2>&1
		r=$?
		if [ $r = 0 ] && grep -qF -- "$want" "$work/$m-$cap.out"; then
			echo "ok   $m, memory cap $cap: $(cat "$work/$m-$cap.out")"
		else
			echo "FAIL $m, memory cap $cap: exit $r"
			sed 's/^/	/' "$work/$m-$cap.out"
			fail=1
		fi
	done
done
exit $fail
