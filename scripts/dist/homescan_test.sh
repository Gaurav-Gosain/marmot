#!/bin/sh
# homescan_test.sh: checks homescan.sh on files that do and do not hold a home path.
#
#   scripts/dist/homescan_test.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
fail=0
# check WANT NAME CONTENT: WANT is pass (no home path found) or fail.
check() {
	mkdir -p "$t/$2"
	printf '%b' "$3" >"$t/$2/f"
	if sh "$here/homescan.sh" "$t/$2" >"$t/out" 2>&1; then got=pass; else got=fail; fi
	if [ "$got" = "$1" ]; then echo "ok    $2"; else echo "FAIL  $2: want $1, got $got"; cat "$t/out"; fail=1; fi
}
check pass none 'no paths here\n'
check pass drive 'instead of \\ will usually also work: "C:/Users/martin".\n'
check pass drive-start 'C:/Users/x\n'
check pass drive-binary '\000\001D:/home/x\000'
check fail users '/Users/runner/work/marmot\n'
check fail home 'x /home/runner/go/src\n'
check fail home-start '/home/runner\n'
check fail include '-I/home/runner/include\n'
check fail path-list 'PATH=/bin:/home/runner/bin\n'
check fail binary '\000\001/Users/runner\000'
check fail drive-and-real 'C:/Users/x and /Users/runner\n'
[ $fail = 0 ] && echo "homescan_test: ok"
exit $fail
