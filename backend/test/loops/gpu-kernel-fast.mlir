// -gpu=fast: the math functions of package gpu run libdevice's code on the
// GPU, linked from the installed CUDA toolkit. Each result must stay within
// libdevice's error bound of the CPU device's, and on a GPU some results
// must differ (else the build did not use libdevice). A build without fast
// keeps the CPU device's bits, and MARMOT_GPU=0 runs the CPU device.
// REQUIRES: nvptx
// RUN: cd %S/Inputs/gpu_fast && MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86,fast,strict -o %t.fast . 2>&1 | %FileCheck %s --check-prefix=REMARK --allow-empty
// REMARK-NOT: gpu:
// RUN: cd %S/Inputs/gpu_fast && MARMOT_MGO=1 %marmot build -nocache -gpu=sm_86,strict -o %t.exact .
// RUN: %t.fast > %t.fast.out 2> %t.fast.err && diff %t.fast.out %S/Inputs/gpu_fast.expected
// RUN: %t.exact > %t.exact.out 2> %t.exact.err && diff %t.exact.out %S/Inputs/gpu_fast.expected
// RUN: grep -q "^fast differ: 0$" %t.exact.err
// RUN: MARMOT_GPU=0 %t.fast > %t.cpu.out 2> %t.cpu.err && diff %t.cpu.out %S/Inputs/gpu_fast.expected
// RUN: grep -q "^fast differ: 0$" %t.cpu.err
// RUN: if nvidia-smi -L > /dev/null 2>&1; then %FileCheck %s --check-prefix=GPU < %t.fast.err; fi
// GPU: device cuda
// GPU: fast differ: {{[1-9][0-9]*}}
