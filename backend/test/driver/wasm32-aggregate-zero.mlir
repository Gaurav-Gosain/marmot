// The MLIR passes size aggregates with the target's data layout. On wasm32
// a pointer is 4 bytes: zeroing an [80 x ptr] (320 bytes) or a struct
// holding it (328 bytes) must not clear 640 or 656 bytes, over the next
// stack slot. Before the fix the passes used 8-byte pointers on every target.
// REQUIRES: wasm
// RUN: %backend -target wasip1/wasm -O0 -emit=llvm -o - %s | %FileCheck %s --check-prefix=WASM
// RUN: %backend -target linux/amd64 -O0 -emit=llvm -o - %s | %FileCheck %s --check-prefix=AMD64
// WASM: call void @llvm.memset.p0.i{{(32|64)}}(ptr {{.*}}, i8 0, i{{(32|64)}} 320, i1 false)
// WASM: call void @llvm.memset.p0.i{{(32|64)}}(ptr {{.*}}, i8 0, i{{(32|64)}} 328, i1 false)
// AMD64: call void @llvm.memset.p0.i64(ptr {{.*}}, i8 0, i64 640, i1 false)
// AMD64: call void @llvm.memset.p0.i64(ptr {{.*}}, i8 0, i64 656, i1 false)
module {
  llvm.func @use(!llvm.ptr, !llvm.ptr)
  llvm.func @f() {
    %one = llvm.mlir.constant(1 : i64) : i64
    %a = llvm.alloca %one x !llvm.array<80 x ptr> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %w = llvm.alloca %one x !llvm.struct<(i8, array<80 x ptr>, i16)> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %za = llvm.mlir.zero : !llvm.array<80 x ptr>
    llvm.store %za, %a {alignment = 4 : i64} : !llvm.array<80 x ptr>, !llvm.ptr
    %zw = llvm.mlir.zero : !llvm.struct<(i8, array<80 x ptr>, i16)>
    llvm.store %zw, %w {alignment = 4 : i64} : !llvm.struct<(i8, array<80 x ptr>, i16)>, !llvm.ptr
    llvm.call @use(%a, %w) : (!llvm.ptr, !llvm.ptr) -> ()
    llvm.return
  }
}
