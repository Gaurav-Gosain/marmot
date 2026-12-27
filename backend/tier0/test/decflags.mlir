module {
  llvm.func @dec(%n: i64) -> i64 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %zero = llvm.mlir.constant(0 : i64) : i64
    %x = llvm.sub %n, %one : i64
    %again = llvm.icmp "ne" %x, %zero : i64
    llvm.cond_br %again, ^yes, ^no
  ^yes:
    llvm.return %x : i64
  ^no:
    llvm.return %one : i64
  }
  llvm.func @clobber(%n: i64, %p: !llvm.ptr) -> i64 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %zero = llvm.mlir.constant(0 : i64) : i64
    %x = llvm.sub %n, %one : i64
    %again = llvm.icmp "ne" %x, %zero : i64
    %y = llvm.add %n, %one : i64
    llvm.store %y, %p : i64, !llvm.ptr
    llvm.cond_br %again, ^yes, ^no
  ^yes:
    llvm.return %x : i64
  ^no:
    llvm.return %one : i64
  }
}
