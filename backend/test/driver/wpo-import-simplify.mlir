// A function that is over the import size limit only because of redundant
// bounds checks is simplified before it is counted, so another module can
// inline it.
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-import-simplify-b.mlir %t.b.o\n' > %t.batch
// RUN: %backend -O2 -wpo -batch %t.batch -time 2> %t.time
// RUN: %FileCheck %s --check-prefix=STATS < %t.time
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=USE --implicit-check-not=pkg.word
// RUN: %clang %t.a.o %t.b.o -o %t.exe && %t.exe
// STATS: 1 imported
// USE: main
module {
  llvm.func @pkg.word(!llvm.ptr, i64) -> i64
  llvm.mlir.global internal @data("\01\00\00\00\00\00\00\00") {addr_space = 0 : i32}
  llvm.func @main(%argc: i32, %argv: !llvm.ptr) -> i32 {
    %p = llvm.mlir.addressof @data : !llvm.ptr
    %len = llvm.mlir.constant(8 : i64) : i64
    %w = llvm.call @pkg.word(%p, %len) : (!llvm.ptr, i64) -> i64
    %n = llvm.trunc %w : i64 to i32
    %r = llvm.sub %n, %argc : i32
    llvm.return %r : i32
  }
}
