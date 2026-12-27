// A weak helper can be copied through a wrapper or when linking safe.
// First compare two globals unrelated to the alias. Edit only the helper to compare the
// alias with its target. The cached caller must lose its old copy.
// RUN: rm -rf %t && mkdir -p %t
// RUN: printf '%s %t/a.o\n%t/home.mlir %t/b.o\n' > %t/jobs
// RUN: sed 's/addressof @alias/addressof @other/; /%q =/s/@state/@third/' %S/Inputs/alias-helper.mlir > %t/home.mlir
// RUN: %backend -O2 -batch %t/jobs -cache-dir %t/cache -time 2>&1 | %FileCheck %s --check-prefix=FIRST
// RUN: %clang %t/a.o %t/b.o -o %t/exe
// RUN: %t/exe; test $? -eq 1
// RUN: cp %S/Inputs/alias-helper.mlir %t/home.mlir
// RUN: %backend -O2 -batch %t/jobs -cache-dir %t/cache -time 2>&1 | %FileCheck %s --check-prefix=EDIT
// RUN: for flag in '' -wpo; do \
// RUN:   check=HIT; if [ "$flag" = -wpo ]; then check=WPO; fi; \
// RUN:   %backend -O2 $flag -batch %t/jobs -cache-dir %t/cache -time 2>&1 | %FileCheck %s --check-prefix=$check && \
// RUN:   %llvm-nm %t/a.o | %FileCheck %s --implicit-check-not=safe && \
// RUN:   %clang %t/a.o %t/b.o -o %t/exe && %t/exe && \
// RUN:   %clang %t/b.o %t/a.o -o %t/exe && %t/exe || exit 1; \
// RUN: done
// FIRST: 2 imported{{.*}}compiled 2 of 2 objects
// EDIT: 1 imported{{.*}}compiled 2 of 2 objects
// HIT: 1 imported{{.*}}compiled 0 of 2 objects
// WPO: 1 imported
// CHECK-DAG: U {{_?}}helper
// CHECK-DAG: U {{_?}}throughHelper
module attributes {marmot.package = "p"} {
  llvm.func @helper() -> i32
  llvm.func @throughHelper() -> i32
  llvm.func @safe() -> i32
  llvm.func @main() -> i32 {
    %a = llvm.call @helper() : () -> i32
    %b = llvm.call @throughHelper() : () -> i32
    %c = llvm.call @safe() : () -> i32
    %d = llvm.or %a, %b : i32
    %r = llvm.or %d, %c : i32
    llvm.return %r : i32
  }
}
