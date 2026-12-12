// tier0 range rules (backend/tier0/MirBuild.cpp, decideByDominators): a count passed back
// through a merge as n or n + 1. In collect, n + 1 is computed where the loop test n < len
// holds, so n stays nonnegative (RangeLoop.lean add_guarded) and the bounds check n <u len
// goes: no call to panicBounds is left. In wrapcount, n + 1 is computed before the test and
// may wrap, so the check stays. tests/run/opt/rangeloop_merge checks the behavior; this test
// checks that the check in collect stays dropped, which costs only speed when it regresses.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.o\n' > %t.jobs
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -dr --no-show-raw-insn --disassemble-symbols=collect %t.o | %FileCheck %s --check-prefix=COLLECT
// RUN: %llvm-objdump -dr --no-show-raw-insn --disassemble-symbols=wrapcount %t.o | %FileCheck %s --check-prefix=WRAP
// STATS: tier0: 2 functions, 0 fallbacks
// COLLECT-LABEL: <collect>:
// COLLECT-NOT: panicBounds
// WRAP-LABEL: <wrapcount>:
// WRAP: panicBounds
module {
  llvm.func @panicBounds(i64)
  llvm.func @collect(%pc: !llvm.ptr, %len: i64, %k: i64) -> i64 {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^head(%c0 : i64)
  ^head(%n: i64):
    %t = llvm.icmp "slt" %n, %len : i64
    llvm.cond_br %t, ^body, ^exit
  ^body:
    %ok = llvm.icmp "ult" %n, %len : i64
    llvm.cond_br %ok, ^store, ^fail
  ^store:
    %p = llvm.getelementptr %pc[%n] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %n, %p : i64, !llvm.ptr
    %s = llvm.icmp "eq" %n, %k : i64
    llvm.cond_br %s, ^merge(%n : i64), ^inc
  ^inc:
    %n1 = llvm.add %n, %c1 : i64
    llvm.br ^merge(%n1 : i64)
  ^merge(%m: i64):
    llvm.br ^head(%m : i64)
  ^fail:
    llvm.call @panicBounds(%n) : (i64) -> ()
    llvm.unreachable
  ^exit:
    llvm.return %n : i64
  }
  llvm.func @wrapcount(%pc: !llvm.ptr, %len: i64, %k: i64) -> i64 {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^head(%c0 : i64)
  ^head(%n: i64):
    %n1 = llvm.add %n, %c1 : i64
    %t = llvm.icmp "slt" %n, %len : i64
    llvm.cond_br %t, ^body, ^exit
  ^body:
    %ok = llvm.icmp "ult" %n, %len : i64
    llvm.cond_br %ok, ^store, ^fail
  ^store:
    %p = llvm.getelementptr %pc[%n] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %n, %p : i64, !llvm.ptr
    %s = llvm.icmp "eq" %n, %k : i64
    llvm.cond_br %s, ^merge(%n : i64), ^merge(%n1 : i64)
  ^merge(%m: i64):
    llvm.br ^head(%m : i64)
  ^fail:
    llvm.call @panicBounds(%n) : (i64) -> ()
    llvm.unreachable
  ^exit:
    llvm.return %n : i64
  }
}
