#!/bin/sh
# ctbranch.sh: check that the constant-time P-256 code of the C runtime core is straight
# line. It compiles runtime/core/src/p256.c at -O2 and -Os for x86-64 and arm64, then
# disassembles the checked functions and fails on these patterns:
#   - a conditional branch (its direction can depend on a secret value),
#   - a call (a library routine, such as a 128-bit multiply, need not be constant time),
#   - in a function whose name has "select" (a table lookup with a secret index): a load
#     with a register index, or fewer loads than table entries (16, or 32 for
#     select_affine), because a constant-time select reads every entry.
#   verify/check/ctbranch.sh             check the objects of p256.c
#   verify/check/ctbranch.sh -selftest   check verify/check/testdata/ctbranch_mutant.c:
#                                        each of its functions must fail
# CTBRANCH_FUNCS is the regular expression of the checked names. An object with fewer than
# CTBRANCH_MIN of them (default 12: the field functions and the point functions) fails. Exit 1 on a finding, 2 on a
# setup error.
set -u
cd "$(dirname "$0")/../.." || exit 2
R=$(pwd)
FUNCS=${CTBRANCH_FUNCS:-'^_?rt_p256_'}  # Mach-O names start with _
MIN=${CTBRANCH_MIN:-12}
if [ -n "${LLVM_BIN:-}" ]; then L=$LLVM_BIN
elif [ -f "$R/build/llvm-bin" ]; then L=$(cat "$R/build/llvm-bin")
elif [ "$(uname -s)" = Darwin ]; then L=/opt/homebrew/opt/llvm@22/bin  # as runtime/core/Makefile
else L=/usr/bin; fi
CC=$L/clang OBJDUMP=$L/llvm-objdump
for t in "$CC" "$OBJDUMP"; do [ -x "$t" ] || { echo "ctbranch: no $t" >&2; exit 2; }; done
W=$(mktemp -d) || exit 2
trap 'rm -rf "$W"' EXIT

# check FILE MIN: prints one line per finding and "checked N FILE"; exit 1 on a finding.
check() {
	"$OBJDUMP" -d --no-show-raw-insn "$1" > "$W/dis" || { echo "ctbranch: objdump $1 failed" >&2; return 2; }
	awk -v funcs="$FUNCS" -v file="$1" -v min="$2" '
	/^[0-9a-f]+ <.*>:$/ {
		endfn()
		name = $2; gsub(/[<>:]/, "", name)
		in_fn = name ~ funcs
		if (in_fn) n++
		sel = in_fn && name ~ /select/
		need = name ~ /select_affine/ ? 32 : 16
		loads = 0
		next
	}
	!in_fn || NF < 2 { next }
	{
		line = $0; sub(/^[ \t]*[0-9a-f]+:[ \t]*/, "", line)
		split(line, w, /[ \t]+/); op = w[1]
		if (op ~ /^j/ && op != "jmp" && op != "jmpq") { print file ": " name ": conditional branch: " line; bad = 1 }
		else if (op ~ /^b\./ || op == "cbz" || op == "cbnz" || op == "tbz" || op == "tbnz") { print file ": " name ": conditional branch: " line; bad = 1 }
		else if (op == "call" || op == "callq" || op == "bl" || op == "blr") { print file ": " name ": call: " line; bad = 1 }
		if (sel && op !~ /^nop/) {  # padding nops have memory operands
			args = substr(line, length(op) + 1)
			# x86 (AT&T): the memory operand is a source unless it is the last one.
			# arm64: the ld* instructions.
			last = args; sub(/.*,/, "", last)
			if ((index(args, "(") && !index(last, "(")) || op ~ /^ld/) loads++
			if (args ~ /\(%[a-z0-9]*,%[a-z0-9]+/ || args ~ /\[[xw][0-9]+, *[xw][0-9]+/) { print file ": " name ": load with a register index: " line; bad = 1 }
		}
	}
	# endfn checks the load count of the select function that ends here.
	function endfn() {
		if (sel && loads < need) { print file ": " name ": " loads " loads, fewer than the " need " table entries"; bad = 1 }
		sel = 0
	}
	END {
		endfn()
		printf "checked %d functions in %s\n", n, file
		if (n < min) { print file ": fewer than " min " checked functions"; exit 1 }
		exit bad
	}' "$W/dis"
}

flags() { echo "-target $1 -ffreestanding -fno-stack-protector -I runtime/core/include -I runtime/core/src -c"; }

if [ "${1:-}" = -selftest ]; then
	st=0
	for t in x86_64-linux-gnu aarch64-linux-gnu; do
		"$CC" $(flags $t) -O2 -o "$W/m.o" verify/check/testdata/ctbranch_mutant.c || exit 2
		for f in rt_p256_mutant_loop rt_p256_mutant_call rt_p256_mutant_select; do
			if CTBRANCH_FUNCS="^_?$f$" CTBRANCH_MIN=1 check "$W/m.o" 1 > "$W/out"; then
				echo "selftest $f $t: not caught"; st=1
			else
				echo "ok selftest $f $t: $(grep -v -c '^checked' "$W/out") findings"
			fi
		done
	done
	exit $st
fi

st=0
for t in x86_64-linux-gnu aarch64-linux-gnu; do
	for o in -O2 -Os; do
		obj=$W/p256-$t$o.o
		"$CC" $(flags $t) $o -o "$obj" runtime/core/src/p256.c || { echo "ctbranch: compile $t $o failed" >&2; exit 2; }
		check "$obj" "$MIN" || st=1
	done
done
exit $st
