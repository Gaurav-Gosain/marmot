// Loops that run offloaded loops pass after pass, for MARMOT_GPU_RESIDENT
// (gpu-resident-run.mlir). Values are small binary fractions, so every sum is
// exact and the GPU must give the CPU's output.
package main

const n = 1 << 20

// passes runs the same loop 20 times: x and y stay on the device.
//
//go:noinline
func passes(a float32, x, y []float32) {
	for r := 0; r < 20; r++ {
		for i := range x {
			y[i] = a*x[i] + y[i]
		}
	}
}

// hostTouch reads and writes y on the host in pass 10: the flush before
// that brings y back first, and the next pass copies it in again.
//
//go:noinline
func hostTouch(a float32, x, y []float32) float32 {
	var seen float32
	for r := 0; r < 20; r++ {
		for i := range x {
			y[i] = a*x[i] + y[i]
		}
		if r == 10 {
			seen = y[5]
			y[3] += 100
		}
	}
	return seen
}

// twoLoops: the second loop reads what the first writes, on the device.
//
//go:noinline
func twoLoops(x, y, z []float32) {
	for r := 0; r < 10; r++ {
		for i := range x {
			y[i] = x[i] + y[i]
		}
		for i := range x {
			z[i] = y[i] * 0.5
		}
	}
}

func sum(v []float32) float64 {
	s := 0.0
	for _, e := range v {
		s += float64(e)
	}
	return s
}

func fill(x, y, z []float32) {
	for i := range x {
		x[i] = float32(i%16) / 8
		y[i] = float32(i % 4)
		z[i] = 0
	}
}

func main() {
	x := make([]float32, n)
	y := make([]float32, n)
	z := make([]float32, n)
	fill(x, y, z)
	passes(0.5, x, y)
	println("passes", int64(sum(y)*16), y[7])
	fill(x, y, z)
	seen := hostTouch(0.5, x, y)
	println("hostTouch", seen, int64(sum(y)*16), y[3])
	fill(x, y, z)
	twoLoops(x, y, z)
	println("twoLoops", int64(sum(y)*16), int64(sum(z)*16))
}
