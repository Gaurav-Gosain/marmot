module {
  llvm.func @access(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.load volatile %p : !llvm.ptr -> i64
    llvm.store volatile %v, %q : i64, !llvm.ptr
    %a = llvm.load %p atomic acquire {alignment = 8 : i64} : !llvm.ptr -> i64
    llvm.store %a, %q atomic release {alignment = 8 : i64} : i64, !llvm.ptr
    %b = llvm.load volatile %p atomic seq_cst {alignment = 8 : i64} : !llvm.ptr -> i64
    llvm.store volatile %b, %q atomic seq_cst {alignment = 8 : i64} : i64, !llvm.ptr
    %pair = llvm.load volatile %p : !llvm.ptr -> !llvm.array<2 x i64>
    llvm.store volatile %pair, %q : !llvm.array<2 x i64>, !llvm.ptr
    llvm.return
  }
}
