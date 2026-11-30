#!/bin/sh
# check-llvm.sh: checks, before CMake runs, that the LLVM the backend build will use is LLVM 22
# with MLIR, and says what to do when it is not. make runs it before backend/build.sh. It looks
# where backend/build.sh looks: LLVM_DIR and MLIR_DIR, else LLVM_PREFIX, else Homebrew's llvm@22
# on macOS and /usr/lib/llvm-22 (the apt.llvm.org layout) on Linux. With LLVM_RELEASE=1 it checks
# nothing: scripts/llvm-release.sh downloads and checks the release itself.
set -eu
[ "${LLVM_RELEASE:-}" = 1 ] && [ -z "${LLVM_PREFIX:-}${LLVM_DIR:-}${MLIR_DIR:-}" ] && exit 0
want=22
if [ -z "${LLVM_PREFIX:-}" ]; then
	case $(uname -s) in
	Darwin) LLVM_PREFIX=/opt/homebrew/opt/llvm@22 ;;
	*) LLVM_PREFIX=/usr/lib/llvm-22 ;;
	esac
fi
LLVM_DIR=${LLVM_DIR:-$LLVM_PREFIX/lib/cmake/llvm}
MLIR_DIR=${MLIR_DIR:-$LLVM_PREFIX/lib/cmake/mlir}
fail() {
	cat >&2 <<EOF
marmot: the backend needs LLVM $want with MLIR, and the build did not find it.
  Looked in: LLVM_DIR=$LLVM_DIR
             MLIR_DIR=$MLIR_DIR
  Problem: $1
Do one of these, then run make again:
  make LLVM_RELEASE=1                 Download the official LLVM 22.1.8 release (about 2 GB, checked
                                      against scripts/llvm-release.sha256) and build against it.
  make LLVM_PREFIX=/path/to/llvm-22   Use an LLVM 22 install that has MLIR (lib/cmake/mlir).
A system LLVM of another major version (for example LLVM 23) does not work.
EOF
	exit 1
}
[ -f "$LLVM_DIR/LLVMConfig.cmake" ] || fail "no LLVMConfig.cmake in LLVM_DIR"
v=$(sed -n 's/^set(PACKAGE_VERSION "\([0-9]*\)\..*/\1/p' "$LLVM_DIR/LLVMConfigVersion.cmake" 2>/dev/null | head -n 1)
[ "$v" = $want ] || fail "LLVM_DIR has LLVM ${v:-of an unknown version}, not LLVM $want"
[ -f "$MLIR_DIR/MLIRConfig.cmake" ] || fail "no MLIRConfig.cmake in MLIR_DIR (LLVM $want without MLIR, or MLIR in another place: set MLIR_DIR)"
exit 0
