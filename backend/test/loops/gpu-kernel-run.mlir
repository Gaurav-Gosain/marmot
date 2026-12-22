// kernel funcs on CUDA: a -gpu build compiles each kernel func to PTX and
// runs it on the GPU, and the output must equal the CPU device's. Cases: a
// 1-D kernel with scalars (saxpy), shared memory and barriers (blockSum), a
// 2-D grid (grid2), a multiply-add that must give the CPU device's bits
// (muladd: no fused multiply-add on the GPU), the math functions of package
// gpu (sine, mathk: Go's portable math code on the device, the CPU device's
// bits) and an index out of range (oob: the fault word names the
// expression, and the panic is recovered).
// Without a GPU every kernel runs on the CPU with the same output. The trace
// checks run only where nvidia-smi finds a GPU.
// REQUIRES: nvptx
// Every kernel compiles for the GPU: no remark, and a strict build passes.
// RUN: cd %S/Inputs/gpu_kernels && MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86 -o %t . 2>&1 | %FileCheck %s --check-prefix=REMARK --allow-empty
// REMARK-NOT: gpu: kernel
// RUN: cd %S/Inputs/gpu_kernels && MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86,strict -o %t.s .
// RUN: MARMOT_GPU=0 %t > %t.cpu 2> %t.cpu.err && diff %t.cpu %S/Inputs/gpu_kernels.expected
// RUN: grep -q "device cpu" %t.cpu.err
// On darwin the default device is Metal: its math functions are Metal's
// precise ones, within the bounds of the Metal specification, so the math
// line may differ there. Every other line must not.
// RUN: MARMOT_GPUTRACE=1 %t > %t.out 2> %t.trace && if [ "$(uname -s)" = Darwin ]; then grep -v "^math differ" %t.out | diff - %S/Inputs/gpu_kernels.expected.metal; else diff %t.out %S/Inputs/gpu_kernels.expected; fi
// RUN: if nvidia-smi -L > /dev/null 2>&1; then %FileCheck %s < %t.trace; fi
// CHECK-DAG: device cuda
// CHECK-DAG: gpu: kernel saxpy on the GPU
// CHECK-DAG: gpu: kernel blockSum on the GPU
// CHECK-DAG: gpu: kernel grid2 on the GPU
// CHECK-DAG: gpu: kernel oob on the GPU
// CHECK-DAG: gpu: kernel muladd on the GPU
// CHECK-DAG: gpu: kernel sine on the GPU
// CHECK-DAG: gpu: kernel mathk on the GPU
// CHECK-DAG: oob: gpu: kernel oob: index out of range or division by zero at main.mgo:44:2
// Without a CUDA driver the same binary runs every kernel on the CPU, or
// on darwin on Metal (the math line as above, and the trace names the GPU).
// RUN: MARMOT_GPU_FAULT=nolib MARMOT_GPUTRACE=1 %t > %t.nolib 2> %t.nolib.err && if [ "$(uname -s)" = Darwin ]; then grep -v "^math differ" %t.nolib | diff - %S/Inputs/gpu_kernels.expected.metal; else diff %t.nolib %S/Inputs/gpu_kernels.expected; fi
// RUN: if [ "$(uname -s)" = Darwin ]; then grep -q "gpu: kernel saxpy on the GPU" %t.nolib.err; else ! grep -q " on the GPU" %t.nolib.err; fi
