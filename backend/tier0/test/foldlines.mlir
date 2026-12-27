module {
  llvm.func @mul(%p: !llvm.ptr, %x: i64) -> i64 {
    %v = llvm.load %p : !llvm.ptr -> i64 loc("fold.go":11:2)
    %m = llvm.mul %x, %v : i64 loc("fold.go":12:2)
    llvm.return %m : i64 loc("fold.go":13:2)
  }
  llvm.func @eq(%p: !llvm.ptr) -> i64 {
    %zero = llvm.mlir.constant(0 : i8) : i8
    %v = llvm.load %p : !llvm.ptr -> i8 loc("fold.go":21:2)
    %c = llvm.icmp "eq" %v, %zero : i8 loc("fold.go":22:2)
    llvm.cond_br %c, ^yes, ^no loc("fold.go":23:2)
  ^yes:
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.return %one : i64
  ^no:
    %two = llvm.mlir.constant(2 : i64) : i64
    llvm.return %two : i64
  }
  llvm.func @inc(%p: !llvm.ptr) {
    %one = llvm.mlir.constant(1 : i64) : i64
    %v = llvm.load %p : !llvm.ptr -> i64 loc("fold.go":31:2)
    %m = llvm.add %v, %one : i64 loc("fold.go":32:2)
    llvm.store %m, %p : i64, !llvm.ptr loc("fold.go":33:2)
    llvm.return loc("fold.go":34:2)
  }
}
