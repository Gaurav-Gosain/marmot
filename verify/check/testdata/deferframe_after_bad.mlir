module {
  llvm.func @"t.deferred"(%a0: !llvm.ptr, %a1: i64, %a2: i64) {
    go.defer_frame ^bb1, ^bb2
  ^bb1:
    %v1 = go.index %a0[%a1] len %a2, i16 : i64
    llvm.return
  ^bb2:
    %v2 = go.index %a0[%a1] len %a2, i16 nocheck : i64
    llvm.return
  }
}
