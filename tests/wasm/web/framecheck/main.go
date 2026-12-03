//go:build marmot_web

// framecheck: the triangle example with a line of output for each step of
// its first frames (tests/wasm/web/run.sh debugging).
package main

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/wgpu"
)

const shader = `
struct Uniforms { angle: f32, aspect: f32 }
@group(0) @binding(0) var<uniform> u: Uniforms;

struct Out {
	@builtin(position) pos: vec4<f32>,
	@location(0) color: vec3<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> Out {
	var p = array<vec2<f32>, 3>(vec2(0.0, 0.7), vec2(-0.6, -0.45), vec2(0.6, -0.45));
	var c = array<vec3<f32>, 3>(vec3(1.0, 0.3, 0.2), vec3(0.2, 0.9, 0.4), vec3(0.2, 0.4, 1.0));
	let s = sin(u.angle);
	let k = cos(u.angle);
	let v = p[i];
	var o: Out;
	o.pos = vec4(vec2(v.x * k - v.y * s, v.x * s + v.y * k) * vec2(1.0 / u.aspect, 1.0), 0.0, 1.0);
	o.color = c[i];
	return o;
}

@fragment
fn fs_main(in: Out) -> @location(0) vec4<f32> {
	return vec4(in.color, 1.0);
}
`

func main() {
	if err := run(); err != nil {
		fmt.Println("triangle:", err)
		return
	}
	select {} // the frames run until the page closes
}

func run() error {
	instance := wgpu.CreateInstance(nil)
	if instance == nil {
		return fmt.Errorf("this browser has no WebGPU")
	}
	surface := instance.CreateSurface(nil)
	if surface == nil {
		return fmt.Errorf("the page has no canvas")
	}
	adapter, err := instance.RequestAdapter(nil)
	if err != nil {
		return err
	}
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		return err
	}
	queue := device.GetQueue()
	module, err := device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		WGSLDescriptor: &wgpu.ShaderModuleWGSLDescriptor{Code: shader},
	})
	if err != nil {
		return err
	}
	caps := surface.GetCapabilities(adapter)
	width, height, _ := web.CanvasSize("")
	config := &wgpu.SurfaceConfiguration{
		Usage:     wgpu.TextureUsageRenderAttachment,
		Format:    caps.Formats[0],
		Width:     uint32(width),
		Height:    uint32(height),
		AlphaMode: wgpu.CompositeAlphaModeOpaque,
	}
	surface.Configure(adapter, device, config)

	pipeline, err := device.CreateRenderPipeline(&wgpu.RenderPipelineDescriptor{
		Vertex:    wgpu.VertexState{Module: module, EntryPoint: "vs_main"},
		Primitive: wgpu.PrimitiveState{Topology: wgpu.PrimitiveTopologyTriangleList},
		Fragment: &wgpu.FragmentState{
			Module:     module,
			EntryPoint: "fs_main",
			Targets:    []wgpu.ColorTargetState{{Format: config.Format, Blend: &wgpu.BlendStateReplace, WriteMask: wgpu.ColorWriteMaskAll}},
		},
	})
	if err != nil {
		return err
	}
	uniforms, err := device.CreateBuffer(&wgpu.BufferDescriptor{
		Size:  16,
		Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst,
	})
	if err != nil {
		return err
	}
	group, err := device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Layout:  pipeline.GetBindGroupLayout(0),
		Entries: []wgpu.BindGroupEntry{{Binding: 0, Buffer: uniforms, Size: wgpu.WholeSize}},
	})
	if err != nil {
		return err
	}

	fmt.Println("config", config.Format, config.Width, config.Height, "formats", caps.Formats)
	n := 0
	u := make([]float32, 4)
	reported := false
	report := func(err error) {
		if !reported {
			fmt.Println("triangle:", err)
			reported = true
		}
	}
	web.OnFrame(func(t float64) {
		if w, h, ok := web.CanvasSize(""); ok && (uint32(w) != config.Width || uint32(h) != config.Height) {
			config.Width, config.Height = uint32(w), uint32(h)
			surface.Configure(adapter, device, config)
		}
		u[0] = float32(math.Mod(t/1000, 2*math.Pi))
		u[1] = float32(config.Width) / float32(config.Height)
		queue.WriteBuffer(uniforms, 0, wgpu.ToBytes(u))

		texture, err := surface.GetCurrentTexture()
		if err != nil {
			report(err)
			return
		}
		view, err := texture.CreateView(nil)
		if err != nil {
			report(err)
			return
		}
		defer view.Release()
		encoder, err := device.CreateCommandEncoder(nil)
		if err != nil {
			report(err)
			return
		}
		defer encoder.Release()
		pass := encoder.BeginRenderPass(&wgpu.RenderPassDescriptor{
			ColorAttachments: []wgpu.RenderPassColorAttachment{{
				View:       view,
				LoadOp:     wgpu.LoadOpClear,
				StoreOp:    wgpu.StoreOpStore,
				ClearValue: wgpu.Color{R: 0.07, G: 0.07, B: 0.09, A: 1},
			}},
		})
		pass.SetPipeline(pipeline)
		pass.SetBindGroup(0, group, nil)
		pass.Draw(3, 1, 0, 0)
		pass.End()
		pass.Release()
		cmd, err := encoder.Finish(nil)
		if err != nil {
			report(err)
			return
		}
		queue.Submit(cmd)
		cmd.Release()
		if n++; n <= 2 {
			fmt.Println("frame", n, "submitted at", t, "texture", texture, "view", view)
		}
	})
	return nil
}
