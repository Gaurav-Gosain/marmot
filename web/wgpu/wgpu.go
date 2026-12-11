// Package wgpu is WebGPU for Go programs that marmot builds for the browser
// (marmot build -target web). Its API follows github.com/cogentcore/webgpu,
// so a program written for that package builds here with a changed import
// path. Each call goes to the browser's WebGPU through one wasm import:
// objects are integer handles, and buffer data goes from Go memory to the
// browser without a JavaScript copy.
//
// This package has the subset that compute and render programs need:
// buffers, shader modules, bind groups with buffer entries, compute and
// render pipelines, command encoders, passes, the queue and the canvas
// surface. Samplers, textures as bindings, depth and stencil, and render
// bundles are not there yet.
//
// Web builds only: the package works in a program built with marmot build
// -target web. Serve the output directory (see package web). The browser
// must support WebGPU.
//
// # Differences from Go
//
// gc has no web target. The package builds for every target, so a program
// that imports it builds and runs its tests on the host. Outside a marmot
// web build, a function with an error result returns an error, and the
// other functions panic with "wgpu: needs marmot build -target web".
// Calls that wait for the browser, such as RequestAdapter and MapAsync,
// return when the result is there.
package wgpu

//go:generate go test -run TestHostStubs -update

import "unsafe"

const (
	// WholeSize is the size of a buffer binding or mapping that extends to
	// the end of the buffer.
	WholeSize = 0xffffffffffffffff
	// WholeMapSize is WholeSize for GetMappedRange.
	WholeMapSize = ^uint(0)
)

// Version is the version of the implementation (0 in the browser).
type Version uint32

// A Color is an RGBA color with components from 0 to 1.
type Color struct {
	R, G, B, A float64
}

var (
	ColorTransparent = Color{0, 0, 0, 0}
	ColorBlack       = Color{0, 0, 0, 1}
	ColorWhite       = Color{1, 1, 1, 1}
	ColorRed         = Color{1, 0, 0, 1}
	ColorGreen       = Color{0, 1, 0, 1}
	ColorBlue        = Color{0, 0, 1, 1}

	BlendComponentReplace = BlendComponent{
		SrcFactor: BlendFactorOne,
		DstFactor: BlendFactorZero,
		Operation: BlendOperationAdd,
	}
	BlendComponentOver = BlendComponent{
		SrcFactor: BlendFactorOne,
		DstFactor: BlendFactorOneMinusSrcAlpha,
		Operation: BlendOperationAdd,
	}
	BlendStateReplace = BlendState{
		Color: BlendComponentReplace,
		Alpha: BlendComponentReplace,
	}
	BlendStateAlphaBlending = BlendState{
		Color: BlendComponent{
			SrcFactor: BlendFactorSrcAlpha,
			DstFactor: BlendFactorOneMinusSrcAlpha,
			Operation: BlendOperationAdd,
		},
		Alpha: BlendComponentOver,
	}
)

type Extent3D struct {
	Width, Height, DepthOrArrayLayers uint32
}

type Origin3D struct {
	X, Y, Z uint32
}

type InstanceDescriptor struct{}

type RequestAdapterOptions struct {
	CompatibleSurface    *Surface
	PowerPreference      PowerPreference
	ForceFallbackAdapter bool
	BackendType          BackendType
}

type DeviceDescriptor struct {
	Label            string
	RequiredFeatures []FeatureName
}

// SurfaceDescriptor names the canvas that a Surface draws to.
type SurfaceDescriptor struct {
	// Selector is the CSS selector of the canvas element. The default is
	// "canvas", the first canvas of the page.
	Selector string
	Label    string
}

type SurfaceCapabilities struct {
	Formats      []TextureFormat
	PresentModes []PresentMode
	AlphaModes   []CompositeAlphaMode
}

type SurfaceConfiguration struct {
	Usage  TextureUsage
	Format TextureFormat
	// Width and Height set the canvas size in pixels. Zero keeps the size
	// that the page gives the canvas.
	Width       uint32
	Height      uint32
	PresentMode PresentMode
	AlphaMode   CompositeAlphaMode
	ViewFormats []TextureFormat
}

type ShaderModuleWGSLDescriptor struct {
	Code string
}

type ShaderModuleDescriptor struct {
	Label          string
	WGSLDescriptor *ShaderModuleWGSLDescriptor
}

type BufferDescriptor struct {
	Label            string
	Usage            BufferUsage
	Size             uint64
	MappedAtCreation bool
}

type BufferInitDescriptor struct {
	Label    string
	Contents []byte
	Usage    BufferUsage
}

type BufferBindingLayout struct {
	Type             BufferBindingType
	HasDynamicOffset bool
	MinBindingSize   uint64
}

type SamplerBindingLayout struct {
	Type SamplerBindingType
}

type TextureBindingLayout struct {
	SampleType    TextureSampleType
	ViewDimension TextureViewDimension
	Multisampled  bool
}

type StorageTextureBindingLayout struct {
	Access        StorageTextureAccess
	Format        TextureFormat
	ViewDimension TextureViewDimension
}

type BindGroupLayoutEntry struct {
	Binding        uint32
	Visibility     ShaderStage
	Buffer         BufferBindingLayout
	Sampler        SamplerBindingLayout
	Texture        TextureBindingLayout
	StorageTexture StorageTextureBindingLayout
}

type BindGroupLayoutDescriptor struct {
	Label   string
	Entries []BindGroupLayoutEntry
}

type BindGroupEntry struct {
	Binding     uint32
	Buffer      *Buffer
	Offset      uint64
	Size        uint64
	Sampler     *Sampler
	TextureView *TextureView
}

type BindGroupDescriptor struct {
	Label   string
	Layout  *BindGroupLayout
	Entries []BindGroupEntry
}

type PipelineLayoutDescriptor struct {
	Label            string
	BindGroupLayouts []*BindGroupLayout
}

type ProgrammableStageDescriptor struct {
	Module     *ShaderModule
	EntryPoint string
}

type ComputePipelineDescriptor struct {
	Label   string
	Layout  *PipelineLayout
	Compute ProgrammableStageDescriptor
}

type VertexAttribute struct {
	Format         VertexFormat
	Offset         uint64
	ShaderLocation uint32
}

type VertexBufferLayout struct {
	ArrayStride uint64
	StepMode    VertexStepMode
	Attributes  []VertexAttribute
}

type VertexState struct {
	Module     *ShaderModule
	EntryPoint string
	Buffers    []VertexBufferLayout
}

type PrimitiveState struct {
	Topology         PrimitiveTopology
	StripIndexFormat IndexFormat
	FrontFace        FrontFace
	CullMode         CullMode
}

type MultisampleState struct {
	Count                  uint32
	Mask                   uint32
	AlphaToCoverageEnabled bool
}

type BlendComponent struct {
	Operation BlendOperation
	SrcFactor BlendFactor
	DstFactor BlendFactor
}

type BlendState struct {
	Color BlendComponent
	Alpha BlendComponent
}

type ColorTargetState struct {
	Format    TextureFormat
	Blend     *BlendState
	WriteMask ColorWriteMask
}

type FragmentState struct {
	Module     *ShaderModule
	EntryPoint string
	Targets    []ColorTargetState
}

// DepthStencilState is not supported yet: a pipeline that sets it fails.
type DepthStencilState struct {
	Format TextureFormat
}

type RenderPipelineDescriptor struct {
	Label        string
	Layout       *PipelineLayout
	Vertex       VertexState
	Primitive    PrimitiveState
	DepthStencil *DepthStencilState
	Multisample  MultisampleState
	Fragment     *FragmentState
}

type CommandEncoderDescriptor struct {
	Label string
}

type CommandBufferDescriptor struct {
	Label string
}

type ComputePassDescriptor struct {
	Label string
}

type RenderPassColorAttachment struct {
	View          *TextureView
	ResolveTarget *TextureView
	LoadOp        LoadOp
	StoreOp       StoreOp
	ClearValue    Color
}

// RenderPassDepthStencilAttachment is not supported yet: a pass that sets
// it fails.
type RenderPassDepthStencilAttachment struct {
	View *TextureView
}

type RenderPassDescriptor struct {
	Label                  string
	ColorAttachments       []RenderPassColorAttachment
	DepthStencilAttachment *RenderPassDepthStencilAttachment
}

type TextureViewDescriptor struct {
	Label string
}

type WrappedSubmissionIndex struct{}

type BufferMapCallback func(BufferMapAsyncStatus)

type QueueWorkDoneCallback func(QueueWorkDoneStatus)

// FromBytes returns src as a slice of E, without a copy.
func FromBytes[E any](src []byte) []E {
	l := uintptr(len(src))
	if l == 0 {
		return nil
	}
	var zero E
	elmSize := unsafe.Sizeof(zero)
	if l%elmSize != 0 {
		panic("wgpu.FromBytes: the length is not a multiple of the element size")
	}
	return unsafe.Slice((*E)(unsafe.Pointer(&src[0])), l/elmSize)
}

// ToBytes returns src as bytes, without a copy.
func ToBytes[E any](src []E) []byte {
	l := uintptr(len(src))
	if l == 0 {
		return nil
	}
	elmSize := unsafe.Sizeof(src[0])
	return unsafe.Slice((*byte)(unsafe.Pointer(&src[0])), l*elmSize)
}

// SetLogLevel does nothing in the browser.
func SetLogLevel(level LogLevel) {}

// GetVersion returns 0 in the browser.
func GetVersion() Version { return 0 }
