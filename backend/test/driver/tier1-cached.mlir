// Background tier 1 and a module that is in the cache at tier0 only (a batch
// without -tier1-spool compiled it). A batch with -tier1-spool takes the tier0
// object and spools nothing: a warm build adds no work. With
// -tier1-spool-cached it spools the module, -tier1-run compiles it, and the
// next batch takes the -O2 object and spools nothing.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d %t.spool && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=COLD
// RUN: cp %t.a.o %t.t0.o
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: test $(ls %t.spool | grep -c mlir) -eq 0
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -tier1-spool-cached -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: cmp %t.a.o %t.t0.o
// RUN: test $(ls %t.spool/*.mlir | wc -l) -eq 1
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-spool-cached -tier1-run
// RUN: test $(ls %t.spool | grep -c mlir) -eq 0
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -tier1-spool-cached -time 2>&1 | %FileCheck %s --check-prefix=WARM
// RUN: %not cmp -s %t.a.o %t.t0.o
// RUN: test $(ls %t.spool | grep -c mlir) -eq 0
// The option is not part of the cache key: a batch without it takes the object.
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=WARM
// COLD: compiled 1 of 1 objects
// HIT: compiled 0 of 1 objects
// HIT: 0 tier 1 objects
// WARM: compiled 0 of 1 objects
// WARM: 1 tier 1 objects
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
