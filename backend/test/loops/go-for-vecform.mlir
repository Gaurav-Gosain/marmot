// go for with MARMOT_VECFORM=1: the parallelizer outlines the body of the
// go for loop first (both run at OptimizerEarlyEP, the loops passes before
// VecForm), and VecForm then gives the body's internal callee its vector
// form. The outlined body's call is a direct call, so the callee converts;
// the body itself is address-taken (rt_parallel_for) and keeps its form.
// RUN: env MARMOT_VECFORM=1 %backend -O2 -target x86_64-unknown-linux-gnu -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=GOFOR
// RUN: %FileCheck %s --check-prefix=SHADE < %t.ll
// RUN: %FileCheck %s --check-prefix=CALL < %t.ll
// RUN: %FileCheck %s --check-prefix=PAR < %t.ll
// GOFOR: loops: fill_gofor: {{.*}}(depth 1): parallel (go for)
// SHADE: define internal {{.*}}<4 x float> @{{"?}}main.shade{{"?}}(<4 x float>
// CALL: call {{.*}}<4 x float> @{{"?}}main.shade{{"?}}(<4 x float>
// PAR-LABEL: define {{.*}}@fill_gofor(
// PAR: call void @rt_parallel_for
module {
  llvm.func internal @"main.shade"(%v: !llvm.array<4 x f32>) -> !llvm.array<4 x f32> attributes {no_inline} {
    %e0 = llvm.extractvalue %v[0] : !llvm.array<4 x f32>
    %e1 = llvm.extractvalue %v[1] : !llvm.array<4 x f32>
    %e2 = llvm.extractvalue %v[2] : !llvm.array<4 x f32>
    %e3 = llvm.extractvalue %v[3] : !llvm.array<4 x f32>
    %s0 = llvm.fmul %e0, %e0 : f32
    %s1 = llvm.fmul %e1, %e1 : f32
    %s2 = llvm.fmul %e2, %e2 : f32
    %s3 = llvm.fmul %e3, %e3 : f32
    %u = llvm.mlir.undef : !llvm.array<4 x f32>
    %r0 = llvm.insertvalue %s0, %u[0] : !llvm.array<4 x f32>
    %r1 = llvm.insertvalue %s1, %r0[1] : !llvm.array<4 x f32>
    %r2 = llvm.insertvalue %s2, %r1[2] : !llvm.array<4 x f32>
    %r3 = llvm.insertvalue %s3, %r2[3] : !llvm.array<4 x f32>
    llvm.return %r3 : !llvm.array<4 x f32>
  }
  llvm.func @fill_gofor(%a: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %p = llvm.getelementptr inbounds %a[%i] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x f32>
    %v = llvm.load %p {alignment = 4 : i64} : !llvm.ptr -> !llvm.array<4 x f32>
    %w = llvm.call @"main.shade"(%v) : (!llvm.array<4 x f32>) -> !llvm.array<4 x f32>
    llvm.store %w, %p {alignment = 4 : i64} : !llvm.array<4 x f32>, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
}
