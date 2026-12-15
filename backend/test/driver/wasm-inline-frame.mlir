// With go.stack_frame_max on the module, the inliner keeps a callee out of
// line when its static allocas would take the caller's frame over the limit.
// @full already has 6000 bytes: @small (512) fits, @big (2048) does not.
// @empty has room for @big.
// REQUIRES: wasm
// RUN: %backend -target wasip1/wasm -emit=llvm -o - %s | %FileCheck %s
module attributes {go.stack_frame_max = 7168 : i64} {
  llvm.func @sink(!llvm.ptr)
  llvm.func @big(%n: i64) -> i8 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %one x !llvm.array<2048 x i8> : (i64) -> !llvm.ptr
    llvm.call @sink(%p) : (!llvm.ptr) -> ()
    %v = llvm.load %p : !llvm.ptr -> i8
    llvm.return %v : i8
  }
  llvm.func @small(%n: i64) -> i8 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %one x !llvm.array<512 x i8> : (i64) -> !llvm.ptr
    llvm.call @sink(%p) : (!llvm.ptr) -> ()
    %v = llvm.load %p : !llvm.ptr -> i8
    llvm.return %v : i8
  }
  // CHECK-LABEL: define {{.*}}@full(
  // CHECK-NOT: call {{.*}}@small(
  // CHECK: call {{.*}}@big(
  // CHECK-NOT: call {{.*}}@small(
  // CHECK: ret i8
  llvm.func @full(%n: i64) -> i8 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %p = llvm.alloca %one x !llvm.array<6000 x i8> : (i64) -> !llvm.ptr
    llvm.call @sink(%p) : (!llvm.ptr) -> ()
    %a = llvm.call @small(%n) : (i64) -> i8
    %b = llvm.call @big(%n) : (i64) -> i8
    %v = llvm.load %p : !llvm.ptr -> i8
    %s1 = llvm.add %a, %b : i8
    %s = llvm.add %s1, %v : i8
    llvm.return %s : i8
  }
  // CHECK-LABEL: define {{.*}}@empty(
  // CHECK-NOT: call {{.*}}@big(
  // CHECK: ret i8
  llvm.func @empty(%n: i64) -> i8 {
    %b = llvm.call @big(%n) : (i64) -> i8
    llvm.return %b : i8
  }
}
// The flag is in the module metadata at the end.
// CHECK: !{i32 7, !"marmot.stack_frame_max", i32 7168}
