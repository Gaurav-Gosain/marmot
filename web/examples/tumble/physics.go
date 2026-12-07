// Tumble: a physics sandbox on a canvas (marmot build -target web, WebGL 2 and web.Events).
// Balls, wobbly boxes and chains fall onto pegs. Drag a body to fling it; press on empty
// space to make a body there, and drag before you let go to throw it. The right button (or a
// second finger) sets off a blast. The wheel sets the size of the next body.
// Keys: 1 ball, 2 box, 3 chain, space pauses, G turns gravity over, B blasts at the
// pointer, R starts again.
//
// Every body is particles that Verlet integration moves. A chain is a row of links held by
// distance constraints. A box is a 3 by 3 grid of particles held by shape matching: each
// iteration finds the rotation that best fits the grid to its rest shape and pulls the
// particles toward it, so a box can bend and wobble but never fold or turn inside out.
// Collisions between particles use a grid of cells as wide as the largest particle.
//
// The physics runs in fixed steps of 1/120 s whatever the frame rate, at most maxSteps a
// frame. A particle moves at most vmax units a substep, so nothing tunnels through a peg. A
// body that barely moves for half a second goes to sleep: it stops until something fast
// touches it, a blast reaches it, or the world changes (gravity, a resize, a removed body).
package main

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/Gaurav-Gosain/marmot/web"
)

type particle struct {
	x, y, px, py float64 // the position now and one substep ago (the velocity is the difference)
	ax, ay       float64 // where it was when its body last counted as moving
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
	rest   [][2]float64 // a box: where its particles sit, from its centre, at rest
	still  int          // steps since it last moved more than restMove
	asleep bool
}

type world struct {
	w, h    float64 // the canvas, in device pixels
	unit    float64 // the size of things: a fortieth of the short side of the canvas
	ps      []particle
	links   []link
	bodies  []body
	gravity float64 // 1 down, -1 up
	rng     *rand.Rand
	acc     float64 // seconds of physics not run yet
	steps   int     // steps run since the start
	rain    int     // the bodies that fell in at the start so far
	// the grid for collisions
	cell  float64
	gw    int
	heads []int32
	next  []int32
	wake  []int // a stack for wakeBody
}

const (
	stepDt     = 1.0 / 120 // seconds a step
	substeps   = 3
	iters      = 2
	maxSteps   = 8    // a frame runs at most this many steps, and drops the rest of a long pause
	vmax       = 0.4  // the most a particle moves in a substep, in units
	stiffness  = 0.8  // how hard shape matching pulls a box back to shape, an iteration
	restMove   = 0.05 // a body whose particles stay this close (units) to where they were is still
	wakeSpeed  = 0.02 // a particle faster than this wakes a sleeping body it touches
	friction   = 0.05 // the part of its speed a particle loses on a peg or a sleeping body, a contact
	bounceMin  = 0.02 // a particle slower than this (units a substep) does not bounce off a wall
	sleepSteps = 60   // still for this many steps (half a second): the body sleeps
)

var palette = [][3]float32{
	{0.98, 0.45, 0.36}, {0.99, 0.75, 0.30}, {0.40, 0.82, 0.55}, {0.33, 0.68, 0.98},
	{0.70, 0.52, 0.98}, {0.98, 0.50, 0.75}, {0.35, 0.86, 0.86},
}

func newWorld(w, h float64, seed uint64) *world {
	wd := &world{w: w, h: h, gravity: 1, rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))}
	wd.unit = math.Max(min(w, h)/40, 4)
	wd.reset()
	return wd
}

func (wd *world) add(x, y, r float64, static bool) int {
	wd.ps = append(wd.ps, particle{x: x, y: y, px: x, py: y, r: r, static: static, body: len(wd.bodies)})
	return len(wd.ps) - 1
}

func (wd *world) tie(a, b int) {
	p, q := wd.ps[a], wd.ps[b]
	wd.links = append(wd.links, link{a, b, math.Hypot(p.x-q.x, p.y-q.y)})
}

// boxSpread is the radius of a box particle over the spacing of the grid: above 1/sqrt(2),
// so the particles overlap and leave no hole in the box for a small particle to sit in
const boxSpread = 0.72

// spawn makes a body of shape s and size k (in units) at x, y moving by vx, vy a substep
func (wd *world) spawn(s int, x, y, k, vx, vy float64) int {
	first := len(wd.ps)
	r := wd.unit * k
	var rest [][2]float64
	switch s {
	case ball:
		wd.add(x, y, r, false)
	case box:
		g := r * 0.9 // the spacing of the 3 by 3 grid
		for j := -1; j <= 1; j++ {
			for i := -1; i <= 1; i++ {
				wd.add(x+float64(i)*g, y+float64(j)*g, g*boxSpread, false)
				rest = append(rest, [2]float64{float64(i) * g, float64(j) * g})
			}
		}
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
	wd.bodies = append(wd.bodies, body{shape: s, first: first, n: len(wd.ps) - first, rest: rest,
		color: palette[wd.rng.IntN(len(palette))]})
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

// fixed reports whether particle p does not move now: a peg, or a part of a sleeping body
func (wd *world) fixed(p *particle) bool {
	return p.static || wd.bodies[p.body].asleep
}

// step runs the physics for stepDt seconds
func (wd *world) step() {
	h := stepDt / substeps
	g := wd.gravity * wd.unit * 90 * h * h // the gravity is 90 units a second squared
	vm := vmax * wd.unit
	for range substeps {
		for i := range wd.ps {
			p := &wd.ps[i]
			if wd.fixed(p) {
				continue
			}
			vx, vy := (p.x-p.px)*0.999, (p.y-p.py)*0.999
			if v := math.Hypot(vx, vy); v > vm {
				vx, vy = vx*vm/v, vy*vm/v
			}
			p.px, p.py = p.x, p.y
			p.x += vx
			p.y += vy + g
		}
		if grab.on {
			wd.pull()
		}
		// shape matching runs last, so a pile cannot crush a box inside out
		for range iters {
			wd.solveLinks()
			wd.collide()
			wd.matchShapes()
		}
		wd.walls()
	}
	wd.settle()
	wd.steps++
}

func (wd *world) solveLinks() {
	for _, l := range wd.links {
		a, b := &wd.ps[l.a], &wd.ps[l.b]
		if wd.bodies[a.body].asleep {
			continue
		}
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

// matchShapes pulls the particles of each box toward its rest shape, turned by the rotation
// that fits the particles best. The particles weigh the same, so the pull moves neither the
// centre of the box nor its spin.
func (wd *world) matchShapes() {
	for bi := range wd.bodies {
		b := &wd.bodies[bi]
		if b.rest == nil || b.asleep {
			continue
		}
		ps := wd.ps[b.first : b.first+b.n]
		var cx, cy float64
		for _, p := range ps {
			cx += p.x
			cy += p.y
		}
		cx /= float64(len(ps))
		cy /= float64(len(ps))
		var c, s float64
		for i, p := range ps {
			qx, qy := b.rest[i][0], b.rest[i][1]
			dx, dy := p.x-cx, p.y-cy
			c += qx*dx + qy*dy
			s += qx*dy - qy*dx
		}
		n := math.Hypot(c, s)
		if n < 1e-12 {
			continue
		}
		c, s = c/n, s/n
		for i := range ps {
			qx, qy := b.rest[i][0], b.rest[i][1]
			ps[i].x += (cx + c*qx - s*qy - ps[i].x) * stiffness
			ps[i].y += (cy + s*qx + c*qy - ps[i].y) * stiffness
		}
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
					if a.body == b.body {
						continue
					}
					ddx, ddy := b.x-a.x, b.y-a.y
					d2 := ddx*ddx + ddy*ddy
					rr := a.r + b.r
					if d2 >= rr*rr {
						continue
					}
					if d2 < 1e-12 { // on top of each other: part them along x
						ddx, d2 = 1e-6, 1e-12
					}
					d := math.Sqrt(d2)
					push := (rr - d) / d
					fa, fb := wd.fixed(a), wd.fixed(b)
					switch {
					case fa && fb:
					case fa:
						if !a.static && speed(b) > wakeSpeed*wd.unit {
							wd.wakeBody(a.body)
						}
						b.x += ddx * push
						b.y += ddy * push
						wd.rub(b)
					case fb:
						if !b.static && speed(a) > wakeSpeed*wd.unit {
							wd.wakeBody(b.body)
						}
						a.x -= ddx * push
						a.y -= ddy * push
						wd.rub(a)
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

// rub slows a particle that touches a peg or a sleeping body: the friction of the contact.
// Without it a chain hung over a peg, balanced, would creep off it for a long time.
func (wd *world) rub(p *particle) {
	p.px += (p.x - p.px) * friction
	p.py += (p.y - p.py) * friction
}

func speed(p *particle) float64 { return math.Hypot(p.x-p.px, p.y-p.py) }

// walls keeps the particles in the canvas; a particle on a wall loses some of its speed
// along it (friction) and bounces off it a little
func (wd *world) walls() {
	for i := range wd.ps {
		p := &wd.ps[i]
		if wd.fixed(p) {
			continue
		}
		vx, vy := p.x-p.px, p.y-p.py
		r := min(p.r, wd.w/2, wd.h/2)
		if p.x < r {
			p.x, p.px = r, r+wd.bounce(vx)
			p.py = p.y - vy*0.9
		} else if p.x > wd.w-r {
			p.x, p.px = wd.w-r, wd.w-r+wd.bounce(vx)
			p.py = p.y - vy*0.9
		}
		if p.y < r {
			p.y, p.py = r, r+wd.bounce(vy)
			p.px = p.x - vx*0.9
		} else if p.y > wd.h-r {
			p.y, p.py = wd.h-r, wd.h-r+wd.bounce(vy)
			p.px = p.x - vx*0.9
		}
	}
}

// bounce is the speed a particle that hits a wall at speed v keeps, the other way: half of
// it, or none when it is slow. A particle that rests on a wall, pressed into it by gravity or
// by its neighbours, then stays still instead of bouncing in place.
func (wd *world) bounce(v float64) float64 {
	if math.Abs(v) < bounceMin*wd.unit {
		return 0
	}
	return v * 0.5
}

// settle puts a body to sleep when no particle of it has moved more than restMove from
// where it was sleepSteps steps ago. A body that jitters in place (a ball wedged between a
// wall and a sleeping box) sleeps too.
func (wd *world) settle() {
	for bi := range wd.bodies {
		b := &wd.bodies[bi]
		if b.static || b.asleep {
			continue
		}
		moved := b.still == 0 || grab.on && wd.ps[grab.p].body == bi
		for i := b.first; i < b.first+b.n && !moved; i++ {
			p := &wd.ps[i]
			moved = math.Hypot(p.x-p.ax, p.y-p.ay) > restMove*wd.unit
		}
		if moved {
			for i := b.first; i < b.first+b.n; i++ {
				p := &wd.ps[i]
				p.ax, p.ay = p.x, p.y
			}
			b.still = 1
			continue
		}
		if b.still++; b.still > sleepSteps {
			b.asleep = true
			for i := b.first; i < b.first+b.n; i++ {
				p := &wd.ps[i]
				p.px, p.py = p.x, p.y
			}
		}
	}
}

// wakeBody wakes body k, and every sleeping body that touches a body it wakes: one of them
// may rest on it
func (wd *world) wakeBody(k int) {
	if wd.bodies[k].static {
		return
	}
	wd.bodies[k].still = 0
	if !wd.bodies[k].asleep {
		return
	}
	wd.bodies[k].asleep = false
	wd.wake = append(wd.wake[:0], k)
	for len(wd.wake) > 0 {
		b := wd.bodies[wd.wake[len(wd.wake)-1]]
		wd.wake = wd.wake[:len(wd.wake)-1]
		for i := b.first; i < b.first+b.n; i++ {
			p := wd.ps[i]
			for j := range wd.ps {
				q := &wd.ps[j]
				o := &wd.bodies[q.body]
				if !o.asleep || math.Hypot(q.x-p.x, q.y-p.y) > (p.r+q.r)*1.1 {
					continue
				}
				o.asleep, o.still = false, 0
				wd.wake = append(wd.wake, q.body)
			}
		}
	}
}

func (wd *world) wakeAll() {
	for i := range wd.bodies {
		wd.bodies[i].asleep, wd.bodies[i].still = false, 0
	}
}

// resize scales the world to a canvas of w by h. Every position scales with the canvas,
// so the bodies keep their places among the pegs and gain no speed.
func (wd *world) resize(w, h float64) {
	sx, sy := w/wd.w, h/wd.h
	for i := range wd.ps {
		p := &wd.ps[i]
		p.x, p.px = p.x*sx, p.px*sx
		p.y, p.py = p.y*sy, p.py*sy
	}
	wd.w, wd.h = w, h
	for k := range pegRows * pegCols {
		p := &wd.ps[k]
		p.x, p.y = wd.pegAt(k)
		p.px, p.py = p.x, p.y
	}
	wd.wakeAll()
	wd.walls()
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
		wd.wakeBody(p.body)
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

// pull moves the grabbed particle toward the pointer, by at most vmax a substep, so a fast
// drag cannot carry a body through a peg or into another body
func (wd *world) pull() {
	p := &wd.ps[grab.p]
	dx, dy := (grab.tx-p.x)*0.3, (grab.ty-p.y)*0.3
	if d, vm := math.Hypot(dx, dy), vmax*wd.unit; d > vm {
		dx, dy = dx*vm/d, dy*vm/d
	}
	p.x += dx
	p.y += dy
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
	// a body may have rested on it
	wd.wakeAll()
}

type ring struct{ x, y, age float64 }

var rings []ring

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
			wd.press(e.X, e.Y)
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
				wd.wakeAll()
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

// place moves the new body k to the free spot nearest to where it was made: a spot where it
// overlaps no other body and stays inside the canvas. It removes the body and reports false
// when there is no such spot near. A body made across another one (a chain through a chain,
// a box around a peg) would stay tangled: the overlap pushes its particles out while its
// links pull them back, and it never rests.
func (wd *world) place(k int) bool {
	b := wd.bodies[k]
	ox, oy := make([]float64, b.n), make([]float64, b.n)
	for i := range b.n {
		ox[i], oy[i] = wd.ps[b.first+i].x, wd.ps[b.first+i].y
	}
	fits := func(dx, dy float64) bool {
		for i := range b.n {
			x, y, r := ox[i]+dx, oy[i]+dy, wd.ps[b.first+i].r
			if x < r || y < r || x > wd.w-r || y > wd.h-r {
				return false
			}
			for j, q := range wd.ps {
				if (j < b.first || j >= b.first+b.n) && math.Hypot(x-q.x, y-q.y) < r+q.r {
					return false
				}
			}
		}
		return true
	}
	// rings of 16 spots, a quarter of a unit apart, out to 8 units; the spots against the
	// gravity first
	for ring := range 33 {
		d := float64(ring) * wd.unit * 0.25
		for a := range 16 {
			if ring == 0 && a > 0 {
				break
			}
			t := math.Pi * float64((a+1)/2) / 8
			if a%2 == 1 {
				t = -t
			}
			dx, dy := d*math.Sin(t), -wd.gravity*d*math.Cos(t)
			if fits(dx, dy) {
				for i := range b.n {
					p := &wd.ps[b.first+i]
					p.x, p.y = ox[i]+dx, oy[i]+dy
					p.px, p.py = p.x, p.y
				}
				return true
			}
		}
	}
	wd.remove(k)
	return false
}

// press grabs the body under x, y, or makes a new one there and grabs it
func (wd *world) press(x, y float64) {
	b := wd.at(x, y)
	if b < 0 {
		wd.trim(2400 - 9)
		if b = wd.spawn(shape, x, y, sizes[size], 0, 0); !wd.place(b) {
			return
		}
	}
	wd.wakeBody(b)
	grab.on, grab.p, grab.tx, grab.ty = true, wd.nearest(b, x, y), x, y
}

func (wd *world) reset() {
	wd.ps, wd.links, wd.bodies, rings = wd.ps[:0], wd.links[:0], wd.bodies[:0], rings[:0]
	grab.on = false
	wd.gravity = 1
	wd.pegs()
	wd.rain, wd.acc = 0, 0
}

// advance runs the world for ms milliseconds of the page: whole steps of stepDt, at most
// maxSteps of them, and the rings of the blasts grow older
func (wd *world) advance(ms float64) {
	if paused {
		return
	}
	wd.acc += min(ms, 1000) / 1000
	n := 0
	for ; wd.acc >= stepDt && n < maxSteps; n++ {
		// the bodies that fall in at the start, one every 10 steps
		if wd.rain < 26 && wd.steps%10 == 9 {
			s := []int{ball, ball, box, ball, chain, box}[wd.rain%6]
			wd.spawn(s, wd.w*(0.15+0.7*wd.rng.Float64()), wd.unit*3, sizes[1+wd.rng.IntN(3)], (wd.rng.Float64()-0.5)*wd.unit*0.2, 0)
			wd.rain++
		}
		wd.step()
		wd.acc -= stepDt
	}
	if n == maxSteps {
		wd.acc = 0
	}
	live := rings[:0]
	for _, r := range rings {
		if r.age += ms / 500; r.age < 1 {
			live = append(live, r)
		}
	}
	rings = live
}
