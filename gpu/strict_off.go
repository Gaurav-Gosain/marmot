//go:build !marmot_gpu_strict

package gpu

// strictBuild reports whether the program was built with -gpu=strict (or
// MARMOT_GPU_STRICT=1): a kernel that cannot run on the GPU stops the
// program instead of running on the CPU device.
const strictBuild = false
