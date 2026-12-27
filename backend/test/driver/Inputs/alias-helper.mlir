module attributes {marmot.package = "p"} {
  llvm.mlir.global weak_odr @state(42 : i32) : i32
  llvm.mlir.global weak_odr @other(43 : i32) : i32
  llvm.mlir.global weak_odr @third(44 : i32) : i32
  llvm.mlir.alias weak_odr @alias {addr_space = 0 : i32} : i32 {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func weak_odr @helper() -> i32 attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @alias : !llvm.ptr
    %q = llvm.mlir.addressof @state : !llvm.ptr
    %d = llvm.icmp "ne" %p, %q : !llvm.ptr
    %r = llvm.zext %d : i1 to i32
    llvm.return %r : i32
  }
  llvm.func @throughHelper() -> i32 {
    %r = llvm.call @helper() : () -> i32
    llvm.return %r : i32
  }
  llvm.func @safe() -> i32 {
    %r = llvm.mlir.constant(0 : i32) : i32
    llvm.return %r : i32
  }
}
