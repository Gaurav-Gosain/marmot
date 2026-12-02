#!/bin/sh
# Builds marmot-backend, marmot-opt and marmot-pcln into BACKEND_BIN_DIR
# (default build/bin, as make backend expects). backend/test.sh builds into a
# private directory and tests that; backend/install.sh copies a tested build of
# a committed tree into build/bin. Honors LLVM_DIR
# and MLIR_DIR. Extra arguments go to cmake at configure time.
#
# LLVM_RELEASE=1 (when LLVM_PREFIX, LLVM_DIR and MLIR_DIR are not set): build
# against the official LLVM release that scripts/llvm-release.sh downloads,
# linked statically. A static LLVM (llvm-config --shared-mode) always builds
# with MARMOT_STATIC=ON.
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
if [ "${LLVM_RELEASE:-}" = 1 ] && [ -z "${LLVM_PREFIX:-}${LLVM_DIR:-}${MLIR_DIR:-}" ]; then
  LLVM_PREFIX=$("$ROOT/scripts/llvm-release.sh")
fi
# Defaults as scripts/check-llvm.sh (make runs it first): Homebrew's llvm@22 on macOS, the
# apt.llvm.org layout on Linux.
if [ -z "${LLVM_PREFIX:-}" ]; then
  case $(uname -s) in
  Darwin) LLVM_PREFIX=/opt/homebrew/opt/llvm@22 ;;
  *) LLVM_PREFIX=/usr/lib/llvm-22 ;;
  esac
fi
LLVM_DIR=${LLVM_DIR:-$LLVM_PREFIX/lib/cmake/llvm}
MLIR_DIR=${MLIR_DIR:-$LLVM_PREFIX/lib/cmake/mlir}
# BACKEND_SANITIZE=ub, address or ub,address builds our sources with that
# sanitizer (the prebuilt LLVM and MLIR libraries stay as they are) into a
# build dir of its own, build/backend-san-MODE, with the tools in its bin/:
# never into build/bin. UBSan does not recover, so the first report fails.
san=
if [ -n "${BACKEND_SANITIZE:-}" ]; then
  case $BACKEND_SANITIZE in
  ub) san=undefined ;;
  address) san=address ;;
  ub,address | address,ub) san=undefined,address ;;
  *) echo "build.sh: BACKEND_SANITIZE must be ub, address or ub,address (got $BACKEND_SANITIZE)" >&2; exit 2 ;;
  esac
  tag=$(echo "$BACKEND_SANITIZE" | tr , -)
  BACKEND_BUILD_DIR=${BACKEND_BUILD_DIR:-$ROOT/build/backend-san-$tag}
  BACKEND_BIN_DIR=${BACKEND_BIN_DIR:-$BACKEND_BUILD_DIR/bin}
fi
BUILD=${BACKEND_BUILD_DIR:-$ROOT/build/backend}
OUT=${BACKEND_BIN_DIR:-$ROOT/build/bin}
if [ -n "$san" ] && [ "$OUT" = "$ROOT/build/bin" ]; then
  echo "build.sh: a sanitizer build does not write build/bin; set BACKEND_BIN_DIR elsewhere" >&2; exit 2
fi

# MARMOT_STATIC follows llvm-config; -DMARMOT_STATIC in the arguments comes
# later and wins.
static=
case $("$LLVM_PREFIX/bin/llvm-config" --shared-mode 2>/dev/null || true) in
static) static=-DMARMOT_STATIC=ON ;;
shared) static=-DMARMOT_STATIC=OFF ;;
esac
# The macOS release's static libraries are ThinLTO bitcode of its own LLVM;
# the system linker's libLTO is older and cannot read them, so the link uses
# the release's libLTO (with a cache, so a relink is fast).
lto=
if [ "$static" = -DMARMOT_STATIC=ON ] && [ "$(uname -s)" = Darwin ] && [ -f "$LLVM_PREFIX/lib/libLTO.dylib" ]; then
  lto="-DCMAKE_EXE_LINKER_FLAGS=-Wl,-lto_library,$LLVM_PREFIX/lib/libLTO.dylib -Wl,-cache_path_lto,$BUILD/lto-cache"
fi
# A build directory configured against another LLVM starts over: entries
# cached from the old one (MLIR_DIR, library paths) would stay.
configured=$(sed -n 's/^LLVM_DIR:[A-Z]*=//p' "$BUILD/CMakeCache.txt" 2>/dev/null || true)
# So does one configured without the macOS libLTO flags it now needs.
if [ -n "$configured" ] && { [ "$configured" != "$LLVM_DIR" ] ||
  { [ -n "$lto" ] && ! grep -q 'lto_library' "$BUILD/CMakeCache.txt"; }; }; then
  rm -rf "$BUILD/CMakeCache.txt" "$BUILD/CMakeFiles"
fi
sanflags=
if [ -n "$san" ]; then
  # -O1 -g for usable reports; no _GLIBCXX_SANITIZE_VECTOR (an ODR mismatch
  # with the prebuilt libraries). BumpPtrAllocator arenas hide a use after
  # free inside them, so a clean ASan run covers our own heap use only.
  f="-fsanitize=$san -fno-sanitize-recover=undefined -fno-omit-frame-pointer -g -O1"
  sanflags="-DCMAKE_C_FLAGS=$f;-DCMAKE_CXX_FLAGS=$f;-DCMAKE_EXE_LINKER_FLAGS=-fsanitize=$san${lto:+ ${lto#-DCMAKE_EXE_LINKER_FLAGS=}}"
  lto=
fi
if [ ! -f "$BUILD/build.ninja" ] || [ ! -f "$BUILD/CMakeCache.txt" ] || [ $# -gt 0 ]; then
  old=$IFS; IFS=';'; set -- $sanflags "$@"; IFS=$old
  cmake -G Ninja -S "$ROOT/backend" -B "$BUILD" \
    -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_EXPORT_COMPILE_COMMANDS=ON \
    -DCMAKE_RUNTIME_OUTPUT_DIRECTORY="$OUT" \
    -DLLVM_DIR="$LLVM_DIR" -DMLIR_DIR="$MLIR_DIR" $static ${lto:+"$lto"} "$@"
fi
# The source stamp (scripts/srcstamp.sh): touch what changed since the last
# build, so ninja sees it even with older times, and stamp what was built.
sh "$ROOT/scripts/srcstamp.sh" touch backend "$BUILD/srcfiles.sha256"
cmake --build "$BUILD"
sh "$ROOT/scripts/srcstamp.sh" write backend "$BUILD/srcfiles.sha256" "$OUT/marmot-backend.src"
