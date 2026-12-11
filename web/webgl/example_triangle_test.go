package webgl_test

import (
	"fmt"
	"math"

	"github.com/Gaurav-Gosain/marmot/vec"
	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

const vertexShader = `#version 300 es
in vec2 pos;
uniform mat4 transform;
void main() { gl_Position = transform * vec4(pos, 0.0, 1.0); }
`

const fragmentShader = `#version 300 es
precision mediump float;
out vec4 color;
void main() { color = vec4(1.0, 0.5, 0.2, 1.0); }
`

// compile compiles one shader and returns its log when it fails.
func compile(gl webgl.Context, kind uint32, src string) (webgl.Shader, error) {
	s := gl.CreateShader(kind)
	gl.ShaderSource(s, src)
	gl.CompileShader(s)
	if gl.GetShaderParameter(s, webgl.COMPILE_STATUS) != 1 {
		return s, fmt.Errorf("compile: %s", gl.GetShaderInfoLog(s))
	}
	return s, nil
}

// A triangle that turns: compile and link two shaders, put the corners in a
// buffer, and set the rotation as a uniform matrix each frame. The matrix
// is a vec.Mat4, which has the column-major layout of a GLSL mat4.
func Example_triangle() {
	gl, err := webgl.GetContext("canvas")
	if err != nil {
		fmt.Println(err)
		return
	}
	prog := gl.CreateProgram()
	for kind, src := range map[uint32]string{webgl.VERTEX_SHADER: vertexShader, webgl.FRAGMENT_SHADER: fragmentShader} {
		s, err := compile(gl, kind, src)
		if err != nil {
			fmt.Println(err)
			return
		}
		gl.AttachShader(prog, s)
	}
	gl.LinkProgram(prog)
	if gl.GetProgramParameter(prog, webgl.LINK_STATUS) != 1 {
		fmt.Println("link:", gl.GetProgramInfoLog(prog))
		return
	}
	gl.UseProgram(prog)

	corners := []float32{0, 0.8, -0.7, -0.5, 0.7, -0.5}
	gl.BindVertexArray(gl.CreateVertexArray())
	gl.BindBuffer(webgl.ARRAY_BUFFER, gl.CreateBuffer())
	gl.BufferData(webgl.ARRAY_BUFFER, float32Bytes(corners), webgl.STATIC_DRAW)
	pos := uint32(gl.GetAttribLocation(prog, "pos"))
	gl.EnableVertexAttribArray(pos)
	gl.VertexAttribPointer(pos, 2, webgl.FLOAT, false, 8, 0)
	transform := gl.GetUniformLocation(prog, "transform")

	web.OnFrame(func(t float64) {
		w, h, _ := web.FitCanvas("")
		gl.Viewport(0, 0, int32(w), int32(h))
		gl.ClearColor(0.07, 0.07, 0.1, 1)
		gl.Clear(webgl.COLOR_BUFFER_BIT)
		m := vec.Mat4Rotate(float32(t/1000), vec.Vec3{0, 0, 1})
		gl.UniformMatrix4fv(transform, false, mat4Floats(&m))
		gl.DrawArrays(webgl.TRIANGLES, 0, 3)
	})
}

// float32Bytes is the bytes of f in the little-endian order of WebGL.
func float32Bytes(f []float32) []byte {
	b := make([]byte, 0, 4*len(f))
	for _, v := range f {
		u := math.Float32bits(v)
		b = append(b, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
	}
	return b
}

// mat4Floats is the 16 elements of m, column by column.
func mat4Floats(m *vec.Mat4) []float32 {
	f := make([]float32, 0, 16)
	for _, col := range m {
		f = append(f, col[:]...)
	}
	return f
}
