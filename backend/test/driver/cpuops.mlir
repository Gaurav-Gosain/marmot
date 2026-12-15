// POPCNT and ROUNDSD users on x86-64 v1 (CpuOps.cpp). gc emits these
// instructions behind a CPU check on GOAMD64=v1. A baseline function with
// llvm.ctpop or llvm.floor gets a v2 copy and a dispatcher on rt_x86_level,
// as for //marmot:target. The baseline copy expands the rounding
// operations exactly, without the C library's floor (builds do not link
// libm), also at -O0. A ctpop compared with 0, 1 or 2 (LLVM's form of a
// power-of-two test) gets no copy. arm64 and x86-64 v2 builds get no copies.
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=ASM
// RUN: %backend -O0 -target x86_64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=O0
// RUN: %backend -O2 -target x86_64-unknown-linux-gnu -mcpu=x86-64-v2 -emit=asm -o - %s | %FileCheck %s --check-prefix=V2
// RUN: %backend -O2 -target aarch64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=A64

// CHECK-LABEL: define {{.*}}@{{"?}}main.pop{{"?}}(i64
// CHECK: call i32 @rt_x86_level()
// CHECK: musttail call {{.*}}@"main.pop%v2"(
// CHECK: musttail call {{.*}}@"main.pop%base"(
// CHECK-LABEL: define {{.*}}@{{"?}}main.fl{{"?}}(double
// CHECK: musttail call {{.*}}@"main.fl%v2"(
// CHECK-LABEL: define {{.*}}@{{"?}}main.plain{{"?}}(i64
// CHECK-NOT: rt_x86_level
// CHECK: ret
// A power-of-two test gets no copy: without POPCNT it is a bit test.
// CHECK-LABEL: define {{.*}}@{{"?}}main.pow2{{"?}}(i64
// CHECK-NOT: rt_x86_level
// CHECK: ret
// CHECK-LABEL: define internal {{.*}}@"main.fl%base"(double
// CHECK-NOT: @llvm.floor
// CHECK: fptosi double
// CHECK: ret double
// CHECK-LABEL: define internal {{.*}}@"main.fl%v2"(double
// CHECK: @llvm.floor.f64(
// CHECK-NOT: declare {{.*}}@floor(

// ASM-LABEL: "main.pop%base":
// ASM-NOT: popcnt
// ASM: ret
// ASM-LABEL: "main.pop%v2":
// ASM: popcntq
// ASM-LABEL: "main.fl%base":
// ASM-NOT: {{call|jmp}}{{.*}}floor
// ASM: ret
// ASM-LABEL: "main.fl%v2":
// ASM: roundsd $9
// ASM-LABEL: "main.ce%v2":
// ASM: roundsd $10
// ASM-LABEL: "main.tr%v2":
// ASM: roundsd $11
// ASM-LABEL: "main.re%v2":
// ASM: roundsd $8
// ASM-NOT: {{call|jmp}}{{.*}}{{floor|ceil|trunc|roundeven}}

// O0-NOT: {{call|jmp}}{{.*}}{{floor|ceil|trunc|roundeven}}
// O0-NOT: %v2

// V2-NOT: rt_x86_level
// V2-NOT: %v2
// V2: popcntq
// V2: roundsd

// A64-NOT: rt_x86_level
// A64-NOT: %v2
// A64: cnt
// A64: frintm
// A64: frintp
// A64: frintz
// A64: frintn
module {
  llvm.func @"main.pop"(%a: i64) -> i64 {
    %r = llvm.call_intrinsic "llvm.ctpop.i64"(%a) : (i64) -> i64
    llvm.return %r : i64
  }
  llvm.func @"main.fl"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.floor.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.plain"(%a: i64) -> i64 {
    %r = llvm.add %a, %a : i64
    llvm.return %r : i64
  }
  llvm.func @"main.pow2"(%a: i64) -> i1 {
    %c = llvm.call_intrinsic "llvm.ctpop.i64"(%a) : (i64) -> i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %r = llvm.icmp "eq" %c, %one : i64
    llvm.return %r : i1
  }
  llvm.func @"main.ce"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.ceil.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.tr"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.trunc.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @"main.re"(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.roundeven.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
}
