#!/bin/sh
# run.sh: build the frame stack programs with marmot (MARMOT_WASM_FRAMES=1)
# and with gc (GOOS=wasip1 GOARCH=wasm), run both under Node's WASI, and
# compare the output line by line. Exit status 0 when every program matches
# gc.
#
#   sh tests/wasm/frames/run.sh [MODE...]   modes: dev (default), release
#
# switch checks that each goroutine resumes with its own frames after a
# goroutine switch (a channel, a sync.Mutex, time.Sleep), and that the
# frames of the main goroutine end in runtime.main and runtime.goexit. twoblock checks
# the line of each of two blocked goroutines, in its stack and in the block
# profile. names checks the names of closures, method values and the main
# package (main.f.func1, main.T.Val), as gc gives them.
#
# A program and mode in known fails for a known reason: run.sh prints it as
# known and the exit status does not change.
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
fail=0
# names release: at -release, FuncForPC of a Caller pc can name a function
# inlined into the caller (an inlined C word shim, or the site before the
# call). Frames are for dev builds until it is fixed.
known="names-release"
for prog in switch twoblock names; do
	if ! GOOS=wasip1 GOARCH=wasm go build -o "$work/gc-$prog.wasm" ./tests/wasm/frames/$prog; then
		echo "FAIL $prog: gc build"
		fail=1
		continue
	fi
	"$NODE" --no-warnings tests/wasm/run.mjs "$work/gc-$prog.wasm" > "$work/gc-$prog.out" 2>&1
	for mode in $modes; do
		case $mode in dev) flags= ;; release) flags=-release ;; *) echo "run.sh: unknown mode $mode"; exit 2 ;; esac
		out=$work/m-$prog-$mode
		# shellcheck disable=SC2086
		if ! MARMOT_WASM_FRAMES=1 "$MARMOT" build -target wasip1/wasm $flags -o "$out.wasm" ./tests/wasm/frames/$prog > "$out.build" 2>&1; then
			echo "FAIL $prog $mode: marmot build"
			cat "$out.build"
			fail=1
			continue
		fi
		"$NODE" --no-warnings tests/wasm/run.mjs "$out.wasm" > "$out.out" 2>&1
		if diff -u "$work/gc-$prog.out" "$out.out" > "$out.diff"; then
			echo "ok   $prog $mode"
		else
			case " $known " in
			*" $prog-$mode "*)
				echo "known $prog $mode: output differs from gc (frames can name a wrong function at -release)"
				;;
			*)
				echo "FAIL $prog $mode: output differs from gc"
				cat "$out.diff"
				fail=1
				;;
			esac
		fi
	done
done
exit $fail
