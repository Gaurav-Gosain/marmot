#!/bin/sh
# homescan.sh: list the files under DIR... that hold a home directory path (/home/ or /Users/).
#
#   scripts/dist/homescan.sh DIR...
#
# Exits 1 when a file holds one, 0 when none does. A Windows drive path, such as the
# "C:/Users/martin" in the help text of a Go package, does not count. pack.sh runs it on the
# files of a release tarball, and homescan_test.sh checks it.
set -eu
list=$(grep -rlaE '/(home|Users)/' "$@" 2>/dev/null || true)
[ -n "$list" ] || exit 0
leak=0
while IFS= read -r f; do
	# Each match with up to 3 bytes before it. A drive path is a letter and a colon, at the
	# start of a line or after a byte that is not a letter or a digit.
	if LC_ALL=C grep -aoE '.{0,3}/(home|Users)/' "$f" |
		LC_ALL=C grep -qvE '^([^A-Za-z0-9][A-Za-z]:|[A-Za-z]:)/(home|Users)/$'; then
		echo "$f"
		leak=1
	fi
done <<EOF
$list
EOF
exit $leak
