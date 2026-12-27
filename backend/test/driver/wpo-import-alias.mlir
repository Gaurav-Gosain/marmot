// Importing safe must not copy the alias after dropping its aliasee.
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-import-alias.mlir %t.b.o\n' > %t.jobs
// RUN: %backend -O2 -wpo -verify-each -batch %t.jobs -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=USE --implicit-check-not=state
// RUN: %llvm-nm --defined-only %t.b.o | %FileCheck %s --check-prefix=HOME
// RUN: %clang %t.a.o %t.b.o -o %t.exe && %t.exe
// RUN: %clang %t.b.o %t.a.o -o %t.exe && %t.exe
// STATS: 1 imported
// USE: U {{_?}}alias
// HOME: {{_?}}alias
module {
  llvm.mlir.global external @alias() : i32
  llvm.func @safe() -> i32
  llvm.func @main() -> i32 {
    %p = llvm.mlir.addressof @alias : !llvm.ptr
    %n = llvm.load volatile %p : !llvm.ptr -> i32
    %a = llvm.call @safe() : () -> i32
    %v = llvm.sub %n, %a : i32
    llvm.return %v : i32
  }
}
