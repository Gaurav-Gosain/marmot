// Import safe and let LLVM resolve the caller's weak helper incidentally.
// Change only the helper so that it must now run in the home module.
// RUN: rm -rf %t && mkdir -p %t
// RUN: sed '/%p = llvm.mlir.addressof/d;s/%v = llvm.load volatile .*/%v = llvm.mlir.constant(1 : i32) : i32/' %S/Inputs/dev-import-weak.mlir > %t/home.mlir
// RUN: printf '%s %t/a.o\n%t/home.mlir %t/b.o\n' > %t/jobs
// RUN: %backend -O2 -batch %t/jobs -cache-dir %t/warm -time 2>&1 | %FileCheck %s
// RUN: %clang %t/a.o %t/b.o -o %t/exe && %t/exe; test $? -eq 1
// RUN: cp %S/Inputs/dev-import-weak.mlir %t/home.mlir
// RUN: for cache in warm cold; do \
// RUN:   %backend -O2 -batch %t/jobs -cache-dir %t/$cache -time 2>&1 | %FileCheck %s && \
// RUN:   %llvm-nm %t/a.o | %FileCheck %s --check-prefix=USE && \
// RUN:   %clang %t/a.o %t/b.o -o %t/exe || exit 1; \
// RUN:   %t/exe; test $? -eq 2 || exit 1; \
// RUN: done
// CHECK: 1 imported{{.*}}compiled 2 of 2 objects
// USE: U {{_?}}readState
module attributes {marmot.package = "p"} {
  llvm.func @readState() -> i32
  llvm.func @safe() -> i32
  llvm.func @main() -> i32 {
    %v = llvm.call @readState() : () -> i32
    %n = llvm.call @safe() : () -> i32
    %r = llvm.add %v, %n : i32
    llvm.return %r : i32
  }
}
