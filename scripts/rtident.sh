#!/bin/sh
# rtident.sh: compare two builds of runtime/core for the same target.
#
#   sh scripts/rtident.sh OLD_LIB NEW_LIB LLVM_PREFIX
#
# OLD_LIB and NEW_LIB are the build/lib directories of the two builds.
# LLVM_PREFIX holds bin/llvm-dis. librtcore.a must be the same bytes.
# rtcore.bc is compared as text from llvm-dis, without three things that
# change when the code does not: the module ID and source_filename (they
# hold the build path) and !srcloc (byte offsets of inline asm in the
# source, which move when lines are added above it). The script prints the
# first lines of a difference. Exit status 0 when both files are the same.
set -u
r=0
if cmp "$1/librtcore.a" "$2/librtcore.a"; then echo "same librtcore.a"; else echo "DIFFERENT librtcore.a"; r=1; fi
t=${TMPDIR:-/tmp}/rtident.$$; mkdir -p $t
for s in 1 2; do
	eval d=\$$s
	"$3/bin/llvm-dis" "$d/rtcore.bc" -o - | node -e '
		const src = require("fs").readFileSync(0, "utf8").split("\n");
		const loc = new Set();
		for (const l of src) for (const m of l.matchAll(/!srcloc !(\d+)/g)) loc.add(m[1]);
		const out = [];
		for (const l of src) {
			if (/^; ModuleID|^source_filename/.test(l)) continue;
			const m = l.match(/^!(\d+) = /);
			if (m && loc.has(m[1])) continue;
			out.push(l.replace(/, !srcloc !\d+/g, ""));
		}
		process.stdout.write(out.join("\n"));
	' > $t/$s.ll
done
if diff $t/1.ll $t/2.ll > $t/diff; then echo "same rtcore.bc (llvm-dis, without module ID and srcloc)"; else echo "DIFFERENT rtcore.bc"; head -30 $t/diff; r=1; fi
rm -rf $t
exit $r
