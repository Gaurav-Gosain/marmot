// End to end with MARMOT_GPU_RESIDENT=1: each loop of Inputs/gpu_resident.go
// that runs offloaded loops pass after pass is a residency region, and the
// GPU run prints what the CPU run prints. The region trace shows the copies:
// x and y go in once and y comes back once for 20 passes (4 MB each);
// hostTouch pays that twice (its flush in pass 10); twoLoops also brings z
// back, and z, written whole, never goes in.
// MARMOT_GPU_FAULT=noflush turns the flush off, and then hostTouch must go
// wrong: that shows the test catches a missing flush. -loops-rtchecks: x and
// y may alias, so each loop has a run time alias check and a serial path,
// which gets a flush of its own.
// REQUIRES: nvptx
// RUN: MARMOT_GPU_RESIDENT=1 MARMOT_BACKEND_FLAGS="-loops-rtchecks" %marmot build -nocache -release -gpu -o %t %S/Inputs/gpu_resident.go
// RUN: MARMOT_GPU_RESIDENT=1 MARMOT_BACKEND_FLAGS="-loops-rtchecks" %marmot build -release -gpu -gpu-remarks -o %t.r %S/Inputs/gpu_resident.go 2>&1 | %FileCheck %s --check-prefix=REMARK
// REMARK-DAG: gpu: main.passes: residency region at loop depth 1, 1 offloaded loops
// REMARK-DAG: gpu: main.hostTouch: residency region at loop depth 1, 1 offloaded loops
// REMARK-DAG: gpu: main.twoLoops: residency region at loop depth 1, 2 offloaded loops
// RUN: MARMOT_GPU=0 %t > %t.cpu 2>&1
// RUN: grep -q "^passes " %t.cpu && grep -q "^hostTouch " %t.cpu && grep -q "^twoLoops " %t.cpu
// RUN: MARMOT_GPU=1 MARMOT_GPU_WAIT=1 MARMOT_GPU_FORCE=1 MARMOT_GPUTRACE=1 %t > %t.trace 2>&1
// RUN: grep -v '^gpu: ' %t.trace > %t.gpu; diff %t.gpu %t.cpu
// RUN: if nvidia-smi -L > /dev/null 2>&1; then %FileCheck %s < %t.trace; fi
// RUN: if nvidia-smi -L > /dev/null 2>&1; then MARMOT_GPU=1 MARMOT_GPU_WAIT=1 MARMOT_GPU_FORCE=1 MARMOT_GPU_FAULT=noflush %t > %t.nf 2>&1; ! diff %t.nf %t.cpu > /dev/null; fi
// CHECK-DAG: gpu: region end: 20 calls on the GPU, 8388608 bytes in, 4194304 bytes back
// CHECK-DAG: gpu: region end: 20 calls on the GPU, 16777216 bytes in, 8388608 bytes back
// CHECK-DAG: gpu: region end: 20 calls on the GPU, 8388608 bytes in, 8388608 bytes back
// go for (Inputs/gpu_resident_gofor, MARMOT_MGO=1): the go for body is inlined
// into the pass loop, in both shapes, and each pass loop is a region.
// RUN: cd %S/Inputs/gpu_resident_gofor && MARMOT_MGO=1 MARMOT_GPU_RESIDENT=1 %marmot build -nocache -release -gpu -gpu-remarks -o %t.gf . 2>&1 | %FileCheck %s --check-prefix=GOFOR
// GOFOR-DAG: gpu: main.viaCall: residency region at loop depth 1, 1 offloaded loops
// GOFOR-DAG: gpu: main.inLoop: residency region at loop depth 1, 1 offloaded loops
// RUN: MARMOT_GPU=0 %t.gf > %t.gf.cpu 2>&1
// RUN: MARMOT_GPU=1 MARMOT_GPU_WAIT=1 MARMOT_GPU_FORCE=1 MARMOT_GPUTRACE=1 %t.gf > %t.gf.trace 2>&1
// RUN: grep -v '^gpu: ' %t.gf.trace > %t.gf.gpu; diff %t.gf.gpu %t.gf.cpu
// RUN: if nvidia-smi -L > /dev/null 2>&1; then test "$(grep -c 'gpu: region end: 20 calls on the GPU, 8388608 bytes in, 4194304 bytes back' %t.gf.trace)" = 2; fi
