//go:build marmot_web

// The WebGL test of -target web (tests/wasm/web/run.sh): package webgl,
// which is generated from WebGL's Web IDL. Compile and link shaders (an
// any result and a string result), upload a triangle ([]byte and
// []float32 arguments), draw it in red and read the center pixel back
// with ReadPixels (a slice that JavaScript fills).
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"

	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

const vs = `#version 300 es
in vec2 pos;
void main() { gl_Position = vec4(pos, 0.0, 1.0); }
`

const fs = `#version 300 es
precision mediump float;
uniform vec4 color;
out vec4 frag;
void main() { frag = color; }
`

func fail(format string, a ...any) {
	fmt.Printf("FAIL: "+format+"\n", a...)
	os.Exit(1)
}

func shader(gl webgl.Context, kind uint32, src string) webgl.Shader {
	s := gl.CreateShader(kind)
	gl.ShaderSource(s, src)
	gl.CompileShader(s)
	if gl.GetShaderParameter(s, webgl.COMPILE_STATUS) != 1 {
		fail("compile: %s", gl.GetShaderInfoLog(s))
	}
	return s
}

func main() {
	gl, err := webgl.GetContext("canvas")
	if err != nil {
		fail("%v", err)
	}
	p := gl.CreateProgram()
	gl.AttachShader(p, shader(gl, webgl.VERTEX_SHADER, vs))
	gl.AttachShader(p, shader(gl, webgl.FRAGMENT_SHADER, fs))
	gl.LinkProgram(p)
	if gl.GetProgramParameter(p, webgl.LINK_STATUS) != 1 {
		fail("link: %s", gl.GetProgramInfoLog(p))
	}
	if log := gl.GetProgramInfoLog(p); log != "" {
		fmt.Println("link log:", log)
	}
	fmt.Println("ok: shaders, drawing buffer", gl.DrawingBufferWidth(), "x", gl.DrawingBufferHeight())

	verts := []float32{-1, -1, 1, -1, 0, 1}
	b := make([]byte, 4*len(verts))
	for i, v := range verts {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(v))
	}
	buf := gl.CreateBuffer()
	gl.BindBuffer(webgl.ARRAY_BUFFER, buf)
	gl.BufferData(webgl.ARRAY_BUFFER, b, webgl.STATIC_DRAW)
	vao := gl.CreateVertexArray()
	gl.BindVertexArray(vao)
	loc := uint32(gl.GetAttribLocation(p, "pos"))
	gl.EnableVertexAttribArray(loc)
	gl.VertexAttribPointer(loc, 2, webgl.FLOAT, false, 0, 0)

	gl.Viewport(0, 0, gl.DrawingBufferWidth(), gl.DrawingBufferHeight())
	gl.ClearColor(0, 0, 1, 1)
	gl.Clear(webgl.COLOR_BUFFER_BIT)
	gl.UseProgram(p)
	color := gl.GetUniformLocation(p, "color")
	gl.Uniform4fv(color, []float32{1, 0, 0, 1})
	color.Release()
	gl.DrawArrays(webgl.TRIANGLES, 0, 3)
	if e := gl.GetError(); e != webgl.NO_ERROR {
		fail("GL error %#x", e)
	}
	fmt.Println("ok: drew")

	px := make([]byte, 8)
	w, h := gl.DrawingBufferWidth(), gl.DrawingBufferHeight()
	gl.ReadPixels(w/2, h/2, 1, 1, webgl.RGBA, webgl.UNSIGNED_BYTE, px[:4])
	gl.ReadPixels(1, h-2, 1, 1, webgl.RGBA, webgl.UNSIGNED_BYTE, px[4:])
	if [4]byte(px[:4]) != [4]byte{255, 0, 0, 255} || [4]byte(px[4:]) != [4]byte{0, 0, 255, 255} {
		fail("pixels: center %v (want red), corner %v (want blue)", px[:4], px[4:])
	}
	fmt.Println("ok: pixels", px[:4], px[4:])
}
