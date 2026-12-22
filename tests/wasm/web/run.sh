#!/bin/sh
# run.sh: build the web test programs with marmot build -target web and run
# them in headless Chromium with WebGPU and WebGL (harness.mjs). Prints the sizes of
# app.wasm (raw and brotli), Go's time per frame of the triangle example,
# and the cost of a wasm import call against a syscall/js call (gc).
#
#   sh tests/wasm/web/run.sh [MODE...]   modes: dev, release (default)
#
# The parity and exact corpora of package gpu (tests/mgo/run/parity and
# tests/mgo/run/exact) run on WebGPU and must give the output of the CPU
# device. With MARMOT_GPU_EXACT=1 the exact corpus checks every bit of
# gpu.Sin and gpu.Cos.
#
# Environment: MARMOT_BIN, NODE, GO (for the gc build), CHROMIUM,
# WEBGPU_ADAPTER (harness.mjs). A browser without WebGPU makes the compute
# test exit 3: run.sh reports it as skip, not as a failure.
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
GO=${GO:-go}
. tests/wasm/setup.sh
need_marmot; need_node; need_go; need_chromium; need_dirs web vec
H=tests/wasm/web/harness.mjs
modes=${*:-release}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
size() { "$NODE" -e 'const f=require("fs").readFileSync(process.argv[1]);console.log(f.length+" bytes, "+require("zlib").brotliCompressSync(f).length+" brotli")' "$1"; }
build() { # name pkg mode
	case $3 in dev) flags= ;; release) flags=-release ;; *) setup_fail "unknown mode $3" ;; esac
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target web $flags -o "$work/$1-$3" "$2" > "$work/$1-$3.log" 2>&1; then
		echo "FAIL $1 $3: build"
		cat "$work/$1-$3.log"
		fail=1
		return 1
	fi
	echo "size $1 $3: $(size "$work/$1-$3/app.wasm")"
}
pixels() { # name mode: the example draws a shape in the middle of its canvas
	if "$NODE" $H pixels "$work/$1-$2" > "$work/$1.pixels" 2>&1; then
		echo "ok   pixels $1 $2: $(tr -d ' \n' < "$work/$1.pixels" | grep -o '"center":\[[0-9,]*\],"corner":\[[0-9,]*\]')"
	else
		echo "FAIL pixels $1 $2"
		cat "$work/$1.pixels"
		fail=1
	fi
}
# The browser setup: a JavaScript WebGPU triangle that the pixels mode can read.
mkdir -p "$work/empty"
if "$NODE" $H jsgpu "$work/empty" > "$work/jsgpu.out" 2>&1; then
	echo "ok   jsgpu: $(tr -d ' \n' < "$work/jsgpu.out" | grep -o '"center":\[[0-9,]*\],"corner":\[[0-9,]*\]')"
else
	echo "FAIL jsgpu: the browser setup cannot draw or read a WebGPU canvas"
	cat "$work/jsgpu.out"
	fail=1
fi
for mode in $modes; do
	if build compute ./tests/wasm/web/compute "$mode"; then
		"$NODE" $H run "$work/compute-$mode" > "$work/compute.out" 2>&1
		if grep -q '"code": 0' "$work/compute.out" && [ "$(grep -c '"ok: ' "$work/compute.out")" = 3 ]; then
			echo "ok   compute $mode: $(grep '"adapter"' "$work/compute.out")"
		elif grep -q '"code": 3' "$work/compute.out"; then
			echo "skip compute $mode: the browser has no WebGPU"
			cat "$work/compute.out"
		else
			echo "FAIL compute $mode"
			cat "$work/compute.out"
			fail=1
		fi
	fi
	# The parity and exact corpora of package gpu: on WebGPU their output
	# must equal the output of the CPU device (out.golden).
	case $mode in release) flags=-release ;; *) flags= ;; esac
	for c in parity exact; do
		# shellcheck disable=SC2086
		if MARMOT_MGO=1 "$MARMOT" build -target web $flags -o "$work/$c-$mode" ./tests/mgo/run/$c > "$work/$c-$mode.log" 2>&1; then
			"$NODE" $H run "$work/$c-$mode" > "$work/$c.out" 2>&1
			if "$NODE" tests/wasm/web/parity.cjs "$work/$c.out" tests/mgo/run/$c/out.golden > "$work/$c.check" 2>&1; then
				echo "ok   $c $mode: same as out.golden, $(tail -1 "$work/$c.check")"
				# The exact corpus says on stderr which check ran.
				grep -h '^stderr: \(exact: compared\|device functions:\)' "$work/$c.check"
				if [ "$c" = exact ] && [ "${MARMOT_GPU_EXACT:-}" = 1 ] && ! grep -q '^stderr: exact: compared' "$work/$c.check"; then
					echo "FAIL exact $mode: MARMOT_GPU_EXACT=1, but the program did not compare the bits"
					fail=1
				fi
			else
				echo "FAIL $c $mode"
				cat "$work/$c.check"
				fail=1
			fi
		else
			echo "FAIL $c $mode: build"
			cat "$work/$c-$mode.log"
			fail=1
		fi
	done
	if build webgl ./tests/wasm/web/webgl "$mode"; then
		"$NODE" $H run "$work/webgl-$mode" > "$work/webgl.out" 2>&1
		if grep -q '"code": 0' "$work/webgl.out" && [ "$(grep -c '"ok: ' "$work/webgl.out")" = 3 ] && [ -f "$work/webgl-$mode/webgl.mjs" ]; then
			echo "ok   webgl $mode: $(grep '"ok: pixels' "$work/webgl.out")"
		else
			echo "FAIL webgl $mode"
			cat "$work/webgl.out"
			fail=1
		fi
	fi
	if build events ./tests/wasm/web/events "$mode"; then
		"$NODE" $H events "$work/events-$mode" > "$work/events.out" 2>&1
		# what Go must see of the events that the page dispatches (harness.mjs events), at a
		# device pixel ratio of 2, and the canvas as the page made it before the first
		# web.Events and after the program ends
		if "$NODE" tests/wasm/web/events/check.cjs "$work/events.out" > "$work/events.check" 2>&1; then
			echo "ok   events $mode: pointer, wheel and keys reach web.Events (device pixel ratio 2)"
		else
			echo "FAIL events $mode"
			cat "$work/events.check" "$work/events.out"
			fail=1
		fi
	fi
	if build webgl-example ./web/examples/webgl "$mode"; then
		"$NODE" $H frames "$work/webgl-example-$mode" > "$work/webgl-example.out" 2>&1 || fail=1
		echo "frames webgl-example $mode:"
		cat "$work/webgl-example.out"
		pixels webgl-example "$mode"
		if "$NODE" $H stop "$work/webgl-example-$mode" > "$work/stop.out" 2>&1; then
			echo "ok   stop $mode: run({canvas, signal})"
		else
			echo "FAIL stop $mode"
			fail=1
		fi
		cat "$work/stop.out"
	fi
	if build triangle ./web/examples/triangle "$mode"; then
		"$NODE" $H frames "$work/triangle-$mode" > "$work/triangle.out" 2>&1 || fail=1
		echo "frames triangle $mode:"
		cat "$work/triangle.out"
		pixels triangle "$mode"
	fi
	# A recursion past the stack stops with gc's report and exit status 2
	# (the stack limit checks, as tests/wasm/stack checks under WASI).
	if build stack ./tests/wasm/web/stack "$mode"; then
		"$NODE" $H run "$work/stack-$mode" > "$work/stack.out" 2>&1
		if grep -q '"code": 2' "$work/stack.out" && grep -q 'stderr: fatal error: stack overflow' "$work/stack.out"; then
			echo "ok   stack $mode: the stack overflow report"
		else
			echo "FAIL stack $mode"
			cat "$work/stack.out"
			fail=1
		fi
	fi
	if build callcost ./tests/wasm/web/callcost "$mode"; then
		echo "calls marmot $mode:"
		"$NODE" $H bench "$work/callcost-$mode" || fail=1
	fi
done
# A program in another module: the triangle example in a module named play, in a
# temporary directory, built offline with -mod=readonly. marmot's host packages
# come from its root, and the module's go.mod stays as it is.
R=$(pwd)
M=$(cd "$(dirname "$MARMOT")" && pwd)/$(basename "$MARMOT")
p=$work/play
mkdir -p "$p"
cp web/examples/triangle/main.go "$p/"
printf 'module play\n\ngo 1.24\n' > "$p/go.mod"
if (cd "$p" && MARMOT_ROOT=${MARMOT_ROOT:-$R} GOPROXY=off GOFLAGS=-mod=readonly "$M" build -target web -release -o "$work/triangle-module" .) > "$work/module.log" 2>&1; then
	if [ -f "$p/go.sum" ] || [ "$(cat "$p/go.mod")" != "$(printf 'module play\n\ngo 1.24')" ]; then
		echo "FAIL triangle module: the build changed go.mod or wrote go.sum"
		fail=1
	fi
	pixels triangle module
else
	echo "FAIL triangle module: build"
	cat "$work/module.log"
	fail=1
fi
# The same calls with syscall/js under gc.
mkdir -p "$work/gc"
if GOOS=js GOARCH=wasm "$GO" build -o "$work/gc/main.wasm" ./tests/wasm/web/callcost_gc > "$work/gc.log" 2>&1; then
	cp "$("$GO" env GOROOT)/lib/wasm/wasm_exec.js" "$work/gc/"
	echo "size callcost gc: $(size "$work/gc/main.wasm")"
	echo "calls gc:"
	"$NODE" $H gc "$work/gc" || fail=1
else
	echo "FAIL callcost gc: build"
	cat "$work/gc.log"
	fail=1
fi
exit $fail
