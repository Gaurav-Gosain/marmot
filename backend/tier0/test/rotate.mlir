// MARMOT_TIER0_ROTATE=1 tests loops at the bottom: a loop with values on the back edge, nested
// loops, an exit with block arguments that is not the block after the latch, a body entered with
// block arguments (not rotated), a loop whose latch is a conditional branch (not rotated) and a
// header whose body is the false edge (a bounds check style test, the exit on the true edge).
module {
  // The false edge passes the same count and the tied index back to h.
  llvm.func @countOdd(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %minus = llvm.mlir.constant(-1 : i64) : i64
    llvm.br ^h(%z, %minus : i64, i64)
  ^h(%count: i64, %i: i64):
    %j = llvm.add %i, %one : i64
    %more = llvm.icmp "slt" %j, %n : i64
    llvm.cond_br %more, ^body, ^exit
  ^body:
    %bit = llvm.and %j, %one : i64
    %odd = llvm.icmp "ne" %bit, %z : i64
    llvm.cond_br %odd, ^inc, ^h(%count, %j : i64, i64)
  ^inc:
    %next = llvm.add %count, %one : i64
    llvm.br ^h(%next, %j : i64, i64)
  ^exit:
    llvm.return %count : i64
  }
  llvm.func @sum(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %acc: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b, ^e
  ^b:
    %three = llvm.mlir.constant(3 : i64) : i64
    %t = llvm.mul %i, %three : i64
    %acc2 = llvm.add %acc, %t : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %acc2 : i64, i64)
  ^e:
    llvm.return %acc : i64 }
  llvm.func @nest(%n: i64, %m: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^oh(%z, %z : i64, i64)
  ^oh(%i: i64, %s: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^ob, ^e
  ^ob:
    llvm.br ^ih(%z, %s : i64, i64)
  ^ih(%j: i64, %t: i64):
    %d = llvm.icmp "slt" %j, %m : i64
    llvm.cond_br %d, ^ib, ^ol
  ^ib:
    %p = llvm.mul %i, %j : i64
    %p1 = llvm.add %p, %one : i64
    %t2 = llvm.add %t, %p1 : i64
    %j2 = llvm.add %j, %one : i64
    llvm.br ^ih(%j2, %t2 : i64, i64)
  ^ol:
    %i2 = llvm.add %i, %one : i64
    llvm.br ^oh(%i2, %t : i64, i64)
  ^e:
    llvm.return %s : i64 }
  llvm.func @far(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %neg = llvm.icmp "slt" %n, %z : i64
    llvm.cond_br %neg, ^m, ^h(%z, %z : i64, i64)
  ^h(%i: i64, %s: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b, ^x(%s : i64)
  ^b:
    %s2 = llvm.add %s, %i : i64
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %s2 : i64, i64)
  ^m:
    %mone = llvm.mlir.constant(-1 : i64) : i64
    llvm.br ^x(%mone : i64)
  ^x(%r: i64):
    llvm.return %r : i64 }
  llvm.func @args(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %s: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    %i2 = llvm.add %i, %one : i64
    llvm.cond_br %c, ^b(%i2 : i64), ^e
  ^b(%k: i64):
    %s2 = llvm.add %s, %k : i64
    llvm.br ^h(%k, %s2 : i64, i64)
  ^e:
    llvm.return %s : i64 }
  llvm.func @dowhile(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^b(%z, %z : i64, i64)
  ^b(%i: i64, %s: i64):
    %s2 = llvm.add %s, %i : i64
    %i2 = llvm.add %i, %one : i64
    %c = llvm.icmp "slt" %i2, %n : i64
    llvm.cond_br %c, ^b(%i2, %s2 : i64, i64), ^e
  ^e:
    llvm.return %s2 : i64 }
  llvm.func @chk(%n: i64, %m: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %s: i64):
    %oob = llvm.icmp "sge" %i, %m : i64
    llvm.cond_br %oob, ^p, ^b
  ^b:
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^l, ^e
  ^l:
    %s2 = llvm.add %s, %i : i64
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %s2 : i64, i64)
  ^e:
    llvm.br ^x(%s : i64)
  ^p:
    %mone = llvm.mlir.constant(-1 : i64) : i64
    llvm.br ^x(%mone : i64)
  ^x(%r: i64):
    llvm.return %r : i64 }
  // EDGESTUB: the shape of quicksort's inner loop. The compare block falls
  // into the increment, and its exit edge (with a value) leaves the loop.
  llvm.func @first(%n: i64, %m: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %three = llvm.mlir.constant(3 : i64) : i64
    %mone = llvm.mlir.constant(-1 : i64) : i64
    llvm.br ^h(%z : i64)
  ^h(%i: i64):
    %in = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %in, ^b, ^x(%mone : i64)
  ^b:
    %t = llvm.mul %i, %three : i64
    %lt = llvm.icmp "slt" %t, %m : i64
    llvm.cond_br %lt, ^l, ^x(%i : i64)
  ^l:
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2 : i64)
  ^x(%r: i64):
    llvm.return %r : i64 }
  // EDGESTUB keeps this edge inline: the edge with moves (to the join) stays
  // in the loop.
  llvm.func @alt(%n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %s: i64):
    %in = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %in, ^b, ^x(%s : i64)
  ^b:
    %bit = llvm.and %i, %one : i64
    %odd = llvm.icmp "ne" %bit, %z : i64
    %sa = llvm.add %s, %i : i64
    llvm.cond_br %odd, ^j(%sa : i64), ^c
  ^c:
    %sb = llvm.sub %s, %i : i64
    llvm.br ^j(%sb : i64)
  ^j(%u: i64):
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %u : i64, i64)
  ^x(%r: i64):
    llvm.return %r : i64 }
}
