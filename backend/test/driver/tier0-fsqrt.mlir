// tier0 square root, fabs and copysign (llvm.sqrt, llvm.fabs and
// llvm.copysign, which the front end emits for math.Sqrt, Abs and
// Copysign) on both targets from any host: no function falls back to LLVM,
// the square root is one instruction, and fabs and copysign are integer
// operations on the bits, never a call.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs.a && printf '%t.d/b.mlir %t.b.o\n' > %t.jobs.b
// RUN: %backend -target arm64-apple-macosx14.0 -tier0 -batch %t.jobs.a -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.a.o | %FileCheck %s --check-prefix=A64
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs.b -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.b.o | %FileCheck %s --check-prefix=X64
// STATS: tier0: 5 functions, 0 fallbacks
//
// A64-LABEL: <_sq64>:
// A64: fsqrt {{d[0-9]+}}, {{d[0-9]+}}
// A64-LABEL: <_sq32>:
// A64: fsqrt {{s[0-9]+}}, {{s[0-9]+}}
// A64-LABEL: <_abs64>:
// A64-NOT: bl
// A64: ret
// A64-LABEL: <_cs64>:
// A64-NOT: bl
// A64: ret
// A64-LABEL: <_cs32>:
// A64-NOT: bl
// A64: ret
//
// X64-LABEL: <sq64>:
// X64: sqrtsd
// X64-LABEL: <sq32>:
// X64: sqrtss
// X64-LABEL: <abs64>:
// X64-NOT: call
// X64: ret
// X64-LABEL: <cs64>:
// X64-NOT: call
// X64: ret
// X64-LABEL: <cs32>:
// X64-NOT: call
// X64: ret
module {
  llvm.func @sq64(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.sqrt.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @sq32(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.sqrt.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @abs64(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.fabs.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @cs64(%a: f64, %b: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.copysign.f64"(%a, %b) : (f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @cs32(%a: f32, %b: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.copysign.f32"(%a, %b) : (f32, f32) -> f32
    llvm.return %r : f32
  }
}
