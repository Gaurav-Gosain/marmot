//go:build !(marmot_web && wasip1)

package gpu

// platformDevice is the GPU of this platform, or nil. Outside a browser the
// kernels run on the CPU device.
func platformDevice() *Device { return nil }
