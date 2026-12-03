package wgpu

// The WebGPU objects. Each holds the handle of a JavaScript object that
// the page keeps (web/wgpu in app.mjs). Release frees the handle.

type Instance struct{}

type Adapter struct{ h int32 }

type Device struct{ h int32 }

type Queue struct{ h int32 }

type Buffer struct {
	h    int32
	size uint64
}

type ShaderModule struct{ h int32 }

type BindGroupLayout struct{ h int32 }

type BindGroup struct{ h int32 }

type PipelineLayout struct{ h int32 }

type ComputePipeline struct{ h int32 }

type RenderPipeline struct{ h int32 }

type CommandEncoder struct{ h int32 }

type CommandBuffer struct{ h int32 }

type ComputePassEncoder struct{ h int32 }

type RenderPassEncoder struct{ h int32 }

type Surface struct{ h int32 }

type Texture struct{ h int32 }

type TextureView struct{ h int32 }

type Sampler struct{ h int32 }
