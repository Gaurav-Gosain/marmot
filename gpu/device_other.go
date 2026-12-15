//go:build !(marmot_web && wasip1) && !(marmot && darwin && marmot_metal) && !(marmot && linux && marmot_gpu) && !(marmot && linux && marmot_vulkan && !marmot_gpu)

package gpu

// platformDevice is the GPU of this platform, or nil. Outside a browser and
// a marmot build -gpu, the kernels run on the CPU device.
func platformDevice() *Device { return nil }
