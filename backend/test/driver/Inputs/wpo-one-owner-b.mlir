module {
  llvm.func weak_odr @only_call() attributes {passthrough = ["noinline"]} {
    llvm.return
  }
  llvm.func linkonce_odr @shared() -> i32 {
    %v = llvm.mlir.constant(7 : i32) : i32
    llvm.return %v : i32 loc("shared.go":8:2)
  } loc("shared.go":7:6)
  llvm.func @other() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    llvm.call @only_call() : () -> ()
    %p = llvm.mlir.addressof @shared : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
}
