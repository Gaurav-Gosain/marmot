// The plain Go that marmot gen writes for ../main.mgo, without its //line
// comments. The word kernel goes. shared var becomes a pointer to the
// block's array from gpu.Shared, which indexes like the array. marmot gen
// declares a typed launcher for the kernel, and gpu.Launch of the kernel
// becomes its Launch method, so the compiler checks the arguments.
// marmot gen also writes the kernel's WGSL into the gpu.Info. Here the Info
// has none, so the kernel runs on the CPU device on every target.
package main

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/gpu"
)

const block = 256

func blockSum(t gpu.Thread, x []float32, sums []float32) {
	part := gpu.Shared[[block]float32](t, 0)
	i, l := t.Global.X, t.Local.X
	var v float32
	if i < uint32(len(x)) {
		v = x[i]
	}
	part[l] = v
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

var blockSumKernel = gpu.NewKernel2(blockSum, &gpu.Info{Name: "blockSum", Shared: true})

func main() {
	const n = 1 << 16
	x := make([]float32, n)
	var want float64
	for i := range x {
		x[i] = float32(i%10) - 3
		want += float64(x[i])
	}
	sums := make([]float32, n/block)
	<-blockSumKernel.Launch(gpu.Grid{X: n / block}, gpu.Block{X: block}, x, sums)
	var got float64
	for _, s := range sums {
		got += float64(s)
	}
	fmt.Printf("blocks=%d sum=%.0f want=%.0f\n", len(sums), got, want)
}
