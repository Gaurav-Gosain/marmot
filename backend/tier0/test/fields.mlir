module {
  llvm.func @fields(%x: i64, %y: i64) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x !llvm.array<3 x i64> : (i64) -> !llvm.ptr
    %z = llvm.mlir.zero : !llvm.array<3 x i64>
    llvm.store %z, %p : !llvm.array<3 x i64>, !llvm.ptr
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i64
    %r = llvm.getelementptr %p[2] : (!llvm.ptr) -> !llvm.ptr, i64
    llvm.store %x, %p : i64, !llvm.ptr
    llvm.store %y, %q : i64, !llvm.ptr
    llvm.store %x, %r : i64, !llvm.ptr
    %a = llvm.load %p : !llvm.ptr -> i64
    %b = llvm.load %q : !llvm.ptr -> i64
    %v = llvm.sub %a, %b : i64
    llvm.return %v : i64
  }
  llvm.func @partial(%x: i64) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x !llvm.array<3 x i64> : (i64) -> !llvm.ptr
    %z = llvm.mlir.zero : !llvm.array<3 x i64>
    llvm.store %z, %p : !llvm.array<3 x i64>, !llvm.ptr
    llvm.store %x, %p : i64, !llvm.ptr
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i64
    %v = llvm.load %q : !llvm.ptr -> i64
    llvm.return %v : i64
  }
  llvm.func @change(!llvm.ptr)
  llvm.func @escaped(%x: i64) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x i64 : (i64) -> !llvm.ptr
    llvm.store %x, %p : i64, !llvm.ptr
    llvm.call @change(%p) : (!llvm.ptr) -> ()
    %v = llvm.load %p : !llvm.ptr -> i64
    llvm.return %v : i64
  }
  llvm.func @repeat(%p: !llvm.ptr) -> i64 {
    %a = llvm.load %p : !llvm.ptr -> i64
    %b = llvm.load %p : !llvm.ptr -> i64
    %v = llvm.add %a, %b : i64
    llvm.return %v : i64
  }
  llvm.func @alias(%p: !llvm.ptr, %q: !llvm.ptr) -> i64 {
    %a = llvm.load %p : !llvm.ptr -> i64
    %n = llvm.mlir.constant(3 : i64) : i64
    llvm.store %n, %q : i64, !llvm.ptr
    %b = llvm.load %p : !llvm.ptr -> i64
    %v = llvm.sub %a, %b : i64
    llvm.return %v : i64
  }
  llvm.func @barrier(%p: !llvm.ptr) -> i64 {
    %a = llvm.load %p : !llvm.ptr -> i64
    %c = llvm.load volatile %p : !llvm.ptr -> i64
    %b = llvm.load %p : !llvm.ptr -> i64
    %d = llvm.load %p atomic acquire {alignment = 8 : i64} : !llvm.ptr -> i64
    %e = llvm.load %p : !llvm.ptr -> i64
    %v = llvm.add %a, %e : i64
    llvm.return %v : i64
  }
  llvm.func @overlap(%x: i64, %y: i32) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x i64 : (i64) -> !llvm.ptr
    llvm.store %x, %p : i64, !llvm.ptr
    llvm.store %y, %p : i32, !llvm.ptr
    %v = llvm.load %p : !llvm.ptr -> i64
    llvm.return %v : i64
  }
  llvm.func @join(%x: i64, %y: i64) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x i64 : (i64) -> !llvm.ptr
    llvm.store %x, %p : i64, !llvm.ptr
    %c = llvm.icmp "ugt" %y, %x : i64
    llvm.cond_br %c, ^yes, ^end
  ^yes:
    llvm.store %y, %p : i64, !llvm.ptr
    llvm.br ^end
  ^end:
    %v = llvm.load %p : !llvm.ptr -> i64
    llvm.return %v : i64
  }
  // The call ends forwarding. Keep the stores that feed the later read.
  llvm.func @observe(i64)
  llvm.func @cross(%x: i64) -> i64 {
    %n = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %n x !llvm.array<3 x i64> : (i64) -> !llvm.ptr
    %z = llvm.mlir.zero : !llvm.array<3 x i64>
    llvm.store %z, %p : !llvm.array<3 x i64>, !llvm.ptr
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i64
    %r = llvm.getelementptr %p[2] : (!llvm.ptr) -> !llvm.ptr, i64
    llvm.store %x, %p : i64, !llvm.ptr
    llvm.store %n, %q : i64, !llvm.ptr
    llvm.store %x, %r : i64, !llvm.ptr
    %a = llvm.load %q : !llvm.ptr -> i64
    llvm.call @observe(%a) : (i64) -> ()
    %b = llvm.load %p : !llvm.ptr -> i64
    llvm.return %b : i64
  }
}
