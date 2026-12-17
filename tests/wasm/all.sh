#!/bin/sh
# all.sh: run every tests/wasm suite, so that a gate runs them all. Each
# directory in tests/wasm with a run.sh must have a line in the table
# below: a suite that is not in the table is a setup error.
#
#   sh tests/wasm/all.sh -play EXAMPLES [MODE...]   modes: dev, O2, release (default dev release)
#
# EXAMPLES is the directory of the /play examples (scripts/play in the docs
# checkout). Suites that take modes run in each mode they support. The
# js suite runs once, and once more with -release for marmot when release
# is one of the modes. All prerequisites are checked before the first
# suite runs.
#
# Prints the output of each suite after a "== NAME" line, then the suites
# that failed and the suites that stopped with a setup error. Exit status
# 0 when all pass, 1 when a suite fails, 2 on a setup error.
#
# Environment: MARMOT_BIN, NODE, GO, CHROMIUM, LLVM_BIN, as for each suite.
set -u
cd "$(dirname "$0")/../.." || exit 2
MARMOT=${MARMOT_BIN:-build/bin/marmot}
case $MARMOT in /*) ;; *) MARMOT=$(pwd)/$MARMOT ;; esac
NODE=${NODE:-node}
. tests/wasm/setup.sh
play=
modes=
while [ $# -gt 0 ]; do
	case $1 in
	-play)
		[ $# -ge 2 ] || setup_fail "-play needs a directory"
		play=$2
		shift 2 ;;
	dev | O2 | release)
		modes="$modes $1"
		shift ;;
	*) setup_fail "unknown argument $1" ;;
	esac
done
modes=${modes:- dev release}
[ -n "$play" ] || setup_fail "all.sh needs -play EXAMPLES"
[ -d "$play" ] || setup_fail "no examples directory $play"
case $play in /*) ;; *) play=$(pwd)/$play ;; esac
need_marmot
need_node
need_go
need_chromium
need_dirs web workers vec

# The suites, one per line: NAME and how it takes modes (all: every mode,
# web: dev and release, none: no modes, js and play: their own arguments).
suites="bigsize none
callback all
deepcallers none
export all
frames web
js js
memcap none
outptr none
pipe all
play play
sched all
small none
stack all
stdin all
web web
workers all"

for d in tests/wasm/*/; do
	n=$(basename "$d")
	[ -f "$d/run.sh" ] || continue
	echo "$suites" | grep -q "^$n " || setup_fail "the suite $n is not in tests/wasm/all.sh"
done

export MARMOT_BIN="$MARMOT" NODE GO
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=
setup=
# run NAME CMD...: run one suite and record how it ended.
run() {
	n=$1
	shift
	echo "== $n"
	"$@"
	r=$?
	case $r in
	0) ;;
	2) setup="$setup $n" ;;
	*) failed="$failed $n" ;;
	esac
}
printf '%s\n' "$suites" > "$work/list"
# The list is read on descriptor 3: a suite may read standard input.
while read -r n kind <&3; do
	case $kind in
	all) run "$n" sh "tests/wasm/$n/run.sh" $modes ;;
	none) run "$n" sh "tests/wasm/$n/run.sh" ;;
	web)
		m=
		for x in $modes; do case $x in dev | release) m="$m $x" ;; esac; done
		[ -n "$m" ] && run "$n" sh "tests/wasm/$n/run.sh" $m ;;
	js)
		run "$n" sh "tests/wasm/$n/run.sh"
		case " $modes " in *" release "*) MARMOT_FLAGS=-release run "$n-release" sh "tests/wasm/$n/run.sh" -marmot ;; esac ;;
	play)
		run "$n" sh "tests/wasm/$n/run.sh" "$play" "$work/play" $modes
		# play reports how each example ended. A build that fails, or an
		# example that should fail to build and does not, is a failure here.
		if grep -l -x -E 'build failed|no build error' "$work"/play/*.status 2> /dev/null | sed 's|.*/|build failed: |' | grep .; then
			failed="$failed play-build"
		fi ;;
	esac
done 3< "$work/list"
echo "failed suites:${failed:- none}"
echo "setup errors:${setup:- none}"
[ -z "$setup" ] || exit 2
[ -z "$failed" ] || exit 1
exit 0
