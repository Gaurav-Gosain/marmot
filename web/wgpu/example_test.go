package wgpu_test

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

// ToBytes gives the bytes of a slice for a buffer, without a copy.
func ExampleToBytes() {
	fmt.Println(wgpu.ToBytes([]float32{1, 2}))
	// Output: [0 0 128 63 0 0 0 64]
}

// FromBytes reads the bytes of a mapped buffer as values.
func ExampleFromBytes() {
	fmt.Println(wgpu.FromBytes[uint16]([]byte{1, 0, 2, 1}))
	// Output: [1 258]
}

// CreateInstance returns nil when the browser has no WebGPU.
func ExampleCreateInstance() {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		fmt.Println("no WebGPU")
		return
	}
	adapter, err := instance.RequestAdapter(&wgpu.RequestAdapterOptions{PowerPreference: wgpu.PowerPreferenceHighPerformance})
	if err != nil {
		fmt.Println(err)
		return
	}
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = device.GetQueue()
}

// Clear the canvas once a frame: configure the canvas surface, then begin
// and end a render pass that clears the surface's texture.
func ExampleSurface_Configure() {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		fmt.Println("no WebGPU")
		return
	}
	surface := instance.CreateSurface(nil)
	adapter, err := instance.RequestAdapter(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	caps := surface.GetCapabilities(adapter)
	surface.Configure(adapter, device, &wgpu.SurfaceConfiguration{
		Usage:     wgpu.TextureUsageRenderAttachment,
		Format:    caps.Formats[0],
		Width:     640,
		Height:    480,
		AlphaMode: wgpu.CompositeAlphaModeOpaque,
	})

	texture, err := surface.GetCurrentTexture()
	if err != nil {
		fmt.Println(err)
		return
	}
	view, err := texture.CreateView(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer view.Release()
	encoder, err := device.CreateCommandEncoder(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	pass := encoder.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{{
			View:       view,
			LoadOp:     wgpu.LoadOpClear,
			StoreOp:    wgpu.StoreOpStore,
			ClearValue: wgpu.Color{R: 0.1, G: 0.2, B: 0.3, A: 1},
		}},
	})
	pass.End()
	cmd, err := encoder.Finish(nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	device.GetQueue().Submit(cmd)
}
