#!/bin/sh
# ssacheck.sh: build every program in the given directories (default tests/run/core) with the
# frontend's in-process checkers on (MARMOT_PASSCHECK=all, verify/ssacheck): each stack decision
# of the frontend escape analysis and each variable put in a pointer-free section is
# re-checked on the SSA it was made on. A rejected decision fails that build.
#   verify/check/ssacheck.sh [dir ...]
# Builds run in the modes of SSACHECK_MODES (default "dev release"), with -nocache, so every
# package is compiled and checked. Exit 1 if a checker rejects a decision, a program that
# builds without the checkers does not build with them, or none was checked; 2 on a setup error.
# A program that does not build at all, a checker that checked nothing over the corpus, and a
# program with no result line also fail: each would mean that less was checked than listed.
# Environment: CORPUS_BIN (directory holding marmot; default build/bin), CORPUS_J (programs
# at once, default 4), SSACHECK_MODES, SSACHECK_MAX_NOBUILD (programs that may not build,
# default 0).
set -u
export MARMOT_OUTPUT=plain
cd "$(dirname "$0")/../.." || exit 2
R=$(pwd)
BIN=${CORPUS_BIN:-$R/build/bin}

# -one WORKDIR MODE NAME DIR TARGET: prints "ok NAME MODE", "nobuild NAME MODE" or "reject NAME MODE: WHY"
if [ "${1:-}" = -one ]; then
	W=$2 mode=$3 name=$4 dir=$5 target=$6
	case $mode in dev) f="" ;; release) f="-release" ;; *) f="-O $mode" ;; esac
	log="$W/$name.$mode.log"
	# shellcheck disable=SC2086 # f is one flag or none
	if (cd "$dir" && MARMOT_PASSCHECK=all MARMOT_PASSCHECK_LOG="$W/vlog" "$BIN/marmot" build $f -nocache -o "$W/$name.$mode.exe" "$target" >"$log" 2>&1); then
		echo "ok $name $mode"
		rm -f "$log" "$W/$name.$mode.exe"
	elif grep -q "checker rejects" "$log"; then
		printf 'reject %s %s: %s\n' "$name" "$mode" "$(grep -m 3 "checker rejects" "$log" | cut -c1-400)"
	elif (cd "$dir" && MARMOT_PASSCHECK=0 "$BIN/marmot" build $f -nocache -o "$W/$name.$mode.exe" "$target" >/dev/null 2>&1); then
		echo "reject $name $mode: builds with MARMOT_PASSCHECK=0, fails with the checkers on (log $log)"
	else
		echo "nobuild $name $mode"
		rm -f "$log"
	fi
	rm -f "$W/$name.$mode.exe"
	exit 0
fi

[ -x "$BIN/marmot" ] || { echo "ssacheck: no marmot in $BIN"; exit 2; }
mkdir -p .work/verify || exit 2
W=$(mktemp -d "$R/.work/verify/ssacheck.XXXXXX") || exit 2
trap 'rm -rf "$W"; exit 130' INT TERM HUP
for dir in "${@:-tests/run/core}"; do
	[ -d "$dir" ] || { echo "ssacheck: no directory $dir" >&2; rm -rf "$W"; exit 2; }
	# Check both commands separately. A failed find may have printed a
	# partial list, and sort would still exit successfully on that input.
	if [ ! -f "$dir/go.mod" ]; then
		if ! find "$dir" -name vendor -prune -o -name testdata -prune -o -name '*.go' -print >"$W/files" ||
			! sort "$W/files" >"$W/sorted"; then
			echo "ssacheck: cannot list programs in $dir" >&2
			rm -rf "$W"
			exit 2
		fi
	fi
	for mode in ${SSACHECK_MODES:-dev release}; do
		if [ -f "$dir/go.mod" ]; then
			printf '%s %s %s .\n' "$mode" "$(basename "$dir")" "$R/$dir"
			continue
		fi
		while IFS= read -r f; do
			p=$(echo "${f#"$dir"/}" | sed 's/\.go$//; s|/|_|g')
			printf '%s %s %s %s\n' "$mode" "$p" "$R/$(dirname "$f")" "$(basename "$f")"
		done <"$W/sorted"
	done
done >"$W/list" || exit 2
xargs -P "${CORPUS_J:-4}" -n 4 sh "$R/verify/check/ssacheck.sh" -one "$W" <"$W/list" >"$W/results"
xst=$?
st=0 n=0 nob=0
[ "$xst" = 0 ] || { echo "ssacheck: xargs exit $xst (a worker failed)"; st=2; }
want=$(wc -l <"$W/list")
got=$(wc -l <"$W/results")
[ "$want" = "$got" ] || { echo "ssacheck: $got results for $want builds"; st=2; }
while read -r kind name mode rest; do
	case $kind in
	ok) n=$((n + 1)) ;;
	nobuild) nob=$((nob + 1)) ;;
	*) echo "$name $mode $rest"; st=1 ;;
	esac
done <"$W/results"
[ "$n" -gt 0 ] || { echo "ssacheck: no program checked"; st=2; }
[ "$nob" -le "${SSACHECK_MAX_NOBUILD:-0}" ] || { echo "ssacheck: $nob builds fail with and without the checkers"; st=1; }
sums=$(awk '{for (i = 3; i <= NF; i++) { split($i, a, "="); s[a[1]] += a[2] }} END {for (k in s) printf "%s=%d ", k, s[k]}' "$W/vlog" 2>/dev/null)
# A checker that checked nothing over the whole corpus did not run (MARMOT_PASSCHECK lost on the
# way, or a hook removed): that is a failure, not "0 rejects".
# Every counter of the log is in one of two lists: a new counter must be added to one of them.
must="escape noptr bigval bigread defer roconv deadinit deferelide staticload maplit appendmake buf"
# may be 0: escape_skipped counts decisions the checker could not check; byvalue, region and
# mapfuse count the decisions of switches that are off by default (MARMOT_BYVALUE,
# MARMOT_REGIONS, MARMOT_MAPFUSE). A run with MARMOT_REGIONS=1 or MARMOT_MAPFUSE=1 (or
# MARMOT_LIFETIME=all) must check some of that switch's decisions.
may="escape_skipped byvalue"
if [ "${MARMOT_LIFETIME:-}" = all ] || [ "${MARMOT_REGIONS:-}" = 1 ]; then must="$must region"; else may="$may region"; fi
if [ "${MARMOT_LIFETIME:-}" = all ] || [ "${MARMOT_MAPFUSE:-}" = 1 ]; then must="$must mapfuse"; else may="$may mapfuse"; fi
for k in $must; do
	case " $sums" in *" $k="[1-9]*) ;; *) echo "ssacheck: the $k checker checked nothing"; st=2 ;; esac
done
for kv in $sums; do
	k=${kv%%=*}
	case " $must $may " in *" $k "*) ;; *) echo "ssacheck: the counter $k is in neither list of ssacheck.sh"; st=2 ;; esac
done
echo "ssacheck: $n builds checked ($sums), $nob not built, status $st"
if [ "$st" = 0 ]; then rm -rf "$W"; else echo "ssacheck: work dir kept in $W"; fi
exit $st
