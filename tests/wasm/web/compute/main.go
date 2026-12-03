//go:build marmot_web

// The WebGPU test of -target web (tests/wasm/web/run.sh): double 1M
// uint32 values in a compute shader, read them back with MapAsync and check
// each one in Go. A second round writes new values with Queue.WriteBuffer
// (the zero-copy path) and checks them too.
package main

import (
	"fmt"
	"os"

	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

const shader = `
@group(0) @binding(0) var<storage, read_write> v: array<u32>;

@compute @workgroup_size(64)
fn main(@builtin(global_invocation_id) id: vec3<u32>) {
	if (id.x < arrayLength(&v)) {
		v[id.x] = v[id.x] * 2u;
	}
}
`

const n = 1 << 20

func check(err error) {
	if err != nil {
		fmt.Println("FAIL:", err)
		os.Exit(1)
	}
}

func main() {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		fmt.Println("skip: the browser has no WebGPU")
		os.Exit(3)
	}
	adapter, err := instance.RequestAdapter(&wgpu.RequestAdapterOptions{PowerPreference: wgpu.PowerPreferenceHighPerformance})
	check(err)
	device, err := adapter.RequestDevice(nil)
	check(err)
	queue := device.GetQueue()

	module, err := device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		Label:          "double",
		WGSLDescriptor: &wgpu.ShaderModuleWGSLDescriptor{Code: shader},
	})
	check(err)

	data := make([]uint32, n)
	for i := range data {
		data[i] = uint32(i)
	}
	size := uint64(4 * n)
	storage, err := device.CreateBufferInit(&wgpu.BufferInitDescriptor{
		Label:    "storage",
		Contents: wgpu.ToBytes(data),
		Usage:    wgpu.BufferUsageStorage | wgpu.BufferUsageCopySrc | wgpu.BufferUsageCopyDst,
	})
	check(err)
	staging, err := device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "staging",
		Size:  size,
		Usage: wgpu.BufferUsageMapRead | wgpu.BufferUsageCopyDst,
	})
	check(err)
	pipeline, err := device.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{
		Compute: wgpu.ProgrammableStageDescriptor{Module: module, EntryPoint: "main"},
	})
	check(err)
	layout := pipeline.GetBindGroupLayout(0)
	group, err := device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Layout:  layout,
		Entries: []wgpu.BindGroupEntry{{Binding: 0, Buffer: storage, Size: wgpu.WholeSize}},
	})
	check(err)

	round := func(want func(i int) uint32) {
		encoder, err := device.CreateCommandEncoder(nil)
		check(err)
		pass := encoder.BeginComputePass(nil)
		pass.SetPipeline(pipeline)
		pass.SetBindGroup(0, group, nil)
		pass.DispatchWorkgroups(n/64, 1, 1)
		pass.End()
		pass.Release()
		check(encoder.CopyBufferToBuffer(storage, 0, staging, 0, size))
		cmd, err := encoder.Finish(nil)
		check(err)
		queue.Submit(cmd)
		cmd.Release()
		encoder.Release()

		var status wgpu.BufferMapAsyncStatus
		check(staging.MapAsync(wgpu.MapModeRead, 0, size, func(s wgpu.BufferMapAsyncStatus) { status = s }))
		if status != wgpu.BufferMapAsyncStatusSuccess {
			check(fmt.Errorf("map status %v", status))
		}
		got := wgpu.FromBytes[uint32](staging.GetMappedRange(0, uint(size)))
		check(staging.Unmap())
		if len(got) != n {
			check(fmt.Errorf("read %d values, want %d", len(got), n))
		}
		for i, v := range got {
			if v != want(i) {
				check(fmt.Errorf("value %d is %d, want %d", i, v, want(i)))
			}
		}
	}

	round(func(i int) uint32 { return uint32(2 * i) })
	fmt.Println("ok: compute doubled", n, "values")

	for i := range data {
		data[i] = uint32(3 * i)
	}
	check(queue.WriteBuffer(storage, 0, wgpu.ToBytes(data)))
	round(func(i int) uint32 { return uint32(6 * i) })
	fmt.Println("ok: WriteBuffer then compute,", n, "values")

	done := make(chan wgpu.QueueWorkDoneStatus, 1)
	queue.OnSubmittedWorkDone(func(s wgpu.QueueWorkDoneStatus) { done <- s })
	if s := <-done; s != wgpu.QueueWorkDoneStatusSuccess {
		check(fmt.Errorf("work done status %v", s))
	}
	fmt.Println("ok: OnSubmittedWorkDone")
}
