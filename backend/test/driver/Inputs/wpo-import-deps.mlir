module {
  llvm.mlir.global internal @state(0 : i32) : i32
  llvm.func linkonce_odr @readState() -> i32 attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    %v = llvm.load volatile %p : !llvm.ptr -> i32
    llvm.return %v : i32
  }
  llvm.func private @privateRead() -> i32 attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    %v = llvm.load volatile %p : !llvm.ptr -> i32
    llvm.return %v : i32
  }
  llvm.func linkonce_odr @callPrivate() -> i32 attributes {passthrough = ["noinline"]} {
    %v = llvm.call @privateRead() : () -> i32
    llvm.return %v : i32
  }
  llvm.func @address() -> !llvm.ptr {
    %p = llvm.mlir.addressof @readState : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @otherAddress() -> !llvm.ptr {
    %p = llvm.mlir.addressof @callPrivate : !llvm.ptr
    llvm.return %p : !llvm.ptr
  }
  llvm.func @home(%n: i32) -> i32 attributes {passthrough = ["noinline"]} {
    %p = llvm.mlir.addressof @state : !llvm.ptr
    llvm.store %n, %p : i32, !llvm.ptr
    %a = llvm.call @readState() : () -> i32
    %b = llvm.call @callPrivate() : () -> i32
    %r = llvm.sub %a, %b : i32
    llvm.return %r : i32
  }
  llvm.func @safe() -> i32 {
    %n = llvm.mlir.constant(42 : i32) : i32
    llvm.return %n : i32
  }
}
