#!/bin/bash
# Sanitizer run of the backend: scripts/sanitize.sh MODE (ub, address or ub,address), run from the root of
# a built tree (build/env.sh, build/bin), with TMPDIR set to a scratch dir. It builds our backend sources with
# that sanitizer into $TMPDIR (backend/build.sh BACKEND_SANITIZE, never build/bin) and a sanitized tier0-run,
# then runs the backend tests, tier0's unit tests and a conform subset in dev and release through a private
# root whose tools are the sanitized ones. Any sanitizer report fails the run; the first lines of each
# report are printed. The prebuilt LLVM and MLIR libraries are not instrumented, so this checks our code.
set -u
mode=${1:-ub}
T=$(pwd); . "$T/build/env.sh"
LP=${LLVM_PREFIX:-$(dirname "$LLVM_BIN")}
W=$TMPDIR/san; rm -rf "$W"; mkdir -p "$W"
export UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1 ASAN_OPTIONS=detect_leaks=0:abort_on_error=0
# Sanitized compiles of the MLIR-heavy sources take up to 2 GB each.
export CMAKE_BUILD_PARALLEL_LEVEL=${CMAKE_BUILD_PARALLEL_LEVEL:-2} MARMOT_TIER1=0 MARMOT_DAEMON=0
# The compilers and the zstd shim as in a native build (the release LLVM's clang carries the sanitizer runtimes).
CC=${SAN_CC:-$LP/bin/clang} CXX=${SAN_CXX:-$LP/bin/clang++}
shim=; [ -f "$T/build/zstd-shim.cmake" ] && shim="-DCMAKE_PROJECT_INCLUDE_BEFORE=$T/build/zstd-shim.cmake"
s0=$(date +%s)
BACKEND_SANITIZE=$mode BACKEND_BUILD_DIR=$W/backend BACKEND_BIN_DIR=$W/bin LLVM_PREFIX=$LP sh "$T/backend/build.sh" \
	-DCMAKE_C_COMPILER="$CC" -DCMAKE_CXX_COMPILER="$CXX" ${shim:+"$shim"} -DCMAKE_BUILD_RPATH="$LP/lib" > "$W/build.log" 2>&1 ||
	{ echo "sanitize: backend build failed"; tail -30 "$W/build.log"; exit 3; }
f="-fsanitize=$(case $mode in ub) echo undefined ;; address) echo address ;; *) echo undefined,address ;; esac)"
cmake -G Ninja -S "$T/backend/tier0" -B "$W/tier0" -DCMAKE_BUILD_TYPE=Release -DCMAKE_C_COMPILER="$CC" -DCMAKE_CXX_COMPILER="$CXX" \
	-DCMAKE_CXX_FLAGS="$f -fno-sanitize-recover=undefined -fno-omit-frame-pointer -g -O1" -DCMAKE_EXE_LINKER_FLAGS="$f" \
	${shim:+"$shim"} -DLLVM_DIR=$LP/lib/cmake/llvm -DMLIR_DIR=$LP/lib/cmake/mlir > "$W/tier0-cmake.log" 2>&1 &&
	ninja -C "$W/tier0" -j "$CMAKE_BUILD_PARALLEL_LEVEL" tier0-run > "$W/tier0-build.log" 2>&1 || { echo "sanitize: tier0-run build failed"; tail -20 "$W/tier0-build.log"; exit 3; }
echo "sanitize $mode: builds took $(( $(date +%s) - s0 )) s"
fail=0
report() { # $1 name, $2 log
	if grep -qE 'runtime error:|ERROR: AddressSanitizer' "$2"; then
		fail=1; echo "sanitize: $1: REPORT"; grep -m3 -A3 -E 'runtime error:|ERROR: AddressSanitizer' "$2" | sed "s|$T/||" | head -12
	fi
}
# Backend tests with the sanitized tools.
# No per-RUN timeout: sanitized tools are slower, and a frozen job must not time out.
MARMOT_TEST_TIMEOUT=0 BACKEND_BIN_DIR=$W/bin LLVM_PREFIX=$LP python3 "$T/backend/test/run.py" > "$W/lit.log" 2>&1; echo "sanitize: backend tests exit $? ($(tail -1 "$W/lit.log"))"
# Each failure with the first 30 lines of its log (run.py prints the log after the FAIL line).
awk '/^(FAIL|TIMEOUT) / { p = 1; n = 0 } /^SKIP |^[0-9]+\/[0-9]+ passed/ { p = 0 } p && n++ < 30' "$W/lit.log" | head -120
report "backend tests" "$W/lit.log"
# tier0 unit tests (x86-64 objects on this host).
mkdir -p "$W/t0w"; printf '#!/bin/sh\nexec %s -x64 "$@"\n' "$W/tier0/tier0-run" > "$W/t0w/tier0-run"; chmod +x "$W/t0w/tier0-run"
sh "$T/backend/tier0/test/run.sh" "$W/t0w/tier0-run" "$LLVM_BIN" > "$W/t0.log" 2>&1; echo "sanitize: tier0 unit tests exit $?"
report "tier0 unit tests" "$W/t0.log"
# A conform subset in dev (tier0) and release (the LLVM pipeline), through a private root.
R=$W/root; mkdir -p "$R/build"; cp -R "$T/build/bin" "$T/build/lib" "$R/build/"; cp -R "$T/lib" "$R/"; cp "$T/go.mod" "$T/go.sum" "$R/"  # run/core programs that import outside modules
for t in "$W"/bin/*; do [ -f "$t" ] && cp "$t" "$R/build/bin/"; done
go run ./tests/conform -root "$R" -nowrite -json "$W/conform.json" -j 2 -modes dev,release -build-timeout 36000s -timeout 3600s \
	-run 'run/core|run/std/strconv|run/opt|goroot' > "$W/conform.log" 2>&1; echo "sanitize: conform exit $? ($(grep '^total' "$W/conform.log"))"
grep -E '^FAIL' "$W/conform.log" | head -40
report "conform" "$W/conform.log"
[ -f "$W/conform.json" ] && report "conform results" "$W/conform.json"
grep -rlE 'runtime error:|ERROR: AddressSanitizer' "$TMPDIR" --include='*.log' 2>/dev/null | grep -v "^$W/[a-z]*\.log$" | head -5 | while read -r l; do report "$(basename "$l")" "$l"; done
[ $fail = 0 ] && echo "sanitize $mode: clean" || echo "sanitize $mode: REPORTS"
exit $fail
