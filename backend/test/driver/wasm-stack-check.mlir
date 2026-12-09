// wasm: a function with a frame and a call, and a leaf with a frame larger
// than the margin below the limit, compare the stack pointer after the
// prologue with the runtime's __marmot_stack_limit and call
// rt_stack_overflow below it (WasmStackCheck.cpp). A leaf with a small frame
// and a function with no frame get no check. MARMOT_WASM_STACKCHECK=0 turns
// the checks off.
// REQUIRES: wasm
// RUN: %backend -O2 -target wasip1/wasm -emit=asm -o - %s | %FileCheck %s
// RUN: env MARMOT_WASM_STACKCHECK=0 %backend -O2 -target wasip1/wasm -emit=asm -o - %s | %FileCheck %s --check-prefix=OFF
// CHECK-LABEL: framecall:
// CHECK: global.set __stack_pointer
// CHECK: global.get __marmot_stack_limit
// CHECK: call rt_stack_overflow
// CHECK: end_function
// CHECK-LABEL: smallleaf:
// CHECK-NOT: __marmot_stack_limit
// CHECK: end_function
// CHECK-LABEL: bigleaf:
// CHECK: global.get __marmot_stack_limit
// CHECK: end_function
// CHECK-LABEL: noframe:
// CHECK-NOT: __marmot_stack_limit
// CHECK: end_function
// CHECK: .globaltype __marmot_stack_limit, i32
// OFF-NOT: __marmot_stack_limit
// OFF-NOT: rt_stack_overflow
module {
  llvm.func @g(!llvm.ptr)
  llvm.func @h()
  llvm.func @framecall() {
    %c = llvm.mlir.constant(1 : i32) : i32
    %p = llvm.alloca %c x !llvm.array<1024 x i8> : (i32) -> !llvm.ptr
    llvm.call @g(%p) : (!llvm.ptr) -> ()
    llvm.return
  }
  llvm.func @smallleaf(%i: i32) -> i8 {
    %c = llvm.mlir.constant(1 : i32) : i32
    %p = llvm.alloca %c x !llvm.array<64 x i8> : (i32) -> !llvm.ptr
    %q = llvm.getelementptr %p[0, %i] : (!llvm.ptr, i32) -> !llvm.ptr, !llvm.array<64 x i8>
    %v = llvm.load volatile %q : !llvm.ptr -> i8
    llvm.return %v : i8
  }
  llvm.func @bigleaf(%i: i32) -> i8 {
    %c = llvm.mlir.constant(1 : i32) : i32
    %p = llvm.alloca %c x !llvm.array<4096 x i8> : (i32) -> !llvm.ptr
    %q = llvm.getelementptr %p[0, %i] : (!llvm.ptr, i32) -> !llvm.ptr, !llvm.array<4096 x i8>
    %v = llvm.load volatile %q : !llvm.ptr -> i8
    llvm.return %v : i8
  }
  llvm.func @noframe() {
    llvm.call @h() : () -> ()
    llvm.return
  }
}
