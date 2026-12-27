// A linkonce body carried by an imported accessor must not lose a local
// definition. Only safe is importable. The home object supplies both bodies
// in either batch order, with or without the owner election. A direct
// reference to readState also asks LLVM's linker for it when linking safe.
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-import-deps.mlir %t.b.o\n' > %t.ab
// RUN: printf '%S/Inputs/wpo-import-deps.mlir %t.b.o\n%s %t.a.o\n' > %t.ba
// RUN: for mode in 0 1; do for batch in %t.ab %t.ba; do \
// RUN:   env MARMOT_ONE_OWNER=$mode %backend -O2 -wpo -batch $batch -time 2> %t.time && \
// RUN:   %FileCheck %s --check-prefix=STATS < %t.time && \
// RUN:   %llvm-nm %t.a.o | %FileCheck %s --check-prefix=USE --implicit-check-not='{{state|privateRead|callPrivate}}' && \
// RUN:   %llvm-nm --defined-only %t.b.o | %FileCheck %s --check-prefix=HOME && \
// RUN:   %clang %t.a.o %t.b.o -o %t.exe && %t.exe && \
// RUN:   %clang %t.b.o %t.a.o -o %t.exe && %t.exe || exit 1; \
// RUN: done; done
// STATS: 1 imported
// USE: U {{_?}}readState
// HOME-DAG: readState
// HOME-DAG: callPrivate
module {
  llvm.func @address() -> !llvm.ptr
  llvm.func @readState() -> i32
  llvm.func @otherAddress() -> !llvm.ptr
  llvm.func @home(i32) -> i32
  llvm.func @safe() -> i32
  llvm.func @main() -> i32 {
    %p = llvm.call @address() : () -> !llvm.ptr
    %q = llvm.call @otherAddress() : () -> !llvm.ptr
    %n = llvm.call @safe() : () -> i32
    %a = llvm.call @home(%n) : (i32) -> i32
    %b = llvm.call %p() : !llvm.ptr, () -> i32
    %c = llvm.call %q() : !llvm.ptr, () -> i32
    %direct = llvm.call @readState() : () -> i32
    %d = llvm.sub %b, %n : i32
    %e = llvm.sub %c, %n : i32
    %f = llvm.or %d, %e : i32
    %g = llvm.sub %direct, %n : i32
    %h = llvm.or %g, %f : i32
    %r = llvm.or %a, %h : i32
    llvm.return %r : i32
  }
}
