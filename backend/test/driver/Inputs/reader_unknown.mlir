module {
  llvm.func @f(%a: i64) -> i64 {
    %0 = llvm.freeze %a : i64
    llvm.return %0 : i64
  }
}
