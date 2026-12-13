module {
  // N3: a cursor that starts at %s and advances by GEPs, and a GEP of %t.
  llvm.func @t.cursor(%s: !llvm.ptr, %t: !llvm.ptr, %n: i64) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^head(%s, %c0 : !llvm.ptr, i64)
  ^head(%p: !llvm.ptr, %i: i64):
    %more = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %q = llvm.getelementptr %t[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    go.nil_check %q
    %v = llvm.load %q : !llvm.ptr -> i8
    go.nil_check %p
    llvm.store %v, %p : i8, !llvm.ptr
    %p1 = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i8
    go.nil_check %p1
    llvm.store %v, %p1 : i8, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    %p2 = llvm.getelementptr %p[2] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.br ^head(%p2, %i1 : !llvm.ptr, i64)
  ^done:
    llvm.return
  }
  // A merge of two different pointers has no root: the check stays on %p.
  llvm.func @t.mixed(%a: !llvm.ptr, %b: !llvm.ptr, %c: i1) {
    llvm.cond_br %c, ^x, ^y
  ^x:
    llvm.br ^m(%a : !llvm.ptr)
  ^y:
    llvm.br ^m(%b : !llvm.ptr)
  ^m(%p: !llvm.ptr):
    go.nil_check %p
    llvm.return
  }
}
