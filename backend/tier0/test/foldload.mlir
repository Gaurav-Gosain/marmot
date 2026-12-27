module {
  llvm.func @product(%x: i64, %p: !llvm.ptr, %i: i64) -> i64 {
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %y = llvm.load %q : !llvm.ptr -> i64
    %z = llvm.mul %x, %y : i64
    llvm.return %z : i64
  }
  llvm.func @weighted(%x: f64, %p: !llvm.ptr) -> f64 {
    %y = llvm.load %p : !llvm.ptr -> f64
    %z = llvm.fmul %x, %y : f64
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, f64
    %u = llvm.load %q : !llvm.ptr -> f64
    %v = llvm.fadd %z, %u : f64
    llvm.return %v : f64
  }
  llvm.func @ordered(%x: i64, %p: !llvm.ptr) -> i64 {
    %y = llvm.load volatile %p : !llvm.ptr -> i64
    %z = llvm.mul %x, %y : i64
    %a = llvm.load %p atomic acquire {alignment = 8 : i64} : !llvm.ptr -> i64
    %b = llvm.mul %z, %a : i64
    llvm.return %b : i64
  }
  llvm.func @product32(%x: i32, %p: !llvm.ptr) -> i32 {
    %y = llvm.load %p : !llvm.ptr -> i32
    %z = llvm.mul %x, %y : i32
    llvm.return %z : i32
  }
  llvm.func @scale32(%x: f32, %p: !llvm.ptr) -> f32 {
    %y = llvm.load %p : !llvm.ptr -> f32
    %z = llvm.fmul %x, %y : f32
    llvm.return %z : f32
  }
  llvm.func @snapshot(%x: i64, %p: !llvm.ptr) -> i64 {
    %y = llvm.load %p : !llvm.ptr -> i64
    llvm.store %x, %p : i64, !llvm.ptr
    %z = llvm.mul %x, %y : i64
    llvm.return %z : i64
  }
}
