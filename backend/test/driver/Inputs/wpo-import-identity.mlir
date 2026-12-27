module {
  llvm.mlir.global private constant @token(42 : i32) : i32
  llvm.func linkonce_odr @helper() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @token : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @address() -> !llvm.ptr {
    %p = llvm.mlir.addressof @helper : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @keep() -> !llvm.ptr {
    %p = llvm.mlir.addressof @address : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @same(%p: !llvm.ptr) -> i32 attributes {passthrough = ["noinline"]} {
    %q = llvm.mlir.addressof @token : !llvm.ptr
    %d = llvm.icmp "ne" %p, %q : !llvm.ptr
    %r = llvm.zext %d : i1 to i32
    llvm.return %r : i32
  }
}
