// MARMOT_GPU_RESIDENT=1: a loop around an offloaded go for loop becomes a
// residency region. Its frame gets an rt_gpu_region (824 bytes, the size of
// rt_gpu_region in rt.h), the preheader calls rt_gpu_region_begin with the
// pass count, the offload calls rt_gpu_for_region, and the exit calls
// rt_gpu_region_end. A host access on a path that not every pass takes gets
// rt_gpu_region_flush before it (coldtouch). A host access on every pass would
// flush on every pass, so there is no region (hottouch). Without the switch
// the output has no region calls. The go for claim covers only an outermost
// loop, so these inner loops need -loops-rtchecks (x and y may alias): each
// gets a run time alias check and a serial path, which gets a flush.
// REQUIRES: nvptx
// RUN: env MARMOT_GPU_RESIDENT=1 MARMOT_GPU_REMARKS=1 %backend -O2 -gpu=sm_86 -loops-rtchecks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %FileCheck %s < %t.ll
// RUN: %backend -O2 -gpu=sm_86 -loops-rtchecks -emit=llvm -o %t.off.ll %s
// RUN: %not grep -q "rt_gpu_region" %t.off.ll
// RUN: grep -q "rt_gpu_for(" %t.off.ll
// REMARK-DAG: gpu: passes: residency region at loop depth 1, 1 offloaded loops
// REMARK-DAG: gpu: coldtouch: residency region at loop depth 1, 1 offloaded loops
// REMARK-DAG: gpu: hottouch: no residency region: every pass would flush before a memory access (load of ptr %y)
// CHECK-LABEL: define {{.*}}@passes(
// CHECK-DAG: %gpu.region = alloca [824 x i8], align 8
// CHECK-DAG: call void @rt_gpu_region_begin(ptr {{.*}}%gpu.region, i64 824, i64 20)
// CHECK-DAG: call i1 @rt_gpu_for_region(ptr {{.*}}%gpu.region,
// CHECK-DAG: call void @rt_gpu_region_end(ptr {{.*}}%gpu.region)
// CHECK-LABEL: define {{.*}}@coldtouch(
// CHECK-DAG: call void @rt_gpu_region_begin(
// CHECK-DAG: call void @rt_gpu_region_flush(ptr {{.*}}%gpu.region)
// CHECK-DAG: call i1 @rt_gpu_for_region(
// CHECK-DAG: call void @rt_gpu_region_end(
// CHECK-LABEL: define {{.*}}@hottouch(
// CHECK-NOT: rt_gpu_region
// CHECK: call i1 @rt_gpu_for(
// CHECK-NOT: rt_gpu_region
// CHECK: ret void
module {
  llvm.func @passes(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr, %n: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c10 = llvm.mlir.constant(10 : i64) : i64
    %c20 = llvm.mlir.constant(20 : i64) : i64
    llvm.br ^oh(%c0 : i64)
  ^oh(%r: i64):
    %rm = llvm.icmp "slt" %r, %c20 : i64
    llvm.cond_br %rm, ^ipre, ^done
  ^ipre:
    llvm.br ^h(%c0 : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %more, ^body, ^after
  ^body:
    %xp = llvm.getelementptr inbounds %x[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %yp = llvm.getelementptr inbounds %y[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %xv = llvm.load %xp : !llvm.ptr -> f32
    %yv = llvm.load %yp : !llvm.ptr -> f32
    %m = llvm.fmul %a, %xv : f32
    %s = llvm.fadd %m, %yv : f32
    llvm.store %s, %yp : f32, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[6]<>>>}
  ^after:
    %r1 = llvm.add %r, %c1 : i64
    llvm.br ^oh(%r1 : i64)
  ^done:
    llvm.return
  }
  llvm.func @coldtouch(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr, %n: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c10 = llvm.mlir.constant(10 : i64) : i64
    %c20 = llvm.mlir.constant(20 : i64) : i64
    llvm.br ^oh(%c0 : i64)
  ^oh(%r: i64):
    %rm = llvm.icmp "slt" %r, %c20 : i64
    llvm.cond_br %rm, ^ipre, ^done
  ^ipre:
    llvm.br ^h(%c0 : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %more, ^body, ^after
  ^body:
    %xp = llvm.getelementptr inbounds %x[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %yp = llvm.getelementptr inbounds %y[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %xv = llvm.load %xp : !llvm.ptr -> f32
    %yv = llvm.load %yp : !llvm.ptr -> f32
    %m = llvm.fmul %a, %xv : f32
    %s = llvm.fadd %m, %yv : f32
    llvm.store %s, %yp : f32, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[9]<>>>}
  ^after:
    %ten = llvm.icmp "eq" %r, %c10 : i64
    llvm.cond_br %ten, ^touch, ^latch
  ^touch:
    %y0 = llvm.load %y : !llvm.ptr -> f32
    %y01 = llvm.fadd %y0, %a : f32
    llvm.store %y01, %y : f32, !llvm.ptr
    llvm.br ^latch
  ^latch:
    %r1 = llvm.add %r, %c1 : i64
    llvm.br ^oh(%r1 : i64)
  ^done:
    llvm.return
  }
  llvm.func @hottouch(%a: f32, %x: !llvm.ptr, %y: !llvm.ptr, %n: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c10 = llvm.mlir.constant(10 : i64) : i64
    %c20 = llvm.mlir.constant(20 : i64) : i64
    llvm.br ^oh(%c0 : i64)
  ^oh(%r: i64):
    %rm = llvm.icmp "slt" %r, %c20 : i64
    llvm.cond_br %rm, ^ipre, ^done
  ^ipre:
    llvm.br ^h(%c0 : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %more, ^body, ^after
  ^body:
    %xp = llvm.getelementptr inbounds %x[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %yp = llvm.getelementptr inbounds %y[%i] : (!llvm.ptr, i64) -> !llvm.ptr, f32
    %xv = llvm.load %xp : !llvm.ptr -> f32
    %yv = llvm.load %yp : !llvm.ptr -> f32
    %m = llvm.fmul %a, %xv : f32
    %s = llvm.fadd %m, %yv : f32
    llvm.store %s, %yp : f32, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[8]<>>>}
  ^after:
    %y0 = llvm.load %y : !llvm.ptr -> f32
    %y01 = llvm.fadd %y0, %a : f32
    llvm.store %y01, %y : f32, !llvm.ptr
    %r1 = llvm.add %r, %c1 : i64
    llvm.br ^oh(%r1 : i64)
  ^done:
    llvm.return
  }
}
