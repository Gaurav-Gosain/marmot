// b.o of ctors.mlir: priorities 150 and 65535.
module {
  llvm.func @putchar(i32) -> i32
  llvm.mlir.global_ctors ctors = [@b_mid, @b_def], priorities = [150 : i32, 65535 : i32], data = [#llvm.zero, #llvm.zero]
  llvm.func @b_mid() {
    %c = llvm.mlir.constant(98 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
  llvm.func @b_def() {
    %c = llvm.mlir.constant(102 : i32) : i32
    %r = llvm.call @putchar(%c) : (i32) -> i32
    llvm.return
  }
}
