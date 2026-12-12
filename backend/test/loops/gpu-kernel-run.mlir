// kernel funcs on CUDA: a -gpu build compiles each kernel func to PTX and
// runs it on the GPU, and the output must equal the CPU device's. Cases: a
// 1-D kernel with scalars (saxpy), shared memory and barriers (blockSum), a
// 2-D grid (grid2), a multiply-add that must give the CPU device's bits
// (muladd: no fused multiply-add on the GPU), a math call (sine: no device math library yet, so it
// stays on the CPU with a remark) and an index out of range (oob: the fault
// word names the expression, and the panic is recovered).
// Without a GPU every kernel runs on the CPU with the same output. The trace
// checks run only where nvidia-smi finds a GPU.
// REQUIRES: nvptx
// RUN: cd %S/Inputs/gpu_kernels && MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86 -o %t . 2>&1 | %FileCheck %s --check-prefix=REMARK
// REMARK: gpu: kernel sine (main.mgo:{{[0-9]+}}) runs on the CPU: {{.*}}
// REMARK-NOT: gpu: kernel {{saxpy|blockSum|grid2|oob|muladd}}
// -gpu=strict and MARMOT_GPU_STRICT=1 make the fallback a build error.
// RUN: cd %S/Inputs/gpu_kernels && if MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86,strict -o %t.s . > %t.s.out 2>&1; then exit 1; fi; grep -q "gpu: kernel sine" %t.s.out
// RUN: cd %S/Inputs/gpu_kernels && if MARMOT_MGO=1 MARMOT_GPU_STRICT=1 %marmot build -nocache -gpu=sm_86 -o %t.s . > %t.s.out 2>&1; then exit 1; fi; grep -q "gpu: kernel sine" %t.s.out
// RUN: MARMOT_GPU=0 %t > %t.cpu 2> %t.cpu.err && diff %t.cpu %S/Inputs/gpu_kernels.expected
// RUN: grep -q "device cpu" %t.cpu.err
// RUN: MARMOT_GPUTRACE=1 %t > %t.out 2> %t.trace && diff %t.out %S/Inputs/gpu_kernels.expected
// RUN: if nvidia-smi -L > /dev/null 2>&1; then %FileCheck %s < %t.trace; fi
// CHECK-DAG: device cuda
// CHECK-DAG: gpu: kernel saxpy on the GPU
// CHECK-DAG: gpu: kernel blockSum on the GPU
// CHECK-DAG: gpu: kernel grid2 on the GPU
// CHECK-DAG: gpu: kernel oob on the GPU
// CHECK-DAG: gpu: kernel muladd on the GPU
// CHECK-DAG: oob: gpu: kernel oob: index out of range or division by zero at main.mgo:44:2
// Without a CUDA driver the same binary runs every kernel on the CPU.
// RUN: MARMOT_GPU_FAULT=nolib MARMOT_GPUTRACE=1 %t > %t.nolib 2> %t.nolib.err && diff %t.nolib %S/Inputs/gpu_kernels.expected
// RUN: ! grep -q " on the GPU" %t.nolib.err
