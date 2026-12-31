// The tier0 reader lists the functions with values of 256 bytes or more, and
// only those get the aggregate copies: a copy through memory still works, and
// a value of more than 1 MB that no copy replaces is still an error.
// RUN: printf '%s %t.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -time > %t.err 2>&1
// RUN: grep -q "0 fallbacks" %t.err && %not grep "gave up" %t.err
// RUN: %clang %t.o -o %t.exe && %t.exe; test $? -eq 42
// RUN: sed 's/array<40 x i64>/array<200000 x i64>/g; s/llvm.load %p : \(!llvm.ptr -> !llvm.array\)/llvm.load volatile %p : \1/' %s > %t2.mlir
// RUN: printf '%t2.mlir %t2.o\n' > %t2.jobs
// RUN: %not %backend -tier0 -batch %t2.jobs 2>&1 | grep -q "aggregate value of 1600000 bytes"
module {
  llvm.mlir.global internal @src() {addr_space = 0 : i32, go.init = "(i1;i2;i42;)"} : !llvm.array<40 x i64>
  llvm.mlir.global internal @dst() {addr_space = 0 : i32, go.init = "z"} : !llvm.array<40 x i64>
  llvm.func internal @copy(%q: !llvm.ptr, %p: !llvm.ptr) {
    %v = llvm.load %p : !llvm.ptr -> !llvm.array<40 x i64>
    llvm.store %v, %q : !llvm.array<40 x i64>, !llvm.ptr
    llvm.return
  }
  llvm.func @main() -> i32 {
    %p = llvm.mlir.addressof @src : !llvm.ptr
    %q = llvm.mlir.addressof @dst : !llvm.ptr
    llvm.call @copy(%q, %p) : (!llvm.ptr, !llvm.ptr) -> ()
    %e = llvm.getelementptr %q[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<40 x i64>
    %v = llvm.load %e : !llvm.ptr -> i64
    %r = llvm.trunc %v : i64 to i32
    llvm.return %r : i32
  }
}
