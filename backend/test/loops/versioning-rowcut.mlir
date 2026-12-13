// Rule V, versioning-only mode (MARMOT_LOOPS_VERSION=1), run time sign form
// (-loops-rtsign, on in this mode): rowcut cuts row := c[i*n : i*n+n] with a
// run time n and adds 1 to each element. The cut's checks step by n, a stride
// of unknown sign; the guard checks 1 <= n <= 2^30 and the row count <= 2^30
// (sym_step_ok), so the row loop is versioned with its inner loop and the
// checks run once per entry of the row loop. The outer loop stops when *stop
// is set (an exit that does not panic), so rule V cannot version it.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s --check-prefix=IR < %t.ll
// Without the run time sign form no loop is versioned (the inner loop's
// check j < n is gone before rule V runs). This run is the mutation of the
// check.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-rtsign=false -loops-remarks -emit=llvm -o %t2.ll %s 2>&1 | %FileCheck %s --check-prefix=NOSIGN
// Without the switch no loop is versioned.
// RUN: env -u MARMOT_LOOPS_VERSION %backend -O2 -emit=llvm -o %t3.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t3.ll

// REMARK: loops: rowcut: loop {{.*}}: not versioned: break to the loop's normal exit
// REMARK-NEXT: loops: rowcut: loop {{.*}}: versioned (version-only mode), vector candidate
// REMARK-NEXT: loops: version-only: 1 loops versioned
// IR-LABEL: define void @rowcut(
// IR: icmp {{[us]}}lt i64 %{{[0-9]+}}, 1073741825
// IR: br i1 %bcv.ok
// NOSIGN: loops: rowcut: loop {{.*}}: not versioned: stride of unknown sign
// NOSIGN-NOT: versioned (version-only mode)
// OFF-NOT: bcv.

module {
  llvm.func @panicSlice(i64, i64) attributes {passthrough = ["noreturn"]}
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // for t := 0; t < reps && *stop == 0; t++ {
  //   for i := 0; i < m; i++ { row := c[i*n : i*n+n]; for j := 0; j < n; j++ { row[j]++ } } }
  llvm.func @rowcut(%c: !llvm.ptr, %lenc: i64, %m: i64, %n: i64, %reps: i64, %stop: !llvm.ptr) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %zt = llvm.icmp "sgt" %reps, %c0 : i64
    llvm.cond_br %zt, ^outer(%c0 : i64), ^done
  ^outer(%t: i64):
    %sv = llvm.load volatile %stop : !llvm.ptr -> i64
    %go = llvm.icmp "eq" %sv, %c0 : i64
    llvm.cond_br %go, ^rows, ^done
  ^rows:
    %zm = llvm.icmp "sgt" %m, %c0 : i64
    llvm.cond_br %zm, ^row(%c0 : i64), ^latch
  ^row(%i: i64):
    %lo = llvm.mul %i, %n : i64
    %hi = llvm.add %lo, %n : i64
    %bad = llvm.icmp "ugt" %hi, %lenc : i64
    llvm.cond_br %bad, ^spanic(%hi, %lenc : i64, i64), ^r1
  ^r1:
    %bad2 = llvm.icmp "ugt" %lo, %hi : i64
    llvm.cond_br %bad2, ^spanic(%lo, %hi : i64, i64), ^r2
  ^r2:
    %rp = llvm.getelementptr %c[%lo] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %rl = llvm.sub %hi, %lo : i64
    %zn = llvm.icmp "sgt" %n, %c0 : i64
    llvm.cond_br %zn, ^inner(%c0 : i64), ^rlatch
  ^inner(%j: i64):
    %ok = llvm.icmp "ult" %j, %rl : i64
    llvm.cond_br %ok, ^b1, ^ipanic(%j, %rl : i64, i64)
  ^b1:
    %ep = llvm.getelementptr %rp[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v = llvm.load %ep : !llvm.ptr -> i64
    %v2 = llvm.add %v, %c1 : i64
    llvm.store %v2, %ep : i64, !llvm.ptr
    %j2 = llvm.add %j, %c1 : i64
    %cj = llvm.icmp "slt" %j2, %n : i64
    llvm.cond_br %cj, ^inner(%j2 : i64), ^rlatch
  ^rlatch:
    %i2 = llvm.add %i, %c1 : i64
    %ci = llvm.icmp "slt" %i2, %m : i64
    llvm.cond_br %ci, ^row(%i2 : i64), ^latch
  ^latch:
    %t2 = llvm.add %t, %c1 : i64
    %ct = llvm.icmp "slt" %t2, %reps : i64
    llvm.cond_br %ct, ^outer(%t2 : i64), ^done
  ^done:
    llvm.return
  ^spanic(%x: i64, %y: i64):
    llvm.call @panicSlice(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  ^ipanic(%a: i64, %b: i64):
    llvm.call @panicIndex(%a, %b) : (i64, i64) -> ()
    llvm.unreachable
  }
}
