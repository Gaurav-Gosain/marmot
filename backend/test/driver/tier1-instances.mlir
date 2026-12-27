// Only the instance changes. Keep the tier 0 object, invalidate the
// importer at tier 1, then check the result of inlining the new body.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %s %t.d/main.mlir
// RUN: sed 's/llvm.func @/llvm.func linkonce_odr @/' %S/Inputs/dev-import-b.mlir > %t.src
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t.src","rb").read()).hexdigest())') && \
// RUN: cp %t.src %t.d/instances-$h.mlir && echo "%t.d/main.mlir %t.o main+instances-$h" > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: %llvm-nm %t.o | %FileCheck %s --check-prefix=CALL
// RUN: cp %t.o %t.t0 && cp %t.spool/*.mlir %t.old && cp %t.spool/*.fp %t.check
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=WARM
// RUN: %llvm-nm --defined-only %t.o | %FileCheck %s --check-prefix=COPY
// RUN: %clang %t.o -o %t.exe && %t.exe; test $? -eq 12
// RUN: sed 's/constant(3 : i64)/constant(5 : i64)/' %t.src > %t.new
// RUN: h=$(python3 -c 'import hashlib; print(hashlib.sha256(open("%t.new","rb").read()).hexdigest())') && \
// RUN: cp %t.new %t.d/instances-$h.mlir && echo "%t.d/main.mlir %t.o main+instances-$h" > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: cmp %t.o %t.t0
// Even an intact pair and its matching check file have the wrong key.
// RUN: rm %t.spool/epoch && cp %t.old %t.spool/*.mlir && cp %t.check %t.spool/*.fp
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: test -s %t.spool/epoch
// Damage the second text only. The next attempt still takes tier 0.
// RUN: for f in %t.spool/*.mlir; do echo ' ' >> "$f"; done
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=HIT
// The worker must not need the build's pins.
// RUN: rm %t.d/instances-*.mlir
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s --check-prefix=WARM
// RUN: %clang %t.o -o %t.exe && %t.exe; test $? -eq 20
// CALL: U {{_?}}p.Small
// COPY: {{_?}}p.Big
// HIT: compiled 0 of 1 objects
// HIT: 0 tier 1 objects
// WARM: 1 tier 1 objects
module attributes {marmot.package = "p"} {
  llvm.func @"p.Small"(i64) -> i64
  // The address-taken root must still have a linkonce copy in this
  // object. The link above includes no separate instance object.
  llvm.func @"p.Big"(i64) -> i64
  llvm.mlir.global external constant @callback() : !llvm.ptr {
    %f = llvm.mlir.addressof @"p.Big" : !llvm.ptr
    llvm.return %f : !llvm.ptr
  }
  llvm.func @main() -> i32 {
    %x = llvm.mlir.constant(4 : i64) : i64
    %v = llvm.call @"p.Small"(%x) : (i64) -> i64
    %r = llvm.trunc %v : i64 to i32
    llvm.return %r : i32
  }
}
