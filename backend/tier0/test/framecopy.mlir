module {
  llvm.func @step(%x: !llvm.array<12 x i64>) -> !llvm.array<12 x i64> attributes {no_inline} {
    %a = llvm.extractvalue %x[11] : !llvm.array<12 x i64>
    %b = llvm.insertvalue %a, %x[0] : !llvm.array<12 x i64>
    llvm.return %b : !llvm.array<12 x i64>
  }
  llvm.func @transfer(%p: !llvm.ptr, %q: !llvm.ptr) {
    %n = llvm.mlir.constant(1 : i64) : i64
    %f = llvm.alloca %n x !llvm.array<12 x i64> : (i64) -> !llvm.ptr
    %a = llvm.load %p : !llvm.ptr -> !llvm.array<12 x i64>
    llvm.store %a, %f : !llvm.array<12 x i64>, !llvm.ptr
    %x = llvm.load %f : !llvm.ptr -> !llvm.array<12 x i64>
    %y = llvm.call @step(%x) : (!llvm.array<12 x i64>) -> !llvm.array<12 x i64>
    llvm.store %y, %f : !llvm.array<12 x i64>, !llvm.ptr
    %r = llvm.load %f : !llvm.ptr -> !llvm.array<12 x i64>
    llvm.br ^next
  ^next:
    llvm.store %r, %q : !llvm.array<12 x i64>, !llvm.ptr
    llvm.return
  }
}
