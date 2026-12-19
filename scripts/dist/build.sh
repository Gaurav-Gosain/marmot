#!/bin/sh
# build.sh: build marmot against the official LLVM release and pack a release tarball.
#
#   scripts/dist/build.sh [VERSION]
#
# VERSION is a tag like v0.1.0. Without it: the tag on HEAD, else v0.0.0-dev.
# The output goes to OUT (default dist/): marmot-VERSION-OS-ARCH.tar.xz and SHA256SUMS.
#
# Environment:
#   LLVM_PREFIX     the unpacked LLVM release (default: scripts/llvm-release.sh downloads it)
#   BINARYEN_PREFIX the unpacked binaryen release, for wasm-opt (default:
#                   scripts/binaryen-release.sh downloads it)
#   MARMOT_COMMIT   the commit to stamp, for a tree without .git (git archive)
#   MARMOT_DATE     its date, YYYY-MM-DD
#   JOBS            parallel compile jobs for the backend (default: the CPU count)
#   XZ_THREADS      xz threads (default 2; each takes about 700 MB at -9)
#
# For binaries that run on older Linux systems, run this in an old-glibc container
# (see .github/workflows/release.yml). The release tools of LLVM need glibc 2.34.
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

VERSION=${1:-}
if [ -z "$VERSION" ]; then
	VERSION=$(git describe --tags --exact-match 2>/dev/null || echo v0.0.0-dev)
fi
case $VERSION in
v[0-9]*.[0-9]*.[0-9]*) ;;
*) echo "build.sh: VERSION must look like v1.2.3 (got $VERSION)" >&2; exit 2 ;;
esac
COMMIT=${MARMOT_COMMIT:-$(git rev-parse HEAD 2>/dev/null || true)}
DATE=${MARMOT_DATE:-$(git log -1 --format=%cs 2>/dev/null || true)}
[ -n "$COMMIT" ] && [ -n "$DATE" ] || { echo "build.sh: no git here: set MARMOT_COMMIT and MARMOT_DATE" >&2; exit 2; }

LLVM_PREFIX=${LLVM_PREFIX:-$(scripts/llvm-release.sh)}
export LLVM_PREFIX
[ -x "$LLVM_PREFIX/bin/clang" ] || { echo "build.sh: no clang in $LLVM_PREFIX/bin" >&2; exit 1; }
BINARYEN_PREFIX=${BINARYEN_PREFIX:-$(scripts/binaryen-release.sh)}
export BINARYEN_PREFIX

# The Go parts: static, no build paths, stamped.
ldflags="-s -w -X main.versionTag=$VERSION -X main.commit=$COMMIT -X main.date=$DATE"
CGO_ENABLED=0 GOEXPERIMENT=nogreenteagc go build -trimpath -buildvcs=false -ldflags "$ldflags" -o build/bin/marmot ./cmd/marmot
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w" -o build/bin/marmot-check ./cmd/marmot-check

# The backend, linked statically against the release. The prefix map keeps the build
# directory out of the binaries.
if [ -n "${JOBS:-}" ]; then export CMAKE_BUILD_PARALLEL_LEVEL=$JOBS; fi
map="-ffile-prefix-map=$ROOT=."
# MARMOT_LINK_TOOLS: marmot-backend also runs lld (ld.lld, wasm-ld) and clang's driver in
# process; the tarball ships ld.lld and wasm-ld as links to it (pack.sh).
# Linux: the release's clang compiles the backend, as in our tests. GCC builds can emit IR in
# another order (C++ leaves the order of argument evaluation open).
set -- "-DCMAKE_C_FLAGS=$map" "-DCMAKE_CXX_FLAGS=$map" -DMARMOT_LINK_TOOLS=ON
if [ "$(uname -s)" = Linux ]; then
	set -- "$@" "-DCMAKE_C_COMPILER=$LLVM_PREFIX/bin/clang" "-DCMAKE_CXX_COMPILER=$LLVM_PREFIX/bin/clang++"
fi
backend/build.sh "$@"

# The runtime core, compiled with the release clang (its bitcode must be readable by LLVM 22).
make -C runtime/core LLVM="$LLVM_PREFIX" CFLAGS="-O2 $map"
# The trace build of it, for MARMOT_TRACE_V2=1 builds and marmot top (build/lib/tracev2).
make -C runtime/core LLVM="$LLVM_PREFIX" CFLAGS="-O2 $map" tracev2
# The wasip1/wasm runtime, for -target wasip1/wasm, web and workers (build/lib/wasip1-wasm).
# WASMLD: the Makefile defaults to the Homebrew lld@22 on macOS, which a release machine
# need not have. The release has its own wasm-ld.
make -C runtime/core LLVM="$LLVM_PREFIX" WASMLD="$LLVM_PREFIX/bin/wasm-ld" CFLAGS="-O2 $map" GOOS=wasip1 GOARCH=wasm

scripts/dist/pack.sh "$VERSION" "$DATE"
