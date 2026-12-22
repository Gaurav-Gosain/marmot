// No float operation becomes a call of the C library (builds do not link
// libm). LLVM lowers floor, ceil, trunc, rint, nearbyint, round and
// roundeven of f32 and f64 (scalar and vector) to floor, floorf and so on
// on x86-64 without SSE4.1; lround and llround on every x86-64; fma and
// fmaf without the FMA instruction; and on wasm round, the conversions to
// an integer, minnum, maxnum and fma. marmot emits the f64 forms of floor,
// ceil, trunc, roundeven and fma, and LLVM narrows them to f32
// (float32(math.Floor(float64(x)))) and vectorizes them; nnan turns
// minimum and maximum (Go's min and max) into minnum and maxnum
// (CpuOps.cpp expands them all, or calls the runtime's rt_fma). arm64 has
// an instruction for each. The other calls LLVM may lower to (sin, exp,
// pow, fmod, ldexp, frexp, powi, i128 division) have no source in marmot's
// code: no Go operation becomes their intrinsic.
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -o %t.x86.o %s
// RUN: %llvm-nm -u %t.x86.o | %FileCheck %s --check-prefix=X86 --allow-empty
// RUN: %backend -O0 -target x86_64-unknown-linux-gnu -o %t.x86o0.o %s
// RUN: %llvm-nm -u %t.x86o0.o | %FileCheck %s --check-prefix=X86 --allow-empty
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v2 -o %t.v2.o %s
// RUN: %llvm-nm -u %t.v2.o | %FileCheck %s --check-prefix=X86 --allow-empty
// RUN: %backend -O2 -target aarch64-unknown-linux-gnu -o %t.a64.o %s
// RUN: %llvm-nm -u %t.a64.o | %FileCheck %s --check-prefix=NOLIBM --allow-empty
// RUN: %backend -O2 -target arm64-apple-macosx14.0 -o %t.mac.o %s
// RUN: %llvm-nm -u %t.mac.o | %FileCheck %s --check-prefix=NOLIBM --allow-empty
// RUN: %backend -O2 -target wasip1/wasm -o %t.wasm.o %s
// RUN: %llvm-nm -u %t.wasm.o | %FileCheck %s --check-prefix=WASM --allow-empty
// RUN: %backend -O0 -target wasip1/wasm -o %t.wasmo0.o %s
// RUN: %llvm-nm -u %t.wasmo0.o | %FileCheck %s --check-prefix=WASM --allow-empty
// llvm-nm sorts the names, so a libm name can come before or after rt_fma.
// X86-NOT: {{ U _?(floor|ceil|trunc|rint|nearbyint|round|roundeven|lround|llround|lrint|llrint|fma|fmin|fmax)f?$}}
// X86: U rt_fma
// X86-NOT: {{ U _?(floor|ceil|trunc|rint|nearbyint|round|roundeven|lround|llround|lrint|llrint|fma|fmin|fmax)f?$}}
// NOLIBM-NOT: {{ U _?(floor|ceil|trunc|rint|nearbyint|round|roundeven|lround|llround|lrint|llrint|fma|fmin|fmax)f?$}}
// WASM-NOT: {{ U _?(floor|ceil|trunc|rint|nearbyint|round|roundeven|lround|llround|lrint|llrint|fma|fmin|fmax)f?$}}
// WASM: U rt_fma
// WASM-NOT: {{ U _?(floor|ceil|trunc|rint|nearbyint|round|roundeven|lround|llround|lrint|llrint|fma|fmin|fmax)f?$}}
module {
  llvm.func @"main.floor_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.floor.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.ceil_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.ceil.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.trunc_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.trunc.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.rint_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.rint.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.nearbyint_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.nearbyint.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.round_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.round.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.roundeven_f32"(%a: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.roundeven.f32"(%a) : (f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.minnum_f32"(%a: f32, %b: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.minnum.f32"(%a, %b) : (f32, f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.maxnum_f32"(%a: f32, %b: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.maxnum.f32"(%a, %b) : (f32, f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.fma_f32"(%a: f32, %b: f32, %c: f32) -> f32 {
    %r = llvm.call_intrinsic "llvm.fma.f32"(%a, %b, %c) : (f32, f32, f32) -> f32
    llvm.return %r : f32
  }
  llvm.func @"main.floor_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.floor.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.ceil_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.ceil.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.trunc_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.trunc.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.rint_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.rint.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.nearbyint_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.nearbyint.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.round_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.round.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.roundeven_f64"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.roundeven.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.minnum_f64"(%a: f64, %b: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.minnum.f64"(%a, %b) : (f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.maxnum_f64"(%a: f64, %b: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.maxnum.f64"(%a, %b) : (f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.fma_f64"(%a: f64, %b: f64, %c: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.fma.f64"(%a, %b, %c) : (f64, f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.floor_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.floor.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.ceil_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.ceil.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.trunc_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.trunc.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.rint_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.rint.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.nearbyint_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.nearbyint.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.round_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.round.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.roundeven_v2f64"(%a: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.roundeven.v2f64"(%a) : (vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.minnum_v2f64"(%a: vector<2xf64>, %b: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.minnum.v2f64"(%a, %b) : (vector<2xf64>, vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.maxnum_v2f64"(%a: vector<2xf64>, %b: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.maxnum.v2f64"(%a, %b) : (vector<2xf64>, vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.fma_v2f64"(%a: vector<2xf64>, %b: vector<2xf64>, %c: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.call_intrinsic "llvm.fma.v2f64"(%a, %b, %c) : (vector<2xf64>, vector<2xf64>, vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
  llvm.func @"main.floor_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.floor.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.ceil_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.ceil.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.trunc_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.trunc.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.rint_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.rint.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.nearbyint_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.nearbyint.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.round_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.round.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.roundeven_v4f32"(%a: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.roundeven.v4f32"(%a) : (vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.minnum_v4f32"(%a: vector<4xf32>, %b: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.minnum.v4f32"(%a, %b) : (vector<4xf32>, vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.maxnum_v4f32"(%a: vector<4xf32>, %b: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.maxnum.v4f32"(%a, %b) : (vector<4xf32>, vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.fma_v4f32"(%a: vector<4xf32>, %b: vector<4xf32>, %c: vector<4xf32>) -> vector<4xf32> {
    %r = llvm.call_intrinsic "llvm.fma.v4f32"(%a, %b, %c) : (vector<4xf32>, vector<4xf32>, vector<4xf32>) -> vector<4xf32>
    llvm.return %r : vector<4xf32>
  }
  llvm.func @"main.lround_f32"(%a: f32) -> i64 {
    %r = llvm.call_intrinsic "llvm.lround.i64.f32"(%a) : (f32) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.llround_f32"(%a: f32) -> i64 {
    %r = llvm.call_intrinsic "llvm.llround.i64.f32"(%a) : (f32) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.lrint_f32"(%a: f32) -> i64 {
    %r = llvm.call_intrinsic "llvm.lrint.i64.f32"(%a) : (f32) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.llrint_f32"(%a: f32) -> i64 {
    %r = llvm.call_intrinsic "llvm.llrint.i64.f32"(%a) : (f32) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.lround_f64"(%a: f64) -> i64 {
    %r = llvm.call_intrinsic "llvm.lround.i64.f64"(%a) : (f64) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.llround_f64"(%a: f64) -> i64 {
    %r = llvm.call_intrinsic "llvm.llround.i64.f64"(%a) : (f64) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.lrint_f64"(%a: f64) -> i64 {
    %r = llvm.call_intrinsic "llvm.lrint.i64.f64"(%a) : (f64) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.llrint_f64"(%a: f64) -> i64 {
    %r = llvm.call_intrinsic "llvm.llrint.i64.f64"(%a) : (f64) -> i64
    llvm.return %r : i64
  }
}
