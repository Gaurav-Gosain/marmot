module {
  llvm.func @row(%p: !llvm.ptr, %i: i64) -> i64 {
    %a = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<3 x i64>
    %s = llvm.load %a : !llvm.ptr -> !llvm.array<3 x i64>
    %x = llvm.extractvalue %s[0] : !llvm.array<3 x i64>
    %y = llvm.extractvalue %s[1] : !llvm.array<3 x i64>
    %z = llvm.extractvalue %s[2] : !llvm.array<3 x i64>
    %b = llvm.add %x, %y : i64
    %c = llvm.add %b, %z : i64
    llvm.return %c : i64
  }
  llvm.func @neighbors(%p: !llvm.ptr, %i: i64) -> i64 {
    %k = llvm.mlir.constant(1 : i64) : i64
    %j = llvm.sub %i, %k : i64
    // A bounds check decided before address selection leaves a dead compare.
    %dead = llvm.icmp "uge" %j, %k : i64
    %l = llvm.add %i, %k : i64
    %a = llvm.getelementptr %p[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %b = llvm.getelementptr %p[%l] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load volatile %a : !llvm.ptr -> i64
    llvm.store %x, %b : i64, !llvm.ptr
    llvm.return %x : i64
  }
  llvm.func @large(%p: !llvm.ptr, %i: i64) -> i64 {
    %k = llvm.mlir.constant(268435456 : i64) : i64
    %j = llvm.add %i, %k : i64
    %a = llvm.getelementptr %p[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %a : !llvm.ptr -> i64
    llvm.return %x : i64
  }
  llvm.func @narrow(%p: !llvm.ptr, %i: i32) -> i64 {
    %k = llvm.mlir.constant(1 : i32) : i32
    %j = llvm.sub %i, %k : i32
    %a = llvm.getelementptr %p[%j] : (!llvm.ptr, i32) -> !llvm.ptr, i64
    %x = llvm.load %a : !llvm.ptr -> i64
    llvm.return %x : i64
  }
  llvm.func @times(%i: i64) -> i64 {
    %k = llvm.mlir.constant(-17 : i64) : i64
    %v = llvm.mul %i, %k : i64
    llvm.return %v : i64
  }
  llvm.func @widefactor(%i: i64) -> i64 {
    %k = llvm.mlir.constant(2147483648 : i64) : i64
    %v = llvm.mul %i, %k : i64
    llvm.return %v : i64
  }
  // Keep the increment when the next iteration or another operation uses it.
  llvm.func @shared(%p: !llvm.ptr, %i: i64) -> i64 {
    %k = llvm.mlir.constant(1 : i64) : i64
    %j = llvm.sub %i, %k : i64
    %a = llvm.getelementptr %p[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %a : !llvm.ptr -> i64
    %v = llvm.add %x, %j : i64
    llvm.return %v : i64
  }
}
