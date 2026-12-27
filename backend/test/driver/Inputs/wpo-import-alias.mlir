module {
  llvm.mlir.global internal @state(42 : i32) : i32
  llvm.mlir.alias weak_odr @alias {addr_space = 0 : i32} : i32 {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @safe() -> i32 {
    %n = llvm.mlir.constant(42 : i32) : i32
    llvm.return %n : i32
  }
}
