// RUN: printf '%s %t.a.ll\n%S/Inputs/wpo-esc-b.mlir %t.b.ll\n%S/Inputs/wpo-esc-c.mlir %t.c.ll\n' > %t.jobs
// RUN: env MARMOT_ESCAPE_GRAPH=0 %backend -O2 -emit=llvm -batch %t.jobs -wpo
// RUN: cat %t.a.ll %t.b.ll %t.c.ll > %t.expected
// RUN: rm -rf %t.cache %t.log
// RUN: env -u MARMOT_ESCAPE_GRAPH MARMOT_MEMLOG=%t.log %backend -O2 -emit=llvm -batch %t.jobs -wpo -cache-dir %t.cache
// RUN: cat %t.a.ll %t.b.ll %t.c.ll | cmp %t.expected -
// RUN: grep -aq '^outer[[:space:]]0000$' %t.cache/*/*.esc
// RUN: grep -aq '^outer[[:space:]]1000$' %t.cache/*/*.esc
// RUN: env MARMOT_ESCAPE_GRAPH=1 MARMOT_MEMLOG=%t.log %backend -O2 -emit=llvm -batch %t.jobs -wpo -cache-dir %t.cache
// RUN: env -u MARMOT_ESCAPE_GRAPH %backend -O2 -emit=obj -batch %t.jobs -wpo -cache-dir %t.cache
// RUN: env MARMOT_ESCAPE_GRAPH=1 %backend -O2 -emit=obj -batch %t.jobs -wpo -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: env MARMOT_ESCAPE_GRAPH=0 %backend -O2 -emit=obj -batch %t.jobs -wpo -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MISS
// RUN: env MARMOT_ESCAPE_GRAPH=check %backend -O2 -emit=obj -batch %t.jobs -wpo -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MISS
// HIT: compiled 0 of 3 objects
// MISS: compiled 3 of 3 objects
// RUN: find %t.cache -name '*.esc' -delete
// RUN: env MARMOT_ESCAPE_GRAPH=1 MARMOT_MEMLOG=%t.log %backend -O2 -emit=llvm -batch %t.jobs -wpo -cache-dir %t.cache
// RUN: env MARMOT_ESCAPE_GRAPH=check MARMOT_MEMLOG=%t.log %backend -O2 -emit=llvm -batch %t.jobs -wpo
// RUN: %FileCheck %s < %t.log
// CHECK: memlog escape-graph 3 modules 4 evaluations 5 reused 0 checked
// CHECK: memlog escape-graph 0 modules 0 evaluations 5 reused 0 checked
// CHECK: memlog escape-graph 3 modules 4 evaluations 5 reused 0 checked
// CHECK: memlog escape-graph 3 modules 4 evaluations 5 reused 4 checked
module {
  llvm.func @"b.Read"(!llvm.ptr) -> i64
  llvm.func @"b.Pass"(!llvm.ptr)
  llvm.func @unknown(!llvm.ptr)
  llvm.func @strlen(!llvm.ptr) -> i64
  llvm.func @nocap(!llvm.ptr {llvm.nocapture})
  llvm.func @decl(!llvm.ptr {go.noescape})
  llvm.func @main() -> i32 {
    %z = llvm.mlir.constant(0 : i32) : i32
    llvm.return %z : i32
  }
  llvm.func @outer(%p: !llvm.ptr, %q: !llvm.ptr, %r: !llvm.ptr, %n: i64) {
    llvm.call @inner(%q, %p) : (!llvm.ptr, !llvm.ptr) -> ()
    %v = llvm.call @strlen(%p) : (!llvm.ptr) -> i64
    llvm.call @nocap(%p) : (!llvm.ptr) -> ()
    llvm.call @decl(%p) : (!llvm.ptr) -> ()
    llvm.call @unknown(%r) : (!llvm.ptr) -> ()
    llvm.return
  }
  llvm.func internal @inner(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.call @"b.Read"(%q) : (!llvm.ptr) -> i64
    llvm.call @"b.Pass"(%p) : (!llvm.ptr) -> ()
    llvm.call @outer(%q, %p, %p, %v) : (!llvm.ptr, !llvm.ptr, !llvm.ptr, i64) -> ()
    llvm.return
  }
}
