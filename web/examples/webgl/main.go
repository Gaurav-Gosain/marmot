//go:build marmot_web

// A spinning triangle with WebGL 2 (package webgl). Build it with
//
//	marmot build -target web ./web/examples/webgl
//
// and serve the web directory.
package main

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

const vs = `#version 300 es
in vec2 pos;
in vec3 rgb;
uniform float angle;
uniform float aspect;
out vec3 color;
void main() {
	float c = cos(angle), s = sin(angle);
	gl_Position = vec4((c * pos.x - s * pos.y) / aspect, s * pos.x + c * pos.y, 0.0, 1.0);
	color = rgb;
}
`

const fs = `#version 300 es
precision mediump float;
in vec3 color;
out vec4 frag;
void main() { frag = vec4(color, 1.0); }
`

func compile(gl webgl.Context, kind uint32, src string) (webgl.Shader, error) {
	s := gl.CreateShader(kind)
	gl.ShaderSource(s, src)
	gl.CompileShader(s)
	if gl.GetShaderParameter(s, webgl.COMPILE_STATUS) != 1 {
		return s, fmt.Errorf("compile: %s", gl.GetShaderInfoLog(s))
	}
	return s, nil
}

func run() error {
	gl, err := webgl.GetContext("canvas")
	if err != nil {
		return err
	}
	p := gl.CreateProgram()
	for _, sh := range []struct {
		kind uint32
		src  string
	}{{webgl.VERTEX_SHADER, vs}, {webgl.FRAGMENT_SHADER, fs}} {
		s, err := compile(gl, sh.kind, sh.src)
		if err != nil {
			return err
		}
		gl.AttachShader(p, s)
	}
	gl.LinkProgram(p)
	if gl.GetProgramParameter(p, webgl.LINK_STATUS) != 1 {
		return fmt.Errorf("link: %s", gl.GetProgramInfoLog(p))
	}
	gl.UseProgram(p)

	// x, y, r, g, b for each corner.
	verts := []float32{
		0, 0.8, 1, 0.3, 0.2,
		-0.7, -0.5, 0.2, 0.8, 0.3,
		0.7, -0.5, 0.2, 0.4, 1,
	}
	gl.BindVertexArray(gl.CreateVertexArray())
	gl.BindBuffer(webgl.ARRAY_BUFFER, gl.CreateBuffer())
	gl.BufferData(webgl.ARRAY_BUFFER, floatBytes(verts), webgl.STATIC_DRAW)
	pos, rgb := uint32(gl.GetAttribLocation(p, "pos")), uint32(gl.GetAttribLocation(p, "rgb"))
	gl.EnableVertexAttribArray(pos)
	gl.VertexAttribPointer(pos, 2, webgl.FLOAT, false, 20, 0)
	gl.EnableVertexAttribArray(rgb)
	gl.VertexAttribPointer(rgb, 3, webgl.FLOAT, false, 20, 8)
	angle := gl.GetUniformLocation(p, "angle")
	aspect := gl.GetUniformLocation(p, "aspect")

	web.OnFrame(func(t float64) {
		w, h, _ := web.CanvasSize("")
		gl.Viewport(0, 0, int32(w), int32(h))
		gl.ClearColor(0.07, 0.07, 0.1, 1)
		gl.Clear(webgl.COLOR_BUFFER_BIT)
		gl.Uniform1f(angle, float32(t/1000))
		gl.Uniform1f(aspect, float32(w)/float32(max(h, 1)))
		gl.DrawArrays(webgl.TRIANGLES, 0, 3)
	})
	return nil
}

func floatBytes(f []float32) []byte {
	b := make([]byte, 4*len(f))
	for i, v := range f {
		u := math.Float32bits(v)
		b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	return b
}

func main() {
	if err := run(); err != nil {
		fmt.Println("webgl:", err)
	}
}
