// Rule V on a loop that holds another loop (-loops-bcv-nest), in the
// versioning-only mode (MARMOT_LOOPS_VERSION=1), which turns it on unless
// the command line sets it. rows is the sgemm micro-kernel's k loop: each
// iteration cuts a[p*6 : p*6+6] (the check hi > len(a)) and then runs an
// inner loop. The guard proves 6*kc <= len(a) without wrapping, so the fast
// copy has no check and the slow copy keeps it (one panic call).
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s --check-prefix=NEST < %t.ll
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-bcv-nest=false -emit=llvm -o %t2.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t2.ll
// Without the switch and without -par no loop is versioned.
// RUN: env -u MARMOT_LOOPS_VERSION %backend -O2 -emit=llvm -o %t3.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t3.ll

// REMARK: loops: rows: loop {{.*}}: versioned (version-only mode)
// REMARK-NOT: loops: rows: loop {{.*}}: versioned
// NEST-LABEL: define void @rows(
// NEST: br i1 %bcv.ok
// NEST: .fast
// NEST: call void @panicIndex(
// NEST-NOT: call void @panicIndex(
// NEST: }
// OFF-NOT: bcv.ok

module {
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // for p := range kc { x := a[p*6 : p*6+6][0]; for j := range m { t[j] += x } }
  llvm.func @rows(%a: !llvm.ptr, %lena: i64, %kc: i64, %t: !llvm.ptr, %m: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c6 = llvm.mlir.constant(6 : i64) : i64
    %z = llvm.icmp "sgt" %kc, %c0 : i64
    llvm.cond_br %z, ^outer(%c0 : i64), ^done
  ^outer(%p: i64):
    %lo = llvm.mul %p, %c6 : i64
    %hi = llvm.add %lo, %c6 : i64
    %bad = llvm.icmp "ugt" %hi, %lena : i64
    llvm.cond_br %bad, ^panic(%hi : i64), ^pre
  ^pre:
    %ap = llvm.getelementptr %a[%lo] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %ap : !llvm.ptr -> i64
    %zm = llvm.icmp "sgt" %m, %c0 : i64
    llvm.cond_br %zm, ^inner(%c0 : i64), ^latch
  ^inner(%j: i64):
    %tp = llvm.getelementptr %t[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v = llvm.load %tp : !llvm.ptr -> i64
    %v2 = llvm.add %v, %x : i64
    llvm.store %v2, %tp : i64, !llvm.ptr
    %j2 = llvm.add %j, %c1 : i64
    %cj = llvm.icmp "slt" %j2, %m : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %p2 = llvm.add %p, %c1 : i64
    %c = llvm.icmp "slt" %p2, %kc : i64
    llvm.cond_br %c, ^outer(%p2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%h: i64):
    llvm.call @panicIndex(%h, %lena) : (i64, i64) -> ()
    llvm.unreachable
  }
}
