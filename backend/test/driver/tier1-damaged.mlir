// Background tier 1 drops a spooled module whose text changed after the
// spool: here a constant, so the module still parses and would compile to
// a wrong object. The .fp file holds the module text's hash (spoolTier1),
// and -tier1-run checks it before it compiles. The next batch then keeps
// its tier0 object, and the program gives 42, not 43.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: test $(ls %t.spool/*.mlir | wc -l) -eq 1
// RUN: for f in %t.spool/*.mlir; do sed 's/40 : i64/41 : i64/' $f > $f.new && mv $f.new $f; done
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: test $(ls %t.spool | grep -c mlir) -eq 0
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s
// RUN: %clang %t.a.o -o %t.exe && %t.exe; test $? -eq 42
// CHECK: 0 tier 1 objects
module {
  llvm.mlir.global internal @counter(40 : i64) : i64
  llvm.func internal @bump() -> i64 {
    %p = llvm.mlir.addressof @counter : !llvm.ptr
    %v = llvm.load %p : !llvm.ptr -> i64
    %two = llvm.mlir.constant(2 : i64) : i64
    %w = llvm.add %v, %two : i64
    llvm.store %w, %p : i64, !llvm.ptr
    llvm.return %w : i64
  }
  llvm.func @main() -> i32 {
    %b = llvm.call @bump() : () -> i64
    %r = llvm.trunc %b : i64 to i32
    llvm.return %r : i32
  }
}
