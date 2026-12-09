// go for on the GPU: y[i] = a*x[i] + y[i] where x and y may alias. Without
// the go for mark the loop needs a run time alias check; with it the
// iterations are independent by the source's claim, and the loop becomes a
// GPU kernel with no check. A scatter under go for runs on the CPU in
// parallel: its store has no known range, so it is never offered to the
// GPU.
// REQUIRES: nvptx
// RUN: %backend -O2 -gpu=sm_86 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s < %t.ll
// REMARK-DAG: loops: saxpy_gofor: {{.*}}parallel (go for), 0 reductions, 0 run time checks{{.*}}, GPU kernel
// REMARK-DAG: loops: scatter_gofor: {{.*}}parallel (go for), 0 reductions, 0 run time checks{{.*}}, not offered to the GPU: access through a pointer computed in the loop
// CHECK-LABEL: define {{.*}}@saxpy_gofor(
// CHECK: rt_gpu_for
// CHECK: call void @rt_parallel_for
module {
  llvm.func @saxpy_gofor(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %xp = llvm.getelementptr inbounds %x[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %yp = llvm.getelementptr inbounds %y[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %xv = llvm.load %xp : !llvm.ptr -> f32
    %yv = llvm.load %yp : !llvm.ptr -> f32
    %m = llvm.fmul %a, %xv : f32
    %s = llvm.fadd %m, %yv : f32
    llvm.store %s, %yp : f32, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
  llvm.func @scatter_gofor(%a: !llvm.ptr, %idx: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %i, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
}
