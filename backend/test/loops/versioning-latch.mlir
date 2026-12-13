// Rule V, derived latch count (-loops-bcv-latch, on in versioning-only mode):
// the latch of for jj := s; jj < n; jj += c tests an add recurrence with no
// no-wrap flag (Go's int add wraps), so ScalarEvolution gives no exit count.
// The pass derives btc = (n - s + c - 1) /u c - 1 under the guard s < n and
// n <= 2^63 - 1 - c (latch_count in RuleV.lean), and the report carries
// "latch" for verify/check. blocks steps by 64 from 0; steps steps by 3 from
// a run time s (tests/run/opt/loops_latch_step.go runs both forms with n - s
// an exact multiple of c and not).
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-remarks -loops-version-report=%t.json -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s --check-prefix=IR < %t.ll
// RUN: %FileCheck %s --check-prefix=REPORT < %t.json
// Without the derived count both loops keep their checks: this run is the
// mutation of the check.
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-bcv-latch=false -loops-remarks -emit=llvm -o %t2.ll %s 2>&1 | %FileCheck %s --check-prefix=NOLATCH
// RUN: env -u MARMOT_LOOPS_VERSION %backend -O2 -emit=llvm -o %t3.ll %s
// RUN: %FileCheck %s --check-prefix=OFF < %t3.ll

// REMARK: loops: blocks: loop {{.*}}: versioned (version-only mode)
// REMARK: loops: steps: loop {{.*}}: versioned (version-only mode)
// IR-LABEL: define void @blocks(
// IR-DAG: lshr i64 %{{[^,]+}}, 6
// IR-DAG: {{9223372036854775743|9223372036854775744}}
// IR-DAG: br i1 %bcv.ok
// IR-LABEL: define void @steps(
// IR-DAG: udiv i64 %{{[^,]+}}, 3
// IR-DAG: {{9223372036854775804|9223372036854775805}}
// IR-DAG: br i1 %bcv.ok
// REPORT: "func":"blocks"
// REPORT-SAME: "latch":{"start":{{[0-9]+}},"n":{{[0-9]+}},"step":64}
// REPORT: "func":"steps"
// REPORT-SAME: "latch":{"start":{{[0-9]+}},"n":{{[0-9]+}},"step":3}
// NOLATCH: loops: blocks: loop {{.*}}: not versioned: latch exit count not computable
// NOLATCH: loops: steps: loop {{.*}}: not versioned: latch exit count not computable
// OFF-NOT: bcv.

module {
  llvm.func @panicIndex(i64, i64) attributes {passthrough = ["noreturn"]}

  // for jj := 0; jj < n; jj += 64 { p[jj] = 1 } with the check jj < len
  llvm.func @blocks(%p: !llvm.ptr, %len: i64, %n: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c64 = llvm.mlir.constant(64 : i64) : i64
    %one = llvm.mlir.constant(1.0 : f32) : f32
    %z = llvm.icmp "slt" %c0, %n : i64
    llvm.cond_br %z, ^loop(%c0 : i64), ^done
  ^loop(%jj: i64):
    %ok = llvm.icmp "ult" %jj, %len : i64
    llvm.cond_br %ok, ^b1, ^panic(%jj, %len : i64, i64)
  ^b1:
    %q = llvm.getelementptr %p[%jj] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    llvm.store %one, %q : f32, !llvm.ptr
    %jj2 = llvm.add %jj, %c64 : i64
    %c = llvm.icmp "slt" %jj2, %n : i64
    llvm.cond_br %c, ^loop(%jj2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }

  // for i := s; i < n; i += 3 { p[i] += 1 } with the check i < len
  llvm.func @steps(%p: !llvm.ptr, %len: i64, %s: i64, %n: i64) {
    %c3 = llvm.mlir.constant(3 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %z = llvm.icmp "slt" %s, %n : i64
    llvm.cond_br %z, ^loop(%s : i64), ^done
  ^loop(%i: i64):
    %ok = llvm.icmp "ult" %i, %len : i64
    llvm.cond_br %ok, ^b1, ^panic(%i, %len : i64, i64)
  ^b1:
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v = llvm.load %q : !llvm.ptr -> i64
    %v2 = llvm.add %v, %one : i64
    llvm.store %v2, %q : i64, !llvm.ptr
    %i2 = llvm.add %i, %c3 : i64
    %c = llvm.icmp "slt" %i2, %n : i64
    llvm.cond_br %c, ^loop(%i2 : i64), ^done
  ^done:
    llvm.return
  ^panic(%x: i64, %y: i64):
    llvm.call @panicIndex(%x, %y) : (i64, i64) -> ()
    llvm.unreachable
  }
}
