//go:build marmot_web && wasip1

package gpu

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

// platformDevice is the browser's WebGPU device, or nil when the browser
// has no adapter.
func platformDevice() *Device {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		return nil
	}
	adapter, err := instance.RequestAdapter(nil)
	if err != nil || adapter == nil {
		return nil
	}
	dev, err := adapter.RequestDevice(nil)
	if err != nil || dev == nil {
		return nil
	}
	return &Device{name: "webgpu", be: &webBackend{dev: dev, queue: dev.GetQueue(), pipes: map[pipeKey]webPipe{}}}
}

type pipeKey struct {
	info  *Info
	block Dim
}

// webPipe is a compute pipeline and the layout of its bind group.
type webPipe struct {
	pipe   *wgpu.ComputePipeline
	layout *wgpu.BindGroupLayout
}

// webBackend runs kernels as WebGPU compute shaders.
type webBackend struct {
	dev   *wgpu.Device
	queue *wgpu.Queue
	pipes map[pipeKey]webPipe
}

// pipeline returns the pipeline of info's shader for blocks of size b: the
// shader's block size is a constant, set in its text. The bind group
// layout comes from info: a layout from the shader ("auto") leaves out the
// bindings that the shader does not use, such as a slice of which the
// kernel only takes the length.
func (w *webBackend) pipeline(info *Info, b Dim) webPipe {
	k := pipeKey{info, b}
	if p, ok := w.pipes[k]; ok {
		return p
	}
	u := func(v uint32) string { return strconv.FormatUint(uint64(v), 10) + "u" }
	src := strings.NewReplacer("MGO_WX", u(b.X), "MGO_WY", u(b.Y), "MGO_WZ", u(b.Z)).Replace(info.WGSL)
	mod, err := w.dev.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: info.Name, WGSLDescriptor: &wgpu.ShaderModuleWGSLDescriptor{Code: src}})
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	var entries []wgpu.BindGroupLayoutEntry
	entry := func(binding int, t wgpu.BufferBindingType) {
		entries = append(entries, wgpu.BindGroupLayoutEntry{Binding: uint32(binding), Visibility: wgpu.ShaderStageCompute, Buffer: wgpu.BufferBindingLayout{Type: t}})
	}
	for _, p := range info.Params {
		switch {
		case p.Binding >= 0 && p.Written:
			entry(p.Binding, wgpu.BufferBindingTypeStorage)
		case p.Binding >= 0:
			entry(p.Binding, wgpu.BufferBindingTypeReadOnlyStorage)
		}
	}
	if info.Uniform >= 0 {
		entry(info.Uniform, wgpu.BufferBindingTypeUniform)
	}
	if info.Err >= 0 {
		entry(info.Err, wgpu.BufferBindingTypeStorage)
	}
	bl, err := w.dev.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{Label: info.Name, Entries: entries})
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	pl, err := w.dev.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{Label: info.Name, BindGroupLayouts: []*wgpu.BindGroupLayout{bl}})
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	p, err := w.dev.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{Label: info.Name, Layout: pl, Compute: wgpu.ProgrammableStageDescriptor{Module: mod, EntryPoint: "main"}})
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	w.pipes[k] = webPipe{p, bl}
	return w.pipes[k]
}

func (w *webBackend) launch(info *Info, fn any, grid Grid, block Block, args []any, run func(Thread)) <-chan struct{} {
	if info == nil || info.WGSL == "" {
		return cpuBackend{}.launch(info, fn, grid, block, args, run)
	}
	g, b := dims(grid, block)
	pipe := w.pipeline(info, b)
	type readback struct {
		buf, staging *wgpu.Buffer
		dst          []byte
	}
	var (
		entries []wgpu.BindGroupEntry
		reads   []readback
		bufs    []*wgpu.Buffer
	)
	buffer := func(size uint64, usage wgpu.BufferUsage) *wgpu.Buffer {
		size = max(4, (size+3)&^3)
		buf, err := w.dev.CreateBuffer(&wgpu.BufferDescriptor{Label: info.Name, Usage: usage, Size: size})
		if err != nil {
			panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
		}
		bufs = append(bufs, buf)
		return buf
	}
	uniform := make([]byte, info.UniformSize)
	if info.One >= 0 {
		binary.LittleEndian.PutUint32(uniform[info.One:], math.Float32bits(1))
	}
	for i, p := range info.Params {
		if p.Offset >= 0 {
			binary.LittleEndian.PutUint32(uniform[p.Offset:], word(args[i]))
		}
		if p.Binding < 0 {
			continue
		}
		data, _ := sliceBytes(args[i])
		if p.Len >= 0 {
			binary.LittleEndian.PutUint32(uniform[p.Len:], uint32(len(data)/4))
		}
		buf := buffer(uint64(len(data)), wgpu.BufferUsageStorage|wgpu.BufferUsageCopyDst|wgpu.BufferUsageCopySrc)
		if len(data) > 0 {
			w.queue.WriteBuffer(buf, 0, data)
		}
		entries = append(entries, wgpu.BindGroupEntry{Binding: uint32(p.Binding), Buffer: buf, Size: buf.GetSize()})
		if p.Written && len(data) > 0 {
			reads = append(reads, readback{buf: buf, dst: data})
		}
	}
	if info.Uniform >= 0 {
		buf := buffer(uint64(len(uniform)), wgpu.BufferUsageUniform|wgpu.BufferUsageCopyDst)
		w.queue.WriteBuffer(buf, 0, uniform)
		entries = append(entries, wgpu.BindGroupEntry{Binding: uint32(info.Uniform), Buffer: buf, Size: buf.GetSize()})
	}
	var errWord []byte
	if info.Err >= 0 {
		buf := buffer(4, wgpu.BufferUsageStorage|wgpu.BufferUsageCopyDst|wgpu.BufferUsageCopySrc)
		w.queue.WriteBuffer(buf, 0, make([]byte, 4))
		entries = append(entries, wgpu.BindGroupEntry{Binding: uint32(info.Err), Buffer: buf, Size: 4})
		errWord = make([]byte, 4)
		reads = append(reads, readback{buf: buf, dst: errWord})
	}
	group, err := w.dev.CreateBindGroup(&wgpu.BindGroupDescriptor{Label: info.Name, Layout: pipe.layout, Entries: entries})
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	enc, err := w.dev.CreateCommandEncoder(nil)
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	pass := enc.BeginComputePass(nil)
	pass.SetPipeline(pipe.pipe)
	pass.SetBindGroup(0, group, nil)
	pass.DispatchWorkgroups(g.X, g.Y, g.Z)
	pass.End()
	for i := range reads {
		r := &reads[i]
		r.staging = buffer(r.buf.GetSize(), wgpu.BufferUsageMapRead|wgpu.BufferUsageCopyDst)
		enc.CopyBufferToBuffer(r.buf, 0, r.staging, 0, r.staging.GetSize())
	}
	cmd, err := enc.Finish(nil)
	if err != nil {
		panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
	}
	w.queue.Submit(cmd)
	// MapAsync waits for the GPU in the browser's event loop. The launch
	// reads back here, before it returns.
	{
		for _, r := range reads {
			if err := r.staging.MapAsync(wgpu.MapModeRead, 0, r.staging.GetSize(), nil); err != nil {
				panic(fmt.Sprintf("gpu: kernel %s: %v", info.Name, err))
			}
			copy(r.dst, r.staging.GetMappedRange(0, uint(len(r.dst))))
			r.staging.Unmap()
		}
		for _, buf := range bufs {
			buf.Destroy()
			buf.Release()
		}
		group.Release()
		if errWord != nil {
			if k := binary.LittleEndian.Uint32(errWord); k > 0 {
				at := "?"
				if int(k) <= len(info.Pos) {
					at = info.Pos[k-1]
				}
				panic(fmt.Sprintf("gpu: kernel %s: index out of range or division by zero at %s", info.Name, at))
			}
		}
	}
	return closed
}
