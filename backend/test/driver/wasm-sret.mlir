// wasm32: a result over 256 bytes goes through a slot that the caller
// passes first (sret), and one slot per function and type serves every
// call, so -O0 frames no longer hold one return slot per call site. Small
// results and other targets keep their form.
// REQUIRES: wasm
// RUN: %backend -target wasip1/wasm -O 0 -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -target linux/amd64 -O 0 -emit=llvm -o - %s | %FileCheck %s --check-prefix=NATIVE
module {
  // CHECK-LABEL: declare void @ext(ptr noalias sret([2 x [256 x i8]]) align {{[0-9]+}}, i64)
  llvm.func @ext(i64) -> !llvm.array<2 x array<256 x i8>>
  // CHECK-LABEL: define void @fill(
  // CHECK-SAME: ptr noalias sret([2 x [256 x i8]]) align {{[0-9]+}} %[[R:[0-9]+]], i64 %{{[0-9]+}})
  // CHECK: store [2 x [256 x i8]] {{.*}}, ptr %[[R]]
  // CHECK-NEXT: ret void
  // NATIVE-LABEL: define [2 x [256 x i8]] @fill(i64 %{{[0-9]+}})
  llvm.func @fill(%n: i64) -> !llvm.array<2 x array<256 x i8>> {
    %z = llvm.mlir.zero : !llvm.array<2 x array<256 x i8>>
    llvm.return %z : !llvm.array<2 x array<256 x i8>>
  }
  // CHECK-LABEL: define { ptr, i64 } @small(
  llvm.func @small(%p: !llvm.ptr) -> !llvm.struct<(ptr, i64)> {
    %z = llvm.mlir.zero : !llvm.struct<(ptr, i64)>
    llvm.return %z : !llvm.struct<(ptr, i64)>
  }
  // CHECK-LABEL: define i8 @use(
  // CHECK-SAME: ptr %[[FP:[0-9]+]])
  // CHECK: %[[S:[^ ]+]] = alloca [2 x [256 x i8]]
  // CHECK-NOT: alloca [2 x [256 x i8]]
  // CHECK: call void @fill(ptr {{.*}}%[[S]], i64 1)
  // CHECK: load [2 x [256 x i8]], ptr %[[S]]
  // CHECK: call void @fill(ptr {{.*}}%[[S]], i64 2)
  // CHECK: call void %[[FP]](ptr {{.*}}%[[S]], i64 3)
  // CHECK: call void @ext(ptr {{.*}}%[[S]], i64 4)
  // CHECK: call { ptr, i64 } @small(
  // NATIVE-LABEL: define i8 @use(ptr %{{[0-9]+}})
  // NATIVE: call [2 x [256 x i8]] @fill(i64 1)
  llvm.func @use(%fp: !llvm.ptr) -> i8 {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c2 = llvm.mlir.constant(2 : i64) : i64
    %c3 = llvm.mlir.constant(3 : i64) : i64
    %c4 = llvm.mlir.constant(4 : i64) : i64
    %a = llvm.call @fill(%c1) : (i64) -> !llvm.array<2 x array<256 x i8>>
    %b = llvm.call @fill(%c2) : (i64) -> !llvm.array<2 x array<256 x i8>>
    %c = llvm.call %fp(%c3) : !llvm.ptr, (i64) -> !llvm.array<2 x array<256 x i8>>
    %d = llvm.call @ext(%c4) : (i64) -> !llvm.array<2 x array<256 x i8>>
    %s = llvm.call @small(%fp) : (!llvm.ptr) -> !llvm.struct<(ptr, i64)>
    %x = llvm.extractvalue %a[0, 1] : !llvm.array<2 x array<256 x i8>>
    %y = llvm.extractvalue %b[1, 2] : !llvm.array<2 x array<256 x i8>>
    %w = llvm.extractvalue %c[1, 3] : !llvm.array<2 x array<256 x i8>>
    %v = llvm.extractvalue %d[0, 4] : !llvm.array<2 x array<256 x i8>>
    %s1 = llvm.add %x, %y : i8
    %s2 = llvm.add %s1, %w : i8
    %s3 = llvm.add %s2, %v : i8
    llvm.return %s3 : i8
  }
}
