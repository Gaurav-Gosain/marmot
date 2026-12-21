#!/bin/sh
# gate.sh: run every per-compile checker of verify/check over the corpus. The host gate runs it
# (at.sh REV vcheck). Each checker validates the decisions its pass makes against the proved
# or stated rule, and fails on a change it cannot account for.
#   verify/check/gate.sh [dir ...]   default: tests/run and every module in tests/world
# Checkers: go-escape and go-bce (corpus.sh -modules: every package module of a -release build,
# runtime and std included); the frontend escape analysis and pointer-free
# sections (ssacheck.sh, in-process, MARMOT_PASSCHECK=all); the branches tier0 decides in dev
# builds (tier0decide.sh); the AES and GHASH code of the C runtime core: no table loads, no
# vector data in general registers, and the mutants it must reject (ctaes.sh); the P-256
# field code of the C runtime core: no conditional branch, no call, and its mutants
# (ctbranch.sh).
# The last line sums up every checker, so the tail of the log always shows the counts.
# Exit 1 if any checker rejects a decision or a program does not build, 2 on a setup error.
# Environment: CORPUS_BIN, CORPUS_J, CORPUS_SKIP_OK as in corpus.sh, SSACHECK_MODES as in
# ssacheck.sh. CORPUS_TIMEOUT defaults to 0 (no per-step limit) here, so the gate can run as a
# freezable job.
set -u
cd "$(dirname "$0")/../.." || exit 2
export CORPUS_TIMEOUT="${CORPUS_TIMEOUT:-0}"
if [ $# -eq 0 ]; then
	set -- tests/run
	for m in tests/world/*/; do
		[ -f "$m/go.mod" ] && set -- "$@" "${m%/}"
	done
fi
st=0 sum=""
# run LABEL SCRIPT DIR...: run one checker script over the dirs and keep its summary line
run() {
	label=$1 script=$2
	shift 2
	echo "== $label"
	start=$(date +%s)
	out=$(mktemp) || exit 2
	sh "verify/check/$script" "$@" >"$out" 2>&1
	rc=$?
	cat "$out"
	last=$(tail -1 "$out")
	rm -f "$out"
	echo "$label: exit $rc, $(($(date +%s) - start)) s"
	[ "$rc" = 0 ] || st=1
	sum="$sum
  $label (exit $rc): $last"
}
run "go-escape, go-bce" corpus.sh -modules "$@"
run "frontend ssacheck" ssacheck.sh "$@"
run "tier0 decisions" tier0decide.sh "$@"
run "constant-time AES" ctaes.sh
run "constant-time AES mutants" ctaes.sh -selftest
run "constant-time P-256 field" ctbranch.sh
run "constant-time P-256 mutants" ctbranch.sh -selftest
echo "gate summary:$sum"
echo "gate: status $st"
exit $st
