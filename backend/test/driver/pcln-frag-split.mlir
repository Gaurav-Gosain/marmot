// Pc table fragments of a split module (-split-large): the split turns the
// local main.inner into a hidden external main.inner.gXXXXXXXX, and DWARF
// keeps the name main.inner. main.inner has an inlined call, so it has a
// DWARF subprogram on every target. The fragment names it by its symbol, or
// the table builder finds no symbol of that name in the binary and the
// function loses its rows and inlined calls (macOS, and ELF with
// MARMOT_PCLN_FRAGS=1).
// RUN: rm -rf %t && mkdir -p %t/l %t/d
// RUN: printf '%s %t/l/a.o\n' %s > %t/l/jobs
// RUN: %backend -O2 --target=x86_64-unknown-linux-gnu -batch %t/l/jobs -split-large=8 -pcln-frags -cache-dir %t/l/cache
// RUN: cat $(sed 's/$/.pcln/' %t/l/a.o.parts) | %FileCheck %s
// RUN: printf '%s %t/d/a.o\n' %s > %t/d/jobs
// RUN: %backend -O2 --target=arm64-apple-macosx14.0 -batch %t/d/jobs -split-large=8 -pcln-frags -cache-dir %t/d/cache
// RUN: cat $(sed 's/$/.pcln/' %t/d/a.o.parts) | %FileCheck %s
// CHECK-NOT: main.inner{{$}}
// CHECK: F	{{[0-9]+}}	main.inner.g{{[0-9a-f]+$}}
// CHECK-NEXT: R	0	12	0
// CHECK: N	0	0	13	main.leaf
module {
  llvm.mlir.global internal @counter(1 : i64) : i64 loc("/src/p/main.go":3:5)
  llvm.func internal @"main.leaf"(%a: i64) -> i64 {
    %p = llvm.mlir.addressof @counter : !llvm.ptr loc("/src/p/main.go":8:2)
    %v = llvm.load %p : !llvm.ptr -> i64 loc("/src/p/main.go":8:9)
    %s = llvm.add %v, %a : i64 loc("/src/p/main.go":8:11)
    llvm.store %s, %p : i64, !llvm.ptr loc("/src/p/main.go":8:4)
    llvm.return %s : i64 loc("/src/p/main.go":9:2)
  } loc("/src/p/main.go":7:6)
  llvm.func internal @"main.inner"(%a: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %c = llvm.mlir.constant(3 : i64) : i64 loc("/src/p/main.go":12:7)
    %m = llvm.mul %a, %c : i64 loc("/src/p/main.go":12:9)
    %r = llvm.call @"main.leaf"(%m) : (i64) -> i64 loc("/src/p/main.go":13:9)
    %x = llvm.mul %r, %r : i64 loc("/src/p/main.go":14:9)
    llvm.return %x : i64 loc("/src/p/main.go":14:2)
  } loc("/src/p/main.go":11:6)
  llvm.func @"main.Outer"(%a: i64) -> i64 {
    %r = llvm.call @"main.inner"(%a) : (i64) -> i64 loc("/src/p/main.go":17:9)
    %s = llvm.call @"main.inner"(%r) : (i64) -> i64 loc("/src/p/main.go":17:20)
    llvm.return %s : i64 loc("/src/p/main.go":18:2)
  } loc("/src/p/main.go":16:6)
} loc("/src/p/main.go":1:1)
