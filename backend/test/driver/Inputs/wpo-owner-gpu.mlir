!dim = !llvm.struct<(i32, i32, i32)>
!thread = !llvm.struct<(!dim, !dim, !dim, !dim, !dim, i64)>
module {
  llvm.func linkonce_odr @helper(%n: i32) -> i32 attributes {passthrough = ["noinline"]} {
    %one = llvm.mlir.constant(1 : i32) : i32
    %v = llvm.add %n, %one : i32
    llvm.return %v : i32
  }
  llvm.func @kernel(%thread: !thread, %out: !llvm.ptr) attributes {passthrough = [["marmot-gpu-kernel", "kernel"]]} {
    %n = llvm.mlir.constant(3 : i32) : i32
    %v = llvm.call @helper(%n) : (i32) -> i32
    llvm.store %v, %out : i32, !llvm.ptr
    llvm.return
  }
  llvm.func @"kernel$fv"(%p: !llvm.ptr) attributes {passthrough = ["noinline"]} {
    %th = llvm.mlir.zero : !thread
    llvm.call @kernel(%th, %p) : (!thread, !llvm.ptr) -> ()
    llvm.return
  }
}
