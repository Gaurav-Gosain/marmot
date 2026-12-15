//go:build !(linux && marmot_vulkan)

package gpu

// Vulkan reports whether the build runs kernels on the GPU with Vulkan
// (marmot on linux with MARMOT_GPU_VULKAN=1 and without -gpu). marmot gen
// then writes each kernel's SPIR-V. The constant has no marmot term in its
// tag: the .mgo type pass runs the stock go command without that tag and
// must see it too.
const Vulkan = false
