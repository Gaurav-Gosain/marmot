// Under -gpu a go for loop goes to the GPU runtime (rt_gpu_for) from 4096
// iterations on, also below the CPU's work floor (200000 iterations at cost
// 10): the runtime's cost model decides, and MARMOT_GPU_FORCE reaches it.
// Before, examples/mgo/gofor (65536 iterations) never reached rt_gpu_for.
// Under 4096 iterations, and for a loop that is not a go for loop, nothing
// changes. Without -gpu, no loop calls rt_gpu_for.
// REQUIRES: nvptx
// RUN: %backend -O2 -gpu=sm_86 -emit=llvm -o %t.ll %s
// RUN: %FileCheck %s < %t.ll
// RUN: %backend -O2 -emit=llvm -o %t.cpu.ll %s
// RUN: %not grep -q "rt_gpu_for" %t.cpu.ll
// CHECK-LABEL: define {{.*}}@small_gofor(
// CHECK: call {{.*}}@rt_gpu_for(
// CHECK: call {{.*}}@rt_parallel_for(
// CHECK-LABEL: define {{.*}}@tiny_gofor(
// CHECK-NOT: rt_gpu_for
// CHECK-NOT: rt_parallel_for
// CHECK-LABEL: define {{.*}}@small_plain(
// CHECK-NOT: rt_gpu_for
// CHECK-LABEL: define {{.*}}@end(
module {
  llvm.func @small_gofor(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %hi = llvm.mlir.constant(65536 : i64) : i64
    llvm.br ^h(%c0 : i64)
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
  llvm.func @tiny_gofor(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %hi = llvm.mlir.constant(1000 : i64) : i64
    llvm.br ^h(%c0 : i64)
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
  llvm.func @small_plain(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr) {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %hi = llvm.mlir.constant(65536 : i64) : i64
    llvm.br ^h(%c0 : i64)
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
  llvm.func @end() {
    llvm.return
  }
}
