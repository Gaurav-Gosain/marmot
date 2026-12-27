module {
  llvm.func @inc(%p: !llvm.ptr, %i: i64) {
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %q : !llvm.ptr -> i64 loc("update.go":11:3)
    %one = llvm.mlir.constant(1 : i64) : i64
    %y = llvm.add %x, %one : i64 loc("update.go":11:5)
    llvm.br ^next
  ^next:
    llvm.store %y, %q : i64, !llvm.ptr loc("update.go":11:8)
    llvm.return
  }
  llvm.func @plus(%p: !llvm.ptr, %d: i32) {
    %x = llvm.load %p : !llvm.ptr -> i32 loc("update.go":21:2)
    %y = llvm.add %d, %x : i32 loc("update.go":21:3)
    llvm.store %y, %p : i32, !llvm.ptr loc("update.go":21:4)
    llvm.return
  }
  llvm.func @different(%p: !llvm.ptr, %q: !llvm.ptr, %d: i64) {
    %x = llvm.load %p : !llvm.ptr -> i64 loc("update.go":31:2)
    %y = llvm.add %d, %x : i64 loc("update.go":31:3)
    llvm.store %y, %q : i64, !llvm.ptr loc("update.go":31:4)
    %u = llvm.load %p : !llvm.ptr -> i64 loc("update.go":31:5)
    %v = llvm.add %d, %u : i64 loc("update.go":31:6)
    llvm.store volatile %v, %p : i64, !llvm.ptr loc("update.go":31:7)
    llvm.return
  }
  llvm.func @unknown(%p: !llvm.ptr, %d: i64) {
    %x = llvm.load %p : !llvm.ptr -> i64 loc(unknown)
    %y = llvm.add %d, %x : i64 loc(unknown)
    llvm.store %y, %p : i64, !llvm.ptr loc(unknown)
    llvm.return
  }
  llvm.func @otherfile(%p: !llvm.ptr, %d: i64) {
    %x = llvm.load %p : !llvm.ptr -> i64 loc("a.go":1:2)
    %y = llvm.add %d, %x : i64 loc("a.go":1:3)
    llvm.store %y, %p : i64, !llvm.ptr loc("b.go":1:4)
    llvm.return
  }
  llvm.func @otheradd(%p: !llvm.ptr, %d: i64) {
    %x = llvm.load %p : !llvm.ptr -> i64 loc("a.go":1:2)
    %y = llvm.add %d, %x : i64 loc("a.go":2:3)
    llvm.store %y, %p : i64, !llvm.ptr loc("a.go":1:4)
    llvm.return
  }
}
