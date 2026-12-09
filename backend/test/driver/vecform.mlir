// VecForm (MARMOT_VECFORM=1, backend/lib/Driver/VecForm.cpp): a [N x float]
// or [N x double] parameter or result of an internal function called only
// directly becomes <N x float> or <N x double>, so one-op element code and
// swizzles vectorize. Exported functions, values stored to memory and
// vectors wider than the target's registers keep the array form.
// RUN: env MARMOT_VECFORM=1 %backend -O2 -target x86_64-unknown-linux-gnu -emit=llvm -o %t.on.ll %s
// RUN: %FileCheck %s --check-prefix=ADD < %t.on.ll
// RUN: %FileCheck %s --check-prefix=SWZ < %t.on.ll
// RUN: %FileCheck %s --check-prefix=MEM < %t.on.ll
// RUN: %FileCheck %s --check-prefix=DBL < %t.on.ll
// RUN: %FileCheck %s --check-prefix=EXP < %t.on.ll
// RUN: %FileCheck %s --check-prefix=EVS < %t.on.ll
// RUN: %FileCheck %s --check-prefix=REC < %t.on.ll
// RUN: env MARMOT_VECFORM=1 %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -emit=llvm -o - %s | %FileCheck %s --check-prefix=V3
// RUN: env MARMOT_VECFORM=1 %backend -O2 -target aarch64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s --check-prefix=ADD
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s --check-prefix=OFF

// ADD-LABEL: define internal {{.*}}<4 x float> @{{"?}}main.add4{{"?}}(<4 x float> {{.*}}, <4 x float>
// ADD: fadd <4 x float>
// ADD-NEXT: ret <4 x float>
// ADD-LABEL: define {{.*}}@{{"?}}main.Use{{"?}}(

// SWZ-LABEL: define internal {{.*}}<4 x float> @{{"?}}main.swz{{"?}}(<4 x float>
// SWZ: shufflevector <4 x float> %{{.*}}, <4 x float> poison, <4 x i32> <i32 3, i32 2, i32 1, i32 0>
// SWZ-NEXT: ret <4 x float>

// A <3 x float> takes 16 bytes and a [3 x float] 12: the store keeps the array form.
// MEM-LABEL: define internal {{.*}}float @{{"?}}main.mem3{{"?}}(<3 x float>
// MEM-NOT: store <3 x float>
// MEM: ret float

// <4 x double> does not fit a 128-bit register: unchanged without AVX.
// DBL-LABEL: define internal {{.*}}[4 x double] @{{"?}}main.dbl4{{"?}}([4 x double]
// V3-LABEL: define internal {{.*}}<4 x double> @{{"?}}main.dbl4{{"?}}(<4 x double>

// EXP-LABEL: define {{.*}}[4 x float] @{{"?}}main.Exported{{"?}}([4 x float]

// The entry's first instruction reads an element of a parameter that is also
// stored: the array for the store is built before that read is rewritten.
// EVS-LABEL: define internal {{.*}}float @{{"?}}main.evst{{"?}}(<4 x float>
// EVS: ret float

// A recursive call takes and gives the vector form too.
// REC-LABEL: define internal {{.*}}<2 x double> @{{"?}}main.rec{{"?}}(<2 x double>
// REC: call {{.*}}<2 x double> @{{"?}}main.rec{{"?}}(<2 x double>

// OFF-LABEL: define internal {{.*}}[4 x float] @{{"?}}main.add4{{"?}}([4 x float]
// OFF-NOT: <4 x float>
// OFF-LABEL: define internal {{.*}}float @{{"?}}main.mem3{{"?}}([3 x float]
module {
  llvm.func internal @"main.add4"(%a: !llvm.array<4 x f32>, %b: !llvm.array<4 x f32>) -> !llvm.array<4 x f32> attributes {no_inline} {
    %a0 = llvm.extractvalue %a[0] : !llvm.array<4 x f32>
    %b0 = llvm.extractvalue %b[0] : !llvm.array<4 x f32>
    %s0 = llvm.fadd %a0, %b0 : f32
    %a1 = llvm.extractvalue %a[1] : !llvm.array<4 x f32>
    %b1 = llvm.extractvalue %b[1] : !llvm.array<4 x f32>
    %s1 = llvm.fadd %a1, %b1 : f32
    %a2 = llvm.extractvalue %a[2] : !llvm.array<4 x f32>
    %b2 = llvm.extractvalue %b[2] : !llvm.array<4 x f32>
    %s2 = llvm.fadd %a2, %b2 : f32
    %a3 = llvm.extractvalue %a[3] : !llvm.array<4 x f32>
    %b3 = llvm.extractvalue %b[3] : !llvm.array<4 x f32>
    %s3 = llvm.fadd %a3, %b3 : f32
    %u = llvm.mlir.undef : !llvm.array<4 x f32>
    %r0 = llvm.insertvalue %s0, %u[0] : !llvm.array<4 x f32>
    %r1 = llvm.insertvalue %s1, %r0[1] : !llvm.array<4 x f32>
    %r2 = llvm.insertvalue %s2, %r1[2] : !llvm.array<4 x f32>
    %r3 = llvm.insertvalue %s3, %r2[3] : !llvm.array<4 x f32>
    llvm.return %r3 : !llvm.array<4 x f32>
  }
  llvm.func @"main.Exported"(%a: !llvm.array<4 x f32>, %b: !llvm.array<4 x f32>) -> !llvm.array<4 x f32> attributes {no_inline} {
    %a0 = llvm.extractvalue %a[0] : !llvm.array<4 x f32>
    %b0 = llvm.extractvalue %b[0] : !llvm.array<4 x f32>
    %s0 = llvm.fadd %a0, %b0 : f32
    %a1 = llvm.extractvalue %a[1] : !llvm.array<4 x f32>
    %b1 = llvm.extractvalue %b[1] : !llvm.array<4 x f32>
    %s1 = llvm.fadd %a1, %b1 : f32
    %a2 = llvm.extractvalue %a[2] : !llvm.array<4 x f32>
    %b2 = llvm.extractvalue %b[2] : !llvm.array<4 x f32>
    %s2 = llvm.fadd %a2, %b2 : f32
    %a3 = llvm.extractvalue %a[3] : !llvm.array<4 x f32>
    %b3 = llvm.extractvalue %b[3] : !llvm.array<4 x f32>
    %s3 = llvm.fadd %a3, %b3 : f32
    %u = llvm.mlir.undef : !llvm.array<4 x f32>
    %r0 = llvm.insertvalue %s0, %u[0] : !llvm.array<4 x f32>
    %r1 = llvm.insertvalue %s1, %r0[1] : !llvm.array<4 x f32>
    %r2 = llvm.insertvalue %s2, %r1[2] : !llvm.array<4 x f32>
    %r3 = llvm.insertvalue %s3, %r2[3] : !llvm.array<4 x f32>
    llvm.return %r3 : !llvm.array<4 x f32>
  }
  llvm.func internal @"main.swz"(%v: !llvm.array<4 x f32>) -> !llvm.array<4 x f32> attributes {no_inline} {
    %e0 = llvm.extractvalue %v[3] : !llvm.array<4 x f32>
    %e1 = llvm.extractvalue %v[2] : !llvm.array<4 x f32>
    %e2 = llvm.extractvalue %v[1] : !llvm.array<4 x f32>
    %e3 = llvm.extractvalue %v[0] : !llvm.array<4 x f32>
    %u = llvm.mlir.undef : !llvm.array<4 x f32>
    %r0 = llvm.insertvalue %e0, %u[0] : !llvm.array<4 x f32>
    %r1 = llvm.insertvalue %e1, %r0[1] : !llvm.array<4 x f32>
    %r2 = llvm.insertvalue %e2, %r1[2] : !llvm.array<4 x f32>
    %r3 = llvm.insertvalue %e3, %r2[3] : !llvm.array<4 x f32>
    llvm.return %r3 : !llvm.array<4 x f32>
  }
  llvm.func internal @"main.mem3"(%a: !llvm.array<3 x f32>, %p: !llvm.ptr) -> f32 attributes {no_inline} {
    llvm.store %a, %p {alignment = 4 : i64} : !llvm.array<3 x f32>, !llvm.ptr
    %a0 = llvm.extractvalue %a[0] : !llvm.array<3 x f32>
    %a1 = llvm.extractvalue %a[1] : !llvm.array<3 x f32>
    %s = llvm.fadd %a0, %a1 : f32
    llvm.return %s : f32
  }
  llvm.func internal @"main.dbl4"(%a: !llvm.array<4 x f64>) -> !llvm.array<4 x f64> attributes {no_inline} {
    %a0 = llvm.extractvalue %a[0] : !llvm.array<4 x f64>
    %s0 = llvm.fmul %a0, %a0 : f64
    %a1 = llvm.extractvalue %a[1] : !llvm.array<4 x f64>
    %s1 = llvm.fmul %a1, %a1 : f64
    %a2 = llvm.extractvalue %a[2] : !llvm.array<4 x f64>
    %s2 = llvm.fmul %a2, %a2 : f64
    %a3 = llvm.extractvalue %a[3] : !llvm.array<4 x f64>
    %s3 = llvm.fmul %a3, %a3 : f64
    %u = llvm.mlir.undef : !llvm.array<4 x f64>
    %r0 = llvm.insertvalue %s0, %u[0] : !llvm.array<4 x f64>
    %r1 = llvm.insertvalue %s1, %r0[1] : !llvm.array<4 x f64>
    %r2 = llvm.insertvalue %s2, %r1[2] : !llvm.array<4 x f64>
    %r3 = llvm.insertvalue %s3, %r2[3] : !llvm.array<4 x f64>
    llvm.return %r3 : !llvm.array<4 x f64>
  }
  llvm.func @"main.Use"(%a: !llvm.array<4 x f32>, %b: !llvm.array<4 x f32>, %p: !llvm.ptr, %q: !llvm.ptr, %d: !llvm.array<4 x f64>, %pd: !llvm.ptr) -> f32 {
    %s = llvm.call @"main.add4"(%a, %b) : (!llvm.array<4 x f32>, !llvm.array<4 x f32>) -> !llvm.array<4 x f32>
    %w = llvm.call @"main.swz"(%s) : (!llvm.array<4 x f32>) -> !llvm.array<4 x f32>
    llvm.store %w, %p {alignment = 4 : i64} : !llvm.array<4 x f32>, !llvm.ptr
    %e = llvm.call @"main.Exported"(%a, %w) : (!llvm.array<4 x f32>, !llvm.array<4 x f32>) -> !llvm.array<4 x f32>
    llvm.store %e, %p {alignment = 4 : i64} : !llvm.array<4 x f32>, !llvm.ptr
    %dd = llvm.call @"main.dbl4"(%d) : (!llvm.array<4 x f64>) -> !llvm.array<4 x f64>
    llvm.store %dd, %pd {alignment = 8 : i64} : !llvm.array<4 x f64>, !llvm.ptr
    %x0 = llvm.extractvalue %a[0] : !llvm.array<4 x f32>
    %x1 = llvm.extractvalue %a[1] : !llvm.array<4 x f32>
    %x2 = llvm.extractvalue %a[2] : !llvm.array<4 x f32>
    %u3 = llvm.mlir.undef : !llvm.array<3 x f32>
    %t0 = llvm.insertvalue %x0, %u3[0] : !llvm.array<3 x f32>
    %t1 = llvm.insertvalue %x1, %t0[1] : !llvm.array<3 x f32>
    %t2 = llvm.insertvalue %x2, %t1[2] : !llvm.array<3 x f32>
    %m = llvm.call @"main.mem3"(%t2, %q) : (!llvm.array<3 x f32>, !llvm.ptr) -> f32
    llvm.return %m : f32
  }
  llvm.func internal @"main.evst"(%a: !llvm.array<4 x f32>, %p: !llvm.ptr) -> f32 attributes {no_inline} {
    %a0 = llvm.extractvalue %a[0] : !llvm.array<4 x f32>
    llvm.store %a, %p {alignment = 4 : i64} : !llvm.array<4 x f32>, !llvm.ptr
    %a1 = llvm.extractvalue %a[1] : !llvm.array<4 x f32>
    %s = llvm.fadd %a0, %a1 : f32
    llvm.return %s : f32
  }
  llvm.func internal @"main.rec"(%a: !llvm.array<2 x f64>, %n: i64) -> !llvm.array<2 x f64> attributes {no_inline} {
    %z = llvm.mlir.constant(0 : i64) : i64
    %c = llvm.icmp "eq" %n, %z : i64
    llvm.cond_br %c, ^done, ^more
  ^done:
    llvm.return %a : !llvm.array<2 x f64>
  ^more:
    %one = llvm.mlir.constant(1 : i64) : i64
    %m = llvm.sub %n, %one : i64
    %a0 = llvm.extractvalue %a[0] : !llvm.array<2 x f64>
    %a1 = llvm.extractvalue %a[1] : !llvm.array<2 x f64>
    %s = llvm.fadd %a0, %a1 : f64
    %u = llvm.mlir.undef : !llvm.array<2 x f64>
    %t0 = llvm.insertvalue %a1, %u[0] : !llvm.array<2 x f64>
    %t1 = llvm.insertvalue %s, %t0[1] : !llvm.array<2 x f64>
    %r = llvm.call @"main.rec"(%t1, %m) : (!llvm.array<2 x f64>, i64) -> !llvm.array<2 x f64>
    %q = llvm.call @"main.rec"(%a, %m) : (!llvm.array<2 x f64>, i64) -> !llvm.array<2 x f64>
    %r0 = llvm.extractvalue %r[0] : !llvm.array<2 x f64>
    %q0 = llvm.extractvalue %q[0] : !llvm.array<2 x f64>
    %r1 = llvm.extractvalue %r[1] : !llvm.array<2 x f64>
    %q1 = llvm.extractvalue %q[1] : !llvm.array<2 x f64>
    %w0 = llvm.fmul %r0, %q0 : f64
    %w1 = llvm.fmul %r1, %q1 : f64
    %v0 = llvm.insertvalue %w0, %u[0] : !llvm.array<2 x f64>
    %v1 = llvm.insertvalue %w1, %v0[1] : !llvm.array<2 x f64>
    llvm.return %v1 : !llvm.array<2 x f64>
  }
  llvm.func @"main.Use2"(%a: !llvm.array<4 x f32>, %p: !llvm.ptr, %d: !llvm.array<2 x f64>, %n: i64, %pd: !llvm.ptr) -> f32 {
    %e = llvm.call @"main.evst"(%a, %p) : (!llvm.array<4 x f32>, !llvm.ptr) -> f32
    %r = llvm.call @"main.rec"(%d, %n) : (!llvm.array<2 x f64>, i64) -> !llvm.array<2 x f64>
    llvm.store %r, %pd {alignment = 8 : i64} : !llvm.array<2 x f64>, !llvm.ptr
    llvm.return %e : f32
  }
}
