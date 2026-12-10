#!/bin/sh
# run.sh: builds each program in tests/wasm/js with gc (GOOS=js GOARCH=wasm)
# and with marmot (-target js/wasm), runs it in headless Chromium on one page
# with its own toolchain's wasm_exec.js (harness.mjs), and compares the
# console and the exit code with its want.txt (check.mjs). gc passing shows
# that a want.txt is right. marmot passing shows that marmot matches gc.
# The wasm_exec.js host tests (host.test.mjs, Node only) run first. Then the
# Node programs: each one in node/ with a want.txt runs under Node with its
# toolchain's wasm_exec_node.js, and the package node/example runs under
# marmot test -target js/wasm and gc's go test with go_js_wasm_exec. These
# use the file system, which a browser page does not have.
#
#   sh tests/wasm/js/run.sh [-gc] [-marmot] [NAME...]
#
# -gc or -marmot runs one side only (default both). NAME picks programs
# (default all). Environment: MARMOT_BIN (default build/bin/marmot),
# MARMOT_FLAGS (more marmot build flags, such as -release), GO, NODE,
# CHROMIUM. Each program has 30 s in the browser.
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
GO=${GO:-go}
. tests/wasm/setup.sh
need_marmot; need_node; need_go; need_chromium
D=tests/wasm/js
sides=
names=
for a in "$@"; do
	case $a in
	-gc) sides="$sides gc" ;;
	-marmot) sides="$sides marmot" ;;
	-*) echo "run.sh: unknown flag $a" >&2; exit 2 ;;
	*) names="$names $a" ;;
	esac
done
sides=${sides:-gc marmot}
if [ -z "$names" ]; then
	for f in $D/*/want.txt; do names="$names $(basename "$(dirname "$f")")"; done
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
if "$NODE" --test $D/host.test.mjs > "$work/host.log" 2>&1; then
	echo "ok   wasm_exec.js host tests: $(grep -c '^✔' "$work/host.log") passed"
else
	echo "FAIL wasm_exec.js host tests"
	cat "$work/host.log"
	fail=1
fi
for side in $sides; do
	for n in $names; do
		o=$work/$side-$n
		mkdir -p "$o"
		case $side in
		gc)
			GOOS=js GOARCH=wasm "$GO" build -o "$o/main.wasm" ./$D/$n > "$o/build.log" 2>&1
			b=$?
			cp "$("$GO" env GOROOT)/lib/wasm/wasm_exec.js" "$o/" ;;
		marmot)
			# shellcheck disable=SC2086
			"$MARMOT" build -target js/wasm ${MARMOT_FLAGS:-} -o "$o/main.wasm" ./$D/$n > "$o/build.log" 2>&1
			b=$?
			cp lib/wasm/wasm_exec.js "$o/" ;;
		esac
		if [ $b != 0 ]; then
			echo "FAIL $side $n: build"
			cat "$o/build.log"
			fail=1
			continue
		fi
		"$NODE" $D/harness.mjs "$o" > "$o/out.json" 2>&1
		if "$NODE" $D/check.mjs "$o/out.json" $D/$n/want.txt > "$o/check.log" 2>&1; then
			echo "ok   $side $n ($(wc -c < "$o/main.wasm") bytes)"
		else
			echo "FAIL $side $n"
			cat "$o/check.log"
			grep -E '"(error|stderr)"' "$o/out.json"
			fail=1
		fi
	done
done
R=$(pwd)
for side in $sides; do
	for f in $D/node/*/want.txt; do
		n=$(basename "$(dirname "$f")")
		o=$work/node-$side-$n
		mkdir -p "$o"
		case $side in
		gc)
			GOOS=js GOARCH=wasm "$GO" build -o "$o/main.wasm" ./$D/node/$n > "$o/build.log" 2>&1
			b=$?
			x=$("$GO" env GOROOT)/lib/wasm/wasm_exec_node.js ;;
		marmot)
			# shellcheck disable=SC2086
			"$MARMOT" build -target js/wasm ${MARMOT_FLAGS:-} -o "$o/main.wasm" ./$D/node/$n > "$o/build.log" 2>&1
			b=$?
			x=$R/lib/wasm/wasm_exec_node.js ;;
		esac
		if [ $b != 0 ]; then
			echo "FAIL $side node/$n: build"
			cat "$o/build.log"
			fail=1
			continue
		fi
		(cd "$o" && "$NODE" "$x" main.wasm > out.txt 2>&1; echo "exit $?" >> out.txt)
		if diff -u $D/node/$n/want.txt "$o/out.txt" > "$o/diff"; then
			echo "ok   $side node/$n"
		else
			echo "FAIL $side node/$n"
			cat "$o/diff"
			fail=1
		fi
	done
	case $side in
	gc) GOOS=js GOARCH=wasm "$GO" test -exec="$("$GO" env GOROOT)/lib/wasm/go_js_wasm_exec" -count=1 ./$D/node/example > "$work/example-$side.log" 2>&1 ;;
	# shellcheck disable=SC2086
	marmot) "$MARMOT" test -target js/wasm ${MARMOT_FLAGS:-} -count=1 ./$D/node/example > "$work/example-$side.log" 2>&1 ;;
	esac
	if [ $? = 0 ]; then
		echo "ok   $side node/example: test and Example with temporary files"
	else
		echo "FAIL $side node/example"
		tail -20 "$work/example-$side.log"
		fail=1
	fi
done
exit $fail
