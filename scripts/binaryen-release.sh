#!/bin/sh
# binaryen-release.sh: the binaryen release whose wasm-opt the release tarballs ship
# (scripts/dist/pack.sh). Prints the directory of the unpacked release, after it downloads,
# checks and unpacks it the first time.
#
#   scripts/binaryen-release.sh        print the release directory
#
# Downloads go to MARMOT_LLVM_CACHE/binaryen (default ~/.cache/marmot/llvm/binaryen), and
# are removed after the unpack unless MARMOT_LLVM_KEEP=1. A tarball is used only when its
# sha256 is in scripts/binaryen-release.sha256. binaryen publishes no attestation: a row
# there is the .sha256 file of the release, checked against a download.
set -eu
VERSION=130
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CACHE=${MARMOT_LLVM_CACHE:-$HOME/.cache/marmot/llvm}/binaryen

die() { echo "binaryen-release.sh: $*" >&2; exit 1; }

case "$(uname -s)/$(uname -m)" in
Linux/x86_64) asset=binaryen-version_$VERSION-x86_64-linux ;;
Linux/aarch64) asset=binaryen-version_$VERSION-aarch64-linux ;;
Darwin/arm64) asset=binaryen-version_$VERSION-arm64-macos ;;
*) die "no binaryen $VERSION release for $(uname -s)/$(uname -m)" ;;
esac
dir=$CACHE/$asset
if [ -f "$dir/.checked" ]; then
	echo "$dir"
	exit 0
fi

mkdir -p "$CACHE"
sum=$(awk -v a="$asset.tar.gz" '$2 == a { print $1 }' "$ROOT/scripts/binaryen-release.sha256")
[ -n "$sum" ] || die "no checksum for $asset.tar.gz in scripts/binaryen-release.sha256"
tar=$CACHE/$asset.tar.gz
if [ ! -f "$tar" ]; then
	echo "binaryen-release.sh: downloading $asset.tar.gz into $CACHE" >&2
	curl -fL --retry 3 -o "$tar.part" \
		"https://github.com/WebAssembly/binaryen/releases/download/version_$VERSION/$asset.tar.gz" ||
		{ rm -f "$tar.part"; die "download of $asset.tar.gz failed"; }
	mv "$tar.part" "$tar"
fi
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tar" | cut -d' ' -f1)
else
	got=$(shasum -a 256 "$tar" | cut -d' ' -f1)
fi
if [ "$got" != "$sum" ]; then
	rm -f "$tar"
	die "$asset.tar.gz has sha256 $got, expected $sum; the file is removed"
fi

rm -rf "$dir.part"
mkdir -p "$dir.part"
tar -xzf "$tar" -C "$dir.part" --strip-components=1 || { rm -rf "$dir.part"; die "unpack of $asset.tar.gz failed"; }
[ -x "$dir.part/bin/wasm-opt" ] || { rm -rf "$dir.part"; die "$asset has no bin/wasm-opt"; }
rm -rf "$dir"
mv "$dir.part" "$dir"
[ "${MARMOT_LLVM_KEEP:-}" = 1 ] || rm -f "$tar"
touch "$dir/.checked"
echo "$dir"
