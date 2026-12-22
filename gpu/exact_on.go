//go:build marmot_gpu_exact

package gpu

// Exact reports whether Sin and Cos give the CPU device's bits on every
// device (MARMOT_GPU_EXACT=1): marmot gen writes them as integer code for
// Metal, Vulkan and WebGPU. CUDA runs the Go code of this package, which
// gives those bits already.
const Exact = true
