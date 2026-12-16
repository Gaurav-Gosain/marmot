#!/bin/sh
# run.sh: build the workers examples with marmot build -target workers and
# run them under harness.mjs (Node, mock env). Compares the output with
# the golden files beside this script.
#
#   sh tests/wasm/workers/run.sh [MODE...]   modes: dev (default), O2, release
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node; need_dirs workers
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
# The frame check: no function's stack frame may be larger than a wasm32
# goroutine stack allows (tests/wasm/frames).
"$GO" build -o "$work/frames" ./tests/wasm/frames || setup_fail "cannot build tests/wasm/frames"
# The output module that the workers and web glue share.
if "$NODE" --test internal/driver/glue/output.test.mjs > "$work/output.log" 2>&1; then
	echo "ok   glue output.mjs"
else
	echo "FAIL glue output.mjs"
	cat "$work/output.log"
	fail=1
fi
for ex in hello kv d1 todo runes resp; do
	case $ex in d1 | runes | resp) src=./tests/wasm/workers/$ex ;; *) src=./workers/examples/$ex ;; esac
	for mode in $modes; do
		case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
		out=$work/$ex-$mode
		# shellcheck disable=SC2086
		mkdir -p "$out"
		if ! "$MARMOT" build -target workers $flags -o "$out/dist" $src > "$out/build.log" 2>&1; then
			echo "FAIL $ex $mode: build"
			cat "$out/build.log"
			fail=1
			continue
		fi
		if ! "$work/frames" -top 0 "$out/dist/app.wasm"; then
			echo "FAIL $ex $mode: frame over the limit"
			fail=1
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
# A program in another module: the hello example in a module named play, in a
# temporary directory, built offline with -mod=readonly. marmot's host packages
# come from its root, and the module's go.mod stays as it is.
R=$(pwd)
M=$(cd "$(dirname "$MARMOT")" && pwd)/$(basename "$MARMOT")
p=$work/play
mkdir -p "$p"
cp workers/examples/hello/*.go "$p/"
printf 'module play\n\ngo 1.24\n' > "$p/go.mod"
if (cd "$p" && MARMOT_ROOT=${MARMOT_ROOT:-$R} GOPROXY=off GOFLAGS=-mod=readonly "$M" build -target workers -o "$work/module/dist" .) > "$work/module.log" 2>&1; then
	"$NODE" tests/wasm/workers/harness.mjs "$work/module/dist" hello > "$work/module.out" 2>&1
	if ! diff -u tests/wasm/workers/hello.golden "$work/module.out"; then
		echo "FAIL hello module"
		fail=1
	elif [ -f "$p/go.sum" ] || [ "$(cat "$p/go.mod")" != "$(printf 'module play\n\ngo 1.24')" ]; then
		echo "FAIL hello module: the build changed go.mod or wrote go.sum"
		fail=1
	else
		echo "ok   hello from another module, offline"
	fi
else
	echo "FAIL hello module: build"
	cat "$work/module.log"
	fail=1
fi
# The workers package builds in every other configuration too, where
# Serve reports ErrNotWorker: a plain wasip1 build and a native one.
for t in wasip1/wasm native; do
	if [ $t = native ]; then tf=; else tf="-target $t"; fi
	# shellcheck disable=SC2086
	if "$MARMOT" build $tf -o "$work/plain-$(echo $t | tr / -)" ./workers/examples/kv > "$work/plain.log" 2>&1; then
		echo "ok   kv builds for $t"
	else
		echo "FAIL kv for $t: build"
		cat "$work/plain.log"
		fail=1
	fi
done
# SSH through a WebSocket under wrangler dev (skipped without wrangler).
MARMOT_BIN=$MARMOT NODE=$NODE sh tests/workers/ssh/run.sh || fail=1
exit $fail
