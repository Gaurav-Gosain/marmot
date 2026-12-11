// MARMOT_GPU_FMA=1 lets the NVPTX target fuse a*x+y in a GPU kernel into
// fma.rn. Without it the kernel keeps Go's separate multiply and add
// (mul.rn and add.rn, which ptxas must not fuse), so its results equal the
// CPU loop's bits. The switch changes only the embedded PTX.
// REQUIRES: nvptx
// RUN: %backend -O2 -gpu=sm_86 -emit=llvm -o %t.ll %s
// RUN: grep -q "mul.rn.f32" %t.ll
// RUN: %not grep -q "fma.rn" %t.ll
// RUN: env MARMOT_GPU_FMA=1 %backend -O2 -gpu=sm_86 -emit=llvm -o %t.fma.ll %s
// RUN: grep -q "fma.rn.f32" %t.fma.ll
// RUN: %not grep -q "mul.rn.f32" %t.fma.ll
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
}
