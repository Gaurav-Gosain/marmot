//go:build marmot_web

// Tumble: a physics sandbox on a canvas (marmot build -target web, WebGL 2 and web.Events).
// Balls, wobbly boxes and chains fall onto pegs. Drag a body to fling it; press on empty
// space to make a body there, and drag before you let go to throw it. The right button (or a
// second finger) sets off a blast. The wheel sets the size of the next body.
// Keys: 1 ball, 2 box, 3 chain, space pauses, G turns gravity over, B blasts at the
// pointer, R starts again.
//
// Every body is particles that Verlet integration moves, held in shape by distance
// constraints: a box is a 3 by 3 grid of them, a chain a row of links. Collisions between
// particles use a grid of cells as wide as the largest particle.
package main

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/Gaurav-Gosain/marmot/web"
	"github.com/Gaurav-Gosain/marmot/web/webgl"
)

type particle struct {
	x, y, px, py float64 // the position now and one step ago (the velocity is the difference)
	r            float64
	static       bool // a peg: it never moves
	body         int
}

type link struct {
	a, b int
	rest float64
}

// shapes
const (
	ball = iota
	box
	chain
)

type body struct {
	shape  int
	first  int // its particles are first, first+1, ...
	n      int
	color  [3]float32
	static bool
}

type world struct {
	w, h    float64 // the canvas, in device pixels
	unit    float64 // the size of things: a fortieth of the short side of the canvas
	ps      []particle
	links   []link
	bodies  []body
	gravity float64 // 1 down, -1 up
	// the grid for collisions
	cell  float64
	gw    int
	heads []int32
	next  []int32
}

var palette = [][3]float32{
	{0.98, 0.45, 0.36}, {0.99, 0.75, 0.30}, {0.40, 0.82, 0.55}, {0.33, 0.68, 0.98},
	{0.70, 0.52, 0.98}, {0.98, 0.50, 0.75}, {0.35, 0.86, 0.86},
}

func (wd *world) add(x, y, r float64, static bool) int {
	wd.ps = append(wd.ps, particle{x: x, y: y, px: x, py: y, r: r, static: static, body: len(wd.bodies)})
	return len(wd.ps) - 1
}

func (wd *world) tie(a, b int) {
	p, q := wd.ps[a], wd.ps[b]
	wd.links = append(wd.links, link{a, b, math.Hypot(p.x-q.x, p.y-q.y)})
}

// spawn makes a body of shape s and size k (in units) at x, y moving by vx, vy a step
func (wd *world) spawn(s int, x, y, k, vx, vy float64) int {
	first := len(wd.ps)
	r := wd.unit * k
	switch s {
	case ball:
		wd.add(x, y, r, false)
	case box:
		g := r * 0.9 // the spacing of the 3 by 3 grid
		for j := -1; j <= 1; j++ {
			for i := -1; i <= 1; i++ {
				wd.add(x+float64(i)*g, y+float64(j)*g, g*0.55, false)
			}
		}
		for j := range 3 {
			for i := range 3 {
				a := first + 3*j + i
				for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {-1, 1}} {
					ii, jj := i+d[0], j+d[1]
					if ii >= 0 && ii < 3 && jj < 3 {
						wd.tie(a, first+3*jj+ii)
					}
				}
			}
		}
		// the long diagonals keep it from folding
		wd.tie(first, first+8)
		wd.tie(first+2, first+6)
	case chain:
		n := 9
		lr := r * 0.42
		for i := range n {
			wd.add(x+float64(i-n/2)*lr*2.1, y, lr, false)
			if i > 0 {
				wd.tie(first+i-1, first+i)
			}
		}
	}
	for i := first; i < len(wd.ps); i++ {
		wd.ps[i].px -= vx
		wd.ps[i].py -= vy
	}
	wd.bodies = append(wd.bodies, body{shape: s, first: first, n: len(wd.ps) - first, color: palette[rand.IntN(len(palette))]})
	return len(wd.bodies) - 1
}

const pegRows, pegCols = 3, 7

// pegAt is where peg k is: rows of pegs in the middle of the canvas, every other row moved
// half a gap
func (wd *world) pegAt(k int) (float64, float64) {
	i, j := k%pegCols, k/pegCols
	return wd.w * (float64(i) + 0.5 + 0.5*float64(j%2)) / float64(pegCols+1), wd.h * (0.45 + 0.13*float64(j))
}

// pegs adds the pegs. They are the first particles, and trim never removes them, so peg k
// stays particle k.
func (wd *world) pegs() {
	for k := range pegRows * pegCols {
		x, y := wd.pegAt(k)
		wd.add(x, y, wd.unit*0.55, true)
		wd.bodies = append(wd.bodies, body{shape: ball, first: len(wd.ps) - 1, n: 1, color: [3]float32{0.30, 0.34, 0.42}, static: true})
	}
}

const (
	substeps = 6
	iters    = 2
)

func (wd *world) step() {
	dt := 1.0 / 60 / substeps
	g := wd.gravity * wd.unit * 90 // units a second squared
	for range substeps {
		for i := range wd.ps {
			p := &wd.ps[i]
			if p.static {
				continue
			}
			vx, vy := (p.x-p.px)*0.999, (p.y-p.py)*0.999
			p.px, p.py = p.x, p.y
			p.x += vx
			p.y += vy + g*dt*dt
		}
		if grab.on {
			wd.pull()
		}
		for range iters {
			wd.solveLinks()
			wd.collide()
		}
		wd.walls()
	}
}

func (wd *world) solveLinks() {
	for _, l := range wd.links {
		a, b := &wd.ps[l.a], &wd.ps[l.b]
		dx, dy := b.x-a.x, b.y-a.y
		d := math.Hypot(dx, dy)
		if d < 1e-9 {
			continue
		}
		k := (d - l.rest) / d * 0.5
		a.x += dx * k
		a.y += dy * k
		b.x -= dx * k
		b.y -= dy * k
	}
}

func (wd *world) collide() {
	maxR := 1.0
	for _, p := range wd.ps {
		maxR = max(maxR, p.r)
	}
	wd.cell = 2 * maxR
	wd.gw = int(wd.w/wd.cell) + 3
	gh := int(wd.h/wd.cell) + 3
	if n := wd.gw * gh; len(wd.heads) < n {
		wd.heads = make([]int32, n)
	}
	heads := wd.heads[:wd.gw*gh]
	for i := range heads {
		heads[i] = -1
	}
	if len(wd.next) < len(wd.ps) {
		wd.next = make([]int32, len(wd.ps)+256)
	}
	cellOf := func(p *particle) (int, int) {
		cx := min(max(int(p.x/wd.cell)+1, 0), wd.gw-1)
		cy := min(max(int(p.y/wd.cell)+1, 0), gh-1)
		return cx, cy
	}
	for i := range wd.ps {
		cx, cy := cellOf(&wd.ps[i])
		c := cy*wd.gw + cx
		wd.next[i] = heads[c]
		heads[c] = int32(i)
	}
	for i := range wd.ps {
		a := &wd.ps[i]
		cx, cy := cellOf(a)
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || y < 0 || x >= wd.gw || y >= gh {
					continue
				}
				for j := heads[y*wd.gw+x]; j >= 0; j = wd.next[j] {
					if int(j) <= i {
						continue
					}
					b := &wd.ps[j]
					if a.body == b.body && !(a.static && b.static) {
						continue
					}
					ddx, ddy := b.x-a.x, b.y-a.y
					d2 := ddx*ddx + ddy*ddy
					rr := a.r + b.r
					if d2 >= rr*rr || d2 < 1e-12 {
						continue
					}
					d := math.Sqrt(d2)
					push := (rr - d) / d
					switch {
					case a.static && b.static:
					case a.static:
						b.x += ddx * push
						b.y += ddy * push
					case b.static:
						a.x -= ddx * push
						a.y -= ddy * push
					default:
						// the larger particle moves less
						wa := b.r * b.r / (a.r*a.r + b.r*b.r)
						a.x -= ddx * push * wa
						a.y -= ddy * push * wa
						b.x += ddx * push * (1 - wa)
						b.y += ddy * push * (1 - wa)
					}
				}
			}
		}
	}
}

// walls keeps the particles in the canvas; a particle on a wall loses some of its speed
// along it (friction) and bounces off it a little
func (wd *world) walls() {
	for i := range wd.ps {
		p := &wd.ps[i]
		if p.static {
			continue
		}
		vx, vy := p.x-p.px, p.y-p.py
		if p.x < p.r {
			p.x, p.px = p.r, p.r+vx*0.5
			p.py = p.y - vy*0.9
		} else if p.x > wd.w-p.r {
			p.x, p.px = wd.w-p.r, wd.w-p.r+vx*0.5
			p.py = p.y - vy*0.9
		}
		if p.y < p.r {
			p.y, p.py = p.r, p.r+vy*0.5
			p.px = p.x - vx*0.9
		} else if p.y > wd.h-p.r {
			p.y, p.py = wd.h-p.r, wd.h-p.r+vy*0.5
			p.px = p.x - vx*0.9
		}
	}
}

// blast pushes the particles near x, y away from it
func (wd *world) blast(x, y float64) {
	R := wd.unit * 9
	for i := range wd.ps {
		p := &wd.ps[i]
		if p.static {
			continue
		}
		dx, dy := p.x-x, p.y-y
		d := math.Hypot(dx, dy)
		if d > R || d < 1e-6 {
			continue
		}
		f := (1 - d/R) * wd.unit * 1.6
		p.px -= dx / d * f
		p.py -= dy / d * f
	}
	rings = append(rings, ring{x, y, 0})
}

// at returns the body under x, y, or -1
func (wd *world) at(x, y float64) int {
	best, bd := -1, math.Inf(1)
	for _, p := range wd.ps {
		if p.static {
			continue
		}
		d := math.Hypot(p.x-x, p.y-y) - p.r
		if d < bd && d < wd.unit*0.6 {
			best, bd = p.body, d
		}
	}
	return best
}

// the grab: the particle of the dragged body nearest the pointer follows the pointer
var grab struct {
	on     bool
	p      int
	tx, ty float64
}

func (wd *world) pull() {
	p := &wd.ps[grab.p]
	p.x += (grab.tx - p.x) * 0.3
	p.y += (grab.ty - p.y) * 0.3
}

func (wd *world) nearest(b int, x, y float64) int {
	bd := wd.bodies[b]
	best, bdist := bd.first, math.Inf(1)
	for i := bd.first; i < bd.first+bd.n; i++ {
		if d := math.Hypot(wd.ps[i].x-x, wd.ps[i].y-y); d < bdist {
			best, bdist = i, d
		}
	}
	return best
}

// trim drops the oldest moving bodies while there are too many particles
func (wd *world) trim(limit int) {
	for len(wd.ps) > limit {
		k := -1
		for i, b := range wd.bodies {
			if !b.static {
				k = i
				break
			}
		}
		if k < 0 {
			return
		}
		wd.remove(k)
	}
}

func (wd *world) remove(k int) {
	b := wd.bodies[k]
	wd.ps = append(wd.ps[:b.first], wd.ps[b.first+b.n:]...)
	links := wd.links[:0]
	for _, l := range wd.links {
		if l.a >= b.first && l.a < b.first+b.n {
			continue
		}
		if l.a >= b.first+b.n {
			l.a -= b.n
			l.b -= b.n
		}
		links = append(links, l)
	}
	wd.links = links
	wd.bodies = append(wd.bodies[:k], wd.bodies[k+1:]...)
	for i := range wd.bodies {
		if wd.bodies[i].first > b.first {
			wd.bodies[i].first -= b.n
		}
	}
	for i := range wd.ps {
		if wd.ps[i].body > k {
			wd.ps[i].body--
		}
	}
	if grab.on && grab.p >= b.first {
		grab.on = false
	}
}

type ring struct{ x, y, age float64 }

var rings []ring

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
				g.discAt(q.x, q.y, q.r, c, 1)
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

// ---- input and the frame loop ----

var (
	sizes   = []float64{0.8, 1.1, 1.5, 2, 2.7, 3.6}
	size    = 2
	shape   = ball
	paused  bool
	pointer struct {
		x, y, vx, vy float64
		in           bool
	}
	names = [...]string{"ball", "box", "chain"}
)

func (wd *world) input() {
	for _, e := range web.Events() {
		switch e.Kind {
		case web.PointerMove:
			pointer.vx, pointer.vy = e.X-pointer.x, e.Y-pointer.y
			pointer.x, pointer.y, pointer.in = e.X, e.Y, true
			grab.tx, grab.ty = e.X, e.Y
		case web.PointerDown:
			pointer.x, pointer.y, pointer.in = e.X, e.Y, true
			// a second finger, or the right button: a blast
			if e.Button == 2 || e.PointerType == "touch" && grab.on {
				wd.blast(e.X, e.Y)
				continue
			}
			b := wd.at(e.X, e.Y)
			if b < 0 {
				b = wd.spawn(shape, e.X, e.Y, sizes[size], 0, 0)
				wd.trim(2400)
				b = len(wd.bodies) - 1
			}
			grab.on, grab.p, grab.tx, grab.ty = true, wd.nearest(b, e.X, e.Y), e.X, e.Y
		case web.PointerUp, web.PointerCancel:
			grab.on = false
			if e.PointerType == "touch" {
				pointer.in = false
			}
		case web.Wheel:
			if e.DY < 0 {
				size = min(size+1, len(sizes)-1)
			} else if e.DY > 0 {
				size = max(size-1, 0)
			}
		case web.KeyDown:
			switch e.Key {
			case "1", "2", "3":
				shape = int(e.Key[0] - '1')
				fmt.Println("next body:", names[shape])
			case " ":
				paused = !paused
			case "g", "G":
				wd.gravity = -wd.gravity
			case "b", "B":
				wd.blast(pointer.x, pointer.y)
			case "r", "R":
				wd.reset()
			case "+", "=":
				size = min(size+1, len(sizes)-1)
			case "-":
				size = max(size-1, 0)
			}
		}
	}
}

func (wd *world) reset() {
	wd.ps, wd.links, wd.bodies, rings = wd.ps[:0], wd.links[:0], wd.bodies[:0], rings[:0]
	grab.on = false
	wd.gravity = 1
	wd.pegs()
	rain = 0
}

// rain: the bodies that fall in at the start, one every few frames
var rain int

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
	wd := &world{w: float64(w), h: float64(h), gravity: 1}
	wd.unit = math.Max(min(wd.w, wd.h)/40, 4)
	wd.reset()
	fmt.Println("Tumble: drag a body to fling it, press on empty space to make one, right button or two fingers to blast")
	fmt.Println("keys: 1 ball, 2 box, 3 chain, wheel or +/- size, space pause, G gravity, B blast, R reset")
	frames, last, tick := 0, 0.0, 0
	web.OnFrame(func(t float64) {
		if w, h, ok := web.FitCanvas(""); ok && (float64(w) != wd.w || float64(h) != wd.h) {
			wd.w, wd.h = float64(w), float64(h)
			for k := range pegRows * pegCols {
				p := &wd.ps[k]
				p.x, p.y = wd.pegAt(k)
				p.px, p.py = p.x, p.y
			}
		}
		wd.input()
		if tick++; rain < 26 && tick%5 == 0 {
			s := []int{ball, ball, box, ball, chain, box}[rain%6]
			wd.spawn(s, wd.w*(0.15+0.7*rand.Float64()), wd.unit*3, sizes[1+rand.IntN(3)], (rand.Float64()-0.5)*wd.unit*0.4, 0)
			rain++
		}
		if !paused {
			wd.step()
		}
		live := rings[:0]
		for _, r := range rings {
			if r.age += 1.0 / 30; r.age < 1 {
				live = append(live, r)
			}
		}
		rings = live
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
