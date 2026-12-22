// -gpu=fast reads libdevice lazily: the linker reads only the function
// bodies that a kernel needs. A libdevice file that is not bitcode, or
// that is cut short, must fail the strict build with a message that names
// libdevice. It must not crash marmot or give a kernel with missing code.
// The cut file needs the real libdevice of the CUDA toolkit: without it the
// test is skipped (exit 77).
// REQUIRES: nvptx
// RUN: rm -rf %t && mkdir -p %t/text/nvvm/libdevice %t/cut/nvvm/libdevice
// RUN: echo "not bitcode" > %t/text/nvvm/libdevice/libdevice.10.bc
// RUN: cd %S/Inputs/gpu_fast && CUDA_PATH=%t/text MARMOT_MGO=1 %not %marmot build -nocache -gpu=sm_86,fast,strict -o %t/text.exe . > %t/text.log 2>&1
// RUN: %FileCheck %s --check-prefix=TEXT < %t/text.log
// TEXT: cannot read libdevice
// RUN: lib=; for r in "${CUDA_PATH:-}" /usr/local/cuda /opt/cuda; do [ -n "$r" ] && [ -f "$r/nvvm/libdevice/libdevice.10.bc" ] && { lib=$r/nvvm/libdevice/libdevice.10.bc; break; }; done; if [ -z "$lib" ]; then echo "no libdevice: the CUDA toolkit is not installed"; exit 77; fi; head -c 65536 "$lib" > %t/cut/nvvm/libdevice/libdevice.10.bc
// RUN: cd %S/Inputs/gpu_fast && CUDA_PATH=%t/cut MARMOT_MGO=1 %not %marmot build -nocache -gpu=sm_86,fast,strict -o %t/cut.exe . > %t/cut.log 2>&1
// RUN: %FileCheck %s --check-prefix=CUT < %t/cut.log
// CUT: libdevice
