package wgpu_test

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

// The compute shader doubles each value of a storage buffer.
const double = `
@group(0) @binding(0) var<storage, read_write> v: array<u32>;

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) id: vec3<u32>) {
	if (id.x < arrayLength(&v)) {
		v[id.x] = v[id.x] * 2u;
	}
}
`

// Double numbers on the GPU: upload them to a storage buffer, run a compute
// pass, copy the result to a buffer that the program can map, and read it.
func Example_compute() {
	if err := compute(); err != nil {
		fmt.Println(err)
	}
}

func compute() error {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		return fmt.Errorf("no WebGPU")
	}
	adapter, err := instance.RequestAdapter(nil)
	if err != nil {
		return err
	}
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		return err
	}
	module, err := device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		WGSLDescriptor: &wgpu.ShaderModuleWGSLDescriptor{Code: double},
	})
	if err != nil {
		return err
	}

	data := []uint32{1, 2, 3, 4, 5, 6, 7, 8}
	size := uint64(4 * len(data))
	storage, err := device.CreateBufferInit(&wgpu.BufferInitDescriptor{
		Contents: wgpu.ToBytes(data),
		Usage:    wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc,
	})
	if err != nil {
		return err
	}
	staging, err := device.CreateBuffer(&wgpu.BufferDescriptor{
		Size:  size,
		Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst,
	})
	if err != nil {
		return err
	}
	pipeline, err := device.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{
		Compute: wgpu.ProgrammableStageDescriptor{Module: module, EntryPoint: "main"},
	})
	if err != nil {
		return err
	}
	group, err := device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Layout:  pipeline.GetBindGroupLayout(0),
		Entries: []wgpu.BindGroupEntry{{Binding: 0, Buffer: storage, Size: wgpu.WholeSize}},
	})
	if err != nil {
		return err
	}

	encoder, err := device.CreateCommandEncoder(nil)
	if err != nil {
		return err
	}
	pass := encoder.BeginComputePass(nil)
	pass.SetPipeline(pipeline)
	pass.SetBindGroup(0, group, nil)
	pass.DispatchWorkgroups(1, 1, 1)
	pass.End()
	if err := encoder.CopyBufferToBuffer(storage, 0, staging, 0, size); err != nil {
		return err
	}
	cmd, err := encoder.Finish(nil)
	if err != nil {
		return err
	}
	device.GetQueue().Submit(cmd)

	// MapAsync returns when the buffer is mapped.
	if err := staging.MapAsync(wgpu.MapModeRead, 0, size, nil); err != nil {
		return err
	}
	fmt.Println(wgpu.FromBytes[uint32](staging.GetMappedRange(0, uint(size))))
	return staging.Unmap()
}
