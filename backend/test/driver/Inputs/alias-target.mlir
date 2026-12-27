module attributes {marmot.package = "p"} {
  llvm.mlir.global weak_odr @state(42 : i32) : i32
  llvm.mlir.alias weak_odr @alias {addr_space = 0 : i32} : i32 {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @accessor() -> !llvm.ptr attributes {passthrough = ["alwaysinline"]} {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.mlir.global weak_odr @data(12 : i32) {addr_space = 1 : i32} : i32
  llvm.mlir.alias weak_odr @castAlias {addr_space = 0 : i32} : i32 {
    %p = llvm.mlir.addressof @data : !llvm.ptr<1>
    %q = llvm.addrspacecast %p : !llvm.ptr<1> to !llvm.ptr
    llvm.return %q : !llvm.ptr
  }
  llvm.func weak_odr @target() {
    llvm.return
  }
  llvm.mlir.alias weak_odr @fnAlias {addr_space = 0 : i32} : !llvm.ptr {
    %p = llvm.mlir.addressof @target : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @functionAddress() -> !llvm.ptr attributes {passthrough = ["alwaysinline"]} {
    %p = llvm.mlir.addressof @target : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @different(%x: !llvm.ptr, %y: !llvm.ptr) -> i32 attributes {passthrough = ["noinline"]} {
    %d = llvm.icmp "ne" %x, %y : !llvm.ptr
    %r = llvm.zext %d : i1 to i32
    llvm.return %r : i32
  }
  llvm.func @safe() -> i32 attributes {passthrough = ["alwaysinline"]} {
    %v = llvm.mlir.constant(7 : i32) : i32
    llvm.return %v : i32
  }
}
