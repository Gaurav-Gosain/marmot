// The plain Go that marmot gen writes for ../main.mgo, without its //line
// comments and with readable names. go for becomes a call of
// mgo.ParallelFor with a function literal that runs one split [lo, hi) of
// the iterations. Under gc, ParallelFor runs the splits on goroutines.
// marmot runs the literal once over [0, n) as one parallel loop.
package main

import (
	"fmt"

	"github.com/Gaurav-Gosain/marmot/mgo"
)

func main() {
	const n = 1 << 16
	x := make([]float32, n)
	y := make([]float32, n)
	for i := range n {
		x[i], y[i] = float32(i%100), float32(i%7)
	}
	a := float32(0.5)
	{
		count := n
		mgo.ParallelFor(int(count), func(lo, hi int) {
			first, last := mgo.Bounds(count, lo, hi)
			for i := first; i < last; i++ {
				y[i] = a*x[i] + y[i]
			}
		})
	}
	var sum float64
	for _, v := range y {
		sum += float64(v)
	}
	fmt.Printf("y[1]=%v y[%d]=%v sum=%.1f\n", y[1], n-1, y[n-1], sum)
}
