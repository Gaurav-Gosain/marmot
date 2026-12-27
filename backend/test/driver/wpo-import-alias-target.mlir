// An accessor of the target alone must stay at home. Importing safe
// must not resolve a declaration with a copy of a weak alias target.
// RUN: for caller in %s %S/Inputs/alias-store.mlir; do \
// RUN:   check=ADDR; if [ "$caller" != "%s" ]; then check=STORE; fi; \
// RUN:   printf "$caller %t.a.o\n%S/Inputs/alias-target.mlir %t.b.o\n" > %t.jobs; \
// RUN:   for mode in dev 0 1; do \
// RUN:     flag=-wpo; if [ "$mode" = dev ]; then flag=''; mode=0; fi; \
// RUN:     env MARMOT_ONE_OWNER=$mode %backend -O2 -verify-each $flag -batch %t.jobs -time 2> %t.log && \
// RUN:     %FileCheck %s --check-prefix=$check-STATS < %t.log && \
// RUN:     %llvm-nm %t.a.o | %FileCheck %s --check-prefix=$check --implicit-check-not=safe && \
// RUN:     %clang %t.a.o %t.b.o -o %t.exe && %t.exe && \
// RUN:     %clang %t.b.o %t.a.o -o %t.exe && %t.exe || exit 1; \
// RUN:   done; \
// RUN: done
// ADDR-STATS: 0 imported
// ADDR-DAG: U {{_?}}accessor
// ADDR-DAG: U {{_?}}alias
// ADDR-DAG: U {{_?}}functionAddress
// ADDR-DAG: U {{_?}}fnAlias
// STORE-STATS: 1 imported
// STORE-DAG: U {{_?}}alias
// STORE-DAG: U {{_?}}castAlias
// STORE-DAG: U {{_?}}data
// STORE-DAG: U {{_?}}fnAlias
// STORE-DAG: U {{_?}}state
// STORE-DAG: U {{_?}}target
module attributes {marmot.package = "p"} {
  llvm.mlir.global external @alias() : i32
  llvm.func @accessor() -> !llvm.ptr
  llvm.func @fnAlias()
  llvm.func @functionAddress() -> !llvm.ptr
  llvm.func @main() -> i32 {
    %p = llvm.call @accessor() : () -> !llvm.ptr
    %q = llvm.mlir.addressof @alias : !llvm.ptr
    %d = llvm.icmp "ne" %p, %q : !llvm.ptr
    %x = llvm.call @functionAddress() : () -> !llvm.ptr
    %y = llvm.mlir.addressof @fnAlias : !llvm.ptr
    %e = llvm.icmp "ne" %x, %y : !llvm.ptr
    %any = llvm.or %d, %e : i1
    %r = llvm.zext %any : i1 to i32
    llvm.return %r : i32
  }
}
