// A valid spool entry with invalid source fails during compilation. The
// same tier 0 job must not keep starting the worker or moving the epoch.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %s %t.d/main.mlir
// RUN: echo 'module { broken' > %t.bad
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t.bad","rb").read()).hexdigest())') && \
// RUN: cp %t.bad %t.d/instances-$h.mlir && echo "%t.d/main.mlir %t.o main+instances-$h" > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: cp %t.o %t.t0 && test -s %t.spool/*.mlir
// RUN: %not %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run 2>&1 | %FileCheck %s
// CHECK: marmot-backend: tier1:
// RUN: test ! -e %t.spool/epoch && test -s %t.cache/*/*.t1failed
// RUN: set -e; for i in 1 2 3; do \
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -tier1-spool-cached; \
// RUN: cmp %t.o %t.t0; test ! -e %t.spool/*.mlir; test ! -e %t.spool/epoch; done
// A new digest gets a fresh chance. At 1 MiB the worker cannot admit
// this pair, even though the small main module fits. Raising the limit
// permits it without clearing the cache.
// RUN: python3 -c 'print("module {}" + " " * 33000)' > %t.large
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t.large","rb").read()).hexdigest())') && \
// RUN: cp %t.large %t.d/instances-$h.mlir && echo "%t.d/main.mlir %t.o main+instances-$h" > %t.jobs
// RUN: set -e; for i in 1 2 3; do \
// RUN: MARMOT_MAX_MEM_MB=1 %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool; \
// RUN: cmp %t.o %t.t0; test ! -e %t.spool/*.mlir; test ! -e %t.spool/epoch; done
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// Block the object path. A failed write must leave no marker for this
// key and must let the next build retry the identical pair.
// RUN: for f in %t.spool/*.mlir; do mkdir "${f%.mlir}.o"; done
// RUN: %not %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: test -s %t.spool/epoch && test "$(find %t.cache -name '*.t1failed' | wc -l)" -eq 1
// RUN: rm %t.spool/epoch
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -tier1-spool-cached
// RUN: test -s %t.spool/*.mlir
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: test -s %t.spool/epoch
module {
  llvm.func @main() -> i32 {
    %c = llvm.mlir.constant(42 : i32) : i32
    llvm.return %c : i32
  }
}
