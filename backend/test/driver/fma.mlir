// math.FMA (llvm.fma of f64) on x86-64 (CpuOps.cpp). gc emits VFMADD
// behind a check of x86HasFMA and calls its software FMA otherwise. A
// baseline function with llvm.fma gets a v3 copy and a dispatcher on
// rt_x86_level. Code without FMA (the baseline copy, a v2 copy, all of
// -O0) calls rt_fma, as builds do not link libm. A vector fma calls rt_fma
// per lane. x86-64 v3 and arm64 builds use the instruction.
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=ASM
// RUN: %backend -O0 -target x86_64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=O0
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -emit=asm -o - %s | %FileCheck %s --check-prefix=V3
// RUN: %backend -O2 -target aarch64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=A64

// CHECK-LABEL: define {{.*}}@{{"?}}main.fm{{"?}}(double
// CHECK: call i32 @rt_x86_level()
// CHECK: musttail call {{.*}}@"main.fm%v3"(
// CHECK: musttail call {{.*}}@"main.fm%base"(
// CHECK-NOT: main.fm%v2
// A function with floor and fma gets both copies.
// CHECK-LABEL: define {{.*}}@{{"?}}main.both{{"?}}(double
// CHECK: musttail call {{.*}}@"main.both%v3"(
// CHECK: musttail call {{.*}}@"main.both%v2"(
// CHECK: musttail call {{.*}}@"main.both%base"(
// CHECK-LABEL: define internal {{.*}}@"main.fm%base"(double
// CHECK-NOT: @llvm.fma
// CHECK: call double @rt_fma(double
// CHECK-LABEL: define internal {{.*}}@"main.fm%v3"(double
// CHECK: @llvm.fma.f64(
// CHECK-LABEL: define internal {{.*}}@"main.both%v2"(double
// CHECK-NOT: @llvm.fma
// CHECK: call double @rt_fma(double
// CHECK-LABEL: define internal {{.*}}@"main.vf%base"(
// CHECK-COUNT-2: call double @rt_fma(double
// CHECK-NOT: declare {{.*}}@fma(

// ASM-LABEL: "main.fm%base":
// ASM: {{call|jmp}}{{.*}}rt_fma
// ASM-LABEL: "main.fm%v3":
// ASM: vfmadd
// ASM-NOT: {{call|jmp}}{{[[:space:]]+}}fma

// O0-NOT: %v3
// O0: {{call|jmp}}{{.*}}rt_fma
// O0-NOT: {{call|jmp}}{{[[:space:]]+}}fma

// V3-NOT: rt_x86_level
// V3-NOT: rt_fma
// V3: vfmadd

// A64-NOT: rt_x86_level
// A64-NOT: rt_fma
// A64: fmadd
module {
  llvm.func @"main.fm"(%a: f64, %b: f64, %c: f64) -> f64 {
    %r = llvm.intr.fma(%a, %b, %c) : (f64, f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.both"(%a: f64, %b: f64, %c: f64) -> f64 {
    %f = llvm.call_intrinsic "llvm.floor.f64"(%a) : (f64) -> f64
    %r = llvm.intr.fma(%f, %b, %c) : (f64, f64, f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.vf"(%a: vector<2xf64>, %b: vector<2xf64>, %c: vector<2xf64>) -> vector<2xf64> {
    %r = llvm.intr.fma(%a, %b, %c) : (vector<2xf64>, vector<2xf64>, vector<2xf64>) -> vector<2xf64>
    llvm.return %r : vector<2xf64>
  }
}
