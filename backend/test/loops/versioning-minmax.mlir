// Rule V, -loops-bcv-minmax (MARMOT_LOOPS_VERSION=1): a blocked loop whose
// inner loop runs to e = min(jj+64, n), so the inner count -1 - jj + smin(jj+64, n)
// changes with jj and the checked value j is not affine in the blocked loop. The
// value runs from jj to end = -1 + smin(jj+64, n) (jj cancels), the forms
// push adds into the smin, and the guard is smin(64*btc + 63, n - 1) < len.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -loops-bcv-minmax -loops-remarks -loops-version-report=%t.jsonl -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s --check-prefix=IR < %t.ll
// RUN: %FileCheck %s --check-prefix=REPORT < %t.jsonl
// Without the switch the blocked loops are not versioned (the mutation of the check).
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -loops-remarks -emit=llvm -o %t2.ll %s 2>&1 | %FileCheck %s --check-prefix=NOMM
// Without MARMOT_LOOPS_VERSION no loop is versioned.
// RUN: env -u MARMOT_LOOPS_VERSION %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -loops-bcv-minmax -emit=llvm -o %t3.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t3.ll

// REMARK: loops: blk: loop {{.*}}: versioned (version-only mode)
// REMARK: loops: blkdown: loop {{.*}}: not versioned: min/max bound: no latch count for a downward inner loop
// REMARK: loops: blkshort: loop {{.*}}: versioned (version-only mode)
// REMARK: loops: blkstep2: loop {{.*}}: not versioned: min/max bound needs a unit inner step

// The guard compares smin(64*blocks - 1, n - 1) with len. The fast copy's
// vector loop has one exit: n.vec = trip - (trip mod 32), no forced tail. The
// slow copy keeps the bounds check exit and the forced scalar tail.
// IR-LABEL: define void @blk(
// IR: %[[MX:smin[0-9]*]] = tail call i64 @llvm.smin.i64(
// IR-NEXT: icmp slt i64 %[[MX]], %1
// IR: br i1 %bcv.ok{{[0-9]*}}, label %.preheader5.fast, label %.preheader5
// IR: %n.mod.vf{{[0-9]+}} = and i64 %smin{{[0-9]+}}, 31
// IR-NOT: select i1 %{{[^,]+}}, i64 32,
// IR: {{^}}.preheader5:
// IR: select i1 %{{[^,]+}}, i64 32, i64 %n.mod.vf
// IR-LABEL: define void @blkshort(
// IR: br i1 %bcv.ok{{[0-9]*}}, label %.preheader5.fast, label %.preheader5

// REPORT: {"func":"blk",{{.*}}"x":{"mm":{"value":{{[0-9]+}},"mn":{{[0-9]+}},"mx":{{[0-9]+}},"leaves":[{{.*}}],"inner":[{"rec":{{[0-9]+}},"count":{{[0-9]+}},"end":{{[0-9]+}}}]}}
// REPORT: {"func":"blkshort",{{.*}}"x":{"mm":

// NOMM: loops: blk: loop {{.*}}: not versioned: checked value is not affine in the loop
// NOMM: loops: blk: loop {{.*}}: versioned (version-only mode), vector candidate
// NOMM: loops: blkshort: loop {{.*}}: not versioned: checked value is not affine in the loop

// OFF-NOT: bcv.

module {
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // for jj := 0; jj < n; jj += 64 { e := min(jj+64, n); for j := jj; j < e; j++ { c[j] += 1 } }
  llvm.func @blk(%c: !llvm.ptr, %lenc: i64, %n: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %one = llvm.mlir.constant(1.0 : f32) : f32
    %z = llvm.icmp "slt" %c0, %n : i64
    llvm.cond_br %z, ^outer(%c0 : i64), ^done
  ^outer(%jj: i64):
    %top = llvm.add %jj, %c64 : i64
    %lt = llvm.icmp "slt" %top, %n : i64
    %e = llvm.select %lt, %top, %n : i1, i64
    %zj = llvm.icmp "slt" %jj, %e : i64
    llvm.cond_br %zj, ^inner(%jj : i64), ^latch
  ^inner(%j: i64):
    %ok = llvm.icmp "ult" %j, %lenc : i64
    llvm.cond_br %ok, ^b1, ^panic(%j, %lenc : i64, i64)
  ^b1:
    %p = llvm.getelementptr %c[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v = llvm.load %p : !llvm.ptr -> f32
    %v2 = llvm.fadd %v, %one : f32
    llvm.store %v2, %p : f32, !llvm.ptr
    %j2 = llvm.add %j, %c1 : i64
    %cj = llvm.icmp "slt" %j2, %e : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %jj2 = llvm.add %jj, %c64 : i64
    %cc = llvm.icmp "slt" %jj2, %n : i64
    llvm.cond_br %cc, ^outer(%jj2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }

  // The mirror, s = -1: for j := e - 1; j >= jj; j-- { c[j] += 1 }.
  llvm.func @blkdown(%c: !llvm.ptr, %lenc: i64, %n: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %one = llvm.mlir.constant(1.0 : f32) : f32
    %z = llvm.icmp "slt" %c0, %n : i64
    llvm.cond_br %z, ^outer(%c0 : i64), ^done
  ^outer(%jj: i64):
    %top = llvm.add %jj, %c64 : i64
    %lt = llvm.icmp "slt" %top, %n : i64
    %e = llvm.select %lt, %top, %n : i1, i64
    %s = llvm.sub %e, %c1 : i64
    %zj = llvm.icmp "sge" %s, %jj : i64
    llvm.cond_br %zj, ^inner(%s : i64), ^latch
  ^inner(%j: i64):
    %ok = llvm.icmp "ult" %j, %lenc : i64
    llvm.cond_br %ok, ^b1, ^panic(%j, %lenc : i64, i64)
  ^b1:
    %p = llvm.getelementptr %c[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v = llvm.load %p : !llvm.ptr -> f32
    %v2 = llvm.fadd %v, %one : f32
    llvm.store %v2, %p : f32, !llvm.ptr
    %j2 = llvm.sub %j, %c1 : i64
    %cj = llvm.icmp "sge" %j2, %jj : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %jj2 = llvm.add %jj, %c64 : i64
    %cc = llvm.icmp "slt" %jj2, %n : i64
    llvm.cond_br %cc, ^outer(%jj2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }

  // The last blocks may be empty: e = min(jj+64, m) with m < jj for the blocks
  // past m. The count is -1 if the inner loop does not run, so the guard 0 <= count fails then.
  llvm.func @blkshort(%c: !llvm.ptr, %lenc: i64, %n: i64, %m: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %one = llvm.mlir.constant(1.0 : f32) : f32
    %z = llvm.icmp "slt" %c0, %n : i64
    llvm.cond_br %z, ^outer(%c0 : i64), ^done
  ^outer(%jj: i64):
    %top = llvm.add %jj, %c64 : i64
    %lt = llvm.icmp "slt" %top, %m : i64
    %e = llvm.select %lt, %top, %m : i1, i64
    %zj = llvm.icmp "slt" %jj, %e : i64
    llvm.cond_br %zj, ^inner(%jj : i64), ^latch
  ^inner(%j: i64):
    %ok = llvm.icmp "ult" %j, %lenc : i64
    llvm.cond_br %ok, ^b1, ^panic(%j, %lenc : i64, i64)
  ^b1:
    %p = llvm.getelementptr %c[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v = llvm.load %p : !llvm.ptr -> f32
    %v2 = llvm.fadd %v, %one : f32
    llvm.store %v2, %p : f32, !llvm.ptr
    %j2 = llvm.add %j, %c1 : i64
    %cj = llvm.icmp "slt" %j2, %e : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %jj2 = llvm.add %jj, %c64 : i64
    %cc = llvm.icmp "slt" %jj2, %n : i64
    llvm.cond_br %cc, ^outer(%jj2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }

  // Step 2 inside the block: j += 2 is not handled (a unit step only).
  llvm.func @blkstep2(%c: !llvm.ptr, %lenc: i64, %n: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c2 = llvm.mlir.constant(2 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %one = llvm.mlir.constant(1.0 : f32) : f32
    %z = llvm.icmp "slt" %c0, %n : i64
    llvm.cond_br %z, ^outer(%c0 : i64), ^done
  ^outer(%jj: i64):
    %top = llvm.add %jj, %c64 : i64
    %lt = llvm.icmp "slt" %top, %n : i64
    %e = llvm.select %lt, %top, %n : i1, i64
    %zj = llvm.icmp "slt" %jj, %e : i64
    llvm.cond_br %zj, ^inner(%jj : i64), ^latch
  ^inner(%j: i64):
    %ok = llvm.icmp "ult" %j, %lenc : i64
    llvm.cond_br %ok, ^b1, ^panic(%j, %lenc : i64, i64)
  ^b1:
    %p = llvm.getelementptr %c[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v = llvm.load %p : !llvm.ptr -> f32
    %v2 = llvm.fadd %v, %one : f32
    llvm.store %v2, %p : f32, !llvm.ptr
    %j2 = llvm.add %j, %c2 : i64
    %cj = llvm.icmp "slt" %j2, %e : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %jj2 = llvm.add %jj, %c64 : i64
    %cc = llvm.icmp "slt" %jj2, %n : i64
    llvm.cond_br %cc, ^outer(%jj2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }
}
