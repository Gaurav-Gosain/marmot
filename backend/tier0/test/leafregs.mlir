// MARMOT_TIER0_LEAFREGS=1 (x86-64): r10 holds values, move cycles go through xchg or the
// temporary slot, unused parameters take no register. Register cycles of 2 and 3 on a back
// edge, a cycle of 12 values (some in spill slots), unused parameters, a leaf with 6 values
// live at once (one callee saved register less with r10), fshl and fshr of widths below 64 (24 divides).
module {
  llvm.func @rot(%n: i64, %x0: i64, %y0: i64, %z0: i64, %u0: i64, %v0: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%z, %x0, %y0, %z0, %u0, %v0 : i64, i64, i64, i64, i64, i64)
  ^h(%i: i64, %x: i64, %y: i64, %w: i64, %u: i64, %v: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b, ^e
  ^b:
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %y, %w, %x, %v, %u : i64, i64, i64, i64, i64, i64)
  ^e:
    %ten = llvm.mlir.constant(10 : i64) : i64
    %hun = llvm.mlir.constant(100 : i64) : i64
    %th = llvm.mlir.constant(1000 : i64) : i64
    %tt = llvm.mlir.constant(10000 : i64) : i64
    %a1 = llvm.mul %y, %ten : i64
    %a2 = llvm.mul %w, %hun : i64
    %a3 = llvm.mul %u, %th : i64
    %a4 = llvm.mul %v, %tt : i64
    %s1 = llvm.add %x, %a1 : i64
    %s2 = llvm.add %s1, %a2 : i64
    %s3 = llvm.add %s2, %a3 : i64
    %s4 = llvm.add %s3, %a4 : i64
    llvm.return %s4 : i64 }
  llvm.func @many(%n: i64, %s: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c2 = llvm.mlir.constant(2 : i64) : i64
    %c3 = llvm.mlir.constant(3 : i64) : i64
    %c4 = llvm.mlir.constant(4 : i64) : i64
    %c5 = llvm.mlir.constant(5 : i64) : i64
    %c6 = llvm.mlir.constant(6 : i64) : i64
    %c7 = llvm.mlir.constant(7 : i64) : i64
    %c8 = llvm.mlir.constant(8 : i64) : i64
    %c9 = llvm.mlir.constant(9 : i64) : i64
    %c10 = llvm.mlir.constant(10 : i64) : i64
    %c11 = llvm.mlir.constant(11 : i64) : i64
    %d0 = llvm.add %s, %z : i64
    %d1 = llvm.add %s, %c1 : i64
    %d2 = llvm.mul %s, %c2 : i64
    %d3 = llvm.mul %s, %c3 : i64
    %d4 = llvm.mul %s, %c4 : i64
    %d5 = llvm.mul %s, %c5 : i64
    %d6 = llvm.mul %s, %c6 : i64
    %d7 = llvm.mul %s, %c7 : i64
    %d8 = llvm.mul %s, %c8 : i64
    %d9 = llvm.mul %s, %c9 : i64
    %d10 = llvm.mul %s, %c10 : i64
    %d11 = llvm.mul %s, %c11 : i64
    llvm.br ^h(%z, %d0, %d1, %d2, %d3, %d4, %d5, %d6, %d7, %d8, %d9, %d10, %d11 : i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64)
  ^h(%i: i64, %v0: i64, %v1: i64, %v2: i64, %v3: i64, %v4: i64, %v5: i64, %v6: i64, %v7: i64, %v8: i64, %v9: i64, %v10: i64, %v11: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b, ^e
  ^b:
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %v1, %v2, %v3, %v4, %v5, %v6, %v7, %v8, %v9, %v10, %v11, %v0 : i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64, i64)
  ^e:
    %k = llvm.mlir.constant(13 : i64) : i64
    %r1 = llvm.mul %v0, %k : i64
    %r2 = llvm.add %r1, %v1 : i64
    %r3 = llvm.mul %r2, %k : i64
    %r4 = llvm.add %r3, %v2 : i64
    %r5 = llvm.mul %r4, %k : i64
    %r6 = llvm.add %r5, %v5 : i64
    %r7 = llvm.mul %r6, %k : i64
    %r8 = llvm.add %r7, %v11 : i64
    llvm.return %r8 : i64 }
  llvm.func @unused(%a: i64, %b: i64, %c: i64, %d: i64, %e: i64, %f: i64) -> i64 {
    %seven = llvm.mlir.constant(7 : i64) : i64
    %m = llvm.mul %a, %seven : i64
    %r = llvm.add %m, %d : i64
    llvm.return %r : i64 }
  llvm.func @five(%p: !llvm.ptr, %k: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %acc: i64):
    %ten = llvm.mlir.constant(10 : i64) : i64
    %c = llvm.icmp "slt" %i, %ten : i64
    llvm.cond_br %c, ^b, ^e
  ^b:
    %a = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %a : !llvm.ptr -> i64
    %y = llvm.mul %x, %k : i64
    %acc2 = llvm.add %acc, %y : i64
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %acc2 : i64, i64)
  ^e:
    llvm.return %acc : i64 }
  llvm.func @fshl8(%a: i8, %b: i8, %c: i8) -> (i8 {llvm.zeroext}) {
    %r = llvm.call_intrinsic "llvm.fshl.i8"(%a, %b, %c) : (i8, i8, i8) -> i8
    llvm.return %r : i8 }
  llvm.func @fshr16(%a: i16, %b: i16, %c: i16) -> (i16 {llvm.zeroext}) {
    %r = llvm.call_intrinsic "llvm.fshr.i16"(%a, %b, %c) : (i16, i16, i16) -> i16
    llvm.return %r : i16 }
  llvm.func @fshl32(%a: i32, %b: i32, %c: i32) -> i32 {
    %r = llvm.call_intrinsic "llvm.fshl.i32"(%a, %b, %c) : (i32, i32, i32) -> i32
    llvm.return %r : i32 }
  llvm.func @fshl24(%a: i24, %b: i24, %c: i24) -> i24 {
    %r = llvm.call_intrinsic "llvm.fshl.i24"(%a, %b, %c) : (i24, i24, i24) -> i24
    llvm.return %r : i24 }
}
