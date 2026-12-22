//go:build !marmot_gpu_exact

package gpu

// Exact is false: Metal, Vulkan and WebGPU run Sin and Cos with the GPU's
// own functions (exact_on.go).
const Exact = false
