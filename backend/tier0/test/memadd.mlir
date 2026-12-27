module {
  llvm.func @inc(%p: !llvm.ptr, %i: i64) {
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %q : !llvm.ptr -> i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %y = llvm.add %x, %one : i64
    llvm.br ^next
  ^next:
    llvm.store %y, %q : i64, !llvm.ptr
    llvm.return
  }
  llvm.func @plus(%p: !llvm.ptr, %d: i32) {
    %x = llvm.load %p : !llvm.ptr -> i32
    %y = llvm.add %d, %x : i32
    llvm.store %y, %p : i32, !llvm.ptr
    llvm.return
  }
  llvm.func @different(%p: !llvm.ptr, %q: !llvm.ptr, %d: i64) {
    %x = llvm.load %p : !llvm.ptr -> i64
    %y = llvm.add %d, %x : i64
    llvm.store %y, %q : i64, !llvm.ptr
    %u = llvm.load %p : !llvm.ptr -> i64
    %v = llvm.add %d, %u : i64
    llvm.store volatile %v, %p : i64, !llvm.ptr
    llvm.return
  }
}
