#!/bin/sh
# run.sh: build the workers examples with marmot build -target workers and
# run them under harness.mjs (Node, mock env). Compares the output with
# the golden files beside this script.
#
#   sh tests/wasm/workers/run.sh [MODE...]   modes: dev (default), O2, release
set -u
cd "$(dirname "$0")/../../.."
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
for ex in hello kv; do
	for mode in $modes; do
		case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) echo "run.sh: unknown mode $mode"; exit 2 ;; esac
		out=$work/$ex-$mode
		# shellcheck disable=SC2086
		mkdir -p "$out"
		if ! "$MARMOT" build -target workers $flags -o "$out/dist" ./workers/examples/$ex > "$out/build.log" 2>&1; then
			echo "FAIL $ex $mode: build"
			cat "$out/build.log"
			fail=1
			continue
		fi
		"$NODE" tests/wasm/workers/harness.mjs "$out/dist" $ex > "$out/out" 2>&1
		if diff -u tests/wasm/workers/$ex.golden "$out/out"; then
			echo "ok   $ex $mode ($(wc -c < "$out/dist/app.wasm") bytes)"
			[ -f "$out/wrangler.jsonc" ] || { echo "FAIL $ex $mode: no wrangler.jsonc beside dist"; fail=1; }
		else
			echo "FAIL $ex $mode"
			fail=1
		fi
	done
done
exit $fail
