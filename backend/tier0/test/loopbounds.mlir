module {
  llvm.func @bounded() -> i64 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %four = llvm.mlir.constant(4 : i64) : i64
    %limit = llvm.mlir.constant(12 : i64) : i64
    %len = llvm.mlir.constant(13 : i64) : i64
    llvm.br ^header(%one : i64)
  ^header(%i: i64):
    %more = llvm.icmp "slt" %i, %four : i64
    llvm.cond_br %more, ^body, ^exit
  ^body:
    %x = llvm.mul %i, %four : i64
    %y = llvm.sub %x, %one : i64
    %bad = llvm.icmp "uge" %y, %limit : i64
    llvm.cond_br %bad, ^fail, ^next
  ^next:
    %z = llvm.add %x, %one : i64
    %last = llvm.icmp "uge" %z, %len : i64
    llvm.cond_br %last, ^exit, ^step
  ^step:
    %inc = llvm.add %i, %one : i64
    llvm.br ^header(%inc : i64)
  ^exit:
    llvm.return %i : i64
  ^fail:
    llvm.return %four : i64
  }
}
