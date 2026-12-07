//go:build marmot_web

// The drawing and the frame loop of Tumble; physics.go has the world.
package main

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

// ---- drawing ----

const discVS = `#version 300 es
in vec2 center;
in float radius;
in vec4 color;
uniform vec2 res;
out vec2 local;
out vec4 col;
const vec2 corners[6] = vec2[6](vec2(-1,-1), vec2(1,-1), vec2(1,1), vec2(-1,-1), vec2(1,1), vec2(-1,1));
void main() {
	vec2 c = corners[gl_VertexID];
	local = c * 1.15;
	col = color;
	vec2 p = center + c * radius * 1.15;
	gl_Position = vec4(p / res * 2.0 - 1.0, 0.0, 1.0) * vec4(1, -1, 1, 1);
}
`

const discFS = `#version 300 es
precision mediump float;
in vec2 local;
in vec4 col;
out vec4 frag;
void main() {
	float d = length(local);
	float a = clamp((1.0 - d) * 24.0, 0.0, 1.0);
	// a light from the top left, and a darker rim
	float shade = 0.82 + 0.3 * dot(normalize(vec3(local, sqrt(max(0.0, 1.0 - d * d)))), normalize(vec3(-0.4, -0.6, 0.7)));
	float rim = smoothstep(0.78, 0.98, d);
	vec3 c = col.rgb * shade * (1.0 - 0.35 * rim);
	// col.a above 1: a glow ring (hover)
	float glow = max(col.a - 1.0, 0.0) * smoothstep(1.15, 0.95, d) * smoothstep(0.85, 1.0, d);
	frag = vec4(c * a + vec3(1.0, 0.95, 0.8) * glow, max(a, glow));
}
`

const flatVS = `#version 300 es
in vec2 pos;
in vec4 color;
uniform vec2 res;
out vec4 col;
void main() {
	col = color;
	gl_Position = vec4(pos / res * 2.0 - 1.0, 0.0, 1.0) * vec4(1, -1, 1, 1);
}
`

const flatFS = `#version 300 es
precision mediump float;
in vec4 col;
out vec4 frag;
void main() { frag = col; }
`

type gfx struct {
	gl               webgl.Context
	disc, flat       webgl.Program
	discVAO, flatVAO webgl.VertexArrayObject
	discBuf, flatBuf webgl.Buffer
	discRes, flatRes webgl.UniformLocation
	discs, tris      []float32
	bytes            []byte
}

func compile(gl webgl.Context, vs, fs string) (webgl.Program, error) {
	p := gl.CreateProgram()
	for _, s := range []struct {
		kind uint32
		src  string
	}{{webgl.VERTEX_SHADER, vs}, {webgl.FRAGMENT_SHADER, fs}} {
		sh := gl.CreateShader(s.kind)
		gl.ShaderSource(sh, s.src)
		gl.CompileShader(sh)
		if gl.GetShaderParameter(sh, webgl.COMPILE_STATUS) != 1 {
			return p, fmt.Errorf("compile: %s", gl.GetShaderInfoLog(sh))
		}
		gl.AttachShader(p, sh)
	}
	gl.LinkProgram(p)
	if gl.GetProgramParameter(p, webgl.LINK_STATUS) != 1 {
		return p, fmt.Errorf("link: %s", gl.GetProgramInfoLog(p))
	}
	return p, nil
}

func setup(gl webgl.Context) (*gfx, error) {
	g := &gfx{gl: gl}
	var err error
	if g.disc, err = compile(gl, discVS, discFS); err != nil {
		return nil, err
	}
	if g.flat, err = compile(gl, flatVS, flatFS); err != nil {
		return nil, err
	}
	attr := func(p webgl.Program, name string, size int32, stride, off int64, divisor uint32) {
		loc := uint32(gl.GetAttribLocation(p, name))
		gl.EnableVertexAttribArray(loc)
		gl.VertexAttribPointer(loc, size, webgl.FLOAT, false, int32(stride), off)
		gl.VertexAttribDivisor(loc, divisor)
	}
	// a disc: x, y, radius, r, g, b, a (7 floats an instance)
	g.discVAO = gl.CreateVertexArray()
	gl.BindVertexArray(g.discVAO)
	g.discBuf = gl.CreateBuffer()
	gl.BindBuffer(webgl.ARRAY_BUFFER, g.discBuf)
	attr(g.disc, "center", 2, 28, 0, 1)
	attr(g.disc, "radius", 1, 28, 8, 1)
	attr(g.disc, "color", 4, 28, 12, 1)
	// a triangle corner: x, y, r, g, b, a (6 floats)
	g.flatVAO = gl.CreateVertexArray()
	gl.BindVertexArray(g.flatVAO)
	g.flatBuf = gl.CreateBuffer()
	gl.BindBuffer(webgl.ARRAY_BUFFER, g.flatBuf)
	attr(g.flat, "pos", 2, 24, 0, 0)
	attr(g.flat, "color", 4, 24, 8, 0)
	g.discRes = gl.GetUniformLocation(g.disc, "res")
	g.flatRes = gl.GetUniformLocation(g.flat, "res")
	gl.Enable(webgl.BLEND)
	gl.BlendFunc(webgl.SRC_ALPHA, webgl.ONE_MINUS_SRC_ALPHA)
	return g, nil
}

func (g *gfx) tri(x0, y0, x1, y1, x2, y2 float64, c [4]float32) {
	for _, p := range [3][2]float64{{x0, y0}, {x1, y1}, {x2, y2}} {
		g.tris = append(g.tris, float32(p[0]), float32(p[1]), c[0], c[1], c[2], c[3])
	}
}

func (g *gfx) quad(a, b, c, d [2]float64, col [4]float32) {
	g.tri(a[0], a[1], b[0], b[1], c[0], c[1], col)
	g.tri(a[0], a[1], c[0], c[1], d[0], d[1], col)
}

// segment: a band of width w from a to b
func (g *gfx) segment(ax, ay, bx, by, w float64, col [4]float32) {
	dx, dy := bx-ax, by-ay
	d := math.Hypot(dx, dy)
	if d < 1e-6 {
		return
	}
	nx, ny := -dy/d*w/2, dx/d*w/2
	g.quad([2]float64{ax + nx, ay + ny}, [2]float64{bx + nx, by + ny}, [2]float64{bx - nx, by - ny}, [2]float64{ax - nx, ay - ny}, col)
}

func (g *gfx) discAt(x, y, r float64, c [3]float32, a float32) {
	g.discs = append(g.discs, float32(x), float32(y), float32(r), c[0], c[1], c[2], a)
}

func (g *gfx) upload(buf webgl.Buffer, f []float32) {
	if cap(g.bytes) < 4*len(f) {
		g.bytes = make([]byte, 4*len(f), 8*len(f))
	}
	b := g.bytes[:4*len(f)]
	for i, v := range f {
		u := math.Float32bits(v)
		b[4*i], b[4*i+1], b[4*i+2], b[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	g.gl.BindBuffer(webgl.ARRAY_BUFFER, buf)
	g.gl.BufferData(webgl.ARRAY_BUFFER, b, webgl.DYNAMIC_DRAW)
}

func scale(c [3]float32, k float32) [3]float32 {
	return [3]float32{min(c[0]*k, 1), min(c[1]*k, 1), min(c[2]*k, 1)}
}

func (g *gfx) draw(wd *world, hover int) {
	gl := g.gl
	gl.Viewport(0, 0, int32(wd.w), int32(wd.h))
	gl.ClearColor(0.055, 0.07, 0.095, 1)
	gl.Clear(webgl.COLOR_BUFFER_BIT)
	g.tris, g.discs = g.tris[:0], g.discs[:0]
	// a faint grid
	step := wd.unit * 4
	gc := [4]float32{1, 1, 1, 0.035}
	for x := step; x < wd.w; x += step {
		g.segment(x, 0, x, wd.h, 1, gc)
	}
	for y := step; y < wd.h; y += step {
		g.segment(0, y, wd.w, y, 1, gc)
	}
	// the blasts: rings that grow and fade
	for _, r := range rings {
		rad := wd.unit * (2 + r.age*22)
		a := float32(0.85 * (1 - r.age))
		n := 40
		for i := range n {
			t0, t1 := 2*math.Pi*float64(i)/float64(n), 2*math.Pi*float64(i+1)/float64(n)
			g.segment(r.x+rad*math.Cos(t0), r.y+rad*math.Sin(t0), r.x+rad*math.Cos(t1), r.y+rad*math.Sin(t1), wd.unit*(0.5+0.4*(1-r.age)), [4]float32{1, 0.92, 0.7, a})
		}
	}
	for bi, b := range wd.bodies {
		c := b.color
		if bi == hover {
			c = scale(c, 1.25)
		}
		switch b.shape {
		case box:
			// the face through the corners of the grid, the particles at the edge as its rim
			p := func(i int) [2]float64 { q := wd.ps[b.first+i]; return [2]float64{q.x, q.y} }
			fc := scale(c, 0.85)
			face := [4]float32{fc[0], fc[1], fc[2], 1}
			ring := []int{0, 1, 2, 5, 8, 7, 6, 3}
			ctr := p(4)
			for i := range ring {
				a, bb := p(ring[i]), p(ring[(i+1)%len(ring)])
				g.tri(ctr[0], ctr[1], a[0], a[1], bb[0], bb[1], face)
			}
			for _, i := range ring {
				q := wd.ps[b.first+i]
				g.discAt(q.x, q.y, q.r*0.55/boxSpread, c, 1)
			}
		case chain:
			for i := b.first; i+1 < b.first+b.n; i++ {
				a, q := wd.ps[i], wd.ps[i+1]
				g.segment(a.x, a.y, q.x, q.y, a.r*0.7, [4]float32{c[0] * 0.7, c[1] * 0.7, c[2] * 0.7, 1})
			}
			for i := b.first; i < b.first+b.n; i++ {
				q := wd.ps[i]
				g.discAt(q.x, q.y, q.r, c, 1)
			}
		default:
			q := wd.ps[b.first]
			g.discAt(q.x, q.y, q.r, c, 1)
		}
		if bi == hover {
			for i := b.first; i < b.first+b.n; i++ {
				q := wd.ps[i]
				g.discAt(q.x, q.y, q.r*1.12, c, 1.9)
			}
		}
	}
	// the next body, where the pointer is
	if pointer.in && !grab.on {
		k := sizes[size] * wd.unit
		g.discAt(pointer.x, pointer.y, k, [3]float32{1, 1, 1}, 1.6)
	}
	if len(g.tris) > 0 {
		gl.UseProgram(g.flat)
		gl.BindVertexArray(g.flatVAO)
		g.upload(g.flatBuf, g.tris)
		gl.Uniform2f(g.flatRes, float32(wd.w), float32(wd.h))
		gl.DrawArrays(webgl.TRIANGLES, 0, int32(len(g.tris)/6))
	}
	if len(g.discs) > 0 {
		gl.UseProgram(g.disc)
		gl.BindVertexArray(g.discVAO)
		g.upload(g.discBuf, g.discs)
		gl.Uniform2f(g.discRes, float32(wd.w), float32(wd.h))
		gl.DrawArraysInstanced(webgl.TRIANGLES, 0, 6, int32(len(g.discs)/7))
	}
}

func main() {
	gl, err := webgl.GetContext("canvas")
	if err != nil {
		fmt.Println("tumble:", err)
		return
	}
	g, err := setup(gl)
	if err != nil {
		fmt.Println("tumble:", err)
		return
	}
	w, h, _ := web.FitCanvas("")
	wd := newWorld(float64(w), float64(h), rand.Uint64())
	fmt.Println("Tumble: drag a body to fling it, press on empty space to make one, right button or two fingers to blast")
	fmt.Println("keys: 1 ball, 2 box, 3 chain, wheel or +/- size, space pause, G gravity, B blast, R reset")
	frames, last, prev := 0, 0.0, -1.0
	web.OnFrame(func(t float64) {
		if w, h, ok := web.FitCanvas(""); ok && (float64(w) != wd.w || float64(h) != wd.h) {
			wd.resize(float64(w), float64(h))
		}
		wd.input()
		if prev >= 0 {
			wd.advance(t - prev)
		}
		prev = t
		hover := -1
		if pointer.in && !grab.on {
			hover = wd.at(pointer.x, pointer.y)
		} else if grab.on {
			hover = wd.ps[grab.p].body
		}
		g.draw(wd, hover)
		frames++
		if t-last > 5000 {
			if last > 0 {
				fmt.Printf("%d bodies, %d particles, %.0f frames a second\n", len(wd.bodies), len(wd.ps), float64(frames)*1000/(t-last))
			}
			frames, last = 0, t
		}
	})
}
