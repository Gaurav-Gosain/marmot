package main

import (
	"math"
	"math/rand/v2"
	"testing"
)

// frame runs one page frame of ms milliseconds and checks that every particle is a real
// number inside the canvas
func frame(t *testing.T, wd *world, ms float64) {
	t.Helper()
	wd.advance(ms)
	for i, p := range wd.ps {
		if math.IsNaN(p.x) || math.IsNaN(p.y) || math.IsInf(p.x, 0) || math.IsInf(p.y, 0) {
			t.Fatalf("step %d: particle %d is at %v, %v", wd.steps, i, p.x, p.y)
		}
		r := min(p.r, wd.w/2, wd.h/2)
		if p.x < r-1e-6 || p.y < r-1e-6 || p.x > wd.w-r+1e-6 || p.y > wd.h-r+1e-6 {
			t.Fatalf("step %d: particle %d of body %d left the canvas: %.1f, %.1f in %.0f by %.0f", wd.steps, i, p.body, p.x, p.y, wd.w, wd.h)
		}
	}
	for bi, b := range wd.bodies {
		if b.shape == box && boxArea(wd, b) <= 0 {
			t.Fatalf("step %d: box %d turned inside out (area %.2f)", wd.steps, bi, boxArea(wd, b))
		}
	}
}

// boxArea is the signed area of the outline of a box, in units squared
func boxArea(wd *world, b body) float64 {
	ring := []int{0, 1, 2, 5, 8, 7, 6, 3}
	a := 0.0
	for k := range ring {
		p, q := wd.ps[b.first+ring[k]], wd.ps[b.first+ring[(k+1)%len(ring)]]
		a += p.x*q.y - q.x*p.y
	}
	return a / 2 / wd.unit / wd.unit
}

// energy is the kinetic energy plus the potential energy of the moving particles, with the
// mass of a particle its radius squared, in units and seconds
func energy(wd *world) float64 {
	h := stepDt / substeps
	g := 90.0
	e := 0.0
	for _, p := range wd.ps {
		if p.static {
			continue
		}
		m := (p.r / wd.unit) * (p.r / wd.unit)
		vx, vy := (p.x-p.px)/wd.unit/h, (p.y-p.py)/wd.unit/h
		height := (wd.h - p.y) / wd.unit // above the floor the gravity points to
		if wd.gravity < 0 {
			height = p.y / wd.unit
		}
		e += m * (0.5*(vx*vx+vy*vy) + g*height)
	}
	return e
}

func awake(wd *world) int {
	n := 0
	for _, b := range wd.bodies {
		if !b.static && !b.asleep {
			n++
		}
	}
	return n
}

// quiet runs the world with no input for secs seconds at 60 frames a second. The energy may
// not grow from one second to the next, and every body must be asleep at the end.
func quiet(t *testing.T, wd *world, secs int) {
	t.Helper()
	prev := energy(wd)
	for s := range secs {
		for range 60 {
			frame(t, wd, 1000.0/60)
		}
		e := energy(wd)
		if e > prev*1.002+1e-3 {
			t.Errorf("second %d: the energy grew from %.2f to %.2f", s, prev, e)
		}
		prev = e
	}
	if n := awake(wd); n > 0 {
		for bi, b := range wd.bodies {
			if !b.static && !b.asleep {
				p := wd.ps[b.first]
				t.Logf("body %d (shape %d) is awake at %.1f, %.1f, still %d", bi, b.shape, p.x/wd.unit, p.y/wd.unit, b.still)
				for i := b.first; i < b.first+b.n; i++ {
					q := wd.ps[i]
					t.Logf("  particle %d at %.3f, %.3f moves %.4f, %.4f", i-b.first, q.x/wd.unit, q.y/wd.unit, (q.x-q.px)/wd.unit, (q.y-q.py)/wd.unit)
				}
			}
		}
		t.Fatalf("%d bodies still move after %d quiet seconds", n, secs)
	}
	for i, p := range wd.ps {
		if p.x != p.px || p.y != p.py {
			t.Fatalf("particle %d still moves after %d quiet seconds", i, secs)
		}
	}
}

// The bodies that rain in at the start come to rest inside the canvas, at any canvas shape.
func TestStartComesToRest(t *testing.T) {
	for _, sz := range [][2]float64{{1280, 720}, {390, 700}, {1920, 1080}, {300, 300}} {
		wd := newWorld(sz[0], sz[1], 1)
		for range 4 * 60 { // the bodies rain in for the first 2.2 s
			frame(t, wd, 1000.0/60)
		}
		quiet(t, wd, 16)
		if wd.rain != 26 {
			t.Fatalf("%v: %d bodies rained in, want 26", sz, wd.rain)
		}
	}
}

// Flings, blasts, piles of new bodies, gravity flips and resizes leave a world that comes to
// rest, with no body outside the canvas and no box turned inside out at any frame.
func TestRoughPlayComesToRest(t *testing.T) {
	for seed := range uint64(8) {
		rng := rand.New(rand.NewPCG(seed, 3))
		wd := newWorld(1280, 720, seed)
		for range 180 {
			frame(t, wd, 1000.0/60)
		}
		for k := range 48 {
			switch k % 6 {
			case 0, 1, 2: // fling a body across the canvas
				b := pegRows*pegCols + rng.IntN(len(wd.bodies)-pegRows*pegCols)
				p := wd.ps[wd.bodies[b].first]
				wd.press(p.x, p.y)
				x1, y1 := rng.Float64()*wd.w, rng.Float64()*wd.h
				for f := range 6 {
					u := float64(f+1) / 6
					grab.tx, grab.ty = p.x+(x1-p.x)*u, p.y+(y1-p.y)*u
					frame(t, wd, 1000.0/60)
				}
				grab.on = false
			case 3:
				wd.blast(rng.Float64()*wd.w, rng.Float64()*wd.h)
			case 4: // a pile of new bodies on one spot, some on a peg
				x, y := wd.pegAt(rng.IntN(pegRows * pegCols))
				for i := range 4 {
					shape = (i + k) % 3
					size = rng.IntN(len(sizes))
					wd.press(x+float64(i), y)
					grab.on = false
				}
			case 5:
				switch k {
				case 11, 35:
					wd.gravity = -wd.gravity
					wd.wakeAll()
				case 17:
					wd.resize(500, 900)
				case 29:
					wd.resize(1100, 640)
				case 41:
					wd.resize(1280, 720)
				}
			}
			for range 8 {
				frame(t, wd, 1000.0/60)
			}
		}
		quiet(t, wd, 30)
	}
}

// The physics keeps to the clock of the page at any frame rate, and a long pause runs at
// most maxSteps steps.
func TestFixedStep(t *testing.T) {
	for _, hz := range []float64{30, 50, 60, 75, 120, 144, 240} {
		wd := newWorld(800, 600, 2)
		for range int(hz * 3) {
			frame(t, wd, 1000/hz)
		}
		if want := 3 / stepDt; math.Abs(float64(wd.steps)-want) > 1 {
			t.Errorf("%v Hz: %d steps in 3 s, want %.0f", hz, wd.steps, want)
		}
		before := wd.steps
		frame(t, wd, 5000)
		if got := wd.steps - before; got != maxSteps {
			t.Errorf("%v Hz: a 5 s pause ran %d steps, want %d", hz, got, maxSteps)
		}
	}
}
