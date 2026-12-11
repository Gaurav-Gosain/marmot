#!/bin/sh
# tier0decide.sh: build every program of the given directories in dev mode (tier0) with
# MARMOT_TIER0_DECIDE_REPORT set, then check every branch tier0 decided before emitting code
# (check -tier0decide, tier0decide.go; the rules are verify/lean/RangeLoop.lean and go-bce B2).
#   verify/check/tier0decide.sh [dir ...]   default: tests/run
# A dir holding go.mod is built as one module; any other dir is walked for single-file programs.
# Exit 1 if the checker rejects a decision, 2 on a setup error. Programs that do not build in
# dev mode are counted and skipped (the conformance suite owns them).
# Environment: CORPUS_BIN (directory holding marmot, default build/bin), CORPUS_TIMEOUT
# (seconds per build, default 300; 0 turns the limit off, for freezable jobs).
set -u
export MARMOT_OUTPUT=plain # plain compiler output whoever runs this
cd "$(dirname "$0")/../.." || exit 2
R=$(pwd)
export GOCACHE="$R/.work/gocache" # build cache inside the repo
BIN=${CORPUS_BIN:-$R/build/bin}
T=${CORPUS_TIMEOUT:-300}
W=$R/.work/verify/tier0decide
rm -rf "$W" && mkdir -p "$W" || exit 2
go build -o "$W/check" ./verify/check || exit 2
[ $# -eq 0 ] && set -- tests/run
lim() { if [ "$T" = 0 ]; then "$@"; else timeout "$T" "$@"; fi; }
st=0 n=0 skip=0 funcs=0 dec=0
# one NAME DIR TARGET: build one program (-nocache, so tier0 runs on every function) and check
one() {
	rep="$W/$1.report"
	if ! (cd "$2" && MARMOT_TIER0_DECIDE_REPORT="$rep" lim "$BIN/marmot" build -nocache -o "$W/$1.exe" "$3" >"$W/$1.log" 2>&1); then
		skip=$((skip + 1))
		rm -f "$rep"
		return
	fi
	n=$((n + 1))
	if [ -s "$rep" ]; then
		out=$("$W/check" -tier0decide "$rep")
		rc=$?
		last=$(echo "$out" | tail -1)
		set -- "$1" $last
		funcs=$((funcs + $3)) dec=$((dec + $5))
		if [ $rc != 0 ]; then
			echo "$1:"
			echo "$out"
			st=1
			return
		fi
	fi
	rm -f "$rep" "$W/$1.exe" "$W/$1.log"
}
for d in "$@"; do
	if [ -f "$d/go.mod" ]; then
		one "$(echo "$d" | tr / _)" "$d" .
		continue
	fi
	for f in $(find "$d" -name '*.go' ! -name '*_test.go' | sort); do
		grep -q -e '^//go:build' -e 'import "C"' "$f" && continue
		one "$(echo "$f" | tr / _)" "$(dirname "$f")" "$(basename "$f")"
	done
done
echo "tier0decide: $n programs, $funcs functions, $dec decided branches checked, $skip did not build, status $st"
exit $st
