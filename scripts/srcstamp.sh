#!/bin/sh
# Source stamps of marmot build products. A stamp is one line,
# "src HASH rev REV": HASH is the sha256 of the sorted "sha256  path" lines
# (the listing) of the files that the product is built from.
# internal/driver/srcstamp.go computes the same hash, and marmot stops when a
# product is older than the sources in its root.
#
#   srcstamp.sh PART                    print the stamp
#   srcstamp.sh touch PART LIST         touch the files whose content differs
#                                       from LIST, the listing of the last build
#   srcstamp.sh write PART LIST STAMP   write the listing and the stamp
#   srcstamp.sh check FILE PRODUCT...   write FILE: "sha256 size name" of each
#                                       product, which marmot checks the
#                                       products against before it links them
#
# PART is backend or runtime. backend/build.sh and the runtime/core Makefile
# run touch before the build and write after it. touch is needed because ninja
# and make compare modification times, and a git archive can bring a changed
# file with an older time: the build then keeps the old object, and a stamp
# written after it would be wrong. MARMOT_SRC_REV names the revision of a tree
# without .git.
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
if command -v sha256sum >/dev/null 2>&1; then sum=sha256sum; else sum="shasum -a 256"; fi
if [ "${1:-}" = check ]; then
	out=$2
	shift 2
	: >"$out.new"
	for f in "$@"; do
		printf '%s %s %s\n' "$($sum "$f" | cut -c1-64)" "$(wc -c <"$f" | tr -d ' ')" "$(basename "$f")" >>"$out.new"
	done
	mv "$out.new" "$out"
	exit 0
fi
mode=print
case ${1:-} in touch | write) mode=$1; shift ;; esac
case ${1:-} in
backend) dirs="backend/CMakeLists.txt backend/include backend/lib backend/tools backend/tier0" ;;
runtime) dirs="runtime/core/Makefile runtime/core/include runtime/core/src runtime/core/gpu runtime/core/wasm runtime/core/race" ;;
*) echo "srcstamp.sh: give backend or runtime" >&2; exit 2 ;;
esac
# Tests and notes are not inputs of the product.
listing() { (cd "$ROOT" && find $dirs -type f ! -path '*/test/*' ! -name '*.md' 2>/dev/null | LC_ALL=C sort | xargs $sum); }
stamp() {
	h=$(printf '%s\n' "$1" | $sum | cut -c1-64)
	rev=${MARMOT_SRC_REV:-$(git -C "$ROOT" rev-parse --short=12 HEAD 2>/dev/null || echo unknown)}
	if [ -z "${MARMOT_SRC_REV:-}" ] && [ -n "$(cd "$ROOT" && git status --porcelain -- $dirs 2>/dev/null | head -1)" ]; then
		rev=$rev+modified
	fi
	echo "src $h rev $rev"
}
case $mode in
print) stamp "$(listing)" ;;
touch)
	[ -f "$2" ] || exit 0
	# comm needs both sides sorted as whole lines (the listing is sorted by path).
	LC_ALL=C sort "$2" > "$2.old"
	listing | LC_ALL=C sort > "$2.now"
	LC_ALL=C comm -13 "$2.old" "$2.now" | cut -c67- | while IFS= read -r f; do touch "$ROOT/$f"; done
	rm -f "$2.old" "$2.now" ;;
write)
	l=$(listing)
	printf '%s\n' "$l" > "$2.new" && mv "$2.new" "$2"
	stamp "$l" > "$3.new" && mv "$3.new" "$3" ;;
esac
