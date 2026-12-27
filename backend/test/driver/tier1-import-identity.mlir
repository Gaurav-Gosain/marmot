// Paired tier 1 imports must also preserve address identity. Keep the
// linkonce accessor live in the instance object by taking its address.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t && mkdir -p %t && cp %S/wpo-import-identity.mlir %t/main.mlir
// RUN: sed 's/llvm.func @address/llvm.func linkonce_odr @address/' %S/Inputs/wpo-import-identity.mlir > %t/src
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t/src","rb").read()).hexdigest())') && \
// RUN:   cp %t/src %t/instances-$h.mlir && echo "%t/main.mlir %t/a.o main+instances-$h" > %t/jobs && \
// RUN:   echo "%t/instances-$h.mlir %t/b.o" > %t/home
// RUN: %backend -O2 -batch %t/home
// RUN: %backend -tier0 -batch %t/jobs -cache-dir %t/cache -tier1-spool %t/spool
// RUN: %backend -tier0 -cache-dir %t/cache -tier1-spool %t/spool -tier1-run
// RUN: %backend -tier0 -batch %t/jobs -cache-dir %t/cache -tier1-spool %t/spool -time 2>&1 | %FileCheck %s
// RUN: %clang %t/a.o %t/b.o -o %t/exe && %t/exe
// RUN: %clang %t/b.o %t/a.o -o %t/exe && %t/exe
// CHECK: 1 tier 1 objects
