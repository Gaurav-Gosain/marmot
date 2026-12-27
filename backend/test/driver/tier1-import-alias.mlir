// A paired import can lose the same alias relationship. Keep the
// linkonce accessor in the home object by taking its address.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t && mkdir -p %t && cp %S/wpo-import-alias-uses.mlir %t/main.mlir
// RUN: for kind in compare load; do \
// RUN:   expect=0; if [ "$kind" = load ]; then expect=42; fi; \
// RUN:   sed 's/llvm.func @accessor/llvm.func linkonce_odr @accessor/' %S/Inputs/alias-$kind.mlir > %t/src && \
// RUN:   h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t/src","rb").read()).hexdigest())') && \
// RUN:   cp %t/src %t/instances-$h.mlir && echo "%t/main.mlir %t/a.o main+instances-$h" > %t/jobs && \
// RUN:   echo "%t/instances-$h.mlir %t/b.o" > %t/home && \
// RUN:   %backend -O2 -batch %t/home && \
// RUN:   %backend -tier0 -batch %t/jobs -cache-dir %t/cache -tier1-spool %t/spool && \
// RUN:   %backend -tier0 -cache-dir %t/cache -tier1-spool %t/spool -tier1-run && \
// RUN:   %backend -tier0 -batch %t/jobs -cache-dir %t/cache -tier1-spool %t/spool -time 2>&1 | %FileCheck %s || exit 1; \
// RUN:   %clang %t/a.o %t/b.o -o %t/exe || exit 1; \
// RUN:   %t/exe; test $? -eq $expect || exit 1; \
// RUN:   %clang %t/b.o %t/a.o -o %t/exe || exit 1; \
// RUN:   %t/exe; test $? -eq $expect || exit 1; \
// RUN: done
// CHECK: 1 tier 1 objects
