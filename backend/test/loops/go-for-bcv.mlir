// A go for loop with a bounds check, without -par: bounds check
// versioning (Rule V) gives the loop a fast copy without the check, behind
// a guard that proves every index in range for the whole loop. Only the
// fast copy runs in parallel: the chunk function has no panic exit. The
// slow copy keeps the check and runs serially, so an index out of range
// panics on the caller, with the index and length of gc's message. The
// claim of the source drops no bounds term: the Rule V report holds the
// check, as for any versioned loop.
// RUN: %backend -O2 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s < %t.ll
// RUN: %FileCheck %s --check-prefix=CHUNK < %t.ll
// RUN: rm -f %t.json
// RUN: %backend -O2 -loops-version-report=%t.json -emit=llvm -o %t2.ll %s
// RUN: cmp %t.ll %t2.ll
// RUN: python3 %S/Inputs/version_report_check.py %t.json | %FileCheck %s --check-prefix=REPORT
// REMARK-DAG: loops: fill_gofor: {{.*}}bounds checks versioned (1 checks
// REMARK-DAG: loops: fill_gofor: {{.*}}parallel (go for), 0 reductions
// REPORT: report ok: 1 loops
// CHECK-LABEL: define void @fill_gofor(
// CHECK: bcv.ok
// CHECK: call void @rt_parallel_for
// CHECK: call void @panicIndex(
// CHUNK-LABEL: define internal void @"fill_gofor$par"(
// CHUNK-NOT: panicIndex
// CHUNK: ret void
module {
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // go for i in [0, n): p[i] = i*i, with a bounds check against len.
  llvm.func @fill_gofor(%p: !llvm.ptr, %len: i64, %n: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %z = llvm.icmp "sgt" %n, %c0 : i64
    llvm.cond_br %z, ^loop(%c0 : i64), ^done
  ^loop(%i: i64):
    %ok = llvm.icmp "ult" %i, %len : i64
    llvm.cond_br %ok, ^body, ^panic(%i : i64)
  ^body:
    %a = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %sq = llvm.mul %i, %i : i64
    llvm.store %sq, %a : i64, !llvm.ptr
    %i2 = llvm.add %i, %c1 : i64
    %c = llvm.icmp "slt" %i2, %n : i64
    llvm.cond_br %c, ^loop(%i2 : i64), ^done {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  ^panic(%x: i64):
    llvm.call @panicIndex(%x, %len) : (i64, i64) -> ()
    llvm.unreachable
  }
}
