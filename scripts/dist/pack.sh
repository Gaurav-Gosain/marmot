#!/bin/sh
# pack.sh: pack a built tree (scripts/dist/build.sh) into a release tarball.
#
#   scripts/dist/pack.sh VERSION DATE
#
# Writes OUT/marmot-VERSION-OS-ARCH.tar.xz (OUT defaults to dist/) and adds its line to
# OUT/SHA256SUMS. The tarball has the layout of scripts/install.sh with the LLVM tools
# marmot runs, stripped. Its files carry DATE as their time, so two packs of one build
# give the same bytes.
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"
VERSION=$1 DATE=$2
OUT=${OUT:-dist}
LLVM_PREFIX=${LLVM_PREFIX:-$(scripts/llvm-release.sh)}
BINARYEN_PREFIX=${BINARYEN_PREFIX:-$(scripts/binaryen-release.sh)}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) echo "pack.sh: no release for $(uname -m)" >&2; exit 1 ;;
esac
name=marmot-$VERSION-$os-$arch

mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
stage=$OUT/.stage-$$
trap 'rm -rf "$stage"' EXIT
d=$stage/$name
mkdir -p "$d/build/bin" "$d/build/lib" "$d/llvm/bin" "$d/llvm/lib"

cp -R lib runtime "$d/"
# marmot's host packages (internal/loader hostPackages): programs built with -target web
# or workers import them from the root.
for p in web workers internal/hostcall; do
	mkdir -p "$d/$(dirname "$p")"
	cp -R "$p" "$d/$p"
done
find "$d/web" "$d/workers" "$d/internal" -name '*_test.go' -exec rm -f {} +
for f in marmot marmot-check marmot-backend marmot-opt marmot-pcln; do
	cp "build/bin/$f" "$d/build/bin/"
	if [ -f "build/bin/$f.src" ]; then cp "build/bin/$f.src" "$d/build/bin/"; fi
done
cp build/lib/librtcore.a build/lib/rtcore.bc "$d/build/lib/"
# The source stamps, which marmot doctor checks.
for f in build/lib/*.src; do if [ -f "$f" ]; then cp "$f" "$d/build/lib/"; fi; done
# The trace runtime: MARMOT_TRACE_V2=1 builds link it (marmot top reads their traces).
[ -f build/lib/tracev2/librtcore.a ] || { echo "pack.sh: no build/lib/tracev2 runtime" >&2; exit 1; }
cp -R build/lib/tracev2 "$d/build/lib/"
# The wasip1/wasm runtime: -target wasip1/wasm, web and workers link it.
[ -f build/lib/wasip1-wasm/librtcore.a ] || { echo "pack.sh: no build/lib/wasip1-wasm runtime" >&2; exit 1; }
cp -R build/lib/wasip1-wasm "$d/build/lib/"
# The LLVM tools marmot runs (internal/driver): clang links and compiles C, the others edit
# objects. lld (cross and wasm links) is marmot-backend, built with MARMOT_LINK_TOOLS: the
# release's lld program needs libxml2, which many systems lack.
for t in clang-22 llvm-ar llvm-link llvm-nm llvm-objcopy; do
	cp "$LLVM_PREFIX/bin/$t" "$d/llvm/bin/"
done
ln -s clang-22 "$d/llvm/bin/clang"
ln -s clang "$d/llvm/bin/clang++"
"$d/build/bin/marmot-backend" ld.lld --version >/dev/null || { echo "pack.sh: marmot-backend has no lld (build it with -DMARMOT_LINK_TOOLS=ON)" >&2; exit 1; }
for l in ld.lld wasm-ld; do ln -s ../../build/bin/marmot-backend "$d/llvm/bin/$l"; done
ln -s llvm-ar "$d/llvm/bin/llvm-ranlib"
ln -s llvm-objcopy "$d/llvm/bin/llvm-strip"
cp -R "$LLVM_PREFIX/lib/clang" "$d/llvm/lib/"
# binaryen's wasm-opt (Asyncify and the wasm optimizer), beside clang, where the driver
# looks first. On macOS it loads libbinaryen.dylib from ../lib.
cp "$BINARYEN_PREFIX/bin/wasm-opt" "$d/llvm/bin/"
if [ "$os" = darwin ]; then cp "$BINARYEN_PREFIX/lib/libbinaryen.dylib" "$d/llvm/lib/"; fi
# The record is relative to the install, so the install can move.
echo llvm/bin >"$d/build/llvm-bin"

# Strip the native binaries. The Go binaries are linked with -s -w already.
strip=$LLVM_PREFIX/bin/llvm-strip
for f in "$d/build/bin/marmot-backend" "$d/build/bin/marmot-opt" "$d/build/bin/marmot-pcln" \
	"$d/llvm/bin/clang-22" "$d/llvm/bin/llvm-ar" "$d/llvm/bin/llvm-link" \
	"$d/llvm/bin/llvm-nm" "$d/llvm/bin/llvm-objcopy"; do
	"$strip" --strip-all "$f"
	# A stripped Mach-O binary loses its signature, and arm64 macOS does not run it unsigned.
	if [ "$os" = darwin ]; then codesign -f -s - "$f"; fi
done

# No home directory or user name of the build machine may ship. The Go binaries use
# -trimpath, the C and C++ code -ffile-prefix-map. Our own files have no home path at all.
# The LLVM release files are copied as they are and hold home paths of the machines that
# built LLVM (/home/runner, /Users/runner: the same CI runners as ours), so they are checked
# for this machine's user name only. homescan.sh lets Windows drive paths in help texts pass.
leak=0
scan() { # scan PATTERN DIR...
	pat=$1
	shift
	if grep -rlaF -e "$pat" "$@" >"$stage/leak" 2>/dev/null; then
		echo "pack.sh: $pat appears in:" >&2
		sed "s|^$stage/||" "$stage/leak" >&2
		leak=1
	fi
}
if ! sh scripts/dist/homescan.sh "$d/build" "$d/lib" "$d/runtime" "$d/web" "$d/workers" "$d/internal" >"$stage/leak"; then
	echo "pack.sh: a home path appears in:" >&2
	sed "s|^$stage/||" "$stage/leak" >&2
	leak=1
fi
user=${USER:-$(id -un 2>/dev/null || true)}
case $user in "" | root | runner) ;; *) scan "$user" "$d" ;; esac
[ $leak = 0 ] || exit 1

# A reproducible tar: sorted names, no owner, one time.
tar=tar
if [ "$os" = darwin ] && command -v gtar >/dev/null 2>&1; then tar=gtar; fi
if "$tar" --version 2>/dev/null | grep -q 'GNU tar'; then
	topts="--sort=name --owner=0 --group=0 --numeric-owner --mtime=$DATE"
else
	echo "pack.sh: GNU tar not found; the tarball is not reproducible" >&2
	topts=
fi
# shellcheck disable=SC2086 # topts is a list of options
(cd "$stage" && "$tar" $topts -cf - "$name") | xz -9 -T"${XZ_THREADS:-2}" >"$OUT/$name.tar.xz.tmp"
mv "$OUT/$name.tar.xz.tmp" "$OUT/$name.tar.xz"

if command -v sha256sum >/dev/null 2>&1; then sum="sha256sum"; else sum="shasum -a 256"; fi
(cd "$OUT" && touch SHA256SUMS && grep -v "  $name.tar.xz\$" SHA256SUMS >SHA256SUMS.tmp || true
	$sum "$name.tar.xz" >>SHA256SUMS.tmp && sort -k2 SHA256SUMS.tmp >SHA256SUMS && rm -f SHA256SUMS.tmp)
echo "$OUT/$name.tar.xz $(du -h "$OUT/$name.tar.xz" | cut -f1)"
