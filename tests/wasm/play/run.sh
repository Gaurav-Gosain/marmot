#!/bin/sh
# run.sh: build the examples of the /play page with marmot and run each for
# at most 2 s under Node with the /play WASI host (tests/wasm/run.mjs with
# MARMOT_WASM_HOST=browser), standard input closed. An example that imports
# package web builds with -target web and does not run.
#
#   sh tests/wasm/play/run.sh EXAMPLES OUT [MODE...]   modes: dev (default), O2, release
#
# EXAMPLES is the directory of the examples (scripts/play in the docs
# checkout): NAME.go or NAME.mgo, with NAME.mod and NAME.sum for an example
# with modules of its own. OUT gets NAME-MODE.out (standard output),
# NAME-MODE.err (standard error) and NAME-MODE.status ("build failed",
# "built" for a web example, or how the run ended: "exit N", "signal NAME",
# or "cut" after 2 s). An example in experr must fail to build with its
# expected message: its status is "build error as expected", or "no build
# error" when it builds or fails with another message. cmp.sh compares two
# OUT directories. Prints one line per example and mode. Exit status 0 unless the setup fails.
#
# MARMOT_BIN names the marmot binary (default build/bin/marmot). NODE names
# node (default node on PATH).
set -u
cd "$(dirname "$0")/../../.." || exit 2
here=$(pwd)
MARMOT=${MARMOT_BIN:-build/bin/marmot}
case $MARMOT in /*) ;; *) MARMOT=$here/$MARMOT ;; esac
NODE=${NODE:-node}
. tests/wasm/setup.sh
need_marmot; need_node
[ $# -ge 2 ] || setup_fail "run.sh needs EXAMPLES and OUT: sh tests/wasm/play/run.sh EXAMPLES OUT [MODE...]"
[ -d "$1" ] || setup_fail "no examples directory $1"
ex=$1 out=$2
shift 2
modes=${*:-dev}
# experr: NAME|TEXT per line, the examples that show a compile error and a
# text their standard error must hold.
experr="error|method Area has pointer receiver"
mkdir -p "$out" || exit 2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for f in "$ex"/*.go "$ex"/*.mgo; do
	[ -f "$f" ] || continue
	name=$(basename "$(basename "$f" .go)" .mgo)
	d=$work/$name
	mkdir -p "$d"
	case $f in
	*.mgo)
		printf 'module play\n\ngo 1.24\n' > "$d/go.mod"
		cp "$f" "$d/main.mgo"
		(cd "$d" && "$MARMOT" gen main.mgo > gen.log 2>&1 && rm main.mgo) ;;
	*)
		cp "$f" "$d/main.go"
		if [ -f "$ex/$name.mod" ]; then
			cp "$ex/$name.mod" "$d/go.mod"
			cp "$ex/$name.sum" "$d/go.sum"
		else
			printf 'module play\n\ngo 1.24\n' > "$d/go.mod"
		fi ;;
	esac
	web=no
	grep -Eq '"github.com/Gaurav-Gosain/marmot/web(/webgl|/wgpu)?"' "$f" && web=yes
	for mode in $modes; do
		case $mode in dev) flags= ;; O2) flags="-O 2" ;; release) flags=-release ;; *) setup_fail "unknown mode $mode" ;; esac
		o=$out/$name-$mode
		rm -f "$o.out" "$o.err" "$o.status"
		if [ $web = yes ]; then
			# shellcheck disable=SC2086
			if (cd "$d" && "$MARMOT" build -trimpath -target web $flags -o "$mode-web" .) > "$o.err" 2>&1; then
				echo built > "$o.status"
				: > "$o.out"
			else
				echo "build failed" > "$o.status"
			fi
		else
			# shellcheck disable=SC2086
			if (cd "$d" && "$MARMOT" build -trimpath -target wasip1/wasm $flags -o "$mode.wasm" .) > "$o.err" 2>&1; then
				MARMOT_WASM_HOST=browser "$NODE" tests/wasm/play/limit.mjs 2000 "$o.status" \
					"$NODE" tests/wasm/run.mjs "$d/$mode.wasm" > "$o.out" 2> "$o.err"
			else
				echo "build failed" > "$o.status"
			fi
		fi
		[ -f "$o.out" ] || : > "$o.out"
		want=$(printf '%s\n' "$experr" | sed -n "s/^$name|//p")
		if [ -n "$want" ]; then
			if [ "$(cat "$o.status")" = "build failed" ] && grep -qF "$want" "$o.err"; then
				echo "build error as expected" > "$o.status"
			else
				echo "no build error" > "$o.status"
			fi
		fi
		echo "$name $mode: $(cat "$o.status") ($(wc -c < "$o.out" | tr -d ' ') bytes out)"
	done
done
