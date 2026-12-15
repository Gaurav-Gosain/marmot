#!/bin/sh
# corpus.sh: re-check go-escape and go-bce on real compiler output for every program in the
# given directories (default tests/run/core).
#   verify/check/corpus.sh [-modules] [dir ...]
# Without -modules each program's own package is checked: the module that -emit mlir gives.
# With -modules each program is also built -release, and every package module that the builds
# compile is checked as well: runtime, std and the program's other packages, from the MLIR cache
# or, for a module that is not cached, from the build's work directory (-work). The
# builds run with MARMOT_BCE_REPORT, and the report lines of the checked modules must be the set
# of lines the backend wrote. This shows that the checked modules are the ones the backend compiled.
# The builds use a private root (a copy of build/bin, build/lib and lib) with an empty cache.
# For each program: marmot emits go dialect MLIR; marmot-opt runs the go passes in the order
# of the backend pipeline, so each checked pass sees the input it sees in a -release build:
#   go-target-layout                      the x86-64 Linux data layout the go passes need
#   go-strings, go-devirt, go-bool-pack   (not checked yet)
#   go-escape                             verify/check -escape: every allocation put on the
#                                         stack and every go.noescape summary
#   go-bce with its report                verify/check -report: every claimed removal, and
#                                         that the report names exactly the removed checks
# Exit 1 if a checker rejects a decision or a program does not build, 2 on a setup error.
# A dir holding go.mod is built as one module (tests/world/NAME); any other dir is walked for
# single-file programs (*.go at any depth, as in tests/run/std/PKG).
# Environment:
#   CORPUS_BIN      directory holding marmot and marmot-opt (default build/bin of this tree)
#   CORPUS_J        programs checked at once (default 4)
#   CORPUS_SKIP_OK  names (as printed) that may fail to build, space separated
#   CORPUS_TIMEOUT  seconds per step (default 300; 0 turns the limit off, for freezable jobs,
#                   whose frozen time a timer would count)
set -u
export MARMOT_OUTPUT=plain # plain compiler output whoever runs this
cd "$(dirname "$0")/../.." || exit 2
R=$(pwd)
export GOCACHE="$R/.work/gocache" # build cache inside the repo
BIN=${CORPUS_BIN:-$R/build/bin}
T=${CORPUS_TIMEOUT:-300}

# -build WORKDIR NAME DIR TARGET: build one program -release with MARMOT_BCE_REPORT (for
# -modules); prints "built NAME" or "nobuild NAME"
if [ "${1:-}" = -build ]; then
	W=$2 name=$3 dir=$4 target=$5
	# -work keeps the modules that do not go to the MLIR cache; the cache is not trimmed
	if (cd "$dir" && MARMOT_ROOT="$W/root" MARMOT_CACHE_MAX_MB=1048576 MARMOT_BCE_REPORT="$W/build.lines" timeout "$T" "$BIN/marmot" build -release -work -o "$W/$name.exe" "$target" >"$W/$name.log" 2>&1); then
		wd=$(sed -n 's/^WORK=//p' "$W/$name.log" | head -1)
		for f in "$wd"/m[0-9]*.mlir; do
			[ -f "$f" ] && mv "$f" "$W/w/$name-$(basename "$f")"
		done
		[ -n "$wd" ] && rm -rf "$wd"
		echo "built $name"
		rm -f "$W/$name.exe" "$W/$name.log"
	else
		wd=$(sed -n 's/^WORK=//p' "$W/$name.log" | head -1)
		[ -n "$wd" ] && rm -rf "$wd"
		echo "nobuild $name"
	fi
	exit 0
fi

# -one WORKDIR NAME DIR TARGET: check one program; prints one result line
# "ok NAME REMOVALS STACK", "nobuild NAME" or "bad NAME: WHY"
# -mod WORKDIR NAME FILE: check one cached package module the same way (NAME is m/KEY); its
# report stays in WORKDIR/NAME.report for the comparison with the build's report
if [ "${1:-}" = -one ] || [ "${1:-}" = -mod ]; then
	mode=$1 W=$2 name=$3
	in="$W/$name.mlir" s1="$W/$name.s1.mlir" pre="$W/$name.pre.mlir" post="$W/$name.bce.mlir" rep="$W/$name.report"
	if [ "$mode" = -mod ]; then
		in=$4
		: >"$W/$name.log"
	elif ! (cd "$4" && timeout "$T" "$BIN/marmot" build -O 2 -nocache -dialect=go -emit mlir -o "$in" "$5" >"$W/$name.log" 2>&1); then
		echo "nobuild $name"
		exit 0
	fi
	if ! timeout "$T" "$BIN/marmot-opt" --go-target-layout --go-strings --go-devirt --go-bool-pack "$in" >"$s1" 2>>"$W/$name.log"; then
		echo "bad $name: marmot-opt (passes before go-escape) failed"
		exit 0
	fi
	if ! timeout "$T" "$BIN/marmot-opt" --go-escape "$s1" >"$pre" 2>>"$W/$name.log"; then
		echo "bad $name: marmot-opt --go-escape failed"
		exit 0
	fi
	eout=$(timeout "$T" "$W/check" -escape -before "$s1" -after "$pre" 2>&1)
	case "$eout" in
	*" 0 rejected") ;;
	*) printf 'bad %s: go-escape: %s\n' "$name" "$(echo "$eout" | head -20)"; exit 0 ;;
	esac
	stack=$(echo "$eout" | sed -n 's/^check: \([0-9]*\) stack allocations.*/\1/p')
	: >"$rep"
	if ! timeout "$T" "$BIN/marmot-opt" --go-bce="report=$rep" "$pre" >"$post" 2>>"$W/$name.log"; then
		echo "bad $name: marmot-opt --go-bce failed"
		exit 0
	fi
	out=$(timeout "$T" "$W/check" -report "$rep" -before "$pre" -after "$post" 2>&1)
	case "$out" in
	*" 0 without justification")
		echo "ok $name $(wc -l <"$rep") ${stack:-0}"
		rm -f "$s1" "$pre" "$post" "$W/$name.log"
		[ "$mode" = -mod ] || rm -f "$in"
		[ "$mode" = -mod ] || rm -f "$rep" ;;
	*) printf 'bad %s: go-bce: %s\n' "$name" "$(echo "$out" | head -20)" ;;
	esac
	exit 0
fi

modules=0
if [ "${1:-}" = -modules ]; then modules=1; shift; fi
[ -x "$BIN/marmot" ] && [ -x "$BIN/marmot-opt" ] || { echo "corpus: no marmot or marmot-opt in $BIN"; exit 2; }
# one work dir per run, so runs in the same tree do not overwrite each other; it is removed
# when the run passes and kept (its path printed) for inspection when it fails
mkdir -p .work/verify
W=$(mktemp -d "$R/.work/verify/corpus.XXXXXX") || exit 2
trap 'rm -rf "$W"; exit 130' INT TERM HUP # a killed run leaves no work dir
go build -o "$W/check" ./verify/check || exit 2

# the work list: NAME TAB DIR TAB TARGET per program
for dir in "${@:-tests/run/core}"; do
	if [ -f "$dir/go.mod" ]; then
		printf '%s\t%s\t.\n' "$(basename "$dir")" "$R/$dir"
		continue
	fi
	for f in $(find "$dir" -name vendor -prune -o -name testdata -prune -o -name '*.go' -print | sort); do
		p=$(echo "${f#"$dir"/}" | sed 's/\.go$//; s|/|_|g')
		printf '%s\t%s\t%s\n' "$p" "$R/$(dirname "$f")" "$(basename "$f")"
	done
done >"$W/list"
# xargs splits on blanks; names and paths in the corpus have none
# -modules also checks each program's own package at -O 2, as without it; the comparison below
# uses the -release modules only (the build's work dir holds the program's own package)
tr '\t' ' ' <"$W/list" | xargs -P "${CORPUS_J:-4}" -n 3 sh "$R/verify/check/corpus.sh" -one "$W" >"$W/results"
if [ $modules = 1 ]; then
	# the builds use a private root with an empty cache, so every module they compile is in
	# its MLIR cache afterwards (a file name is its key)
	src=${MARMOT_ROOT:-$R}
	mkdir -p "$W/root/build" && cp -R "$src/build/bin" "$src/build/lib" "$W/root/build/" && cp -R "$src/lib" "$W/root/" || exit 2
	cache=$W/root/build/cache/mlir
	: >"$W/build.lines"
	mkdir -p "$W/w"
	tr '\t' ' ' <"$W/list" | xargs -P "${CORPUS_J:-4}" -n 3 sh "$R/verify/check/corpus.sh" -build "$W" >"$W/builds"
	grep '^nobuild ' "$W/builds" | sed 's/^nobuild /nobuild release:/' >>"$W/results"
	mkdir -p "$W/m"
	find "$cache" "$W/w" -name '*.mlir' 2>/dev/null | sort | while read -r f; do
		printf 'm/%s %s\n' "$(basename "$f" .mlir)" "$f"
	done >"$W/modules"
	echo "corpus: $(grep -c '^built ' "$W/builds") programs built -release, $(wc -l <"$W/modules") package modules"
	xargs -P "${CORPUS_J:-4}" -n 2 sh "$R/verify/check/corpus.sh" -mod "$W" <"$W/modules" >>"$W/results"
fi

known=" ${CORPUS_SKIP_OK:-} "
st=0 n=0 rem=0 stk=0 nob=0
while read -r kind name rest; do
	case $kind in
	ok) n=$((n + 1)); rem=$((rem + ${rest% *})); stk=$((stk + ${rest#* })) ;;
	nobuild)
		nob=$((nob + 1))
		case "$known" in
		*" $name "*) echo "$name: does not build (known)" ;;
		*) echo "$name: does not build (log kept in $W/$name.log)"; st=1 ;;
		esac ;;
	*) echo "$name $rest"; st=1 ;;
	esac
done <"$W/results"
if [ $modules = 1 ]; then
	# the checked modules must be the ones the backend compiled: the same set of report lines
	# (the builds compile a shared module more than once, so the build's lines repeat)
	# find, not a glob: a large corpus has more report files than one command line holds
	find "$W/m" -name '*.report' -exec cat {} + | sort -u >"$W/modules.lines"
	sort -u "$W/build.lines" >"$W/build.sorted"
	if ! cmp -s "$W/modules.lines" "$W/build.sorted"; then
		echo "corpus: the report lines of the checked modules ($(wc -l <"$W/modules.lines")) differ from the build's ($(wc -l <"$W/build.sorted")):"
		diff "$W/build.sorted" "$W/modules.lines" | head -20
		st=1
	else
		echo "corpus: the checked modules give the build's $(wc -l <"$W/build.sorted") report lines"
	fi
fi
# a run that checked nothing fails: no program built or none was found
[ "$n" -gt 0 ] || { echo "corpus: no program or module checked"; st=2; }
# a checker that checked nothing over the corpus did not run
[ "$rem" -gt 0 ] || { echo "corpus: the go-bce checker checked no removal"; st=2; }
[ $modules = 1 ] && what="programs and modules" || what=programs
echo "corpus: $n $what, $stk stack allocations and $rem check removals checked, $nob not built, status $st"
if [ "$st" = 0 ]; then rm -rf "$W"; else echo "corpus: work dir kept in $W"; fi
exit $st
