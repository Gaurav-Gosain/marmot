#!/bin/sh
# run.sh: a goroutine that reads standard input must not stop the others.
# The program in this directory is built with marmot and with gc (GOOS=wasip1
# GOARCH=wasm) and runs under host.mjs, which gives standard input as the
# /play worker does, with two kinds of input: a pipe that writes a line every
# 0.5 s (late.golden: the timer ticks while the read waits) and a file
# (file.golden). gc runs with STDIN_EAGAIN=always and checks the goldens and
# the host; marmot's modules get EAGAIN because their marmot.features section
# names netpoll. Exit status 0 when every run matches.
#
#   sh tests/wasm/stdin/run.sh [MODE...]   modes: dev (default), O2, release
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.."
MARMOT=${MARMOT_BIN:-build/bin/marmot}
NODE=${NODE:-node}
modes=${*:-dev}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
printf 'one\ntwo\n' > "$work/in.txt"
fail=0

# check NAME WASM: run WASM with late and file input and compare.
check() {
	( sleep 0.5; echo one; sleep 0.5; echo two ) | "$NODE" --no-warnings tests/wasm/stdin/host.mjs "$2" > "$work/$1.late" 2>&1
	"$NODE" --no-warnings tests/wasm/stdin/host.mjs "$2" < "$work/in.txt" > "$work/$1.file" 2>&1
	for k in late file; do
		if diff -u tests/wasm/stdin/$k.golden "$work/$1.$k"; then
			echo "ok   stdin $1 $k"
		else
			echo "FAIL stdin $1 $k"
			fail=1
		fi
	done
}

if GOOS=wasip1 GOARCH=wasm go build -o "$work/gc.wasm" ./tests/wasm/stdin; then
	STDIN_EAGAIN=always check gc "$work/gc.wasm"
else
	echo "FAIL stdin: gc build"
	fail=1
fi
for mode in $modes; do
	case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) echo "run.sh: unknown mode $mode"; exit 2 ;; esac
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
