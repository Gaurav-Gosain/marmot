module attributes {marmot.package = "p"} {
  llvm.mlir.global internal @state(2 : i32) : i32
  llvm.func weak_odr @readState() -> i32 attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    %v = llvm.load volatile %p : !llvm.ptr -> i32
    llvm.return %v : i32
  }
  llvm.func @safe() -> i32 {
    %n = llvm.mlir.constant(0 : i32) : i32
    llvm.return %n : i32
  }
}
