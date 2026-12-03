//go:build marmot_web && wasip1

package wgpu

import (
	"errors"
	"math"
	"unsafe"

	"github.com/Gaurav-Gosain/marmot/internal/hostcall"
	_ "github.com/Gaurav-Gosain/marmot/web" // the start and frame exports
)

// The host side of these imports is the wgpu object of app.mjs, which
// marmot build -target web writes. A handle is an index into its object
// table; 0 is no object.

//go:wasmimport wgpu release
func release(h int32)

//go:wasmimport wgpu available
func available() bool

//go:wasmimport wgpu request_adapter
func requestAdapter(power uint32, fallback bool) int32

//go:wasmimport wgpu adapter_request_device
func adapterRequestDevice(a int32, label string) int32

//go:wasmimport wgpu device_queue
func deviceQueue(d int32) int32

//go:wasmimport wgpu device_create_buffer
func deviceCreateBuffer(d int32, usage uint32, size uint64, mapped bool, label string) int32

//go:wasmimport wgpu device_create_buffer_init
func deviceCreateBufferInit(d int32, usage uint32, p unsafe.Pointer, n int32, label string) int32

//go:wasmimport wgpu device_create_shader_module
func deviceCreateShaderModule(d int32, code, label string) int32

//go:wasmimport wgpu device_create
func deviceCreate(d, kind int32, p unsafe.Pointer, n int32) int32

//go:wasmimport wgpu device_create_command_encoder
func deviceCreateCommandEncoder(d int32, label string) int32

//go:wasmimport wgpu pipeline_get_bind_group_layout
func pipelineGetBindGroupLayout(p int32, index uint32) int32

//go:wasmimport wgpu encoder_begin_compute_pass
func encoderBeginComputePass(e int32, label string) int32

//go:wasmimport wgpu encoder_begin_render_pass
func encoderBeginRenderPass(e int32, p unsafe.Pointer, n int32) int32

//go:wasmimport wgpu encoder_copy_buffer_to_buffer
func encoderCopyBufferToBuffer(e, src int32, srcOffset uint64, dst int32, dstOffset, size uint64)

//go:wasmimport wgpu encoder_finish
func encoderFinish(e int32, label string) int32

//go:wasmimport wgpu pass_set_pipeline
func passSetPipeline(pass, pipeline int32)

//go:wasmimport wgpu pass_set_bind_group
func passSetBindGroup(pass int32, index uint32, group int32, offsets unsafe.Pointer, n int32)

//go:wasmimport wgpu pass_dispatch
func passDispatch(pass int32, x, y, z uint32)

//go:wasmimport wgpu pass_draw
func passDraw(pass int32, vertices, instances, firstVertex, firstInstance uint32)

//go:wasmimport wgpu pass_set_vertex_buffer
func passSetVertexBuffer(pass int32, slot uint32, buffer int32, offset, size uint64)

//go:wasmimport wgpu pass_end
func passEnd(pass int32)

//go:wasmimport wgpu queue_submit
func queueSubmit(q int32, hs unsafe.Pointer, n int32)

//go:wasmimport wgpu queue_write_buffer
func queueWriteBuffer(q, buffer int32, offset uint64, p unsafe.Pointer, n int32)

//go:wasmimport wgpu queue_work_done
func queueWorkDone(q int32) int32

//go:wasmimport wgpu buffer_map_async
func bufferMapAsync(b int32, mode uint32, offset, size uint64) int32

//go:wasmimport wgpu buffer_read_mapped
func bufferReadMapped(b int32, offset uint64, p unsafe.Pointer, n int32) int32

//go:wasmimport wgpu buffer_unmap
func bufferUnmap(b int32)

//go:wasmimport wgpu buffer_destroy
func bufferDestroy(b int32)

//go:wasmimport wgpu canvas_context
func canvasContext(selector string) int32

//go:wasmimport wgpu context_configure
func contextConfigure(ctx, device int32, format, usage, alphaMode, width, height uint32)

//go:wasmimport wgpu context_current_texture
func contextCurrentTexture(ctx int32) int32

//go:wasmimport wgpu preferred_format
func preferredFormat() uint32

//go:wasmimport wgpu texture_create_view
func textureCreateView(t int32) int32

// The kinds of deviceCreate: the record that p holds.
const (
	kindBindGroupLayout = 1
	kindPipelineLayout  = 2
	kindBindGroup       = 3
	kindComputePipeline = 4
	kindRenderPipeline  = 5
)

var errNoObject = errors.New("wgpu: the browser returned no object")

// await waits for a host call that settles with an object and returns the
// object's handle.
func await(h int32) (int32, error) {
	st, b, err := hostcall.Await(nil, h)
	switch {
	case err != nil:
		return 0, errors.New("wgpu: " + err.Error())
	case st == hostcall.StatusError:
		return 0, errors.New("wgpu: " + string(b))
	case st == hostcall.StatusNone || len(b) < 4:
		return 0, errNoObject
	}
	return int32(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24), nil
}

// awaitDone waits for a host call that settles with no value.
func awaitDone(h int32) error {
	st, b, err := hostcall.Await(nil, h)
	switch {
	case err != nil:
		return errors.New("wgpu: " + err.Error())
	case st == hostcall.StatusError:
		return errors.New("wgpu: " + string(b))
	}
	return nil
}

// A record is a descriptor in the layout that app.mjs reads (class Rec):
// little-endian words, strings as a length and bytes.
type record struct{ b []byte }

func (r *record) u32(v uint32) {
	r.b = append(r.b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func (r *record) u64(v uint64) {
	r.u32(uint32(v))
	r.u32(uint32(v >> 32))
}

func (r *record) f64(v float64) { r.u64(math.Float64bits(v)) }

func (r *record) flag(v bool) {
	if v {
		r.u32(1)
	} else {
		r.u32(0)
	}
}

func (r *record) str(s string) {
	r.u32(uint32(len(s)))
	r.b = append(r.b, s...)
}

func (r *record) ptr() (unsafe.Pointer, int32) {
	if len(r.b) == 0 {
		return nil, 0
	}
	return unsafe.Pointer(&r.b[0]), int32(len(r.b))
}

func handle[T any](p *T, h func(*T) int32) uint32 {
	if p == nil {
		return 0
	}
	return uint32(h(p))
}

func bytesPtr(b []byte) unsafe.Pointer {
	if len(b) == 0 {
		return nil
	}
	return unsafe.Pointer(&b[0])
}

// ---- Instance and Adapter ----

// CreateInstance returns the browser's WebGPU. It returns nil when the
// browser has no WebGPU.
func CreateInstance(descriptor *InstanceDescriptor) *Instance {
	if !available() {
		return nil
	}
	return &Instance{}
}

func (g Instance) RequestAdapter(options *RequestAdapterOptions) (*Adapter, error) {
	var power uint32
	var fallback bool
	if options != nil {
		power, fallback = uint32(options.PowerPreference), options.ForceFallbackAdapter
	}
	h, err := await(requestAdapter(power, fallback))
	if err != nil {
		return nil, errors.New("wgpu: no WebGPU adapter is available")
	}
	return &Adapter{h}, nil
}

func (g Instance) EnumerateAdapters(options *RequestAdapterOptions) []*Adapter {
	a, err := g.RequestAdapter(options)
	if err != nil {
		return nil
	}
	return []*Adapter{a}
}

// CreateSurface returns the WebGPU context of the canvas that descriptor
// names (default: the first canvas of the page), or nil when there is no
// such canvas.
func (g Instance) CreateSurface(descriptor *SurfaceDescriptor) *Surface {
	sel := "canvas"
	if descriptor != nil && descriptor.Selector != "" {
		sel = descriptor.Selector
	}
	h := canvasContext(sel)
	if h == 0 {
		return nil
	}
	return &Surface{h}
}

func (g Instance) GenerateReport() any { return nil }

func (g Instance) Release() {}

func (g Adapter) RequestDevice(descriptor *DeviceDescriptor) (*Device, error) {
	var label string
	if descriptor != nil {
		label = descriptor.Label
	}
	h, err := await(adapterRequestDevice(g.h, label))
	if err != nil {
		return nil, errors.New("wgpu: no WebGPU device is available")
	}
	return &Device{h}, nil
}

func (g Adapter) Release() { release(g.h) }

// ---- Device ----

func (g Device) GetQueue() *Queue { return &Queue{deviceQueue(g.h)} }

func (g Device) CreateBuffer(descriptor *BufferDescriptor) (*Buffer, error) {
	h := deviceCreateBuffer(g.h, uint32(descriptor.Usage), descriptor.Size, descriptor.MappedAtCreation, descriptor.Label)
	if h == 0 {
		return nil, errNoObject
	}
	return &Buffer{h, descriptor.Size}, nil
}

func (g *Device) CreateBufferInit(descriptor *BufferInitDescriptor) (*Buffer, error) {
	c := descriptor.Contents
	h := deviceCreateBufferInit(g.h, uint32(descriptor.Usage), bytesPtr(c), int32(len(c)), descriptor.Label)
	if h == 0 {
		return nil, errNoObject
	}
	return &Buffer{h, uint64(len(c))}, nil
}

func (g Device) CreateShaderModule(desc *ShaderModuleDescriptor) (*ShaderModule, error) {
	if desc.WGSLDescriptor == nil {
		return nil, errors.New("wgpu: the browser takes WGSL shaders only")
	}
	h := deviceCreateShaderModule(g.h, desc.WGSLDescriptor.Code, desc.Label)
	if h == 0 {
		return nil, errNoObject
	}
	return &ShaderModule{h}, nil
}

func (g Device) create(kind int32, r *record) (int32, error) {
	p, n := r.ptr()
	h := deviceCreate(g.h, kind, p, n)
	if h == 0 {
		return 0, errNoObject
	}
	return h, nil
}

func (g Device) CreateBindGroupLayout(descriptor *BindGroupLayoutDescriptor) (*BindGroupLayout, error) {
	var r record
	r.str(descriptor.Label)
	r.u32(uint32(len(descriptor.Entries)))
	for _, e := range descriptor.Entries {
		if e.Sampler.Type != SamplerBindingTypeUndefined || e.Texture.SampleType != TextureSampleTypeUndefined || e.StorageTexture.Access != StorageTextureAccessUndefined {
			return nil, errors.New("wgpu: bind group layouts take buffer entries only, for now")
		}
		r.u32(e.Binding)
		r.u32(uint32(e.Visibility))
		r.u32(uint32(e.Buffer.Type))
		r.flag(e.Buffer.HasDynamicOffset)
		r.u64(e.Buffer.MinBindingSize)
	}
	h, err := g.create(kindBindGroupLayout, &r)
	if err != nil {
		return nil, err
	}
	return &BindGroupLayout{h}, nil
}

func (g Device) CreatePipelineLayout(descriptor *PipelineLayoutDescriptor) (*PipelineLayout, error) {
	var r record
	r.str(descriptor.Label)
	r.u32(uint32(len(descriptor.BindGroupLayouts)))
	for _, l := range descriptor.BindGroupLayouts {
		r.u32(handle(l, func(l *BindGroupLayout) int32 { return l.h }))
	}
	h, err := g.create(kindPipelineLayout, &r)
	if err != nil {
		return nil, err
	}
	return &PipelineLayout{h}, nil
}

func (g Device) CreateBindGroup(descriptor *BindGroupDescriptor) (*BindGroup, error) {
	var r record
	r.str(descriptor.Label)
	r.u32(handle(descriptor.Layout, func(l *BindGroupLayout) int32 { return l.h }))
	r.u32(uint32(len(descriptor.Entries)))
	for _, e := range descriptor.Entries {
		r.u32(e.Binding)
		switch {
		case e.Buffer != nil:
			r.u32(0)
			r.u32(uint32(e.Buffer.h))
		case e.Sampler != nil:
			r.u32(1)
			r.u32(uint32(e.Sampler.h))
		case e.TextureView != nil:
			r.u32(2)
			r.u32(uint32(e.TextureView.h))
		default:
			return nil, errors.New("wgpu: a bind group entry has no buffer, sampler or texture view")
		}
		r.u64(e.Offset)
		r.u64(e.Size)
	}
	h, err := g.create(kindBindGroup, &r)
	if err != nil {
		return nil, err
	}
	return &BindGroup{h}, nil
}

func (g Device) CreateComputePipeline(descriptor *ComputePipelineDescriptor) (*ComputePipeline, error) {
	var r record
	r.str(descriptor.Label)
	r.u32(handle(descriptor.Layout, func(l *PipelineLayout) int32 { return l.h }))
	r.u32(handle(descriptor.Compute.Module, func(m *ShaderModule) int32 { return m.h }))
	r.str(descriptor.Compute.EntryPoint)
	h, err := g.create(kindComputePipeline, &r)
	if err != nil {
		return nil, err
	}
	return &ComputePipeline{h}, nil
}

func (g Device) CreateRenderPipeline(descriptor *RenderPipelineDescriptor) (*RenderPipeline, error) {
	if descriptor.DepthStencil != nil {
		return nil, errors.New("wgpu: depth and stencil are not supported yet")
	}
	var r record
	r.str(descriptor.Label)
	r.u32(handle(descriptor.Layout, func(l *PipelineLayout) int32 { return l.h }))
	v := descriptor.Vertex
	r.u32(handle(v.Module, func(m *ShaderModule) int32 { return m.h }))
	r.str(v.EntryPoint)
	r.u32(uint32(len(v.Buffers)))
	for _, b := range v.Buffers {
		r.u64(b.ArrayStride)
		r.u32(uint32(b.StepMode))
		r.u32(uint32(len(b.Attributes)))
		for _, a := range b.Attributes {
			r.u32(uint32(a.Format))
			r.u64(a.Offset)
			r.u32(a.ShaderLocation)
		}
	}
	p := descriptor.Primitive
	r.u32(uint32(p.Topology))
	r.u32(uint32(p.StripIndexFormat))
	r.u32(uint32(p.FrontFace))
	r.u32(uint32(p.CullMode))
	m := descriptor.Multisample
	r.u32(m.Count)
	r.u32(m.Mask)
	r.flag(m.AlphaToCoverageEnabled)
	f := descriptor.Fragment
	r.flag(f != nil)
	if f != nil {
		r.u32(handle(f.Module, func(m *ShaderModule) int32 { return m.h }))
		r.str(f.EntryPoint)
		r.u32(uint32(len(f.Targets)))
		for _, t := range f.Targets {
			r.u32(uint32(t.Format))
			r.u32(uint32(t.WriteMask))
			r.flag(t.Blend != nil)
			if b := t.Blend; b != nil {
				for _, c := range []BlendComponent{b.Color, b.Alpha} {
					r.u32(uint32(c.Operation))
					r.u32(uint32(c.SrcFactor))
					r.u32(uint32(c.DstFactor))
				}
			}
		}
	}
	h, err := g.create(kindRenderPipeline, &r)
	if err != nil {
		return nil, err
	}
	return &RenderPipeline{h}, nil
}

func (g Device) CreateCommandEncoder(descriptor *CommandEncoderDescriptor) (*CommandEncoder, error) {
	var label string
	if descriptor != nil {
		label = descriptor.Label
	}
	h := deviceCreateCommandEncoder(g.h, label)
	if h == 0 {
		return nil, errNoObject
	}
	return &CommandEncoder{h}, nil
}

// Poll returns true: the browser runs the GPU work on its own.
func (g Device) Poll(wait bool, wrappedSubmissionIndex *WrappedSubmissionIndex) (queueEmpty bool) {
	return true
}

func (g Device) Release() { release(g.h) }

// ---- Queue ----

func (g Queue) Submit(commandBuffers ...*CommandBuffer) {
	var buf [8]int32
	hs := buf[:0]
	for _, c := range commandBuffers {
		hs = append(hs, c.h)
	}
	if len(hs) == 0 {
		queueSubmit(g.h, nil, 0)
		return
	}
	queueSubmit(g.h, unsafe.Pointer(&hs[0]), int32(len(hs)))
}

// WriteBuffer writes data to buffer at offset. The browser reads data from
// Go's memory during the call: there is no copy in JavaScript.
func (g Queue) WriteBuffer(buffer *Buffer, offset uint64, data []byte) (err error) {
	queueWriteBuffer(g.h, buffer.h, offset, bytesPtr(data), int32(len(data)))
	return nil
}

// OnSubmittedWorkDone waits until the GPU has done the work submitted so
// far, then calls callback.
func (g Queue) OnSubmittedWorkDone(callback QueueWorkDoneCallback) {
	st := QueueWorkDoneStatusSuccess
	if awaitDone(queueWorkDone(g.h)) != nil {
		st = QueueWorkDoneStatusError
	}
	if callback != nil {
		callback(st)
	}
}

func (g Queue) Release() { release(g.h) }

// ---- Buffer ----

// GetSize returns the size of the buffer in bytes.
func (g Buffer) GetSize() uint64 { return g.size }

// MapAsync maps the buffer and calls callback with the result. In the
// browser it waits for the mapping before it returns.
func (g Buffer) MapAsync(mode MapMode, offset uint64, size uint64, callback BufferMapCallback) (err error) {
	st := BufferMapAsyncStatusSuccess
	if err = awaitDone(bufferMapAsync(g.h, uint32(mode), offset, size)); err != nil {
		st = BufferMapAsyncStatusValidationError
	}
	if callback != nil {
		callback(st)
	}
	return err
}

// GetMappedRange returns a copy of the mapped range of the buffer. Writes
// to it do not reach the buffer: use Queue.WriteBuffer.
func (g Buffer) GetMappedRange(offset, size uint) []byte {
	if size == WholeMapSize {
		size = uint(g.size) - offset
	}
	b := make([]byte, size)
	if bufferReadMapped(g.h, uint64(offset), bytesPtr(b), int32(size)) < 0 {
		return nil
	}
	return b
}

func (g Buffer) Unmap() (err error) {
	bufferUnmap(g.h)
	return nil
}

func (g Buffer) Destroy() { bufferDestroy(g.h) }

func (g Buffer) Release() { release(g.h) }

// ---- Shader modules, layouts, bind groups, pipelines ----

func (g ShaderModule) Release() { release(g.h) }

func (g BindGroupLayout) Release() { release(g.h) }

func (g BindGroup) Release() { release(g.h) }

func (g PipelineLayout) Release() { release(g.h) }

func (g ComputePipeline) GetBindGroupLayout(groupIndex uint32) *BindGroupLayout {
	return &BindGroupLayout{pipelineGetBindGroupLayout(g.h, groupIndex)}
}

func (g ComputePipeline) Release() { release(g.h) }

func (g RenderPipeline) GetBindGroupLayout(groupIndex uint32) *BindGroupLayout {
	return &BindGroupLayout{pipelineGetBindGroupLayout(g.h, groupIndex)}
}

func (g RenderPipeline) Release() { release(g.h) }

// ---- Command encoding ----

func (g CommandEncoder) BeginComputePass(descriptor *ComputePassDescriptor) *ComputePassEncoder {
	var label string
	if descriptor != nil {
		label = descriptor.Label
	}
	return &ComputePassEncoder{encoderBeginComputePass(g.h, label)}
}

func (g CommandEncoder) BeginRenderPass(descriptor *RenderPassDescriptor) *RenderPassEncoder {
	if descriptor.DepthStencilAttachment != nil {
		panic("wgpu: depth and stencil attachments are not supported yet")
	}
	var r record
	r.str(descriptor.Label)
	r.u32(uint32(len(descriptor.ColorAttachments)))
	for _, a := range descriptor.ColorAttachments {
		r.u32(handle(a.View, func(v *TextureView) int32 { return v.h }))
		r.u32(handle(a.ResolveTarget, func(v *TextureView) int32 { return v.h }))
		r.u32(uint32(a.LoadOp))
		r.u32(uint32(a.StoreOp))
		r.f64(a.ClearValue.R)
		r.f64(a.ClearValue.G)
		r.f64(a.ClearValue.B)
		r.f64(a.ClearValue.A)
	}
	p, n := r.ptr()
	return &RenderPassEncoder{encoderBeginRenderPass(g.h, p, n)}
}

func (g CommandEncoder) CopyBufferToBuffer(source *Buffer, sourceOffset uint64, destination *Buffer, destinationOffset uint64, size uint64) (err error) {
	encoderCopyBufferToBuffer(g.h, source.h, sourceOffset, destination.h, destinationOffset, size)
	return nil
}

func (g CommandEncoder) Finish(descriptor *CommandBufferDescriptor) (*CommandBuffer, error) {
	var label string
	if descriptor != nil {
		label = descriptor.Label
	}
	h := encoderFinish(g.h, label)
	if h == 0 {
		return nil, errNoObject
	}
	return &CommandBuffer{h}, nil
}

func (g CommandEncoder) Release() { release(g.h) }

func (g CommandBuffer) Release() { release(g.h) }

func setBindGroup(pass int32, index uint32, group *BindGroup, dynamicOffsets []uint32) {
	var p unsafe.Pointer
	if len(dynamicOffsets) > 0 {
		p = unsafe.Pointer(&dynamicOffsets[0])
	}
	passSetBindGroup(pass, index, group.h, p, int32(len(dynamicOffsets)))
}

func (g ComputePassEncoder) SetPipeline(pipeline *ComputePipeline) { passSetPipeline(g.h, pipeline.h) }

func (g ComputePassEncoder) SetBindGroup(index uint32, bindGroup *BindGroup, dynamicOffsets []uint32) {
	setBindGroup(g.h, index, bindGroup, dynamicOffsets)
}

func (g ComputePassEncoder) DispatchWorkgroups(workgroupCountX, workgroupCountY, workgroupCountZ uint32) {
	passDispatch(g.h, workgroupCountX, workgroupCountY, workgroupCountZ)
}

func (g ComputePassEncoder) End() { passEnd(g.h) }

func (g ComputePassEncoder) Release() { release(g.h) }

func (g RenderPassEncoder) SetPipeline(pipeline *RenderPipeline) { passSetPipeline(g.h, pipeline.h) }

func (g RenderPassEncoder) SetBindGroup(index uint32, bindGroup *BindGroup, dynamicOffsets []uint32) {
	setBindGroup(g.h, index, bindGroup, dynamicOffsets)
}

func (g RenderPassEncoder) SetVertexBuffer(slot uint32, vertexBuffer *Buffer, offset, size uint64) {
	passSetVertexBuffer(g.h, slot, vertexBuffer.h, offset, size)
}

func (g RenderPassEncoder) Draw(vertexCount, instanceCount, firstVertex, firstInstance uint32) {
	passDraw(g.h, vertexCount, instanceCount, firstVertex, firstInstance)
}

func (g RenderPassEncoder) End() error {
	passEnd(g.h)
	return nil
}

func (g RenderPassEncoder) Release() { release(g.h) }

// ---- Surface and textures ----

// GetCapabilities returns the browser's preferred canvas format first.
func (g Surface) GetCapabilities(adapter *Adapter) (ret SurfaceCapabilities) {
	pref := TextureFormat(preferredFormat())
	ret.Formats = []TextureFormat{pref}
	for _, f := range []TextureFormat{TextureFormatBGRA8Unorm, TextureFormatRGBA8Unorm, TextureFormatRGBA16Float} {
		if f != pref {
			ret.Formats = append(ret.Formats, f)
		}
	}
	ret.AlphaModes = []CompositeAlphaMode{CompositeAlphaModeOpaque, CompositeAlphaModePremultiplied}
	ret.PresentModes = []PresentMode{PresentModeFifo}
	return ret
}

func (g Surface) Configure(adapter *Adapter, device *Device, config *SurfaceConfiguration) {
	contextConfigure(g.h, device.h, uint32(config.Format), uint32(config.Usage), uint32(config.AlphaMode), config.Width, config.Height)
}

func (g Surface) GetCurrentTexture() (*Texture, error) {
	h := contextCurrentTexture(g.h)
	if h == 0 {
		return nil, errNoObject
	}
	return &Texture{h}, nil
}

// Present does nothing: the browser shows the frame when the frame
// function returns.
func (g Surface) Present() {}

func (g Surface) Release() { release(g.h) }

// CreateView returns a view of the whole texture (the descriptor is not
// used yet).
func (g Texture) CreateView(descriptor *TextureViewDescriptor) (*TextureView, error) {
	h := textureCreateView(g.h)
	if h == 0 {
		return nil, errNoObject
	}
	return &TextureView{h}, nil
}

func (g Texture) Release() { release(g.h) }

func (g TextureView) Release() { release(g.h) }

func (g Sampler) Release() { release(g.h) }
