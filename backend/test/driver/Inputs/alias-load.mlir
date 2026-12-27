module {
  llvm.mlir.global weak_odr constant @state(42 : i32) : i32
  llvm.mlir.alias linkonce_odr @alias {addr_space = 0 : i32} : i32 {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @keep() -> !llvm.ptr {
    %p = llvm.mlir.addressof @accessor : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @accessor() -> i32 attributes {passthrough = ["alwaysinline"]} {
    %p = llvm.mlir.addressof @alias : !llvm.ptr
    %r = llvm.load %p : !llvm.ptr -> i32
    llvm.return %r : i32
  }
}
