#!/bin/sh
# run.sh: a goroutine that reads standard input must not stop the others.
# The program in this directory is built with marmot and with gc (GOOS=wasip1
# GOARCH=wasm) and runs under host.mjs, which gives standard input as the
# /play worker does, with two kinds of input. A pipe that driver.mjs writes a
# line to each time the program says it waited (late.golden: the timer ticks
# while the read waits). A file (file.golden: every line, then eof; the tick
# words are not compared, as they depend on the host's speed). gc runs with
# STDIN_EAGAIN=always and checks the goldens and the host; marmot's modules
# get EAGAIN because their marmot.features section names netpoll. gc without
# STDIN_EAGAIN blocks in its read, so the late run must fail: that checks the
# driver catches a read that stops the program. Exit status 0 when every run matches.
#
#   sh tests/wasm/stdin/run.sh [MODE...]   modes: dev (default), O2, release
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node; need_go
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf 'one\ntwo\n' > "$work/in.txt"
fail=0

# check NAME WASM: run WASM with late and file input and compare.
check() {
	"$NODE" --no-warnings tests/wasm/stdin/driver.mjs "$2" > "$work/$1.late" 2>&1
	"$NODE" --no-warnings tests/wasm/stdin/host.mjs "$2" < "$work/in.txt" 2>&1 |
		grep -v '^waiting$' | sed 's/ after \(no \)\{0,1\}ticks$//' > "$work/$1.file"
	for k in late file; do
		if diff -u tests/wasm/stdin/$k.golden "$work/$1.$k"; then
			echo "ok   stdin $1 $k"
		else
			echo "FAIL stdin $1 $k"
			fail=1
		fi
	done
}

if GOOS=wasip1 GOARCH=wasm "$GO" build -o "$work/gc.wasm" ./tests/wasm/stdin; then
	STDIN_EAGAIN=always check gc "$work/gc.wasm"
	if STDIN_LIMIT=5 "$NODE" --no-warnings tests/wasm/stdin/driver.mjs "$work/gc.wasm" > "$work/gc-block.late" 2>&1 ||
		! diff -q tests/wasm/stdin/late.golden "$work/gc-block.late" > /dev/null; then
		echo "ok   stdin gc blocking read fails late as expected"
	else
		echo "FAIL stdin gc blocking read: late matched, so the driver does not catch a blocking read"
		fail=1
	fi
else
	echo "FAIL stdin: gc build"
	fail=1
fi
for mode in $modes; do
	case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
	# shellcheck disable=SC2086
	if ! "$MARMOT" build -target wasip1/wasm $flags -o "$work/m-$mode.wasm" ./tests/wasm/stdin > "$work/m-$mode.build" 2>&1; then
		echo "FAIL stdin $mode: marmot build"
		cat "$work/m-$mode.build"
		fail=1
		continue
	fi
	check "$mode" "$work/m-$mode.wasm"
done
exit $fail
