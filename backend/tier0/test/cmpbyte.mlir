module {
  llvm.func @match(%p: !llvm.ptr, %i: i64, %x: i8) -> i64 {
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %y = llvm.load %q : !llvm.ptr -> i8
    %z = llvm.icmp "eq" %y, %x : i8
    llvm.cond_br %z, ^yes, ^no
  ^yes:
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.return %one : i64
  ^no:
    %zero = llvm.mlir.constant(0 : i64) : i64
    llvm.return %zero : i64
  }
  llvm.func @changed(%p: !llvm.ptr) -> i64 {
    %k = llvm.mlir.constant(-1 : i8) : i8
    %y = llvm.load %p : !llvm.ptr -> i8
    %z = llvm.icmp "ne" %k, %y : i8
    llvm.store %k, %p : i8, !llvm.ptr
    llvm.cond_br %z, ^yes, ^no
  ^yes:
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.return %one : i64
  ^no:
    %zero = llvm.mlir.constant(0 : i64) : i64
    llvm.return %zero : i64
  }
}
