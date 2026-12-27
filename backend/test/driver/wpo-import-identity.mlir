// The helper returns the address of a private constant. The home module
// must see the same address, whichever object the linker sees first.
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-import-identity.mlir %t.b.o\n' > %t.ab
// RUN: printf '%S/Inputs/wpo-import-identity.mlir %t.b.o\n%s %t.a.o\n' > %t.ba
// RUN: for mode in 0 1; do for batch in %t.ab %t.ba; do \
// RUN:   env MARMOT_ONE_OWNER=$mode %backend -O2 -wpo -batch $batch && \
// RUN:   %llvm-nm %t.a.o | %FileCheck %s --implicit-check-not=helper && \
// RUN:   %clang %t.a.o %t.b.o -o %t.exe && %t.exe && \
// RUN:   %clang %t.b.o %t.a.o -o %t.exe && %t.exe || exit 1; \
// RUN: done; done
// CHECK: U {{_?}}address
module {
  llvm.func @address() -> !llvm.ptr
  llvm.func @same(!llvm.ptr) -> i32
  llvm.func @main() -> i32 {
    %f = llvm.call @address() : () -> !llvm.ptr
    %p = llvm.call %f() : !llvm.ptr, () -> !llvm.ptr
    %r = llvm.call @same(%p) : (!llvm.ptr) -> i32
    llvm.return %r : i32
  }
}
