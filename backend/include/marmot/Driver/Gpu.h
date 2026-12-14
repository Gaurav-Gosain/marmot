// Gpu.h: GPU offload of parallel loop bodies .
#ifndef MARMOT_DRIVER_GPU_H
#define MARMOT_DRIVER_GPU_H

#include <string>

namespace llvm {
class Module;
}

namespace marmot {

struct CompileOptions;

// Compiles every "marmot-gpu-body" function of m to PTX (when gpuArch is
// set), embeds it, and rewrites each marmot_gpu_for call to rt_gpu_for with
// the rt_parallel_for CPU path as fallback (or to rt_parallel_for alone when
// gpuArch is empty). Returns false with err on failure.
bool lowerGpuLoops(llvm::Module &m, const std::string &gpuArch, std::string &err);

// Compiles every kernel func of m (the "marmot-gpu-kernel" functions of a
// -gpu build, internal/codegen/gpukernel.go) to PTX, registers each with
// rt_gpu_kernel_register, and removes the GPU markers from the host code. A
// kernel that cannot compile stays on the CPU with a "gpu: kernel" remark,
// or with strict the build fails with err. A non-empty libdevice is the path
// of the CUDA toolkit's libdevice bitcode (-gpu=fast): the math functions of
// package gpu then run libdevice's code on the GPU.
bool lowerGpuKernels(llvm::Module &m, const std::string &gpuArch, bool strict, const std::string &libdevice,
                     std::string &err);

} // namespace marmot

#endif
