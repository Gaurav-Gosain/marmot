// The -wpo object key of a module holds the whole-program facts only as
// far as phase 3 reads them for that module (WholeProgram.cpp objKeyFacts).
// u calls a function of type i64 (i64) indirectly; phase 3 promotes that
// call by the program's address-taken functions of that type.
// Hit: program 2 adds an address-taken function of another type. u's
// object comes from the cache: only main's object is new.
// Miss: program 3 adds a second candidate of u's call type. u's key
// changes, and so does its object (two promoted candidates, not one).
// Miss: a cache that holds program 3 builds program 1 (two candidates to
// one, which devirtualizes): u's object equals program 1's cold build.
// Miss: program 5 makes u's one candidate copyable (same set): u may no
// longer call it directly, and its object equals a cold build.
// RUN: rm -rf %t && mkdir -p %t
// RUN: printf '%s %t/m1.o\n%S/Inputs/wpo-objkey-u.mlir %t/u1.o\n' > %t/jobs1
// RUN: printf '%S/Inputs/wpo-objkey-main2.mlir %t/m2.o\n%S/Inputs/wpo-objkey-u.mlir %t/u2.o\n' > %t/jobs2
// RUN: printf '%S/Inputs/wpo-objkey-main3.mlir %t/m3.o\n%S/Inputs/wpo-objkey-u.mlir %t/u3.o\n' > %t/jobs3
// RUN: %backend -O2 -batch %t/jobs1 -wpo -cache-dir %t/c
// RUN: %clang %t/m1.o %t/u1.o -o %t/e1 && %t/e1; test $? -eq 42
// RUN: find %t/c -name '*.o' | wc -l > %t/n1
// RUN: %backend -O2 -batch %t/jobs2 -wpo -cache-dir %t/c
// RUN: %clang %t/m2.o %t/u2.o -o %t/e2 && %t/e2; test $? -eq 42
// RUN: test $(( $(find %t/c -name '*.o' | wc -l) - $(cat %t/n1) )) -eq 1
// RUN: cmp %t/u1.o %t/u2.o
// RUN: find %t/c -name '*.o' | wc -l > %t/n2
// RUN: %backend -O2 -batch %t/jobs3 -wpo -cache-dir %t/c
// RUN: %clang %t/m3.o %t/u3.o -o %t/e3 && %t/e3; test $? -eq 42
// RUN: test $(( $(find %t/c -name '*.o' | wc -l) - $(cat %t/n2) )) -eq 2
// RUN: %not cmp -s %t/u1.o %t/u3.o
// The rebuilt object equals a cold build of program 3.
// RUN: printf '%S/Inputs/wpo-objkey-main3.mlir %t/m3c.o\n%S/Inputs/wpo-objkey-u.mlir %t/u3c.o\n' > %t/jobs3c
// RUN: %backend -O2 -batch %t/jobs3c -wpo -cache-dir %t/c3c
// RUN: cmp %t/u3.o %t/u3c.o
// RUN: printf '%s %t/m4.o\n%S/Inputs/wpo-objkey-u.mlir %t/u4.o\n' > %t/jobs4
// RUN: %backend -O2 -batch %t/jobs3c -wpo -cache-dir %t/c4
// RUN: find %t/c4 -name '*.o' | wc -l > %t/n4
// RUN: %backend -O2 -batch %t/jobs4 -wpo -cache-dir %t/c4
// RUN: test $(( $(find %t/c4 -name '*.o' | wc -l) - $(cat %t/n4) )) -eq 2
// RUN: cmp %t/u1.o %t/u4.o
// RUN: %clang %t/m4.o %t/u4.o -o %t/e4 && %t/e4; test $? -eq 42
// RUN: printf '%S/Inputs/wpo-objkey-main5.mlir %t/m5.o\n%S/Inputs/wpo-objkey-u.mlir %t/u5.o\n' > %t/jobs5
// RUN: printf '%S/Inputs/wpo-objkey-main5.mlir %t/m5c.o\n%S/Inputs/wpo-objkey-u.mlir %t/u5c.o\n' > %t/jobs5c
// RUN: find %t/c -name '*.o' | wc -l > %t/n5
// RUN: %backend -O2 -batch %t/jobs5 -wpo -cache-dir %t/c
// RUN: test $(( $(find %t/c -name '*.o' | wc -l) - $(cat %t/n5) )) -eq 2
// RUN: %not cmp -s %t/u1.o %t/u5.o
// RUN: %backend -O2 -batch %t/jobs5c -wpo -cache-dir %t/c5c
// RUN: cmp %t/u5.o %t/u5c.o
// RUN: %clang %t/m5.o %t/u5.o -o %t/e5 && %t/e5; test $? -eq 42
module {
  llvm.func @"u.Apply"(!llvm.ptr, i64) -> i64
  llvm.func @"m.dbl"(%x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %r = llvm.add %x, %x : i64
    llvm.return %r : i64
  }
  llvm.func @main() -> i32 {
    %f = llvm.mlir.addressof @"m.dbl" : !llvm.ptr
    %c21 = llvm.mlir.constant(21 : i64) : i64
    %a = llvm.call @"u.Apply"(%f, %c21) : (!llvm.ptr, i64) -> i64
    %r = llvm.trunc %a : i64 to i32
    llvm.return %r : i32
  }
}
