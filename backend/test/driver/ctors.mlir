// Constructors (llvm.global_ctors) run with GNU ld and with lld, in
// priority order. On ELF they go to .init_array, as clang puts them: lld
// does not fold .ctors into .init_array, and glibc's start files never run
// .ctors, so with lld a constructor in .ctors never ran (the GPU image
// registration, Gpu.cpp). Each constructor prints one letter. a.o (this
// file) has priorities 200, 100, 65535, 65535; b.o has 150 and 65535.
// Ascending priority gives a b c, then the default priority in link order
// (a.o's two in their list order, then b.o's): d e f.
// RUN: rm -rf %t && mkdir -p %t
// RUN: printf '%s %t/a.o\n%S/Inputs/ctors_b.mlir %t/b.o\n' > %t/jobs
// RUN: %backend -O2 -batch %t/jobs
// RUN: printf '#include <stdio.h>\nint main(void) { putchar(10); return 0; }\n' > %t/main.c
// Mach-O has no constructor priorities (macOS ran them as edcafb): there
// the test checks that all six ran, in any order.
// RUN: %clang %t/a.o %t/b.o %t/main.c -o %t/exe && %t/exe > %t/out
// RUN: if [ "$(uname)" = Linux ]; then %FileCheck %s < %t/out; else fold -w1 %t/out | sort | tr -d '\n' | %FileCheck %s --check-prefix=ALL; fi
// RUN: [ "$(uname)" != Linux ] || { %not grep -a -q '[.]ctors' %t/a.o && %not grep -a -q '[.]ctors' %t/b.o; }
// RUN: [ "$(uname)" != Linux ] || { %clang -fuse-ld=bfd %t/a.o %t/b.o %t/main.c -o %t/exe.bfd && %t/exe.bfd | %FileCheck %s; }
// RUN: [ "$(uname)" != Linux ] || { %clang -fuse-ld=lld %t/a.o %t/b.o %t/main.c -o %t/exe.lld && %t/exe.lld | %FileCheck %s; }
// CHECK: {{^}}abcdef{{$}}
// ALL: {{^}}abcdef{{$}}
module {
  llvm.func @putchar(i32) -> i32
  llvm.mlir.global_ctors ctors = [@a_hi, @a_lo, @a_def, @a_def2], priorities = [200 : i32, 100 : i32, 65535 : i32, 65535 : i32], data = [#llvm.zero, #llvm.zero, #llvm.zero, #llvm.zero]
  llvm.func @a_hi() {
    %c = llvm.mlir.constant(99 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
  llvm.func @a_lo() {
    %c = llvm.mlir.constant(97 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
  llvm.func @a_def() {
    %c = llvm.mlir.constant(100 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
  llvm.func @a_def2() {
    %c = llvm.mlir.constant(101 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
}
