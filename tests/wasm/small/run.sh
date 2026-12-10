#!/bin/sh
# run.sh: build main.go for wasip1/wasm with marmot -release, without and
# with MARMOT_WASM_SMALL=1, run both under run.mjs (Node's WASI), and check
# the output. Without the switch: shortest floats, no line in place of the
# frames, and the JSON report with MARMOT_OUTPUT=json. With it: gc's fixed
# float form, one line in place of the frames, the plain trace with
# MARMOT_OUTPUT=json, and a smaller module. Exit status 0 when all pass.
# (wasm builds print no frames yet: there is no pc table on wasm, see
# tests/known_failures.txt.)
#
#   sh tests/wasm/small/run.sh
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
# check NAME FILE PATTERN: FILE has a line with the fixed string PATTERN.
check() {
	if grep -qF -- "$3" "$2"; then
		echo "ok   $1"
	else
		echo "FAIL $1: no line with: $3"
		sed 's/^/	/' "$2"
		fail=1
	fi
}
# checkno NAME FILE PATTERN: FILE has no line with PATTERN.
checkno() {
	if grep -qF -- "$3" "$2"; then
		echo "FAIL $1: a line with: $3"
		sed 's/^/	/' "$2"
		fail=1
	else
		echo "ok   $1"
	fi
}
for v in default small; do
	case $v in small) s=1 ;; *) s= ;; esac
	if ! MARMOT_WASM_SMALL=$s "$MARMOT" build -target wasip1/wasm -release -o "$work/$v.wasm" ./tests/wasm/small > "$work/$v.build" 2>&1; then
		echo "FAIL $v: marmot build"
		cat "$work/$v.build"
		fail=1
		continue
	fi
	"$NODE" tests/wasm/small/run.mjs "$work/$v.wasm" > "$work/$v.out" 2>&1
	echo "exit $?" >> "$work/$v.out"
	MARMOT_OUTPUT=json "$NODE" tests/wasm/small/run.mjs "$work/$v.wasm" > "$work/$v.json" 2>&1
done
[ $fail = 0 ] || exit 1
check "default: shortest floats" "$work/default.out" "1.5 0.1 (1+2i)"
check "default: panic value" "$work/default.out" "panic: 2.5"
checkno "default: no line in place of the frames" "$work/default.out" "frames omitted"
check "default: exit status 2" "$work/default.out" "exit 2"
check "default: JSON report" "$work/default.json" '"kind":"panic"'
check "small: gc's fixed float form" "$work/small.out" "+1.500000e+000 +1.000000e-001 (+1.000000e+000+2.000000e+000i)"
check "small: panic value" "$work/small.out" "panic: +2.500000e+000"
check "small: goroutine line" "$work/small.out" "goroutine 1 [running]:"
check "small: frames omitted" "$work/small.out" "(frames omitted: MARMOT_WASM_SMALL)"
checkno "small: no frames" "$work/small.out" "main.main("
check "small: exit status 2" "$work/small.out" "exit 2"
checkno "small: no JSON report" "$work/small.json" '"kind":"panic"'
d=$(wc -c < "$work/default.wasm")
s=$(wc -c < "$work/small.wasm")
if [ "$s" -lt "$d" ]; then
	echo "ok   small: $s bytes, default $d bytes"
else
	echo "FAIL small: $s bytes, not smaller than the default $d bytes"
	fail=1
fi
exit $fail
