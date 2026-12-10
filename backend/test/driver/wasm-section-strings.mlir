// A named wasm section takes the flags of the first global placed in it. A
// constant unnamed_addr NUL-terminated array would make marmot_noptrdata a
// mergeable C string segment ("S"): wasm-ld splits it at NUL bytes and folds
// equal pieces, so the writable @w1 and @w2 below would share an address.
// Globals with an explicit section never give their section the S flag.
// REQUIRES: wasm
// RUN: %backend -target wasip1/wasm -O0 -emit=asm -o - %s | %FileCheck %s
// RUN: %backend -target wasip1/wasm -O2 -emit=asm -o - %s | %FileCheck %s
// CHECK-NOT: marmot_noptrdata,"{{[^"]*}}S
// CHECK: .section{{[[:space:]]+}}marmot_noptrdata,"",@
// CHECK-NOT: marmot_noptrdata,"{{[^"]*}}S
// CHECK: k:
// CHECK: w1:
// CHECK: w2:
// CHECK: k16:
module {
  llvm.mlir.global external unnamed_addr constant @k("abc\00") {addr_space = 0 : i32, section = "marmot_noptrdata"}
  llvm.mlir.global external @w1("abc\00") {addr_space = 0 : i32, section = "marmot_noptrdata"}
  llvm.mlir.global external @w2("abc\00") {addr_space = 0 : i32, section = "marmot_noptrdata"}
  llvm.mlir.global external unnamed_addr constant @k16(dense<[100, 101, 0]> : tensor<3xi16>) {addr_space = 0 : i32, section = "marmot_noptrdata"} : !llvm.array<3 x i16>
}
