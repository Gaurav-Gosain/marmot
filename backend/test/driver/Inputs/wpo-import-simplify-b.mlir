module {
  llvm.func @abort()
  // Eight byte loads with eight checks: over the import limit as emitted.
  llvm.func @pkg.word(%p: !llvm.ptr, %len: i64) -> i64 {
    %last = llvm.mlir.constant(7 : i64) : i64
    %hint = llvm.icmp "ult" %last, %len : i64
    llvm.cond_br %hint, ^start, ^bad
  ^start:
    %i0 = llvm.mlir.constant(0 : i64) : i64
    %c0 = llvm.icmp "ult" %i0, %len : i64
    llvm.cond_br %c0, ^ok0, ^bad
  ^ok0:
    %p0 = llvm.getelementptr %p[%i0] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b0 = llvm.load %p0 : !llvm.ptr -> i8
    %z0 = llvm.zext %b0 : i8 to i64
    %s0 = llvm.mlir.constant(0 : i64) : i64
    %v0 = llvm.shl %z0, %s0 : i64
    %i1 = llvm.mlir.constant(1 : i64) : i64
    %c1 = llvm.icmp "ult" %i1, %len : i64
    llvm.cond_br %c1, ^ok1, ^bad
  ^ok1:
    %p1 = llvm.getelementptr %p[%i1] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b1 = llvm.load %p1 : !llvm.ptr -> i8
    %z1 = llvm.zext %b1 : i8 to i64
    %s1 = llvm.mlir.constant(8 : i64) : i64
    %v1 = llvm.shl %z1, %s1 : i64
    %o1 = llvm.or %v0, %v1 : i64
    %i2 = llvm.mlir.constant(2 : i64) : i64
    %c2 = llvm.icmp "ult" %i2, %len : i64
    llvm.cond_br %c2, ^ok2, ^bad
  ^ok2:
    %p2 = llvm.getelementptr %p[%i2] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b2 = llvm.load %p2 : !llvm.ptr -> i8
    %z2 = llvm.zext %b2 : i8 to i64
    %s2 = llvm.mlir.constant(16 : i64) : i64
    %v2 = llvm.shl %z2, %s2 : i64
    %o2 = llvm.or %o1, %v2 : i64
    %i3 = llvm.mlir.constant(3 : i64) : i64
    %c3 = llvm.icmp "ult" %i3, %len : i64
    llvm.cond_br %c3, ^ok3, ^bad
  ^ok3:
    %p3 = llvm.getelementptr %p[%i3] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b3 = llvm.load %p3 : !llvm.ptr -> i8
    %z3 = llvm.zext %b3 : i8 to i64
    %s3 = llvm.mlir.constant(24 : i64) : i64
    %v3 = llvm.shl %z3, %s3 : i64
    %o3 = llvm.or %o2, %v3 : i64
    %i4 = llvm.mlir.constant(4 : i64) : i64
    %c4 = llvm.icmp "ult" %i4, %len : i64
    llvm.cond_br %c4, ^ok4, ^bad
  ^ok4:
    %p4 = llvm.getelementptr %p[%i4] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b4 = llvm.load %p4 : !llvm.ptr -> i8
    %z4 = llvm.zext %b4 : i8 to i64
    %s4 = llvm.mlir.constant(32 : i64) : i64
    %v4 = llvm.shl %z4, %s4 : i64
    %o4 = llvm.or %o3, %v4 : i64
    %i5 = llvm.mlir.constant(5 : i64) : i64
    %c5 = llvm.icmp "ult" %i5, %len : i64
    llvm.cond_br %c5, ^ok5, ^bad
  ^ok5:
    %p5 = llvm.getelementptr %p[%i5] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b5 = llvm.load %p5 : !llvm.ptr -> i8
    %z5 = llvm.zext %b5 : i8 to i64
    %s5 = llvm.mlir.constant(40 : i64) : i64
    %v5 = llvm.shl %z5, %s5 : i64
    %o5 = llvm.or %o4, %v5 : i64
    %i6 = llvm.mlir.constant(6 : i64) : i64
    %c6 = llvm.icmp "ult" %i6, %len : i64
    llvm.cond_br %c6, ^ok6, ^bad
  ^ok6:
    %p6 = llvm.getelementptr %p[%i6] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b6 = llvm.load %p6 : !llvm.ptr -> i8
    %z6 = llvm.zext %b6 : i8 to i64
    %s6 = llvm.mlir.constant(48 : i64) : i64
    %v6 = llvm.shl %z6, %s6 : i64
    %o6 = llvm.or %o5, %v6 : i64
    %i7 = llvm.mlir.constant(7 : i64) : i64
    %c7 = llvm.icmp "ult" %i7, %len : i64
    llvm.cond_br %c7, ^ok7, ^bad
  ^ok7:
    %p7 = llvm.getelementptr %p[%i7] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %b7 = llvm.load %p7 : !llvm.ptr -> i8
    %z7 = llvm.zext %b7 : i8 to i64
    %s7 = llvm.mlir.constant(56 : i64) : i64
    %v7 = llvm.shl %z7, %s7 : i64
    %o7 = llvm.or %o6, %v7 : i64
    llvm.return %o7 : i64
  ^bad:
    llvm.call @abort() : () -> ()
    llvm.unreachable
  }
}
