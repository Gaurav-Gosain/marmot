// The -O3 full unroll threshold is the -O2 one (capO3FullUnroll in
// Pipeline.cpp): the element loops of a 4x4 float32 matrix product on by-value
// arrays (vec's Mat4.Mul) vectorize four lanes wide. With LLVM's own -O3
// threshold (300) the nest unrolls fully first and SLP packs it only partly.
// RUN: %backend -target x86_64-unknown-linux-gnu -O3 -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -target aarch64-unknown-linux-gnu -O3 -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -target x86_64-unknown-linux-gnu -O3 -unroll-threshold-aggressive=300 -emit=llvm -o - %s | %FileCheck %s --check-prefix=OLD
// CHECK-LABEL: define {{.*}}@{{"?}}main.mulElem{{"?}}
// CHECK-COUNT-4: fmul <4 x float>
// CHECK: ret
// OLD-LABEL: define {{.*}}@{{"?}}main.mulElem{{"?}}
// OLD-NOT: fmul <4 x float>
// OLD: ret
module {
  llvm.func @"main.mulElem"(%m: !llvm.array<4 x array<4 x f32>>, %n: !llvm.array<4 x array<4 x f32>>) -> !llvm.array<4 x array<4 x f32>> attributes {no_inline} {
    %one = llvm.mlir.constant(1 : i64) : i64
    %pm = llvm.alloca %one x !llvm.array<4 x array<4 x f32>> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %pn = llvm.alloca %one x !llvm.array<4 x array<4 x f32>> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %pr = llvm.alloca %one x !llvm.array<4 x array<4 x f32>> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    %pv = llvm.alloca %one x !llvm.array<4 x f32> {alignment = 4 : i64} : (i64) -> !llvm.ptr
    llvm.store %m, %pm {alignment = 4 : i64} : !llvm.array<4 x array<4 x f32>>, !llvm.ptr
    llvm.store %n, %pn {alignment = 4 : i64} : !llvm.array<4 x array<4 x f32>>, !llvm.ptr
    %z = llvm.mlir.zero : !llvm.array<4 x array<4 x f32>>
    llvm.store %z, %pr {alignment = 4 : i64} : !llvm.array<4 x array<4 x f32>>, !llvm.ptr
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c2 = llvm.mlir.constant(2 : i64) : i64
    %c3 = llvm.mlir.constant(3 : i64) : i64
    %c4 = llvm.mlir.constant(4 : i64) : i64
    %m0 = llvm.getelementptr inbounds %pm[%c0] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %m1 = llvm.getelementptr inbounds %pm[%c1] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %m2 = llvm.getelementptr inbounds %pm[%c2] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %m3 = llvm.getelementptr inbounds %pm[%c3] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %v0p = llvm.getelementptr inbounds %pv[%c0] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v1p = llvm.getelementptr inbounds %pv[%c1] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v2p = llvm.getelementptr inbounds %pv[%c2] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %v3p = llvm.getelementptr inbounds %pv[%c3] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    llvm.br ^col(%c0 : i64)
  ^col(%c: i64):
    %ncp = llvm.getelementptr inbounds %pn[%c] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %ncv = llvm.load %ncp {alignment = 4 : i64} : !llvm.ptr -> !llvm.array<4 x f32>
    llvm.store %ncv, %pv {alignment = 4 : i64} : !llvm.array<4 x f32>, !llvm.ptr
    %rc = llvm.getelementptr inbounds %pr[%c] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    llvm.br ^row(%c0 : i64)
  ^row(%i: i64):
    %a0p = llvm.getelementptr inbounds %m0[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %a1p = llvm.getelementptr inbounds %m1[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %a2p = llvm.getelementptr inbounds %m2[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %a3p = llvm.getelementptr inbounds %m3[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %a0 = llvm.load %a0p {alignment = 4 : i64} : !llvm.ptr -> f32
    %a1 = llvm.load %a1p {alignment = 4 : i64} : !llvm.ptr -> f32
    %a2 = llvm.load %a2p {alignment = 4 : i64} : !llvm.ptr -> f32
    %a3 = llvm.load %a3p {alignment = 4 : i64} : !llvm.ptr -> f32
    %v0 = llvm.load %v0p {alignment = 4 : i64} : !llvm.ptr -> f32
    %v1 = llvm.load %v1p {alignment = 4 : i64} : !llvm.ptr -> f32
    %v2 = llvm.load %v2p {alignment = 4 : i64} : !llvm.ptr -> f32
    %v3 = llvm.load %v3p {alignment = 4 : i64} : !llvm.ptr -> f32
    %p0 = llvm.fmul %a0, %v0 : f32
    %p1 = llvm.fmul %a1, %v1 : f32
    %p2 = llvm.fmul %a2, %v2 : f32
    %p3 = llvm.fmul %a3, %v3 : f32
    %s01 = llvm.fadd %p0, %p1 : f32
    %s23 = llvm.fadd %p2, %p3 : f32
    %s = llvm.fadd %s01, %s23 : f32
    %rp = llvm.getelementptr inbounds %rc[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    llvm.store %s, %rp {alignment = 4 : i64} : f32, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    %im = llvm.icmp "slt" %i1, %c4 : i64
    llvm.cond_br %im, ^row(%i1 : i64), ^next
  ^next:
    %cn = llvm.add %c, %c1 : i64
    %cm = llvm.icmp "slt" %cn, %c4 : i64
    llvm.cond_br %cm, ^col(%cn : i64), ^done
  ^done:
    %r = llvm.load %pr {alignment = 4 : i64} : !llvm.ptr -> !llvm.array<4 x array<4 x f32>>
    llvm.return %r : !llvm.array<4 x array<4 x f32>>
  }
}
