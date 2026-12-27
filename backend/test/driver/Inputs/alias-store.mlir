module attributes {marmot.package = "p"} {
  llvm.mlir.global external @state() : i32
  llvm.mlir.global external @alias() : i32
  llvm.mlir.global external @data() {addr_space = 1 : i32} : i32
  llvm.mlir.global external @castAlias() : i32
  llvm.func @target()
  llvm.func @fnAlias()
  llvm.func @different(!llvm.ptr, !llvm.ptr) -> i32
  llvm.func @safe() -> i32
  llvm.func @main() -> i32 {
    %v = llvm.call @safe() : () -> i32
    %p = llvm.mlir.addressof @state : !llvm.ptr
    %q = llvm.mlir.addressof @alias : !llvm.ptr
    llvm.store volatile %v, %p : i32, !llvm.ptr
    %n = llvm.load volatile %q : !llvm.ptr -> i32
    %a = llvm.sub %n, %v : i32
    %s = llvm.mlir.addressof @data : !llvm.ptr<1>
    %t = llvm.mlir.addressof @castAlias : !llvm.ptr
    llvm.store volatile %v, %s : i32, !llvm.ptr<1>
    %m = llvm.load volatile %t : !llvm.ptr -> i32
    %b = llvm.sub %m, %v : i32
    %x = llvm.mlir.addressof @target : !llvm.ptr
    %y = llvm.mlir.addressof @fnAlias : !llvm.ptr
    // Compare actual addresses. LLVM can fold a direct comparison
    // of two function declarations even without importing anything.
    %c = llvm.call @different(%x, %y) : (!llvm.ptr, !llvm.ptr) -> i32
    %ab = llvm.or %a, %b : i32
    %r = llvm.or %ab, %c : i32
    llvm.return %r : i32
  }
}
