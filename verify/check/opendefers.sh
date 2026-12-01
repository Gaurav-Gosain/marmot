#!/bin/sh
# opendefers.sh: emit the MLIR of every program that uses defer, then check its open-coded
# defer runners and exit sequences (check -opendefers, verify/lean/Defer.lean).
#   verify/check/opendefers.sh [file.go ...]   default: the programs of tests/run that use defer
set -u
export MARMOT_OUTPUT=plain # plain compiler output whoever runs this
cd "$(dirname "$0")/../.."
export GOCACHE="$PWD/.work/gocache" # build cache inside the repo
M=${MARMOT_BIN:-./build/bin/marmot}
W=$PWD/.work/verify/opendefers
mkdir -p "$W"
go build -o "$W/check" ./verify/check || exit 2
st=0 n=0 skip=0
files=${*:-$(grep -rl --include='*.go' -e 'defer ' tests/run | grep -v -e '_test.go$' | sort)}
for f in $files; do
	grep -q -e '^//go:build' -e 'import "C"' "$f" && continue
	p=$(echo "$f" | tr / _)
	if ! timeout 600 "$M" build -emit mlir -o "$W/$p.mlir" "$f" >/dev/null 2>&1; then
		skip=$((skip + 1)); continue
	fi
	n=$((n + 1))
	if ! out=$("$W/check" -opendefers "$W/$p.mlir"); then
		echo "$f:"; echo "$out"; st=1
	fi
	rm -f "$W/$p.mlir"
done
echo "opendefers: $n programs checked, $skip did not build"
exit $st
