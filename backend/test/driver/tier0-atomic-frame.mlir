// tier0 atomics on stack slots: every atomic operation on allocas that sit
// at nonzero frame offsets, read back with plain and atomic loads. The x86-64
// atomic store (xchg) took [base + 0] of a folded frame address, rsp + offset,
// and wrote [rsp] instead of the slot. The exit status is 42 when every value
// is right. LLVM -O0 gives the same answer.
// RUN: mkdir -p %t.d && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -time 2>&1 | %FileCheck %s
// RUN: %clang %t.a.o -o %t.exe && %t.exe; test $? -eq 42
// RUN: %backend -O0 -o %t.l.o %s && %clang %t.l.o -o %t.l.exe && %t.l.exe; test $? -eq 42
// CHECK: tier0: {{[1-9]}} functions, 0 fallbacks
module {
  llvm.func @main() -> i32 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %a = llvm.alloca %one x i64 {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %b = llvm.alloca %one x i32 {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %c = llvm.alloca %one x i32 {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %z64 = llvm.mlir.constant(0 : i64) : i64
    %z32 = llvm.mlir.constant(0 : i32) : i32
    llvm.store %z64, %a {alignment = 8 : i64} : i64, !llvm.ptr
    llvm.store %z32, %b {alignment = 4 : i64} : i32, !llvm.ptr
    llvm.store %z32, %c {alignment = 4 : i64} : i32, !llvm.ptr
    %s7 = llvm.mlir.constant(7 : i64) : i64
    %s5 = llvm.mlir.constant(5 : i32) : i32
    %s9 = llvm.mlir.constant(9 : i32) : i32
    llvm.store %s7, %a atomic seq_cst {alignment = 8 : i64} : i64, !llvm.ptr
    llvm.store %s5, %b atomic seq_cst {alignment = 4 : i64} : i32, !llvm.ptr
    llvm.store %s9, %c atomic seq_cst {alignment = 4 : i64} : i32, !llvm.ptr
    %la = llvm.load %a {alignment = 8 : i64} : !llvm.ptr -> i64
    %lb = llvm.load %b {alignment = 4 : i64} : !llvm.ptr -> i32
    %lc = llvm.load %c {alignment = 4 : i64} : !llvm.ptr -> i32
    %three = llvm.mlir.constant(3 : i32) : i32
    %ob = llvm.atomicrmw add %b, %three seq_cst : !llvm.ptr, i32
    %oc = llvm.atomicrmw xchg %c, %three seq_cst : !llvm.ptr, i32
    %s8 = llvm.mlir.constant(8 : i64) : i64
    %oa = llvm.atomicrmw _or %a, %s8 seq_cst : !llvm.ptr, i64
    %e8 = llvm.mlir.constant(8 : i32) : i32
    %v20 = llvm.mlir.constant(20 : i32) : i32
    %cx = llvm.cmpxchg %b, %e8, %v20 seq_cst seq_cst : !llvm.ptr, i32
    %cxok = llvm.extractvalue %cx[1] : !llvm.struct<(i32, i1)>
    %la2 = llvm.load %a atomic seq_cst {alignment = 8 : i64} : !llvm.ptr -> i64
    %lb2 = llvm.load %b atomic seq_cst {alignment = 4 : i64} : !llvm.ptr -> i32
    %lc2 = llvm.load %c {alignment = 4 : i64} : !llvm.ptr -> i32
    %k15 = llvm.mlir.constant(15 : i64) : i64
    %q1 = llvm.icmp "eq" %la, %s7 : i64
    %q2 = llvm.icmp "eq" %lb, %s5 : i32
    %q3 = llvm.icmp "eq" %lc, %s9 : i32
    %q4 = llvm.icmp "eq" %ob, %s5 : i32
    %q5 = llvm.icmp "eq" %oc, %s9 : i32
    %q6 = llvm.icmp "eq" %oa, %s7 : i64
    %q7 = llvm.icmp "eq" %la2, %k15 : i64
    %q8 = llvm.icmp "eq" %lb2, %v20 : i32
    %q9 = llvm.icmp "eq" %lc2, %three : i32
    %r1 = llvm.and %q1, %q2 : i1
    %r2 = llvm.and %r1, %q3 : i1
    %r3 = llvm.and %r2, %q4 : i1
    %r4 = llvm.and %r3, %q5 : i1
    %r5 = llvm.and %r4, %q6 : i1
    %r6 = llvm.and %r5, %q7 : i1
    %r7 = llvm.and %r6, %q8 : i1
    %r8 = llvm.and %r7, %q9 : i1
    %r9 = llvm.and %r8, %cxok : i1
    %ok = llvm.mlir.constant(42 : i32) : i32
    %bad = llvm.mlir.constant(1 : i32) : i32
    %res = llvm.select %r9, %ok, %bad : i1, i32
    llvm.return %res : i32
  }
}
