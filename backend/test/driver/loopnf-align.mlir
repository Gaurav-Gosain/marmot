// MARMOT_LOOPNF_ALIGN=N (LoopNFAlign.cpp): a loop's first block in layout
// whose layout predecessor cannot fall through is aligned to N; a loop
// entered by fall-through keeps the target's loop alignment (x86: 16), and so
// does every loop with the switch off.
// RUN: env MARMOT_LOOPNF_ALIGN=64 %backend -O2 -target linux/amd64 -emit=asm -o - %s | %FileCheck %s --check-prefix=ON
// RUN: %backend -O2 -target linux/amd64 -emit=asm -o - %s | %FileCheck %s --check-prefix=OFF
// RUN: env MARMOT_LOOPNF_ALIGN=0 %backend -O2 -target linux/amd64 -emit=asm -o - %s | %FileCheck %s --check-prefix=OFF
// RUN: env MARMOT_LOOPNF_ALIGN=48 %backend -O2 -target linux/amd64 -emit=asm -o - %s 2>&1 | %FileCheck %s --check-prefixes=BAD,OFF
// BAD: MARMOT_LOOPNF_ALIGN=48 is not a power of 2 above 16
// main.nf: two loops behind one branch, their headers hold the exit test and
// a call that cannot be duplicated. The entry falls into one loop (it keeps
// 16). The other loop is rotated: its body comes first, after a jmp, and the
// entry jumps to its header.
// ON-LABEL: main.nf:
// ON: .p2align 4
// ON: jmp
// ON-NEXT: .p2align 6
// ON-LABEL: main.ft:
// ON-NOT: .p2align 6
// ON: .p2align 4
// ON-NOT: .p2align 6
// ON: retq
// OFF-NOT: .p2align 6
module {
  llvm.func @use(i64)
  llvm.func @tick() -> i64 attributes {passthrough = ["noduplicate"]}
  llvm.func @"main.nf"(%n: i64, %k: i1) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.cond_br %k, ^h1(%z, %z : i64, i64), ^h2(%z, %z : i64, i64)
  ^h1(%i: i64, %s: i64):
    %t = llvm.call @tick() : () -> i64
    %s1 = llvm.add %s, %t : i64
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b1, ^e1
  ^b1:
    llvm.call @use(%s1) : (i64) -> ()
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h1(%i2, %s1 : i64, i64)
  ^e1:
    llvm.return %s1 : i64
  ^h2(%j: i64, %u: i64):
    %t2 = llvm.call @tick() : () -> i64
    %u1 = llvm.xor %u, %t2 : i64
    %c2 = llvm.icmp "slt" %j, %n : i64
    llvm.cond_br %c2, ^b2, ^e2
  ^b2:
    llvm.call @use(%u1) : (i64) -> ()
    %j2 = llvm.add %j, %one : i64
    llvm.br ^h2(%j2, %u1 : i64, i64)
  ^e2:
    llvm.return %u1 : i64
  }
  llvm.func @"main.ft"(%p: !llvm.ptr, %n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %c0 = llvm.icmp "sgt" %n, %z : i64
    llvm.cond_br %c0, ^b(%z, %z : i64, i64), ^e(%z : i64)
  ^b(%i: i64, %s: i64):
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v = llvm.load %q : !llvm.ptr -> i64
    %s2 = llvm.add %s, %v : i64
    %i2 = llvm.add %i, %one : i64
    %c = llvm.icmp "slt" %i2, %n : i64
    llvm.cond_br %c, ^b(%i2, %s2 : i64, i64), ^e(%s2 : i64)
  ^e(%r: i64):
    llvm.return %r : i64
  }
}
