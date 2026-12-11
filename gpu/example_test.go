package gpu_test

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/gpu"
)

// Launch runs a plain Go function as a kernel: once for each thread of the
// grid, on the CPU device. In a .mgo file, declare the function with kernel
// func to run it on the GPU (see Example_kernel).
func Example() {
	saxpy := func(t gpu.Thread, a float32, x, y []float32) {
		i := t.Global.X
		if i < uint32(len(y)) {
			y[i] = a*x[i] + y[i]
		}
	}
	x := []float32{1, 2, 3, 4, 5}
	y := []float32{10, 20, 30, 40, 50}
	// One block of 64 threads: the threads past len(y) do nothing.
	<-gpu.Launch(saxpy, gpu.Grid{X: 1}, gpu.Block{X: 64}, float32(2), x, y)
	fmt.Println(y)
	// Output: [12 24 36 48 60]
}

// A block reduction: the threads of a block share an array, and Barrier
// makes each level of the sum wait for the one before it.
func ExampleThread_Barrier() {
	const block = 8
	sum := func(t gpu.Thread, x, sums []float32) {
		part := gpu.Shared[[block]float32](t, 0) // one array for each block
		l := t.Local.X
		part[l] = x[t.Global.X]
		t.Barrier()
		for s := uint32(block / 2); s > 0; s /= 2 {
			if l < s {
				part[l] += part[l+s]
			}
			t.Barrier()
		}
		if l == 0 {
			sums[t.Group.X] = part[0]
		}
	}
	x := make([]float32, 4*block)
	for i := range x {
		x[i] = float32(i)
	}
	sums := make([]float32, 4)
	<-gpu.Launch(sum, gpu.Grid{X: 4}, gpu.Block{X: block}, x, sums)
	fmt.Println(sums)
	// Output: [28 92 156 220]
}

// A two-dimensional grid: Global.X is the column and Global.Y the row.
func ExampleThread() {
	const w, h = 4, 3
	m := make([]uint32, w*h)
	pos := func(t gpu.Thread, m []uint32) {
		m[t.Global.Y*w+t.Global.X] = 10*t.Global.Y + t.Global.X
	}
	<-gpu.Launch(pos, gpu.Grid{X: 2, Y: h}, gpu.Block{X: 2}, m)
	for r := range h {
		fmt.Println(m[r*w : r*w+w])
	}
	// Output:
	// [0 1 2 3]
	// [10 11 12 13]
	// [20 21 22 23]
}

// NewKernel2 makes the typed kernel that the lowering of a kernel func
// makes. Its Launch method takes the argument types of the kernel, so the
// compiler checks them. LaunchOn picks the device.
func ExampleKernel2_LaunchOn() {
	square := gpu.NewKernel2(func(t gpu.Thread, x, y []int32) {
		if i := t.Global.X; i < uint32(len(x)) {
			y[i] = x[i] * x[i]
		}
	}, nil)
	x := []int32{1, 2, 3, 4}
	y := make([]int32, len(x))
	<-square.LaunchOn(gpu.CPU(), gpu.Grid{X: 1}, gpu.Block{X: 4}, x, y)
	fmt.Println(gpu.CPU().Name(), y)
	// Output: cpu [1 4 9 16]
}

// Launches on one device run in the order of the calls: the second kernel
// reads what the first one wrote. Wait only for the channel of the last
// launch.
func ExampleLaunch_order() {
	x := []float32{1, 2, 3}
	add := func(t gpu.Thread, a float32, x []float32) {
		if i := t.Global.X; i < uint32(len(x)) {
			x[i] += a
		}
	}
	mul := func(t gpu.Thread, a float32, x []float32) {
		if i := t.Global.X; i < uint32(len(x)) {
			x[i] *= a
		}
	}
	gpu.Launch(add, gpu.Grid{X: 1}, gpu.Block{X: 4}, float32(1), x)
	<-gpu.Launch(mul, gpu.Grid{X: 1}, gpu.Block{X: 4}, float32(10), x)
	fmt.Println(x)
	// Output: [20 30 40]
}

// The math functions of a kernel take and return float32.
func ExampleSqrt() {
	fmt.Println(gpu.Sqrt(2), gpu.Abs(-3), gpu.Floor(2.5), gpu.Pow(2, 10))
	// Output: 1.4142135 3 2 1024
}
