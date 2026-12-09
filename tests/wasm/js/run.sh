#!/bin/sh
# run.sh: builds each program in tests/wasm/js with gc (GOOS=js GOARCH=wasm)
# and with marmot (-target js/wasm), runs it in headless Chromium on one page
# with its own toolchain's wasm_exec.js (harness.mjs), and compares the
# console and the exit code with its want.txt (check.mjs). gc passing shows
# that a want.txt is right. marmot passing shows that marmot matches gc.
# The wasm_exec.js host tests (host.test.mjs, Node only) run first.
#
#   sh tests/wasm/js/run.sh [-gc] [-marmot] [NAME...]
#
# -gc or -marmot runs one side only (default both). NAME picks programs
# (default all). Environment: MARMOT_BIN (default build/bin/marmot),
# MARMOT_FLAGS (more marmot build flags, such as -release), GO, NODE,
# CHROMIUM. Each program has 30 s in the browser.
set -u
cd "$(dirname "$0")/../../.."
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
GO=${GO:-go}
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
exit $fail
