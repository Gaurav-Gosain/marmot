// Import a strong user function for inlining. Its only definition must
// remain in the stable object.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %s %t.d/main.mlir
// RUN: cp %S/Inputs/dev-import-b.mlir %t.src
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t.src","rb").read()).hexdigest())') && \
// RUN: cp %t.src %t.d/instances-$h.mlir && echo "%t.d/main.mlir %t.o main+instances-$h" > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: %llvm-nm %t.o | %FileCheck %s --check-prefix=CALL
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=WARM
// RUN: %llvm-nm %t.o | %FileCheck %s --check-prefix=OWN
// RUN: %clang %t.o -o %t.exe && %t.exe; test $? -eq 12
// CALL: U {{_?}}p.Small
// OWN-NOT: p.Small
// OWN: {{_?}}main
// OWN-NOT: p.Small
// WARM: 1 tier 1 objects
module attributes {marmot.package = "p"} {
  llvm.func @"p.Small"(i64) -> i64
  llvm.func @main() -> i32 {
    %x = llvm.mlir.constant(4 : i64) : i64
    %v = llvm.call @"p.Small"(%x) : (i64) -> i64
    %r = llvm.trunc %v : i64 to i32
    llvm.return %r : i32
  }
}
