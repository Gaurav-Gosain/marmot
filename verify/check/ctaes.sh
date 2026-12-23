#!/bin/sh
# ctaes.sh: check that the AES and GHASH code of the C runtime core cannot leak key or
# data through timing. It disassembles the checked functions and fails on two patterns:
#   - a load from a data object larger than 32 bytes (a lookup table: a vector constant
#     is at most 32 bytes, and a constant pool section is allowed),
#   - a move from a vector register to a general register (the first step of a branch
#     or an address that depends on the vector data).
#   verify/check/ctaes.sh              compile runtime/core/src/aes.c at -O2 and -Os for
#                                      x86-64 and arm64 and check the objects
#   verify/check/ctaes.sh -bin FILE... check linked binaries (built with MARMOT_KEEP_SYMBOLS=1)
#   verify/check/ctaes.sh -selftest    check verify/check/testdata/ctaes_mutant.c: each of
#                                      its functions must fail
# CTAES_FUNCS is the regular expression of the checked function names (the rt_* entry
# points only dispatch on the CPU and are not checked). An object with fewer than CTAES_MIN
# of them (default 6) fails, and so does a binary with none. Exit 1 on a finding, 2 on a
# setup error.
set -u
cd "$(dirname "$0")/../.." || exit 2
R=$(pwd)
FUNCS=${CTAES_FUNCS:-'^_?(aesni_|clmul_|aesarm_|pmull_)'}  # Mach-O names start with _
# An object of aes.c must hold at least MIN checked functions (expansion, block
# encrypt and decrypt, both counter modes and GHASH): a rename that drops one
# from the check fails.
MIN=${CTAES_MIN:-6}
if [ -n "${LLVM_BIN:-}" ]; then L=$LLVM_BIN
elif [ -f "$R/build/llvm-bin" ]; then L=$(cat "$R/build/llvm-bin")
elif [ "$(uname -s)" = Darwin ]; then L=/opt/homebrew/opt/llvm@22/bin  # as runtime/core/Makefile
else L=/usr/bin; fi
CC=$L/clang OBJDUMP=$L/llvm-objdump NM=$L/llvm-nm
for t in "$CC" "$OBJDUMP" "$NM"; do [ -x "$t" ] || { echo "ctaes: no $t" >&2; exit 2; }; done
W=$(mktemp -d) || exit 2
trap 'rm -rf "$W"' EXIT

# check FILE [MIN [obj]]: prints one line per finding and "checked N FILE"; exit 1 on a
# finding. In an object (obj) the relocations name the data; the <sym> notes of the
# disassembly are only nearby symbols there, so only a linked binary uses them.
check() {
	min=${2:-1} isobj=${3:+1}
	"$NM" -S --defined-only "$1" > "$W/nm" || return 2
	awk 'NF == 4 { print $4, $2 }' "$W/nm" > "$W/sizes" || return 2
	"$OBJDUMP" -d -r --no-show-raw-insn "$1" > "$W/dis" || { echo "ctaes: objdump $1 failed" >&2; return 2; }
	awk -v funcs="$FUNCS" -v file="$1" -v sizes="$W/sizes" -v min="$min" -v isobj="${isobj:-0}" '
	BEGIN {
		while ((getline l < sizes) > 0) { split(l, a, " "); size[a[1]] = hex(a[2]) }
	}
	# hex: a hex number without strtonum (gawk only; macOS awk lacks it).
	function hex(s,   i, v) {
		s = tolower(s); sub(/^0x/, "", s); v = 0
		for (i = 1; i <= length(s); i++) v = v * 16 + index("0123456789abcdef", substr(s, i, 1)) - 1
		return v
	}
	# big(sym): sym is "name" or "name+0xOFF". In a linked binary the note names the
	# nearest symbol before the address: an address past the end of that object is
	# not in it (an unnamed constant of a merged section), and counts as small.
	function big(sym,   off) {
		off = 0
		if (match(sym, /\+0x[0-9a-f]+$/)) off = hex(substr(sym, RSTART + 1))
		sub(/[+-]0x[0-9a-f]+$/, "", sym)
		if (!isobj && (sym in size) && off >= size[sym]) return 0
		if (sym ~ /^\.rodata\.cst(4|8|16|32)$/ || sym ~ /^\.LCPI/ || sym ~ /^\.text/) return 0
		if (sym in size) return size[sym] > 32
		return 1
	}
	function report(why) { printf "%s: %s: %s: %s\n", file, fn, why, line; bad++ }
	/^[0-9a-f]+ <.*>:$/ {
		fn = $2; gsub(/[<>:]/, "", fn)
		on = fn ~ funcs
		if (on) n++
		next
	}
	!on { next }
	{ line = $0; gsub(/^[ \t]+/, "", line) }
	# Relocations of an object: calls are fine, data must be small.
	/R_(X86_64|AARCH64)_/ {
		if ($0 ~ /PLT32|CALL26|JUMP26|GOTPCREL/) next
		sym = $NF
		if (big(sym)) report("load from a table " sym)
		next
	}
	# Operands a linked binary names: <sym+off> on a non-branch instruction.
	!isobj && /<[^>]+>/ && $0 !~ /\t(j[a-z]+|call[a-z]*|b|bl|b\.[a-z]+|cbn?z|tbn?z|ret)[ \t]/ {
		s = $0; sub(/.*</, "", s); sub(/>.*/, "", s)
		f = s; sub(/[+-]0x[0-9a-f]+$/, "", f)
		if (f != fn && big(s)) report("load from a table " s)
	}
	# Vector to general register moves (x86-64, arm64).
	/\t(v?movd|v?movq)[ \t]+%[xyz]mm[0-9]+, *%[re]/ { report("vector to general register"); next }
	/\tv?(pextr[bwdq]|pmovmskb|movmskp[sd]|ptest|testp[sd])[ \t]/ { report("vector to general register"); next }
	/\t(umov|smov)[ \t]/ { report("vector to general register"); next }
	/\tfmov[ \t]+[wx][0-9]+, *[dsh][0-9]+/ { report("vector to general register"); next }
	/\tmov[ \t]+[wx][0-9]+, *v[0-9]+\./ { report("vector to general register"); next }
	END {
		printf "checked %d functions in %s\n", n, file
		if (n < min) { printf "ctaes: %d functions match %s in %s, want at least %d\n", n, funcs, file, min > "/dev/stderr"; exit 2 }
		exit bad ? 1 : 0
	}' "$W/dis"
}

st=0
case "${1:-}" in
-bin)
	shift
	[ $# -gt 0 ] || { echo "ctaes: -bin needs files" >&2; exit 2; }
	for f in "$@"; do check "$f" || st=1; done
	;;
-selftest)
	m=verify/check/testdata/ctaes_mutant.c
	mutants=$(grep -o 'rt_aes_mutant_[a-z0-9_]*(' "$m" | tr -d '(' | sort -u)
	[ -n "$mutants" ] || { echo "ctaes: no mutants in $m" >&2; exit 2; }
	for fn in $mutants; do
		for tg in x86_64-linux-gnu aarch64-linux-gnu; do
			"$CC" --target=$tg -O2 -ffreestanding -std=c11 -c "$m" -o "$W/m.o" || exit 2
			rc=0
			FUNCS="^$fn\$" check "$W/m.o" 1 obj > "$W/out" 2>&1 || rc=$?
			case $rc in
			0) echo "ctaes: selftest: $fn on $tg passed, want a finding"; cat "$W/out"; st=1 ;;
			1) if ! grep -qF "$W/m.o: $fn: " "$W/out"; then cat "$W/out" >&2; exit 2; fi
			   echo "ok selftest $fn $tg: $(grep -cF "$W/m.o: $fn: " "$W/out") findings" ;;
			*) cat "$W/out" >&2; exit 2 ;;
			esac
		done
	done
	;;
"")
	for tg in x86_64-linux-gnu aarch64-linux-gnu; do
		for o in -O2 -Os; do
			"$CC" --target=$tg $o -ffreestanding -std=c11 -Iruntime/core/include -Iruntime/core/src \
				-c runtime/core/src/aes.c -o "$W/aes-$tg$o.o" || exit 2
			check "$W/aes-$tg$o.o" "$MIN" obj || st=1
		done
	done
	;;
*) echo "usage: ctaes.sh [-bin FILE... | -selftest]" >&2; exit 2 ;;
esac
exit $st
