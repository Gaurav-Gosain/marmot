// Rule V, versioning-only mode (MARMOT_LOOPS_VERSION=1): a nested loop of
// unknown trip count is versioned when its innermost loops are vector
// candidates (-loops-version-vector). blockrow is numgo's blocked f32 GEMM row
// update, for j := jj; j < min(jj+64, n); j++ { c[j] += a*b[j] }, inside a row
// loop that rule V cannot version (it stops when *stop is set, an exit that
// does not panic), as in gemmF32, whose outer loops fail for other reasons. Its bounds checks are exits, and for those the loop vectorizer keeps a
// scalar epilogue of 1 to VF*UF iterations: n.vec = trip - (n.mod.vf == 0 ?
// VF*UF : n.mod.vf), so 32 of 64 iterations at x86-64-v3. The fast copy has
// one exit: n.vec = trip & -32, and the rest goes to a vector epilogue.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s --check-prefix=TAIL < %t.ll
// RUN: %FileCheck %s --check-prefix=FASTVEC < %t.ll
// With the policy off (the old cost policy: an unknown trip count is short),
// only the forced-tail form is left: this run is the mutation of the check.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -loops-version-vector=false -loops-remarks -emit=llvm -o %t2.ll %s 2>&1 | %FileCheck %s --check-prefix=SHORT
// RUN: %FileCheck %s --check-prefix=FORCED < %t2.ll
// Without the switch no loop is versioned.
// RUN: env -u MARMOT_LOOPS_VERSION %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -emit=llvm -o %t3.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t3.ll

// REMARK: loops: blockrow: loop {{.*}}: versioned (version-only mode), vector candidate
// REMARK: loops: flip: loop {{.*}}: not versioned: cost policy (max trip 0)
// TAIL-LABEL: define void @blockrow(
// TAIL-DAG: br i1 %bcv.ok
// TAIL-DAG: %n.vec{{[0-9]*}} = and i64 %{{[^,]+}}, -32
// TAIL-DAG: call void @panicIndex(
// TAIL-LABEL: define void @flip(
// The fast copy's vector loop exits on that n.vec. The forced select is the
// slow copy's: LLVM hoists it into the shared preheader.
// FASTVEC-LABEL: define void @blockrow(
// FASTVEC: %[[NV:n.vec[0-9]*]] = and i64 %{{[^,]+}}, -32
// FASTVEC: br i1 %bcv.ok{{[0-9]*}}, label %iter.check, label %.preheader.slow.pre
// FASTVEC: {{^}}vector.body{{[0-9]*}}:
// FASTVEC: icmp eq i64 %index.next{{[0-9]*}}, %[[NV]]
// FASTVEC: {{^}}.preheader.slow.pre:
// SHORT: loops: blockrow: loop {{.*}}: not versioned: cost policy (max trip 0)
// FORCED-LABEL: define void @blockrow(
// FORCED-NOT: bcv.ok
// FORCED: = select i1 %{{[^,]+}}, i64 32, i64 %n.mod.vf
// FORCED-NOT: %n.vec{{[0-9]*}} = and i64 %{{[^,]+}}, -32
// FORCED-LABEL: define void @flip(
// OFF-NOT: bcv.

module {
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // for r := 0; r < rows && *stop == 0; r++ { for j := jj; j < min(jj+64, n); j++ { c[j] += a * b[j] } }
  // with the checks j < lenc and j < lenb.
  llvm.func @blockrow(%c: !llvm.ptr, %lenc: i64, %b: !llvm.ptr, %lenb: i64, %a: f32, %n: i64, %jj: i64, %rows: i64, %stop: !llvm.ptr) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %top = llvm.add %jj, %c64 : i64
    %lt = llvm.icmp "slt" %top, %n : i64
    %jend = llvm.select %lt, %top, %n : i1, i64
    %zr = llvm.icmp "sgt" %rows, %c0 : i64
    llvm.cond_br %zr, ^outer(%c0 : i64), ^done
  ^outer(%r: i64):
    %sv = llvm.load volatile %stop : !llvm.ptr -> i64
    %go = llvm.icmp "eq" %sv, %c0 : i64
    llvm.cond_br %go, ^body, ^done
  ^body:
    %zj = llvm.icmp "slt" %jj, %jend : i64
    llvm.cond_br %zj, ^inner(%jj : i64), ^latch
  ^inner(%j: i64):
    %okc = llvm.icmp "ult" %j, %lenc : i64
    llvm.cond_br %okc, ^b1, ^panic(%j, %lenc : i64, i64)
  ^b1:
    %okb = llvm.icmp "ult" %j, %lenb : i64
    llvm.cond_br %okb, ^b2, ^panic(%j, %lenb : i64, i64)
  ^b2:
    %bp = llvm.getelementptr %b[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %bv = llvm.load %bp : !llvm.ptr -> f32
    %cp = llvm.getelementptr %c[%j] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %cv = llvm.load %cp : !llvm.ptr -> f32
    %m = llvm.fmul %a, %bv : f32
    %s = llvm.fadd %cv, %m : f32
    llvm.store %s, %cp : f32, !llvm.ptr
    %j2 = llvm.add %j, %c1 : i64
    %cj = llvm.icmp "slt" %j2, %jend : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^latch
  ^latch:
    %r2 = llvm.add %r, %c1 : i64
    %cr = llvm.icmp "slt" %r2, %rows : i64
    llvm.cond_br %cr, ^outer(%r2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }

  // fannkuch's flip: for r < rows && *stop == 0 { for i, j := 0, k; i < j; i, j = i+1, j-1 { p[i], p[j] = p[j], p[i] } }
  // with the checks i < lenp and j < lenp. j steps down, so the loop is not a
  // vector candidate and keeps the short-loop policy.
  llvm.func @flip(%p: !llvm.ptr, %lenp: i64, %k: i64, %rows: i64, %stop: !llvm.ptr) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %zr = llvm.icmp "sgt" %rows, %c0 : i64
    llvm.cond_br %zr, ^outer(%c0 : i64), ^done
  ^outer(%r: i64):
    %sv = llvm.load volatile %stop : !llvm.ptr -> i64
    %go = llvm.icmp "eq" %sv, %c0 : i64
    llvm.cond_br %go, ^body, ^done
  ^body:
    %z = llvm.icmp "slt" %c0, %k : i64
    llvm.cond_br %z, ^inner(%c0, %k : i64, i64), ^latch
  ^inner(%i: i64, %j: i64):
    %oki = llvm.icmp "ult" %i, %lenp : i64
    llvm.cond_br %oki, ^b1, ^panic(%i, %lenp : i64, i64)
  ^b1:
    %okj = llvm.icmp "ult" %j, %lenp : i64
    llvm.cond_br %okj, ^b2, ^panic(%j, %lenp : i64, i64)
  ^b2:
    %ip = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %jp = llvm.getelementptr %p[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %iv = llvm.load %ip : !llvm.ptr -> i64
    %jv = llvm.load %jp : !llvm.ptr -> i64
    llvm.store %jv, %ip : i64, !llvm.ptr
    llvm.store %iv, %jp : i64, !llvm.ptr
    %i2 = llvm.add %i, %c1 : i64
    %j2 = llvm.sub %j, %c1 : i64
    %c = llvm.icmp "slt" %i2, %j2 : i64
    llvm.cond_br %c, ^inner(%i2, %j2 : i64, i64), ^latch
  ^latch:
    %r2 = llvm.add %r, %c1 : i64
    %cr = llvm.icmp "slt" %r2, %rows : i64
    llvm.cond_br %cr, ^outer(%r2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }
}
