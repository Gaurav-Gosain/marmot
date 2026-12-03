// The Go passes size types through targetLayout (TargetLayout.h), which
// fails when the module has no DLTI spec. DataLayout::closest called in a
// pass directly would answer from MLIR's default layout (8-byte pointers)
// on every target, as it did on wasm32 before (driver/wasm32-aggregate-zero).
// RUN: ! grep -rn "DataLayout::closest" %S/../../lib/Dialect
// RUN: %not %marmot-opt --aggregate-copies %s 2>&1 | %FileCheck %s --check-prefix=NOSPEC
// RUN: %marmot-opt --go-target-layout %s | %FileCheck %s --check-prefix=AMD64
// RUN: %marmot-opt "--go-target-layout=layout=e-m:e-p:32:32-p10:8:8-p20:8:8-i64:64-i128:128-n32:64-S128-ni:1:10:20" --aggregate-copies %s | %FileCheck %s --check-prefix=WASM32
// NOSPEC: no target data layout (dlti.dl_spec) on the module
// AMD64: dlti.dl_spec
// WASM32: llvm.mlir.constant(320 : i64)
// WASM32: "llvm.intr.memset"
module {
  llvm.func @use(!llvm.ptr)
  llvm.func @f() {
    %one = llvm.mlir.constant(1 : i64) : i64
    %a = llvm.alloca %one x !llvm.array<80 x ptr> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %z = llvm.mlir.zero : !llvm.array<80 x ptr>
    llvm.store %z, %a {alignment = 4 : i64} : !llvm.array<80 x ptr>, !llvm.ptr
    llvm.call @use(%a) : (!llvm.ptr) -> ()
    llvm.return
  }
}
